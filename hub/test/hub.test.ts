import { describe, expect, it } from "vitest";
import { sha256Hex } from "../src/crypto";
import { ENROL_LIMIT, REPORT_LIMIT } from "../src/ingest";
import { resolvePlace } from "../src/places";
import { MAX_BYTES } from "../src/report";
import { Client, GOLDEN_HOUR, goldenText, newEnv, reportAt } from "./helpers";

const DAY = 86400;

describe("enroll", () => {
  it("returns an agent id and a token, and stores only its hash", async () => {
    const env = newEnv();
    const c = new Client(env);
    const r = await c.call("POST", "/v1/enroll", { body: '{"city": "Falkenstein", "country": "DE"}' });
    expect(r.status).toBe(201);
    expect(r.body.agent).toMatch(/^ag_[0-9a-f]{16}$/);
    expect(r.body.token).toMatch(/^pt_[A-Za-z0-9_-]{43}$/);
    const row = await env.DB.prepare("SELECT * FROM agents").first<any>();
    expect(row.token_hash).toBe(await sha256Hex(r.body.token));
    expect(JSON.stringify(row)).not.toContain(r.body.token);
    expect([row.lat, row.lon]).toEqual([50.5, 12.4]);
    const ip = await env.DB.prepare("SELECT ip_hash FROM enrolments").first<any>();
    expect(ip.ip_hash).toBe(await sha256Hex("salt203.0.113.7"));
  });

  it("refuses a bad city or country with the field", async () => {
    const c = new Client(newEnv());
    for (const [body, field] of [
      ['{"city": "10 rue de la Paix", "country": "FR"}', "city"],
      ['{"city": "Paris", "country": "fr"}', "country"],
      ['{"city": "Paris", "country": "QQ"}', "country"],
      ['{"city": "Paris"}', "country"],
      ['{"city": "Paris", "country": "FR", "street": "x"}', "street"],
    ]) {
      const r = await c.call("POST", "/v1/enroll", { body });
      expect(r.status, body).toBe(400);
      expect(r.body.fields).toContain(field);
    }
  });

  it(`allows ${ENROL_LIMIT} enrolments per address and day`, async () => {
    const c = new Client(newEnv());
    for (let i = 0; i < ENROL_LIMIT; i++) await c.enroll();
    expect((await c.call("POST", "/v1/enroll", { body: '{"city":"Paris","country":"FR"}' })).status).toBe(429);
    await c.enroll("Paris", "FR", "198.51.100.1");
    c.now += DAY + 1;
    await c.enroll();
  });
});

