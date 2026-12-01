import assert from "node:assert";
import { spawnSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { type TestContext, test } from "node:test";
import { assign, endpoint, pageUrls } from "./docs.ts";

interface Field {
  apiName: string;
  terraformName: string;
  declaredType: string;
  kind: string;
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

interface Model {
  version: number;
  schemaVersion: number;
  source: { package: string; version: string; apiVersion: string };
  entities: Entity[];
}

interface RunResult {
  status: number | null;
  stderr: string;
  raw: string | null;
  model: Model;
  report: string;
}

const dump = path.join(import.meta.dirname, "dump.ts");
const fixture = path.join(import.meta.dirname, "testdata", "v7.d.ts");

function tempDir(t: TestContext): string {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "model-dump-"));
  t.after(() => {
    fs.rmSync(dir, { recursive: true, force: true });
  });
  return dir;
}

function writeModel(t: TestContext, name: string, text: string): string {
  const file = path.join(tempDir(t), name);
  fs.writeFileSync(file, text);
  return file;
}

const DOCS = {
  application: "https://docs.balena.io/reference/api/resources/fleet",
  user_public_key: "https://docs.balena.io/reference/api/resources/user__has__public_key",
};

function run(t: TestContext, dts = fixture, out = path.join(tempDir(t), "out.json"), docs: unknown = DOCS): RunResult {
  const report = path.join(path.dirname(out), "report.md");
  const docsPath = path.join(path.dirname(out), "docs.json");
  fs.writeFileSync(docsPath, typeof docs === "string" ? docs : JSON.stringify(docs));
  const result = spawnSync(process.execPath, [dump, dts, out, report, docsPath], { encoding: "utf8" });
  const exists = fs.existsSync(out);
  return {
    status: result.status,
    stderr: result.stderr,
    raw: exists ? fs.readFileSync(out, "utf8") : null,
    model: (exists ? JSON.parse(fs.readFileSync(out, "utf8")) : null) as Model,
    report: fs.existsSync(report) ? fs.readFileSync(report, "utf8") : "",
  };
}

function entityOf(model: Model, name: string): Entity {
  const e = model.entities.find((x) => x.name === name);
  assert.ok(e, `entity ${name} missing`);
  return e;
}

function maybeField(model: Model, entity: string, apiName: string): Field | undefined {
  return entityOf(model, entity).fields.find((f) => f.apiName === apiName);
}

function field(model: Model, entity: string, apiName: string): Field {
  const f = maybeField(model, entity, apiName);
  assert.ok(f, `field ${entity}.${apiName} missing`);
  return f;
}

test("entity names prefer a synonym without double underscores", (t) => {
  const { model } = run(t);
  const e = entityOf(model, "user__has__public_key");
  assert.strictEqual(e.terraformName, "user_public_key");
  assert.deepStrictEqual(e.synonyms, ["user_public_key"]);
});

test("field names are lower-cased and reserved names get a _field suffix", (t) => {
  const { model } = run(t);
  assert.strictEqual(field(model, "application", "includes__SLA").terraformName, "includes__sla");
  assert.strictEqual(field(model, "application", "provider").terraformName, "provider_field");
});

test("every reserved name gets a _field suffix", (t) => {
  const { model } = run(t);
  const reserved = [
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
  ];
  for (const name of reserved) {
    assert.strictEqual(field(model, "application", name).terraformName, `${name}_field`, name);
  }
});

test("a leading underscore is a valid name", (t) => {
  const { status, model } = run(t);
  assert.strictEqual(status, 0);
  assert.strictEqual(field(model, "application", "_x").terraformName, "_x");
});

test("references become integers with their target", (t) => {
  const { model } = run(t);
  assert.deepStrictEqual(field(model, "application", "organization"), {
    apiName: "organization",
    terraformName: "organization",
    declaredType: "reference",
    kind: "integer",
    nullable: false,
    enum: [],
    reference: "organization",
    writable: true,
  });
  const f = field(model, "application", "should_be_running__release");
  assert.strictEqual(f.nullable, true);
  assert.strictEqual(f.reference, "release");
});

test("string-literal unions become enums", (t) => {
  const { model } = run(t);
  const f = field(model, "application", "is_of__class");
  assert.strictEqual(f.kind, "string");
  assert.strictEqual(f.declaredType, "enum");
  assert.deepStrictEqual(f.enum, ["fleet", "block", "app"]);
});

test("declared SBVR types map to kinds", (t) => {
  const { model } = run(t);
  assert.strictEqual(field(model, "application", "created_at").kind, "datetime");
  assert.strictEqual(field(model, "application", "composition").kind, "json");
  assert.strictEqual(field(model, "application", "ratio").kind, "float");
  const hashed = field(model, "application", "secret_hash");
  assert.strictEqual(hashed.kind, "string");
  assert.strictEqual(hashed.declaredType, "Hashed");
  assert.strictEqual(field(model, "application", "logo").kind, "webresource");
});

