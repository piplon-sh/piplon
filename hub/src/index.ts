// piplon hub: the Cloudflare Worker behind piplon.sh. Probes enrol and send
// one aggregate report per hour; anyone can read the map, the provider
// table, the incidents and the open dataset.

import { isAdmin, listAgents, setFlag } from "./admin";
import type { Env } from "./db";
import { PUBLIC_CACHE, fail, json } from "./http";
import { enroll, report } from "./ingest";
import { dataset, incidents, mapProbes, providers, toCSV } from "./read";
import { formatInstant } from "./report";
import { FAVICON_ICO, FAVICON_SVG } from "./site/favicon";
import { loadSite, renderPage } from "./site/page";

export type { Env } from "./db";

const LICENSE = "CC-BY-4.0";
const LICENSE_URL = "https://creativecommons.org/licenses/by/4.0/";

const ICON_CACHE = { "cache-control": "public, max-age=86400" };

export async function handle(req: Request, env: Env, now: number): Promise<Response> {
  const url = new URL(req.url);
  // www.piplon.sh is the same site: send it to the bare domain, path and query kept.
  if (url.hostname.startsWith("www.")) {
    url.hostname = url.hostname.slice(4);
    return Response.redirect(url.toString(), 301);
  }
  const path = url.pathname;
  const method = req.method;
  const only = (m: string) => (method === m ? null : fail(405, `use ${m}`));

  if (path === "/v1/enroll") return only("POST") ?? enroll(req, env, now);
  if (path === "/v1/reports") return only("POST") ?? report(req, env, now);

  if (path.startsWith("/v1/admin/")) {
    if (!(await isAdmin(req, env))) return fail(401, "admin token required");
    if (path === "/v1/admin/agents") return only("GET") ?? listAgents(env);
    const m = /^\/v1\/admin\/agents\/([^/]+)\/(ban|unban|official|verify)$/.exec(path);
    if (m) return only("POST") ?? setFlag(req, env, m[1], m[2]);
    return fail(404, "not found");
  }

  if (method !== "GET" && method !== "HEAD") {
    return path.startsWith("/v1/") ? fail(405, "use GET") : new Response("method not allowed", { status: 405 });
  }
  const updated = formatInstant(now);
  switch (path) {
    case "/v1/map.json":
      return json({ updated, probes: await mapProbes(env.DB, now) }, 200, PUBLIC_CACHE);
    case "/v1/providers.json":
      return json({ updated, providers: await providers(env.DB, now) }, 200, PUBLIC_CACHE);
    case "/v1/incidents.json":
      return json({ updated, incidents: await incidents(env.DB, now) }, 200, PUBLIC_CACHE);
    case "/v1/dataset.json":
      return json(
        { license: LICENSE, license_url: LICENSE_URL, attribution: "piplon.sh", updated, rows: await dataset(env.DB, now) },
        200,
        PUBLIC_CACHE,
      );
    case "/v1/dataset.csv":
      return new Response(toCSV(await dataset(env.DB, now)), {
        headers: {
          "content-type": "text/csv; charset=utf-8",
          "content-disposition": 'inline; filename="piplon-dataset.csv"',
          link: `<${LICENSE_URL}>; rel="license"`,
          ...PUBLIC_CACHE,
        },
      });
    case "/favicon.svg":
      return new Response(FAVICON_SVG, { headers: { "content-type": "image/svg+xml", ...ICON_CACHE } });
    case "/favicon.ico":
      return new Response(FAVICON_ICO, { headers: { "content-type": "image/x-icon", ...ICON_CACHE } });
  }
  if (path === "/") {
    return new Response(renderPage(await loadSite(env.DB, now)), {
      headers: {
        "content-type": "text/html; charset=utf-8",
        "content-security-policy":
          "default-src 'none'; style-src 'unsafe-inline' https://fonts.bunny.net; font-src https://fonts.bunny.net; script-src 'unsafe-inline'; img-src 'self' data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'",
        "x-content-type-options": "nosniff",
        "referrer-policy": "no-referrer",
        ...PUBLIC_CACHE,
      },
    });
  }
  if (path.startsWith("/v1/")) return fail(404, "not found");
  return new Response("not found", { status: 404, headers: { "content-type": "text/plain; charset=utf-8" } });
}

export default {
  async fetch(req: Request, env: Env): Promise<Response> {
    return handle(req, env, Math.floor(Date.now() / 1000));
  },
};
