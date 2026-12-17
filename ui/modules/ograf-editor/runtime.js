// Laufzeit der Designer-Vorlagen des OGraf-Editors (Kapitel 90.5). Diese EINE Datei wird
//  (a) vom Editor für die Leinwand-Vorschau benutzt und
//  (b) als Text in jede mit der Leinwand gebaute Vorlage kopiert (`<id>.js` = diese Datei + `export default createSceneElement(...)`),
// damit Vorschau und Sendung denselben Code ausführen. Reines JavaScript ohne Abhängigkeiten, ES-Modul.
// Das Szenenmodell steht in `scene.json` des Pakets (Format `omp-ograf-scene/1`, s. scene.ts).

/** Ersetzt `{{schluessel}}` durch Werte aus `data` (fehlend = leer). */
export function bindText(text, data) {
  return String(text ?? "").replace(/\{\{\s*([A-Za-z_][A-Za-z0-9_]*)\s*\}\}/g, (_, k) => {
    const v = data ? data[k] : undefined;
    return v === undefined || v === null ? "" : String(v);
  });
}

/** Alle Animationsarten: Anzeigename-Schlüssel → Start-Keyframes (Zustand „weg“) und Ziel „da“. */
export const ANIM_TYPES = ["none", "fade", "fromLeft", "fromRight", "fromTop", "fromBottom", "scale", "wipe"];

/** Keyframes für Einblenden (`dir` = "in") bzw. Ausblenden ("out", rückwärts). `dist` = Weg in Bildpunkten. */
export function keyframesFor(type, dir, dist = 80) {
  const slide = (t) => [{ opacity: 0, transform: t }, { opacity: 1, transform: "none" }];
  let pair;
  switch (type) {
    case "fade": pair = [{ opacity: 0 }, { opacity: 1 }]; break;
    case "fromLeft": pair = slide(`translateX(${-dist}px)`); break;
    case "fromRight": pair = slide(`translateX(${dist}px)`); break;
    case "fromTop": pair = slide(`translateY(${-dist}px)`); break;
    case "fromBottom": pair = slide(`translateY(${dist}px)`); break;
    case "scale": pair = slide("scale(0.8)"); break;
    case "wipe": pair = [{ clipPath: "inset(0 100% 0 0)" }, { clipPath: "inset(0 0 0 0)" }]; break;
    default: return null;
  }
  return dir === "in" ? pair : [pair[1], pair[0]];
}

/** Schrift verkleinern, bis der Text ins Feld passt (nur bei `e.autofit`, nicht unter `e.minSize`). Braucht ein eingehängtes Element. */
export function autofit(inner, e) {
  if (e.kind !== "text" || !e.autofit) return;
  let size = e.size || 40;
  const min = e.minSize || 12;
  const s = inner.style;
  const keep = s.alignItems;
  s.alignItems = "flex-start"; // sonst zählt der Überstand nach oben nicht in scrollHeight
  s.fontSize = `${size}px`;
  for (let guard = 0; guard < 60 && size > min && (inner.scrollHeight > inner.clientHeight + 1 || inner.scrollWidth > inner.clientWidth + 1); guard++) {
    size = Math.max(min, size - Math.max(1, Math.round(size * 0.04)));
    s.fontSize = `${size}px`;
  }
  s.alignItems = keep;
}

const FONTS = new Set();
/** Schriftdateien der Szene als Schriftfamilien anmelden; Ergebnis: Versprechen, das nach dem Laden aller erfüllt ist. */
function loadFonts(scene, resolveAsset) {
  if (typeof FontFace === "undefined" || !document.fonts || !resolveAsset) return Promise.resolve();
  const jobs = [];
  for (const f of scene.fonts || []) {
    const url = resolveAsset(f.file);
    if (!url) continue;
    const key = `${f.family}|${url}`;
    if (FONTS.has(key)) continue;
    FONTS.add(key);
    const face = new FontFace(f.family, `url("${url}")`);
    document.fonts.add(face);
    jobs.push(face.load().catch(() => {}));
  }
  return Promise.all(jobs).then(() => {});
}

