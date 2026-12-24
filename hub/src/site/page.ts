// The status page of piplon.sh, rendered on the server from the same
// queries as the read API. One page, cards in a single column.

import type { DB } from "../db";
import {
  incidents, mapProbes, providers, ranking, stats, targetKey,
  type IncidentRow, type MapProbe, type ProviderRow, type RankingRow, type Stats, type Status,
} from "../read";
import { renderMap } from "./map";
import { MARK } from "./mark";
import { CSS, TOOLTIP_JS } from "./style";
import { ago, duration, esc, hhmm, label, pct, providerName, stateClass, stateTag, target } from "./text";

const REPO = "https://github.com/piplon-sh/piplon";
const AGENT_DOC = `${REPO}/blob/main/docs/AGENT.md`;

export interface SiteData {
  now: number;
  map: MapProbe[];
  providers: ProviderRow[];
  incidents: IncidentRow[];
  ranking: RankingRow[];
  stats: Stats;
}

export async function loadSite(db: DB, now: number): Promise<SiteData> {
  const map = await mapProbes(db, now);
  const [prov, inc, rank, st] = await Promise.all([
    providers(db, now, map), incidents(db, now), ranking(db, now), stats(db, now, map),
  ]);
  return { now, map, providers: prov, incidents: inc, ranking: rank, stats: st };
}

const BAD: Status[] = ["down", "errors", "slow", "cache_miss"];

function topBar(d: SiteData): string {
  const updated = d.stats.last_report !== null ? `updated ${ago(Math.max(0, d.now - d.stats.last_report))}` : "no report yet";
  return `<header class="top">
<a class="brand" href="/" aria-label="piplon home">${MARK.replace("<svg ", '<svg aria-hidden="true" ')}<span>piplon</span></a>
<nav aria-label="Sections"><a href="#status">Status</a><a href="#providers">Providers</a><a href="#incidents">Incidents</a><a href="#data">Data</a><a href="${REPO}#readme">Docs</a></nav>
<span class="clock mono"><time datetime="${new Date(d.now * 1000).toISOString()}">${hhmm(d.now)} UTC</time><span>${updated}</span></span>
<a class="cta" href="#join">Run a probe</a>
</header>`;
}

function measured(state: Status, worst: { error_pct: number; ttft?: number }, where: string): string {
  switch (state) {
    case "down":
      return `No probe succeeded in the last reported hour, from ${where}.`;
    case "errors":
      return `${worst.error_pct} % of probes failed in the last reported hour, from ${where}.`;
    case "slow":
      return `Probes in ${where} report it slower than usual${worst.ttft !== undefined ? `, with a median time to first token of ${worst.ttft} ms` : ""}.`;
    default:
      return `Probes in ${where} report the prompt cache missed where it was expected.`;
  }
}

function statusCard(d: SiteData): string {
  const bad = d.providers.filter((p) => BAD.includes(p.status));
  if (bad.length > 0) {
    bad.sort((a, b) => BAD.indexOf(a.status) - BAD.indexOf(b.status));
    const p = bad[0];
    const key = targetKey(p.endpoint, p.model, p.region ?? "");
    const cities: string[] = [];
    let worst = { error_pct: 0, ttft: undefined as number | undefined };
    for (const probe of d.map) {
      for (const t of probe.targets) {
        if (targetKey(t.endpoint, t.model, t.region ?? "") === key && t.state === p.status) {
          cities.push(probe.city);
          if (t.error_pct >= worst.error_pct) worst = { error_pct: t.error_pct, ttft: t.ttft_p50 };
        }
      }
    }
    const where = cities.length > 3 ? `${cities.length} cities` : cities.join(", ");
    const open = d.incidents
      .filter((i) => targetKey(i.endpoint, i.model, i.region ?? "") === key && i.closed === undefined)
      .map((i) => Date.parse(i.opened) / 1000);
    const since = open.length > 0 ? `since ${hhmm(Math.min(...open))} UTC` : "in the last reported hour";
    const word = p.status === "errors" ? "degraded" : label(p.status);
    const more = bad.length > 1 ? ` ${bad.length - 1} more below.` : "";
    return `<section class="card status banner ${stateClass(p.status)}" id="status" aria-live="polite">
${stateTag(p.status, label(p.status))}
<div><h1>${esc(providerName(p.endpoint))} ${esc(p.model)}${p.region ? ` ${esc(p.region)}` : ""} is ${esc(word)} from ${esc(where)}</h1>
<p class="detail">${esc(measured(p.status, worst, where))}${esc(more)}</p></div>
<span class="since mono">${since}</span>
</section>`;
  }
  if (d.providers.some((p) => p.status === "ok")) {
    const n = d.stats.probes_on_map;
    return `<section class="card status" id="status">
<span class="sdot s-ok" aria-hidden="true"></span>
<div><h1>All providers operating normally</h1>
<p class="detail">${n} probe${n === 1 ? "" : "s"} in ${d.stats.countries} countr${d.stats.countries === 1 ? "y" : "ies"} reported in the last 2 hours.</p></div>
</section>`;
  }
  const none = d.stats.last_report === null;
  return `<section class="card status" id="status">
<span class="sdot s-none" aria-hidden="true"></span>
<div><h1>${none ? "No measurement yet" : "No probe reported in the last 2 hours"}</h1>
<p class="detail">${none ? "The status will show here once the first probe reports." : "The status will show here again with the next report."}</p></div>
</section>`;
}

