// The stylesheet of piplon.sh, from docs/DESIGN.md: two palettes, IBM Plex,
// cards in one column, 1 px borders, no shadow, colour for state only.

export const CSS = `
:root {
  --bg: #FAFAF9; --card: #FFFFFF; --border: #E8E8E5; --border2: #EFEFEC;
  --ink: #1A1A1A; --sub: #4A4A46; --muted: #8A8A85; --code: #F3F3F0; --land: #DCDCD7;
  --ok: #2F9E5B; --slow: #D98B0F; --bad: #D9480F; --accent: #E8541E; --none: #C9C9C4;
  --tip-bg: #1A1A1A; --tip-ink: #F2F2F0; --tip-sub: #B8B8B4;
  --inv-bg: #1A1A1A; --inv-ink: #F2F2F0; --inv-sub: #B8B8B4; --inv-border: #3A3A3D; --inv-code: #26262A;
  color-scheme: light dark;
}
@media (prefers-color-scheme: dark) {
  :root {
    --bg: #0B0B0C; --card: #131315; --border: #232326; --border2: #1C1C1F;
    --ink: #F2F2F0; --sub: #B8B8B4; --muted: #7A7A76; --code: #1A1A1D; --land: #2A2A2E;
    --ok: #3DBB73; --slow: #E0A030; --bad: #F0603A; --none: #3A3A3E;
    --tip-bg: #F2F2F0; --tip-ink: #1A1A1A; --tip-sub: #4A4A46;
    --inv-bg: #F2F2F0; --inv-ink: #1A1A1A; --inv-sub: #4A4A46; --inv-border: #D6D6D2; --inv-code: #E4E4E0;
  }
}
* { box-sizing: border-box; }
html { -webkit-text-size-adjust: 100%; }
body {
  margin: 0; background: var(--bg); color: var(--ink);
  font: 400 13px/1.5 "IBM Plex Sans", system-ui, -apple-system, "Segoe UI", sans-serif;
}
.mono, code, .num, time { font-family: "IBM Plex Mono", ui-monospace, SFMono-Regular, Menlo, monospace; }
a { color: inherit; text-underline-offset: 2px; }
a:hover { color: var(--accent); }
.wrap { max-width: calc(1184px + 96px); margin: 0 auto; padding: 0 48px 48px; }
@media (max-width: 720px) { .wrap { padding: 0 16px 32px; } }

header.top { display: flex; align-items: center; gap: 24px; height: 64px; }
.brand { display: flex; align-items: center; gap: 8px; text-decoration: none; font-weight: 600; font-size: 16px; letter-spacing: -0.02em; }
.brand svg { width: 18px; height: 18px; color: var(--ink); }
nav { display: flex; gap: 18px; color: var(--sub); }
nav a { text-decoration: none; }
.clock { margin-left: auto; display: inline-flex; gap: 16px; color: var(--muted); font-size: 12px; white-space: nowrap; }
.cta { border: 1px solid var(--ink); border-radius: 6px; padding: 6px 12px; text-decoration: none; font-weight: 500; white-space: nowrap; }
.cta:hover { border-color: var(--accent); }
@media (max-width: 900px) { nav { display: none; } }
@media (max-width: 560px) { .clock { display: none; } .cta { margin-left: auto; } }

main { display: grid; gap: 20px; }
.card { background: var(--card); border: 1px solid var(--border); border-radius: 10px; }
.card > .head { display: flex; align-items: baseline; gap: 12px; padding: 16px 20px 12px; }
.card > .foot { display: flex; flex-wrap: wrap; gap: 8px 20px; padding: 12px 20px; border-top: 1px solid var(--border2); color: var(--muted); font-size: 12px; }
h1, h2 { margin: 0; letter-spacing: -0.02em; }
h1 { font-size: 22px; font-weight: 600; }
h2 { font-size: 11px; font-weight: 500; text-transform: uppercase; letter-spacing: 0.04em; color: var(--muted); }
.head .meta { margin-left: auto; color: var(--muted); font-size: 12px; }
.body { padding: 0 20px 20px; }
p { margin: 0; }
.sub { color: var(--sub); }
.muted { color: var(--muted); }

.status { display: flex; align-items: center; gap: 14px; padding: 18px 20px; }
.status .sdot { width: 10px; height: 10px; }
.status h1 { font-size: 20px; }
.status .detail { color: var(--sub); }
.status > div { flex: 1 1 260px; min-width: 0; }
.status .since { margin-left: auto; color: var(--muted); font-size: 12px; white-space: nowrap; }
.banner { border-color: var(--bad); }
.banner.s-slow { border-color: var(--slow); }

.tag { display: inline-flex; align-items: center; gap: 6px; white-space: nowrap; }
.sdot { display: inline-block; width: 8px; height: 8px; border-radius: 50%; background: var(--none); flex: none; }
.sdot.s-ok { background: var(--ok); } .sdot.s-slow { background: var(--slow); } .sdot.s-bad { background: var(--bad); }

.mapbox { position: relative; padding: 4px 20px 16px; }
svg.map { display: block; width: 100%; height: auto; }
svg.map .land { stroke: var(--land); stroke-width: 4.6; stroke-linecap: round; fill: none; }
svg.map .dot { stroke: var(--card); stroke-width: 3; fill: var(--none); }
svg.map .dot.s-ok { fill: var(--ok); } svg.map .dot.s-slow { fill: var(--slow); } svg.map .dot.s-bad { fill: var(--bad); }
svg.map .community .dot { fill-opacity: 0.6; }
svg.map text { font: 500 19px "IBM Plex Mono", ui-monospace, monospace; fill: var(--ink); paint-order: stroke; stroke: var(--card); stroke-width: 5px; stroke-linejoin: round; }
svg.map .probe { cursor: default; outline: none; }
svg.map .probe:focus text { text-decoration: underline; }
svg.map text .num { fill: var(--muted); font-weight: 400; }
.empty-map { position: absolute; inset: 0; display: grid; place-content: center; text-align: center; gap: 6px; pointer-events: none; }
.empty-map p:first-child { font-size: 16px; font-weight: 600; letter-spacing: -0.01em; }
.empty-map a { pointer-events: auto; }
.empty-map .panel { background: var(--card); border: 1px solid var(--border); border-radius: 10px; padding: 14px 20px; }
.legend { display: flex; flex-wrap: wrap; gap: 8px 18px; align-items: center; }
.legend .big { width: 11px; height: 11px; } .legend .faint { opacity: 0.6; }

.table { width: 100%; font-size: 14px; }
.row { display: grid; align-items: center; gap: 12px; padding: 10px 20px; border-top: 1px solid var(--border2); }
.row.th .num { font-family: inherit; font-size: 11px; }
.row.th { font-size: 11px; text-transform: uppercase; letter-spacing: 0.04em; color: var(--muted); padding-top: 0; padding-bottom: 8px; border-top: 0; }
.providers .row { grid-template-columns: 220px 92px minmax(0, 1fr) 72px 60px 56px; }
.incidents .row { grid-template-columns: 104px 210px 140px minmax(150px, 1fr) 72px 150px; }
.num { text-align: right; font-size: 13px; }
.prov { display: block; font-weight: 500; }
.model { display: block; font-family: "IBM Plex Mono", ui-monospace, monospace; font-size: 12px; color: var(--sub); overflow-wrap: anywhere; }
.bars { display: flex; justify-content: flex-end; gap: 2px; overflow: hidden; height: 22px; }
.bar { flex: none; width: 6px; height: 22px; border-radius: 1px; background: var(--none); }
.bar.s-ok { background: var(--ok); } .bar.s-slow { background: var(--slow); } .bar.s-bad { background: var(--bad); }
.none { padding: 14px 20px 18px; color: var(--sub); border-top: 1px solid var(--border2); }
@media (max-width: 900px) {
  .providers .row { grid-template-columns: minmax(0, 1fr) 96px 72px 64px; }
  .providers .row > :nth-child(3), .providers .row > :nth-child(6) { display: none; }
  .incidents .row { grid-template-columns: 96px minmax(0, 1fr) 110px; }
  .incidents .row > :nth-child(3), .incidents .row > :nth-child(4), .incidents .row > :nth-child(5) { display: none; }
}

@media (max-width: 560px) {
  .providers .row { grid-template-columns: minmax(0, 1fr) 84px 60px; }
  .providers .row > :nth-child(4) { display: none; }
  .row { padding-left: 16px; padding-right: 16px; }
  .status { flex-wrap: wrap; align-items: flex-start; }
  .status .since { margin-left: 0; }
  .status h1 { font-size: 18px; }
}
.pair { display: grid; grid-template-columns: 1fr 1fr; gap: 20px; }
@media (max-width: 900px) { .pair { grid-template-columns: 1fr; } }
.ranking .row { grid-template-columns: 28px minmax(0, 1fr) 84px 84px; }

.join { background: var(--inv-bg); color: var(--inv-ink); border-color: var(--inv-bg); }
.join h2 { color: var(--inv-sub); }
.join .body { display: grid; gap: 16px; }
.join .title { font-size: 22px; font-weight: 600; letter-spacing: -0.02em; }
.join .sub, .join .muted { color: var(--inv-sub); }
.join pre { margin: 0; padding: 12px 14px; border-radius: 8px; background: var(--inv-code); font-size: 14px; overflow-x: auto; }
.join code { white-space: nowrap; }
.join pre .p { color: var(--inv-sub); user-select: none; }
.join .nums { display: grid; grid-template-columns: repeat(3, 1fr); border-top: 1px solid var(--inv-border); padding-top: 14px; }
.join .nums b { display: block; font: 500 22px "IBM Plex Mono", ui-monospace, monospace; letter-spacing: -0.02em; }
.join .nums span { font-size: 11px; text-transform: uppercase; letter-spacing: 0.04em; color: var(--inv-sub); }
.join a:hover { color: inherit; }

footer { display: flex; flex-wrap: wrap; gap: 8px 24px; padding: 24px 0 0; color: var(--muted); font-size: 12px; }
footer .right { margin-left: auto; }

.tip { position: fixed; z-index: 10; max-width: 340px; padding: 10px 12px; border-radius: 8px; background: var(--tip-bg); color: var(--tip-ink); font-size: 12px; pointer-events: none; }
.tip b { display: block; font-weight: 600; margin-bottom: 2px; }
.tip span { display: block; font-family: "IBM Plex Mono", ui-monospace, monospace; color: var(--tip-sub); }
[hidden] { display: none !important; }
`;

