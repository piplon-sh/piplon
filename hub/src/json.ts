// A strict JSON reader that keeps the text of every number, so the decoder
// can tell 12 from 12.0 and refuse what Go's encoding/json would refuse.
// It reads exactly one value and refuses anything but white space after it.

export type JValue = null | boolean | string | JNumber | JValue[] | JObject;
export interface JObject {
  kind: "object";
  entries: [string, JValue][];
}
export class JNumber {
  constructor(readonly text: string) {}
}

export class JSONError extends Error {}

const WS = new Set([0x20, 0x09, 0x0a, 0x0d]);
const NUMBER_RE = /-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?/y;
const MAX_DEPTH = 64;

export function parseStrict(text: string): JValue {
  let i = 0;
  const ws = () => {
    while (i < text.length && WS.has(text.charCodeAt(i))) i++;
  };
  const fail = (what: string): never => {
    throw new JSONError(`${what} at offset ${i}`);
  };
  const literal = (word: string) => {
    if (text.startsWith(word, i)) {
      i += word.length;
      return;
    }
    fail("invalid character");
  };
  const str = (): string => {
    i++; // opening quote
    let out = "";
    for (;;) {
      if (i >= text.length) fail("unterminated string");
      const c = text.charCodeAt(i);
      if (c === 0x22) {
        i++;
        return out;
      }
      if (c < 0x20) fail("control character in string");
      if (c !== 0x5c) {
        // Lone surrogates come from bytes that were not UTF-8; Go reads
        // those as U+FFFD, and so does TextDecoder before us.
        out += text[i];
        i++;
        continue;
      }
      const e = text[i + 1];
      i += 2;
      switch (e) {
        case '"': out += '"'; break;
        case "\\": out += "\\"; break;
        case "/": out += "/"; break;
        case "b": out += "\b"; break;
        case "f": out += "\f"; break;
        case "n": out += "\n"; break;
        case "r": out += "\r"; break;
        case "t": out += "\t"; break;
        case "u": {
          const hex = text.slice(i, i + 4);
          if (!/^[0-9a-fA-F]{4}$/.test(hex)) fail("invalid escape");
          i += 4;
          let cp = parseInt(hex, 16);
          if (cp >= 0xd800 && cp < 0xdc00) {
            const next = text.slice(i, i + 6);
            if (/^\\u[dD][c-fC-F][0-9a-fA-F]{2}$/.test(next)) {
              const lo = parseInt(next.slice(2), 16);
              cp = 0x10000 + ((cp - 0xd800) << 10) + (lo - 0xdc00);
              i += 6;
            } else {
              cp = 0xfffd;
            }
          } else if (cp >= 0xdc00 && cp < 0xe000) {
            cp = 0xfffd;
          }
          out += String.fromCodePoint(cp);
          break;
        }
        default:
          fail("invalid escape");
      }
    }
  };
  const value = (depth: number): JValue => {
    if (depth > MAX_DEPTH) fail("nested too deep");
    ws();
    if (i >= text.length) fail("unexpected end");
    const c = text[i];
    if (c === "{") {
      i++;
      const entries: [string, JValue][] = [];
      ws();
      if (text[i] === "}") {
        i++;
        return { kind: "object", entries };
      }
      for (;;) {
        ws();
        if (text[i] !== '"') fail("expected a key");
        const k = str();
        ws();
        if (text[i] !== ":") fail("expected ':'");
        i++;
        entries.push([k, value(depth + 1)]);
        ws();
        if (text[i] === ",") {
          i++;
          continue;
        }
        if (text[i] === "}") {
          i++;
          return { kind: "object", entries };
        }
        fail("expected ',' or '}'");
      }
    }
    if (c === "[") {
      i++;
      const items: JValue[] = [];
      ws();
      if (text[i] === "]") {
        i++;
        return items;
      }
      for (;;) {
        items.push(value(depth + 1));
        ws();
        if (text[i] === ",") {
          i++;
          continue;
        }
        if (text[i] === "]") {
          i++;
          return items;
        }
        fail("expected ',' or ']'");
      }
    }
    if (c === '"') return str();
    if (c === "t") return literal("true"), true;
    if (c === "f") return literal("false"), false;
    if (c === "n") return literal("null"), null;
    NUMBER_RE.lastIndex = i;
    const m = NUMBER_RE.exec(text);
    if (!m) return fail("invalid character");
    i += m[0].length;
    return new JNumber(m[0]);
  };
  const v = value(0);
  ws();
  if (i < text.length) fail("data after the value");
  return v;
}

export function isObject(v: JValue): v is JObject {
  return typeof v === "object" && v !== null && !Array.isArray(v) && !(v instanceof JNumber);
}
