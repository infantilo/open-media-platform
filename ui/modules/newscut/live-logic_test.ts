import { assertAlmostEquals, assertEquals } from "jsr:@std/assert";
import { clipVolume, duckFactor, laneAt } from "./live-logic.ts";
import type { Clip } from "./logic.ts";

const pal = { num: 25, den: 1 };
const clips: Clip[] = [
  { id: "v", track: "v", ref: "asset:a", in: 100, out: 200, at: 0 },
  { id: "o", track: "a1", ref: "asset:a", in: 100, out: 200, at: 0, fadeOut: 10 },
  { id: "vo", track: "a2", ref: "vo:1", in: 0, out: 25, at: 40 },
];

Deno.test("laneAt: Quellbild und Lücken", () => {
  assertEquals(laneAt(clips, "v", 10)?.srcFrame, 110);
  assertEquals(laneAt(clips, "a2", 39), null);
  assertEquals(laneAt(clips, "a2", 40)?.srcFrame, 0);
  assertEquals(laneAt(clips, "a2", 65), null);
});

Deno.test("duckFactor: −12 dB unter dem Voice-over, Rampen 0,25 s, sonst 1", () => {
  assertEquals(duckFactor(clips, 20, pal), 1);
  assertAlmostEquals(20 * Math.log10(duckFactor(clips, 50, pal)), -12, 1e-6);
  const mid = duckFactor(clips, 40 - 3, pal); // 0,12 s vor Beginn: halbe Rampe
  assertEquals(mid > 0.25 && mid < 1, true);
  assertEquals(duckFactor(clips.filter((c) => c.id !== "vo"), 50, pal), 1);
});

Deno.test("clipVolume: Blende aus, Absenkung nur auf A1", () => {
  const o = clips[1], vo = clips[2];
  assertEquals(clipVolume(clips, o, 20, pal), 1);
  assertAlmostEquals(clipVolume(clips, o, 95, pal), 0.5, 1e-9); // 5 von 10 Bildern Blende übrig
  assertEquals(clipVolume(clips, vo, 50, pal), 1);
  assertEquals(clipVolume(clips, { ...vo, gainDb: 6 }, 50, pal), 1); // nicht über 1
});