describe("reports", () => {
  it("accepts the golden report, then replaces the same hour", async () => {
    const env = newEnv();
    const c = new Client(env);
    const { token, agent } = await c.enroll();
    let r = await c.call("POST", "/v1/reports", { token, body: goldenText });
    expect(r.status).toBe(202);
    expect(r.body).toEqual({ accepted: true, replaced: false });
    r = await c.call("POST", "/v1/reports", {
      token,
      body: reportAt(GOLDEN_HOUR, (x) => {
        x.agent.city = "Munich";
        x.targets.pop();
      }),
    });
    expect(r.body).toEqual({ accepted: true, replaced: true });
    const n = await env.DB.prepare("SELECT COUNT(*) AS n FROM report_targets WHERE agent_id = ?").bind(agent).first<any>();
    expect(n.n).toBe(1);
    const a = await env.DB.prepare("SELECT city, country, lat, lon, first_report, last_hour FROM agents").first<any>();
    expect(a).toMatchObject({ city: "Munich", country: "DE", lat: 48.1, lon: 11.6, last_hour: GOLDEN_HOUR });
  });

  it("answers 401 without a known token", async () => {
    const c = new Client(newEnv());
    expect((await c.call("POST", "/v1/reports", { body: goldenText })).status).toBe(401);
    expect((await c.call("POST", "/v1/reports", { body: goldenText, token: "pt_" + "a".repeat(43) })).status).toBe(401);
    expect((await c.call("POST", "/v1/reports", { body: goldenText, token: "nope" })).status).toBe(401);
  });

  it("answers 403 to a banned probe", async () => {
    const env = newEnv();
    const c = new Client(env);
    const { token, agent } = await c.enroll();
    const admin = env.ADMIN_TOKEN!;
    expect((await c.call("POST", `/v1/admin/agents/${agent}/ban`, { token: admin })).body).toMatchObject({ banned: true });
    expect((await c.call("POST", "/v1/reports", { token, body: goldenText })).status).toBe(403);
    await c.call("POST", `/v1/admin/agents/${agent}/unban`, { token: admin });
    expect((await c.call("POST", "/v1/reports", { token, body: goldenText })).status).toBe(202);
  });

  it(`answers 429 past ${REPORT_LIMIT} reports in an hour`, async () => {
    const c = new Client(newEnv());
    const { token } = await c.enroll();
    for (let i = 0; i < REPORT_LIMIT; i++) {
      expect((await c.call("POST", "/v1/reports", { token, body: goldenText })).status).toBe(202);
    }
    expect((await c.call("POST", "/v1/reports", { token, body: goldenText })).status).toBe(429);
    c.now += 3601;
    expect((await c.call("POST", "/v1/reports", { token, body: goldenText })).status).toBe(202);
  });

  it("answers 400 with the fields, and 413 over 256 KiB", async () => {
    const c = new Client(newEnv());
    const { token } = await c.enroll();
    let r = await c.call("POST", "/v1/reports", { token, body: reportAt(GOLDEN_HOUR, (x) => { x.targets[0].ok = 11; x.agent.country = "de"; }) });
    expect(r.status).toBe(400);
    expect(r.body.fields.sort()).toEqual(["agent.country", "targets[0].ok"]);
    expect(r.body.error).toMatch(/^[^\n]+$/);
    r = await c.call("POST", "/v1/reports", { token, body: goldenText + " ".repeat(MAX_BYTES) });
    expect(r.status).toBe(413);
    r = await c.call("POST", "/v1/reports", { token, body: goldenText + "{}" });
    expect(r.status).toBe(400);
  });

  it("refuses an hour that is not over, or older than 7 days", async () => {
    const c = new Client(newEnv());
    const { token } = await c.enroll();
    c.now = GOLDEN_HOUR + 3600 - 301;
    expect((await c.call("POST", "/v1/reports", { token, body: goldenText })).body.fields).toEqual(["hour"]);
    c.now = GOLDEN_HOUR + 3600 - 300;
    expect((await c.call("POST", "/v1/reports", { token, body: goldenText })).status).toBe(202);
    c.now = GOLDEN_HOUR + 7 * DAY + 1;
    expect((await c.call("POST", "/v1/reports", { token, body: goldenText })).body.fields).toEqual(["hour"]);
  });
});

