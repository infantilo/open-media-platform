import { assertAlmostEquals, assertEquals } from "jsr:@std/assert";
import { needsResync, RESYNC_MIN_MS, schedulePlan } from "./gapless-audio.ts";

Deno.test("schedulePlan: Stücke schließen lückenlos aneinander", () => {
  // Position 1,5 s erklingt bei ctx 10,0; Stücke à 2 s
  const a = schedulePlan(10, 1.5, 0, 2, 2, 9.9)!; // Stück 0 begann bei ctx 8,5 → läuft schon: sofort, 1,4 s Versatz
  assertAlmostEquals(a.when, 9.9, 1e-9);
  assertAlmostEquals(a.offset, 1.4, 1e-9);
  const b = schedulePlan(10, 1.5, 1, 2, 2, 9.9)!; // Stück 1 beginnt bei 10,5
  assertAlmostEquals(b.when, 10.5, 1e-9);
  assertEquals(b.offset, 0);
  const c = schedulePlan(10, 1.5, 2, 2, 2, 9.9)!;
  assertAlmostEquals(c.when, b.when + 2, 1e-9); // nahtlos hinter Stück 1
});

Deno.test("schedulePlan: ganz vergangenes Stück entfällt", () => {
  assertEquals(schedulePlan(10, 5, 0, 2, 2, 10), null);
});

Deno.test("needsResync: nur bei deutlicher Abweichung und nicht zu oft", () => {
  assertEquals(needsResync(1.0, 1.05, 5000), false);
  assertEquals(needsResync(1.0, 1.3, 5000), true);
  assertEquals(needsResync(1.0, 1.3, RESYNC_MIN_MS - 1), false);
});
