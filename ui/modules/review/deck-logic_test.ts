import { assertEquals } from "jsr:@std/assert@1";
import { layoutReview, type RvDeckState, shuttleStep } from "./deck-logic.ts";

const t = (k: string) => k;
const st = (o: Partial<RvDeckState> = {}): RvDeckState => ({ open: true, playing: false, speed: 0, frameTc: "00:00:01:00", inTc: "", outTc: "", range: false, canEdit: true, tracks: [{ on: true, solo: false }, { on: true, solo: false }], ...o });

Deno.test("Review-Deck: ohne offenen Auftrag nur Hinweis", () => {
  const l = layoutReview(st({ open: false }), { cols: 5, rows: 2, dials: 0, page: 0 }, t);
  assertEquals(l.acts[0][0], null);
  assertEquals(l.keys[0][0]?.dim, true);
});

Deno.test("Review-Deck: Spurtasten und Seiten, jede Aktion genau einmal", () => {
  const ctx = { cols: 5, rows: 2, dials: 0, page: 0 };
  const first = layoutReview(st(), ctx, t);
  const seen: string[] = [];
  for (let p = 0; p < (first.pages ?? 1); p++) for (const r of layoutReview(st(), { ...ctx, page: p }, t).acts) for (const a of r) if (a) seen.push(a);
  assertEquals(new Set(seen).size, seen.length);
  assertEquals(seen.includes("track1") && seen.includes("solo0") && seen.includes("play"), true);
});

Deno.test("Review-Deck: Drehregler und Shuttle-Stufen", () => {
  const l = layoutReview(st(), { cols: 9, rows: 3, dials: 4, page: 0 }, t);
  assertEquals(l.dialActs, ["jog", "shuttle", null]);
  assertEquals(shuttleStep(0, 1), 1);
  assertEquals(shuttleStep(4, 1), 4);
  assertEquals(shuttleStep(0, -1), -1);
  assertEquals(shuttleStep(3, 1), 1); // unbekannte Stufe → von 0 aus
});