describe("visibility", () => {
  async function setup() {
    const env = newEnv();
    const c = new Client(env);
    const p = await c.enroll();
    expect((await c.call("POST", "/v1/reports", { token: p.token, body: goldenText })).status).toBe(202);
    const probes = async () => (await c.call("GET", "/v1/map.json")).body.probes as any[];
    return { env, c, p, probes };
  }

  it("hides a community probe for its first 24 h", async () => {
    const { c, p, probes } = await setup();
    expect(await probes()).toEqual([]);
    c.now += DAY;
    // The probe is now old enough, but its last report is 24 h old: it is
    // off the map, while its data counts in the dataset.
    expect(await probes()).toEqual([]);
    expect((await c.call("GET", "/v1/dataset.json")).body.rows).toHaveLength(2);
    await c.call("POST", "/v1/reports", { token: p.token, body: reportAt(GOLDEN_HOUR + DAY - 3600) });
    expect((await probes()).map((x) => x.city)).toEqual(["Frankfurt"]);
  });

  it("shows an official probe at once, and never a banned one", async () => {
    const { c, p, probes } = await setup();
    const admin = c.env.ADMIN_TOKEN!;
    const r = await c.call("POST", `/v1/admin/agents/${p.agent}/official`, { token: admin, body: '{"official": true}' });
    expect(r.body).toEqual({ id: p.agent, official: true, banned: false, country_verified: true });
    const map = await probes();
    expect(map).toHaveLength(1);
    expect(map[0]).toMatchObject({ id: p.agent.slice(3, 11), city: "Frankfurt", country: "DE", official: true, hour: "2026-12-14T10:00:00Z" });
    expect(map[0].targets).toEqual([
      { endpoint: "anthropic", model: "claude-sonnet-4-6", state: "errors", ttft_p50: 612, error_pct: 16.7 },
      { endpoint: "bedrock", model: "eu.anthropic.claude-sonnet-4-6", region: "eu-central-1", state: "ok", ttft_p50: 704, error_pct: 0 },
    ]);
    await c.call("POST", `/v1/admin/agents/${p.agent}/ban`, { token: admin });
    expect(await probes()).toEqual([]);
    expect((await c.call("GET", "/v1/dataset.json")).body.rows).toEqual([]);
    expect((await c.call("GET", "/v1/providers.json")).body.providers).toEqual([]);
  });
});

describe("read API", () => {
  it("summarises providers, incidents and the dataset", async () => {
    const env = newEnv();
    const c = new Client(env);
    const p = await c.enroll();
    await env.DB.prepare("UPDATE agents SET official = 1 WHERE id = ?").bind(p.agent).run();
    // An incident opens at 11:20 and stays open: the target is slow.
    await c.call("POST", "/v1/reports", { token: p.token, body: goldenText });
    c.now += 3600;
    const open = reportAt(GOLDEN_HOUR + 3600, (x) => {
      x.targets[0].ok = 12;
      delete x.targets[0].errors;
      x.targets[0].incidents = [{ state: "slow", opened: "2026-12-14T11:20:00Z" }];
    });
    expect((await c.call("POST", "/v1/reports", { token: p.token, body: open })).status).toBe(202);

    const map = (await c.call("GET", "/v1/map.json")).body;
    expect(map.probes[0].targets[0].state).toBe("slow");

    const prov = await c.call("GET", "/v1/providers.json");
    expect(prov.headers.get("cache-control")).toBe("public, max-age=60");
    const a = prov.body.providers[0];
    expect(a).toMatchObject({ endpoint: "anthropic", model: "claude-sonnet-4-6", status: "slow", ttft_p50_24h: 612, error_pct_24h: 8.3, cache_hit_pct_24h: 100, probes_count: 1 });
    expect(a.days).toHaveLength(90);
    expect(a.days[89]).toEqual({ date: "2026-12-14", probes: 24, ok: 22 });
    expect(prov.body.providers[1].region).toBe("eu-central-1");

    const inc = (await c.call("GET", "/v1/incidents.json")).body.incidents;
    expect(inc).toEqual([
      { when: "2026-12-14T11:20:00Z", endpoint: "anthropic", model: "claude-sonnet-4-6", city: "Frankfurt", country: "DE", state: "slow", opened: "2026-12-14T11:20:00Z", duration_s: c.now - (GOLDEN_HOUR + 3600 + 1200) },
      { when: "2026-12-14T10:23:00Z", endpoint: "anthropic", model: "claude-sonnet-4-6", city: "Frankfurt", country: "DE", state: "errors", opened: "2026-12-14T10:23:00Z", closed: "2026-12-14T10:41:00Z", duration_s: 18 * 60 },
    ]);

    // The incident closes in the next hour: the target is ok again.
    c.now += 3600;
    await c.call("POST", "/v1/reports", {
      token: p.token,
      body: reportAt(GOLDEN_HOUR + 7200, (x) => {
        x.targets[0].ok = 12;
        delete x.targets[0].errors;
        x.targets[0].incidents = [{ state: "slow", opened: "2026-12-14T11:20:00Z", closed: "2026-12-14T12:05:00Z" }];
      }),
    });
    expect((await c.call("GET", "/v1/map.json")).body.probes[0].targets[0].state).toBe("ok");
    expect((await c.call("GET", "/v1/incidents.json")).body.incidents[0]).toMatchObject({ closed: "2026-12-14T12:05:00Z", duration_s: 45 * 60 });

    const ds = await c.call("GET", "/v1/dataset.json");
    expect(ds.body.license).toBe("CC-BY-4.0");
    expect(ds.body.rows).toHaveLength(6);
    expect(ds.body.rows[0]).toMatchObject({ hour: "2026-12-14T10:00:00Z", city: "Frankfurt", errors: { overloaded: 2 }, ttft_p50: 612 });
    const csv = await c.call("GET", "/v1/dataset.csv");
    expect(csv.headers.get("link")).toBe('<https://creativecommons.org/licenses/by/4.0/>; rel="license"');
    const lines = (csv.body as string).trim().split("\r\n");
    expect(lines[0]).toBe("hour,probe,city,country,official,endpoint,model,region,scenario,probes,ok,errors,ttft_p50,ttft_p90,cache_expected,cache_hit");
    expect(lines[1]).toContain(',"{""overloaded"":2}",612,1048,12,12');
    expect(lines).toHaveLength(7);
  });
});

