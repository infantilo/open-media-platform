import { assertEquals } from "jsr:@std/assert";
import { dayOf, days, lanes, onDay, radioBars, ticks, tvBars } from "./logic.ts";

Deno.test("Fernsehen: Spuren, Plan und laufendes Ereignis", () => {
  const bars = tvBars([
    { kind: "primary", recordedAt: "2026-01-01T10:00:00Z", actualStart: "2026-01-01T10:00:02Z", plannedStart: "2026-01-01T10:00:00Z", plannedDurationMs: 10000, status: "RUNNING", label: "A" },
    { kind: "warning", recordedAt: "2026-01-01T10:00:05Z", reason: "Quelle fehlt" },
  ], Date.parse("2026-01-01T10:00:30Z"));
  assertEquals(bars[0].end, Date.parse("2026-01-01T10:00:30Z"));
  assertEquals(bars[0].plannedEnd, Date.parse("2026-01-01T10:00:10Z"));
  assertEquals([bars[1].track, bars[1].label, bars[1].end], ["warnings", "Quelle fehlt", undefined]);
});

Deno.test("Fernsehen: liegen gebliebenes „läuft“ endet bei der nächsten Sendung", () => {
  const row = (actualStart: string, status: string) => ({ kind: "primary", recordedAt: actualStart, actualStart, status });
  const bars = tvBars([row("2026-01-01T10:00:00Z", "RUNNING"), row("2026-01-01T10:05:00Z", "COMPLETED")], Date.parse("2026-02-01T00:00:00Z"));
  assertEquals(bars[0].end, Date.parse("2026-01-01T10:05:00Z"));
});

Deno.test("Radio: Stopp kürzt, noch nicht Begonnenes entfällt, Neuplanung ersetzt", () => {
  const bars = radioBars([
    { event: "scheduled", atUnixMs: 1000, durationMs: 10000, leadMs: 500, id: "a" },
    { event: "scheduled", atUnixMs: 11000, durationMs: 10000, leadMs: 6000, id: "b" },
    { event: "stop", atUnixMs: 6000 },
    { event: "scheduled", atUnixMs: 20000, durationMs: 5000, leadMs: 1000, id: "c" },
    { event: "scheduled", atUnixMs: 40000, durationMs: 5000, leadMs: 22000, id: "c" },
    { event: "break", atUnixMs: 50000, label: "Verkehr", endUnixMs: 60000 },
    { event: "break-end", atUnixMs: 55000, label: "Verkehr" },
  ]);
  const songs = bars.filter((b) => b.track === "events");
  assertEquals(songs.map((b) => [b.start, b.end]), [[1000, 6000], [40000, 45000]]);
  assertEquals(bars.find((b) => b.track === "children")?.end, 55000);
});

Deno.test("Radio: Stopp beendet die laufende Meldung", () => {
  const bars = radioBars([{ event: "break", atUnixMs: 1000, label: "Verkehr" }, { event: "stop", atUnixMs: 4000 }]);
  assertEquals(bars[0].end, 4000);
});

Deno.test("Spuren und Zeitmarken", () => {
  const bar = (start: number, end?: number) => ({ track: "events", label: "", start, end, tone: "ok" as const, detail: [] });
  assertEquals(lanes([bar(0, 10), bar(5, 15), bar(10, 20), bar(30)]), { lane: [0, 1, 0, 0], count: 2 });
  assertEquals(lanes([bar(0, 10), bar(1, 9), bar(2, 8)], 2), { lane: [0, 1, 1], count: 2 });
  assertEquals(ticks(500, 3500, 0.1, 0), [1000, 2000, 3000]);
});

Deno.test("Tage: Auswahl und Beschneiden über Mitternacht", () => {
  const noon = new Date(2026, 0, 2, 12).getTime();
  const bar = { track: "events", label: "", start: noon, end: noon + 24 * 3_600_000, tone: "ok" as const, detail: [] };
  const next = dayOf(noon + 24 * 3_600_000);
  assertEquals(days([bar, { ...bar, start: next + 1000 }]), [dayOf(noon), next]);
  assertEquals(onDay([bar], dayOf(noon))[0].end, next);
  assertEquals(onDay([bar], next)[0].start, next);
});
