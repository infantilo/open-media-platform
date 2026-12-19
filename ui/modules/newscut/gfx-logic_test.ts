import { assertEquals } from "jsr:@std/assert@1";
import { addStep, changeGfx, fmtDur, gfxAt, gfxRows, parseSteps, scheduleFor, sceneOutMs, timeMs, restoreGfx, type Gfx } from "./gfx-logic.ts";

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

Deno.test("Aus-Marke: Zeitplan, Prüfung, Fortsetzen-Marke setzen", () => {
  assertEquals(scheduleFor({ ...g, out: 60 }, 25, 400).at(-1)?.timestamp, 2400);
  assertEquals(changeGfx([{ ...g, steps: [40], out: 80 }], "a", {})[0].out, 80);
  assertEquals(changeGfx([{ ...g, steps: [40], out: 80 }], "a", { len: 70 })[0].out, undefined);
  assertEquals(changeGfx([{ ...g, steps: [40], out: 30 }], "a", {})[0].out, undefined);
  assertEquals(changeGfx([{ ...g, out: 50 }], "a", { out: undefined })[0].out, undefined);
  assertEquals(addStep({ ...g, steps: [40], out: 80 }, 20), { steps: [20, 40], out: 80 });
  assertEquals(addStep({ ...g, steps: [40], out: 80 }, 90), { steps: [40, 90], out: undefined });
  assertEquals(addStep(g, 0), {});
});

Deno.test("gfxRows: Überlagerte untereinander, Folgende wieder oben", () => {
  const r = gfxRows([
    { id: "a", ref: "x", at: 100, len: 50 },
    { id: "b", ref: "", at: 100, len: 50 }, // gleicher Platz (Platzhalter)
    { id: "c", ref: "x", at: 120, len: 10 },
    { id: "d", ref: "x", at: 150, len: 10 }, // nach a: wieder Zeile 0
  ]);
  assertEquals([r.get("a"), r.get("b"), r.get("c"), r.get("d")], [0, 1, 2, 0]);
});

Deno.test("fmtDur", () => {
  assertEquals(fmtDur(125, 25), "00:05");
  assertEquals(fmtDur(112, 25), "00:04+12");
  assertEquals(fmtDur(50 * 75, 50), "01:15");
  assertEquals(fmtDur(25 * 3661, 25), "1:01:01");
});

Deno.test("Abbrechen stellt nur die Grafik des Fensters wieder her", () => {
  const a: Gfx = { id: "a", ref: "x", at: 0, len: 10 };
  const b: Gfx = { id: "b", ref: "x", at: 20, len: 10 };
  const moved = { ...b, at: 40 };
  const edited = [{ ...a, label: "neu" }, moved];
  assertEquals(restoreGfx(edited, "a", a), [a, moved]);
  assertEquals(restoreGfx(edited, "a", null), [moved]);
  assertEquals(restoreGfx([moved], "a", a), [moved]);
});
