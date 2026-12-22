// The world map of the status page: a dot grid of land, drawn as one SVG
// path, with one marker per probe.

import type { MapProbe, MapState, MapTarget } from "../read";
import { COLS, MASK, ROWS, STEP, TOP } from "./landmask";
import { esc, label, providerName, stateClass } from "./text";

const CELL = 10;
export const WIDTH = COLS * CELL;
export const HEIGHT = ROWS * CELL;

let landPath: string | null = null;

/** The land dots as path data: a zero-length segment per cell, drawn with a round cap. */
export function land(): string {
  if (landPath !== null) return landPath;
  const bits = Uint8Array.from(atob(MASK), (c) => c.charCodeAt(0));
  const parts: string[] = [];
  for (let r = 0; r < ROWS; r++) {
    for (let c = 0; c < COLS; c++) {
      const i = r * COLS + c;
      if (bits[i >> 3] & (1 << (i & 7))) parts.push(`M${c * CELL + CELL / 2} ${r * CELL + CELL / 2}h0`);
    }
  }
  landPath = parts.join("");
  return landPath;
}

export function project(lat: number, lon: number): [number, number] {
  const x = ((lon + 180) / STEP) * CELL;
  const y = ((TOP - lat) / STEP) * CELL;
  return [Math.round(x * 10) / 10, Math.round(y * 10) / 10];
}

const ORDER: MapState[] = ["ok", "cache_miss", "slow", "errors", "down"];

/** The target that sums up a probe: its worst, else the first. */
export function keyTarget(p: MapProbe): MapTarget | undefined {
  let best: MapTarget | undefined;
  for (const t of p.targets) {
    if (!best || ORDER.indexOf(t.state) > ORDER.indexOf(best.state)) best = t;
  }
  return best;
}

/** The key number next to a probe: TTFT while it is fine, the error share when it is not. */
export function keyNumber(t: MapTarget | undefined): string {
  if (!t) return "";
  if (t.state === "down") return "down";
  if (t.state === "errors") return `errors ${t.error_pct} %`;
  const ms = t.ttft_p50 !== undefined ? `${t.ttft_p50} ms` : "";
  if (t.state === "ok") return ms;
  return `${label(t.state)}${ms ? ` ${ms}` : ""}`;
}

function tip(p: MapProbe): string {
  const lines = [`${p.city}, ${p.country}`, `${p.official ? "Official" : "Community"} probe`];
  for (const t of p.targets) {
    const ttft = t.ttft_p50 !== undefined ? `, ${t.ttft_p50} ms` : "";
    lines.push(`${providerName(t.endpoint)} ${t.model}${t.region ? ` ${t.region}` : ""} ${label(t.state)}${ttft}, ${t.error_pct} % errors`);
  }
  lines.push(`Hour starting ${p.hour.slice(11, 16)} UTC`);
  return lines.join("\n");
}

interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
}
const overlaps = (a: Box, b: Box) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;

const FONT = 19; // px in map units
const CHAR = FONT * 0.6; // IBM Plex Mono advance

export function renderMap(probes: MapProbe[]): string {
  const placed: Box[] = [];
  const markers: string[] = [];
  const sorted = [...probes].sort((a, b) => Number(b.official) - Number(a.official) || b.lat - a.lat);
  for (const p of sorted) {
    const [x, y] = project(p.lat, p.lon);
    const r = p.official ? 9 : 6.5;
    placed.push({ x: x - r, y: y - r, w: 2 * r, h: 2 * r });
  }
  for (const p of sorted) {
    const [x, y] = project(p.lat, p.lon);
    const t = keyTarget(p);
    const state = t?.state ?? "ok";
    const r = p.official ? 9 : 6.5;
    const num = keyNumber(t);
    const text = num ? `${p.city}  ${num}` : p.city;
    const w = text.length * CHAR + 8;
    const h = FONT + 6;
    const tries: [number, number, "start" | "end"][] = [
      [x + r + 6, y, "start"],
      [x - r - 6, y, "end"],
      [x + r + 6, y + h, "start"],
      [x + r + 6, y - h, "start"],
      [x - r - 6, y + h, "end"],
      [x - r - 6, y - h, "end"],
    ];
    let pick = tries[0];
    for (const cand of tries) {
      const box: Box = { x: cand[2] === "start" ? cand[0] : cand[0] - w, y: cand[1] - h / 2, w, h };
      const inside = box.x >= 0 && box.x + box.w <= WIDTH && box.y >= 0 && box.y + box.h <= HEIGHT;
      if (inside && !placed.some((b) => overlaps(b, box))) {
        pick = cand;
        break;
      }
    }
    const [lx, ly, anchor] = pick;
    placed.push({ x: anchor === "start" ? lx : lx - w, y: ly - h / 2, w, h });
    markers.push(
      `<g class="probe ${p.official ? "official" : "community"}" data-tip="${esc(tip(p))}" tabindex="0" aria-label="${esc(tip(p).replace(/\n/g, ". "))}">` +
        `<circle cx="${x}" cy="${y}" r="${r}" class="dot ${stateClass(state)}"/>` +
        `<text x="${lx}" y="${ly}" text-anchor="${anchor}" dominant-baseline="central">${esc(p.city)}${num ? `<tspan class="num" dx="${CHAR * 2}">${esc(num)}</tspan>` : ""}</text></g>`,
    );
  }
  return (
    `<svg class="map" viewBox="0 0 ${WIDTH} ${HEIGHT}" role="img" aria-label="World map of probes">` +
    `<path class="land" d="${land()}"/>${markers.join("")}</svg>`
  );
}
