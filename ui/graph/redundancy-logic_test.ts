import { assertEquals } from "jsr:@std/assert";
import { essenceView, redundantEssences } from "./redundancy-logic.ts";

Deno.test("nur Essenzen mit zweitem Weg werden gezeigt", () => {
  assertEquals(redundantEssences(["redundancy.video.state", "redundancy.video.legA.up", "redundancy.audio.state"]), ["video"]);
});

Deno.test("Zustand, Paketrate und Laufzeit aus zwei Abfragen", () => {
  const first = essenceView("video", { "redundancy.video.state": "Protected", "redundancy.video.legA.packets": 100, "redundancy.video.diffDelayUs": null });
  assertEquals([first.tone, first.delayMs, first.legs[0].rate], ["ok", "–", null]);
  const next = essenceView(
    "video",
    { "redundancy.video.state": "SingleA", "redundancy.video.legA.packets": 1100, "redundancy.video.legB.up": false, "redundancy.video.diffDelayUs": -1500 },
    first,
    2,
  );
  assertEquals([next.tone, next.delayMs, next.legs[0].rate, next.legs[1].up], ["warn", "-1.5", 500, false]);
});

Deno.test("fehlende Werte gelten nie als gesund", () => {
  assertEquals(essenceView("audio", {}).tone, "idle");
});
