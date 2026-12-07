// Live-Vorschau der Zeitleiste (Kapitel 116) ohne Rendern: was an Bild f auf jeder Spur läuft und wie laut.
// Pegel, Blenden und das Absenken des O-Tons unter Voice-over rechnen wie das Rendern (render.go: duckDB, duckRampS),
// damit das Abhören dem Ergebnis entspricht. Reine Logik (DOM-frei, `deno test`).
import type { Clip, Track } from "./logic.ts";

export const DUCK_DB = -12;
export const DUCK_RAMP_S = 0.25;

export interface Rate {
  num: number;
  den: number;
}

export interface LaneWant {
  clip: Clip;
  /** Bild der Quelle an dieser Stelle. */
  srcFrame: number;
}

const end = (c: Clip) => c.at + (c.out - c.in);

/** Clip der Spur an Zeitleistenbild f (in [at, at+Länge)). */
export function laneAt(clips: Clip[], track: Track, f: number): LaneWant | null {
  const c = clips.find((x) => x.track === track && f >= x.at && f < end(x));
  return c ? { clip: c, srcFrame: c.in + (f - c.at) } : null;
}

/** Faktor für den O-Ton (A1) an Zeitleistenbild f: 1, unter Voice-over 10^(−12/20), dazwischen Rampen. */
export function duckFactor(clips: Clip[], f: number, rate: Rate): number {
  const t = f * rate.den / rate.num;
  const g = Math.pow(10, DUCK_DB / 20);
  let k = 1;
  for (const c of clips) {
    if (c.track !== "a2" || !c.ref.startsWith("vo:")) continue;
    const a = c.at * rate.den / rate.num, b = end(c) * rate.den / rate.num;
    const clip01 = (x: number) => Math.max(0, Math.min(1, x));
    const w = clip01((t - (a - DUCK_RAMP_S)) / DUCK_RAMP_S) * clip01((b + DUCK_RAMP_S - t) / DUCK_RAMP_S);
    k *= 1 - (1 - g) * w;
  }
  return k;
}

/** Lautstärke (linear, auf 1 begrenzt — ein Medienelement kann nicht verstärken) eines Ton-Clips an Zeitleistenbild f. */
export function clipVolume(clips: Clip[], c: Clip, f: number, rate: Rate): number {
  let v = Math.pow(10, (c.gainDb ?? 0) / 20);
  const pos = f - c.at, len = c.out - c.in;
  if (c.fadeIn && pos < c.fadeIn) v *= Math.max(0, pos / c.fadeIn);
  if (c.fadeOut && pos >= len - c.fadeOut) v *= Math.max(0, (len - pos) / c.fadeOut);
  if (c.track === "a1") v *= duckFactor(clips, f, rate);
  return Math.max(0, Math.min(1, v));
}
