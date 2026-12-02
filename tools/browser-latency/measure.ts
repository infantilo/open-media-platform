// Latenz MXL -> Browser fuer die Vorschau. Voraussetzung: Stack mit OMP_SOURCE_TIMESTAMP_STRIP=1 gestartet,
// Workflow omp-source -> omp-viewer laeuft (tools/loadtest/media.py setup). Quelle und Browser auf demselben Rechner.
//   deno run -A tools/browser-latency/measure.ts <viewerNodeId> [Sekunden=12] [fps=5,10,25] [modus=poll]
const [nodeId, secs = "12", fpsList = "5,10,25", mode = "poll"] = Deno.args;
const BASE = Deno.env.get("OMP_URL") ?? "http://localhost:8000";
const login = await (await fetch(`${BASE}/api/v1/auth/login`, {
  method: "POST",
  body: JSON.stringify({ username: "admin", password: Deno.env.get("OMP_ADMIN_PASSWORD") ?? "adminpass123" }),
})).json();
const token: string = login.token;
const auth = { Authorization: `Bearer ${token}`, "content-type": "application/json" };

const profile = await Deno.makeTempDir();
const chrome = new Deno.Command("chromium", {
  args: ["--headless=new", "--remote-debugging-port=9333", `--user-data-dir=${profile}`, "--no-first-run", "about:blank"],
  stdout: "null",
  stderr: "null",
}).spawn();

// Laeuft im Browser. Latenz = Zeitpunkt, an dem ein NEUES Bild dekodiert vorliegt, minus Erzeugungszeit.
// Alter = Alter des gerade sichtbaren Bildes, alle 10 ms abgetastet.
function probe(nodeId: string, token: string, pollMs: number, secs: number, mode: string) {
  const url = () => `/api/v1/nodes/${nodeId}/stream/previewUrl?access_token=${encodeURIComponent(token)}&_=${Date.now()}`;
  const canvas = document.createElement("canvas");
  const lat: number[] = [], age: number[] = [];
  let shown = 0, loads = 0, errors = 0;
  const decode = (src: CanvasImageSource, w: number, h: number) => {
    canvas.width = w;
    canvas.height = Math.max(2, Math.floor(h / 40));
    const g = canvas.getContext("2d", { willReadFrequently: true })!;
    g.drawImage(src, 0, 0);
    const y = Math.floor(canvas.height / 2);
    const row = g.getImageData(0, y, w, 1).data;
    const bits = Array.from({ length: 49 }, (_, i) => row[Math.floor((i + 0.5) * w / 49) * 4] > 126 ? 1 : 0);
    if (!bits[0]) return null;
    let ts = 0;
    for (let i = 1; i < 45; i++) ts = ts * 2 + bits[i];
    let chk = 0, sum = 0, rest = ts;
    for (let i = 45; i < 49; i++) chk = chk * 2 + bits[i];
    for (let k = 0; k < 11; k++) { sum += rest % 16; rest = Math.floor(rest / 16); }
    if (sum % 16 !== chk) return null;
    const epoch = 2 ** 44;
    return Math.floor(Date.now() / epoch) * epoch + ts;
  };
  const seen = (ts: number | null) => {
    loads++;
    if (ts === null || ts <= shown) return;
    shown = ts;
    lat.push(Date.now() - ts);
  };
  const img = document.createElement("img");
  document.body.append(img);
  img.onload = () => seen(decode(img, img.naturalWidth, img.naturalHeight));
  img.onerror = () => errors++;
  // mode "push": dieselbe Funktion wie im Viewer-Bundle (aus der Datei geladen), sonst reines Polling.
  const pictures = mode === "push"
    ? (globalThis as any).showPictures(img, `/api/v1/nodes/${nodeId}/stream/previewUrl`, token)
    : (img.src = url(), undefined);
  const poll = pictures ? undefined : setInterval(() => { if (img.complete) img.src = url(); }, pollMs);
  const sample = setInterval(() => { if (shown) age.push(Date.now() - shown); }, 10);
  return new Promise((resolve) => setTimeout(() => {
    clearInterval(poll);
    clearInterval(sample);
    pictures?.stop();
    img.remove();
    const stat = (a: number[]) => {
      const s = [...a].sort((x, y) => x - y);
      return s.length ? { mittel: Math.round(s.reduce((x, y) => x + y, 0) / s.length), p50: s[s.length >> 1], p95: s[Math.floor(s.length * 0.95)], max: s[s.length - 1] } : null;
    };
    resolve({ neueBilderProS: +(lat.length / secs).toFixed(1), abrufeProS: +(loads / secs).toFixed(1), fehler: errors, latenzMs: stat(lat.slice(2)), alterMs: stat(age.slice(100)) });
  }, secs * 1000));
}

try {
  let target;
  for (let i = 0; i < 50 && !target; i++) {
    await new Promise((r) => setTimeout(r, 200));
    try {
      target = (await (await fetch("http://127.0.0.1:9333/json/list")).json()).find((t: { type: string }) => t.type === "page");
    } catch { /* Chromium startet noch */ }
  }
  const ws = new WebSocket(target.webSocketDebuggerUrl);
  await new Promise((r) => ws.onopen = r);
  let id = 0;
  const pending = new Map<number, (v: any) => void>();
  ws.onmessage = (m) => { const d = JSON.parse(m.data); pending.get(d.id)?.(d.result); };
  const send = (method: string, params: unknown) =>
    new Promise<any>((r) => { pending.set(++id, r); ws.send(JSON.stringify({ id, method, params })); });
  await send("Page.navigate", { url: `${BASE}/` /* Shell-Seite: ihre CSP gilt auch fuer die Messung */ });
  await new Promise((r) => setTimeout(r, 1000));
  const bundle = await Deno.readTextFile(new URL("../../nodes/omp-viewer/ui/bundle.js", import.meta.url));
  const helper = bundle.slice(bundle.indexOf("function showPictures"), bundle.indexOf("\n}\n", bundle.indexOf("function showPictures")) + 3);
  await send("Runtime.evaluate", { expression: `globalThis.showPictures = ${helper}` });
  for (const fps of fpsList.split(",").map(Number)) {
    await (await fetch(`${BASE}/api/v1/nodes/${nodeId}/params/previewFps`, { method: "PATCH", headers: auth, body: JSON.stringify({ value: fps }) })).body?.cancel();
    await new Promise((r) => setTimeout(r, 1500));
    // Takt wie nodes/omp-viewer/ui/bundle.js: vor der Wahl 500 ms, danach 1000/fps.
    const pollMs = fps === 5 ? 200 : Math.max(20, Math.round(1000 / fps));
    const res = await send("Runtime.evaluate", {
      expression: `(${probe})(${JSON.stringify(nodeId)}, ${JSON.stringify(token)}, ${pollMs}, ${Number(secs)}, ${JSON.stringify(mode)})`,
      awaitPromise: true,
      returnByValue: true,
    });
    console.log(`previewFps=${fps} ${mode}`, JSON.stringify(res.result?.value ?? res));
  }
  ws.close();
} finally {
  chrome.kill();
  await chrome.status;
  await Deno.remove(profile, { recursive: true }).catch(() => {});
}