/** Ist das Element im Schritt `step` sichtbar? (`from` Standard 0, `to` −1 = bis zum letzten Schritt.) */
export function inStep(e, step) {
  const from = e.from ?? 0;
  const to = e.to ?? -1;
  return step >= from && (to < 0 || step <= to);
}

/** Hervorhebe-Effekte für Aktionen (kehren zum Ausgangszustand zurück). */
export const EFFECT_TYPES = ["pulse", "flash", "shake", "bounce"];
export function effectKeyframes(type) {
  switch (type) {
    case "pulse": return [{ transform: "scale(1)" }, { transform: "scale(1.12)" }, { transform: "scale(1)" }];
    case "flash": return [{ opacity: 1 }, { opacity: 0.15 }, { opacity: 1 }];
    case "shake": return [{ transform: "translateX(0)" }, { transform: "translateX(-14px)" }, { transform: "translateX(14px)" }, { transform: "translateX(-10px)" }, { transform: "translateX(10px)" }, { transform: "translateX(0)" }];
    case "bounce": return [{ transform: "translateY(0)" }, { transform: "translateY(-28px)" }, { transform: "translateY(0)" }];
    default: return null;
  }
}

/**
 * Nicht-Echtzeit (OGraf `setActionsSchedule` + `goToTime`): was zum Zeitpunkt `T` ms zu sehen ist, rein rechnerisch.
 * `schedule` = [{timestamp, action:{type, params}}] (play-/stop-/update-/customAction). Ohne Aktionen bleibt alles unsichtbar.
 * Ergebnis: `data` (Daten nach allen Aktualisierungen bis T), `step` (−1 = weg), je Element `{id, dir, t0}` (letzter Übergang
 * bis T: Einblenden „in“ / Ausblenden „out“ ab t0 ms; null = noch nie gezeigt) und die laufenden Effekte `{target, type, ms, delay, t0}`.
 */
export function planAt(scene, schedule, T, baseData = {}) {
  const count = Math.max(1, scene.stepCount || 1);
  const events = [...(schedule || [])].filter((x) => x && x.action && Number.isFinite(x.timestamp)).sort((a, b) => a.timestamp - b.timestamp);
  const els = scene.elements || [];
  const last = new Map(); // id → {dir, t0}
  const shown = new Map(els.map((e) => [e.id, false]));
  let step = -1;
  let data = { ...baseData };
  const effects = [];
  for (const ev of events) {
    if (ev.timestamp > T) break;
    const { type, params } = ev.action;
    const p = params || {};
    if (type === "playAction") {
      if (typeof p.goto === "number") step = Math.max(0, Math.min(count - 1, p.goto));
      else step = step < 0 ? 0 : Math.max(0, Math.min(count - 1, step + (typeof p.delta === "number" ? p.delta : 1)));
    } else if (type === "stopAction") step = -1;
    else if (type === "updateAction") data = { ...data, ...(p.data || {}) };
    else if (type === "customAction") {
      const act = (scene.actions || []).find((x) => x.id === p.id);
      for (const fx of (act && act.effects) || []) effects.push({ target: fx.target, type: fx.type, ms: Math.max(50, fx.ms || 600), delay: fx.delay || 0, t0: ev.timestamp });
    }
    for (const e of els) {
      const vis = step >= 0 && inStep(e, step);
      if (vis !== shown.get(e.id)) { shown.set(e.id, vis); last.set(e.id, { dir: vis ? "in" : "out", t0: ev.timestamp }); }
    }
  }
  return {
    data,
    step,
    elements: els.map((e) => ({ id: e.id, dir: last.has(e.id) ? last.get(e.id).dir : null, t0: last.has(e.id) ? last.get(e.id).t0 : 0 })),
    effects: effects.filter((f) => T - f.t0 < f.delay + f.ms),
  };
}

