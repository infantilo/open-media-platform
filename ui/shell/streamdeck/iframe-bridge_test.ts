import { assertEquals } from "jsr:@std/assert";
import { createDeckBridge } from "./iframe-bridge.ts";

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

Deno.test("Brücke: deckApi liefert zuletzt gemeldeten Zustand, call wartet auf die Antwort des iframes", async () => {
  const sent: Record<string, unknown>[] = [];
  let relayouts = 0;
  const b = createDeckBridge({ post: (m) => sent.push(m), relayout: () => relayouts++ }, false);
  assertEquals(b.target.deckApi!.state(), null);
  b.receive({ omp: "deck", type: "relayout", state: { program: 2 } });
  assertEquals([b.target.deckApi!.state(), relayouts], [{ program: 2 }, 1]);
  const p = b.target.deckApi!.call("cut", { x: 1 });
  assertEquals(sent[0].type, "call");
  b.receive({ omp: "deck", id: sent[0].id, ok: true, value: "fertig" });
  assertEquals(await p, "fertig");
  const q = b.target.deckApi!.call("kaputt");
  b.receive({ omp: "deck", id: sent[1].id, ok: false, error: "nein" });
  let err = "";
  await q.catch((e) => (err = e.message));
  assertEquals(err, "nein");
  assertEquals(b.target.streamDeck, undefined);
});

Deno.test("Brücke: streamDeck holt die Belegung aus dem iframe, meldet Änderungen und reicht Tasten/Dials durch", async () => {
  const sent: Record<string, unknown>[] = [];
  let relayouts = 0;
  const b = createDeckBridge({ post: (m) => sent.push(m), relayout: () => relayouts++ }, true);
  const sd = b.target.streamDeck!;
  const ctx = { cols: 4, rows: 3, dials: 3, page: 0 };
  assertEquals(sd.getLayout(ctx).keys[0][0]?.label, "…"); // noch nichts da
  assertEquals(sent.map((m) => m.type), ["layout"]);
  b.receive({ omp: "deck", id: sent[0].id, ok: true, value: { keys: [[{ label: "CUT" }]] } });
  await sleep(5);
  assertEquals(relayouts, 1);
  assertEquals(sd.getLayout(ctx).keys[0][0]?.label, "CUT");
  assertEquals(sent.length, 1); // gleicher Kontext: keine neue Anfrage
  sd.getLayout({ ...ctx, cols: 5 });
  assertEquals(sent.length, 2); // anderer Kontext (Split-Hälfte): neue Anfrage
  sd.onKey(0, 0, true);
  sd.onDial!(1, 2);
  assertEquals(sent.slice(2).map((m) => m.type), ["key", "dial"]);
});
