import { assertEquals } from "jsr:@std/assert";
import { change, type Clip, insert, move, trim, overlaps, overwrite, remove, timecode, timelineLength, unlink } from "./logic.ts";

let n = 0;
const id = () => `n${n++}`;
const shape = (c: Clip[]) => c.map((x) => `${x.track}:${x.ref}[${x.in},${x.out})@${x.at}`).sort();

Deno.test("einfügen trennt und schiebt Bild und O-Ton, Voice-over bleibt", () => {
  let c = insert([], { ref: "a", in: 0, out: 100 }, ["v", "a1"], 0, id);
  c = overwrite(c, { ref: "vo", in: 0, out: 20 }, ["a2"], 70, id);
  c = insert(c, { ref: "b", in: 5, out: 15 }, ["v", "a1"], 40, id);
  assertEquals(shape(c), [
    "a1:a[0,40)@0", "a1:a[40,100)@50", "a1:b[5,15)@40",
    "a2:vo[0,20)@70",
    "v:a[0,40)@0", "v:a[40,100)@50", "v:b[5,15)@40",
  ]);
  assertEquals(overlaps(c), false);
  assertEquals(timelineLength(c), 110);
  // die hinteren Teile bleiben paarweise verbunden
  const back = c.filter((x) => x.at === 50);
  assertEquals(back[0].link, back[1].link);
});

Deno.test("überschreiben ersetzt nur das Bild (B-Bilder über O-Ton)", () => {
  const c = overwrite(insert([], { ref: "a", in: 0, out: 100 }, ["v", "a1"], 0, id), { ref: "b", in: 0, out: 30 }, ["v"], 20, id);
  assertEquals(shape(c), ["a1:a[0,100)@0", "v:a[0,20)@0", "v:a[50,100)@50", "v:b[0,30)@20"]);
});

Deno.test("entfernen schließt die Lücke", () => {
  let c = insert([], { ref: "a", in: 0, out: 10 }, ["v", "a1"], 0, id);
  c = insert(c, { ref: "b", in: 0, out: 20 }, ["v", "a1"], 10, id);
  const first = c.find((x) => x.ref === "a")!.id;
  assertEquals(shape(remove(c, first, true)), ["a1:b[0,20)@0", "v:b[0,20)@0"]);
  assertEquals(shape(remove(c, first, false)), ["a1:b[0,20)@10", "v:b[0,20)@10"]);
});

Deno.test("trimmen wirkt auf Bild und Ton, gelöst nur auf eines (J-Schnitt); Überlappung wird abgelehnt", () => {
  const c = insert([], { ref: "a", in: 10, out: 50 }, ["v", "a1"], 100, id);
  const v = c.find((x) => x.track === "v")!;
  assertEquals(shape(change(c, v.id, { in: 15 })!), ["a1:a[15,50)@100", "v:a[15,50)@100"]);
  assertEquals(shape(change(unlink(c, v.id), v.id, { at: 110 })!), ["a1:a[10,50)@100", "v:a[10,50)@110"]);
  assertEquals(change(c, v.id, { out: 10 }), null);
  const two = insert(c, { ref: "b", in: 0, out: 10 }, ["v", "a1"], 140, id);
  assertEquals(change(two, v.id, { out: 55 }), null);
  const faded = change(c, v.id, { fadeIn: 30, fadeOut: 30 })!.find((x) => x.id === v.id)!;
  assertEquals([faded.fadeIn, faded.fadeOut], [30, 10]);
});

Deno.test("Timecode", () => {
  assertEquals(timecode(90061, 25, 1), "01:00:02:11");
  assertEquals(timecode(61, 30000, 1001), "00:00:02:01");
});

const two = () => insert(insert([], { ref: "a", in: 10, out: 60 }, ["v", "a1"], 0, id), { ref: "b", in: 0, out: 30 }, ["v", "a1"], 50, id);
const first = (c: Clip[], ref: string) => c.find((x) => x.ref === ref && x.track === "v")!.id;

Deno.test("Kante ziehen: Nachfolger rücken mit, ohne Nachrücken begrenzt der Nachbar", () => {
  const c = two();
  assertEquals(shape(trim(c, first(c, "a"), "out", -10, true)), ["a1:a[10,50)@0", "a1:b[0,30)@40", "v:a[10,50)@0", "v:b[0,30)@40"]);
  assertEquals(shape(trim(c, first(c, "a"), "in", 5, true)), ["a1:a[15,60)@0", "a1:b[0,30)@45", "v:a[15,60)@0", "v:b[0,30)@45"]);
  // nach vorn nur bis zum Anfang der Quelle
  assertEquals(shape(trim(c, first(c, "a"), "in", -99, true))[2], "v:a[0,60)@0");
  // ohne Nachrücken: Verlängern gegen den Nachbarn ist unmöglich, Kürzen lässt eine Lücke
  assertEquals(trim(c, first(c, "a"), "out", 10, false), c);
  assertEquals(shape(trim(c, first(c, "b"), "in", 10, false)), ["a1:a[10,60)@0", "a1:b[10,30)@60", "v:a[10,60)@0", "v:b[10,30)@60"]);
  // Länge der Quelle begrenzt das Ende
  assertEquals(shape(trim(c, first(c, "b"), "out", 99, true, 45))[3], "v:b[0,45)@50");
});

Deno.test("Ziehen sortiert um; Voice-over bleibt liegen", () => {
  const c = overwrite(two(), { ref: "vo", in: 0, out: 10 }, ["a2"], 5, id);
  const sorted = ["a1:a[10,60)@30", "a1:b[0,30)@0", "a2:vo[0,10)@5", "v:a[10,60)@30", "v:b[0,30)@0"];
  assertEquals(shape(move(c, first(c, "b"), 0, 3, false, id)!), sorted);
  assertEquals(shape(move(c, first(c, "a"), 40, 78, false, id)!), sorted);
  assertEquals(move(c, first(c, "a"), 2, 4, false, id), c);
  // frei platzieren: nur auf freie Stellen
  assertEquals(move(c, first(c, "b"), 20, 20, true, id), null);
  assertEquals(shape(move(c, first(c, "b"), 70, 70, true, id)!)[1], "a1:b[0,30)@70");
});

Deno.test("B-Bilder über O-Ton werden frei verschoben, nichts anderes rückt", () => {
  const base = unlink(insert([], { ref: "a", in: 0, out: 100 }, ["v", "a1"], 0, id), "x");
  const c = overwrite(base, { ref: "b", in: 0, out: 20 }, ["v"], 30, id);
  const b = first(c, "b");
  const ton = (x: Clip[]) => shape(x).filter((s) => s.startsWith("a1"));
  assertEquals(ton(trim(c, b, "out", -5, true)), ton(c));
  assertEquals(move(c, b, 60, 70, false, id), null); // dort liegt Bild
});
