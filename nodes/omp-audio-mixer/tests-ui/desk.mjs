// Browsertest Kap. 142 (Touch-Pult): Aufteilung je Displaygröße, Zielgrößen, drei Finger auf drei Fadern, kein Sprung
// beim Antippen, EIN/PFL/FEIN/SPERRE. Aufbau wie sync.mjs. deno run -A tests-ui/desk.mjs [bildordner]
import { call, openPage, param, sleep } from "./lib.mjs";

const want = ["Moderation", "Gast 1", "Gast 2", "Telefon", "Zuspiel A", "Zuspiel B", "Atmo", "Reserve"];
for (let i = (await param("channels")).length; i < want.length; i++) { await call("addChannel", { label: want[i] }); await sleep(700); }
await sleep(1500);
const ids = (await param("channels")).map((c) => c.id);
for (const id of ids) { await call(`channel.${id}.setGain`, { db: 0 }); await call(`channel.${id}.setMute`, { muted: false }); await call(`channel.${id}.setPfl`, { enabled: false }); }

const { send, ev, ok, shot, close } = await openPage("?view=desk");
const APP = `document.querySelector('omp-audio-mixer-panel').app`;
const out = Deno.args[0];
const size = async (width, height) => {
  await send("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 1, mobile: true });
  await send("Emulation.setTouchEmulationEnabled", { enabled: true, maxTouchPoints: 5 });
  await sleep(900);
};
const rects = () => ev(`(()=>{const s=${APP}.shadow;const all=[...s.querySelectorAll('button,select,.dk-track')].filter(e=>e.getClientRects().length&&getComputedStyle(e).visibility!=='hidden').map(e=>{const r=e.getBoundingClientRect();return{c:e.className||e.textContent,x:r.x,y:r.y,w:r.width,h:r.height}});return{all,sw:document.documentElement.scrollWidth,sh:document.documentElement.scrollHeight,strips:s.querySelectorAll('.dk-strip').length}})()`);

for (const [w, h, n] of [[800, 480, 6], [1024, 600, 8], [1280, 800, 8]]) {
  await size(w, h);
  const r = await rects();
  const outside = r.all.filter((e) => e.x < -0.5 || e.y < -0.5 || e.x + e.w > w + 0.5 || e.y + e.h > h + 0.5);
  ok(`${w}×${h}: ${n} Züge, nichts abgeschnitten, kein Rollbalken`, r.strips === n && !outside.length && r.sw <= w && r.sh <= h, `${r.strips} Züge · ${outside.length} außerhalb · Seite ${r.sw}×${r.sh}`);
  const on = r.all.filter((e) => e.c === "dk-on"), small = r.all.filter((e) => e.h < 39.5 || e.w < 32);
  ok(`${w}×${h}: Ziele groß genug (EIN ≥ 60 px hoch)`, on.every((e) => e.h >= 60 && e.w >= 60) && !small.length, `EIN ${Math.round(on[0]?.w)}×${Math.round(on[0]?.h)} · zu klein: ${small.map((e) => e.c + " " + Math.round(e.w) + "×" + Math.round(e.h)).join(", ") || "-"}`);
  if (out) await shot(`${out}/desk-${w}x${h}.png`);
}

await size(800, 480);
const box = (i, key) => ev(`(()=>{const e=[...${APP}.strips.values()][${i}].${key};const r=e.getBoundingClientRect();return{x:r.x+r.width/2,y:r.y+r.height/2,h:e.clientHeight}})()`);
const fingers = (type, points) => send("Input.dispatchTouchEvent", { type, touchPoints: points.map((p, id) => ({ x: p[0], y: p[1], id })) });
const gain = (i) => param(`channel.${ids[i]}.gain`);
const tracks = [await box(0, "track"), await box(1, "track"), await box(2, "track")];

for (const type of ["touchStart", "touchEnd"]) await fingers(type, type === "touchEnd" ? [] : [[tracks[3 - 1].x, tracks[2].y + 80]]);
await sleep(600);
ok("Antippen der Bahn lässt den Fader stehen", await gain(2) === 0, String(await gain(2)));

await fingers("touchStart", tracks.map((t) => [t.x, t.y]));
for (let s = 1; s <= 12; s++) await fingers("touchMove", tracks.map((t, i) => [t.x, t.y + (i + 1) * 4 * s]));
await fingers("touchEnd", []);
await sleep(1200);
const moved = [await gain(0), await gain(1), await gain(2), await gain(3)];
ok("drei Finger, drei Fader, je nach eigenem Weg", moved[0] < -5 && moved[1] < moved[0] - 3 && moved[2] < moved[1] - 3 && moved[3] === 0, moved.map((v) => v.toFixed(1)).join(" / "));

const tap = async (p) => { await fingers("touchStart", [[p.x, p.y]]); await fingers("touchEnd", []); await sleep(500); };
const button = async (sel) => ev(`(()=>{const r=${APP}.shadow.querySelector('${sel}').getBoundingClientRect();return{x:r.x+r.width/2,y:r.y+r.height/2}})()`);
const t3 = await box(3, "track");
const drag = async (t, px) => { await fingers("touchStart", [[t.x, t.y]]); for (let s = 1; s <= 10; s++) await fingers("touchMove", [[t.x, t.y + (px * s) / 10]]); await fingers("touchEnd", []); await sleep(900); };
await drag(t3, 60);
const coarse = await gain(3);
await call(`channel.${ids[3]}.setGain`, { db: 0 }); await sleep(2200);
await tap(await button(".dk-fine"));
await drag(t3, 60);
ok("FEIN bewegt deutlich weniger", await gain(3) < 0 && await gain(3) > coarse / 2.5, `grob ${coarse.toFixed(1)} · fein ${(await gain(3)).toFixed(1)}`);
await tap(await button(".dk-fine"));
const db = await box(3, "db");
await tap(db); await sleep(0);
await fingers("touchStart", [[db.x, db.y]]); await fingers("touchEnd", []);
await fingers("touchStart", [[db.x, db.y]]); await fingers("touchEnd", []);
await sleep(900);
ok("Doppeltipp auf die dB-Zahl setzt 0 dB", await gain(3) === 0, String(await gain(3)));

await tap(await box(0, "on"));
ok("EIN schaltet den Kanal ab (mute)", await param(`channel.${ids[0]}.mute`) === true);
await tap(await box(0, "on"));
ok("und wieder ein", await param(`channel.${ids[0]}.mute`) === false);
await tap(await box(1, "pfl"));
ok("PFL", await param(`channel.${ids[1]}.pfl`) === true);
await tap(await button(".dk-clr"));
ok("PFL löschen", await param(`channel.${ids[1]}.pfl`) === false);

await tap(await button(".dk-lock"));
const before = await gain(0);
await drag(tracks[0], -60);
await tap(await box(0, "on"));
ok("SPERRE: Fader und EIN ohne Wirkung", await gain(0) === before && await param(`channel.${ids[0]}.mute`) === false);
if (out) await shot(`${out}/desk-gesperrt.png`);
const lock = await button(".dk-lock");
await tap(lock);
ok("kurzer Tipp entsperrt nicht", await ev(`${APP}.locked`) === true);
await fingers("touchStart", [[lock.x, lock.y]]); await sleep(1200); await fingers("touchEnd", []); await sleep(400);
ok("1 s halten entsperrt", await ev(`${APP}.locked`) === false);

// Seiten: Editor mit Speichern, gespeichert im Node, anderer Browserstand sieht sie auch.
const click = async (expr) => { const p = await ev(`(()=>{const e=${expr};const r=e.getBoundingClientRect();return{x:r.x+r.width/2,y:r.y+r.height/2}})()`); await tap(p); };
const S = `${APP}.shadow`;
await click(`${S}.querySelector('.dk-edit')`);
await ev(`(()=>{const d=${S}.querySelector('.dk-dlg');const i=d.querySelector('input');i.value='Mikros';i.dispatchEvent(new Event('input'));})()`);
if (out) await shot(`${out}/desk-seiten.png`);
await click(`${S}.querySelector('.dk-discard')`);
ok("Verwerfen speichert nichts", await param("deskPages") === "[]");
await click(`${S}.querySelector('.dk-edit')`);
await ev(`(()=>{const d=${S}.querySelector('.dk-dlg');const i=d.querySelector('input');i.value='Mikros';i.dispatchEvent(new Event('input'));d.querySelectorAll('.dk-dlg-page')[0].querySelectorAll('button')[1].click();})()`);
await click(`${S}.querySelector('.dk-save')`);
await sleep(900);
const pages = JSON.parse(await param("deskPages"));
ok("Speichern legt die Seiten im Node ab", pages[0].label === "Mikros" && pages[0].channels.length === 5, JSON.stringify(pages.map((p) => [p.label, p.channels.length])));
ok("Pult zeigt die gespeicherte Seite", await ev(`${APP}.pagesBar.firstChild.textContent`) === "Mikros" && await ev(`${APP}.strips.size`) === 5);
const state = (await (await fetch((Deno.env.get("MIXER_NODE") ?? "http://127.0.0.1:9791") + "/state")).json()).state;
ok("Seiten stehen im gesicherten Zustand", state.deskPages?.[0]?.label === "Mikros");
await call("setDeskPages", { json: "[]" });
await sleep(1200);

// Kanalblatt: Öffnen und Schließen verschiebt nichts.
await click(`[...${APP}.strips.values()][0].name`); await click(`[...${APP}.strips.values()][0].name`);
const places = () => ev(`JSON.stringify([...${S}.querySelectorAll('.dk-strip,.dk-strip>*,.dk-head>*,.dk-rail>*')].map(e=>{const r=e.getBoundingClientRect();return[Math.round(r.x),Math.round(r.y),Math.round(r.width),Math.round(r.height)]}))`);
const closed = await places();
await click(`[...${APP}.strips.values()][0].name`);
const open = await places();
if (out) await shot(`${out}/desk-blatt.png`);
const inside = await ev(`(()=>{const s=${S}.querySelector('.dk-sheet').getBoundingClientRect();const all=[...${S}.querySelectorAll('.dk-sheet button')].filter(b=>getComputedStyle(b).visibility!=='hidden').map(b=>b.getBoundingClientRect());return all.every(r=>r.left>=s.left&&r.right<=s.right+0.5&&r.bottom<=s.bottom+0.5&&r.height>=36&&r.width>=36)})()`);
ok("Kanalblatt offen: nichts verschoben, alle Tasten im Blatt und groß genug", open === closed && inside, `verschoben ${open !== closed} · innen ${inside}`);
await click(`${S}.querySelector('.dk-plus')`);
ok("Eingang +1 dB", await param(`channel.${ids[0]}.inputGain`) === 1, String(await param(`channel.${ids[0]}.inputGain`)));
await click(`[...${S}.querySelectorAll('.dk-sheet button')].find(b=>b.textContent==='COMP')`);
ok("COMP ein", await param(`channel.${ids[0]}.compEnabled`) === true);
await click(`[...${S}.querySelectorAll('.dk-sheet button')].find(b=>b.textContent==='MIKROFON')`);
ok("Pegelautomatik Mikrofon", await param(`channel.${ids[0]}.levelerEnabled`) === true);
await click(`${S}.querySelector('.dk-x')`);
ok("Schließen verschiebt nichts", await places() === closed && await ev(`!${S}.querySelector('.dk-sheet')`));
await close();
