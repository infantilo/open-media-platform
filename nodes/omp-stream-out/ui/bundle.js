// Bedienfeld von omp-stream-out: Art (RTMP/HLS/DASH), Ziel, Bitraten, Start/Stopp, Zustand. Einstellungen werden mit
// „Übernehmen“ gesendet. Generische Node-Proxy-API: /api/v1/nodes/<id>/params/<name>.
const T = (() => {
  const D = {
    de: {
      mode: "Art", url: "RTMP-Ziel (ohne Stream-Key)", videoKbps: "Bild (kbit/s)", audioKbps: "Ton (kbit/s)", height: "Höhe", source: "wie Quelle",
      segment: "Segment (s)", apply: "Übernehmen", start: "Senden starten", stop: "Senden stoppen", playback: "Wiedergabeadresse", copy: "Kopieren",
      off: "Aus", waiting: "Wartet auf Bild", connecting: "Verbindet", playing: "Sendet", error: "Fehler", bitrate: "{n} kbit/s", retries: "Neustarts: {n}",
      keyYes: "Stream-Key: aus Datei", keyNo: "Stream-Key: keiner (OMP_STREAM_KEY_FILE)", fail: "Nicht übernommen: {p}", applied: "Übernommen",
      video: "Bild verbunden", audio: "Ton verbunden", none: "nicht verbunden",
      hint: "Quelle im Flow-Editor verbinden. Jede Änderung startet den Ausgang neu.",
    },
    en: {
      mode: "Type", url: "RTMP destination (without stream key)", videoKbps: "Video (kbit/s)", audioKbps: "Audio (kbit/s)", height: "Height", source: "as source",
      segment: "Segment (s)", apply: "Apply", start: "Start sending", stop: "Stop sending", playback: "Playback address", copy: "Copy",
      off: "Off", waiting: "Waiting for video", connecting: "Connecting", playing: "Sending", error: "Error", bitrate: "{n} kbit/s", retries: "Restarts: {n}",
      keyYes: "Stream key: from file", keyNo: "Stream key: none (OMP_STREAM_KEY_FILE)", fail: "Not applied: {p}", applied: "Applied",
      video: "Video connected", audio: "Audio connected", none: "not connected",
      hint: "Connect the source in the flow editor. Every change restarts the output.",
    },
  };
  const lang = document.documentElement.lang === "en" ? "en" : "de";
  return (k, p) => {
    let s = (D[lang] && D[lang][k]) ?? D.de[k] ?? k;
    if (p) for (const x in p) s = s.split("{" + x + "}").join(p[x]);
    return s;
  };
})();

function h(tag, attrs, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k === "class") el.className = v;
    else if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
    else el.setAttribute(k, v === true ? "" : v);
  }
  for (const kid of kids.flat()) {
    if (kid === null || kid === undefined || kid === false) continue;
    el.append(kid instanceof Node ? kid : document.createTextNode(String(kid)));
  }
  return el;
}

const STYLE = `
  :host { display: block; font-family: system-ui, sans-serif; color: var(--t, #e6e6e6); font-size: 12px;
    --bg: #1b1b1d; --bg3: #2c2c30; --bd: #3a3a40; --mut: #8a8a92; --acc: #4a90d9; --ok: #3fae4b; --err: #e05050; --warn: #c98a1d; }
  * { box-sizing: border-box; border-radius: 0; }
  button, input, select { font: inherit; color: inherit; }
  input, select { background: var(--bg); border: 1px solid var(--bd); padding: 4px 6px; }
  button { cursor: pointer; background: var(--bg3); border: 1px solid var(--bd); padding: 5px 12px; }
  button:hover:not(:disabled) { border-color: var(--acc); }
  button:disabled { opacity: .45; cursor: default; }
  .bar { display: flex; flex-wrap: wrap; gap: 10px; align-items: end; margin-bottom: 8px; min-height: 30px; }
  label { display: flex; flex-direction: column; gap: 2px; color: var(--mut); }
  input[type=number] { width: 90px; } .url { width: 320px; max-width: 100%; }
  .chip { display: inline-block; min-width: 130px; padding: 4px 10px; background: var(--bg3); font-weight: 600; text-align: center; }
  .chip.playing { background: var(--ok); color: #fff; } .chip.error { background: var(--err); color: #fff; }
  .chip.waiting, .chip.connecting { background: var(--warn); color: #fff; }
  .mut { color: var(--mut); } .err { color: var(--err); min-height: 16px; word-break: break-all; }
  code { user-select: all; word-break: break-all; }
`;

