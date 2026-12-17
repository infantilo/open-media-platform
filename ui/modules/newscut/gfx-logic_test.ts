import { assertEquals } from "jsr:@std/assert@1";
import { changeGfx, gfxAt, parseSteps, scheduleFor, sceneOutMs, timeMs } from "./gfx-logic.ts";

const g = { id: "a", ref: "x", at: 50, len: 100 };

Deno.test("gfxAt: [at, at+len)", () => {
  assertEquals(gfxAt([g], 49).length, 0);
  assertEquals(gfxAt([g], 50).length, 1);
  assertEquals(gfxAt([g], 149).length, 1);
  assertEquals(gfxAt([g], 150).length, 0);
});

Deno.test("scheduleFor: Einblenden, Fortsetzen, Ausblenden endet am letzten Bild", () => {
  const s = scheduleFor({ ...g, steps: [25, 75] }, 25, 400);
  assertEquals(s.map((a) => [a.timestamp, a.action.type]), [[0, "playAction"], [1000, "playAction"], [3000, "playAction"], [3600, "stopAction"]]);
  // Ausblendung länger als der Rest nach der letzten Marke: nicht vor der Marke beginnen
  assertEquals(scheduleFor({ ...g, steps: [90] }, 25, 3000).at(-1)?.timestamp, 3600);
});

Deno.test("timeMs und sceneOutMs", () => {
  assertEquals(timeMs(g, 75, 25), 1000);
  assertEquals(timeMs(g, 10, 25), 0);
  assertEquals(sceneOutMs({ elements: [{ anim: { out: { ms: 300, delay: 50 } } }, { anim: { out: { ms: 100 } } }, {}] }), 350);
});

Deno.test("parseSteps und changeGfx", () => {
  assertEquals(parseSteps("40, 80 ; 80 20 500", 100), [40, 80]);
  const r = changeGfx([{ ...g, steps: [40, 80] }], "a", { len: 60, at: -3 });
  assertEquals([r[0].at, r[0].len, r[0].steps], [0, 60, [40]]);
});
