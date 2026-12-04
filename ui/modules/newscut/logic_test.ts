import { assertEquals } from "jsr:@std/assert";
import { change, type Clip, insert, overlaps, overwrite, remove, timecode, timelineLength, unlink } from "./logic.ts";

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
