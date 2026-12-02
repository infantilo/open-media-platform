// Node-UI des Automatic Multiviewers: zeigt das Kachelbild (previewUrl) groß im Property-Panel,
// wie der Viewer, plus Untertitel-Overlay. Eigenes Mini-t(): Node-Bundles nutzen keine Shell-Imports.
const T = (() => {
  const D = { de: { loading: "lade Vorschau …", notConnected: "keine Quellen" }, en: { loading: "loading preview …", notConnected: "no sources" } };
  const lang = document.documentElement.lang === "en" ? "en" : "de";
  return (k) => (D[lang] && D[lang][k]) ?? D.de[k] ?? k;
})();

// Bilder per Push (WebSocket, jedes sofort, sobald der Node es fertig hat); kommt keiner zustande, Einzelbild-Polling wie
// zuvor. Nachricht binaer = JPEG, "noframe" = kein Bild; jedes verarbeitete Bild wird quittiert, damit sich nichts staut.
// Gleiche Funktion in omp-viewer und omp-multiviewer (Node-Bundles haben keine gemeinsamen Importe).
function showPictures(img, base, token) {
  const query = token ? `?access_token=${encodeURIComponent(token)}` : "";
  let ws, poll, retry, objectUrl, stopped = false, pollMs = 500;
  const stopPolling = () => { clearInterval(poll); poll = undefined; };
  const startPolling = () => {
    stopPolling();
    const next = () => { img.src = `${base}${query}${query ? "&" : "?"}_=${Date.now()}`; };
    next();
    poll = setInterval(() => { if (img.complete) next(); }, pollMs);
  };
  const connect = () => {
    ws = new WebSocket(`${location.protocol === "https:" ? "wss" : "ws"}://${location.host}${base}/ws${query}`);
    ws.onmessage = (ev) => {
      stopPolling();
      const ack = () => { if (ws.readyState === WebSocket.OPEN) ws.send("1"); };
      if (typeof ev.data === "string") {
        img.removeAttribute("src");
        img.dispatchEvent(new Event("error"));
        return;
      }
      const previous = objectUrl;
      objectUrl = URL.createObjectURL(ev.data);
      img.src = objectUrl;
      img.decode().catch(() => {}).finally(() => { if (previous) URL.revokeObjectURL(previous); ack(); });
    };
    ws.onclose = () => {
      if (stopped) return;
      if (!poll) startPolling();
      retry = setTimeout(connect, 3000);
    };
  };
  connect();
  return {
    setPollMs(ms) { pollMs = ms; if (poll) startPolling(); },
    stop() {
      stopped = true;
      stopPolling();
      clearTimeout(retry);
      ws.close();
      if (objectUrl) URL.revokeObjectURL(objectUrl);
    },
  };
}

class OmpMultiviewerPanel extends HTMLElement {
  connectedCallback() {
    const nodeId = this.getAttribute("node-id");
    const shadow = this.attachShadow({ mode: "open" });
    const style = document.createElement("style");
    style.textContent = `
      :host { display: block; font-family: sans-serif; color: #eee; }
      .wrap { position: relative; container-type: inline-size; aspect-ratio: 16 / 9; background: #000; border: 1px solid #444; box-sizing: border-box; }
      img { display: block; width: 100%; height: 100%; object-fit: fill; }
      .sub { position: absolute; left: 4%; right: 4%; bottom: 8%; text-align: center; color: #fff; font-size: 4.4cqw; font-weight: 600;
        white-space: pre-line; pointer-events: none; text-shadow: 0 0 3px #000, 1px 1px 2px #000; }
      .sub:empty { display: none; }
      .umds { position: absolute; inset: 0; display: grid; pointer-events: none; }
      .umds > div { position: relative; min-width: 0; }
      .umds span { position: absolute; left: 0; right: 0; bottom: 0; text-align: center; font-size: 13px; font-weight: 600; line-height: 1.3;
        color: #fff; background: rgba(0,0,0,.65); padding: 1px 4px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
      p { position: absolute; inset: 0; margin: 0; display: flex; align-items: center; justify-content: center; font-size: 12px; color: #888; }
    `;
    const token = localStorage.getItem("omp-auth-token");
    const getParam = async (name) => {
      const res = await fetch(`/api/v1/nodes/${nodeId}/params/${encodeURIComponent(name)}`);
      return res.ok ? (await res.json()).value : undefined;
    };
    const wrap = document.createElement("div");
    wrap.className = "wrap";
    const img = document.createElement("img");
    img.alt = "Vorschau";
    img.style.display = "none";
    const status = document.createElement("p");
    status.textContent = T("loading");
    const sub = document.createElement("div");
    sub.className = "sub";
    const umds = document.createElement("div");
    umds.className = "umds";
    wrap.append(img, status, umds, sub);
    // Quellenbezeichnung je Kachel als Overlay in fester, lesbarer Größe (gleiche Rasteraufteilung wie die Pipeline:
    // Spalten = aufgerundete Wurzel, Kachel 320×180), unabhängig von der Skalierung des Bildes.
    let lastInputs = "";
    const refreshUmds = async () => {
      const inputs = (await getParam("inputs")) || [];
      const key = JSON.stringify(inputs.map((i) => i.label));
      if (key === lastInputs) return;
      lastInputs = key;
      const n = inputs.length;
      const cols = n ? Math.ceil(Math.sqrt(n)) : 1;
      const rows = n ? Math.ceil(n / cols) : 1;
      wrap.style.aspectRatio = `${cols * 320} / ${rows * 180}`;
      umds.style.gridTemplateColumns = `repeat(${cols}, 1fr)`;
      umds.style.gridTemplateRows = `repeat(${rows}, 1fr)`;
      umds.replaceChildren(...inputs.map((i) => {
        const cell = document.createElement("div");
        const label = document.createElement("span");
        label.textContent = i.label;
        label.title = i.label;
        cell.append(label);
        return cell;
      }));
    };
    refreshUmds();
    this._umdInterval = setInterval(refreshUmds, 2000);
    img.addEventListener("load", () => { img.style.display = ""; status.style.display = "none"; });
    img.addEventListener("error", () => { img.style.display = "none"; status.textContent = T("notConnected"); status.style.display = ""; });
    this._pictures = showPictures(img, `/api/v1/nodes/${nodeId}/stream/previewUrl`, token);
    const refreshSubtitle = async () => { sub.textContent = (await getParam("subtitle")) || ""; };
    refreshSubtitle();
    this._subInterval = setInterval(refreshSubtitle, 500);
    shadow.append(style, wrap);
  }
  disconnectedCallback() {
    this._pictures?.stop();
    clearInterval(this._subInterval);
    clearInterval(this._umdInterval);
  }
}

if (!customElements.get("omp-multiviewer-panel")) {
  customElements.define("omp-multiviewer-panel", OmpMultiviewerPanel);
}
