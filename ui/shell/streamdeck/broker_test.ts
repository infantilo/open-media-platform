import { assertEquals } from "jsr:@std/assert";
import { modelForPid } from "./models.ts";
import { DeckBroker, type SplitStore } from "./broker.ts";
import { DeckDevice } from "./transport.ts";
import { SimHid } from "./sim-device.ts";
import { type StreamDeckAdapter, RELAYOUT_EVENT } from "./adapter.ts";
import type { Rasterizer } from "./render-logic.ts";

const raster: Rasterizer = {
  key: (d) => Promise.resolve(new TextEncoder().encode(d?.label ?? "")),
  dial: (d) => Promise.resolve(new TextEncoder().encode(d?.value ?? "")),
};

function fakeAdapter(log: string[], pages = 1): StreamDeckAdapter & { label: string } {
  const a = {
    label: "A",
    getLayout: (ctx: { page: number }) => ({ keys: [[{ label: `${a.label}${ctx.page}` }, { label: "B" }]], pages, dials: [{ label: "d", value: "v" }] }),
    onKey: (r: number, c: number, d: boolean) => log.push(`key ${r},${c},${d}`),
    onDial: (i: number, d: number) => log.push(`dial ${i},${d}`),
  };
  return a;
}
function fakeEl(adapter: StreamDeckAdapter): HTMLElement {
  const el = new EventTarget() as unknown as HTMLElement & { streamDeck: StreamDeckAdapter };
  el.streamDeck = adapter;
  return el;
}
const memStore = (init = { on: false, pinned: null as string | null }): SplitStore & { v: { on: boolean; pinned: string | null } } => {
  const st = { v: init, load: () => st.v, save: (x: { on: boolean; pinned: string | null }) => (st.v = x) };
  return st;
};
const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

async function rig(store: SplitStore = memStore(), pid = 0x006c) {
  const hid = new SimHid(modelForPid(pid)!);
  const dev = await DeckDevice.open(hid);
  const imgs: string[] = [];
  hid.onImage = (i) => i.kind === "key" && imgs.push(`${i.index}:${new TextDecoder().decode(i.jpeg)}`);
  const b = new DeckBroker(dev, raster, store);
  return { hid, b, imgs, done: async () => { b.stop(); await dev.close(); } };
}

Deno.test("Broker: 3 Tabs in der Kopfzeile, Tastendruck wählt Tab, Inhalt erscheint, Eingaben nur an aktiven Tab", async () => {
  const { hid, b, imgs, done } = await rig();
  const l1: string[] = [], l2: string[] = [];
  const a1 = fakeAdapter(l1), a2 = fakeAdapter(l2);
  a2.label = "Z";
  b.attach("r1", "Mischer", fakeEl(a1), "n1");
  b.attach("r2", "Audio", fakeEl(a2), "n2");
  b.attach("r3", "Viewer", fakeEl(fakeAdapter([])), "n3");
  await b.flushNow();
  assertEquals(b.composed!.presses.slice(0, 5).map((p) => p.kind), ["home", "tab", "tab", "tab", "none"]);
  assertEquals(imgs.filter((s) => /^[0-3]:/.test(s)).map((s) => s.split(":")[1]), ["Home", "Mischer", "Audio", "Viewer"]);

  // Tab 2 (Taste 2) wählen
  let focused: unknown = "—";
  b.onFocusRequest = (id) => (focused = id);
  hid.pressKey(2, true); hid.pressKey(2, false);
  assertEquals([b.active, focused], ["r2", "r2"]);
  await b.flushNow();
  assertEquals(imgs.includes("8:Z0"), true); // Inhalt von a2 ab Zeile 1

  // Inhaltstaste (Zeile 1, Spalte 1 = Index 9) → nur a2
  hid.pressKey(9, true); hid.pressKey(9, false);
  assertEquals(l2, ["key 0,1,true", "key 0,1,false"]);
  assertEquals(l1, []);

  // Dial-Drehungen werden zusammengefasst (hier XL ohne Dials: Modell ignoriert) → kein Aufruf
  hid.turnDial(0, 1);
  await sleep(80);
  assertEquals(l2.length, 2);

  // Home
  hid.pressKey(0, true); hid.pressKey(0, false);
  assertEquals(b.active, null);
  await done();
});

