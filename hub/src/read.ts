// The read side: what the public API and the site show, computed from the
// reports of visible probes only.

import type { DB } from "./db";
import { formatInstant } from "./report";

const DAY = 86400;
const HOUR = 3600;

/** A probe is visible when it is not banned, and is official or, with its country verified, has reported for 24 h. */
export const VISIBLE = `a.banned = 0 AND (a.official = 1 OR (a.country_ok = 1 AND a.first_report IS NOT NULL AND a.first_report <= ?))`;

export type MapState = "ok" | "slow" | "cache_miss" | "errors" | "down";
export type Status = MapState | "no_data";
const SEVERITY: Status[] = ["no_data", "ok", "cache_miss", "slow", "errors", "down"];

export function worse(a: Status, b: Status): Status {
  return SEVERITY.indexOf(a) >= SEVERITY.indexOf(b) ? a : b;
}

export function targetKey(endpoint: string, model: string, region: string): string {
  return `${endpoint}|${model}|${region}`;
}

/**
 * The hub-side summary of one target for one hour: down when no probe
 * succeeded; errors while the probe has an errors or down incident open, or
 * when at least 2 probes and 5 % of them failed, so one failure out of 12
 * does not colour the map; else slow or cache_miss while the probe has such
 * an incident open.
 */
export function stateOf(probes: number, ok: number, open: Set<string>): MapState {
  if (ok === 0) return "down";
  const failed = probes - ok;
  if (open.has("errors") || open.has("down") || (failed >= 2 && failed / probes >= 0.05)) return "errors";
  if (open.has("slow")) return "slow";
  if (open.has("cache_miss")) return "cache_miss";
  return "ok";
}

const round1 = (x: number) => Math.round(x * 10) / 10;

export interface MapTarget {
  endpoint: string;
  model: string;
  region?: string;
  state: MapState;
  ttft_p50?: number;
  error_pct: number;
}

export interface MapProbe {
  id: string;
  city: string;
  country: string;
  lat: number;
  lon: number;
  official: boolean;
  hour: string;
  targets: MapTarget[];
}

interface IncidentGroup {
  agent_id: string;
  endpoint: string;
  model: string;
  region: string;
  scenario: string;
  state: string;
  opened: number;
  closed: number | null;
}

async function incidentGroups(db: DB, now: number): Promise<IncidentGroup[]> {
  const { results } = await db.prepare(
    `SELECT agent_id, endpoint, model, region, scenario, state, opened, MAX(closed) AS closed
       FROM report_incidents WHERE opened >= ?
      GROUP BY agent_id, endpoint, model, region, scenario, state, opened`,
  ).bind(now - 7 * DAY).all<IncidentGroup>();
  return results;
}

export async function mapProbes(db: DB, now: number): Promise<MapProbe[]> {
  const { results } = await db.prepare(
    `SELECT a.id, a.city, a.country, a.lat, a.lon, a.official, a.last_hour,
            t.endpoint, t.model, t.region, t.probes, t.ok, t.ttft_p50
       FROM agents a JOIN report_targets t ON t.agent_id = a.id AND t.hour = a.last_hour
      WHERE ${VISIBLE} AND a.last_report >= ? AND a.lat IS NOT NULL
      ORDER BY a.official DESC, a.city, a.id, t.endpoint, t.model, t.region, t.probes DESC`,
  ).bind(now - DAY, now - 2 * HOUR).all<{
    id: string; city: string; country: string; lat: number; lon: number; official: number; last_hour: number;
    endpoint: string; model: string; region: string; probes: number; ok: number; ttft_p50: number | null;
  }>();
  const open = new Map<string, Set<string>>();
  for (const g of await incidentGroups(db, now)) {
    if (g.closed !== null) continue;
    const k = `${g.agent_id}|${targetKey(g.endpoint, g.model, g.region)}`;
    if (!open.has(k)) open.set(k, new Set());
    open.get(k)!.add(g.state);
  }
  const probes = new Map<string, MapProbe>();
  // Several scenarios of one target add up; the TTFT is the one of the
  // scenario with the most probes, which comes first.
  const sums = new Map<string, { probes: number; ok: number; ttft: number | null }>();
  for (const r of results) {
    if (!probes.has(r.id)) {
      probes.set(r.id, {
        id: r.id.slice(3, 11), city: r.city, country: r.country, lat: r.lat, lon: r.lon,
        official: r.official === 1, hour: formatInstant(r.last_hour), targets: [],
      });
    }
    const k = `${r.id}|${targetKey(r.endpoint, r.model, r.region)}`;
    const s = sums.get(k);
    if (s) {
      s.probes += r.probes;
      s.ok += r.ok;
    } else {
      sums.set(k, { probes: r.probes, ok: r.ok, ttft: r.ttft_p50 });
    }
  }
  for (const [k, s] of sums) {
    const [id, endpoint, model, region] = k.split("|");
    const t: MapTarget = {
      endpoint, model,
      state: stateOf(s.probes, s.ok, open.get(k) ?? new Set()),
      error_pct: round1(((s.probes - s.ok) / s.probes) * 100),
    };
    if (region) t.region = region;
    if (s.ttft !== null) t.ttft_p50 = s.ttft;
    probes.get(id)!.targets.push(t);
  }
  return [...probes.values()];
}

