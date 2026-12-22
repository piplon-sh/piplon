// Resolves a city and a country code to a point on the map: the city when
// the embedded table lists it, else the centre of the country. The hub never
// sees an address, and never asks anyone else where a city is.

import { CITIES, COUNTRIES } from "./places-data";

export interface Place {
  lat: number;
  lon: number;
  /** "city" when the city was found, "country" for the country centre. */
  precision: "city" | "country";
}

export function normalizeCity(s: string): string {
  return s
    .normalize("NFD")
    .replace(/\p{M}/gu, "")
    .toLowerCase()
    .replace(/[^\p{L}]+/gu, " ")
    .trim();
}

const cities = new Map<string, Place>();
for (const line of CITIES.trim().split("\n")) {
  const [cc, name, lat, lon, aliases] = line.split("|");
  const place: Place = { lat: Number(lat), lon: Number(lon), precision: "city" };
  for (const n of [name, ...(aliases ? aliases.split(";") : [])]) {
    cities.set(`${cc}|${normalizeCity(n)}`, place);
  }
}

const countries = new Map<string, Place>();
for (const line of COUNTRIES.trim().split("\n")) {
  const [cc, lat, lon] = line.split("|");
  countries.set(cc, { lat: Number(lat), lon: Number(lon), precision: "country" });
}

export function knownCountry(cc: string): boolean {
  return countries.has(cc);
}

export function resolvePlace(city: string, country: string): Place | null {
  return cities.get(`${country}|${normalizeCity(city)}`) ?? countries.get(country) ?? null;
}

export function cityCount(): number {
  return new Set(cities.values()).size;
}
