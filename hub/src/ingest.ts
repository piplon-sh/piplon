// The write side: a probe enrols once, then sends one report per hour.

import { AGENT_RE, TOKEN_RE, newAgentId, newToken, sha256Hex } from "./crypto";
import type { DB, Env, Stmt } from "./db";
import { fail, json, readLimited } from "./http";
import { JSONError, isObject, parseStrict } from "./json";
import { knownCountry, resolvePlace } from "./places";
import { InvalidReport, MAX_BYTES, decodeReport, validCity, validCountry, type Report } from "./report";

export const ENROL_LIMIT = 5; // per client IP and 24 h
export const REPORT_LIMIT = 30; // per probe and hour
const DAY = 86400;
const HOUR = 3600;

export async function enroll(req: Request, env: Env, now: number): Promise<Response> {
  if (!env.IP_SALT) return fail(503, "the hub has no IP_SALT set");
  const body = await readLimited(req, 1024);
  if (body === null) return fail(413, "body over 1024 bytes");
  let city: unknown, country: unknown;
  try {
    const v = parseStrict(new TextDecoder().decode(body));
    if (!isObject(v)) return fail(400, "body is not a json object", []);
    for (const [k, val] of v.entries) {
      if (k === "city") city = val;
      else if (k === "country") country = val;
      else return fail(400, `unknown field "${k}"`, [k]);
    }
  } catch (e) {
    if (e instanceof JSONError) return fail(400, `body is not json: ${e.message}`, []);
    throw e;
  }
  // The country Cloudflare places the request in, from its address. The
  // address itself is never kept.
  const seen = whereFrom(req);
  const detected = city === undefined && country === undefined;
  if (detected) {
    if (!seen.city || !validCity(seen.city) || !seen.country || !validCountry(seen.country) || !knownCountry(seen.country)) {
      return fail(400, "the hub could not tell the city of this host: set agent.city and agent.country", ["city", "country"]);
    }
    city = seen.city;
    country = seen.country;
  }
  const fields: string[] = [];
  if (typeof city !== "string" || !validCity(city)) fields.push("city");
  if (typeof country !== "string" || !validCountry(country) || !knownCountry(country)) fields.push("country");
  if (fields.length > 0) return fail(400, `bad ${fields.join(" and ")}`, fields);
  // A country that differs from where the request came from keeps the probe
  // off the public map until an admin verifies it. Without a country seen
  // (a request Cloudflare could not place), there is nothing to compare.
  const countryOK = seen.country === undefined || seen.country === country;

  const ip = req.headers.get("cf-connecting-ip") ?? "";
  const ipHash = await sha256Hex(env.IP_SALT + ip);
  await env.DB.prepare("DELETE FROM enrolments WHERE at < ?").bind(now - 2 * DAY).run();
  const count = await env.DB.prepare("SELECT COUNT(*) AS n FROM enrolments WHERE ip_hash = ? AND at > ?")
    .bind(ipHash, now - DAY)
    .first<{ n: number }>();
  if ((count?.n ?? 0) >= ENROL_LIMIT) return fail(429, `${ENROL_LIMIT} enrolments from this address in 24 h, try tomorrow`);

  const id = newAgentId();
  const token = newToken();
  const place = resolvePlace(city as string, country as string);
  await env.DB.batch([
    env.DB.prepare(
      `INSERT INTO agents (id, token_hash, city, country, lat, lon, created, country_seen, country_ok)
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
    ).bind(id, await sha256Hex(token), city, country, place?.lat ?? null, place?.lon ?? null, now,
      seen.country ?? null, countryOK ? 1 : 0),
    env.DB.prepare("INSERT INTO enrolments (ip_hash, at) VALUES (?, ?)").bind(ipHash, now),
  ]);
  return json(
    { agent: id, token, city, country, detected, country_verified: countryOK },
    201,
    { "cache-control": "no-store" },
  );
}

/** The city and country Cloudflare places a request in, when it can. */
function whereFrom(req: Request): { city?: string; country?: string } {
  const cf = (req as Request & { cf?: { city?: unknown; country?: unknown } }).cf;
  const str = (v: unknown) => (typeof v === "string" && v !== "" && v !== "XX" && v !== "T1" ? v : undefined);
  return { city: str(cf?.city), country: str(cf?.country) };
}

interface AgentRow {
  id: string;
  banned: number;
  country: string;
}

export async function agentFor(db: DB, req: Request): Promise<AgentRow | null> {
  const m = /^Bearer (\S+)$/.exec(req.headers.get("authorization") ?? "");
  if (!m || !TOKEN_RE.test(m[1])) return null;
  const row = await db.prepare("SELECT id, banned, country FROM agents WHERE token_hash = ?")
    .bind(await sha256Hex(m[1]))
    .first<AgentRow>();
  return row && AGENT_RE.test(row.id) ? row : null;
}

export async function report(req: Request, env: Env, now: number): Promise<Response> {
  const agent = await agentFor(env.DB, req);
  if (!agent) return fail(401, "missing or unknown token");
  if (agent.banned) return fail(403, "this probe is banned from the map");

  await env.DB.prepare("DELETE FROM report_attempts WHERE agent_id = ? AND at < ?").bind(agent.id, now - 2 * HOUR).run();
  const count = await env.DB.prepare("SELECT COUNT(*) AS n FROM report_attempts WHERE agent_id = ? AND at > ?")
    .bind(agent.id, now - HOUR)
    .first<{ n: number }>();
  if ((count?.n ?? 0) >= REPORT_LIMIT) return fail(429, `more than ${REPORT_LIMIT} reports in an hour`);
  await env.DB.prepare("INSERT INTO report_attempts (agent_id, at) VALUES (?, ?)").bind(agent.id, now).run();

  const body = await readLimited(req, MAX_BYTES);
  if (body === null) return fail(413, `report over ${MAX_BYTES} bytes`);
  let rep: Report;
  try {
    rep = decodeReport(body);
  } catch (e) {
    if (e instanceof InvalidReport) return fail(400, e.message, e.fields);
    throw e;
  }
  if (rep.agent.country !== agent.country) {
    return fail(400, `agent.country: this probe joined in ${agent.country}; join again to report from another country`, ["agent.country"]);
  }
  const hour = rep.hour.sec;
  if (hour + HOUR > now + 5 * 60) return fail(400, "hour: the hour is not over yet", ["hour"]);
  if (hour < now - 7 * DAY) return fail(400, "hour: older than 7 days", ["hour"]);

  const existing = await env.DB.prepare("SELECT 1 AS x FROM reports WHERE agent_id = ? AND hour = ?")
    .bind(agent.id, hour)
    .first();
  await env.DB.batch(storeStatements(env.DB, agent.id, rep, new TextDecoder().decode(body), now));
  return json({ accepted: true, replaced: existing !== null }, 202, { "cache-control": "no-store" });
}

function storeStatements(db: DB, id: string, rep: Report, body: string, now: number): Stmt[] {
  const hour = rep.hour.sec;
  const place = resolvePlace(rep.agent.city, rep.agent.country);
  const out: Stmt[] = [
    db.prepare("DELETE FROM report_targets WHERE agent_id = ? AND hour = ?").bind(id, hour),
    db.prepare("DELETE FROM report_incidents WHERE agent_id = ? AND hour = ?").bind(id, hour),
    db.prepare(
      "INSERT OR REPLACE INTO reports (agent_id, hour, received, version, body) VALUES (?, ?, ?, ?, ?)",
    ).bind(id, hour, now, rep.agent.version, body),
  ];
  for (const t of rep.targets) {
    out.push(
      db.prepare(
        `INSERT INTO report_targets (agent_id, hour, endpoint, model, region, scenario, probes, ok, errors,
           ttft_p50, ttft_p90, cache_expected, cache_hit) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
      ).bind(
        id, hour, t.endpoint, t.model, t.region, t.scenario, t.probes, t.ok, JSON.stringify(t.errors),
        t.ttft_ms?.p50 ?? null, t.ttft_ms?.p90 ?? null, t.cache?.expected ?? null, t.cache?.hit ?? null,
      ),
    );
    for (const inc of t.incidents) {
      out.push(
        db.prepare(
          `INSERT INTO report_incidents (agent_id, hour, endpoint, model, region, scenario, state, opened, closed)
           VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
        ).bind(id, hour, t.endpoint, t.model, t.region, t.scenario, inc.state, inc.opened.sec, inc.closed?.sec ?? null),
      );
    }
  }
  out.push(
    db.prepare(
      `UPDATE agents SET city = ?, country = ?, lat = ?, lon = ?,
         first_report = COALESCE(first_report, ?), last_report = ?,
         last_hour = MAX(COALESCE(last_hour, 0), ?) WHERE id = ?`,
    ).bind(rep.agent.city, rep.agent.country, place?.lat ?? null, place?.lon ?? null, now, now, hour, id),
  );
  return out;
}
