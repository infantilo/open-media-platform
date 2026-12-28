// Touch-Pult (Kap. 142): wenige große Fader in Seiten, Ein- und PFL-Taste, für kleine Touchdisplays
// (800×480 bis 1280×800). Aufruf mit `?view=desk` (im isolierten iframe als `#view=desk`). Datenschicht,
// Befehle und Abgleich sind die der Konsole (`MixerApp`); hier steht nur die Oberfläche.
const T3 = (() => {
  const D = {
    de: { onair: "AUF SENDUNG", offair: "nicht auf Sendung", sum: "SUMME", pflClear: "PFL LÖSCHEN", fine: "FEIN", lock: "SPERRE", locked: "GESPERRT", unlockHint: "1 s halten", on: "EIN", off: "AUS", pfl: "PFL", scene: "Szene", page: "Seite", prev: "Vorige Seite", next: "Nächste Seite", empty: "Keine Kanäle", fader: "Fader", edit: "Seiten bearbeiten", pageName: "Name der Seite", addPage: "+ Seite", delPage: "Seite entfernen", save: "Speichern", discard: "Verwerfen", saveFailed: "Speichern fehlgeschlagen", autoPages: "Ohne gespeicherte Seiten: nach Mischgruppen bzw. der Reihe nach", close: "Schließen", source: "Quelle", none: "— keine —", gain: "Eingang", agGo: "EINPEGELN 5 s", agCancel: "Abbrechen", agApply: "Übernehmen", agUndo: "Rückgängig", agMeasuring: "Messe … noch {s} s", agProposed: "Vorschlag {db} dB (auf Sendung)", agApplied: "Eingang {db} dB gesetzt", agSpeech: "Zu wenig Sprache gemessen", agManual: "Abgebrochen: von Hand verstellt", lev: "Pegelautomatik", levOff: "AUS", levMic: "MIKROFON", levTel: "TELEFON", hold: "HALTEN", pan: "Pan", center: "MITTE" },
    en: { onair: "ON AIR", offair: "not on air", sum: "MASTER", pflClear: "CLEAR PFL", fine: "FINE", lock: "LOCK", locked: "LOCKED", unlockHint: "hold 1 s", on: "ON", off: "OFF", pfl: "PFL", scene: "Scene", page: "Page", prev: "Previous page", next: "Next page", empty: "No channels", fader: "Fader", edit: "Edit pages", pageName: "Page name", addPage: "+ Page", delPage: "Remove page", save: "Save", discard: "Discard", saveFailed: "Saving failed", autoPages: "Without saved pages: by mix group, otherwise in order", close: "Close", source: "Source", none: "— none —", gain: "Input", agGo: "SET LEVEL 5 s", agCancel: "Cancel", agApply: "Apply", agUndo: "Undo", agMeasuring: "Measuring … {s} s left", agProposed: "Proposal {db} dB (on air)", agApplied: "Input set to {db} dB", agSpeech: "Not enough speech measured", agManual: "Cancelled: changed by hand", lev: "Auto level", levOff: "OFF", levMic: "MIC", levTel: "PHONE", hold: "HOLD", pan: "Pan", center: "CENTRE" },
  };
  const lang = document.documentElement.lang === "en" ? "en" : "de";
  return (k) => D[lang][k] ?? D.de[k] ?? k;
})();

/** Ansicht aus `?view=…` (ohne iframe) bzw. `#view=…` (isolierte Oberfläche). */
const wantsDesk = () => [globalThis.location?.search, globalThis.location?.hash].some((q) => new URLSearchParams((q || "").slice(1)).get("view") === "desk");

