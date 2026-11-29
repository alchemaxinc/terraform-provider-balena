import assert from "node:assert";
import { spawnSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { test } from "node:test";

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
  fields: Field[];
}

interface Model {
  version: number;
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
const fixture = path.join(import.meta.dirname, "testdata", "fixture.d.ts");

function run(dts = fixture): RunResult {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "model-dump-"));
  const out = path.join(dir, "out.json");
  const report = path.join(dir, "report.md");
  const result = spawnSync(process.execPath, [dump, dts, out, report], { encoding: "utf8" });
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

test("entity names prefer a synonym without double underscores", () => {
  const { model } = run();
  const e = entityOf(model, "user__has__public_key");
  assert.strictEqual(e.terraformName, "user_public_key");
  assert.deepStrictEqual(e.synonyms, ["user_public_key"]);
});

test("field names are lower-cased and reserved names get a _field suffix", () => {
  const { model } = run();
  assert.strictEqual(field(model, "application", "includes__SLA").terraformName, "includes__sla");
  assert.strictEqual(field(model, "application", "provider").terraformName, "provider_field");
});

test("every reserved name gets a _field suffix", () => {
  const { model } = run();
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

test("a leading underscore is a valid name", () => {
  const { status, model } = run();
  assert.strictEqual(status, 0);
  assert.strictEqual(field(model, "application", "_x").terraformName, "_x");
});

test("references become integers with their target", () => {
  const { model } = run();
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

test("string-literal unions become enums", () => {
  const { model } = run();
  const f = field(model, "application", "is_of__class");
  assert.strictEqual(f.kind, "string");
  assert.strictEqual(f.declaredType, "enum");
  assert.deepStrictEqual(f.enum, ["fleet", "block", "app"]);
});

test("declared SBVR types map to kinds", () => {
  const { model } = run();
  assert.strictEqual(field(model, "application", "created_at").kind, "datetime");
  assert.strictEqual(field(model, "application", "composition").kind, "json");
  assert.strictEqual(field(model, "application", "ratio").kind, "float");
  const hashed = field(model, "application", "secret_hash");
  assert.strictEqual(hashed.kind, "string");
  assert.strictEqual(hashed.declaredType, "Hashed");
  assert.strictEqual(field(model, "application", "logo").kind, "webresource");
});

test("experimental and hand-typed members are skipped and reported", () => {
  const { model, report } = run();
  assert.strictEqual(maybeField(model, "application", "can_x"), undefined);
  assert.strictEqual(maybeField(model, "application", "plain"), undefined);
  const skipped = report.split("## Unknown type names")[0];
  assert.match(skipped, /## Skipped members/);
  assert.match(skipped, /can_x/);
  assert.match(skipped, /plain/);
});

test("unknown Types names fall back to the resolved kind and are reported", () => {
  const { model, report } = run();
  const f = field(model, "application", "weird");
  assert.strictEqual(f.kind, "string");
  assert.strictEqual(f.declaredType, "Fancy");
  const unknown = report.split("## Unknown type names")[1];
  assert.match(unknown, /Fancy/);
});

test("the Date type is unknown, not a datetime", () => {
  const { model, report } = run();
  const f = field(model, "application", "due_on");
  assert.strictEqual(f.kind, "string");
  assert.strictEqual(f.declaredType, "Date");
  assert.match(report.split("## Unknown type names")[1], /`Date`/);
});

test("optional reverse navigations are ignored", () => {
  const { model } = run();
  assert.strictEqual(maybeField(model, "application", "owns__device"), undefined);
});

test("writable follows the Write block", () => {
  const { model } = run();
  const role = entityOf(model, "role");
  assert.ok(role.fields.length > 0);
  assert.ok(role.fields.every((f) => f.writable === false));
  assert.strictEqual(field(model, "application", "organization").writable, true);
  assert.strictEqual(field(model, "application", "composition").writable, false);
});

test("entities are sorted and source is described", () => {
  const { model } = run();
  const names = model.entities.map((e) => e.name);
  assert.deepStrictEqual(names, [...names].sort());
  assert.strictEqual(model.version, 1);
  assert.strictEqual(model.source.package, "balena-sdk");
  assert.strictEqual(model.source.apiVersion, "v7");
});

test("colliding terraform names fail", () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "model-collide-"));
  const dts = path.join(dir, "collide.d.ts");
  fs.writeFileSync(
    dts,
    `type Types = { Integer: { Read: number; Write: number } };
interface A { Read: { id: Types['Integer']['Read'] }; Write: {} }
interface B { Read: { id: Types['Integer']['Read'] }; Write: {} }
export default interface $Model { Foo: A; foo: B }
`,
  );
  const result = run(dts);
  assert.strictEqual(result.status, 1);
  assert.match(result.stderr, /collision/);
});

test("output is deterministic", () => {
  assert.strictEqual(run().raw, run().raw);
});