function mapCard(d: SiteData): string {
  const empty = d.map.length === 0
    ? `<div class="empty-map"><div class="panel"><p>No probe on the map yet</p><p class="sub">A probe shows here once it reports. <a href="#join">Put your city on the map</a>.</p></div></div>`
    : "";
  return `<section class="card" id="map" aria-labelledby="map-h">
<div class="head"><h2 id="map-h">Probes</h2><span class="meta">${d.map.length} on the map in the last 2 hours</span></div>
<div class="mapbox">${renderMap(d.map)}${empty}</div>
<div class="foot legend">
<span class="tag"><span class="sdot s-ok"></span>ok</span>
<span class="tag"><span class="sdot s-slow"></span>slow or cache miss</span>
<span class="tag"><span class="sdot s-bad"></span>errors or down</span>
<span class="tag"><span class="sdot big s-none"></span>official probe</span>
<span class="tag"><span class="sdot s-none faint"></span>community probe</span>
<span class="muted">Each label shows the city and its median time to first token, or the error rate when a provider fails.</span>
</div>
</section>`;
}

function dayClass(probes: number, ok: number): [string, string] {
  if (probes === 0) return ["s-none", "no data"];
  const r = ok / probes;
  if (r >= 0.99) return ["s-ok", "ok"];
  if (r >= 0.95) return ["s-slow", "some failures"];
  return ["s-bad", "many failures"];
}

function bars(p: ProviderRow): string {
  const cells = p.days.map((day) => {
    const [cls, word] = dayClass(day.probes, day.ok);
    const share = day.probes > 0 ? `${((day.ok / day.probes) * 100).toFixed(2)} % ok` : "no probe that day";
    const tip = `${day.date}\n${word}\n${day.probes.toLocaleString("en-US")} probes, ${share}`;
    return `<span class="bar ${cls}" data-tip="${esc(tip)}"></span>`;
  });
  const failed = p.days.filter((x) => x.probes > 0 && x.ok / x.probes < 0.99).length;
  const measured = p.days.filter((x) => x.probes > 0).length;
  return `<div class="bars" role="img" aria-label="${measured} days measured, ${failed} with failures over 1 %">${cells.join("")}</div>`;
}

function providerCard(d: SiteData): string {
  const rows = d.providers.map((p) => `<div class="row">
<div>${target(p.endpoint, p.model, p.region)}</div>
<div>${stateTag(p.status)}</div>
${bars(p)}
<div class="num">${p.ttft_p50_24h === null ? "n/a" : `${p.ttft_p50_24h} ms`}</div>
<div class="num">${pct(p.error_pct_24h)}</div>
<div class="num">${pct(p.cache_hit_pct_24h, 0)}</div>
</div>`);
  const body = rows.length > 0 ? rows.join("\n") : `<p class="none">No measurement yet. A provider shows here after the first report.</p>`;
  return `<section class="card providers" id="providers" aria-labelledby="prov-h">
<div class="head"><h2 id="prov-h">Providers</h2><span class="meta">Figures over the last 24 hours</span></div>
<div class="table" role="table">
${rows.length > 0 ? `<div class="row th" role="row"><span>Provider</span><span>Status</span><span>90 days</span><span class="num">TTFT p50</span><span class="num">Errors</span><span class="num">Cache</span></div>` : ""}
${body}
</div>
</section>`;
}

const WHAT: Record<string, string> = {
  slow: "TTFT above the probe's own baseline",
  cache_miss: "prompt cache not read where expected",
  errors: "failed probes above the threshold",
  down: "no probe succeeded",
  refused: "the model declined the scenario",
  gone: "the model was not found",
};