function applyBox(el, e) {
  const s = el.style;
  s.position = "absolute";
  s.left = `${e.x}px`;
  s.top = `${e.y}px`;
  s.width = `${e.w}px`;
  s.height = `${e.h}px`;
  s.transform = e.rotation ? `rotate(${e.rotation}deg)` : "none";
  s.boxSizing = "border-box";
}

function paint(inner, e, data) {
  const s = inner.style;
  const color = (c) => bindText(c, data);
  if (e.kind === "rect") {
    s.background = color(e.fill || "transparent");
    s.borderRadius = `${e.radius || 0}px`;
    s.border = e.strokeW ? `${e.strokeW}px solid ${color(e.stroke || "#fff")}` : "none";
  } else if (e.kind === "text") {
    inner.textContent = bindText(e.text, data);
    s.font = `${e.weight || 400} ${e.size || 40}px/${e.lineHeight || 1.2} ${e.font || "system-ui, sans-serif"}`;
    s.color = color(e.color || "#fff");
    s.textAlign = e.align || "left";
    s.whiteSpace = "pre-wrap";
    s.overflow = "hidden";
    s.display = "flex";
    s.alignItems = { top: "flex-start", middle: "center", bottom: "flex-end" }[e.valign || "top"];
    s.justifyContent = { left: "flex-start", center: "center", right: "flex-end" }[e.align || "left"];
    s.background = e.bg ? color(e.bg) : "transparent";
    s.padding = `${e.padding || 0}px`;
    s.borderRadius = `${e.radius || 0}px`;
  } else if (e.kind === "image") {
    s.objectFit = e.fit || "contain";
    s.borderRadius = `${e.radius || 0}px`;
  }
}

/**
 * Baut die Szene in `root` (ShadowRoot oder Element) und liefert den Griff `{play, stop, update, destroy, stage}`.
 * `opts.resolveAsset(datei) → URL`, `opts.scale() → Faktor` (Standard: Breite des Fensters / Szenenbreite),
 * `opts.editor = true` zeigt Zonen als gestrichelte Rahmen und spielt keine Animation (alles sichtbar).
 */