const DESK_CSS = `
:host{display:block}
.desk{--hit:40px;display:grid;grid-template-rows:44px minmax(0,1fr);height:var(--desk-h,100vh);width:100%;background:#0b0c0d;color:#e8eaed;font:600 14px/1.1 system-ui,sans-serif;overflow:hidden;touch-action:none;overscroll-behavior:none;user-select:none;-webkit-user-select:none;-webkit-touch-callout:none}
.desk[data-tall="1"]{--hit:48px}
.desk *{box-sizing:border-box;border-radius:0}
.desk button,.desk select{font:inherit;color:inherit;background:#2a2e33;border:1px solid #000;min-width:0;padding:0 6px;touch-action:none}
.desk button:focus-visible{outline:2px solid #e8eaed;outline-offset:-2px}
.dk-head{display:flex;gap:4px;align-items:center;padding:2px 4px 2px 48px;background:#16181b;border-bottom:1px solid #000;min-width:0}
.dk-clock{font:600 18px/1 ui-monospace,monospace;font-variant-numeric:tabular-nums;width:92px;flex:none}
.dk-head button,.dk-head select{height:40px;flex:none}
.dk-head>button{width:44px}
.dk-pages{display:flex;gap:2px;flex:1 1 0;min-width:0}
.dk-pages button{flex:1 1 0;overflow:hidden;white-space:nowrap;text-overflow:ellipsis}
.dk-pages button[aria-pressed=true]{background:#e8eaed;color:#000}
.dk-pages button[data-air="1"]{border-bottom:4px solid #e5383b}
.desk select{width:130px}
.dk-air{width:120px;flex:none;height:40px;display:flex;align-items:center;justify-content:center;border:1px solid #333;color:#8b939c;font-size:12px;text-align:center}
.dk-air[data-on="1"]{background:#e5383b;border-color:#e5383b;color:#fff}
.dk-body{display:grid;grid-template-columns:minmax(0,1fr) var(--rail,96px);gap:4px;padding:4px;min-height:0}
.dk-strips{display:grid;grid-template-columns:repeat(var(--n,6),minmax(0,1fr));gap:4px;min-height:0}
.dk-strip,.dk-rail{display:grid;gap:3px;min-height:0;min-width:0}
.dk-strip{grid-template-rows:var(--hit) minmax(0,1fr) 18px 52px 64px}
.desk[data-low="1"] .dk-strip{grid-template-rows:var(--hit) minmax(0,1fr) 18px 64px}
.desk[data-low="1"] .dk-pfl{display:none}
.dk-name{overflow:hidden;white-space:nowrap;text-overflow:ellipsis;border-top:4px solid var(--tag,#2a2e33)!important}
.dk-strip[data-air="1"] .dk-name{background:#e5383b;color:#fff}
.dk-track{position:relative;background:#15171a;border:1px solid #000;min-height:0;touch-action:none;cursor:ns-resize}
.dk-meter{position:absolute;left:4px;top:4px;bottom:4px;width:10px;background:#050506}
.dk-meter i{position:absolute;left:0;right:0;bottom:0;height:0;background:#3fb36b}
.dk-meter i[data-hot="1"]{background:#f5a524}
.dk-rail-way{position:absolute;left:18px;right:2px;top:28px;bottom:28px}
.dk-zero{position:absolute;left:0;right:0;border-top:1px solid #6b737c;font-size:10px;color:#9aa3ad;text-align:right;line-height:12px}
.dk-slot{position:absolute;left:50%;top:0;bottom:0;width:4px;margin-left:-2px;background:#000}
.dk-cap{position:absolute;left:10%;right:10%;height:56px;margin-bottom:-28px;background:#c9ced4;border:1px solid #000;pointer-events:none}
.dk-cap::after{content:"";position:absolute;left:0;right:0;top:50%;margin-top:-2px;height:3px;background:#111}
.dk-track[data-held="1"] .dk-cap{background:#fff}
.dk-db{text-align:center;font:600 13px/18px ui-monospace,monospace;font-variant-numeric:tabular-nums;color:#8fe3ee}
.dk-pfl[aria-pressed=true]{background:#ebb61e!important;color:#221700!important}
.desk .dk-on{font-size:18px}
.dk-on[aria-pressed=true]{background:#e8eaed!important;color:#000!important}
.dk-rail{grid-template-rows:var(--hit) minmax(0,1fr) 18px var(--hit) 52px 64px}
.desk[data-low="1"] .dk-rail{grid-template-rows:var(--hit) minmax(0,1fr) 18px var(--hit) 64px}
.desk[data-low="1"] .dk-rail .dk-clr{display:none}
.dk-sum{display:flex;align-items:center;justify-content:center;background:#16181b;border:1px solid #000}
.dk-bars{display:flex;gap:6px;justify-content:center;padding:4px;background:#15171a;border:1px solid #000;min-height:0}
.dk-bars .dk-meter{position:relative;left:auto;top:auto;bottom:auto;width:14px}
.dk-rail button{font-size:12px;white-space:normal}
.dk-fine[aria-pressed=true]{background:#249dac!important;color:#001a1f!important}
.dk-lock[aria-pressed=true]{background:#f5a524!important;color:#221700!important}
.desk[data-locked="1"] .dk-track,.desk[data-locked="1"] .dk-on,.desk[data-locked="1"] .dk-pfl{opacity:.55}
.dk-none{grid-column:1/-1;align-self:center;text-align:center;color:#9aa3ad}
.dk-dlg{position:absolute;inset:0;z-index:3;background:#0b0c0d;display:grid;grid-template-rows:44px minmax(0,1fr) 56px;gap:4px;padding:4px}
.dk-dlg-head,.dk-dlg-foot{display:flex;gap:4px;align-items:stretch;min-width:0}
.dk-dlg-head{padding-left:44px;align-items:center}
.dk-dlg-head span{color:#9aa3ad;font-size:12px}
.dk-dlg-list{overflow:auto;touch-action:pan-y;display:flex;flex-direction:column;gap:8px;min-height:0}
.dk-dlg-page{display:flex;flex-wrap:wrap;gap:3px;align-items:center;border:1px solid #2a2e33;padding:4px}
.dk-dlg-page input{width:180px;height:44px;font:inherit;background:#000;color:#e8eaed;border:1px solid #444;padding:0 8px}
.desk .dk-dlg-page button,.desk .dk-dlg-foot button{height:44px;padding:0 12px;touch-action:manipulation}
.desk .dk-dlg-page button[aria-pressed=true]{background:#e8eaed;color:#000}
.desk .dk-dlg-foot button{height:56px;min-width:140px}
.dk-dlg-err{color:#ff8a8c;align-self:center}
.dk-strips{position:relative}
.dk-strip[data-sel="1"] .dk-name{outline:3px solid #27e0f0;outline-offset:-3px}
.dk-sheet{position:absolute;top:0;bottom:0;z-index:2;background:#111316;border:1px solid #27e0f0;display:flex;flex-direction:column;justify-content:space-between;gap:3px;padding:4px;overflow:hidden}
.dk-row{display:flex;gap:3px;align-items:center;min-height:0;flex:0 1 48px}
.dk-row>span.dk-lbl{width:110px;flex:none;color:#9aa3ad;font-size:12px}
.desk .dk-row button{flex:1 1 0;height:100%;max-height:48px;min-height:36px;font-size:13px;overflow:hidden;white-space:nowrap}
.desk .dk-row button[aria-pressed=true]{background:#249dac;color:#001a1f}
.desk .dk-row .dk-x{flex:0 0 48px}
.dk-val{flex:1 1 0;text-align:center;font:600 16px/1.2 ui-monospace,monospace;font-variant-numeric:tabular-nums;color:#8fe3ee;min-width:0}
.dk-title{flex:1 1 0;min-width:0;overflow:hidden;white-space:nowrap;text-overflow:ellipsis;font-size:15px}
.dk-note{font-size:12px;color:#9aa3ad;text-align:center;flex:0 0 16px;overflow:hidden;white-space:nowrap}
.dk-sr{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)}
`;