Deno.test("Broker: Relayout-Ereignis des Elements baut neu auf; Inhaltsseite blättert", async () => {
  const { hid, b, imgs, done } = await rig();
  const a = fakeAdapter([], 3);
  const el = fakeEl(a);
  b.attach("r1", "M", el, "n1");
  b.focus("r1");
  await b.flushNow();
  assertEquals(b.composed!.presses[31], { kind: "contentPage" });
  hid.pressKey(31, true); hid.pressKey(31, false);
  await b.flushNow();
  assertEquals(imgs.includes("8:A1"), true);
  a.label = "Q";
  imgs.length = 0;
  el.dispatchEvent(new Event(RELAYOUT_EVENT));
  await b.flushNow();
  assertEquals(imgs, ["8:Q1"]); // nur die geänderte Taste
  await done();
});

Deno.test("Broker: Tab-Seiten blättern bei mehr Tabs als Tasten; detach des aktiven Tabs → Home", async () => {
  const { hid, b, done } = await rig();
  for (let i = 0; i < 10; i++) b.attach(`r${i}`, `T${i}`, fakeEl(fakeAdapter([])), `n${i}`);
  assertEquals(b.composed!.presses[6], { kind: "tabPage" });
  hid.pressKey(6, true); hid.pressKey(6, false);
  assertEquals(b.composed!.presses[1], { kind: "tab", id: "r5" });
  hid.pressKey(1, true); hid.pressKey(1, false);
  assertEquals(b.active, "r5");
  b.detach("r5");
  assertEquals(b.active, null);
  await done();
});

Deno.test("Broker „+“: Dial-Drehungen werden zusammengefasst und nur an den aktiven Adapter gegeben", async () => {
  const hid = new SimHid(modelForPid(0x0084)!);
  const dev = await DeckDevice.open(hid);
  const b = new DeckBroker(dev, raster);
  const l: string[] = [];
  b.attach("r1", "M", fakeEl(fakeAdapter(l)), "n1");
  b.focus("r1");
  hid.turnDial(0, 1); hid.turnDial(0, 2); hid.turnDial(1, -1);
  await sleep(90);
  assertEquals(l, ["dial 0,3", "dial 1,-1"]);
  hid.flick(700, 50, 100, 50);
  b.stop();
  await dev.close();
});

function tagAdapter(log: string[], tag: string, nd = 6): StreamDeckAdapter {
  return {
    getLayout: (ctx) => ({
      keys: [[{ label: `${tag}${ctx.cols}` }]],
      dials: Array.from({ length: Math.min(nd, ctx.dials) }, (_, i) => ({ label: tag, value: String(i) })),
    }),
    onKey: (r, c, d) => log.push(`${tag} key ${r},${c},${d}`),
    onDial: (i, d) => log.push(`${tag} dial ${i},${d}`),
  };
}
const press = (hid: SimHid, i: number) => { hid.pressKey(i, true); hid.pressKey(i, false); };

