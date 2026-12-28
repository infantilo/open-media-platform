import { assertEquals } from "jsr:@std/assert@1";
import { alarmCounts, lineAck, newAlarms, openAlarms, type WallAlarm, type WallEvent } from "./wall-logic.ts";

const alarm = (id: string, severity: string, ackedBy?: string): WallAlarm => ({ id, lineId: "l", lineName: "A", kind: "signal-black", severity, text: "", since: `2026-01-01T00:00:0${id}Z`, ackedBy });
const event = (...items: WallAlarm[]) => ({ id: "e", lines: [{ id: "l", name: "A", alarmItems: items }] }) as unknown as WallEvent;

Deno.test("Zähler, neue Alarme und Anzeigefolge unterscheiden quittiert von neu", () => {
  const e = event(alarm("1", "error", "bob"), alarm("2", "warning"), alarm("3", "error"));
  assertEquals(alarmCounts([e]), { fresh: 2, open: 3 });
  assertEquals(newAlarms([e], new Set(["2"])).map((a) => a.id), ["3"]);
  assertEquals(openAlarms(e).map((a) => a.id), ["3", "2", "1"]);
  assertEquals(lineAck(e.lines[0]), "new");
  assertEquals(lineAck(event(alarm("1", "error", "bob")).lines[0]), "acked");
  assertEquals(lineAck(event().lines[0]), "");
});
