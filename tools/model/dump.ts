import fs from "node:fs";
import path from "node:path";
import ts from "typescript";
import { fetchDocs } from "./docs.ts";

type Kind = "integer" | "string" | "datetime" | "json" | "float" | "webresource" | "boolean";

interface Field {
  apiName: string;
  terraformName: string;
  declaredType: string;
  kind: Kind;
  nullable: boolean;
  enum: string[];
  reference: string;
  writable: boolean;
}

interface Entity {
  name: string;
  synonyms: string[];
  terraformName: string;
  docsUrl: string;
  fields: Field[];
}

interface EntityEntry {
  iface: string;
  names: string[];
}

// KINDS must name every key of the Types map that the SDK imports from @balena/sbvr-types, so that a new SBVR type
// stops the dump instead of getting a guessed kind. Date is a string, because a date without a time is not RFC 3339.
const KINDS = new Map<string, Kind>([
  ["Big Integer", "integer"],
  ["Big Serial", "integer"],
  ["Boolean", "boolean"],
  ["Case Insensitive Text", "string"],
  ["Color", "json"],
  ["ConceptType", "integer"],
  ["Date", "string"],
  ["Date Time", "datetime"],
  ["Date Time Range", "json"],
  ["File", "json"],
  ["ForeignKey", "integer"],
  ["Hashed", "string"],
  ["Integer", "integer"],
  ["Interval", "integer"],
  ["JSON", "json"],
  ["Real", "float"],
  ["SHA", "string"],
  ["Serial", "integer"],
  ["Short Text", "string"],
  ["Text", "string"],
  ["Time", "string"],
  ["WebResource", "webresource"],
]);

const RESERVED = new Set([
  "connection",
  "count",
  "depends_on",
  "for_each",
  "lifecycle",
  "provider",
  "provisioner",
  "null_fields",
  "filter",
  "odata_filter",
  "select",
]);
const VALID_NAME = /^[a-z_][a-z0-9_]*$/;
const MODEL_FILE = /^(v[0-9]+)\.d\.ts$/;

function fail(message: string): never {
  process.stderr.write(`${message}\n`);
  process.exit(1);
}

function sdkVersion(dtsPath: string): string {
  let dir = path.dirname(path.resolve(dtsPath));
  for (;;) {
    const candidate = path.join(dir, "package.json");
    if (fs.existsSync(candidate)) {
      const pkg = JSON.parse(fs.readFileSync(candidate, "utf8")) as { name?: string; version?: string };
      if (pkg.name === "balena-sdk") {
        return pkg.version ?? "unknown";
      }
    }
    const parent = path.dirname(dir);
    if (parent === dir) {
      return "unknown";
    }
    dir = parent;
  }
}

function memberName(member: ts.TypeElement): string {
  const n = member.name ?? fail("a member has no name");
  return ts.isIdentifier(n) || ts.isStringLiteral(n) ? n.text : n.getText();
}

function unionParts(typeNode: ts.TypeNode): readonly ts.TypeNode[] {
  return ts.isUnionTypeNode(typeNode) ? typeNode.types : [typeNode];
}

function isNullNode(node: ts.TypeNode): boolean {
  return ts.isLiteralTypeNode(node) && node.literal.kind === ts.SyntaxKind.NullKeyword;
}

function stringLiterals(typeNode: ts.TypeNode): string[] | null {
  const parts = unionParts(typeNode).filter((p) => !isNullNode(p));
  if (parts.length === 0) {
    return null;
  }
  const values: string[] = [];
  for (const p of parts) {
    if (!ts.isLiteralTypeNode(p) || !ts.isStringLiteral(p.literal)) {
      return null;
    }
    values.push(p.literal.text);
  }
  return values;
}

function sbvrTypeNames(checker: ts.TypeChecker, source: ts.SourceFile): string[] {
  let names: string[] | undefined;
  const visit = (node: ts.Node): void => {
    if (names) {
      return;
    }
    if (ts.isTypeReferenceNode(node) && node.typeName.getText() === "Types") {
      names = checker
        .getTypeFromTypeNode(node)
        .getProperties()
        .map((p) => p.name);
      return;
    }
    ts.forEachChild(node, visit);
  };
  visit(source);
  return names ?? fail("no Types map found");
}