export interface ProviderRow {
  endpoint: string;
  model: string;
  region?: string;
  status: Status;
  days: { date: string; probes: number; ok: number }[];
  ttft_p50_24h: number | null;
  error_pct_24h: number | null;
  cache_hit_pct_24h: number | null;
  probes_count: number;
}

function median(xs: number[]): number | null {
  if (xs.length === 0) return null;
  const s = [...xs].sort((a, b) => a - b);
  const m = Math.floor(s.length / 2);
  return s.length % 2 ? s[m] : Math.round((s[m - 1] + s[m]) / 2);
}

export function dayStart(t: number): number {
  return Math.floor(t / DAY) * DAY;
}

export async function providers(db: DB, now: number, probesOnMap?: MapProbe[]): Promise<ProviderRow[]> {
  const first = dayStart(now) - 89 * DAY;
  const { results: days } = await db.prepare(
    `SELECT t.endpoint, t.model, t.region, (t.hour / ${DAY}) * ${DAY} AS day,
            SUM(t.probes) AS probes, SUM(t.ok) AS ok
       FROM report_targets t JOIN agents a ON a.id = t.agent_id
      WHERE ${VISIBLE} AND t.hour >= ?
      GROUP BY t.endpoint, t.model, t.region, day`,
  ).bind(now - DAY, first).all<{ endpoint: string; model: string; region: string; day: number; probes: number; ok: number }>();
  const { results: recent } = await db.prepare(
    `SELECT t.agent_id, t.endpoint, t.model, t.region, t.probes, t.ok, t.ttft_p50, t.cache_expected, t.cache_hit
       FROM report_targets t JOIN agents a ON a.id = t.agent_id
      WHERE ${VISIBLE} AND t.hour >= ?`,
  ).bind(now - DAY, now - DAY).all<{
    agent_id: string; endpoint: string; model: string; region: string; probes: number; ok: number;
    ttft_p50: number | null; cache_expected: number | null; cache_hit: number | null;
  }>();
  const map = probesOnMap ?? (await mapProbes(db, now));

  const rows = new Map<string, ProviderRow & { _ttft: number[]; _p: number; _ok: number; _ce: number; _ch: number; _agents: Set<string> }>();
  const row = (endpoint: string, model: string, region: string) => {
    const k = targetKey(endpoint, model, region);
    let r = rows.get(k);
    if (!r) {
      r = {
        endpoint, model, ...(region ? { region } : {}), status: "no_data",
        days: Array.from({ length: 90 }, (_, i) => ({ date: formatInstant(first + i * DAY).slice(0, 10), probes: 0, ok: 0 })),
        ttft_p50_24h: null, error_pct_24h: null, cache_hit_pct_24h: null, probes_count: 0,
        _ttft: [], _p: 0, _ok: 0, _ce: 0, _ch: 0, _agents: new Set(),
      };
      rows.set(k, r);
    }
    return r;
  };
  for (const d of days) {
    const r = row(d.endpoint, d.model, d.region);
    const i = (d.day - first) / DAY;
    if (i >= 0 && i < 90) r.days[i] = { ...r.days[i], probes: d.probes, ok: d.ok };
  }
  for (const t of recent) {
    const r = row(t.endpoint, t.model, t.region);
    if (t.ttft_p50 !== null) r._ttft.push(t.ttft_p50);
    r._p += t.probes;
    r._ok += t.ok;
    r._ce += t.cache_expected ?? 0;
    r._ch += t.cache_hit ?? 0;
    r._agents.add(t.agent_id);
  }
  for (const p of map) {
    for (const t of p.targets) {
      const r = row(t.endpoint, t.model, t.region ?? "");
      r.status = worse(r.status, t.state);
    }
  }
  const out: ProviderRow[] = [];
  for (const r of rows.values()) {
    const { _ttft, _p, _ok, _ce, _ch, _agents, ...rest } = r;
    rest.ttft_p50_24h = median(_ttft);
    rest.error_pct_24h = _p > 0 ? round1(((_p - _ok) / _p) * 100) : null;
    rest.cache_hit_pct_24h = _ce > 0 ? round1((_ch / _ce) * 100) : null;
    rest.probes_count = _agents.size;
    out.push(rest);
  }
  out.sort((a, b) => targetKey(a.endpoint, a.model, a.region ?? "").localeCompare(targetKey(b.endpoint, b.model, b.region ?? "")));
  return out;
}