export function renderScene(root, scene, data, opts = {}) {
  const stage = document.createElement("div");
  stage.style.cssText = `position:absolute;left:0;top:0;width:${scene.width}px;height:${scene.height}px;transform-origin:0 0;overflow:hidden`;
  const scaleOf = opts.scale || (() => (window.innerWidth || scene.width) / scene.width);
  const fit = () => { stage.style.transform = `scale(${scaleOf()})`; };
  fit();
  const onResize = () => fit();
  window.addEventListener("resize", onResize);
  const items = [];
  for (const e of scene.elements || []) {
    const wrap = document.createElement("div");
    applyBox(wrap, e);
    wrap.style.opacity = String(e.opacity ?? 1);
    if (opts.editor && opts.step !== undefined && !inStep(e, opts.step)) wrap.style.opacity = String((e.opacity ?? 1) * 0.2);
    wrap.dataset.elementId = e.id;
    let inner;
    if (e.kind === "image") {
      inner = document.createElement("img");
      inner.alt = "";
      if (e.file && opts.resolveAsset) inner.src = opts.resolveAsset(e.file);
    } else {
      inner = document.createElement("div");
    }
    inner.style.cssText += ";width:100%;height:100%;box-sizing:border-box";
    if (e.kind === "zone") {
      wrap.setAttribute("data-ograf-zone", e.zone || "zone");
      if (opts.editor) inner.style.outline = "2px dashed #00c8ff";
    }
    paint(inner, e, data);
    wrap.append(inner);
    stage.append(wrap);
    items.push({ e, wrap, inner, anims: [], shown: false });
  }
  root.append(stage);
  const fitAll = () => { for (const it of items) autofit(it.inner, it.e); };
  fitAll();
  const ready = loadFonts(scene, opts.resolveAsset).then(fitAll);
  const clear = (it) => { for (const a of it.anims) a.cancel(); it.anims = []; };
  const run = (it, dir) => {
    const spec = it.e.anim && it.e.anim[dir];
    const kf = spec ? keyframesFor(spec.type, dir) : null;
    clear(it);
    // Zonen melden ihr Rechteck über das umgebende Element; außerhalb ihrer Schritte gelten sie als unsichtbar
    if (it.e.kind === "zone") it.wrap.style.visibility = dir === "in" ? "visible" : "hidden";
    if (!kf) { it.inner.style.visibility = dir === "in" ? "visible" : "hidden"; return Promise.resolve(); }
    it.inner.style.visibility = "visible";
    const a = it.inner.animate(kf, { duration: spec.ms ?? 400, delay: spec.delay ?? 0, easing: spec.ease || "ease-out", fill: "both" });
    it.anims.push(a);
    return a.finished.catch(() => {});
  };
  if (!opts.editor) {
    for (const it of items) {
      it.inner.style.visibility = "hidden";
      if (it.e.kind === "zone") it.wrap.style.visibility = "hidden";
    }
  }
  const goto = (step) => Promise.all(items.map((it) => {
    const vis = inStep(it.e, step);
    if (vis && !it.shown) { it.shown = true; return run(it, "in"); }
    if (!vis && it.shown) { it.shown = false; return run(it, "out"); }
    return Promise.resolve();
  }));
  /** Aktion der Szene abspielen (Effekte auf Elementen); unbekannte Aktion/Elemente werden übersprungen. */
  const action = (id) => {
    const a = (scene.actions || []).find((x) => x.id === id);
    if (!a) return Promise.resolve();
    const jobs = [];
    for (const fx of a.effects || []) {
      const it = items.find((i) => i.e.id === fx.target);
      const kf = effectKeyframes(fx.type);
      if (!it || !kf) continue;
      const anim = it.inner.animate(kf, { duration: Math.max(50, fx.ms || 600), delay: fx.delay || 0, easing: "ease-in-out" });
      jobs.push(anim.finished.catch(() => {}));
    }
    return Promise.all(jobs);
  };
  /** Zeitleisten-Wiedergabekopf (nur Editor): alle Animationen einer Richtung angehalten bei `t` ms zeigen. */
  const scrub = (dir, t) => {
    for (const it of items) {
      clear(it);
      const spec = it.e.anim && it.e.anim[dir];
      const kf = spec ? keyframesFor(spec.type, dir) : null;
      it.inner.style.visibility = "visible";
      if (!kf) continue;
      const a = it.inner.animate(kf, { duration: spec.ms ?? 400, delay: spec.delay ?? 0, easing: spec.ease || "ease-out", fill: "both" });
      a.pause();
      a.currentTime = t;
      it.anims.push(a);
    }
  };
  /** Nicht-Echtzeit: Zustand zum Zeitpunkt `T` ms nach `schedule` anhalten und zeigen (Antwort, sobald das Bild steht). */
  const seekTo = async (schedule, T, baseData) => {
    const plan = planAt(scene, schedule, T, baseData);
    for (const it of items) {
      clear(it);
      paint(it.inner, it.e, plan.data);
      it.shown = false;
      const st = plan.elements.find((x) => x.id === it.e.id);
      const vis = st && st.dir === "in" ? "visible" : "hidden";
      if (it.e.kind === "zone") it.wrap.style.visibility = vis;
      it.inner.style.visibility = vis;
      if (!st || !st.dir) continue;
      const spec = it.e.anim && it.e.anim[st.dir];
      const kf = spec ? keyframesFor(spec.type, st.dir) : null;
      if (!kf) continue;
      it.inner.style.visibility = "visible"; // Ausblenden: bis zum Ende sichtbar, Endzustand verbirgt per Keyframe
      const a = it.inner.animate(kf, { duration: spec.ms ?? 400, delay: spec.delay ?? 0, easing: spec.ease || "ease-out", fill: "both" });
      a.pause();
      a.currentTime = Math.max(0, T - st.t0);
      it.anims.push(a);
      if (st.dir === "out" && T - st.t0 >= (spec.delay ?? 0) + (spec.ms ?? 400)) it.inner.style.visibility = "hidden";
    }
    fitAll();
    for (const fx of plan.effects) {
      const it = items.find((i) => i.e.id === fx.target);
      const kf = effectKeyframes(fx.type);
      if (!it || !kf) continue;
      const a = it.inner.animate(kf, { duration: fx.ms, delay: fx.delay, easing: "ease-in-out" });
      a.pause();
      a.currentTime = T - fx.t0;
      it.anims.push(a);
    }
    await new Promise((r) => {
      const t = setTimeout(r, 80);
      if (typeof requestAnimationFrame === "function") requestAnimationFrame(() => requestAnimationFrame(() => { clearTimeout(t); r(); }));
    });
    return plan;
  };
  const unscrub = () => { for (const it of items) { clear(it); it.inner.style.visibility = "visible"; } };
  return {
    stage,
    ready,
    action,
    scrub,
    unscrub,
    seekTo,
    goto,
    play: (step = 0) => goto(step),
    stop: () => Promise.all(items.filter((it) => it.shown).map((it) => { it.shown = false; return run(it, "out"); })),
    update(next) { for (const it of items) { paint(it.inner, it.e, next); autofit(it.inner, it.e); } },
    destroy() { window.removeEventListener("resize", onResize); for (const it of items) clear(it); stage.remove(); },
  };
}

