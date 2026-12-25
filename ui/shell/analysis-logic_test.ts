import { assertEquals } from "jsr:@std/assert@1";
import { defaultSelection, deviation, formatHash, frameTable, lineTestChoices, links, niceMax, parseHash, segments, type SeriesInfo, sortSeries, upstream, valueAt } from "./analysis-logic.ts";

const s = (subject: string, metric: string): SeriesInfo => ({ subject, metric, label: subject, unit: "" });

Deno.test("Reihenfolge entlang der Kette, fremde Nodes fallen weg", () => {
  const list = [s("host:h", "cpu"), s("node:b", "cpu"), s("node:b/in/f", "rate"), s("node:a/out/f", "rate"), s("node:x", "cpu")];
  const sorted = sortSeries(list, ["a", "b"]);
  assertEquals(sorted.map((x) => x.subject), ["node:a/out/f", "node:b/in/f", "node:b", "host:h"]);
  assertEquals(defaultSelection(sorted).length, 4);
});

Deno.test("Lücken, Skala, Zeiger, Adresse", () => {
  assertEquals(segments([[0, 1, 1, 1], [10, 1, 1, 1], [90, 1, 1, 1]], [[10, 90]]).map((x) => x.length), [2, 1]);
  assertEquals([niceMax(0, ""), niceMax(34, "1/s"), niceMax(42, "%"), niceMax(120, "ms")], [1, 50, 100, 200]);
  assertEquals(valueAt([[0, 1, 1, 1], [90, 2, 2, 2]], 45, 10), null);
  assertEquals(valueAt([[0, 1, 1, 1]], 8, 10)?.[1], 1);
  const q = { node: "n1", range: "1h", zoom: [100, 200] as [number, number] };
  assertEquals(parseHash(formatHash(q)), q);
  assertEquals(parseHash("#x"), null);
});

Deno.test("Kette oberhalb, auch mit Schleife", () => {
  const n = (id: string) => ({ id, label: id, inputs: [{ id: `${id}-in` }], outputs: [{ id: `${id}-out` }] });
  const e = (a: string, b: string) => ({ fromSender: `${a}-out`, toReceiver: `${b}-in` });
  assertEquals(upstream({ nodes: [n("a"), n("b"), n("c")], edges: [e("a", "b"), e("b", "c"), e("c", "a")] }, "c"), ["a", "b", "c"]);
});

Deno.test("Abweichung vom Normalbereich", () => {
  const band = [{ hour: 3600, median: 50, low: 45, high: 55 }];
  assertEquals(deviation([[3610, 50, 0, 0], [3620, 0, 0, 0]], band), 4.5);
  assertEquals(deviation([[3610, 54, 0, 0]], band), 0);
  assertEquals(deviation([[10, 999, 0, 0]], band), 0);
});

Deno.test("Bildgenaue Tabelle: Fehlstelle und Rand", () => {
  const f = (i: number, us: number): [number, number, number, number] => [i, us, 1, 0];
  const t = frameTable([
    { label: "a", frames: [1, 2, 3, 4, 5].map((i) => f(i, i * 1000)) },
    { label: "b", frames: [f(2, 2500), f(4, 4500)] },
  ]);
  assertEquals(t.bad, 1);
  const row = t.rows.find((r) => r.index === 3)!;
  assertEquals(row.cells, [{ ms: 0, outcome: 0 }, "missing"]);
  assertEquals(t.rows.find((r) => r.index === 1)!.cells[1], null);
  assertEquals(t.rows.find((r) => r.index === 2)!.cells[1], { ms: 0.5, outcome: 0 });
});

Deno.test("Leitungen der Kette, je Ausgang einmal", () => {
  const n = (id: string) => ({ id, label: id, inputs: [{ id: `${id}-in` }], outputs: [{ id: `${id}-out` }] });
  const g = { nodes: [n("a"), n("b"), n("c")], edges: [{ fromSender: "a-out", toReceiver: "b-in" }, { fromSender: "a-out", toReceiver: "c-in" }] };
  assertEquals(links(g, ["a", "b", "c"]).map((l) => l.to), ["b"]);
  assertEquals(links(g, ["b"]), []);
});

Deno.test("Leitungsprobe nur mit freien Eingängen", () => {
  const p = (id: string) => [{ id: `${id}v`, format: "urn:x-nmos:format:video" }, { id: `${id}a`, format: "urn:x-nmos:format:audio" }];
  const g = { nodes: [{ id: "a", label: "a", inputs: p("ai"), outputs: p("ao") }, { id: "b", label: "b", inputs: p("bi"), outputs: [] }], edges: [{ fromSender: "aov", toReceiver: "biv" }] };
  const c = lineTestChoices(g);
  assertEquals([c.entries.map((n) => n.id), c.exits.map((n) => n.id)], [["a"], ["a"]]);
});
