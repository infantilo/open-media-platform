// ───────────────────────────── Panel (Custom Element) ─────────────────────────────

const DEFAULT_UI = { selected: "", centerTab: "in", compact: false, curves: false };

const emptyState = () => ({ channels: [], groups: [], duckRules: [], auxBuses: [], auxFree: 0, scenes: [], contextRules: [], audioContext: { activeSources: [], activeScene: "" }, availableSources: [], availableNodes: [], masterLimiter: { enabled: false, thresholdDb: -6, ratio: 10, makeupDb: 0 } });

const CSS = `
:host{display:block;font-family:var(--omp-font,system-ui,sans-serif);color:var(--c-text);
  --c-bg:var(--omp-bg,#101214);--c-surface:var(--omp-surface,#1a1d21);--c-surface2:#22262b;--c-border:var(--omp-border,#2e3338);
  --c-text:var(--omp-text,#e8eaed);--c-dim:var(--omp-text-dim,#9aa0a6);--c-accent:var(--omp-accent,#4aa3ff);
  --c-air:#2fbf71;--c-mute:#e5484d;--c-auto:#4aa3ff;--c-duck:#b57bff;--c-manual:#f5a524;
  --thumb:16px;--hit:34px;font-size:13px}
@media (pointer:coarse){:host{--thumb:26px;--hit:48px;font-size:14px}}
*{box-sizing:border-box}
[hidden]{display:none!important}
button,select,input{font:inherit;color:inherit}
button{cursor:pointer}
:focus-visible{outline:2px solid var(--c-accent);outline-offset:2px}
.root{background:var(--c-bg);border:1px solid var(--c-border);border-radius:0;display:flex;flex-direction:column;min-height:320px;position:relative}
/* Toolbar */
.spacer{flex:1}
/* Body / Layout */
.center-inner{padding:8px 10px 14px}
.chead2{display:flex;align-items:center;gap:6px;margin-bottom:6px}
.ctitle{flex:1;font-weight:700;font-size:15px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.nav{min-width:var(--hit);min-height:var(--hit);border:1px solid var(--c-border);background:var(--c-surface2);border-radius:0}
.tabs{display:flex;gap:4px;overflow-x:auto;padding-bottom:6px;scrollbar-width:thin;-webkit-overflow-scrolling:touch}
.tab{flex:0 0 auto;min-height:var(--hit);padding:0 12px;border:1px solid var(--c-border);background:var(--c-surface2);border-radius:0;font-size:12px;font-weight:600}
.tab[aria-selected=true]{background:var(--c-accent);color:#04121f;border-color:var(--c-accent)}
.empty{color:var(--c-dim);padding:20px}
.csec{margin:10px 0;padding:10px;border:1px solid var(--c-border);border-radius:0;background:var(--c-bg)}
.csec h3{margin:0 0 8px;font-size:11px;letter-spacing:.06em;text-transform:uppercase;color:var(--c-dim)}
.cgrid{display:grid;grid-template-columns:repeat(auto-fit,minmax(200px,1fr));gap:10px 14px;align-items:end}
.band{min-width:0}.band h4{margin:0 0 6px;font-size:11px;color:var(--c-dim)}
.bands{display:grid;grid-template-columns:repeat(auto-fit,minmax(190px,1fr));gap:12px}
.hint{color:var(--c-dim);font-size:12px;margin:6px 0 0}
.hint.status[data-err="1"]{color:var(--c-mute)}
.rows{display:flex;flex-direction:column;gap:6px}
.row{display:flex;gap:6px 10px;align-items:center;flex-wrap:wrap}
.row .rname{flex:1 1 120px;font-weight:600}
.row .slider{flex:1 1 180px}
.row[data-locked="1"]{opacity:.6}
.arrow{color:var(--c-dim)}
.card{border:1px solid var(--c-border);border-radius:0;padding:8px;margin-bottom:8px;background:var(--c-surface)}
/* Controls */
.tog{min-height:var(--hit);min-width:var(--hit);padding:0 12px;border:1px solid var(--c-border);background:var(--c-surface2);border-radius:0;font-weight:600}
.tog[aria-pressed=true]{background:var(--c-accent);color:#04121f;border-color:var(--c-accent)}
.tog.danger{border-color:#7a2a2d;color:#ff9a9d}
.tog:disabled{opacity:.45;cursor:not-allowed}
.tog.wide{width:100%;text-align:left}
.seg{display:flex;gap:2px;flex-wrap:wrap}
.field{display:flex;flex-direction:column;gap:3px;font-size:11px;color:var(--c-dim)}
.sel-input,.text-input{min-height:var(--hit);background:var(--c-surface2);border:1px solid var(--c-border);border-radius:0;padding:0 8px;color:var(--c-text);min-width:0}
.text-input{flex:1 1 160px}
.picker{border:1px solid var(--c-border);border-radius:0;margin:6px 0;padding:2px 8px}
.picker summary{min-height:var(--hit);display:flex;align-items:center;cursor:pointer}
.checks{display:flex;flex-wrap:wrap;gap:4px 12px;padding:4px 0 8px}
.chk{display:flex;align-items:center;gap:6px;min-height:28px}
.chk input{width:18px;height:18px}
.slider{display:flex;flex-direction:column;gap:2px;min-width:0}
.shead{display:flex;justify-content:space-between;gap:8px;font-size:11px;color:var(--c-dim)}
.sval{color:var(--c-text);font-variant-numeric:tabular-nums}
.srange{position:relative;height:var(--hit);touch-action:none;cursor:pointer}
.srange::before{content:"";position:absolute;left:0;right:0;top:50%;height:4px;margin-top:-2px;background:var(--c-border);border-radius:0}
.sfill{position:absolute;top:50%;height:4px;margin-top:-2px;background:var(--c-accent);border-radius:0}
.sthumb{position:absolute;top:50%;width:var(--thumb);height:var(--thumb);margin-top:calc(var(--thumb)/-2);background:var(--c-text);border-radius:50%;box-shadow:0 1px 4px #0008}
.srange.drag .sthumb{background:var(--c-accent)}
.eqplot{width:100%;height:220px;display:block;background:var(--c-surface);border-radius:0;touch-action:none;--c-text:#e8eaed}
.grm{display:flex;align-items:center;gap:8px}
.grl{width:80px;color:var(--c-dim);font-size:11px}
.grbar{flex:1;height:14px;background:var(--c-border);border-radius:0;position:relative;overflow:hidden}
.grfill{position:absolute;right:0;top:0;bottom:0;width:calc(var(--g,0)*100%);background:var(--c-manual)}
.grval{width:70px;text-align:right;font-variant-numeric:tabular-nums}
.livebig{display:block;margin-top:8px;font-weight:700;font-variant-numeric:tabular-nums}
.scene-go{flex:1 1 140px;min-height:calc(var(--hit) + 6px)}
.scene-go[aria-pressed=true]{background:var(--c-air);border-color:var(--c-air);color:#03140a}
/* Kanal */
.name{flex:1;min-width:0;min-height:var(--hit);background:none;border:0;text-align:left;font-weight:700;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;padding:0 2px}
.name[aria-pressed=true]{color:var(--c-accent)}
.routes{display:flex;flex-wrap:wrap;gap:3px;flex:1 1 100%}.routes:empty{display:none}
.b{font-size:10px;font-weight:700;line-height:1;padding:3px 5px;border-radius:0;border:1px solid var(--c-border);white-space:nowrap;font-variant-numeric:tabular-nums}
.b.onair{box-sizing:border-box;min-width:6.8em;text-align:center}
.b.auto,.b.duck{box-sizing:border-box;min-width:8.8em;text-align:center}
.b.onair[data-state=air]{background:var(--c-air);color:#03140a;border-color:var(--c-air)}
.b.onair[data-state=muted]{background:var(--c-mute);color:#fff;border-color:var(--c-mute)}
.b.onair[data-state=off]{color:var(--c-dim);border-style:dashed}
.b.auto{border-color:var(--c-auto);color:var(--c-auto);border-radius:0}
.b.duck{border-color:var(--c-duck);color:var(--c-duck);border-style:double;border-width:3px}
.b.afv{border-color:var(--c-air);color:var(--c-air)}
.b.afv[data-state=closed]{border-color:var(--c-dim);color:var(--c-dim);border-style:dashed}
.b.manual{background:var(--c-manual);color:#201300;border-color:var(--c-manual)}
.b.media{border-color:var(--c-dim);color:var(--c-dim)}
.b.pfl{background:var(--c-accent);color:#04121f;border-color:var(--c-accent)}
.meter{position:relative;background:#0b0d0f;border-radius:0;overflow:hidden;--v:0;--p:0}
.mfill{position:absolute;inset:0;clip-path:inset(calc((1 - var(--v,0))*100%) 0 0 0);background:linear-gradient(to top,#2fbf71 0 70%,#e6c229 70% 90%,#e5484d 90%)}
.mpeak{position:absolute;background:#fff;opacity:.85}
.meter.multi{display:flex;gap:1px;background:transparent;overflow:visible}
.meter.multi .ml{position:relative;flex:1;min-width:0;min-height:0;background:#0b0d0f;overflow:hidden;--v:0;--p:0}
.meter[data-hot="1"]{box-shadow:0 0 0 1px var(--c-mute)}
/* Scroll und Fader dürfen sich nicht ins Gehege kommen: der Fader nimmt nur Gesten in SEINER Achse, die andere Achse scrollt weiter die Kanalliste. */
.tog.mute[aria-pressed=true]{background:var(--c-mute);color:#fff;border-color:var(--c-mute)}
.tog.solo[aria-pressed=true]{background:var(--c-accent);color:#04121f}
.tog .l{display:none}
/* Dialog + Live-Region */
.ctab-presets{margin-bottom:8px}.pst{display:inline-flex;align-items:center;gap:3px;flex:0 0 auto}.pst-sel{flex:0 0 auto;min-width:96px;width:120px;max-width:170px;height:22px;font-size:11px}.pst-btn{height:22px;min-width:24px;padding:0 5px;font-size:12px;line-height:1;cursor:pointer}
.modal{position:fixed;inset:0;background:#000a;display:flex;align-items:center;justify-content:center;z-index:100}
.modal .box{background:var(--c-surface);border:1px solid var(--c-border);border-radius:0;padding:18px;max-width:360px}
.modal .box.wide{max-width:min(96vw,980px);max-height:88vh;overflow:auto}
.omatrix table{border-collapse:collapse;margin-top:10px}.omatrix th,.omatrix td{padding:4px 8px;text-align:center;border-bottom:1px solid var(--c-border)}.omatrix td.rname{text-align:left;font-weight:600}
.grip{cursor:grab;color:var(--c-dim);font-size:14px;line-height:1;padding:0 2px;user-select:none;touch-action:none}.grip:active{cursor:grabbing}
.sec-out{border-top:3px solid var(--c-border);margin-top:6px;background:linear-gradient(#ffffff08,transparent 60px)}
.sec-grp{border-top:3px solid var(--c-border);margin-top:6px}
.tog.cell{min-width:36px}
.cellwrap{display:flex;gap:4px;justify-content:center}.opan h4{margin:14px 0 4px}
.panner{display:flex;gap:18px;flex-wrap:wrap;align-items:flex-start;margin-top:6px}
.ppad{position:relative;width:200px;height:200px;border:1px solid var(--c-border);border-radius:0;background:radial-gradient(circle at 50% 50%,#ffffff10,transparent 70%);touch-action:none;cursor:crosshair;flex:none}
.ppad:focus-visible{outline:2px solid var(--c-air)}
.pcross{position:absolute;background:var(--c-border);opacity:.6}.pcross.h{left:0;right:0;top:50%;height:1px}.pcross.v{top:0;bottom:0;left:50%;width:1px}
.pspk{position:absolute;transform:translate(-50%,-50%);font-size:11px;color:var(--c-dim);pointer-events:none}
.ppuck{position:absolute;width:20px;height:20px;margin:-10px 0 0 -10px;border-radius:50%;background:var(--c-air);border:2px solid #fff;box-shadow:0 0 8px #0008;pointer-events:none}
.panbox{flex:1 1 100%}
.pctl{display:flex;flex-direction:column;gap:8px;min-width:220px;flex:1 1 220px}.tog.mini{padding:0 6px;min-height:20px}
.gtabs{margin:10px 0 4px}
.afvgivers{margin:8px 0;padding:8px;border:1px solid var(--c-border);border-radius:0}
.afvgiver{margin-top:8px;gap:6px}
.afvcards{display:grid;gap:10px;margin-top:10px}
.afvcard{border:1px solid var(--c-border);border-radius:0;padding:10px}
.afvhead{display:flex;align-items:center;gap:4px;flex-wrap:wrap}
.afvdot{color:var(--c-dim)}.afvdot[data-on="1"]{color:var(--c-air)}
.afvchips{display:flex;gap:6px;flex-wrap:wrap;margin-top:8px}
.chipbtn[aria-pressed="false"]{opacity:.6;border-style:dashed}
.modal .acts{display:flex;gap:8px;margin-top:14px;justify-content:flex-end}
.sr{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0)}
.toastbar{padding:6px 12px;color:var(--c-dim);font-size:12px}
.presetsel{display:none}
.root[data-layout=sheet] .presetbtns{display:none}
.root[data-layout=sheet] .presetsel{display:block}
@media (max-height:520px){
  
  
  
  .presetbtns{display:none}
  .presetsel{display:block}
  
  
}
/* ───── Kompakt-Pass (Nutzerwunsch 2026-10-15: "kompakter, vor allem auf
   kleineren Bildschirmen/Laptop/Mobil") — nur Abstände, Zughöhen und
   Zeilenumbrüche, keine Strukturänderung. Steht bewusst am Ende, damit es
   die Varianten-Regeln oben überstimmt. ───── */
:host{--hit:28px;font-size:12px}
@media (pointer:coarse){:host{--hit:44px;--thumb:24px;font-size:13px}}
.routes{flex:1 1 auto}
.b{padding:2px 4px}
.sec-out,.sec-grp{margin-top:2px}
.root{min-height:200px}
.center-inner{padding:6px 8px 10px}
.csec{margin:6px 0;padding:8px}
.csec h3{margin:0 0 4px}
.cgrid{gap:6px 10px}
.eqplot{height:170px}
.tab{padding:0 9px}
/* ───── Annäherung an Konsole 2: gleiche Palette, Mono-Schrift, Metall-Tasten, kantige Flächen, dichter ───── */
:host{--c-bg:#111;--c-surface:#1a1a1a;--c-surface2:#262626;--c-border:#2c2c2c;--c-text:#d8dde2;--c-dim:#7d848c;--c-accent:#27e0f0;
  --c-air:#25d366;--c-mute:#ff4040;--c-manual:#ffb000;--hit:26px;--thumb:14px;
  font:11px/1.25 ui-monospace,"JetBrains Mono","SF Mono",Menlo,Consolas,monospace}
@media (pointer:coarse){:host{--hit:44px;--thumb:26px;font-size:13px}}
.root{border-radius:0;border-color:#000;min-height:280px}
.tab,.tog,.nav,.sel-input,.text-input{border-radius:0;border-color:#060606;
  background:#303030;box-shadow:0 1px 0 rgba(255,255,255,.12) inset,0 1px 2px rgba(0,0,0,.5)}
.tab,.tog{text-transform:uppercase;letter-spacing:.03em;font-weight:700;font-size:10px}
.tog:hover,.tab:hover,.nav:hover{background:#383838}
.tog[aria-pressed=true],.tab[aria-selected=true]{background:#249dac;color:#001a1f;border-color:#46e6f6}
.scene-go[aria-pressed=true]{background:#1bbbcf;border-color:#46e6f6;color:#001a1f}
.tog.mute[aria-pressed=true]{background:#df3c3c;color:#fff;border-color:#000}
.tog.solo[aria-pressed=true]{background:#ebb61e;color:#221700;border-color:#000}
.sel-input,.text-input{background:#06121c;color:var(--c-accent);border-color:#1d3b52}
.csec h3{letter-spacing:.14em}
.name{min-height:22px;font:700 12px/1 system-ui,sans-serif;color:#04131c;text-shadow:0 1px 0 #fff4}
.name[aria-pressed=true]{color:#04131c;text-decoration:underline}
.meter{background:#050505;border:1px solid #2a2a2a;border-radius:0}
.mfill{background:linear-gradient(to top,#18b84a 0,#2fe06a 60%,#e8d41e 78%,#ff9a1a 90%,#ff3b3b 100%)}
.sval{font-weight:700;color:var(--c-accent)}
.sfill{background:var(--c-accent)}
.sthumb{border-radius:0;background:linear-gradient(90deg,#9a9a9a,#eee 45%,#8a8a8a);border:1px solid #000}
.srange::before{background:#050505;border:1px solid #333}
.b{border-radius:0;font-family:inherit}
.csec,.card,.afvcard,.afvgivers,.picker{border-radius:0;border-color:#2c2c2c;background:#161616}
.csec h3{margin:-10px -10px 8px;padding:4px 8px;background:#202020;border-bottom:1px solid #2c2c2c;color:#9aa3ad}
.eqplot{border-radius:0;border:1px solid #333;background:#0a0a0a}
.modal .box{border-radius:0;background:#1a1a1a;border-color:#444}
.grbar{border-radius:0;background:#050505;border:1px solid #333}
.sec-out,.sec-grp{border-top-width:1px}
`;

