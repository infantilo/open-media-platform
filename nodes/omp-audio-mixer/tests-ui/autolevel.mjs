// Browsertest Kap. 141: Einpegeln und Pegelautomatik per Maus (Aufbau wie sync.mjs, Testton als Quelle).
// deno run -A tests-ui/autolevel.mjs [screenshot.png]
const NODE = Deno.env.get("MIXER_NODE") ?? "http://127.0.0.1:9791";
const PAGE = `<!doctype html><meta charset=utf-8><style>body{margin:0;background:#0b0c0e;color:#e8eaed;font-family:system-ui}</style><omp-audio-mixer-panel node-id="test"></omp-audio-mixer-panel><script src="/bundle.js"></script>`;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const json = (v) => new Response(JSON.stringify(v), { headers: { "content-type": "application/json" } });
const server = Deno.serve({ port: 18081, hostname: "127.0.0.1", onListen() {} }, async (req) => {
  const p = new URL(req.url).pathname;
  if (p === "/") return new Response(PAGE, { headers: { "content-type": "text/html" } });
  if (p === "/bundle.js") return new Response((await fetch(NODE + "/ui/bundle.js")).body, { headers: { "content-type": "text/javascript" } });
  if (p === "/api/v1/nodes") return json([]);
  const param = p.match(/^\/api\/v1\/nodes\/test\/params\/(.+)/);
  if (param) return new Response((await fetch(`${NODE}/params/${param[1]}`)).body);
  if (p === "/api/v1/nodes/test/stream/levelsUrl") {
    const url = (await (await fetch(`${NODE}/params/levelsUrl`)).json()).value;
    return new Response((await fetch(url)).body, { headers: { "content-type": "text/event-stream" } });
  }
  const method = p.match(/^\/api\/v1\/nodes\/test\/methods\/(.+)/);
  if (method) {
    const r = await fetch(`${NODE}/methods/${method[1]}`, { method: "POST", headers: { "content-type": "application/json" }, body: await req.text() });
    await r.body?.cancel();
    return new Response("{}", { status: r.status });
  }
  return new Response("{}", { status: 404 });
});
const param = async (name) => (await (await fetch(`${NODE}/params/${name}`)).json()).value;
const call = async (m, body = {}) => (await fetch(`${NODE}/methods/${m}`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body) })).body?.cancel();
if (!(await param("channels")).length) { await call("addChannel", { label: "Mikrofon" }); await sleep(2500); }
const [a] = await param("channels");
const c = `channel.${a.id}.`;
await call(c + "setMute", { muted: true });

const tab = await (await fetch("http://127.0.0.1:9333/json/new?about:blank", { method: "PUT" })).json();
const ws = new WebSocket(tab.webSocketDebuggerUrl);
await new Promise((r) => (ws.onopen = r));
let id = 0;
const waits = new Map(), errors = [];
ws.onmessage = (e) => {
  const d = JSON.parse(e.data);
  if (d.method === "Runtime.exceptionThrown") errors.push(d.params.exceptionDetails.exception?.description);
  waits.get(d.id)?.(d);
  waits.delete(d.id);
};
const send = (method, params = {}) => new Promise((r) => { waits.set(++id, r); ws.send(JSON.stringify({ id, method, params })); });
const ev = async (expression) => (await send("Runtime.evaluate", { expression, returnByValue: true, awaitPromise: true })).result.result.value;
await send("Runtime.enable");
await send("Emulation.setDeviceMetricsOverride", { width: 1600, height: 1000, deviceScaleFactor: 1, mobile: false });
await send("Page.navigate", { url: "http://127.0.0.1:18081/" });
await sleep(2500);
const APP = `document.querySelector('omp-audio-mixer-panel').app`;
await ev(`${APP}.select(${JSON.stringify(a.id)})`);
await sleep(500);
const find = (sel, text) => `[...${APP}.shadow.querySelectorAll('${sel}')].find(e=>e.textContent.startsWith(${JSON.stringify(text)}))`;
const click = async (sel, text) => {
  const b = await ev(`(()=>{const e=${find(sel, text)};if(!e)return null;e.scrollIntoView({block:'center'});const r=e.getBoundingClientRect();return{x:r.x+r.width/2,y:r.y+r.height/2}})()`);
  if (!b) throw new Error("Taste fehlt: " + text);
  for (const type of ["mousePressed", "mouseReleased"]) await send("Input.dispatchMouseEvent", { type, x: b.x, y: b.y, button: "left", clickCount: 1 });
};
const status = () => ev(`${APP}.shadow.querySelector('.c2-ag-st').textContent`);
const place = () => ev(`(()=>{const r=${APP}.shadow.querySelector('.c2-lev').getBoundingClientRect();return Math.round(r.y)})()`);
let fails = 0;
const ok = (name, cond, extra = "") => { console.log((cond ? "PASS " : "FAIL ") + name + (extra ? "  " + extra : "")); if (!cond) fails++; };

await click(".c2-tgl", "EINPEGELN");
await sleep(1200);
ok("Messung angezeigt", /Messe/.test(await status()), await status());
const before = await place();
await sleep(5500);
ok("Eingang gesetzt", /gesetzt/.test(await status()) && Math.abs(await param(c + "inputGain") + 11.9) < 0.5, `${await status()} · Node ${await param(c + "inputGain")}`);
ok("Statuswechsel verschiebt nichts", before === await place(), `${before} → ${await place()}`);
await click(".c2-tgl", "Rückgängig");
await sleep(2000);
ok("Rückgängig", await param(c + "inputGain") === 0, String(await param(c + "inputGain")));
await call(c + "setMute", { muted: false });
await click(".c2-tgl", "MIKROFON");
await sleep(5000);
const now = await ev(`${APP}.shadow.querySelector('.c2-lev-now').textContent`);
ok("Pegelautomatik an (Vorlage Mikrofon), Live-Anzeige", await param(c + "levelerEnabled") === true && await param(c + "levelerMaxCut") === 3 && /−.*dB · −?\d+ LUFS/.test(now), now);
const shot = Deno.args[0];
if (shot) {
  await ev(`${APP}.shadow.querySelector('.c2-ag').scrollIntoView({block:'start'})`);
  const r = await send("Page.captureScreenshot", { format: "png" });
  await Deno.writeFile(shot, Uint8Array.from(atob(r.result.data), (ch) => ch.charCodeAt(0)));
}
ok("keine JS-Fehler", errors.length === 0, errors.join(" | "));
await send("Page.close");
ws.close();
Deno.exit(fails ? 1 : 0);