interface PreviousModel {
  schemaVersion?: unknown;
  entities?: { name: string; docsUrl?: string }[];
}

function previousModel(outPath: string): PreviousModel {
  return fs.existsSync(outPath) ? (JSON.parse(fs.readFileSync(outPath, "utf8")) as PreviousModel) : {};
}

function previousSchemaVersion(outPath: string): number {
  const value = previousModel(outPath).schemaVersion;
  return typeof value === "number" && Number.isInteger(value) && value > 0 ? value : 1;
}

// apiDocs maps each API resource to its page in the Balena API reference. docsPath replaces the network with a JSON
// object of the same map.
async function apiDocs(docsPath: string | undefined): Promise<Map<string, string>> {
  if (!docsPath) {
    return fetchDocs();
  }
  return new Map(Object.entries(JSON.parse(fs.readFileSync(docsPath, "utf8")) as Record<string, string>));
}

// docsUrls finds the page of each entity by its name or a synonym. If the pages cannot be read, it keeps the links of
// the previous output, so that a fault of the docs site does not remove them.
async function docsUrls(
  entities: Entity[],
  outPath: string,
  docsPath: string | undefined,
): Promise<[Map<string, string>, string]> {
  try {
    const docs = await apiDocs(docsPath);
    const urls = new Map<string, string>();
    for (const e of entities) {
      const url = [e.name, ...e.synonyms].map((n) => docs.get(n)).find((u) => u);
      if (url) {
        urls.set(e.name, url);
      }
    }
    return [urls, ""];
  } catch (err) {
    const urls = new Map((previousModel(outPath).entities ?? []).map((e) => [e.name, e.docsUrl ?? ""]));
    return [
      urls,
      `## API reference links\n\nThe dump kept the earlier links. It could not read the pages: ${String(err)}\n`,
    ];
  }
}

function terraformFieldName(apiName: string): string {
  const lower = apiName.toLowerCase();
  return RESERVED.has(lower) ? `${lower}_field` : lower;
}

function propertyNode(members: ts.NodeArray<ts.TypeElement>, name: string): ts.PropertySignature | undefined {
  return members.find((m): m is ts.PropertySignature => ts.isPropertySignature(m) && memberName(m) === name);
}