class MixerApp {
  constructor(host, nodeId) {
    this.host = host;
    this.nodeId = nodeId;
    this.shadow = host.shadowRoot || host.attachShadow({ mode: "open" });
    this.state = emptyState();
    this.live = new Map();
    this.masterLive = { rms: 0, peak: 0, gr: 0 };
    this.views = new Map();
    this.nodes = [];
    this.touchedAt = 0;
    this.pending = new Map();
    this.flushTimer = null;
    this.width = 0;
    this.ui = this.loadUi();
    this.lastSig = "";
    this.build();
    this.center = new CenterControl(this);
    this.centerHost.append(this.center.root);
    this.center.tabId = this.center.tabs.some((t) => t[0] === this.ui.centerTab) ? this.ui.centerTab : "in";
    this.center.mount();
    this.applyUiToToolbar();
    this.layoutNow();
    this.poll();
    this.loadNodes();
    this.timers = [setInterval(() => this.poll(), 700), setInterval(() => this.loadNodes(), 15000)];
    this.openStream();
    this.raf = requestAnimationFrame((t) => this.tick(t));
    this.ro = new ResizeObserver(() => this.layoutNow());
    this.ro.observe(host);
    window.addEventListener("orientationchange", () => this.layoutNow());
  }

  destroy() {
    for (const t of this.timers) clearInterval(t);
    cancelAnimationFrame(this.raf);
    this.ro?.disconnect();
    this.source?.close();
  }