Deno.test("Split: Taste in der Kopfzeile fixiert den aktiven Tab links, rechts folgt der aktive Tab; Tasten und Dials getrennt", async () => {
  const store = memStore();
  const { hid, b, done } = await rig(store, 0x00c6);
  const la: string[] = [], lv: string[] = [];
  b.attach("a", "Audio", fakeEl(tagAdapter(la, "A")), "n1");
  b.attach("v", "Video", fakeEl(tagAdapter(lv, "V")), "n2");
  b.focus("a");
  assertEquals(b.composed!.presses[8], { kind: "split" }); // letzte Kopfzeilen-Taste
  press(hid, 8);
  assertEquals([b.split, b.pinned], [true, "a"]);
  // gleicher Tab rechts: dort zunächst leer
  assertEquals(b.composed!.presses[9], { kind: "content", row: 0, col: 0, side: "left" });
  assertEquals(b.composed!.presses[13], { kind: "none" });
  assertEquals(b.composed!.keys[9]?.side, "left");
  assertEquals(b.composed!.keys[13]?.side, "right");
  // anderen Tab wählen: rechts folgt
  press(hid, 2);
  assertEquals(b.active, "v");
  assertEquals(b.composed!.presses[13], { kind: "content", row: 0, col: 0, side: "right" });
  assertEquals(b.composed!.keys[9]?.label, "A4"); // links 4 Spalten
  assertEquals(b.composed!.keys[13]?.label, "V5"); // rechts 5 Spalten
  assertEquals(b.composed!.keys[2]?.side, "right");
  assertEquals(b.composed!.keys[1]?.side, "left");
  // Tasten
  press(hid, 9);
  press(hid, 13);
  assertEquals(la.filter((x) => x.includes("key")), ["A key 0,0,true", "A key 0,0,false"]);
  assertEquals(lv.filter((x) => x.includes("key")), ["V key 0,0,true", "V key 0,0,false"]);
  // Dials: 0–2 links, 3–5 rechts
  assertEquals(b.composed!.dials.map((d) => d?.side), ["left", "left", "left", "right", "right", "right"]);
  hid.turnDial(1, 2); hid.turnDial(4, -1);
  await sleep(120);
  assertEquals(la.filter((x) => x.includes("dial")), ["A dial 1,2"]);
  assertEquals(lv.filter((x) => x.includes("dial")), ["V dial 1,-1"]);
  // Merken
  assertEquals(store.v, { on: true, pinned: "a" });
  // Split aus: nur noch der aktive Tab, volle Breite
  press(hid, 8);
  assertEquals([b.split, b.pinned], [false, null]);
  assertEquals(b.composed!.keys[9]?.label, "V9");
  await done();
});

Deno.test("Split: Tab lang halten fixiert links; fixierten Tab rechts wählen tauscht die Seiten", async () => {
  const { hid, b, done } = await rig(memStore(), 0x006c);
  b.attach("a", "A", fakeEl(tagAdapter([], "A", 0)), "n1");
  b.attach("v", "V", fakeEl(tagAdapter([], "V", 0)), "n2");
  b.attach("c", "C", fakeEl(tagAdapter([], "C", 0)), "n3");
  b.focus("a");
  b.setSplit(true);
  press(hid, 2); // V rechts
  hid.pressKey(3, true);
  await sleep(600);
  hid.pressKey(3, false); // lang: C links
  assertEquals([b.pinned, b.active], ["c", "v"]);
  press(hid, 3); // C kurz = rechts → tauscht: V wandert nach links
  assertEquals([b.pinned, b.active], ["v", "c"]);
  await done();
});

Deno.test("Split: kleine Decks haben keine Split-Taste; gemerkter fixierter Tab wird beim Anmelden wiederhergestellt", async () => {
  const small = await rig(memStore({ on: true, pinned: "a" }), 0x0084);
  assertEquals(small.b.split, false);
  assertEquals(small.b.composed!.presses.some((p) => p.kind === "split"), false);
  await small.done();
  const big = await rig(memStore({ on: true, pinned: "a" }), 0x006c);
  big.b.attach("a", "A", fakeEl(tagAdapter([], "A", 0)), "n1");
  big.b.attach("v", "V", fakeEl(tagAdapter([], "V", 0)), "n2");
  assertEquals([big.b.split, big.b.pinned], [true, "a"]);
  assertEquals(big.b.composed!.keys[8]?.label, "A4");
  await big.done();
});

