import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { handle } from "../src/index";
import { COLS, MASK, ROWS } from "../src/site/landmask";
import { land, project } from "../src/site/map";
import { MARK } from "../src/site/mark";
import { esc } from "../src/site/text";
import { newEnv } from "./helpers";

const root = join(import.meta.dirname, "..");
const now = () => Math.floor(Date.now() / 1000);

async function page(env = newEnv(), at = now()) {
  const res = await handle(new Request("https://piplon.sh/"), env, at);
  return { res, html: await res.text() };
}

describe("status page", () => {
  it("renders with no data, and says so", async () => {
    const { res, html } = await page();
    expect(res.status).toBe(200);
    expect(res.headers.get("content-type")).toBe("text/html; charset=utf-8");
    expect(res.headers.get("content-security-policy")).toContain("default-src 'none'");
    expect(html).toContain("No probe on the map yet");
    expect(html).toContain("No measurement yet");
    expect(html).toContain("no report yet");
    expect(html).toContain("No incidents yet. No probe has reported so far.");
    expect(html).not.toContain("All providers operating normally");
    expect(html).toContain("piplon agent --join");
    expect(html).toContain('href="/v1/dataset.csv"');
    expect(html).toContain("https://github.com/piplon-sh/piplon/blob/main/docs/AGENT.md");
    expect(html).not.toMatch(/gradient|box-shadow|text-shadow|@keyframes/);
  });

  it("renders the fictional demo data", async () => {
    const env = newEnv();
    env.DB.exec(readFileSync(join(root, "scripts", "seed-demo.sql"), "utf8"));
    const { html } = await page(env);
    for (const city of ["Frankfurt", "Ashburn", "Singapore", "São Paulo", "Tokyo", "Paris"]) {
      expect(html).toContain(`>${city}<tspan`);
    }
    expect(html).toContain("Anthropic claude-sonnet-4-6 is slow from Singapore");
    expect(html).toContain("slow, ongoing");
    expect(html).toContain("errors, resolved");
    expect(html).not.toContain("No probe on the map yet");
    expect(html.match(/class="bar /g)).toHaveLength(5 * 90);
    // Every state dot comes with its word.
    expect(html).toMatch(/<span class="sdot s-slow" aria-hidden="true"><\/span>slow<\/span>/);
    // The seed cleans up after itself and can run twice.
    env.DB.exec(readFileSync(join(root, "scripts", "seed-demo.sql"), "utf8"));
    const n = await env.DB.prepare("SELECT COUNT(*) AS n FROM agents").first<{ n: number }>();
    expect(n?.n).toBe(6);
  });

  it("shows the quiet card when every target is fine", async () => {
    const env = newEnv();
    env.DB.exec(readFileSync(join(root, "scripts", "seed-demo.sql"), "utf8"));
    env.DB.exec("DELETE FROM report_incidents WHERE closed IS NULL; UPDATE report_targets SET ok = probes, errors = '{}'");
    const { html } = await page(env);
    expect(html).toContain("All providers operating normally");
    expect(html).toContain("6 probes in 6 countries");
  });

  it("escapes what probes send", async () => {
    const env = newEnv();
    const t = now();
    const hour = Math.floor(t / 3600) * 3600 - 3600;
    env.DB.exec(`INSERT INTO agents (id, token_hash, city, country, lat, lon, official, created, first_report, last_report, last_hour)
      VALUES ('ag_0123456789abcdef', 'x', '<script>alert(1)</script> O''Brien', 'FR', 48.9, 2.35, 1, ${t - 100}, ${t - 100}, ${t - 100}, ${hour});
      INSERT INTO report_targets (agent_id, hour, endpoint, model, region, scenario, probes, ok, errors, ttft_p50, ttft_p90)
      VALUES ('ag_0123456789abcdef', ${hour}, 'openai', 'gpt-"x"<b>', '', 'standard-v2', 12, 12, '{}', 500, 700);`);
    const { html } = await page(env, t);
    expect(html).not.toContain("<script>alert(1)");
    expect(html).not.toContain(`gpt-"x"<b>`);
    expect(html).toContain("&lt;script&gt;alert(1)&lt;/script&gt; O&#39;Brien");
    expect(html).toContain("gpt-&quot;x&quot;&lt;b&gt;");
  });
});

describe("map", () => {
  it("draws every land cell of the mask", () => {
    const bits = Uint8Array.from(atob(MASK), (c) => c.charCodeAt(0));
    expect(bits.length).toBe(Math.ceil((COLS * ROWS) / 8));
    let n = 0;
    for (const b of bits) for (let i = 0; i < 8; i++) n += (b >> i) & 1;
    expect(land().match(/M/g)).toHaveLength(n);
    expect(n).toBeGreaterThan(2500);
  });

  it("puts cities where they are", () => {
    const [x, y] = project(0, 0);
    expect(x).toBe(800);
    expect(y).toBeGreaterThan(0);
    const [fx, fy] = project(50.1, 8.7);
    expect(fx).toBeGreaterThan(x);
    expect(fy).toBeLessThan(y);
  });
});

it("inlines the mark of assets/", () => {
  expect(MARK).toBe(readFileSync(join(root, "..", "assets", "piplon-mark.svg"), "utf8").trim());
});

it("serves the mark in orange as the favicon", async () => {
  const { html } = await page();
  expect(html).toContain('<link rel="icon" href="/favicon.svg" type="image/svg+xml">');
  const svg = await handle(new Request("https://piplon.sh/favicon.svg"), newEnv(), 0);
  expect(svg.status).toBe(200);
  expect(svg.headers.get("content-type")).toBe("image/svg+xml");
  const body = await svg.text();
  expect(body).toContain('viewBox="-12.3 0 1000 1000"');
  expect(body).toContain('fill="#E8541E"');
  expect(body).not.toContain("currentColor");
  const ico = await handle(new Request("https://piplon.sh/favicon.ico"), newEnv(), 0);
  expect(ico.status).toBe(200);
  expect(ico.headers.get("content-type")).toBe("image/x-icon");
  // An .ico starts with 0, type 1, and the number of images.
  expect([...new Uint8Array(await ico.arrayBuffer()).slice(0, 6)]).toEqual([0, 0, 1, 0, 3, 0]);
});

it("escapes the five characters", () => {
  expect(esc(`<a href="x">&'</a>`)).toBe("&lt;a href=&quot;x&quot;&gt;&amp;&#39;&lt;/a&gt;");
});

it("sends www.piplon.sh to piplon.sh, path and query kept", async () => {
  const res = await handle(new Request("https://www.piplon.sh/v1/map.json?x=1"), newEnv(), 0);
  expect(res.status).toBe(301);
  expect(res.headers.get("location")).toBe("https://piplon.sh/v1/map.json?x=1");
});