  // ───── UI-Präferenzen (nur Darstellung) ─────
  get storageKey() {
    return "omp-mixer-ui:" + this.nodeId;
  }
  loadUi() {
    try {
      return { ...DEFAULT_UI, ...JSON.parse(localStorage.getItem(this.storageKey) || "{}") };
    } catch {
      return { ...DEFAULT_UI };
    }
  }
  saveUi() {
    try {
      localStorage.setItem(this.storageKey, JSON.stringify(this.ui));
    } catch {}
  }




  // ───── Zustand ─────
  // Sofortige Abfrage (entprellt), z. B. nach einem On-Air-Wechsel im Live-Strom
  pollSoon() { if (this._pollSoon) return; this._pollSoon = setTimeout(() => { this._pollSoon = null; this.poll(); }, 40); }
  async poll() {
    try {
      const res = await fetch(`/api/v1/nodes/${this.nodeId}/params/mixState`);
      if (!res.ok) return;
      const doc = (await res.json()).value;
      if (!doc) return;
      // Während der Bedienung (und kurz danach) lokale Werte nicht überschreiben.
      if (performance.now() - this.touchedAt < 1500 && this.state.channels.length === doc.channels.length) return;
      this.state = { ...emptyState(), ...doc };
      this.afterState();
    } catch {}
  }
  // Je Ausgabegruppe der Audio-Regeln ein Kanal mit Tag-Erwartung (z. B. role.pt); vorhandene werden übersprungen.
  async syncGroupChannels() {
    let groups = [];
    try {
      const res = await fetch("/api/v1/audio-rules");
      if (res.ok) groups = ((await res.json()).outputProfile || {}).groups || [];
    } catch {}
    for (const g of groups) {
      const tags = (g.tags || []).map((t) => String(t).replace(":", "."));
      if (!tags.length) continue;
      const known = new Set(this.state.channels.map((c) => c.label));
      if (known.has(g.label)) continue;
      await this.cmd("addChannel", { label: g.label });
      await this.poll();
      const ch = this.state.channels.find((c) => c.label === g.label);
      if (ch) await this.cmd("setRouting", { channelId: ch.id, ruleJson: JSON.stringify({ required: tags }) });
    }
    await this.poll();
  }
  async loadNodes() {
    try {
      const res = await fetch("/api/v1/nodes");
      if (res.ok) this.nodes = (await res.json()).filter((n) => n.id !== this.nodeId).map((n) => ({ id: n.id, label: n.label }));
    } catch {}
  }
  cur() {
    return this.state.channels.find((c) => c.id === this.ui.selected) || null;
  }
  ctxFor(ch) {
    const g = this.state.groups.find((x) => x.id === ch.group);
    return { selected: ch.id === this.ui.selected, groupMuted: !!(g && g.mute), autoMixActive: !!(g && g.autoMixEnabled && ch.autoMix.enabled), buses: this.state.auxBuses };
  }