Deno.test("Split: Bildschirm-Klick auf die fixierte Kachel ändert nichts; Klick auf eine andere Kachel setzt nur die rechte Seite", async () => {
  const { b, done } = await rig(memStore(), 0x006c);
  b.attach("v", "Video", fakeEl(tagAdapter([], "V", 0)), "n1");
  b.attach("a", "Audio", fakeEl(tagAdapter([], "A", 0)), "n2");
  b.attach("m", "Viewer", fakeEl(tagAdapter([], "M", 0)), "n3");
  b.focus("v");
  b.setSplit(true); // links Video
  b.focus("a"); // Bildschirm: Audio nach vorn → rechts
  b.focus("v"); // Bildschirm: fixierte Kachel nach vorn → keine Änderung
  assertEquals([b.pinned, b.active], ["v", "a"]);
  b.focus("m");
  assertEquals([b.pinned, b.active], ["v", "m"]);
  await done();
});

Deno.test("Broker: App-Reiter in der Kopfzeile schalten um; Deck folgt mit dem Tab der Ansicht, sonst Home", async () => {
  const { hid, b, done } = await rig();
  const picked: string[] = [];
  const nav = { tabs: [{ id: "overview", label: "Übersicht" }, { id: "alarms", label: "Alarme" }], active: "overview", select: (id: string) => void picked.push(id) };
  b.attach("alarms", "Alarme", fakeEl(fakeAdapter([])), "alarms");
  b.setNav(nav);
  await b.flushNow();
  assertEquals(b.composed!.presses.slice(0, 4).map((p) => p.kind), ["home", "nav", "nav", "none"]);
  // „Alarme“ (Taste 2): Bildschirm wird geschaltet, das Deck zeigt den Tab „alarms“
  hid.pressKey(2, true); hid.pressKey(2, false);
  assertEquals(picked, ["alarms"]);
  assertEquals(b.active, "alarms");
  // „Übersicht“ (Taste 1): keine Deck-Ansicht dazu → Home
  hid.pressKey(1, true); hid.pressKey(1, false);
  assertEquals([picked[1], b.active], ["overview", null]);
  // Die Ansicht meldet sich erst nach dem Umschalten an → wird dann aktiv
  b.followNav("health");
  assertEquals(b.active, null);
  b.attach("health", "Health", fakeEl(fakeAdapter([])), "health");
  assertEquals(b.active, "health");
  // Modul-Reiter `mod:mcr:x` → Deck-Tab `mcr`
  b.attach("mcr", "MCR", fakeEl(fakeAdapter([])), "mcr");
  b.followNav("mod:mcr:main");
  assertEquals(b.active, "mcr");
  await done();
});

Deno.test("Broker: Seite der Kopfzeile bleibt beim Reiterwechsel; Alarm-Dauertaste rechts öffnet Alarme", async () => {
  const { hid, b, done } = await rig();
  const picked: string[] = [];
  const tabs = Array.from({ length: 12 }, (_, i) => ({ id: `n${i}`, label: `N${i}` }));
  b.setNav({ tabs, active: "n0", alarm: { crit: 1, warn: 0 }, select: (id) => void picked.push(id) });
  await b.flushNow();
  assertEquals(b.composed!.presses[7], { kind: "alarm" });
  assertEquals(b.composed!.keys[7]?.state, "error");
  // Blättern auf Seite 2 (Taste 6), dort einen Reiter wählen: Seite bleibt
  hid.pressKey(6, true); hid.pressKey(6, false);
  await b.flushNow();
  const firstOnPage2 = b.composed!.presses[1] as { id: string };
  hid.pressKey(1, true); hid.pressKey(1, false);
  b.setNav({ tabs, active: firstOnPage2.id, alarm: { crit: 1, warn: 0 }, select: (id) => void picked.push(id) });
  await b.flushNow();
  assertEquals((b.composed!.presses[1] as { id: string }).id, firstOnPage2.id);
  hid.pressKey(7, true); hid.pressKey(7, false);
  assertEquals(picked.at(-1), "alarms");
  await done();
});