class DeskApp extends MixerApp {
  assemble() {
    this.center = { refresh() {} };
    const style = h("style");
    style.textContent = DESK_CSS;
    this.page = Number(this.ui.deskPage) || 0;
    this.locked = !!this.ui.deskLocked;
    this.fine = false;
    this.strips = new Map();
    this.perPage = 6;

    this.clock = h("div", { class: "dk-clock" });
    this.pagesBar = h("div", { class: "dk-pages", role: "tablist" });
    this.sceneSel = h("select", { "aria-label": T3("scene") });
    this.sceneSel.addEventListener("change", () => { const id = this.sceneSel.value; this.sceneSel.value = ""; if (id && !this.locked) this.cmd("activateScene", { sceneId: id }).then(() => { this.sync.release(); this.poll(); }); });
    this.air = h("div", { class: "dk-air", text: T3("offair") });
    this.head = h("div", { class: "dk-head" }, this.clock,
      h("button", { type: "button", "aria-label": T3("prev"), text: "◀", onclick: () => this.turn(-1) }),
      this.pagesBar,
      h("button", { type: "button", "aria-label": T3("next"), text: "▶", onclick: () => this.turn(1) }),
      h("button", { class: "dk-edit", type: "button", "aria-label": T3("edit"), title: T3("edit"), text: "✎", onclick: () => this.editPages() }),
      this.sceneSel, this.air);

    this.stripsEl = h("div", { class: "dk-strips" });
    this.sumBars = [0, 1].map(() => h("div", { class: "dk-meter" }, h("i")));
    this.sumDb = h("div", { class: "dk-db", text: "−∞" });
    this.fineBtn = h("button", { class: "dk-fine", type: "button", "aria-pressed": "false", text: T3("fine") });
    this.press(this.fineBtn, () => { this.fine = !this.fine; this.fineBtn.setAttribute("aria-pressed", String(this.fine)); });
    this.clrBtn = h("button", { class: "dk-clr", type: "button", text: T3("pflClear") });
    this.press(this.clrBtn, () => { if (!this.locked) for (const c of this.state.channels) if (c.pfl) this.togglePfl(c.id); });
    this.lockBtn = h("button", { class: "dk-lock", type: "button" });
    this.lockBtn.addEventListener("pointerdown", (e) => {
      e.preventDefault();
      if (!this.locked) return this.setLocked(true);
      // Entsperren nur durch Halten.
      const timer = setTimeout(() => this.setLocked(false), 1000);
      const stop = () => clearTimeout(timer);
      for (const type of ["pointerup", "pointercancel", "pointerleave"]) this.lockBtn.addEventListener(type, stop, { once: true });
    });
    const rail = h("div", { class: "dk-rail" }, h("div", { class: "dk-sum", text: T3("sum") }), h("div", { class: "dk-bars" }, ...this.sumBars), this.sumDb, this.fineBtn, this.clrBtn, this.lockBtn);

    this.live_ = h("div", { class: "dk-sr", role: "status", "aria-live": "polite" });
    this.root = h("div", { class: "desk" }, this.head, h("div", { class: "dk-body" }, this.stripsEl, rail), this.live_);
    this.root.addEventListener("contextmenu", (e) => e.preventDefault());
    this.shadow.replaceChildren(style, this.root);
    this.setLocked(this.locked);
    this.tickClock();
    this.clockTimer = setInterval(() => this.tickClock(), 1000);
    // Im isolierten iframe nennt die Shell die freie Höhe als CSS-Variable; die Größe des Elements ändert sich dabei nicht.
    this.availWatch = new MutationObserver(() => this.layoutNow());
    this.availWatch.observe(document.documentElement, { attributes: true, attributeFilter: ["style"] });
    this.layoutNow();
  }

