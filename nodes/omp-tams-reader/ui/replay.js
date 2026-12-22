// Replay-Pult von omp-tams-reader (OMP_TAMS_MODE=replay): Kameras aus den Aufnahmen wählen, In/Out bzw. „letzte N
// Sekunden“ markieren, Ereignisse aus jeder Kamera in Zeitlupe abspielen, mehrere nacheinander. Tasten: I, O, Leertaste
// (Standbild/weiter), Pfeil rechts (Einzelbild), 1…9 (Kamera). Generische Node-Proxy-API.
const T = (() => {
  const D = {
    de: {
      cameras: "Kameras", name: "Name", video: "Video-Aufnahme", audio: "Ton-Aufnahme", none: "—", addCam: "Kamera hinzufügen", saveCams: "Kameras speichern", remove: "Entfernen",
      markIn: "In (I)", markOut: "Out (O)", inSet: "In gesetzt vor {s} s", last: "Letzte {n} s", events: "Ereignisse", noEvents: "Noch keine Ereignisse.",
      ago: "vor {s}", len: "Länge", play: "Abspielen", playSel: "Auswahl nacheinander", selected: "{n} gewählt", stop: "Stopp", freeze: "Standbild (Leertaste)", resume: "Weiter (Leertaste)", back: "◀ Bild (←)", fwd: "Bild ▶ (→)", jog: "Jog", jogHint: "Ziehen oder Mausrad: bildweise vor und zurück",
      tempo: "Tempo {n} %", camera: "Kamera", state: "Zustand", idle: "Bereit", playing: "Läuft", following: "Läuft", error: "Fehler", del: "Löschen", really: "Wirklich löschen?",
      inM: "In −1 s", inP: "In +1 s", outM: "Out −1 s", outP: "Out +1 s", needCams: "Zuerst Kameras einrichten (Aufnahmen aus dem Speicher).", fail: "Fehlgeschlagen: {d}",
      hint: "Negatives Tempo läuft rückwärts. Tasten: J rückwärts, K Standbild, L vorwärts; ← → ein Bild, mit Umschalt zehn. Ton läuft nur bei 100 %. Aufnahmen müssen laufen (TAMS Recording je Kamera); ein Ereignis ist ein Zeitbereich und gilt für alle Kameras.",
    },
    en: {
      cameras: "Cameras", name: "Name", video: "Video recording", audio: "Audio recording", none: "—", addCam: "Add camera", saveCams: "Save cameras", remove: "Remove",
      markIn: "In (I)", markOut: "Out (O)", inSet: "In set {s} s ago", last: "Last {n} s", events: "Events", noEvents: "No events yet.",
      ago: "{s} ago", len: "Length", play: "Play", playSel: "Play selection in sequence", selected: "{n} selected", stop: "Stop", freeze: "Freeze (space)", resume: "Resume (space)", back: "◀ Frame (←)", fwd: "Frame ▶ (→)", jog: "Jog", jogHint: "Drag or use the mouse wheel: frame by frame",
      tempo: "Speed {n} %", camera: "Camera", state: "State", idle: "Ready", playing: "Playing", following: "Playing", error: "Error", del: "Delete", really: "Really delete?",
      inM: "In −1 s", inP: "In +1 s", outM: "Out −1 s", outP: "Out +1 s", needCams: "Set up cameras first (recordings from the store).", fail: "Failed: {d}",
      hint: "Negative speed plays backwards. Keys: J reverse, K freeze, L forward; ← → one frame, with shift ten. Audio plays at 100 % only. Recordings must be running (one TAMS Recording per camera); an event is a time range and applies to all cameras.",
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
  :host { display: block; position: relative; font-family: system-ui, sans-serif; color: var(--t, #e6e6e6); font-size: 12px;
    --bg: #1b1b1d; --bg2: #232326; --bg3: #2c2c30; --bd: #3a3a40; --mut: #8a8a92; --acc: #4a90d9; --ok: #3fae4b; --err: #e05050; --warn: #c98a1d; }
  :host(:focus) { outline: none; }
  * { box-sizing: border-box; border-radius: 0; }
  button, input, select { font: inherit; color: inherit; }
  input, select { background: var(--bg); border: 1px solid var(--bd); padding: 4px 6px; }
  button { cursor: pointer; background: var(--bg3); border: 1px solid var(--bd); padding: 6px 12px; user-select: none; touch-action: manipulation; }
  button:hover:not(:disabled) { border-color: var(--acc); }
  button:disabled { opacity: .4; cursor: default; }
  .bar { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; margin-bottom: 8px; min-height: 30px; }
  .big button { min-width: 92px; min-height: 40px; font-weight: 600; }
  button.on { background: var(--acc); border-color: var(--acc); color: #fff; }
  button.armed { background: var(--warn); border-color: var(--warn); color: #fff; }
  .chip { display: inline-block; min-width: 80px; padding: 4px 10px; background: var(--bg3); text-align: center; font-weight: 600; }
  .chip.playing { background: var(--ok); color: #fff; } .chip.error { background: var(--err); color: #fff; }
  .mut { color: var(--mut); } .err { color: var(--err); min-height: 16px; }
  .jog { flex: 1; min-width: 200px; height: 40px; display: flex; align-items: center; justify-content: center; cursor: ew-resize; touch-action: none; user-select: none;
    border: 1px solid var(--bd); background-color: var(--bg2); background-image: repeating-linear-gradient(90deg, var(--bd) 0 1px, transparent 1px 8px); }
  .jog span { background: var(--bg2); padding: 2px 10px; font-weight: 600; pointer-events: none; }
  .slider { display: flex; align-items: center; gap: 8px; min-width: 300px; } .slider input { flex: 1; } .slider span { width: 90px; }
  table { border-collapse: collapse; width: 100%; }
  th { font-size: 9px; text-transform: uppercase; letter-spacing: .05em; color: var(--mut); text-align: left; padding: 2px 4px; }
  td { padding: 2px 4px; white-space: nowrap; } td input[type=text] { width: 100%; min-width: 90px; }
  tr.cur { background: var(--bg2); box-shadow: inset 3px 0 0 var(--ok); }
  .wrap { overflow-x: auto; }
  details { border: 1px solid var(--bd); margin-bottom: 8px; background: var(--bg2); }
  summary { cursor: pointer; padding: 6px 10px; font-weight: 600; }
  details > div { padding: 8px 10px; border-top: 1px solid var(--bd); }
`;

const PRESETS = [-100, -50, -25, 25, 33, 50, 100];

class OmpReplayPanel extends HTMLElement {
  connectedCallback() {
    const base = `/api/v1/nodes/${this.getAttribute("node-id")}`;
    const shadow = this.shadowRoot || this.attachShadow({ mode: "open" });
    let desk = { cameras: [], events: [], open_in: null, now: 0 };
    let flows = [], state = "idle", speed = 100, wanted = 100, camera = 0, playing = [];
    let cams = null; // bearbeitete Kameraliste (null = unverändert)
    const selected = new Set();
    let armed = null, lastSignature = "", camSignature = "";

    const get = async (name) => { const r = await fetch(`${base}/params/${name}`); return r.ok ? (await r.json()).value : undefined; };
    const error = h("div", { class: "err" });
    const call = async (method, body) => {
      const r = await fetch(`${base}/methods/${method}`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body || {}) });
      if (r.ok) { error.textContent = ""; poll(); return true; }
      let d = await r.text().catch(() => ""); try { d = JSON.parse(d).error || d; } catch { /* Klartext */ }
      error.textContent = T("fail", { d: d || r.status }); return false;
    };
    const setSpeed = async (v) => {
      speed = v; if (v !== 0) wanted = v; drawTransport();
      await fetch(`${base}/params/replay.speed`, { method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ value: v }) });
    };
    const play = (ids) => { playing = ids; return call("replay.play", { events: ids.join(","), camera, speed: wanted }); };
    const span = (ns) => { const s = Math.max(0, ns / 1e9); return s < 100 ? `${s.toFixed(1)} s` : `${Math.floor(s / 60)}:${String(Math.floor(s % 60)).padStart(2, "0")} min`; };

    const chip = h("span", { class: "chip" });
    const inInfo = h("span", { class: "mut" });
    const inBtn = h("button", { onclick: () => call("replay.markIn") }, T("markIn"));
    const outBtn = h("button", { onclick: () => call("replay.markOut") }, T("markOut"));
    const lastBtns = [5, 10, 20, 30].map((n) => h("button", { onclick: () => call("replay.last", { seconds: n }) }, T("last", { n })));
    const camBar = h("div", { class: "bar big" });
    const presetBtns = PRESETS.map((p) => h("button", { onclick: () => setSpeed(p) }, `${p} %`));
    const slider = h("input", { type: "range", min: -200, max: 200, step: 5 });
    const sliderText = h("span", {});
    slider.addEventListener("input", () => setSpeed(Number(slider.value)));
    const freezeBtn = h("button", { onclick: () => setSpeed(speed === 0 ? wanted : 0) });
    // Jog: Bilder sammeln und gebündelt senden, damit Ziehen nicht für jedes Bild auf die Antwort wartet
    let pending = 0, sending = false;
    const jog = async (frames) => {
      pending += frames;
      if (sending) return;
      sending = true;
      while (pending) {
        const n = pending; pending = 0;
        speed = 0; drawTransport();
        if (!(await call("replay.jog", { frames: n }))) pending = 0;
      }
      sending = false;
    };
    const backBtn = h("button", { onclick: () => jog(-1) }, T("back"));
    const fwdBtn = h("button", { onclick: () => jog(1) }, T("fwd"));
    const wheel = h("div", { class: "jog", title: T("jogHint") }, h("span", {}, T("jog")));
    const PX_PER_FRAME = 8;
    let drag = null, offset = 0;
    wheel.addEventListener("pointerdown", (ev) => { drag = ev.clientX; wheel.setPointerCapture(ev.pointerId); });
    wheel.addEventListener("pointermove", (ev) => {
      if (drag === null) return;
      const frames = Math.trunc((ev.clientX - drag) / PX_PER_FRAME);
      if (!frames) return;
      drag += frames * PX_PER_FRAME;
      offset += frames * PX_PER_FRAME; wheel.style.backgroundPositionX = `${offset}px`;
      jog(frames);
    });
    for (const t of ["pointerup", "pointercancel"]) wheel.addEventListener(t, () => { drag = null; });
    wheel.addEventListener("wheel", (ev) => { ev.preventDefault(); const d = Math.sign(ev.deltaY || ev.deltaX); offset += d * PX_PER_FRAME; wheel.style.backgroundPositionX = `${offset}px`; jog(d); }, { passive: false });
    const stopBtn = h("button", { onclick: () => { playing = []; call("tams.stop"); } }, T("stop"));
    const selBtn = h("button", { onclick: () => play(desk.events.filter((e) => selected.has(e.id)).map((e) => e.id)) }, T("playSel"));
    const selInfo = h("span", { class: "mut" });
    const tbody = h("tbody");
    const noEvents = h("p", { class: "mut" }, T("noEvents"));
    const camBody = h("tbody");
    const saveCams = h("button", { disabled: true, onclick: async () => { if (await call("replay.cameras", { cameras: JSON.stringify(cams) })) { cams = null; camSignature = ""; saveCams.disabled = true; poll(); } } }, T("saveCams"));
    const camDetails = h("details", {}, h("summary", {}, T("cameras")), h("div", {},
      h("div", { class: "wrap" }, h("table", {}, h("thead", {}, h("tr", {}, [T("name"), T("video"), T("audio"), ""].map((c) => h("th", {}, c)))), camBody)),
      h("div", { class: "bar" }, h("button", { onclick: () => { cams = cams || structuredClone(desk.cameras); cams.push({ name: `Cam ${cams.length + 1}`, video: "", audio: "" }); saveCams.disabled = false; drawCamEditor(); } }, T("addCam")), saveCams)));

    const flowSelect = (cam, key, kind) => {
      const s = h("select", { onchange: (e) => { cams = cams || structuredClone(desk.cameras); cams[cam][key] = e.target.value; saveCams.disabled = false; drawCamEditor(); } },
        h("option", { value: "" }, T("none")),
        flows.filter((f) => f.kind === kind).map((f) => h("option", { value: f.id }, `${f.label || f.id} · ${f.id.slice(0, 8)}`)));
      const value = (cams || desk.cameras)[cam][key];
      if (value && !flows.some((f) => f.id === value)) s.append(h("option", { value }, value.slice(0, 8)));
      s.value = value;
      return s;
    };
    const drawCamEditor = () => {
      const list = cams || desk.cameras;
      camBody.replaceChildren(...list.map((c, i) => h("tr", {},
        h("td", {}, h("input", { type: "text", value: c.name, onchange: (e) => { cams = cams || structuredClone(desk.cameras); cams[i].name = e.target.value; saveCams.disabled = false; } })),
        h("td", {}, flowSelect(i, "video", "video")), h("td", {}, flowSelect(i, "audio", "audio")),
        h("td", {}, h("button", { onclick: () => { cams = cams || structuredClone(desk.cameras); cams.splice(i, 1); saveCams.disabled = false; drawCamEditor(); } }, T("remove"))))));
    };
    const drawCameras = () => {
      if (camera >= desk.cameras.length) camera = 0;
      camBar.replaceChildren(h("span", { class: "mut" }, T("camera")), ...desk.cameras.map((c, i) =>
        h("button", { class: i === camera ? "on" : "", onclick: () => { camera = i; keepFocus(drawCameras); } }, `${i + 1} ${c.name}`)));
      if (!desk.cameras.length) camBar.replaceChildren(h("span", { class: "mut" }, T("needCams")));
    };
    const drawTransport = () => {
      presetBtns.forEach((b, i) => b.classList.toggle("on", speed === PRESETS[i]));
      if (shadow.activeElement !== slider) slider.value = String(speed);
      sliderText.textContent = T("tempo", { n: speed });
      freezeBtn.textContent = speed === 0 ? T("resume") : T("freeze");
      freezeBtn.classList.toggle("on", speed === 0);
      backBtn.disabled = fwdBtn.disabled = !desk.events.length || !desk.cameras.length;
      stopBtn.disabled = state !== "playing";
      chip.textContent = T(state);
      chip.className = `chip ${state}`;
    };
    // Neu Zeichnen entfernt das fokussierte Element; ohne Fokus im Pult wären die Tasten danach tot
    const keepFocus = (draw) => {
      const had = shadow.activeElement;
      draw();
      if (had && !had.isConnected) this.focus({ preventScroll: true });
    };
    const agoCells = [];
    const drawEvents = () => {
      agoCells.length = 0;
      const trim = (id, i, o, label) => h("button", { onclick: () => call("replay.trim", { id, inSeconds: i, outSeconds: o }) }, label);
      tbody.replaceChildren(...desk.events.slice().reverse().map((e) => {
        const ago = h("td", { class: "mut" }); agoCells.push([e, ago]);
        const del = h("button", { onclick: () => {
          if (armed === e.id) { armed = null; selected.delete(e.id); call("replay.delete", { id: e.id }); return; }
          armed = e.id; del.textContent = T("really"); del.classList.add("armed");
          setTimeout(() => { if (armed === e.id) { armed = null; del.textContent = T("del"); del.classList.remove("armed"); } }, 3000);
        } }, T("del"));
        return h("tr", { class: playing.includes(e.id) && state === "playing" ? "cur" : "" },
          h("td", {}, h("input", { type: "checkbox", checked: selected.has(e.id), onchange: (ev) => { if (ev.target.checked) selected.add(e.id); else selected.delete(e.id); drawSelection(); } })),
          h("td", {}, h("button", { onclick: () => play([e.id]), disabled: !desk.cameras.length }, `▶ ${T("play")}`)),
          h("td", {}, h("input", { type: "text", value: e.name, onchange: (ev) => call("replay.rename", { id: e.id, name: ev.target.value }) })),
          ago, h("td", {}, span(e.end - e.start)),
          h("td", {}, trim(e.id, -1, 0, T("inM")), trim(e.id, 1, 0, T("inP")), trim(e.id, 0, -1, T("outM")), trim(e.id, 0, 1, T("outP"))),
          h("td", {}, del));
      }));
      noEvents.style.display = desk.events.length ? "none" : "";
      drawSelection();
    };
    const drawSelection = () => {
      const n = desk.events.filter((e) => selected.has(e.id)).length;
      selInfo.textContent = T("selected", { n });
      selBtn.disabled = !n || !desk.cameras.length;
    };

    shadow.replaceChildren(h("style", {}, STYLE),
      h("div", { class: "bar big" }, chip, inBtn, outBtn, ...lastBtns, inInfo),
      camBar,
      h("div", { class: "bar big" }, ...presetBtns, h("div", { class: "slider" }, slider, sliderText)),
      h("div", { class: "bar big" }, freezeBtn, backBtn, wheel, fwdBtn, stopBtn),
      error,
      h("h3", {}, T("events")),
      h("div", { class: "bar" }, selBtn, selInfo),
      h("div", { class: "wrap" }, h("table", {}, tbody)), noEvents,
      camDetails, h("p", { class: "mut" }, T("hint")));

    this.tabIndex = 0;
    this.addEventListener("keydown", (ev) => {
      const target = ev.composedPath()[0];
      if (target && (target.tagName === "INPUT" && target.type !== "range" && target.type !== "checkbox" || target.tagName === "SELECT")) return;
      if (target?.type === "range" && ev.key.startsWith("Arrow")) return;
      const k = ev.key;
      if (k === "i" || k === "I") call("replay.markIn");
      else if (k === "o" || k === "O") call("replay.markOut");
      else if (k === " ") setSpeed(speed === 0 ? wanted : 0);
      else if (k === "ArrowRight") jog(ev.shiftKey ? 10 : 1);
      else if (k === "ArrowLeft") jog(ev.shiftKey ? -10 : -1);
      else if (k === "j" || k === "J") setSpeed(-100);
      else if (k === "k" || k === "K") setSpeed(0);
      else if (k === "l" || k === "L") setSpeed(100);
      else if (/^[1-9]$/.test(k) && Number(k) <= desk.cameras.length) { camera = Number(k) - 1; drawCameras(); }
      else return;
      ev.preventDefault();
    });

    let busy = false;
    const poll = async () => {
      if (busy) return;
      busy = true;
      try {
        const [d, f, st, sp, err] = await Promise.all(["replay.desk", "replay.flows", "tams.status", "replay.speed", "tams.lastError"].map(get));
        if (d) desk = JSON.parse(d);
        if (f) flows = JSON.parse(f);
        state = st || "idle";
        if (state !== "playing") playing = [];
        if (sp !== undefined && shadow.activeElement !== slider) { speed = sp; if (sp !== 0) wanted = sp; }
        // auch ohne Wiedergabe melden, wenn es keine Aufnahmen gibt (z. B. Speicheradresse fehlt)
        if (err && (state === "error" || !flows.length)) error.textContent = err;
        const camSig = JSON.stringify([desk.cameras, flows]);
        if (camSig !== camSignature && !cams) { camSignature = camSig; keepFocus(() => { drawCameras(); if (shadow.activeElement?.tagName !== "SELECT") drawCamEditor(); }); }
        const signature = JSON.stringify([desk.events, playing, state, desk.cameras.length]);
        const editing = shadow.activeElement?.tagName === "INPUT" && shadow.activeElement.type === "text";
        if (signature !== lastSignature && !editing) { lastSignature = signature; keepFocus(drawEvents); }
        for (const [e, el] of agoCells) el.textContent = T("ago", { s: span(desk.now - e.end) });
        inInfo.textContent = desk.open_in ? T("inSet", { s: ((desk.now - desk.open_in) / 1e9).toFixed(0) }) : "";
        inBtn.classList.toggle("armed", !!desk.open_in);
        outBtn.disabled = !desk.open_in;
        drawTransport();
      } catch { /* nächster Takt */ } finally { busy = false; }
    };
    poll();
    this._i = setInterval(poll, 500);
  }
  disconnectedCallback() { clearInterval(this._i); }
}
if (!customElements.get("omp-replay-panel")) customElements.define("omp-replay-panel", OmpReplayPanel);