test("experimental and hand-typed members are skipped and reported", (t) => {
  const { model, report } = run(t);
  assert.strictEqual(maybeField(model, "application", "can_x"), undefined);
  assert.strictEqual(maybeField(model, "application", "plain"), undefined);
  assert.match(report, /## Skipped members/);
  assert.match(report, /can_x/);
  assert.match(report, /plain/);
});

test("an SBVR type without a kind stops the dump", (t) => {
  const dts = writeModel(
    t,
    "v7.d.ts",
    `type Types = { Integer: { Read: number; Write: number }; Fancy: { Read: string; Write: string } };
interface A { Read: { id: Types['Integer']['Read'] }; Write: {} }
export default interface $Model { a: A }
`,
  );
  const result = run(t, dts);
  assert.strictEqual(result.status, 1);
  assert.match(result.stderr, /the SBVR types Fancy have no kind/);
  assert.strictEqual(result.raw, null);
});

test("the API version comes from the file name", (t) => {
  const dts = writeModel(t, "v9.d.ts", fs.readFileSync(fixture, "utf8"));
  assert.strictEqual(run(t, dts).model.source.apiVersion, "v9");

  const misnamed = writeModel(t, "model.d.ts", fs.readFileSync(fixture, "utf8"));
  const result = run(t, misnamed);
  assert.strictEqual(result.status, 1);
  assert.match(result.stderr, /is not named v<N>\.d\.ts/);
});

test("the schema version of the previous output is kept", (t) => {
  const out = path.join(tempDir(t), "out.json");
  assert.strictEqual(run(t, fixture, out).model.schemaVersion, 1);
  const previous = JSON.parse(fs.readFileSync(out, "utf8")) as Record<string, unknown>;
  fs.writeFileSync(out, JSON.stringify({ ...previous, schemaVersion: 4 }));
  assert.strictEqual(run(t, fixture, out).model.schemaVersion, 4);
});

test("optional reverse navigations are ignored", (t) => {
  const { model } = run(t);
  assert.strictEqual(maybeField(model, "application", "owns__device"), undefined);
});

test("writable follows the Write block", (t) => {
  const { model } = run(t);
  const role = entityOf(model, "role");
  assert.ok(role.fields.length > 0);
  assert.ok(role.fields.every((f) => !f.writable));
  assert.strictEqual(field(model, "application", "organization").writable, true);
  assert.strictEqual(field(model, "application", "composition").writable, false);
});

test("entities are sorted and source is described", (t) => {
  const { model } = run(t);
  const names = model.entities.map((e) => e.name);
  assert.deepStrictEqual(names, [...names].sort());
  assert.strictEqual(model.version, 1);
  assert.strictEqual(model.schemaVersion, 1);
  assert.strictEqual(model.source.package, "balena-sdk");
  assert.strictEqual(model.source.apiVersion, "v7");
});

test("colliding terraform names fail", (t) => {
  const dts = writeModel(
    t,
    "v7.d.ts",
    `type Types = { Integer: { Read: number; Write: number } };
interface A { Read: { id: Types['Integer']['Read'] }; Write: {} }
interface B { Read: { id: Types['Integer']['Read'] }; Write: {} }
export default interface $Model { Foo: A; foo: B }
`,
  );
  const result = run(t, dts);
  assert.strictEqual(result.status, 1);
  assert.match(result.stderr, /collision/);
});

test("output is deterministic", (t) => {
  assert.strictEqual(run(t).raw, run(t).raw);
});

test("an entity links to the API reference page of its name or a synonym", (t) => {
  const { model } = run(t);
  assert.strictEqual(entityOf(model, "application").docsUrl, DOCS.application);
  assert.strictEqual(entityOf(model, "user__has__public_key").docsUrl, DOCS.user_public_key);
  assert.strictEqual(entityOf(model, "organization").docsUrl, "");
});

test("the links of the previous output are kept when the pages cannot be read", (t) => {
  const out = path.join(tempDir(t), "out.json");
  run(t, fixture, out);
  const { status, model, report } = run(t, fixture, out, "not json");
  assert.strictEqual(status, 0);
  assert.strictEqual(entityOf(model, "application").docsUrl, DOCS.application);
  assert.match(report, /## API reference links/);
});

test("the docs index and pages give the page of each API resource", () => {
  const index = `- [Fleet](https://docs.balena.io/reference/api/resources/fleet.md)
- [Fleet tag](https://docs.balena.io/reference/api/resources/fleet_tag.md)
- [Fleet](https://docs.balena.io/reference/api/resources/fleet.md)`;
  assert.deepStrictEqual(pageUrls(index), [
    "https://docs.balena.io/reference/api/resources/fleet",
    "https://docs.balena.io/reference/api/resources/fleet_tag",
  ]);
  const page = `GET "https://api.balena-cloud.com/v7/application_tag?$filter=application/app_name eq 'x'"
POST "https://api.balena-cloud.com/v7/application_tag"
GET "https://api.balena-cloud.com/v7/application"`;
  assert.strictEqual(endpoint(page), "application_tag");
  assert.strictEqual(endpoint("no endpoint"), undefined);
});

test("a page named after a resource belongs to it, and other resources take the page that calls them most", () => {
  const page = (slug: string) => `https://docs.balena.io/reference/api/resources/${slug}`;
  const call = (name: string, n: number) => `GET /v7/${name}\n`.repeat(n);
  const docs = assign([
    { url: page("balenaos_versions"), text: call("release", 2) },
    { url: page("release"), text: call("release", 5) },
    { url: page("user"), text: call("user__is_member_of__application", 3) + call("user", 1) },
    { url: page("fleet_tag"), text: call("application_tag", 1) },
    { url: page("fleet_tag_more"), text: call("application_tag", 4) },
  ]);
  assert.deepStrictEqual(Object.fromEntries(docs), {
    release: page("release"),
    user: page("user"),
    application_tag: page("fleet_tag_more"),
  });
});