  // ───── Kommandos (Node-Methoden) ─────
  async cmd(method, args) {
    try {
      const res = await fetch(`/api/v1/nodes/${this.nodeId}/methods/${method}`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(args || {}) });
      return res.ok;
    } catch {
      return false;
    }
  }
  /** Gedrosselt: pro Schlüssel gewinnt der letzte Wert (Regler-Ziehen erzeugt keine Anfragenflut). */
  sendNow(method, args, key, mutate) {
    mutate?.();
    this.touchedAt = performance.now();
    return new Promise((resolve) => {
      const prev = this.pending.get(key);
      this.pending.set(key, { method, args, resolvers: [...(prev ? prev.resolvers : []), resolve] });
      if (!this.flushTimer) this.flushTimer = setTimeout(() => this.flush(), 50);
    });
  }
  sendCh(id, method, args, key) {
    return this.sendNow(`channel.${id}.${method}`, args, `${id}.${key || method}`);
  }
  async flush() {
    this.flushTimer = null;
    const items = [...this.pending.values()];
    this.pending.clear();
    await Promise.all(items.map(async (it) => { await this.cmd(it.method, it.args); it.resolvers.forEach((r) => r(true)); }));
    this.touchedAt = performance.now();
  }
  setGainLive(id, db) {
    const ch = this.state.channels.find((c) => c.id === id);
    if (ch) ch.gainDb = db;
    this.touchedAt = performance.now();
    this.sendCh(id, "setGain", { db }, "gain");
    if (id === this.ui.selected) this.center.refresh();
  }
  setGainCommit() {
    clearTimeout(this.flushTimer);
    this.flush();
  }
  toggleMute(id) {
    const ch = this.state.channels.find((c) => c.id === id);
    if (!ch) return;
    ch.mute = !ch.mute;
    this.sendCh(id, "setMute", { muted: ch.mute });
    this.updateChannel(ch);
    this.announce(`${ch.label} ${ch.mute ? "stumm" : "entstummt"}`);
  }
  togglePfl(id) {
    const ch = this.state.channels.find((c) => c.id === id);
    if (!ch) return;
    ch.pfl = !ch.pfl;
    this.sendCh(id, "setPfl", { enabled: ch.pfl });
    this.updateChannel(ch);
    this.center.refresh();
  }
  setLimiter(patch) {
    const l = Object.assign(this.state.masterLimiter, patch);
    this.sendNow("setMasterLimiter", { enabled: l.enabled, thresholdDb: l.thresholdDb, ratio: l.ratio, makeupDb: l.makeupDb }, "limiter");
    this.updateMasterUi();
  }
  openFollow() {
    this.follow = this.follow || new FollowDialog(this);
    this.follow.open();
  }
  openGlobal(tab) {
    this.global = this.global || new GlobalDialog(this);
    this.global.open(tab);
  }
  prompt(message, value = "") {
    return new Promise((resolve) => {
      const done = (v) => { m.remove(); resolve(v); };
      const inp = h("input", { class: "text-input", type: "text", value, maxlength: "40", "aria-label": message });
      inp.addEventListener("keydown", (e) => { if (e.key === "Enter") done(inp.value); if (e.key === "Escape") done(null); });
      const m = h("div", { class: "modal", role: "dialog", "aria-modal": "true", "aria-label": message },
        h("div", { class: "box" }, h("p", { text: message }), inp, h("div", { class: "acts" }, h("button", { class: "tog", type: "button", text: T("am5.4b9727"), onclick: () => done(null) }), h("button", { class: "tog", type: "button", text: "OK", onclick: () => done(inp.value) }))));
      this.shadow.append(m);
      inp.focus();
    });
  }
  openOutputs() {
    this.outputs = this.outputs || new OutputsDialog(this);
    this.outputs.open();
  }
  confirm(message) {
    return new Promise((resolve) => {
      const done = (v) => { m.remove(); resolve(v); };
      const m = h("div", { class: "modal", role: "alertdialog", "aria-modal": "true", "aria-label": message },
        h("div", { class: "box" }, h("p", { text: message }), h("div", { class: "acts" }, h("button", { class: "tog", type: "button", text: T("am5.4b9727"), onclick: () => done(false) }), h("button", { class: "tog danger", type: "button", text: "OK", onclick: () => done(true) }))));
      this.shadow.append(m);
      m.querySelector("button").focus();
    });
  }
  announce(text) {
    this.live_.textContent = "";
    setTimeout(() => (this.live_.textContent = text), 30);
  }

  async moveChannelTo(id, index) {
    const list = this.state.channels;
    const from = list.findIndex((c) => c.id === id);
    if (from < 0) return;
    const i = Math.max(0, Math.min(index, list.length - 1));
    if (i === from) return;
    const [ch] = list.splice(from, 1);
    list.splice(i, 0, ch);
    this.touchedAt = performance.now();
    this.lastSig = "";
    this.renderChannels(true);
    await this.cmd("moveChannel", { channelId: id, toIndex: i });
    this.announce(T("am5.b0237d", { p0: ch.label, p1: i + 1 }));
    this.poll();
  }
  onKey(e) {
    const t = e.composedPath()[0];
    if (t && /^(INPUT|SELECT|TEXTAREA)$/.test(t.tagName)) return;
    if (e.altKey && (e.key === "ArrowLeft" || e.key === "ArrowRight") && !e.ctrlKey && !e.metaKey && this.ui.selected) {
      const i = this.state.channels.findIndex((c) => c.id === this.ui.selected);
      if (i >= 0) { this.moveChannelTo(this.ui.selected, i + (e.key === "ArrowLeft" ? -1 : 1)); e.preventDefault(); }
      return;
    }
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    const sel = this.cur();
    switch (e.key) {
      case "ArrowRight": case "ArrowDown": if (t && t.getAttribute && t.getAttribute("role") === "slider") return; this.step(1); break;
      case "ArrowLeft": case "ArrowUp": if (t && t.getAttribute && t.getAttribute("role") === "slider") return; this.step(-1); break;
      case "m": case "M": if (sel) this.toggleMute(sel.id); break;
      case "s": case "S": if (sel) this.togglePfl(sel.id); break;
      case "Enter": if (t && t.classList && t.classList.contains("name")) this.select(this.ui.selected, { open: true }); return;
      case "Escape": if (this.centerIsOpen()) this.closeCenter(); break;
      default: return;
    }
    e.preventDefault();
  }

  updateChannels() {
    for (const ch of this.state.channels) this.updateChannel(ch);
  }

  // ───── Live-Werte (SSE) ─────
  openStream() {
    const token = (() => { try { return localStorage.getItem("omp-auth-token"); } catch { return null; } })();
    const url = token ? `/api/v1/nodes/${this.nodeId}/stream/levelsUrl?access_token=${encodeURIComponent(token)}` : `/api/v1/nodes/${this.nodeId}/stream/levelsUrl`;
    this.source = new EventSource(url);
    this.source.onmessage = (ev) => {
      let m;
      try { m = JSON.parse(ev.data); } catch { return; }
      if (m.type === "dsp") {
        if (m.channelId == null) { this.masterLive.gr = m.compGr; return; }
        const l = this.live.get(m.channelId) || { rms: 0, peak: 0 };
        Object.assign(l, { compGr: m.compGr, gateGr: m.gateGr, autoDb: m.autoDb, duckDb: m.duckDb, onAir: m.onAir, afv: m.afv, dspAt: performance.now() });
        this.live.set(m.channelId, l);
        return;
      }
      if (m.channelId == null) { this.masterLive.rms = m.rms; this.masterLive.peak = m.peak; this.masterLive.chs = m.chs; return; }
      const l = this.live.get(m.channelId) || { autoDb: 0, duckDb: 0, onAir: false, compGr: 0, gateGr: 0 };
      l.rms = m.rms; l.peak = m.peak; l.chs = m.chs;
      this.live.set(m.channelId, l);
    };
  }
}

