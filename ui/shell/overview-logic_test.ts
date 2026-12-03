import { assertEquals } from "jsr:@std/assert";
import { gib, incidents, latestBackup, overallLevel, storageLevel } from "./overview-logic.ts";
import type { TLItem } from "./timeline-logic.ts";

const NOW = Date.parse("2026-12-03T12:00:00Z");
const item = (min: number, source: TLItem["source"], kind: string, severity: TLItem["severity"], subject = "a", message = ""): TLItem =>
  ({ id: `${min}${kind}`, at: new Date(NOW - min * 60_000).toISOString(), source, kind, severity, subject, data: { message } }) as TLItem;

Deno.test("incidents: zusammengefasst, offene zuerst, Audit und Info nicht dabei", () => {
  const list = incidents([
    item(50, "event", "node.notready", "error", "b"),
    item(40, "event", "node.ready", "info", "b"),
    item(30, "event", "node.notready", "error", "a"),
    item(5, "log", "log", "error", "x", "[OMP-2001] eins"),
    item(4, "log", "log", "error", "y", "[OMP-2001] zwei"),
    item(3, "audit", "audit", "warn"),
    item(90, "event", "instance.crashed", "error", "alt"),
  ], NOW - 3_600_000, NOW);
  assertEquals(list.map((i) => [i.item.subject, i.count, i.open, i.code]), [["a", 1, true, ""], ["b", 1, false, ""], ["y", 2, false, "OMP-2001"]]);
});

Deno.test("Gesamtstatus, Speicher, Sicherung", () => {
  assertEquals(overallLevel(0, 0, "ok"), "ok");
  assertEquals(overallLevel(0, 2, "ok"), "warn");
  assertEquals(overallLevel(1, 0, "warn"), "err");
  assertEquals([storageLevel(50, 100), storageLevel(8, 100), storageLevel(4, 100), storageLevel(0, 0)], ["ok", "warn", "err", "err"]);
  assertEquals(gib(7 * 1024 ** 3), "7.0 GiB");
  assertEquals(latestBackup(["omp-20261201T100000Z.sql.gz", "x", "omp-20261202T153336Z.sql.gz"]), Date.parse("2026-12-02T15:33:36Z"));
  assertEquals(latestBackup([]), null);
});