describe("admin", () => {
  it("wants the admin token", async () => {
    const env = newEnv();
    const c = new Client(env);
    const p = await c.enroll();
    expect((await c.call("GET", "/v1/admin/agents")).status).toBe(401);
    expect((await c.call("GET", "/v1/admin/agents", { token: "admin-secret-for-test" })).status).toBe(401);
    expect((await c.call("GET", "/v1/admin/agents", { token: p.token })).status).toBe(401);
    const r = await c.call("GET", "/v1/admin/agents", { token: env.ADMIN_TOKEN });
    expect(r.body.agents).toEqual([
      { id: p.agent, city: "Frankfurt", country: "DE", country_seen: null, country_verified: true, official: false, banned: false, created: expect.any(String), first_report: null, last_report: null, last_hour: null },
    ]);
    expect((await c.call("POST", "/v1/admin/agents/ag_0000000000000000/ban", { token: env.ADMIN_TOKEN })).status).toBe(404);
    expect((await c.call("POST", `/v1/admin/agents/${p.agent}/official`, { token: env.ADMIN_TOKEN, body: '{"official": 1}' })).status).toBe(400);
  });

  it("refuses every admin call when no ADMIN_TOKEN is set", async () => {
    const env = { ...newEnv(), ADMIN_TOKEN: undefined };
    const c = new Client(env);
    expect((await c.call("GET", "/v1/admin/agents", { token: "" })).status).toBe(401);
    expect((await c.call("GET", "/v1/admin/agents", { token: "undefined" })).status).toBe(401);
  });
});

describe("places", () => {
  it("finds a city by any spelling, else the country", () => {
    expect(resolvePlace("München", "DE")).toMatchObject({ precision: "city", lat: 48.1 });
    expect(resolvePlace("muenchen", "DE")).toMatchObject({ precision: "city" });
    expect(resolvePlace("Sao Paulo", "BR")).toMatchObject({ precision: "city", lat: -23.55 });
    expect(resolvePlace("Frankfurt am Main", "DE")).toMatchObject({ precision: "city" });
    expect(resolvePlace("Smallville", "US")).toMatchObject({ precision: "country" });
    expect(resolvePlace("Paris", "QQ")).toBeNull();
  });
});

