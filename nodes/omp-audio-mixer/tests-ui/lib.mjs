// Gemeinsames für die Browsertests: Proxy vor der Test-Instanz (Port 18081) und eine eigene Chromium-Seite (Port 9333).
export const NODE = Deno.env.get("MIXER_NODE") ?? "http://127.0.0.1:9791";
const PAGE = `<!doctype html><meta charset=utf-8><meta name=viewport content="width=device-width,initial-scale=1"><style>body{margin:0;background:#0b0c0e;color:#e8eaed;font-family:system-ui}</style><omp-audio-mixer-panel node-id="test"></omp-audio-mixer-panel><script src="/bundle.js"></script>`;
export const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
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
export const param = async (name) => (await (await fetch(`${NODE}/params/${name}`)).json()).value;
export const call = async (m, body = {}) => (await fetch(`${NODE}/methods/${m}`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body) })).body?.cancel();

export async function openPage(query = "") {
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
  await send("Page.navigate", { url: "http://127.0.0.1:18081/" + query });
  await sleep(2500);
  let fails = 0;
  const ok = (name, cond, extra = "") => { console.log((cond ? "PASS " : "FAIL ") + name + (extra ? "  " + extra : "")); if (!cond) fails++; };
  const shot = async (path) => { const r = await send("Page.captureScreenshot", { format: "png" }); await Deno.writeFile(path, Uint8Array.from(atob(r.result.data), (ch) => ch.charCodeAt(0))); };
  const close = async () => {
    ok("keine JS-Fehler", errors.length === 0, errors.join(" | "));
    await send("Page.close");
    ws.close();
    Deno.exit(fails ? 1 : 0);
  };
  return { send, ev, ok, shot, close };
}
