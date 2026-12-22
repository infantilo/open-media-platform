// Bedienfeld von omp-tally-gateway: Zuordnung Quelle → Anzeigenadresse, Ziele (TSL-UMD), Live-Lampen. Gespeichert wird nur
// mit „Speichern“. Generische Node-Proxy-API: /api/v1/nodes/<id>/params/<name>, /methods/<name>.
const T = (() => {
  const D = {
    de: {
      entries: "Anzeigen", outputs: "Ziele", source: "Quelle (Node-Name)", index: "Adresse", text: "Beschriftung", live: "Live",
      addEntry: "Anzeige hinzufügen", addAll: "Alle Quellen ohne Adresse ergänzen", addOutput: "Ziel hinzufügen", remove: "Entfernen",
      host: "Host", port: "Port", version: "Version", transport: "Transport", screen: "Bildschirm (V5)", brightness: "Helligkeit",
      lamps: "Lampen", all: "alle", lh: "links", rh: "rechts", txt: "Schrift", state: "Zustand", sent: "{n} Pakete",
      save: "Speichern", revert: "Verwerfen", dirty: "Ungespeicherte Änderungen", saved: "Gespeichert", fail: "Nicht gespeichert: {d}",
      empty: "Noch keine Anzeige zugeordnet.", noOutput: "Noch kein Ziel — es wird nichts gesendet.",
      hint: "Rot, sobald ein Bildmischer oder Umschalter die Quelle auf Sendung hat. Ein Vorschau-Tally gibt es nicht.",
    },
    en: {
      entries: "Displays", outputs: "Destinations", source: "Source (node name)", index: "Address", text: "Label", live: "Live",
      addEntry: "Add display", addAll: "Add all sources without address", addOutput: "Add destination", remove: "Remove",
      host: "Host", port: "Port", version: "Version", transport: "Transport", screen: "Screen (V5)", brightness: "Brightness",
      lamps: "Lamps", all: "all", lh: "left", rh: "right", txt: "text", state: "State", sent: "{n} packets",
      save: "Save", revert: "Discard", dirty: "Unsaved changes", saved: "Saved", fail: "Not saved: {d}",
      empty: "No display assigned yet.", noOutput: "No destination yet — nothing is sent.",
      hint: "Red while a video mixer or switcher has the source on air. There is no preview tally.",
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
    else if (k === "style") el.style.cssText = v;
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
  :host { display: block; position: relative; font-family: system-ui, sans-serif; color: var(--t, #e6e6e6); font-size: 12px;
    --bg: #1b1b1d; --bg2: #232326; --bg3: #2c2c30; --bd: #3a3a40; --mut: #8a8a92; --acc: #4a90d9; --err: #e05050; }
  * { box-sizing: border-box; border-radius: 0; }
  button, input, select { font: inherit; color: inherit; }
  input, select { background: var(--bg); border: 1px solid var(--bd); padding: 4px 6px; }
  input[type=number] { width: 76px; }
  button { cursor: pointer; background: var(--bg3); border: 1px solid var(--bd); padding: 4px 10px; }
  button:hover:not(:disabled) { border-color: var(--acc); }
  button:disabled { opacity: .45; cursor: default; }
  .bar { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; margin-bottom: 8px; min-height: 28px; }
  .msg { color: var(--mut); min-width: 200px; } .msg.err { color: var(--err); }
  h3 { font-size: 12px; margin: 10px 0 4px; }
  table { border-collapse: collapse; width: 100%; }
  th { font-size: 9px; text-transform: uppercase; letter-spacing: .05em; color: var(--mut); text-align: left; padding: 2px 4px; }
  td { padding: 2px 4px; vertical-align: middle; }
  .lamp { display: inline-block; width: 26px; height: 16px; background: var(--bg3); border: 1px solid var(--bd); }
  .lamp.on { background: var(--err); border-color: var(--err); }
  .err { color: var(--err); } .hint { color: var(--mut); } .wrap { overflow-x: auto; }
`;

class OmpTallyPanel extends HTMLElement {
  connectedCallback() {
    const base = `/api/v1/nodes/${this.getAttribute("node-id")}`;
    const shadow = this.shadowRoot || this.attachShadow({ mode: "open" });
    let cfg = { entries: [], outputs: [] };
    let dirty = false, loaded = false, displays = [], status = [], sources = [];

    const get = async (name) => { const r = await fetch(`${base}/params/${name}`); return r.ok ? (await r.json()).value : undefined; };
    const msg = h("span", { class: "msg" });
    const say = (t, err) => { msg.textContent = t; msg.className = `msg${err ? " err" : ""}`; };
    const saveBtn = h("button", { disabled: true }, T("save"));
    const revertBtn = h("button", { disabled: true }, T("revert"));
    const setDirty = (v) => { dirty = v; saveBtn.disabled = !v; revertBtn.disabled = !v; if (v) say(T("dirty")); };
    saveBtn.onclick = async () => {
      const r = await fetch(`${base}/methods/apply`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ config: JSON.stringify(cfg) }) });
      if (r.ok) { setDirty(false); say(T("saved")); poll(); return; }
      let d = await r.text().catch(() => ""); try { d = JSON.parse(d).error || d; } catch { /* Klartext */ }
      say(T("fail", { d: d || r.status }), true);
    };
    revertBtn.onclick = () => { setDirty(false); loaded = false; say(""); poll(); };

    const list = h("datalist", { id: "omp-tally-sources" });
    const eBody = h("tbody"), oBody = h("tbody"), eEmpty = h("p", { class: "hint" }, T("empty")), oEmpty = h("p", { class: "hint" }, T("noOutput"));
    const field = (obj, key, attrs, num) => h("input", { ...attrs, value: obj[key] ?? "", oninput: (e) => { obj[key] = num ? Number(e.target.value) : e.target.value; setDirty(true); } });
    const select = (obj, key, choices, onchange) => {
      const s = h("select", { onchange: (e) => { obj[key] = e.target.value; setDirty(true); if (onchange) onchange(); } },
        choices.map(([v, l]) => h("option", { value: v }, l)));
      s.value = obj[key];
      return s;
    };
    const lampEls = [], stateEls = [];
    const build = () => {
      lampEls.length = 0; stateEls.length = 0;
      eBody.replaceChildren(...cfg.entries.map((e, i) => {
        const lamp = h("span", { class: "lamp" }); lampEls.push([e, lamp]);
        return h("tr", {}, h("td", {}, lamp), h("td", {}, field(e, "index", { type: "number", min: 0, max: 65534 }, true)),
          h("td", {}, field(e, "source", { list: "omp-tally-sources" })), h("td", {}, field(e, "text", { placeholder: e.source })),
          h("td", {}, h("button", { onclick: () => { cfg.entries.splice(i, 1); setDirty(true); build(); } }, T("remove"))));
      }));
      oBody.replaceChildren(...cfg.outputs.map((o, i) => {
        const st = h("td", {}); stateEls.push(st);
        return h("tr", {}, h("td", {}, field(o, "host", {})), h("td", {}, field(o, "port", { type: "number", min: 1, max: 65535 }, true)),
          h("td", {}, select(o, "version", [["3.1", "V3.1"], ["4.0", "V4.0"], ["5.0", "V5.0"]], () => { if (o.version !== "5.0") o.transport = "udp"; build(); })),
          h("td", {}, select(o, "transport", o.version === "5.0" ? [["udp", "UDP"], ["tcp", "TCP"]] : [["udp", "UDP"]])),
          h("td", {}, field(o, "screen", { type: "number", min: 0, max: 65535, disabled: o.version !== "5.0" }, true)),
          h("td", {}, field(o, "brightness", { type: "number", min: 0, max: 3 }, true)),
          h("td", {}, select(o, "lamps", [["all", T("all")], ["lh", T("lh")], ["rh", T("rh")], ["text", T("txt")]])),
          st, h("td", {}, h("button", { onclick: () => { cfg.outputs.splice(i, 1); setDirty(true); build(); } }, T("remove"))));
      }));
      eEmpty.style.display = cfg.entries.length ? "none" : "";
      oEmpty.style.display = cfg.outputs.length ? "none" : "";
      live();
    };
    const live = () => {
      for (const [e, el] of lampEls) el.className = `lamp${displays.some((d) => d.index === e.index && d.on) ? " on" : ""}`;
      stateEls.forEach((el, i) => {
        const s = status[i];
        el.textContent = !s || dirty ? "" : s.error || T("sent", { n: s.sent });
        el.className = s && s.error ? "err" : "";
      });
    };
    const nextIndex = () => { let i = 0; while (cfg.entries.some((e) => e.index === i)) i++; return i; };
    const addEntry = h("button", { onclick: () => { cfg.entries.push({ source: "", index: nextIndex(), text: "" }); setDirty(true); build(); } }, T("addEntry"));
    const addAll = h("button", { onclick: () => {
      for (const name of sources) if (!cfg.entries.some((e) => e.source === name)) cfg.entries.push({ source: name, index: nextIndex(), text: "" });
      setDirty(true); build();
    } }, T("addAll"));
    const addOutput = h("button", { onclick: () => {
      cfg.outputs.push({ host: "127.0.0.1", port: 4003, version: "5.0", transport: "udp", screen: 0, brightness: 3, lamps: "all" }); setDirty(true); build();
    } }, T("addOutput"));
    const table = (cols, body) => h("div", { class: "wrap" }, h("table", {}, h("thead", {}, h("tr", {}, cols.map((c) => h("th", {}, c)))), body));
    shadow.replaceChildren(h("style", {}, STYLE), list,
      h("div", { class: "bar" }, saveBtn, revertBtn, msg),
      h("h3", {}, T("entries")), table([T("live"), T("index"), T("source"), T("text"), ""], eBody), eEmpty,
      h("div", { class: "bar" }, addEntry, addAll),
      h("h3", {}, T("outputs")), table([T("host"), T("port"), T("version"), T("transport"), T("screen"), T("brightness"), T("lamps"), T("state"), ""], oBody), oEmpty,
      h("div", { class: "bar" }, addOutput), h("p", { class: "hint" }, T("hint")));

    const poll = async () => {
      try {
        const [c, d, o, s] = await Promise.all(["config", "displays", "outputs", "sources"].map(get));
        if (d) displays = JSON.parse(d);
        if (o) status = JSON.parse(o);
        if (s) {
          sources = JSON.parse(s);
          list.replaceChildren(...sources.map((n) => h("option", { value: n })));
        }
        // gespeicherten Stand nur übernehmen, solange nichts bearbeitet wird und er sich geändert hat
        if (c && !dirty && (!loaded || c !== JSON.stringify(cfg))) {
          const next = JSON.parse(c);
          const changed = !loaded || JSON.stringify(next) !== JSON.stringify(cfg);
          cfg = next; loaded = true;
          if (changed && !(shadow.activeElement && shadow.activeElement.tagName === "INPUT")) build();
        }
        live();
      } catch { /* nächster Takt */ }
    };
    build();
    poll();
    this._i = setInterval(poll, 700);
  }
  disconnectedCallback() { clearInterval(this._i); }
}
if (!customElements.get("omp-tally-panel")) customElements.define("omp-tally-panel", OmpTallyPanel);
