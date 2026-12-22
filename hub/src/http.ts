export function json(body: unknown, status = 200, headers: Record<string, string> = {}): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json; charset=utf-8", ...headers },
  });
}

/** An error answer: one lower-case line, and the fields at fault for a report. */
export function fail(status: number, error: string, fields?: string[]): Response {
  const body: Record<string, unknown> = { error };
  if (fields) body.fields = fields;
  return json(body, status, { "cache-control": "no-store" });
}

export const PUBLIC_CACHE = { "cache-control": "public, max-age=60" };

/**
 * Reads a body up to limit bytes. Returns null when it is longer, without
 * reading more than limit + 1 bytes.
 */
export async function readLimited(req: Request, limit: number): Promise<Uint8Array | null> {
  const declared = req.headers.get("content-length");
  if (declared !== null && Number(declared) > limit) return null;
  if (!req.body) return new Uint8Array(0);
  const reader = req.body.getReader();
  const chunks: Uint8Array[] = [];
  let size = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    size += value.byteLength;
    if (size > limit) {
      await reader.cancel();
      return null;
    }
    chunks.push(value);
  }
  const out = new Uint8Array(size);
  let at = 0;
  for (const c of chunks) {
    out.set(c, at);
    at += c.byteLength;
  }
  return out;
}
