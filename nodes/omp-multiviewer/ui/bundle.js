// Node-UI des Automatic Multiviewers: zeigt das Kachelbild (previewUrl) groß im Property-Panel,
// wie der Viewer, plus Untertitel-Overlay. Eigenes Mini-t(): Node-Bundles nutzen keine Shell-Imports.
const T = (() => {
  const D = { de: { loading: "lade Vorschau …", notConnected: "keine Quellen", frameRate: "Bildrate", fps: "{fps} Bilder/s" }, en: { loading: "loading preview …", notConnected: "no sources", frameRate: "Frame rate", fps: "{fps} fps" } };
  const lang = document.documentElement.lang === "en" ? "en" : "de";
  return (k, p = {}) => ((D[lang] && D[lang][k]) ?? D.de[k] ?? k).replace(/\{(\w+)\}/g, (_, n) => p[n] ?? "");
})();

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
      .fps-control {
        display: flex; align-items: center; gap: 6px; margin-top: 6px;
      }
      .fps-control label { font-size: 11px; color: #aaa; }
      .fps-control select {
        background: #333; color: #eee; border: 1px solid #555; border-radius: 3px;
        font-size: 11px; padding: 2px 4px;
      }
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
    this._img = img;
    globalThis.ompPictures.attach(img, nodeId);
    const refreshSubtitle = async () => { sub.textContent = (await getParam("subtitle")) || ""; };
    refreshSubtitle();
    this._subInterval = setInterval(refreshSubtitle, 500);
    // Bildrate der Vorschau, wie im Viewer: Takt des Nodes und Abrufintervall hier gemeinsam.
    const fpsRow = document.createElement("div");
    fpsRow.className = "fps-control";
    const fpsLabel = document.createElement("label");
    fpsLabel.textContent = T("frameRate");
    fpsLabel.htmlFor = "fps-select";
    const fpsSelect = document.createElement("select");
    fpsSelect.id = "fps-select";
    for (const fps of [1, 2, 5, 10, 15, 25]) {
      const opt = document.createElement("option");
      opt.value = String(fps);
      opt.textContent = T("fps", { fps });
      fpsSelect.appendChild(opt);
    }
    fpsSelect.value = "5";
    fpsRow.append(fpsLabel, fpsSelect);
    const setPoll = (fps) => globalThis.ompPictures.setPollMs(img, Math.max(20, Math.round(1000 / fps)));
    getParam("previewFps").then((fps) => {
      if (!fps) return;
      fpsSelect.value = String(fps);
      setPoll(fps);
    });
    fpsSelect.addEventListener("change", () => {
      const fps = Number(fpsSelect.value);
      fetch(`/api/v1/nodes/${nodeId}/params/previewFps`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ value: fps }),
      });
      setPoll(fps);
    });
    shadow.append(style, wrap, fpsRow);
  }
  disconnectedCallback() {
    if (this._img) globalThis.ompPictures.detach(this._img);
    clearInterval(this._subInterval);
    clearInterval(this._umdInterval);
  }
}

if (!customElements.get("omp-multiviewer-panel")) {
  customElements.define("omp-multiviewer-panel", OmpMultiviewerPanel);
}