export interface IncidentRow {
  when: string;
  endpoint: string;
  model: string;
  region?: string;
  city: string;
  country: string;
  state: string;
  opened: string;
  closed?: string;
  duration_s: number;
}

export async function incidents(db: DB, now: number): Promise<IncidentRow[]> {
  const { results } = await db.prepare(
    `SELECT i.endpoint, i.model, i.region, i.state, i.opened, MAX(i.closed) AS closed,
            a.city, a.country, a.last_report, a.last_hour
       FROM report_incidents i JOIN agents a ON a.id = i.agent_id
      WHERE ${VISIBLE} AND i.opened >= ?
      GROUP BY i.agent_id, i.endpoint, i.model, i.region, i.scenario, i.state, i.opened
      ORDER BY i.opened DESC`,
  ).bind(now - DAY, now - 7 * DAY).all<{
    endpoint: string; model: string; region: string; state: string; opened: number; closed: number | null;
    city: string; country: string; last_report: number; last_hour: number;
  }>();
  return results.map((r) => {
    // An open incident lasts until now while its probe reports, else until
    // the end of the last hour the probe reported.
    const end = r.closed ?? (r.last_report >= now - 2 * HOUR ? now : Math.min(now, r.last_hour + HOUR));
    const row: IncidentRow = {
      when: formatInstant(r.opened), endpoint: r.endpoint, model: r.model,
      ...(r.region ? { region: r.region } : {}),
      city: r.city, country: r.country, state: r.state, opened: formatInstant(r.opened),
      ...(r.closed !== null ? { closed: formatInstant(r.closed) } : {}),
      duration_s: Math.max(0, end - r.opened),
    };
    return row;
  });
}

export interface DatasetRow {
  hour: string;
  probe: string;
  city: string;
  country: string;
  official: boolean;
  endpoint: string;
  model: string;
  region: string;
  scenario: string;
  probes: number;
  ok: number;
  errors: Record<string, number>;
  ttft_p50: number | null;
  ttft_p90: number | null;
  cache_expected: number | null;
  cache_hit: number | null;
}

export const DATASET_COLUMNS = [
  "hour", "probe", "city", "country", "official", "endpoint", "model", "region", "scenario",
  "probes", "ok", "errors", "ttft_p50", "ttft_p90", "cache_expected", "cache_hit",
] as const;

