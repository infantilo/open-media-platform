import { assertEquals } from "jsr:@std/assert@1";
import { groupByCostCenter, month, parseAmount } from "./logic.ts";

const line = (costCenterId: string, amount: number) => ({ costCenterId, type: "workflow", id: "w", name: "W", hours: 0, coreHours: 0, kWh: 0, kWhEstimated: 0, runs: 0, share: 0, amount });

Deno.test("Gruppen nach Nummer, ohne Zuordnung zuletzt", () => {
  const ccs = [{ id: "b", number: "200", name: "B", kind: "costcenter", active: true }, { id: "a", number: "100", name: "A", kind: "production", active: true }];
  const g = groupByCostCenter([line("", 1), line("b", 0.1), line("a", 2), line("b", 0.2)], ccs);
  assertEquals(g.map((x) => [x.costCenter?.number ?? "-", x.amount]), [["100", 2], ["200", 0.3], ["-", 1]]);
});

Deno.test("Monatsgrenzen und Beträge", () => {
  assertEquals(month(new Date(2026, 0, 15), 1), { from: "2025-12-01", to: "2025-12-31" });
  assertEquals(month(new Date(2026, 1, 3), 0), { from: "2026-02-01", to: "2026-02-28" });
  assertEquals([parseAmount("1,5"), parseAmount(""), Number.isNaN(parseAmount("x"))], [1.5, 0, true]);
});