describe("stateOf", () => {
  it("does not colour the map for one failure in an hour", async () => {
    const { stateOf } = await import("../src/read");
    const none = new Set<string>();
    expect(stateOf(12, 11, none)).toBe("ok");
    expect(stateOf(12, 10, none)).toBe("errors");
    expect(stateOf(12, 11, new Set(["errors"]))).toBe("errors");
    expect(stateOf(12, 0, none)).toBe("down");
    expect(stateOf(12, 12, new Set(["slow"]))).toBe("slow");
  });
});

describe("where a probe is", () => {
  it("takes the city and country Cloudflare saw when the probe gives none", async () => {
    const env = newEnv();
    const c = new Client(env);
    const r = await c.call("POST", "/v1/enroll", { body: "{}", cf: { city: "Nuremberg", country: "DE" } });
    expect(r.status).toBe(201);
    expect(r.body).toMatchObject({ city: "Nuremberg", country: "DE", detected: true, country_verified: true });
    const row = await env.DB.prepare("SELECT city, country, country_seen, country_ok, lat, lon FROM agents").first<any>();
    expect(row).toEqual({ city: "Nuremberg", country: "DE", country_seen: "DE", country_ok: 1, lat: 49.45, lon: 11.1 });
  });

  it("asks for a city when Cloudflare could not tell one", async () => {
    const c = new Client(newEnv());
    for (const cf of [undefined as Record<string, string> | undefined, { country: "DE" }, { city: "Nuremberg", country: "XX" }, { city: "12", country: "DE" }]) {
      const r = await c.call("POST", "/v1/enroll", { body: "{}", cf });
      expect(r.status, JSON.stringify(cf)).toBe(400);
      expect(r.body.error).toContain("set agent.city and agent.country");
    }
  });

  it("keeps a probe whose country is not where it enrolled from off the map until verified", async () => {
    const env = newEnv();
    const c = new Client(env);
    const r = await c.call("POST", "/v1/enroll", { body: '{"city":"Tokyo","country":"JP"}', cf: { city: "Paris", country: "FR" } });
    expect(r.status).toBe(201);
    expect(r.body).toMatchObject({ city: "Tokyo", country: "JP", detected: false, country_verified: false });
    await c.call("POST", "/v1/reports", { token: r.body.token, body: reportAt(GOLDEN_HOUR, (x) => {
      x.agent.city = "Tokyo";
      x.agent.country = "JP";
    }) });
    c.now += 2 * DAY;
    const ids = async () => (await c.call("GET", "/v1/map.json")).body.probes.map((p: any) => `ag_${p.id}`.slice(0, 11));
    await c.call("POST", "/v1/reports", { token: r.body.token, body: reportAt(c.now - 3600 - 60, (x) => {
      x.agent.city = "Tokyo";
      x.agent.country = "JP";
    }) });
    expect(await ids()).not.toContain(r.body.agent.slice(0, 11));
    const v = await c.call("POST", `/v1/admin/agents/${r.body.agent}/verify`, { token: "admin-secret-for-tests" });
    expect(v.body).toMatchObject({ id: r.body.agent, country_verified: true });
    expect(await ids()).toContain(r.body.agent.slice(0, 11));
  });

  it("verifies a country that matches, and one Cloudflare could not place", async () => {
    const c = new Client(newEnv());
    let r = await c.call("POST", "/v1/enroll", { body: '{"city":"Falkenstein","country":"DE"}', cf: { city: "Nuremberg", country: "DE" } });
    expect(r.body.country_verified).toBe(true);
    r = await c.call("POST", "/v1/enroll", { body: '{"city":"Falkenstein","country":"DE"}' });
    expect(r.body.country_verified).toBe(true);
  });

  it("refuses a report from another country than the one the probe joined in", async () => {
    const c = new Client(newEnv());
    const { token } = await c.enroll();
    const r = await c.call("POST", "/v1/reports", { token, body: reportAt(GOLDEN_HOUR, (x) => {
      x.agent.city = "Paris";
      x.agent.country = "FR";
    }) });
    expect(r.status).toBe(400);
    expect(r.body.fields).toEqual(["agent.country"]);
  });
});