export async function dataset(db: DB, now: number): Promise<DatasetRow[]> {
  const { results } = await db.prepare(
    `SELECT t.*, a.city, a.country, a.official
       FROM report_targets t JOIN agents a ON a.id = t.agent_id
      WHERE ${VISIBLE} AND t.hour >= ?
      ORDER BY t.hour, t.agent_id, t.endpoint, t.model, t.region, t.scenario`,
  ).bind(now - DAY, dayStart(now) - 89 * DAY).all<Record<string, any>>();
  return results.map((r) => ({
    hour: formatInstant(r.hour), probe: String(r.agent_id).slice(3, 11), city: r.city, country: r.country,
    official: r.official === 1, endpoint: r.endpoint, model: r.model, region: r.region, scenario: r.scenario,
    probes: r.probes, ok: r.ok, errors: JSON.parse(r.errors), ttft_p50: r.ttft_p50, ttft_p90: r.ttft_p90,
    cache_expected: r.cache_expected, cache_hit: r.cache_hit,
  }));
}

function csvCell(v: unknown): string {
  const s = v === null || v === undefined ? "" : typeof v === "object" ? JSON.stringify(v) : String(v);
  return /[",\n\r]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
}

export function toCSV(rows: DatasetRow[]): string {
  const lines = [DATASET_COLUMNS.join(",")];
  for (const r of rows) lines.push(DATASET_COLUMNS.map((c) => csvCell(r[c])).join(","));
  return lines.join("\r\n") + "\r\n";
}

export interface RankingRow {
  endpoint: string;
  model: string;
  region?: string;
  success_pct: number;
  delta_pct: number | null;
  probes: number;
}

/** Share of successful probes over the last 7 days, and the change from the 7 days before. */
export async function ranking(db: DB, now: number): Promise<RankingRow[]> {
  const { results } = await db.prepare(
    `SELECT t.endpoint, t.model, t.region, (t.hour >= ?) AS this_week, SUM(t.probes) AS probes, SUM(t.ok) AS ok
       FROM report_targets t JOIN agents a ON a.id = t.agent_id
      WHERE ${VISIBLE} AND t.hour >= ?
      GROUP BY t.endpoint, t.model, t.region, this_week`,
  ).bind(now - 7 * DAY, now - DAY, now - 14 * DAY).all<{
    endpoint: string; model: string; region: string; this_week: number; probes: number; ok: number;
  }>();
  const cur = new Map<string, { probes: number; ok: number }>();
  const prev = new Map<string, { probes: number; ok: number }>();
  for (const r of results) (r.this_week ? cur : prev).set(targetKey(r.endpoint, r.model, r.region), r);
  const out: RankingRow[] = [];
  for (const [k, c] of cur) {
    if (c.probes === 0) continue;
    const [endpoint, model, region] = k.split("|");
    const pct = (c.ok / c.probes) * 100;
    const p = prev.get(k);
    out.push({
      endpoint, model, ...(region ? { region } : {}),
      success_pct: Math.round(pct * 100) / 100,
      delta_pct: p && p.probes > 0 ? Math.round((pct - (p.ok / p.probes) * 100) * 100) / 100 : null,
      probes: c.probes,
    });
  }
  return out.sort((a, b) => b.success_pct - a.success_pct || b.probes - a.probes);
}

export interface Stats {
  probes_on_map: number;
  reports_week: number;
  countries: number;
  last_report: number | null;
}

export async function stats(db: DB, now: number, map: MapProbe[]): Promise<Stats> {
  const r = await db.prepare(
    `SELECT COUNT(*) AS n, MAX(r.received) AS last FROM reports r JOIN agents a ON a.id = r.agent_id
      WHERE ${VISIBLE} AND r.received >= ?`,
  ).bind(now - DAY, now - 7 * DAY).first<{ n: number; last: number | null }>();
  return {
    probes_on_map: map.length,
    reports_week: r?.n ?? 0,
    countries: new Set(map.map((p) => p.country)).size,
    last_report: r?.last ?? null,
  };
}
