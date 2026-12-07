import { assertEquals } from "jsr:@std/assert";
import { layoutNewsCut, type NcDeckState } from "./deck-logic.ts";

const t = (k: string, p?: Record<string, string | number>) => (p ? `${k}:${Object.values(p).join(",")}` : k);
const base: NcDeckState = {
  open: true,
  source: true,
  playing: false,
  frameTc: "10:00:01:00",
  inTc: "10:00:00:00",
  outTc: "10:00:05:00",
  cursorTc: "00:00:00:00",
  range: true,
  dirty: false,
  jobs: {},
};

Deno.test("Stream Deck MK.2 (5×2 unter der Kopfzeile): erste Seite Suchen/In/Out/Einfügen, Seite weiter frei", () => {
  const l = layoutNewsCut(base, { cols: 5, rows: 2, dials: 0, page: 0 }, t);
  assertEquals(l.acts[0], ["step-1", "play", "step+1", "in", "out"]);
  assertEquals(l.acts[1], ["insert", "over", "broll", "atmo", null]); // letzte Zelle: Blättern (Broker)
  assertEquals(l.pages, 2);
  const p2 = layoutNewsCut(base, { cols: 5, rows: 2, dials: 0, page: 1 }, t);
  assertEquals(p2.acts[0], ["step-10", "step+10", "end", "save", "preview"]);
  assertEquals(p2.acts[1], ["mxf", "mp4", "live", null, null]);
});

Deno.test("XL (8×3): alles auf einer Seite", () => {
  const l = layoutNewsCut(base, { cols: 8, rows: 3, dials: 0, page: 0 }, t);
  assertEquals(l.pages, 1);
  assertEquals(l.acts.flat().filter(Boolean).length, 17);
});

Deno.test("Ausgabe zeigt Fortschritt; ungespeichert gedimmt", () => {
  const l = layoutNewsCut({ ...base, jobs: { mxf: { state: "running", progress: 42 } } }, { cols: 8, rows: 3, dials: 0, page: 0 }, t);
  const i = l.acts.flat().indexOf("mxf");
  const k = l.keys.flat()[i]!;
  assertEquals([k.sub, k.state], ["42 %", "cue"]);
  const d = layoutNewsCut({ ...base, dirty: true }, { cols: 8, rows: 3, dials: 0, page: 0 }, t);
  assertEquals(d.keys.flat()[d.acts.flat().indexOf("preview")]!.dim, true);
});

Deno.test("ohne Quelle: Einfügen gedimmt; ohne Projekt nur Hinweis", () => {
  const l = layoutNewsCut({ ...base, source: false, range: false }, { cols: 5, rows: 2, dials: 0, page: 0 }, t);
  assertEquals(l.keys[1][0]!.dim, true);
  const none = layoutNewsCut({ ...base, open: false }, { cols: 5, rows: 2, dials: 0, page: 0 }, t);
  assertEquals(none.acts.flat().filter(Boolean).length, 0);
  assertEquals(none.keys[0][0]!.label, "nc.deck.openProject");
});

Deno.test("Stream Deck +: Drehregler Jog und Einfügemarke", () => {
  const l = layoutNewsCut(base, { cols: 4, rows: 1, dials: 4, page: 0 }, t);
  assertEquals(l.dialActs, ["jog", "cursor", null]);
  assertEquals(l.dials?.[0]?.value, "10:00:01:00");
});
