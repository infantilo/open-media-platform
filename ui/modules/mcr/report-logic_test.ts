import { assert, assertEquals } from "jsr:@std/assert@1";
import { actionText, duration, type Report, reportHtml } from "./report-logic.ts";

const t = (k: string) => k;

Deno.test("Dauer lesbar", () => {
  assertEquals([duration(5), duration(65), duration(3700)], ["5 s", "1 min 5 s", "1 h 1 min"]);
});

Deno.test("Namen werden maskiert, leere Teile benannt", () => {
  const r: Report = { name: "<img src=x>", state: "done", testSeconds: 0, liveSeconds: 0, lines: [{ name: "a&b", kind: "srt" }], alarms: [], alarmList: [], history: [], createdAt: "2026-12-02T10:00:00Z" };
  const html = reportHtml(r, (k, p) => (p?.name ? `${k} ${p.name}` : k), "de-DE");
  assert(!html.includes("<img"));
  assert(html.includes("a&#38;b"));
  assert(html.includes("mcr.rep.noAlarms"));
});

Deno.test("Zustandswechsel mit Von und Nach, Unbekanntes bleibt", () => {
  assertEquals(actionText({ occurredAt: "", actor: "a", action: "event.transition", details: { from: "planned", to: "testing" } }, t), "mcr.rep.a.event.transition: mcr.state.planned → mcr.state.testing");
  assertEquals(actionText({ occurredAt: "", actor: "a", action: "x.y" }, t), "x.y");
});
