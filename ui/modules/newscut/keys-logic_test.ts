import { assertEquals } from "jsr:@std/assert@1";
import { keyAction, nextCut, nextRate } from "./keys-logic.ts";

Deno.test("Medientasten: Leertaste, J/K/L, Pfeile, Sprünge, Löschen, Rückgängig", () => {
  assertEquals(keyAction({ key: " " }), { kind: "playPause" });
  assertEquals(keyAction({ key: "K", shiftKey: true }), { kind: "stop" });
  assertEquals(keyAction({ key: "j" }), { kind: "second", dir: -1 });
  assertEquals(keyAction({ key: "ArrowRight", shiftKey: true }), { kind: "step", frames: 10 });
  assertEquals(keyAction({ key: "End" }), { kind: "jump", to: "end" });
  assertEquals(keyAction({ key: "Delete", shiftKey: true }), { kind: "deleteRipple" });
  assertEquals(keyAction({ key: "z", ctrlKey: true }), { kind: "undo" });
  assertEquals(keyAction({ key: "Z", ctrlKey: true, shiftKey: true }), { kind: "redo" });
  assertEquals(keyAction({ key: "l", ctrlKey: true }), null);
  assertEquals(keyAction({ key: "a" }), null);
});

Deno.test("Schnittsprung und Wiedergabetempo", () => {
  assertEquals(nextCut([50, 120, 50], 50, 1), 120);
  assertEquals(nextCut([50, 120], 50, -1), 0);
  assertEquals(nextCut([50], 50, 1), 50);
  assertEquals([1, 2, 4].map(nextRate), [2, 4, 1]);
});