async function main(): Promise<void> {
  const [dts, outPath, reportPath, docsPath] = process.argv.slice(2);
  if (!dts || !outPath || !reportPath) {
    fail("usage: dump.ts <vN.d.ts> <out.json> <report.md> [docs.json]");
  }
  const apiVersion = MODEL_FILE.exec(path.basename(dts))?.[1] ?? fail(`${dts} is not named v<N>.d.ts`);

  const program = ts.createProgram([dts], { noEmit: true, skipLibCheck: true });
  const checker = program.getTypeChecker();
  const source = program.getSourceFile(path.resolve(dts)) || program.getSourceFile(dts);
  if (!source) {
    fail(`cannot read ${dts}`);
  }

  const interfaces = new Map<string, ts.InterfaceDeclaration>();
  let model: ts.InterfaceDeclaration | undefined;
  ts.forEachChild(source, (node) => {
    if (!ts.isInterfaceDeclaration(node)) {
      return;
    }
    if (node.name.text === "$Model") {
      model = node;
    } else {
      interfaces.set(node.name.text, node);
    }
  });
  if (!model) {
    fail("no $Model interface found");
  }

  const unmapped = sbvrTypeNames(checker, source).filter((name) => !KINDS.has(name));
  if (unmapped.length) {
    fail(`the SBVR types ${unmapped.join(", ")} have no kind in KINDS`);
  }

  const entities = new Map<string, EntityEntry>();
  for (const member of model.members) {
    if (!ts.isPropertySignature(member) || !member.type || !ts.isTypeReferenceNode(member.type)) {
      continue;
    }
    const iface = member.type.typeName.getText();
    const name = memberName(member);
    const entry = entities.get(iface);
    if (entry) {
      entry.names.push(name);
    } else {
      entities.set(iface, { iface, names: [name] });
    }
  }

  const skipped: string[] = [];
  const result: Entity[] = [];

  for (const { iface, names } of entities.values()) {
    const decl = interfaces.get(iface);
    if (!decl) {
      fail(`interface ${iface} is not declared`);
    }
    const [name, ...synonyms] = names;
    const read = propertyNode(decl.members, "Read");
    const readType = read?.type;
    const writeNode = propertyNode(decl.members, "Write");
    const writable = new Set<string>();
    if (writeNode?.type) {
      for (const prop of checker.getTypeFromTypeNode(writeNode.type).getProperties()) {
        writable.add(prop.name);
      }
    }

    const fields: Field[] = [];
    if (readType && ts.isTypeLiteralNode(readType)) {
      for (const m of readType.members) {
        if (!ts.isPropertySignature(m) || !m.type || m.questionToken) {
          continue;
        }
        const apiName = memberName(m);
        const where = `${name}.${apiName}`;

        if (ts.getJSDocTags(m).some((t) => t.tagName.text === "experimental")) {
          skipped.push(`\`${where}\`: experimental`);
          continue;
        }

        const text = m.type.getText();
        const nullable = unionParts(m.type).some(isNullNode);
        const typesMatch = /Types\['([^']+)'\]/.exec(text.replace(/"/g, "'"));
        const literals = stringLiterals(m.type);
        let declaredType: string;
        let kind: Kind;
        let reference = "";
        let enumValues: string[] = [];

        if (typesMatch) {
          declaredType = typesMatch[1];
          kind = KINDS.get(declaredType) ?? fail(`${where} has the type ${declaredType}, which Types does not have`);
        } else if (text.includes("__id")) {
          declaredType = "reference";
          kind = "integer";
          const target = /__id:\s*(\w+)\['Read'\]\['id'\]/.exec(text.replace(/"/g, "'"));
          const targetEntity = target && entities.get(target[1]);
          reference = targetEntity ? targetEntity.names[0] : "";
        } else if (literals) {
          declaredType = "enum";
          kind = "string";
          enumValues = literals;
        } else {
          skipped.push(`\`${where}\`: hand-typed \`${text}\``);
          continue;
        }

        fields.push({
          apiName,
          terraformName: terraformFieldName(apiName),
          declaredType,
          kind,
          nullable,
          enum: enumValues,
          reference,
          writable: writable.has(apiName),
        });
      }
    }

    const seen = new Map<string, string>();
    for (const f of fields) {
      if (!VALID_NAME.test(f.terraformName)) {
        fail(`invalid name ${f.terraformName} in ${name}`);
      }
      const other = seen.get(f.terraformName);
      if (other !== undefined) {
        fail(`name collision in ${name}: ${other} and ${f.apiName} -> ${f.terraformName}`);
      }
      seen.set(f.terraformName, f.apiName);
    }

    const terraformName = (names.find((n) => !n.includes("__")) || name).toLowerCase();
    result.push({ name, synonyms, terraformName, docsUrl: "", fields });
  }

  const seenEntities = new Map<string, string>();
  for (const e of result) {
    if (!VALID_NAME.test(e.terraformName)) {
      fail(`invalid name ${e.terraformName} for entity ${e.name}`);
    }
    const other = seenEntities.get(e.terraformName);
    if (other !== undefined) {
      fail(`name collision: ${other} and ${e.name} -> ${e.terraformName}`);
    }
    seenEntities.set(e.terraformName, e.name);
  }
  result.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));

  const [urls, docsReport] = await docsUrls(result, outPath, docsPath);
  for (const e of result) {
    e.docsUrl = urls.get(e.name) ?? "";
  }

  const output = {
    version: 1,
    schemaVersion: previousSchemaVersion(outPath),
    source: { package: "balena-sdk", version: sdkVersion(dts), apiVersion },
    entities: result,
  };
  fs.writeFileSync(outPath, `${JSON.stringify(output, null, 2)}\n`);

  const report = skipped.length ? `## Skipped members\n\n${skipped.map((s) => `- ${s}`).join("\n")}\n` : "";
  fs.writeFileSync(reportPath, [report, docsReport].filter((r) => r).join("\n"));
}

await main();
