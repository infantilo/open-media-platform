import { assertEquals } from "jsr:@std/assert@1";
import type { TriggerKind } from "./process-step-config-logic.ts";
import { applySuggestion, relTime, searchKinds, suggest, valueAt, cleanSchedule, nextRun, type ScheduleDef, scheduleError, toLocalInput } from "./trigger-dialog-logic.ts";

const K = (label: string, subject: string, group = "alarm"): TriggerKind => ({ id: subject, label, subject, inputFields: [], group });

Deno.test("searchKinds: Wörter UND, Name vor Subject", () => {
  const ks = [K("Host offline", "omp.alarm.host-offline"), K("Aufnahme abgeschlossen", "omp.ingest.*.completed", "ingest"), K("Datei offline", "omp.files.x")];
  assertEquals(searchKinds(ks, "").length, 3);
  assertEquals(searchKinds(ks, "offline").map((k) => k.label), ["Host offline", "Datei offline"]);
  assertEquals(searchKinds(ks, "ingest completed").map((k) => k.label), ["Aufnahme abgeschlossen"]);
  assertEquals(searchKinds(ks, "host-offline")[0].label, "Host offline");
  assertEquals(searchKinds(ks, "zzz"), []);
});

Deno.test("suggest: Felder nach Teilwort, Operatoren nach Operand, Verknüpfung nach Vergleich", () => {
  const fields = ["severity", "message", "detail.code"];
  const a = suggest("input.se", 8, fields, { severity: "critical" });
  assertEquals(a.items[0].label, "input.severity");
  assertEquals(a.items[0].hint, '"critical"');
  assertEquals([a.from, a.to], [0, 8]);
  assertEquals(suggest("", 0, fields).items.length, 4);
  assertEquals(suggest("input.severity ", 15, fields).items[0].label, "==");
  assertEquals(suggest('input.severity == "x" ', 22, fields).items.map((i) => i.label), ["&&", "||"]);
  assertEquals(suggest('input.severity == "x" && ', 25, fields).items.length, 4);
  assertEquals(suggest("input.severity co", 17, fields).items.map((i) => i.label).includes("contains"), true);
});

Deno.test("applySuggestion ersetzt das Teilwort und setzt den Cursor", () => {
  const r = suggest("input.se", 8, ["severity"]);
  assertEquals(applySuggestion("input.se", r, r.items[0]), { text: "input.severity", caret: 14 });
  const r2 = suggest("a == 1 && input.m", 17, ["message"]);
  assertEquals(applySuggestion("a == 1 && input.m", r2, r2.items[0]).text, "a == 1 && input.message");
});

Deno.test("valueAt / relTime", () => {
  assertEquals(valueAt({ a: { b: 3 } }, "a.b"), 3);
  assertEquals(valueAt({ a: 1 }, "a.b"), undefined);
  const now = Date.parse("2026-11-11T12:00:00Z");
  assertEquals(relTime("2026-11-11T11:57:00Z", now, "de"), "vor 3 min");
  assertEquals(relTime("2026-11-11T11:57:00Z", now, "en"), "3 min ago");
  assertEquals(relTime(undefined, now, "de"), "");
});

Deno.test("Zeitpläne: Prüfung, Bereinigen und nächster Termin", () => {
  const now = new Date(2026, 11, 22, 10, 44, 30); // Dienstag
  const next = (s: ScheduleDef) => toLocalInput(nextRun(s, now)?.toISOString());
  assertEquals(next({ kind: "interval", everyMinutes: 15 }), "2026-12-22T10:45");
  assertEquals(next({ kind: "daily", timeOfDay: "02:00" }), "2026-12-23T02:00");
  assertEquals(next({ kind: "weekly", timeOfDay: "08:00", weekdays: [2] }), "2026-12-29T08:00");
  assertEquals(nextRun({ kind: "once", at: "2020-01-01T00:00:00Z" }, now), null);
  assertEquals(scheduleError({ kind: "daily", timeOfDay: "24:00" }), "time");
  assertEquals(scheduleError({ kind: "weekly", timeOfDay: "08:00", weekdays: [] }), "weekdays");
  assertEquals(scheduleError({ kind: "interval", everyMinutes: 0 }), "interval");
  assertEquals(cleanSchedule({ kind: "daily", timeOfDay: "02:00", weekdays: [1], everyMinutes: 3, at: "x" }), { kind: "daily", timeOfDay: "02:00" });
});
