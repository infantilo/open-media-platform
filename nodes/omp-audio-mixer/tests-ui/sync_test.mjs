// deno test --allow-read nodes/omp-audio-mixer/tests-ui/sync_test.mjs
const src = await Deno.readTextFile(new URL("../ui/06-sync.js", import.meta.url));
const { MixerSync } = new Function(src + "; return { MixerSync };")();
const eq = (a, b, m) => { if (JSON.stringify(a) !== JSON.stringify(b)) throw new Error(`${m ?? ""} ${JSON.stringify(a)} != ${JSON.stringify(b)}`); };
const doc = (g1, m1, m2) => ({ channels: [{ id: "a", gainDb: g1, mute: m1 }, { id: "b", gainDb: 0, mute: m2 }] });

Deno.test("fremde Änderungen kommen während der Bedienung sofort an, die eigene bleibt", () => {
  let t = 0;
  const s = new MixerSync(async () => {}, () => t, () => 1);
  let local = s.merge(undefined, doc(0, false, false));
  local.channels[0].gainDb = -12;
  s.queue("channel.a.setGain", { db: -12 }, "a.gain");
  local = s.merge(local, doc(-3, true, true)); // Echo eines alten Werts; fremdes Mute auf a und b
  eq(local.channels[0], { id: "a", gainDb: -12, mute: true });
  eq(local.channels[1].mute, true);
  // Zurück auf den Ausgangswert gezogen: ein Echo dazwischen darf trotzdem nicht durchschlagen.
  local.channels[0].gainDb = 0;
  local = s.merge(local, doc(-5, true, true));
  eq(local.channels[0].gainDb, 0);
});

Deno.test("nach Ablauf der Sperre gilt wieder der Node", async () => {
  let t = 0;
  const s = new MixerSync(async () => {}, () => t, () => 1);
  let local = s.merge(undefined, doc(0, false, false));
  local.channels[0].gainDb = -12;
  s.queue("channel.a.setGain", { db: -12 }, "a.gain");
  await s.flush();
  t = 2000;
  eq(s.merge(local, doc(-6, false, false)).channels[0].gainDb, -6);
});

Deno.test("je Regler nur eine Anfrage unterwegs, der neueste Wert kommt zuletzt an", async () => {
  const sent = [], open = [];
  const s = new MixerSync((m, a) => new Promise((r) => { sent.push(a.db); open.push(r); }), () => 0, () => 1);
  s.queue("channel.a.setGain", { db: -1 }, "a.gain");
  const first = s.flush();
  s.queue("channel.a.setGain", { db: -2 }, "a.gain");
  s.queue("channel.a.setGain", { db: -3 }, "a.gain");
  await s.flush(); // erste Anfrage läuft noch
  eq(sent, [-1]);
  open.shift()();
  await first;
  const second = s.flush();
  eq(sent, [-1, -3]);
  open.shift()();
  await second;
});

Deno.test("syncObject: Reihenfolge-Sperre hält die lokale Sortierung", () => {
  const s = new MixerSync(async () => {}, () => 0, () => 1);
  s.touch("order");
  const merged = s.merge({ channels: [{ id: "b" }, { id: "a" }] }, { channels: [{ id: "a" }, { id: "b" }] });
  eq(merged.channels.map((c) => c.id), ["b", "a"]);
});
