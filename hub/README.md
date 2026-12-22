# piplon hub

The server behind piplon.sh: a Cloudflare Worker with a D1 database. Probes run by `piplon agent --join` enrol once and send one aggregate report per hour ([docs/AGENT.md](../docs/AGENT.md)); anyone can read the map, the provider table, the incidents and the open dataset.

| Endpoint | What it does |
|---|---|
| `POST /v1/enroll` | `{"city", "country"}` → `{"agent", "token"}`. The token is shown once; the hub keeps its SHA-256 only. 5 enrolments per client IP and 24 h (the IP is kept as `sha256(IP_SALT ‖ ip)`, for 2 days). |
| `POST /v1/reports` | One `piplon.aggregate.v1` report, `Authorization: Bearer pt_…`. Checked exactly as `internal/aggregate` checks it. The same probe and hour again replaces the earlier report. 30 reports per probe and hour. |
| `GET /v1/map.json` | Probes that reported in the last 2 h, with a hub-side state per target. |
| `GET /v1/providers.json` | Per endpoint, model and region: status, 90 days, TTFT p50, errors and cache hits over 24 h. |
| `GET /v1/incidents.json` | Incidents opened in the last 7 days. |
| `GET /v1/dataset.json`, `/v1/dataset.csv` | Hourly rows of the last 90 days, CC-BY-4.0 (a `Link: rel="license"` header on the CSV). |
| `/v1/admin/…` | `GET agents`, `POST agents/:id/ban`, `unban`, `official` (`{"official": true}`), with `Authorization: Bearer $ADMIN_TOKEN`. |

The read side only counts visible probes: not banned, and official or reporting for at least 24 h.

## Develop

```sh
cd hub
npm ci
printf 'ADMIN_TOKEN=dev-admin\nIP_SALT=dev-salt\n' > .dev.vars
npx wrangler d1 migrations apply piplon-hub --local
npx wrangler dev            # http://localhost:8787, local D1 under .wrangler/
```

Nothing in this reaches Cloudflare: `--local` and `wrangler dev` run workerd and SQLite on your machine.

## Test

```sh
npm test                    # vitest: report validation, enrol, reports, read API, admin
npx tsc --noEmit
```

The tests run the Worker's handler against an in-memory SQLite (`node:sqlite`, Node 22.13 or later) with the migrations applied. They read the golden report from `internal/aggregate/testdata/`, so the hub and the Go code cannot drift apart.

## Deploy

Once, from `hub/`:

```sh
npx wrangler login
npx wrangler d1 create piplon-hub           # copy database_id into wrangler.toml
npx wrangler d1 migrations apply piplon-hub --remote
openssl rand -base64 32 | npx wrangler secret put ADMIN_TOKEN
openssl rand -base64 32 | npx wrangler secret put IP_SALT
```

Then uncomment the `routes` line of `wrangler.toml` (the piplon.sh zone must be on the same account) and:

```sh
npx wrangler deploy
```

A new migration goes in `migrations/000N_….sql` and is applied with `npx wrangler d1 migrations apply piplon-hub --remote` before the deploy that needs it.

To make a probe official once it reported: `curl -X POST -H "Authorization: Bearer $ADMIN_TOKEN" -d '{"official": true}' https://piplon.sh/v1/admin/agents/ag_…/official`.

## Places

The hub turns a city and a country code into a point with an embedded table, `src/places-data.ts`: about 380 major cities (and the data-centre towns probes tend to run in) plus an approximate centre for every country, used when the city is not listed. It was written for this project from well-known coordinates, rounded to 0.1°; no third-party dataset is copied, and it is under the licence of this repository. A city missing from the table lands on its country's centre; add it in a PR.