class OmpStreamOutPanel extends HTMLElement {
  connectedCallback() {
    const base = `/api/v1/nodes/${this.getAttribute("node-id")}`;
    const shadow = this.shadowRoot || this.attachShadow({ mode: "open" });
    const get = async (name) => { const r = await fetch(`${base}/params/${name}`); return r.ok ? (await r.json()).value : undefined; };
    const patch = async (name, value) => (await fetch(`${base}/params/${name}`, { method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ value }) })).ok;
    const msg = h("span", { class: "mut" });
    const dirty = new Set();

    const mode = h("select", {}, [["hls", "HLS"], ["dash", "DASH"], ["rtmp", "RTMP(S)"]].map(([v, l]) => h("option", { value: v }, l)));
    const url = h("input", { class: "url", placeholder: "rtmp://host/live" });
    const height = h("select", {}, [[0, T("source")], [1080, "1080"], [720, "720"], [540, "540"], [360, "360"]].map(([v, l]) => h("option", { value: v }, l)));
    const videoKbps = h("input", { type: "number", min: 100, max: 50000 });
    const audioKbps = h("input", { type: "number", min: 32, max: 512 });
    const segment = h("input", { type: "number", min: 1, max: 30 });
    const fields = [["stream.mode", mode, false], ["stream.url", url, false], ["stream.height", height, true], ["stream.videoKbps", videoKbps, true], ["stream.audioKbps", audioKbps, true], ["stream.segmentSeconds", segment, true]];
    const urlLabel = h("label", {}, T("url"), url);
    const segLabel = h("label", {}, T("segment"), segment);
    const byMode = () => { urlLabel.style.display = mode.value === "rtmp" ? "" : "none"; segLabel.style.display = mode.value === "rtmp" ? "none" : ""; };
    for (const [name, el] of fields) el.addEventListener("input", () => { dirty.add(name); apply.disabled = false; byMode(); });

    const apply = h("button", { disabled: true, onclick: async () => {
      const failed = [];
      for (const [name, el, num] of fields) {
        if (!dirty.has(name)) continue;
        if (await patch(name, num ? Number(el.value) : el.value)) dirty.delete(name); else failed.push(name.replace("stream.", ""));
      }
      apply.disabled = dirty.size === 0;
      msg.textContent = failed.length ? T("fail", { p: failed.join(", ") }) : T("applied");
      poll();
    } }, T("apply"));
    let enabled = false;
    const toggle = h("button", { onclick: async () => { await patch("stream.enabled", !enabled); poll(); } }, T("start"));
    const chip = h("span", { class: "chip" });
    const info = h("span", { class: "mut" });
    const inputs = h("span", { class: "mut" });
    const error = h("div", { class: "err" });
    const link = h("code", {});
    const playRow = h("div", { class: "bar" }, h("span", { class: "mut" }, T("playback")), link,
      h("button", { onclick: () => { const r = document.createRange(); r.selectNodeContents(link); const s = getSelection(); s.removeAllRanges(); s.addRange(r); if (navigator.clipboard) navigator.clipboard.writeText(link.textContent); else document.execCommand("copy"); } }, T("copy")));

    shadow.replaceChildren(h("style", {}, STYLE),
      h("div", { class: "bar" }, chip, toggle, info),
      h("div", { class: "bar" }, h("label", {}, T("mode"), mode), urlLabel, h("label", {}, T("height"), height), h("label", {}, T("videoKbps"), videoKbps), h("label", {}, T("audioKbps"), audioKbps), segLabel, apply, msg),
      playRow, h("div", { class: "bar" }, inputs), error, h("p", { class: "mut" }, T("hint")));

    const poll = async () => {
      try {
        const names = [...fields.map((f) => f[0]), "stream.enabled", "stream.state", "stream.lastError", "stream.bitrateKbps", "stream.reconnects", "stream.playbackUrl", "stream.keyConfigured", "connectedVideoFlowId", "connectedAudioFlowId"];
        const values = await Promise.all(names.map(get));
        const v = Object.fromEntries(names.map((n, i) => [n, values[i]]));
        for (const [name, el] of fields) if (!dirty.has(name) && shadow.activeElement !== el && v[name] !== undefined) el.value = String(v[name]);
        byMode();
        enabled = !!v["stream.enabled"];
        toggle.textContent = enabled ? T("stop") : T("start");
        const state = v["stream.state"] || "off";
        chip.textContent = T(state);
        chip.className = `chip ${state}`;
        const parts = [];
        if (state === "playing") parts.push(T("bitrate", { n: v["stream.bitrateKbps"] }));
        if (v["stream.reconnects"]) parts.push(T("retries", { n: v["stream.reconnects"] }));
        if (mode.value === "rtmp") parts.push(T(v["stream.keyConfigured"] ? "keyYes" : "keyNo"));
        info.textContent = parts.join(" · ");
        inputs.textContent = `${T("video")}: ${v.connectedVideoFlowId ? "✓" : T("none")} · ${T("audio")}: ${v.connectedAudioFlowId ? "✓" : T("none")}`;
        error.textContent = v["stream.lastError"] || "";
        link.textContent = v["stream.playbackUrl"] || "";
        playRow.style.display = v["stream.playbackUrl"] ? "" : "none";
      } catch { /* nächster Takt */ }
    };
    poll();
    this._i = setInterval(poll, 1000);
  }
  disconnectedCallback() { clearInterval(this._i); }
}
if (!customElements.get("omp-stream-out-panel")) customElements.define("omp-stream-out-panel", OmpStreamOutPanel);
