// Words and formats shared by the parts of the page.

export function esc(s: string): string {
  return s
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

const PROVIDERS: Record<string, string> = {
  anthropic: "Anthropic",
  bedrock: "AWS Bedrock",
  openai: "OpenAI",
  openrouter: "OpenRouter",
};

export function providerName(endpoint: string): string {
  return PROVIDERS[endpoint] ?? endpoint;
}

const LABELS: Record<string, string> = {
  ok: "ok",
  slow: "slow",
  cache_miss: "cache miss",
  errors: "errors",
  down: "down",
  refused: "refused",
  gone: "gone",
  no_data: "no data",
};

export function label(state: string): string {
  return LABELS[state] ?? state;
}

/** The colour class of a state: four colours for every state piplon has. */
export function stateClass(state: string): string {
  switch (state) {
    case "ok":
      return "s-ok";
    case "slow":
    case "cache_miss":
      return "s-slow";
    case "errors":
    case "down":
    case "refused":
    case "gone":
      return "s-bad";
    default:
      return "s-none";
  }
}

/** A state dot and its word, never one without the other. */
export function stateTag(state: string, text = label(state)): string {
  return `<span class="tag"><span class="sdot ${stateClass(state)}" aria-hidden="true"></span>${esc(text)}</span>`;
}

export function hhmm(sec: number): string {
  return new Date(sec * 1000).toISOString().slice(11, 16);
}

export function duration(s: number): string {
  if (s < 60) return `${s} s`;
  const m = Math.round(s / 60);
  if (m < 60) return `${m} min`;
  const h = Math.floor(m / 60);
  return m % 60 ? `${h} h ${m % 60} min` : `${h} h`;
}

export function ago(s: number): string {
  if (s < 90) return `${s} s ago`;
  if (s < 5400) return `${Math.round(s / 60)} min ago`;
  if (s < 2 * 86400) return `${Math.round(s / 3600)} h ago`;
  return `${Math.round(s / 86400)} d ago`;
}

export function pct(x: number | null | undefined, digits = 1): string {
  return x === null || x === undefined ? "—" : `${x.toFixed(digits)} %`;
}

export function target(endpoint: string, model: string, region?: string): string {
  return (
    `<span class="prov">${esc(providerName(endpoint))}</span>` +
    `<span class="model">${esc(model)}${region ? ` · ${esc(region)}` : ""}</span>`
  );
}
