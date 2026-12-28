// Browsertest C0 gegen eine eigene Test-Instanz (s. README): ein Proxy verzögert die Befehle abwechselnd stark und
// kaum. Geprüft wird: der letzte Faderwert stimmt immer, und ein fremdes Mute erscheint während des Ziehens sofort.
// Braucht: Node auf :9791, stubreg.py, Chromium mit --remote-debugging-port=9333.
// deno run -A tests-ui/sync.mjs
const NODE = Deno.env.get("MIXER_NODE") ?? "http://127.0.0.1:9791";
const PAGE = `<!doctype html><meta charset=utf-8><style>body{margin:0;background:#0b0c0e;color:#e8eaed}</style><omp-audio-mixer-panel node-id="test"></omp-audio-mixer-panel><script src="/bundle.js"></script>`;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const json = (v) => new Response(JSON.stringify(v), { headers: { "content-type": "application/json" } });
let posts = 0;

const server = Deno.serve({ port: 18081, hostname: "127.0.0.1", onListen() {} }, async (req) => {
  const p = new URL(req.url).pathname;
  if (p === "/") return new Response(PAGE, { headers: { "content-type": "text/html" } });
  const old = Deno.env.get("BUNDLE_FILE"); // Gegenprobe mit einem anderen Stand
  if (p === "/bundle.js") return new Response(old ? await Deno.readTextFile(old) : (await fetch(NODE + "/ui/bundle.js")).body, { headers: { "content-type": "text/javascript" } });
  if (p === "/api/v1/nodes") return json([]);
  const param = p.match(/^\/api\/v1\/nodes\/test\/params\/(.+)/);
  if (param) return new Response((await fetch(`${NODE}/params/${param[1]}`)).body);
  const method = p.match(/^\/api\/v1\/nodes\/test\/methods\/(.+)/);
  if (method) {
    const body = await req.text();
    await sleep(posts++ % 2 ? 40 : 450);
    const r = await fetch(`${NODE}/methods/${method[1]}`, { method: "POST", headers: { "content-type": "application/json" }, body });
    await r.body?.cancel();
    return json({});
  }
  return new Response("{}", { status: 404 });
});

const param = async (name) => (await (await fetch(`${NODE}/params/${name}`)).json()).value;
const call = async (m, body = {}) => (await fetch(`${NODE}/methods/${m}`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body) })).body?.cancel();
while ((await param("channels")).length < 2) { await call("addChannel", { label: `Kanal ${Date.now() % 1000}` }); await sleep(1500); }
const [a, b] = await param("channels");
await call(`channel.${b.id}.setMute`, { muted: false });
await call(`channel.${a.id}.setGain`, { db: 0 });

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
await send("Emulation.setDeviceMetricsOverride", { width: 1400, height: 900, deviceScaleFactor: 1, mobile: false });
await send("Page.navigate", { url: "http://127.0.0.1:18081/" });
await sleep(2500);

const APP = `document.querySelector('omp-audio-mixer-panel').app`;
const box = (channel, key) => ev(`(()=>{const r=${APP}.views.get(${JSON.stringify(channel)})?.${key}?.getBoundingClientRect();return r&&{x:r.x,y:r.y,w:r.width,h:r.height}})()`);
const mouse = (type, x, y) => send("Input.dispatchMouseEvent", { type, x, y, button: "left", buttons: 1, clickCount: 1 });
let fails = 0;
const ok = (name, cond, extra = "") => { console.log((cond ? "PASS " : "FAIL ") + name + (extra ? "  " + extra : "")); if (!cond) fails++; };

const r = await box(a.id, "range");
if (!r) throw new Error("Fader nicht gefunden");
const x = r.x + r.w / 2;
await mouse("mousePressed", x, r.y + r.h * 0.3);
for (let i = 1; i <= 20; i++) { await mouse("mouseMoved", x, r.y + r.h * (0.3 + 0.02 * i)); await sleep(60); }
const t0 = Date.now();
await call(`channel.${b.id}.setMute`, { muted: true });
let seen = null;
for (let i = 0; i < 40 && seen === null; i++) {
  await mouse("mouseMoved", x, r.y + r.h * (0.7 + (i % 2) * 0.01));
  if (await ev(`${APP}.views.get(${JSON.stringify(b.id)}).mute.getAttribute('aria-pressed')==='true'`)) seen = Date.now() - t0;
  await sleep(60);
}
ok("fremdes Mute erscheint während des Ziehens in unter 1 s", seen !== null && seen < 1000, `${seen} ms`);
for (let i = 1; i <= 15; i++) { await mouse("mouseMoved", x, r.y + r.h * (0.7 - 0.025 * i)); await sleep(30); }
await mouse("mouseReleased", x, r.y + r.h * 0.325);
const shown = () => ev(`${APP}.state.channels.find(c=>c.id===${JSON.stringify(a.id)}).gainDb`);
const last = await shown();
await sleep(3500);
const node = await param(`channel.${a.id}.gain`), after = await shown();
ok("letzter Faderwert kommt am Node an und bleibt stehen", Math.abs(node - last) < 0.05 && Math.abs(after - last) < 0.05, `losgelassen ${last.toFixed(2)} · Node ${node.toFixed(2)} · Anzeige ${after.toFixed(2)}`);
ok("keine JS-Fehler", errors.length === 0, errors.join(" | "));
await send("Page.close");
ws.close();
await server.shutdown();
Deno.exit(fails ? 1 : 0);
