// Bedienfeld von omp-console-link (Kapitel 143): Verbindung, Freigaben, Kanäle, Szenen, Logik-Zuordnung. Das Pult ist die Wahrheit:
// angezeigt wird, was es meldet; Zuordnung und Freigaben werden erst mit „Speichern“ übernommen. Generische Node-Proxy-API.
const T = (() => {
  const D = {
    de: {
      off: "Keine Adresse", connecting: "Verbinde …", online: "Verbunden", denied: "Anmeldung abgelehnt", lost: "Verbindung verloren", busy: "Gerät hat keine freie Verbindung",
      sim: "Simulator", plain: "unverschlüsselt", connection: "Verbindung", address: "Adresse (Host[:Port])", tls: "verschlüsselt (wss)", connect: "Übernehmen",
      access: "Freigaben", read: "Nur lesen", control: "Steuern", allowScenes: "Szenen laden", allowLogic: "Logik schalten", accessHint: "Ändern erfordert das Konfigurationsrecht.",
      save: "Speichern", discard: "Verwerfen", saved: "Gespeichert", channels: "Kanäle", noChannels: "Keine Kanäle", strip: "Fader {n}", unassigned: "auf keinem Fader",
      onAir: "AUF SENDUNG", on: "EIN", offState: "AUS", unknown: "Keine Verbindung — Stand unbekannt, nicht bedienbar.", scenes: "Szenen", noScenes: "Keine Szenen",
      load: "Laden", confirmScene: "Szene „{s}“ am Pult laden? Das ändert den laufenden Ton.", yes: "Laden", no: "Abbrechen",
      mapping: "Zuordnung", mixer: "Mixer am Gerät", onAirSource: "„Auf Sendung“ aus", faderstart: "Faderstart des Geräts", onFader: "Ein und Fader offen", logicSrc: "Logik: {n} und Kanal offen",
      meters: "Pegel mitlesen", logics: "Logik-Einträge", released: "freigegeben", noLogics: "Keine Logik-Einträge", switchOn: "Ein", switchOff: "Aus",
      device: "Gerät: Firmware {f}, API {a}", fail: "{m} fehlgeschlagen: {d}",
      aes67: "AES67-Sendeströme (SDP für die Gateway-Rolle)", module: "Modul-Nr.", read67: "Auslesen", copy: "SDP kopieren", copied: "Kopiert", none67: "Noch nichts ausgelesen",
    },
    en: {
      off: "No address", connecting: "Connecting …", online: "Connected", denied: "Sign-in rejected", lost: "Connection lost", busy: "Device has no free connection",
      sim: "Simulator", plain: "unencrypted", connection: "Connection", address: "Address (host[:port])", tls: "encrypted (wss)", connect: "Apply",
      access: "Permissions", read: "Read only", control: "Control", allowScenes: "Load scenes", allowLogic: "Switch logic", accessHint: "Changing requires the configure permission.",
      save: "Save", discard: "Discard", saved: "Saved", channels: "Channels", noChannels: "No channels", strip: "Fader {n}", unassigned: "not on any fader",
      onAir: "ON AIR", on: "ON", offState: "OFF", unknown: "No connection — state unknown, controls disabled.", scenes: "Scenes", noScenes: "No scenes",
      load: "Load", confirmScene: "Load scene “{s}” on the console? This changes the running audio.", yes: "Load", no: "Cancel",
      mapping: "Mapping", mixer: "Mixer on the device", onAirSource: "“On air” from", faderstart: "Device fader start", onFader: "On and fader open", logicSrc: "Logic: {n} and channel open",
      meters: "Read levels", logics: "Logic entries", released: "enabled", noLogics: "No logic entries", switchOn: "On", switchOff: "Off",
      device: "Device: firmware {f}, API {a}", fail: "{m} failed: {d}",
      aes67: "AES67 transmit streams (SDP for the gateway role)", module: "Module no.", read67: "Read", copy: "Copy SDP", copied: "Copied", none67: "Nothing read yet",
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
    else if (k === "value") el.value = v;
    else if (k === "checked") el.checked = v;
    else el.setAttribute(k, v === true ? "" : v);
  }
  for (const kid of kids.flat()) {
    if (kid === null || kid === undefined || kid === false) continue;
    el.append(kid instanceof Node ? kid : document.createTextNode(String(kid)));
  }
  return el;
}

const STYLE = `
  :host { display:block; position:relative; font-family:system-ui,sans-serif; color:var(--t,#e6e6e6); font-size:12px;
    --bg:#1b1b1d; --bg2:#232326; --bg3:#2c2c30; --bd:#3a3a40; --mut:#8a8a92; --acc:#249dac; --ok:#3fae4b; --err:#e05050; --warn:#d9a02b; }
  * { box-sizing:border-box; }
  button, input, select { font:inherit; color:inherit; background:var(--bg3); border:1px solid var(--bd); border-radius:0; padding:5px 9px; }
  button { cursor:pointer; } button:disabled, input:disabled { opacity:.45; cursor:default; }
  button[aria-pressed=true] { background:var(--acc); border-color:var(--acc); color:#001a1f; font-weight:600; }
  .bar { display:flex; flex-wrap:wrap; gap:8px; align-items:center; margin-bottom:8px; min-height:30px; }
  .chip { min-width:230px; padding:4px 10px; font-weight:600; background:var(--err); color:#fff; white-space:nowrap; }
  .chip.online { background:var(--ok); } .chip.connecting, .chip.off { background:var(--warn); color:#111; }
  .tag { min-width:100px; color:var(--warn); }
  .err { height:18px; overflow:hidden; white-space:nowrap; text-overflow:ellipsis; color:var(--err); margin-bottom:6px; }
  .box { border:1px solid var(--bd); background:var(--bg2); padding:8px 10px; margin-bottom:8px; }
  .box h4 { margin:0 0 6px; font-size:10px; text-transform:uppercase; letter-spacing:.05em; color:var(--mut); }
  .chwrap { position:relative; min-height:80px; }
  .cover { display:none; position:absolute; inset:0; background:rgba(0,0,0,.78); color:#fff; align-items:center; justify-content:center; font-weight:600; padding:8px; text-align:center; }
  .cover.show { display:flex; }
  .ch { display:grid; grid-template-columns:minmax(110px,1.4fr) 108px minmax(120px,3fr) 70px 62px 62px; gap:6px; align-items:center; margin-bottom:4px; }
  .ch .name { overflow:hidden; white-space:nowrap; text-overflow:ellipsis; } .ch .name small { display:block; color:var(--mut); }
  .lamp { text-align:center; padding:4px 0; border:1px solid var(--bd); color:var(--mut); } .lamp.lit { background:var(--err); color:#fff; font-weight:700; }
  .db { font-variant-numeric:tabular-nums; font-family:monospace; text-align:right; }
  input[type=range] { width:100%; padding:0; } input[type=range], input[type=checkbox] { accent-color:var(--acc); }
  .rows { display:flex; flex-direction:column; gap:4px; max-height:220px; overflow:auto; }
  .row { display:flex; gap:8px; align-items:center; } .row .grow { flex:1; overflow:hidden; white-space:nowrap; text-overflow:ellipsis; }
  .muted { color:var(--mut); }
  .dlg { position:absolute; inset:0; z-index:5; display:flex; align-items:flex-start; justify-content:center; background:rgba(0,0,0,.6); }
  .dlg > div { margin-top:40px; max-width:360px; background:var(--bg2); border:1px solid var(--warn); padding:12px; }
  .dlg .row { justify-content:flex-end; margin-top:10px; }
`;

class OmpConsoleLinkPanel extends HTMLElement {
  connectedCallback() {
    const nodeId = this.getAttribute("node-id");
    const root = this.attachShadow({ mode: "open" });
    const base = `/api/v1/nodes/${nodeId}`;
    const getParam = async (name) => { const r = await fetch(`${base}/params/${name}`); return r.ok ? (await r.json()).value : undefined; };
    const json = async (name, fallback) => { const v = await getParam(name); try { return v === undefined ? fallback : JSON.parse(v); } catch { return fallback; } };
    let lastError = "";
    const errorLine = h("div", { class: "err", role: "alert" });
    const post = async (path, body, label) => {
      const r = await fetch(`${base}/${path}`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
      if (r.ok) { lastError = ""; return true; }
      let d = await r.text().catch(() => ""); try { d = JSON.parse(d).error || d; } catch { /* Klartext */ }
      lastError = T("fail", { m: label, d: d || r.status }); errorLine.textContent = lastError; return false;
    };
    const call = (method, args) => post(`methods/${method}`, args, method);

    // Kopf
    const chip = h("span", { class: "chip off" });
    const tag = h("span", { class: "tag" });
    const device = h("span", { class: "muted" });

    // Verbindung
    const address = h("input", { type: "text", "aria-label": T("address"), placeholder: T("address") });
    const tls = h("input", { type: "checkbox" });
    const connectButton = h("button", { type: "button", class: "connect", onclick: async () => { await call("setTarget", { target: address.value.trim(), tls: tls.checked }); dirtyTarget = false; refresh(); } }, T("connect"));
    let dirtyTarget = false;
    address.addEventListener("input", () => (dirtyTarget = true));
    tls.addEventListener("change", () => (dirtyTarget = true));

    // Freigaben (eigene Route mit Konfigurationsrecht)
    let access = { accessMode: "read", allowScenes: false, allowLogic: false };
    const setAccess = async (patch) => { await post("console-access", { ...access, ...patch }, T("access")); refresh(); };
    const accessButtons = {
      read: h("button", { type: "button", class: "read", onclick: () => setAccess({ accessMode: "read" }) }, T("read")),
      control: h("button", { type: "button", class: "control", onclick: () => setAccess({ accessMode: "control" }) }, T("control")),
      allowScenes: h("button", { type: "button", class: "scenes", onclick: () => setAccess({ allowScenes: !access.allowScenes }) }, T("allowScenes")),
      allowLogic: h("button", { type: "button", class: "logic", onclick: () => setAccess({ allowLogic: !access.allowLogic }) }, T("allowLogic")),
    };

    // Kanäle
    const list = h("div");
    const cover = h("div", { class: "cover" }, T("unknown"));
    const rows = new Map();
    let channelSig = "";
    const channelRow = (c) => {
      const r = {};
      r.name = h("div", { class: "name" });
      r.lamp = h("div", { class: "lamp" });
      r.slider = h("input", { type: "range", min: "-60", max: "10", step: "0.5", "aria-label": c.label });
      r.db = h("div", { class: "db" });
      r.on = h("button", { type: "button", onclick: () => call(`channel.${c.id}.setMute`, { muted: !r.value.mute }).then(refresh) });
      r.pfl = h("button", { type: "button", onclick: () => call(`channel.${c.id}.setPfl`, { enabled: !r.value.pfl }).then(refresh) }, "PFL");
      r.dragging = false;
      let last = 0;
      const push = (final) => {
        const now = Date.now();
        if (!final && now - last < 100) return;
        last = now;
        call(`channel.${c.id}.setGain`, { db: Number(r.slider.value) });
      };
      r.slider.addEventListener("input", () => { r.dragging = true; push(false); });
      r.slider.addEventListener("change", () => { push(true); r.dragging = false; });
      r.el = h("div", { class: "ch" }, r.name, r.lamp, r.slider, r.db, r.on, r.pfl);
      return r;
    };

    // Szenen
    const sceneList = h("div", { class: "rows" });
    let sceneSig = "";
    const confirm = (text, yes, then) => {
      const close = () => dlg.remove();
      const dlg = h("div", { class: "dlg", role: "dialog", "aria-modal": "true" }, h("div", {}, text,
        h("div", { class: "row" }, h("button", { type: "button", class: "no", onclick: close }, T("no")),
          h("button", { type: "button", class: "yes", onclick: () => { close(); then(); } }, yes))));
      root.append(dlg);
    };

    // AES67-Sendeströme (auf Wunsch gelesen); kopieren geht auch ohne sicheren Kontext.
    const moduleNo = h("input", { type: "number", min: "0", max: "99", value: "1", "aria-label": T("module") });
    const sdpList = h("div", { class: "rows" }, h("div", { class: "muted" }, T("none67")));
    let sdpSig = "[]";
    const copyText = async (text) => {
      if (navigator.clipboard && window.isSecureContext) return navigator.clipboard.writeText(text);
      const area = h("textarea", {});
      area.value = text;
      root.append(area);
      area.select();
      document.execCommand("copy");
      area.remove();
    };
    const readSdps = h("button", { type: "button", class: "read67", onclick: () => call("loadSdps", { module: Number(moduleNo.value) }).then(refresh) }, T("read67"));

    // Zuordnung (mit Speichern)
    const mixer = h("input", { type: "number", min: "0", max: "15", "aria-label": T("mixer") });
    const onAir = h("select", { "aria-label": T("onAirSource") });
    const meters = h("input", { type: "checkbox" });
    const logicList = h("div", { class: "rows" });
    const saveButton = h("button", { type: "button", class: "save", disabled: true }, T("save"));
    const discardButton = h("button", { type: "button", class: "discard", disabled: true }, T("discard"));
    let released = new Set();
    let dirty = false;
    let logicSig = "";
    const touch = () => { dirty = true; saveButton.disabled = discardButton.disabled = false; };
    for (const el of [mixer, onAir, meters]) el.addEventListener("change", touch);
    saveButton.addEventListener("click", async () => {
      if (await call("setConfig", { json: JSON.stringify({ mixer: Number(mixer.value), onAir: onAir.value, meters: meters.checked, logics: [...released] }) })) {
        dirty = false; saveButton.disabled = discardButton.disabled = true; refresh();
      }
    });
    discardButton.addEventListener("click", () => { dirty = false; logicSig = ""; saveButton.disabled = discardButton.disabled = true; refresh(); });
    const logicRows = new Map();

    const refresh = async () => {
      const [link, config, mix, scenes, logics, dev, error] = await Promise.all([getParam("link"), json("config", null), json("mixState", null), json("scenes", []), json("logics", []), json("device", {}), getParam("lastError")]);
      if (link === undefined || !config || !mix) return;
      const sdps = await json("sdps", []);
      if (JSON.stringify(sdps) !== sdpSig) {
        sdpSig = JSON.stringify(sdps);
        sdpList.replaceChildren(...sdps.map((s) => {
          const button = h("button", { type: "button", onclick: async () => { await copyText(s.sdp); button.textContent = T("copied"); } }, T("copy"));
          return h("div", { class: "row" }, h("span", { class: "grow" }, s.name), button);
        }));
      }
      const online = link === "online";
      chip.textContent = T(link); chip.className = `chip ${link}`;
      tag.textContent = [config.simulated ? T("sim") : "", !config.tls && config.target ? T("plain") : ""].filter(Boolean).join(" · ");
      device.textContent = dev._firmware_version ? T("device", { f: dev._firmware_version, a: dev._api_version || "?" }) : "";
      errorLine.textContent = error || lastError;
      if (!dirtyTarget) { address.value = config.target; tls.checked = config.tls; }
      address.disabled = tls.disabled = connectButton.disabled = config.simulated;
      access = { accessMode: config.accessMode, allowScenes: config.allowScenes, allowLogic: config.allowLogic };
      accessButtons.read.setAttribute("aria-pressed", String(access.accessMode === "read"));
      accessButtons.control.setAttribute("aria-pressed", String(access.accessMode === "control"));
      accessButtons.allowScenes.setAttribute("aria-pressed", String(access.allowScenes));
      accessButtons.allowLogic.setAttribute("aria-pressed", String(access.allowLogic));
      const writable = online && access.accessMode === "control";

      cover.classList.toggle("show", !online);
      const sig = mix.channels.map((c) => c.id).join();
      if (sig !== channelSig) {
        channelSig = sig;
        rows.clear();
        for (const c of mix.channels) rows.set(c.id, channelRow(c));
        list.replaceChildren(...(mix.channels.length ? [...rows.values()].map((r) => r.el) : [h("div", { class: "muted" }, T("noChannels"))]));
      }
      for (const c of mix.channels) {
        const r = rows.get(c.id);
        r.value = c;
        r.name.replaceChildren(c.label, h("small", {}, c.assigned ? T("strip", { n: /^\d+$/.test(c.strip) ? Number(c.strip) + 1 : c.strip }) : T("unassigned")));
        r.lamp.textContent = online && c.onAir ? T("onAir") : "—";
        r.lamp.classList.toggle("lit", online && c.onAir);
        if (!r.dragging) r.slider.value = String(c.gainDb);
        r.db.textContent = online && c.assigned ? (c.gainDb <= -60 ? "−∞" : c.gainDb.toFixed(1)) : "—";
        r.on.textContent = c.mute ? T("offState") : T("on");
        r.on.setAttribute("aria-pressed", String(!c.mute));
        r.pfl.setAttribute("aria-pressed", String(c.pfl));
        r.slider.disabled = r.on.disabled = r.pfl.disabled = !writable || !c.assigned;
      }

      const nextScenes = JSON.stringify(scenes);
      if (nextScenes !== sceneSig) {
        sceneSig = nextScenes;
        sceneList.replaceChildren(...(scenes.length ? scenes.map((s) => h("div", { class: "row" }, h("span", { class: "grow" }, s.label),
          h("button", { type: "button", onclick: () => confirm(T("confirmScene", { s: s.label }), T("yes"), () => call("activateScene", { sceneId: s.id })) }, T("load")))) : [h("div", { class: "muted" }, T("noScenes"))]));
      }
      for (const b of sceneList.querySelectorAll("button")) b.disabled = !writable || !access.allowScenes;

      const nextLogics = JSON.stringify(logics.map((l) => [l.id, l.name]));
      if (nextLogics !== logicSig && !dirty) {
        logicSig = nextLogics;
        released = new Set(config.logics);
        logicRows.clear();
        logicList.replaceChildren(...(logics.length ? logics.map((l) => {
          const box = h("input", { type: "checkbox", checked: released.has(l.id), "aria-label": `${l.name} ${T("released")}` });
          box.addEventListener("change", () => { box.checked ? released.add(l.id) : released.delete(l.id); touch(); });
          const toggle = h("button", { type: "button", onclick: () => call("setLogic", { id: l.id, value: !toggle.value_ }).then(refresh) });
          logicRows.set(l.id, toggle);
          return h("div", { class: "row" }, h("label", { class: "row grow" }, box, h("span", { class: "grow" }, l.name)), toggle);
        }) : [h("div", { class: "muted" }, T("noLogics"))]));
        onAir.replaceChildren(h("option", { value: "faderstart" }, T("faderstart")), h("option", { value: "onFader" }, T("onFader")), ...logics.map((l) => h("option", { value: `logic:${l.id}` }, T("logicSrc", { n: l.name }))));
      }
      for (const l of logics) {
        const b = logicRows.get(l.id);
        if (!b) continue;
        b.value_ = l.value === true;
        b.textContent = l.value ? T("switchOn") : T("switchOff");
        b.setAttribute("aria-pressed", String(l.value === true));
        b.disabled = !writable || !access.allowLogic || !config.logics.includes(l.id);
      }
      if (!dirty) { mixer.value = config.mixer; onAir.value = config.onAir; meters.checked = config.meters; }
    };

    root.append(h("style", {}, STYLE),
      h("div", { class: "bar" }, chip, tag, device),
      errorLine,
      h("div", { class: "box" }, h("h4", {}, T("connection")), h("div", { class: "bar" }, address, h("label", {}, tls, " ", T("tls")), connectButton)),
      h("div", { class: "box" }, h("h4", {}, T("access")), h("div", { class: "bar" }, accessButtons.read, accessButtons.control, accessButtons.allowScenes, accessButtons.allowLogic), h("div", { class: "muted" }, T("accessHint"))),
      h("div", { class: "box" }, h("h4", {}, T("channels")), h("div", { class: "chwrap" }, list, cover)),
      h("div", { class: "box" }, h("h4", {}, T("scenes")), sceneList),
      h("div", { class: "box" }, h("h4", {}, T("aes67")), h("div", { class: "bar" }, h("label", {}, T("module"), " ", moduleNo), readSdps), sdpList),
      h("div", { class: "box" }, h("h4", {}, T("mapping")),
        h("div", { class: "bar" }, h("label", {}, T("mixer"), " ", mixer), h("label", {}, T("onAirSource"), " ", onAir), h("label", {}, meters, " ", T("meters"))),
        h("h4", {}, T("logics")), logicList, h("div", { class: "bar" }, saveButton, discardButton)));

    refresh();
    this.timer = setInterval(() => { if (!document.hidden) refresh(); }, 500);
  }

  disconnectedCallback() {
    clearInterval(this.timer);
  }
}

customElements.define("omp-console-link-panel", OmpConsoleLinkPanel);