/** Die Web-Component-Klasse, die OGraf als `default export` erwartet. `base` = `import.meta.url` des Hauptmoduls. */
export function createSceneElement(scene, base) {
  return class SceneGraphic extends HTMLElement {
    constructor() {
      super();
      const sr = this.attachShadow({ mode: "open" });
      const st = document.createElement("style");
      st.textContent = ":host{position:fixed;inset:0;display:block;pointer-events:none}";
      sr.append(st);
    }
    async load(p) {
      this._data = (p && p.data) || {};
      this._base = this._data;
      this._h = renderScene(this.shadowRoot, scene, this._data, { resolveAsset: (f) => new URL(f, base).href });
      await this._h.ready;
      return { statusCode: 200 };
    }
    async setActionsSchedule(p) {
      this._sched = (p && Array.isArray(p.schedule)) ? p.schedule : [];
      return { statusCode: 200 };
    }
    async goToTime(p) {
      await this._h.seekTo(this._sched || [], Number(p && p.timestamp) || 0, this._base);
      return { statusCode: 200 };
    }
    async dispose() { if (this._h) this._h.destroy(); return { statusCode: 200 }; }
    async playAction(p) {
      const count = Math.max(1, scene.stepCount || 1);
      const want = p && typeof p.goto === "number" ? p.goto : 0;
      this._step = Math.max(0, Math.min(count - 1, want));
      await this._h.goto(this._step);
      return { statusCode: 200, currentStep: this._step };
    }
    async continueAction() {
      const count = Math.max(1, scene.stepCount || 1);
      this._step = Math.min(count - 1, (this._step || 0) + 1);
      await this._h.goto(this._step);
      return { statusCode: 200, currentStep: this._step };
    }
    async stopAction() { await this._h.stop(); return { statusCode: 200 }; }
    async updateAction(p) { this._data = { ...this._data, ...((p && p.data) || {}) }; this._h.update(this._data); return { statusCode: 200 }; }
    async customAction(p) {
      if (p && p.id && this._h) await this._h.action(p.id);
      return { statusCode: 200 };
    }
  };
}

// ---- Vorlagen mit eigenem Code (ohne Szene) -----------------------------------------------------------------------------------
// Lädt das Modul einer OGraf-Vorlage als Webkomponente und stellt sie auf eine Zeit. Vorlagen mit Nicht-Echtzeit-Unterstützung
// bekommen `setActionsSchedule` + `goToTime`; alle anderen laufen in Echtzeit: die Aktionen werden zu ihren Zeitpunkten
// ausgelöst, die dabei entstehenden Web-Animationen (CSS-Animationen/-Übergänge, `element.animate`) sofort angehalten und auf
// die Zeit gesetzt. Eigene Zeitgeber der Vorlage (setTimeout, requestAnimationFrame) lassen sich so nicht lenken.
const codeTags = new Map();
const nextFrame = () => new Promise((res) => {
  const t = setTimeout(res, 80);
  requestAnimationFrame(() => requestAnimationFrame(() => { clearTimeout(t); res(); }));
});

