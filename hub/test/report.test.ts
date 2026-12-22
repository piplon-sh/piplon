import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { parseStrict } from "../src/json";
import { InvalidReport, MAX_BYTES, MAX_TARGETS, decodeReport, parseRFC3339 } from "../src/report";

// The golden report of internal/aggregate: the hub reads exactly what the Go
// side writes.
export const golden = readFileSync(join(import.meta.dirname, "..", "..", "internal", "aggregate", "testdata", "report.golden.json"));
const enc = new TextEncoder();

// example() of aggregate_test.go, as JSON.
function example(): any {
  return JSON.parse(golden.toString("utf8"));
}

function fieldsOf(body: Uint8Array | string): string[] | null {
  try {
    decodeReport(typeof body === "string" ? enc.encode(body) : body);
    return null;
  } catch (e) {
    if (e instanceof InvalidReport) return e.fields.length ? e.fields : [""];
    throw e;
  }
}

describe("decodeReport", () => {
  it("accepts the golden report", () => {
    const rep = decodeReport(golden);
    expect(rep.agent).toEqual({ version: "0.2.0", city: "Frankfurt", country: "DE" });
    expect(rep.hour).toEqual(parseRFC3339("2026-12-14T10:00:00Z"));
    expect(rep.targets).toHaveLength(2);
    expect(rep.targets[1].region).toBe("eu-central-1");
    expect(rep.targets[0].incidents[0].closed).not.toBeNull();
  });

  // Every case of TestValidate in internal/aggregate/aggregate_test.go.
  const cases: [string, (r: any) => void, string][] = [
    ["example", () => {}, ""],
    ["no cache expected", (r) => { r.targets[0].cache = null; }, ""],
    ["no TTFT", (r) => { r.targets[0].ttft_ms = null; r.targets[0].ok = 0; r.targets[0].errors = { timeout: 12 }; }, ""],
    ["incident still open", (r) => { delete r.targets[0].incidents[0].closed; }, ""],
    ["incident opened the hour before", (r) => { r.targets[0].incidents[0].opened = "2026-12-14T09:50:00Z"; }, ""],
    ["other schema", (r) => { r.schema = "piplon.aggregate.v0"; }, "schema"],
    ["city with digits", (r) => { r.agent.city = "10 rue de la Paix"; }, "agent.city"],
    ["lower-case country", (r) => { r.agent.country = "de"; }, "agent.country"],
    ["hour not on the hour", (r) => { r.hour = "2026-12-14T10:05:00Z"; }, "hour"],
    ["no target", (r) => { r.targets = null; }, "targets"],
    ["too many targets", (r) => {
      while (r.targets.length <= MAX_TARGETS) {
        r.targets.push({ ...r.targets[0], model: "claude-" + "x".repeat(r.targets.length) });
      }
    }, "targets"],
    ["duplicate target", (r) => { r.targets[1] = r.targets[0]; }, "targets[1]"],
    ["private host", (r) => { r.targets[0].endpoint = "vllm.internal.example"; }, "targets[0].endpoint"],
    ["URL as model", (r) => { r.targets[0].model = "https://llm.example.com/v1"; }, "targets[0].model"],
    ["fine-tuned model", (r) => { r.targets[0].model = "ft:gpt-4o-mini:acme-corp::abc123"; }, "targets[0].model"],
    ["ARN as model", (r) => { r.targets[1].model = "arn:aws:bedrock:eu-central-1:123456789012:inference-profile/x"; }, "targets[1].model"],
    ["bedrock without region", (r) => { delete r.targets[1].region; }, "targets[1].region"],
    ["region off bedrock", (r) => { r.targets[0].region = "eu-central-1"; }, "targets[0].region"],
    ["bad scenario", (r) => { r.targets[0].scenario = "my secret test"; }, "targets[0].scenario"],
    ["no probe", (r) => { r.targets[1].probes = 0; r.targets[1].ok = 0; }, "targets[1].probes"],
    ["unknown error class", (r) => { r.targets[0].errors = { "invalid x-api-key sk-ant-…": 2 }; }, "targets[0].errors"],
    ["zero error count", (r) => { r.targets[1].errors = { timeout: 0 }; }, "targets[1].errors.timeout"],
    ["counts do not add up", (r) => { r.targets[0].ok = 11; }, "targets[0].ok"],
    ["p50 over p90", (r) => { r.targets[0].ttft_ms.p50 = 2000; }, "targets[0].ttft_ms"],
    ["more hits than expected", (r) => { r.targets[0].cache.hit = 13; }, "targets[0].cache"],
    ["unknown incident state", (r) => { r.targets[0].incidents[0].state = "ok"; }, "targets[0].incidents[0].state"],
    ["incident closed later", (r) => { r.targets[0].incidents[0].closed = "2026-12-14T11:00:00Z"; }, "targets[0].incidents[0].closed"],
    ["open incident from before", (r) => {
      r.targets[0].incidents[0].opened = "2026-12-14T09:50:00Z";
      delete r.targets[0].incidents[0].closed;
    }, "targets[0].incidents[0].opened"],
    ["closed before opened", (r) => { r.targets[0].incidents[0].opened = "2026-12-14T10:50:00Z"; }, "targets[0].incidents[0].closed"],
  ];
  for (const [name, change, field] of cases) {
    it(`validate: ${name}`, () => {
      const r = example();
      change(r);
      const got = fieldsOf(JSON.stringify(r));
      if (field === "") expect(got).toBeNull();
      else expect(got).toContain(field);
    });
  }

  // Every case of TestDecodeRefuses.
  const good = golden.toString("utf8");
  const refused: [string, string][] = [
    ["unknown field", good.replace(`"probes": 12,`, `"probes": 12, "prompt": "hello",`)],
    ["unknown agent field", good.replace(`"city": "Frankfurt",`, `"city": "Frankfurt", "ip": "203.0.113.7",`)],
    ["trailing data", good + "{}"],
    ["time without zone", good.replace(`"2026-12-14T10:00:00Z"`, `"2026-12-14 10:00"`)],
    ["too large", good + " ".repeat(MAX_BYTES)],
    ["not JSON", "schema=piplon.aggregate.v1"],
  ];
  for (const [name, body] of refused) {
    it(`refuses: ${name}`, () => {
      expect(fieldsOf(body)).not.toBeNull();
    });
  }

  it("names the unknown field", () => {
    expect(fieldsOf(good.replace(`"probes": 12,`, `"probes": 12, "prompt": "hello",`))).toEqual(["targets[0].prompt"]);
    expect(fieldsOf(good.replace(`"city": "Frankfurt",`, `"city": "Frankfurt", "ip": "203.0.113.7",`))).toEqual(["agent.ip"]);
  });

  it("refuses what Go's encoding/json refuses", () => {
    expect(fieldsOf(good.replace(`"probes": 12,`, `"probes": 12.0,`))).toEqual(["targets[0].probes"]);
    expect(fieldsOf(good.replace(`"probes": 12,`, `"probes": 1.2e1,`))).toEqual(["targets[0].probes"]);
    expect(fieldsOf(good.replace(`"probes": 12,`, `"probes": "12",`))).toEqual(["targets[0].probes"]);
    expect(fieldsOf(good.replace(`"2026-12-14T10:00:00Z"`, "null"))).toEqual(["hour"]);
    expect(fieldsOf(good.replace(`"2026-12-14T10:00:00Z"`, `"2026-12-14T10:00:00z"`))).toEqual(["hour"]);
    expect(fieldsOf(good + "\n\t ")).toBeNull();
  });

  it("matches keys as Go does, ignoring case", () => {
    expect(fieldsOf(good.replace(`"schema":`, `"Schema":`))).toBeNull();
  });

  it("reads times with an offset and fractions as Go does", () => {
    expect(fieldsOf(good.replace(`"2026-12-14T10:00:00Z"`, `"2026-12-14T11:00:00+01:00"`))).toBeNull();
    expect(fieldsOf(good.replace(`"2026-12-14T10:00:00Z"`, `"2026-12-14T10:00:00.000000001Z"`))).toEqual(["hour"]);
    expect(parseRFC3339("2026-02-29T00:00:00Z")).toBeNull();
    expect(parseRFC3339("2028-02-29T00:00:00Z")).not.toBeNull();
  });

  it("accepts a city in any script and refuses digits", () => {
    for (const city of ["São Paulo", "Москва", "東京", "Xi'an", "St. Louis"]) {
      const r = example();
      r.agent.city = city;
      expect(fieldsOf(JSON.stringify(r)), city).toBeNull();
    }
  });
});

describe("parseStrict", () => {
  it("keeps the text of numbers and refuses what JSON refuses", () => {
    expect(() => parseStrict("01")).toThrow();
    expect(() => parseStrict("[1,]")).toThrow();
    expect(() => parseStrict('{"a":1}}')).toThrow();
    expect(() => parseStrict('"a\u0001"')).toThrow();
    expect(parseStrict('"\\ud83d\\ude00"')).toBe("😀");
    expect(parseStrict('"\\ud83d"')).toBe("\ufffd");
  });
});
