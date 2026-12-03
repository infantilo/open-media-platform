import { assertEquals } from "jsr:@std/assert@1";


Deno.test("Leser-Zusammenfassung: kleinste Reserve, Summen, negativ ist schlecht", async () => {
  const { readerSummary } = await import("./mxl-flows-logic.ts");
  assertEquals(readerSummary(undefined), null);
  assertEquals(readerSummary([{ pid: 1, reserveMs: 20, late: 0, dropped: 1 }, { pid: 2, reserveMs: -5, late: 3, dropped: 0 }]), { reserveMs: -5, late: 3, dropped: 1, bad: true });
});