  destroy() {
    clearInterval(this.clockTimer);
    this.availWatch?.disconnect();
    super.destroy();
  }

  tickClock() {
    this.clock.textContent = new Date().toLocaleTimeString("de-AT");
  }

  layoutNow() {
    if (!this.root?.isConnected) return;
    const hostEl = this.host;
    const limit = parseFloat(document.documentElement.style.getPropertyValue("--omp-avail-height")) || window.innerHeight;
    const height = Math.max(300, Math.floor(limit - Math.max(0, hostEl.getBoundingClientRect().top)));
    const width = hostEl.clientWidth || window.innerWidth;
    this.root.style.setProperty("--desk-h", height + "px");
    this.root.dataset.low = height < 440 ? "1" : "0";
    this.root.dataset.tall = height >= 600 ? "1" : "0";
    const perPage = width < 560 ? 4 : width < 1000 ? 6 : width < 1200 ? 8 : 10;
    this.root.style.setProperty("--rail", (perPage <= 6 ? 96 : perPage === 8 ? 104 : 112) + "px");
    if (perPage !== this.perPage) { this.perPage = perPage; this.renderDesk(); }
    this.root.style.setProperty("--n", Math.max(perPage, this.strips.size));
  }

  setLocked(on) {
    if (on) this.closeSheet?.();
    this.locked = on;
    this.ui.deskLocked = on;
    this.saveUi();
    this.root.dataset.locked = on ? "1" : "0";
    this.lockBtn.setAttribute("aria-pressed", String(on));
    this.lockBtn.replaceChildren(h("div", { text: on ? T3("locked") : T3("lock") }), ...(on ? [h("div", { text: T3("unlockHint") })] : []));
  }