/** opts: { moduleUrl, nonRealTime, width, height, scale: () => number }. Rückgabe wie renderScene: { ready, seekTo, destroy }. */
export function renderCode(host, data, opts) {
  const W = opts.width || 1920, H = opts.height || 1080;
  const stage = document.createElement("div");
  stage.style.cssText = `position:absolute;left:0;top:0;width:${W}px;height:${H}px;transform-origin:0 0;overflow:hidden;`;
  host.append(stage);
  const fit = () => { stage.style.transform = `scale(${opts.scale ? opts.scale() : 1})`; };
  fit();
  let el = null, applied = 0, lastT = -1, baseSig = "";
  const anims = new Map(); // Animation → Zeit (ms) der Aktion, die sie gestartet hat
  const nonRT = !!opts.nonRealTime;

  async function tagFor() {
    let tag = codeTags.get(opts.moduleUrl);
    if (tag) return tag;
    const mod = await import(opts.moduleUrl);
    tag = `omp-gfx-code-${codeTags.size + 1}`;
    customElements.define(tag, class extends mod.default {});
    codeTags.set(opts.moduleUrl, tag);
    return tag;
  }
  // document.getAnimations() sieht Animationen in Schatten-DOMs (Webkomponenten) nicht: alle Schattenwurzeln unterhalb der Bühne einsammeln
  const allAnimations = () => {
    const out = [...document.getAnimations()];
    const walk = (root) => {
      for (const n of root.querySelectorAll("*")) {
        if (n.shadowRoot) {
          if (n.shadowRoot.getAnimations) out.push(...n.shadowRoot.getAnimations());
          walk(n.shadowRoot);
        }
      }
    };
    walk(stage);
    return out;
  };
  const track = (t0) => {
    for (const a of allAnimations()) {
      if (!anims.has(a)) { anims.set(a, t0); a.pause(); }
    }
  };
  async function fresh(d) {
    if (el) { try { await el.dispose?.(); } catch { /* egal */ } el.remove(); }
    anims.clear();
    el = document.createElement(await tagFor());
    stage.append(el);
    const r = await el.load({ renderType: nonRT ? "non-realtime" : "realtime", data: d || {}, renderCharacteristics: { resolution: { width: W, height: H }, frameRate: 25, accessibleRender: false } });
    if (r && r.statusCode >= 400) throw new Error(r.statusMessage || `load: ${r.statusCode}`);
    applied = 0; lastT = -1;
    await nextFrame();
    track(0); // Dauer-Animationen des Hintergrunds
  }
  const ready = fresh(data);
  return {
    ready,
    async seekTo(schedule, T, d) {
      await ready;
      fit();
      const sig = JSON.stringify([d, schedule]);
      if (nonRT) {
        if (sig !== baseSig) { baseSig = sig; await el.setActionsSchedule?.({ schedule }); }
        await el.goToTime?.({ timestamp: T });
        await nextFrame();
        return;
      }
      if (baseSig === "") baseSig = sig; // erster Aufruf: gerade erst geladen
      else if (T < lastT || sig !== baseSig) { baseSig = sig; await fresh(d); }
      lastT = T;
      while (applied < schedule.length && schedule[applied].timestamp <= T) {
        const a = schedule[applied++];
        const fn = el[a.action.type];
        if (typeof fn === "function") {
          const p = fn.call(el, a.action.params || {});
          if (p && p.catch) p.catch(() => {});
        }
        await Promise.resolve();
        track(a.timestamp);
        await nextFrame();
        track(a.timestamp);
      }
      for (const [a, t0] of anims) {
        try { a.currentTime = Math.max(0, T - t0); } catch { /* beendet */ }
      }
      await nextFrame();
    },
    destroy() {
      try { el?.dispose?.(); } catch { /* egal */ }
      stage.remove();
    },
  };
}
