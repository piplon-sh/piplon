// Admin endpoints, behind the ADMIN_TOKEN secret: list probes, ban one,
// mark one official, verify the country of one.

import { AGENT_RE, sameSecret } from "./crypto";
import type { Env } from "./db";
import { fail, json, readLimited } from "./http";
import { isObject, parseStrict } from "./json";
import { formatInstant } from "./report";

export async function isAdmin(req: Request, env: Env): Promise<boolean> {
  const m = /^Bearer (\S+)$/.exec(req.headers.get("authorization") ?? "");
  if (!env.ADMIN_TOKEN || !m) return false;
  return sameSecret(m[1], env.ADMIN_TOKEN);
}

const at = (t: number | null) => (t === null ? null : formatInstant(t));

export async function listAgents(env: Env): Promise<Response> {
  const { results } = await env.DB.prepare(
    `SELECT id, city, country, country_seen, country_ok, official, banned, created, first_report, last_report, last_hour
       FROM agents ORDER BY created`,
  ).all<{
    id: string; city: string; country: string; country_seen: string | null; country_ok: number; official: number; banned: number; created: number;
    first_report: number | null; last_report: number | null; last_hour: number | null;
  }>();
  return json(
    {
      agents: results.map((a) => ({
        id: a.id, city: a.city, country: a.country, country_seen: a.country_seen, country_verified: a.country_ok === 1, official: a.official === 1, banned: a.banned === 1,
        created: at(a.created), first_report: at(a.first_report), last_report: at(a.last_report), last_hour: at(a.last_hour),
      })),
    },
    200,
    { "cache-control": "no-store" },
  );
}

export async function setFlag(req: Request, env: Env, id: string, action: string): Promise<Response> {
  if (!AGENT_RE.test(id)) return fail(404, "no such agent");
  let column: "banned" | "official" | "country_ok";
  let value: number;
  if (action === "ban" || action === "unban") {
    column = "banned";
    value = action === "ban" ? 1 : 0;
  } else if (action === "official") {
    column = "official";
    const body = await readLimited(req, 1024);
    let flag: unknown;
    try {
      const v = parseStrict(new TextDecoder().decode(body ?? new Uint8Array()));
      if (isObject(v) && v.entries.length === 1 && v.entries[0][0] === "official") flag = v.entries[0][1];
    } catch {
      // answered below
    }
    if (typeof flag !== "boolean") return fail(400, 'body must be {"official": true|false}', ["official"]);
    value = flag ? 1 : 0;
  } else if (action === "verify") {
    column = "country_ok";
    value = 1;
  } else {
    return fail(404, "no such admin action");
  }
  const row = await env.DB.prepare(`UPDATE agents SET ${column} = ? WHERE id = ? RETURNING id, official, banned, country_ok`)
    .bind(value, id)
    .first<{ id: string; official: number; banned: number; country_ok: number }>();
  if (!row) return fail(404, "no such agent");
  return json({ id: row.id, official: row.official === 1, banned: row.banned === 1, country_verified: row.country_ok === 1 }, 200, { "cache-control": "no-store" });
}