  /** Taste schaltet beim Aufsetzen (nicht beim Loslassen); Prellen unter 80 ms zählt nicht. Tastatur: Enter/Leertaste. */
  press(button, fn) {
    let last = -1e9;
    const fire = () => { const now = performance.now(); if (now - last < 80) return; last = now; fn(); };
    button.addEventListener("pointerdown", (e) => { if (e.button > 0) return; e.preventDefault(); fire(); });
    button.addEventListener("keydown", (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); if (!e.repeat) fire(); } });
  }

  /** Seiten: gespeicherte (`deskPages`), sonst Mischgruppen, sonst der Reihe nach. */
  pages() {
    const stored = this.state.deskPages || [];
    if (stored.length) return stored.map((p) => ({ label: p.label, ids: p.channels }));
    const ids = this.state.channels.map((c) => c.id);
    const chunks = (label, list) => Array.from({ length: Math.ceil(list.length / this.perPage) }, (_, i) => ({ label: list.length > this.perPage ? `${label} ${i + 1}` : label, ids: list.slice(i * this.perPage, (i + 1) * this.perPage) }));
    const grouped = this.state.groups.map((g) => ({ g, ids: this.state.channels.filter((c) => c.group === g.id).map((c) => c.id) })).filter((x) => x.ids.length);
    let pages;
    if (!grouped.length) pages = chunks(T3("page"), ids);
    else {
      pages = grouped.flatMap((x) => chunks(x.g.label, x.ids));
      const rest = this.state.channels.filter((c) => !grouped.some((x) => x.g.id === c.group)).map((c) => c.id);
      pages.push(...chunks(T3("page"), rest));
    }
    return pages.length ? pages : [{ label: T3("page"), ids: [] }];
  }

  /** Editor mit ausdrücklichem Speichern; bis dahin ändert sich am Pult nichts. */
  editPages() {
    if (this.locked || this.held() || this.dialog) return;
    const stored = this.state.deskPages || [];
    // Ausgangspunkt: gespeicherte Seiten, sonst die automatisch gebildeten.
    const draft = (stored.length ? stored.map((p) => ({ label: p.label, ids: p.channels })) : this.pages()).map((p) => ({ label: p.label.slice(0, 24), ids: p.ids.filter((id) => this.state.channels.some((c) => c.id === id)) }));
    const list = h("div", { class: "dk-dlg-list" });
    const error = h("span", { class: "dk-dlg-err", role: "alert" });
    const close = () => { this.dialog.remove(); this.dialog = null; };
    const draw = () => {
      list.replaceChildren(...draft.map((page, i) => {
        const name = h("input", { type: "text", maxlength: "24", value: page.label, "aria-label": T3("pageName") });
        name.addEventListener("input", () => (page.label = name.value));
        const chips = this.state.channels.map((c) => h("button", { type: "button", "aria-pressed": String(page.ids.includes(c.id)), text: c.label, onclick: (e) => {
          const on = page.ids.includes(c.id);
          if (!on && page.ids.length >= 16) return;
          page.ids = on ? page.ids.filter((id) => id !== c.id) : [...page.ids, c.id];
          e.currentTarget.setAttribute("aria-pressed", String(!on));
        } }));
        return h("div", { class: "dk-dlg-page" }, name, ...chips, h("button", { type: "button", "aria-label": T3("delPage"), title: T3("delPage"), text: "✕", onclick: () => { draft.splice(i, 1); draw(); } }));
      }));
    };
    const add = h("button", { type: "button", text: T3("addPage"), onclick: () => { if (draft.length < 12) { draft.push({ label: `${T3("page")} ${draft.length + 1}`, ids: [] }); draw(); } } });
    const save = h("button", { class: "dk-save", type: "button", text: T3("save"), onclick: async () => {
      const pages = draft.map((p, i) => ({ label: p.label.trim() || `${T3("page")} ${i + 1}`, channels: p.ids }));
      if (!(await this.cmd("setDeskPages", { json: JSON.stringify(pages) }))) return (error.textContent = T3("saveFailed"));
      close();
      this.page = 0;
      await this.poll();
    } });
    this.dialog = h("div", { class: "dk-dlg", role: "dialog", "aria-modal": "true", "aria-label": T3("edit") },
      h("div", { class: "dk-dlg-head" }, h("strong", { text: T3("edit") }), h("span", { text: T3("autoPages") })), list,
      h("div", { class: "dk-dlg-foot" }, add, h("div", { style: "flex:1" }), error, h("button", { class: "dk-discard", type: "button", text: T3("discard"), onclick: close }), save));
    draw();
    this.root.append(this.dialog);
  }

  held() {
    return [...this.strips.values()].some((s) => s.pointer !== null);
  }

  turn(step) {
    this.showPage(this.page + step);
  }

  showPage(index) {
    // Solange ein Fader gehalten wird, bleibt die Seite stehen.
    if (this.held()) return;
    const count = this.pages().length;
    this.page = ((index % count) + count) % count;
    this.ui.deskPage = this.page;
    this.saveUi();
    this.renderDesk();
  }

  renderDesk() {
    if (!this.stripsEl || this.held()) return;
    const pages = this.pages();
    this.page = Math.min(this.page, pages.length - 1);
    const ids = pages[this.page].ids.filter((id) => this.state.channels.some((c) => c.id === id));
    this.root.style.setProperty("--n", Math.max(this.perPage, ids.length));
    const sig = JSON.stringify([this.page, this.perPage, ids, pages.map((p) => [p.label, p.ids])]);
    if (sig !== this.pageSig) {
      this.pageSig = sig;
      this.pageList = pages;
      this.pagesBar.replaceChildren(...pages.map((p, i) => h("button", { type: "button", role: "tab", "aria-pressed": String(i === this.page), text: p.label, onclick: () => this.showPage(i) })));
      this.strips = new Map(ids.map((id) => [id, this.mkDeskStrip(id)]));
      this.stripsEl.replaceChildren(...(ids.length ? [...this.strips.values()].map((s) => s.root) : [h("div", { class: "dk-none", text: T3("empty") })]));
    }
    for (const c of this.state.channels) this.updateChannel(c);
    if (this.sheetId && !this.strips.has(this.sheetId)) this.closeSheet();
    else if (this.sheetId) {
      // Nach einem Neuaufbau der Züge (replaceChildren) wieder einhängen.
      if (!this.sheet.root.isConnected) this.stripsEl.append(this.sheet.root);
      this.strips.get(this.sheetId).root.dataset.sel = "1";
      this.sheet.update();
    }
  }

  closeSheet() {
    this.sheet?.root.remove();
    if (this.strips.get(this.sheetId)) this.strips.get(this.sheetId).root.dataset.sel = "0";
    this.sheet = null;
    this.sheetId = null;
  }

  /** Kanalblatt an fester Stelle: überdeckt die Nachbarn auf der anderen Seite des Zugs, verschiebt nichts. */
  openSheet(id) {
    if (this.locked || this.held()) return;
    this.closeSheet();
    const strip = this.strips.get(id);
    if (!strip) return;
    const cur = () => this.state.channels.find((c) => c.id === id);
    const updates = [];
    const button = (text, fn, attrs = {}) => { const b = h("button", { type: "button", text, ...attrs }); b.addEventListener("click", () => { if (cur() && !this.locked) { fn(cur()); this.sheet?.update(); } }); return b; };
    const toggle = (text, get, set) => { const b = button(text, (c) => set(c, !get(c))); b.setAttribute("aria-pressed", "false"); updates.push((c) => b.setAttribute("aria-pressed", String(!!get(c)))); return b; };
    const row = (label, ...kids) => h("div", { class: "dk-row" }, label && h("span", { class: "dk-lbl", text: label }), ...kids);

    const title = h("strong", { class: "dk-title" });
    updates.push((c) => (title.textContent = `${c.label} · ${T3("source")}: ${shortLabel(this.state.availableSources.find((s) => s.senderId === c.source)?.label || T3("none"))}`));

    const gainValue = h("span", { class: "dk-val" });
    updates.push((c) => (gainValue.textContent = `${fmtSigned(c.proc.inputGain || 0)} dB`));
    const nudge = (d) => (c) => { c.proc.inputGain = clamp(Math.round((c.proc.inputGain || 0) * 10 + d * 10) / 10, -20, 40); this.sendCh(id, "setInputGain", { db: c.proc.inputGain }, "inputGain"); };
    const auto = (method) => this.sendCh(id, method, {}, "autoGain").then(() => this.pollSoon());
    const go = button(T3("agGo"), (c) => auto(c.autoGain?.state === "measuring" ? "cancelAutoGain" : "startAutoGain"), { class: "dk-go" });
    const act = button(T3("agApply"), (c) => auto(c.autoGain?.state === "proposed" ? "applyAutoGain" : "undoAutoGain"), { class: "dk-act" });
    const note = h("div", { class: "dk-note", "aria-live": "polite" });
    updates.push((c) => {
      const a = c.autoGain || { state: "idle" };
      const db = a.proposalDb === undefined ? "" : fmtSigned(a.proposalDb);
      const text = { measuring: T3("agMeasuring").replace("{s}", a.remainingS), proposed: T3("agProposed").replace("{db}", db), applied: T3("agApplied").replace("{db}", db), failed: a.reason === "manual" ? T3("agManual") : T3("agSpeech") }[a.state] || "";
      note.textContent = text;
      go.textContent = a.state === "measuring" ? T3("agCancel") : T3("agGo");
      act.textContent = a.state === "applied" ? T3("agUndo") : T3("agApply");
      act.style.visibility = a.state === "proposed" || a.state === "applied" ? "visible" : "hidden";
    });

    const kinds = [["levOff"], ["levMic", 3, 3, 1], ["levTel", 9, 12, 2]].map(([label, boost, cut, rate]) => {
      const b = button(T3(label), (c) => {
        const patch = boost === undefined ? { enabled: false } : { enabled: true, maxBoostDb: boost, maxCutDb: cut, riseDbPerS: rate, fallDbPerS: rate * 2 };
        Object.assign(c.proc, boost === undefined ? { levelerEnabled: false } : { levelerEnabled: true, levelerMaxBoost: boost, levelerMaxCut: cut, levelerRise: rate, levelerFall: rate * 2 });
        this.sendCh(id, "setLeveler", patch, "leveler");
      });
      updates.push((c) => b.setAttribute("aria-pressed", String(boost === undefined ? !c.proc.levelerEnabled : !!c.proc.levelerEnabled && c.proc.levelerMaxBoost === boost && c.proc.levelerMaxCut === cut)));
      return b;
    });
    const hold = toggle(T3("hold"), (c) => c.proc.levelerHold, (c, v) => { c.proc.levelerHold = v; this.sendCh(id, "setLevelerHold", { hold: v }, "levelerHold"); });

    const panValue = h("span", { class: "dk-val" });
    updates.push((c) => { const v = c.proc.pan || 0; panValue.textContent = Math.abs(v) < 0.005 ? "C" : (v < 0 ? "L " : "R ") + Math.round(Math.abs(v) * 100); });
    const pan = (value) => (c) => { c.proc.pan = clamp(Math.round(value(c.proc.pan || 0) * 10) / 10, -1, 1); this.sendCh(id, "setPan", { pan: c.proc.pan }, "pan"); };

    const root = h("div", { class: "dk-sheet", role: "dialog", "aria-label": cur()?.label },
      row(null, title, button("✕", () => this.closeSheet(), { class: "dk-x", "aria-label": T3("close") })),
      row(T3("gain"), button("−", nudge(-1), { class: "dk-minus" }), gainValue, button("+", nudge(1), { class: "dk-plus" })),
      row("", go, act), note,
      row(T3("lev"), ...kinds, hold),
      row(T3("pan"), button("◀ L", pan((v) => v - 0.1)), panValue, button("R ▶", pan((v) => v + 0.1)), button(T3("center"), pan(() => 0))),
      row(null,
        toggle("GATE", (c) => c.proc.gateEnabled, (c, v) => { c.proc.gateEnabled = v; this.sendCh(id, "setGate", { enabled: v }, "gate"); }),
        toggle("COMP", (c) => c.proc.compEnabled, (c, v) => { c.proc.compEnabled = v; this.sendCh(id, "setComp", { enabled: v }, "comp"); }),
        toggle("EQ", (c) => !c.proc.eqBypass, (c, v) => { c.proc.eqBypass = !v; this.sendCh(id, "setEqBypass", { bypass: !v }, "eqBypass"); }),
        toggle("AUTOMIX", (c) => c.autoMix.enabled, (c, v) => { c.autoMix.enabled = v; this.sendCh(id, "setAutoMix", { enabled: v }, "automix"); })));
    // Links oder rechts neben dem gewählten Zug, je nachdem wo mehr Platz ist.
    const left = strip.root.offsetLeft, right = this.stripsEl.clientWidth - left - strip.root.offsetWidth;
    if (right >= left) Object.assign(root.style, { left: `${left + strip.root.offsetWidth + 4}px`, right: "0" });
    else Object.assign(root.style, { left: "0", width: `${left - 4}px` });
    this.sheetId = id;
    this.sheet = { root, update: () => { const c = cur(); if (c) for (const u of updates) u(c); } };
    strip.root.dataset.sel = "1";
    this.stripsEl.append(root);
    this.sheet.update();
  }

  mkDeskStrip(id) {
    const channel = () => this.state.channels.find((c) => c.id === id);
    const s = { pointer: null, start: null };
    s.name = h("button", { class: "dk-name", type: "button", onclick: () => (this.sheetId === id ? this.closeSheet() : this.openSheet(id)) });
    s.meter = h("i");
    s.cap = h("div", { class: "dk-cap" });
    const zero = h("div", { class: "dk-zero", text: "0", style: `bottom:${dbToPos(0) * 100}%` });
    s.way = h("div", { class: "dk-rail-way" }, h("div", { class: "dk-slot" }), zero, s.cap);
    s.track = h("div", { class: "dk-track", role: "slider", tabindex: "0", "aria-orientation": "vertical", "aria-valuemin": "-60", "aria-valuemax": "12" }, h("div", { class: "dk-meter" }, s.meter), s.way);
    s.db = h("div", { class: "dk-db" });
    s.pfl = h("button", { class: "dk-pfl", type: "button", "aria-pressed": "false", text: T3("pfl") });
    s.on = h("button", { class: "dk-on", type: "button", "aria-pressed": "false", text: T3("on") });
    s.root = h("div", { class: "dk-strip" }, s.name, s.track, s.db, s.pfl, s.on);
    this.press(s.pfl, () => { if (!this.locked) this.togglePfl(id); });
    this.press(s.on, () => { if (!this.locked) this.toggleMute(id); });

    const set = (db) => {
      db = Math.round(db * 10) / 10;
      if (Math.abs(db) <= 0.4) db = 0;
      if (channel()?.gainDb === db) return;
      this.setGainLive(id, db);
      this.updateChannel(channel());
    };
    // Relativ ab Berührung: ein Tipp auf die Bahn lässt den Fader nicht springen.
    s.track.addEventListener("pointerdown", (e) => {
      e.preventDefault();
      if (this.locked || s.pointer !== null || !channel()) return;
      s.pointer = e.pointerId;
      s.track.setPointerCapture(e.pointerId);
      s.track.dataset.held = "1";
      s.start = { y: e.clientY, pos: dbToPos(channel().gainDb), travel: s.way.clientHeight || 1, fine: this.fine, moved: false };
    });
    s.track.addEventListener("pointermove", (e) => {
      if (e.pointerId !== s.pointer || !channel()) return;
      const g = s.start;
      // FEIN während des Ziehens umgeschaltet (zweite Hand): ab hier neu rechnen.
      if (g.fine !== this.fine) Object.assign(g, { y: e.clientY, pos: dbToPos(channel().gainDb), fine: this.fine });
      // Kleine Wackler beim Aufsetzen bewegen nichts.
      if (!g.moved && Math.abs(e.clientY - g.y) < 3) return;
      g.moved = true;
      set(posToDb(g.pos + ((g.y - e.clientY) / g.travel) * (g.fine ? 0.25 : 1)));
    });
    const release = (e) => {
      if (e.pointerId !== s.pointer) return;
      s.pointer = null;
      s.track.dataset.held = "0";
      if (s.start.moved) this.setGainCommit();
      this.renderDesk();
    };
    for (const type of ["pointerup", "pointercancel", "lostpointercapture"]) s.track.addEventListener(type, release);
    s.track.addEventListener("keydown", (e) => {
      const step = { ArrowUp: 0.5, ArrowDown: -0.5, PageUp: 6, PageDown: -6 }[e.key];
      if (!step || this.locked || !channel()) return;
      e.preventDefault();
      set(clamp(channel().gainDb + step, -60, 12));
      this.setGainCommit();
    });
    // Doppeltipp auf die dB-Zahl (nicht auf die Kappe) setzt 0 dB.
    let tapped = -1e9;
    s.db.addEventListener("pointerdown", (e) => {
      e.preventDefault();
      const now = performance.now();
      if (now - tapped < 400 && !this.locked) { set(0); this.setGainCommit(); tapped = -1e9; } else tapped = now;
    });
    return s;
  }

  updateChannel(ch) {
    const s = ch && this.strips.get(ch.id);
    if (!s) return;
    if (s.name.textContent !== ch.label) s.name.textContent = ch.label;
    s.name.style.setProperty("--tag", this.colorOfDesk(ch));
    s.cap.style.bottom = `${dbToPos(ch.gainDb) * 100}%`;
    const db = ch.gainDb <= -59.5 ? "−∞" : fmtSigned(ch.gainDb);
    if (s.db.textContent !== db) s.db.textContent = db;
    s.track.setAttribute("aria-valuenow", String(ch.gainDb));
    s.track.setAttribute("aria-label", `${ch.label} ${T3("fader")}`);
    if (ch.id === this.sheetId) this.sheet?.update();
    s.pfl.setAttribute("aria-pressed", String(!!ch.pfl));
    s.on.setAttribute("aria-pressed", String(!ch.mute));
    s.on.textContent = ch.mute ? T3("off") : T3("on");
  }

  updateChannels() {
    for (const c of this.state.channels) this.updateChannel(c);
  }

  renderChannels() {
    this.renderDesk();
  }

  colorOfDesk(ch) {
    const i = this.state.groups.findIndex((g) => g.id === ch.group);
    return i >= 0 ? C2_PALETTE[i % C2_PALETTE.length] : "#2a2e33";
  }

  afterState() {
    this.renderDesk();
    const scenes = JSON.stringify(this.state.scenes.map((s) => [s.id, s.label]));
    if (scenes !== this.sceneSig) {
      this.sceneSig = scenes;
      this.sceneSel.replaceChildren(h("option", { value: "", text: `${T3("scene")} …` }), ...this.state.scenes.map((s) => h("option", { value: s.id, text: s.label })));
      this.sceneSel.style.visibility = this.state.scenes.length ? "visible" : "hidden";
    }
  }

  updateMasterUi() {}

  tick(now) {
    this.raf = requestAnimationFrame((t) => this.tick(t));
    if (now - (this.lastTick || 0) < 33) return;
    this.lastTick = now;
    const bar = (el, v) => { el.style.height = `${clamp(v, 0, 1) * 100}%`; el.dataset.hot = v > 0.85 ? "1" : "0"; };
    const onAir = (id) => !!this.live.get(id)?.onAir;
    for (const [id, s] of this.strips) {
      bar(s.meter, this.live.get(id)?.rms || 0);
      const air = onAir(id) ? "1" : "0";
      if (s.root.dataset.air !== air) s.root.dataset.air = air;
    }
    for (const m of this.sumBars) bar(m.firstChild, this.masterLive.rms || 0);
    const peak = this.masterLive.peak || 0;
    const text = peak <= 0.005 ? "−∞" : fmtSigned(peak * 60 - 60);
    if (this.sumDb.textContent !== text) this.sumDb.textContent = text;
    const any = this.state.channels.some((c) => onAir(c.id)) ? "1" : "0";
    if (this.air.dataset.on !== any) { this.air.dataset.on = any; this.air.textContent = any === "1" ? T3("onair") : T3("offair"); }
    // Eine Seite mit einem Kanal auf Sendung, die nicht offen ist, bekommt einen roten Rand.
    [...this.pagesBar.children].forEach((b, i) => {
      const air = i !== this.page && this.pageList?.[i]?.ids.some(onAir) ? "1" : "0";
      if (b.dataset.air !== air) b.dataset.air = air;
    });
  }
}

class OmpAudioMixerPanel extends HTMLElement {
  connectedCallback() {
    const App = wantsDesk() ? DeskApp : ConsoleApp;
    this.app = new App(this, this.getAttribute("node-id"));
  }
  disconnectedCallback() {
    this.app?.destroy();
  }
}

if (!customElements.get("omp-audio-mixer-panel")) {
  customElements.define("omp-audio-mixer-panel", OmpAudioMixerPanel);
}
