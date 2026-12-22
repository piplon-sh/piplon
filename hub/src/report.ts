// The report a probe sends, piplon.aggregate.v1, read exactly as
// internal/aggregate reads it in Go (Decode, then Validate): the same closed
// lists, the same patterns, the same limits. docs/AGENT.md is the contract.

import { JNumber, JSONError, isObject, parseStrict, type JValue } from "./json";

export const SCHEMA = "piplon.aggregate.v1";
export const ENDPOINTS = ["anthropic", "bedrock", "openai", "openrouter"];
export const ERROR_CLASSES = [
  "auth", "gone", "network", "other", "overloaded", "rate_limit", "reasoning_limit",
  "refused", "rejected", "server", "stream_cut", "timeout", "tool_call", "unexpected",
];
export const INCIDENT_STATES = ["cache_miss", "slow", "refused", "errors", "down", "gone"];

export const MAX_BYTES = 256 << 10;
export const MAX_TARGETS = 64;
export const MAX_INCIDENTS = 16;
const MAX_TTFT = 10 * 60 * 1000;

const versionRE = /^[0-9A-Za-z.+()-]{1,64}$/;
const cityRE = /^\p{L}[\p{L} .'-]{0,63}$/u;
const countryRE = /^[A-Z]{2}$/;
const modelRE = /^[A-Za-z0-9][A-Za-z0-9._:/@-]{0,127}$/;
const regionRE = /^[a-z]{2}(-[a-z]+)+-[0-9]$/;
const scenarioRE = /^[a-z][a-z0-9-]*-v[0-9]+$/;

export function validCity(s: string): boolean {
  return cityRE.test(s);
}
export function validCountry(s: string): boolean {
  return countryRE.test(s);
}

/** An instant to the nanosecond: whole seconds since the Unix epoch, plus nanoseconds. */
export interface Instant {
  sec: number;
  nsec: number;
}

export interface Report {
  schema: string;
  agent: { version: string; city: string; country: string };
  hour: Instant;
  targets: Target[];
}

export interface Target {
  endpoint: string;
  model: string;
  region: string;
  scenario: string;
  probes: number;
  ok: number;
  errors: Record<string, number>;
  ttft_ms: { p50: number; p90: number } | null;
  cache: { expected: number; hit: number } | null;
  incidents: Incident[];
}

export interface Incident {
  state: string;
  opened: Instant;
  closed: Instant | null;
}

export interface Problem {
  field: string;
  message: string;
}

export class InvalidReport extends Error {
  constructor(readonly problems: Problem[]) {
    super(problems.map((p) => (p.field ? `${p.field}: ${p.message}` : p.message)).join("; "));
  }
  get fields(): string[] {
    return [...new Set(this.problems.map((p) => p.field).filter((f) => f !== ""))];
  }
}

// ---- time --------------------------------------------------------------

const RFC3339 = /^([0-9]{4})-([0-9]{2})-([0-9]{2})T([0-9]{2}):([0-9]{2}):([0-9]{2})(?:\.([0-9]+))?(Z|[+-][0-9]{2}:[0-9]{2})$/;

function daysIn(month: number, year: number): number {
  if (month === 2) return year % 4 === 0 && (year % 100 !== 0 || year % 400 === 0) ? 29 : 28;
  return [31, 0, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31][month - 1];
}

/** Reads RFC 3339 as Go's time.Parse(time.RFC3339, …) does; null when Go would refuse it. */
export function parseRFC3339(s: string): Instant | null {
  const m = RFC3339.exec(s);
  if (!m) return null;
  const [y, mo, d, h, mi, se] = m.slice(1, 7).map(Number);
  if (mo < 1 || mo > 12 || d < 1 || d > daysIn(mo, y) || h > 23 || mi > 59 || se > 59) return null;
  let off = 0;
  if (m[8] !== "Z") {
    const oh = Number(m[8].slice(1, 3));
    const om = Number(m[8].slice(4, 6));
    if (oh > 23 || om > 59) return null;
    off = (oh * 3600 + om * 60) * (m[8][0] === "-" ? -1 : 1);
  }
  const date = new Date(0);
  date.setUTCFullYear(y, mo - 1, d);
  date.setUTCHours(h, mi, se, 0);
  const nsec = m[7] ? Number(m[7].slice(0, 9).padEnd(9, "0")) : 0;
  return { sec: date.getTime() / 1000 - off, nsec };
}

/** The zero time.Time of Go, 0001-01-01T00:00:00Z, in Unix seconds. */
const GO_ZERO = -62135596800;

export function formatInstant(t: Instant | number): string {
  const sec = typeof t === "number" ? t : t.sec;
  return new Date(sec * 1000).toISOString().replace(/\.\d{3}Z$/, "Z");
}

const before = (a: Instant, b: Instant) => a.sec < b.sec || (a.sec === b.sec && a.nsec < b.nsec);

// ---- decode ------------------------------------------------------------

type Kind =
  | { t: "string" }
  | { t: "int" }
  | { t: "time" }
  | { t: "ptrTime" }
  | { t: "struct"; fields: Record<string, Kind>; ptr?: boolean }
  | { t: "slice"; of: Kind }
  | { t: "map"; of: Kind };

const S: Kind = { t: "string" };
const I: Kind = { t: "int" };
const latency: Kind = { t: "struct", ptr: true, fields: { p50: I, p90: I } };
const cache: Kind = { t: "struct", ptr: true, fields: { expected: I, hit: I } };
const incident: Kind = { t: "struct", fields: { state: S, opened: { t: "time" }, closed: { t: "ptrTime" } } };
const target: Kind = {
  t: "struct",
  fields: {
    endpoint: S, model: S, region: S, scenario: S, probes: I, ok: I,
    errors: { t: "map", of: I }, ttft_ms: latency, cache, incidents: { t: "slice", of: incident },
  },
};
const reportKind: Kind = {
  t: "struct",
  fields: {
    schema: S,
    agent: { t: "struct", fields: { version: S, city: S, country: S } },
    hour: { t: "time" },
    targets: { t: "slice", of: target },
  },
};

function zero(k: Kind): unknown {
  switch (k.t) {
    case "string": return "";
    case "int": return 0;
    case "time": return { sec: GO_ZERO, nsec: 0 };
    case "ptrTime": return null;
    case "slice": return [];
    case "map": return {};
    case "struct": {
      if (k.ptr) return null;
      const o: Record<string, unknown> = {};
      for (const [n, f] of Object.entries(k.fields)) o[n] = zero(f);
      return o;
    }
  }
}

// Go matches a key to a field exactly, or else ignoring case.
function fieldName(key: string, fields: Record<string, Kind>): string | undefined {
  if (Object.hasOwn(fields, key)) return key;
  const lower = key.toLowerCase();
  return Object.keys(fields).find((n) => n.toLowerCase() === lower);
}

function join(path: string, name: string): string {
  return path === "" ? name : `${path}.${name}`;
}

function decodeValue(v: JValue, k: Kind, path: string, current: unknown, problems: Problem[]): unknown {
  const typeErr = (want: string) => {
    problems.push({ field: path, message: `cannot read ${describe(v)} as ${want}` });
    return current;
  };
  switch (k.t) {
    case "string":
      if (v === null) return current;
      return typeof v === "string" ? v : typeErr("a string");
    case "int": {
      if (v === null) return current;
      if (!(v instanceof JNumber)) return typeErr("an integer");
      if (!/^-?[0-9]+$/.test(v.text)) return typeErr("an integer");
      const n = Number(v.text);
      // Go reads into an int64; past what a double holds exactly, we refuse.
      if (!Number.isSafeInteger(n)) return typeErr("an integer in range");
      return n;
    }
    case "time":
    case "ptrTime": {
      if (v === null && k.t === "ptrTime") return null;
      const t = typeof v === "string" ? parseRFC3339(v) : null;
      if (!t) {
        problems.push({ field: path, message: "not an RFC 3339 time" });
        return current;
      }
      return t;
    }
    case "slice": {
      if (v === null) return [];
      if (!Array.isArray(v)) return typeErr("an array");
      return v.map((item, i) => decodeValue(item, k.of, `${path}[${i}]`, zero(k.of), problems));
    }
    case "map": {
      if (v === null) return {};
      if (!isObject(v)) return typeErr("an object");
      const out: Record<string, number> = (current as Record<string, number>) ?? {};
      for (const [key, item] of v.entries) {
        out[key] = decodeValue(item, k.of, join(path, key), 0, problems) as number;
      }
      return out;
    }
    case "struct": {
      if (v === null) return k.ptr ? null : current;
      if (!isObject(v)) return typeErr("an object");
      let obj = current as Record<string, unknown> | null;
      if (obj === null) obj = zero({ ...k, ptr: false }) as Record<string, unknown>;
      for (const [key, item] of v.entries) {
        const name = fieldName(key, k.fields);
        if (name === undefined) {
          problems.push({ field: join(path, key), message: `unknown field "${key}"` });
          continue;
        }
        obj[name] = decodeValue(item, k.fields[name], join(path, name), obj[name], problems);
      }
      return obj;
    }
  }
}

function describe(v: JValue): string {
  if (v === null) return "null";
  if (typeof v === "string") return "a string";
  if (typeof v === "boolean") return "a boolean";
  if (v instanceof JNumber) return `number ${v.text}`;
  if (Array.isArray(v)) return "an array";
  return "an object";
}

/**
 * Reads one report from the raw body and validates it, as aggregate.Decode
 * does. Throws InvalidReport with every field that breaks a rule.
 */
export function decodeReport(body: Uint8Array): Report {
  if (body.length > MAX_BYTES) {
    throw new InvalidReport([{ field: "", message: `over ${MAX_BYTES} bytes` }]);
  }
  const text = new TextDecoder("utf-8", { fatal: false, ignoreBOM: true }).decode(body);
  let root: JValue;
  try {
    root = parseStrict(text);
  } catch (e) {
    const msg = e instanceof JSONError ? e.message : String(e);
    throw new InvalidReport([{ field: "", message: msg.includes("after the value") ? "data after the report" : msg }]);
  }
  const problems: Problem[] = [];
  const rep = decodeValue(root, reportKind, "", zero(reportKind), problems) as Report;
  if (problems.length > 0) throw new InvalidReport(problems);
  validate(rep);
  return rep;
}

/** Checks every rule of the contract, as Report.Validate does. */
export function validate(r: Report): void {
  const problems: Problem[] = [];
  const bad = (field: string, message: string) => problems.push({ field, message });
  if (r.schema !== SCHEMA) bad("schema", `${JSON.stringify(r.schema)}, want "${SCHEMA}"`);
  if (!versionRE.test(r.agent.version)) bad("agent.version", `${JSON.stringify(r.agent.version)} is not a version`);
  if (!cityRE.test(r.agent.city)) bad("agent.city", `${JSON.stringify(r.agent.city)} is not a city name`);
  if (!countryRE.test(r.agent.country)) {
    bad("agent.country", `${JSON.stringify(r.agent.country)} is not an ISO 3166-1 alpha-2 code`);
  }
  const hour = r.hour;
  if (hour.sec === GO_ZERO && hour.nsec === 0 || hour.nsec !== 0 || ((hour.sec % 3600) + 3600) % 3600 !== 0) {
    bad("hour", `${formatInstant(hour)} is not the start of an hour`);
  }
  if (r.targets.length === 0) bad("targets", "none");
  else if (r.targets.length > MAX_TARGETS) bad("targets", `${r.targets.length}, at most ${MAX_TARGETS}`);
  const seen = new Map<string, number>();
  r.targets.forEach((t, i) => {
    const f = `targets[${i}]`;
    const key = [t.endpoint, t.model, t.region, t.scenario].join("\x00");
    const j = seen.get(key);
    if (j !== undefined) bad(f, `the same endpoint, model, region and scenario as targets[${j}]`);
    seen.set(key, i);
    validateTarget(t, f, hour, bad);
  });
  if (problems.length > 0) throw new InvalidReport(problems);
}

function validateTarget(t: Target, f: string, hour: Instant, bad: (field: string, message: string) => void) {
  if (!ENDPOINTS.includes(t.endpoint)) bad(`${f}.endpoint`, `${JSON.stringify(t.endpoint)} is not a public endpoint`);
  if (!modelRE.test(t.model) || t.model.includes("://")) {
    bad(`${f}.model`, `${JSON.stringify(t.model)} is not a model name`);
  } else if (t.model.startsWith("ft:") || t.model.includes("arn:")) {
    bad(`${f}.model`, `${JSON.stringify(t.model)} names a private model`);
  }
  if (t.endpoint === "bedrock" && !regionRE.test(t.region)) {
    bad(`${f}.region`, `${JSON.stringify(t.region)} is not a cloud region`);
  } else if (t.endpoint !== "bedrock" && t.region !== "") {
    bad(`${f}.region`, `set for endpoint ${JSON.stringify(t.endpoint)}, which has none`);
  }
  if (!scenarioRE.test(t.scenario)) bad(`${f}.scenario`, `${JSON.stringify(t.scenario)} is not a scenario id`);
  if (t.probes < 1) bad(`${f}.probes`, `${t.probes}, at least 1`);
  let failed = 0;
  for (const [cls, n] of Object.entries(t.errors)) {
    if (!ERROR_CLASSES.includes(cls)) bad(`${f}.errors`, `${JSON.stringify(cls)} is not an error class`);
    if (n < 1) bad(`${f}.errors.${cls}`, `${n}, at least 1 or left out`);
    failed += n;
  }
  if (t.ok < 0 || t.ok + failed !== t.probes) {
    bad(`${f}.ok`, `${t.ok} ok and ${failed} failed do not add up to ${t.probes} probes`);
  }
  const l = t.ttft_ms;
  if (l && (l.p50 < 0 || l.p50 > l.p90 || l.p90 > MAX_TTFT)) {
    bad(`${f}.ttft_ms`, `p50 ${l.p50} and p90 ${l.p90} are not 0 <= p50 <= p90 <= ${MAX_TTFT}`);
  }
  const c = t.cache;
  if (c && (c.hit < 0 || c.hit > c.expected || c.expected > t.probes)) {
    bad(`${f}.cache`, `hit ${c.hit} of expected ${c.expected} is not 0 <= hit <= expected <= probes`);
  }
  if (t.incidents.length > MAX_INCIDENTS) bad(`${f}.incidents`, `${t.incidents.length}, at most ${MAX_INCIDENTS}`);
  const end: Instant = { sec: hour.sec + 3600, nsec: hour.nsec };
  const inHour = (at: Instant) => !before(at, hour) && before(at, end);
  t.incidents.forEach((inc, i) => {
    const g = `${f}.incidents[${i}]`;
    if (!INCIDENT_STATES.includes(inc.state)) bad(`${g}.state`, `${JSON.stringify(inc.state)} is not an incident state`);
    if (inc.closed === null && !inHour(inc.opened)) bad(`${g}.opened`, "an open incident must open in the hour");
    else if (inc.closed !== null && !inHour(inc.closed)) bad(`${g}.closed`, "not in the hour");
    else if (inc.closed !== null && before(inc.closed, inc.opened)) bad(`${g}.closed`, "before it opened");
  });
}