function incidentCard(d: SiteData): string {
  const rows = d.incidents.map((i) => {
    const opened = Date.parse(i.opened) / 1000;
    const when = new Date(opened * 1000).toUTCString().slice(5, 11) + " " + hhmm(opened);
    return `<div class="row">
<div class="mono"><time datetime="${esc(i.opened)}">${esc(when)}</time></div>
<div>${target(i.endpoint, i.model)}</div>
<div>${esc(i.city)}, ${esc(i.country)}${i.region ? `<span class="model">${esc(i.region)}</span>` : ""}</div>
<div class="sub">${esc(WHAT[i.state] ?? i.state)}</div>
<div class="num">${esc(duration(i.duration_s))}</div>
<div>${stateTag(i.state, `${label(i.state)}, ${i.closed ? "resolved" : "ongoing"}`)}</div>
</div>`;
  });
  const none = d.stats.last_report === null
    ? "No incidents yet. No probe has reported so far."
    : "No incident in the last 7 days.";
  return `<section class="card incidents" id="incidents" aria-labelledby="inc-h">
<div class="head"><h2 id="inc-h">Incidents</h2><span class="meta">Last 7 days, times in UTC</span></div>
<div class="table" role="table">
${rows.length > 0 ? `<div class="row th" role="row"><span>When</span><span>Provider</span><span>Region</span><span>What we measured</span><span class="num">Duration</span><span>State</span></div>
${rows.join("\n")}` : `<p class="none">${none}</p>`}
</div>
</section>`;
}

function rankingCard(d: SiteData): string {
  const rows = d.ranking.slice(0, 8).map((r, i) => {
    const delta = r.delta_pct === null
      ? `<span class="muted">new</span>`
      : `<span>${r.delta_pct > 0 ? "+" : r.delta_pct < 0 ? "−" : "±"}${Math.abs(r.delta_pct).toFixed(2)} pt</span>`;
    return `<div class="row"><span class="mono muted">${i + 1}</span><div>${target(r.endpoint, r.model, r.region)}</div>
<div class="num">${r.success_pct.toFixed(2)} %</div><div class="num">${delta}</div></div>`;
  });
  return `<section class="card ranking" aria-labelledby="rank-h">
<div class="head"><h2 id="rank-h">Reliability</h2><span class="meta">Successful probes over the last 7 days</span></div>
<div class="table" role="table">
${rows.length > 0 ? `<div class="row th" role="row"><span>#</span><span>Provider</span><span class="num">Success</span><span class="num">vs week before</span></div>
${rows.join("\n")}` : `<p class="none">The ranking starts with the first reports.</p>`}
</div>
</section>`;
}

function joinCard(d: SiteData): string {
  const n = (x: number) => x.toLocaleString("en-US");
  return `<section class="card join" id="join" aria-labelledby="join-h">
<div class="head"><h2 id="join-h">Run a probe</h2></div>
<div class="body">
<p class="title">Put your city on the map</p>
<p class="sub">Run piplon against the providers you already use and add one hourly report to the map.</p>
<pre class="mono"><span class="p">$ </span>piplon agent --join</pre>
<p class="sub">Install it with <code>brew install --cask piplon-sh/tap/piplon</code>. Joining the map needs piplon 0.2 or later.</p>
<p class="sub">Only hourly counts leave your machine. Never your keys, prompts, answers or IP address. <a href="${AGENT_DOC}">See every field a probe sends</a>.</p>
<div class="nums">
<div><b>${n(d.stats.probes_on_map)}</b><span>probes on the map</span></div>
<div><b>${n(d.stats.reports_week)}</b><span>reports this week</span></div>
<div><b>${n(d.stats.countries)}</b><span>countries</span></div>
</div>
</div>
</section>`;
}

function footer(): string {
  return `<footer id="data">
<span>Hourly data for the last 90 days in <a href="/v1/dataset.csv">CSV</a> and <a href="/v1/dataset.json">JSON</a>, under <a href="https://creativecommons.org/licenses/by/4.0/">CC BY 4.0</a></span>
<span>JSON API for the <a href="/v1/map.json">map</a>, <a href="/v1/providers.json">providers</a> and <a href="/v1/incidents.json">incidents</a></span>
<span class="right"><a href="${REPO}">Source on GitHub</a></span>
</footer>`;
}

export function renderPage(d: SiteData): string {
  return `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>piplon, LLM provider status measured around the world</title>
<meta name="description" content="Latency, errors and prompt cache of LLM providers, measured hourly by piplon probes around the world. Open data.">
<link rel="icon" href="/favicon.ico" sizes="48x48">
<link rel="icon" href="/favicon.svg" type="image/svg+xml">
<link rel="preconnect" href="https://fonts.bunny.net">
<link rel="stylesheet" href="https://fonts.bunny.net/css?family=ibm-plex-mono:400,500|ibm-plex-sans:400,500,600&display=swap">
<style>${CSS}</style>
</head>
<body>
<div class="wrap">
${topBar(d)}
<main>
${statusCard(d)}
${mapCard(d)}
${providerCard(d)}
${incidentCard(d)}
<div class="pair">
${rankingCard(d)}
${joinCard(d)}
</div>
</main>
${footer()}
</div>
<script>${TOOLTIP_JS}</script>
</body>
</html>`;
}