/** The only script of the page: a tooltip for elements with data-tip. */
export const TOOLTIP_JS = `
(() => {
  const tip = document.createElement("div");
  tip.className = "tip";
  tip.hidden = true;
  document.body.appendChild(tip);
  let cur = null;
  const show = (el, x, y) => {
    if (el !== cur) {
      cur = el;
      tip.replaceChildren();
      el.dataset.tip.split("\\n").forEach((line, i) => {
        const n = document.createElement(i === 0 ? "b" : "span");
        n.textContent = line;
        tip.appendChild(n);
      });
      tip.hidden = false;
    }
    const w = tip.offsetWidth, h = tip.offsetHeight;
    tip.style.left = Math.max(8, Math.min(x + 12, innerWidth - w - 8)) + "px";
    tip.style.top = (y + 16 + h > innerHeight ? y - h - 12 : y + 16) + "px";
  };
  const hide = () => { cur = null; tip.hidden = true; };
  document.addEventListener("pointermove", (e) => {
    const el = e.target.closest && e.target.closest("[data-tip]");
    el ? show(el, e.clientX, e.clientY) : hide();
  });
  document.addEventListener("focusin", (e) => {
    const el = e.target.closest && e.target.closest("[data-tip]");
    if (!el) return hide();
    const r = el.getBoundingClientRect();
    show(el, r.left, r.bottom);
  });
  document.addEventListener("focusout", hide);
  document.addEventListener("keydown", (e) => { if (e.key === "Escape") hide(); });
})();
`;
