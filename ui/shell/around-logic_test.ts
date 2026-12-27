import { assertEquals } from "jsr:@std/assert@1";
import { group, isMachine, offset, windowFor } from "./around-logic.ts";
import type { TLItem } from "./timeline-logic.ts";

Deno.test("windowFor: Vor- und Nachlauf, Erweitern, Deckel", () => {
  const start = 10_000_000;
  assertEquals(windowFor({ start, end: start + 60_000 }), { from: start - 300_000, to: start + 180_000 });
  assertEquals(windowFor({ start }, 1, 1), { from: start - 600_000, to: start + 420_000 });
  const long = windowFor({ start, end: start + 100_000_000 });
  assertEquals(long.to - long.from, 6 * 3_600_000);
});

Deno.test("offset", () => {
  assertEquals(offset(0, 130_000), "−02:10");
  assertEquals(offset(3_605_000, 0), "+1:00:05");
});

Deno.test("group: Zahlen zählen nicht", () => {
  const i = (n: number): TLItem => ({ id: `${n}`, at: new Date(n * 1000).toISOString(), source: "log", kind: "log", severity: "error", data: { m: `Port ${n} zu` } });
  const g = group([i(1), i(2)], (x) => String(x.data!.m));
  assertEquals([g.length, g[0].count, g[0].last], [1, 2, 2000]);
});

Deno.test("isMachine: Hex-Kennung ja, Person nein", () => {
  assertEquals([isMachine("3bd256ccaab4b0527d58cef72e4d9d6d"), isMachine("operator1"), isMachine(undefined)], [true, false, false]);
});
