import { readFileSync } from "node:fs";
import { join } from "node:path";
import { handle, type Env } from "../src/index";
import { parseRFC3339 } from "../src/report";
import { FakeD1 } from "./d1";

export const goldenText = readFileSync(
  join(import.meta.dirname, "..", "..", "internal", "aggregate", "testdata", "report.golden.json"),
  "utf8",
);
export const GOLDEN_HOUR = parseRFC3339("2026-12-14T10:00:00Z")!.sec;

export function newEnv(): Env & { DB: FakeD1 } {
  return { DB: new FakeD1(), ADMIN_TOKEN: "admin-secret-for-tests", IP_SALT: "salt" };
}

export class Client {
  constructor(
    readonly env: Env,
    public now = GOLDEN_HOUR + 3600 + 60,
  ) {}
  async call(method: string, path: string, opts: { body?: string; token?: string; ip?: string; cf?: Record<string, string> } = {}) {
    const headers: Record<string, string> = { "cf-connecting-ip": opts.ip ?? "203.0.113.7" };
    if (opts.token) headers.authorization = `Bearer ${opts.token}`;
    const req = new Request(`https://piplon.sh${path}`, { method, headers, body: opts.body });
    // What Cloudflare adds to a request in production: where it came from.
    if (opts.cf) Object.defineProperty(req, "cf", { value: opts.cf });
    const res = await handle(req, this.env, this.now);
    const text = await res.text();
    let body: any = text;
    try {
      body = JSON.parse(text);
    } catch {
      // not JSON
    }
    return { status: res.status, body, headers: res.headers };
  }
  async enroll(city = "Frankfurt", country = "DE", ip?: string) {
    const r = await this.call("POST", "/v1/enroll", { body: JSON.stringify({ city, country }), ip });
    if (r.status !== 201) throw new Error(`enroll: ${r.status} ${JSON.stringify(r.body)}`);
    return r.body as { agent: string; token: string };
  }
}

/** The golden report moved to another hour, with its incident times moved alike. */
export function reportAt(hour: number, change?: (r: any) => void): string {
  const r = JSON.parse(goldenText);
  const shift = (s: string) => new Date((parseRFC3339(s)!.sec - GOLDEN_HOUR + hour) * 1000).toISOString().replace(".000Z", "Z");
  r.hour = shift(r.hour);
  for (const t of r.targets) for (const i of t.incidents ?? []) {
    i.opened = shift(i.opened);
    if (i.closed) i.closed = shift(i.closed);
  }
  change?.(r);
  return JSON.stringify(r);
}
