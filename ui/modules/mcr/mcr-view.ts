// Arbeitsplatz „Hauptkontrollraum“ (UMSETZUNG 106.15): Eventliste, Event-Detail mit Leitungskarten, Vorlagen, Hausformat.
// Aufbau: Karten werden einmal gebaut und danach nur noch in ihren Werten aktualisiert (feste Größen, kein Springen).
import { AlarmWatch } from "./alarm-watch.ts";
import { visibleInterval } from "../../kit/visible-interval.ts";
import { apiFetch, confirmDialog, deckTabRegister, deckTabUnregister, dateLocale, features, getLang, t, whoami } from "../host.ts";
import { hasFeature } from "../../kit/features.ts";
import { promptDialog } from "../../kit/omp-prompt.ts";
import { dateTime, ensureStyle, field, h, input, modal, nextFullHour, note, quickTimes, segmented, select, toLocalValue, fail, info } from "./mcr-dom.ts";
import { eventMessages, msgText } from "./msg-text.ts";
import { checkLabel } from "./wall-logic.ts";
import { ackAlarms } from "./alarm-ack.ts";
import { houseFields, openLineForm } from "./line-form.ts";
import { openMatrix } from "./matrix-view.ts";
import { chainEditor } from "./chain-editor.ts";
import { Timeline } from "./timeline-view.ts";
import { type Stage, type StageType } from "./chain-logic.ts";
import { Wall } from "./wall-view.ts";
import { AlarmHistory } from "./alarm-view.ts";
import { type Report, reportFile, reportHtml } from "./report-logic.ts";
import { type MonCfg, monitorEditor } from "./monitor-editor.ts";
import { type Member, membersEditor } from "./members-editor.ts";
import { intercomLinksEditor } from "./intercom-links-editor.ts";
import { eventSlotsEditor } from "./event-slots-editor.ts";
import type { EventSlots } from "./event-slots-logic.ts";
import type { LinkSet } from "./intercom-links-logic.ts";
import {
  avLight, fmtConfidence, fmtMs, fmtVideo, type Graph, type HouseDraft, type LineDraft, lineMode, MODE_COLOR, needsConfirm, nextStep, otherSteps, parseStages, relTime, restartsInput, groupEvents, type RailEvent,
  scalePct, STATE_INFO, STATES, stateColor, validateHouse, elapsed, endInfo, readiness, recState, type RecInfo, startedLines,
} from "./mcr-logic.ts";

type Obj = Record<string, any>;

async function api<T = Obj>(method: string, path: string, body?: unknown): Promise<{ ok: boolean; status: number; data: T }> {
  try {
    const res = await apiFetch(`/api/v1/mcr${path}`, { method, headers: body === undefined ? undefined : { "Content-Type": "application/json" }, body: body === undefined ? undefined : JSON.stringify(body) });
    let data = {} as T;
    try {
      data = await res.json();
    } catch { /* leer */ }
    return { ok: res.ok, status: res.status, data };
  } catch (e) {
    return { ok: false, status: 0, data: { error: String(e) } as unknown as T };
  }
}

/** Bedienhinweis des Servers (`code`) in der Sprache der Oberfläche; unbekannte Schlüssel zeigen den Text des Servers. */
const opText = (d: Obj): string => {
  const key = `mcr.op.${d.code}`;
  const s = d.code ? t(key) : key;
  return s === key ? String(d.error ?? t("mcr.err.generic")) : s;
};
/** Auswahl je Arbeitsplatz; ohne Speicher (privates Fenster) gilt die Vorgabe. */
const stored = (key: string, fallback: string): string => {
  try {
    return localStorage.getItem(key) ?? fallback;
  } catch {
    return fallback;
  }
};
const store = (key: string, value: string) => {
  try {
    localStorage.setItem(key, value);
  } catch { /* ohne Speicher */ }
};
const hasSender = (l: Obj) => !!(l.handover as Obj | undefined)?.sender;
const decimalSep = () => (getLang() === "de" ? "," : ".");
const errText = (d: Obj): string => (d.problems as string[] | undefined)?.join("\n") || (d.code === "stale" ? t("mcr.err.stale") : d.code === "confirmation_required" ? t("mcr.err.confirm") : opText(d));

interface AlarmRow { id: string; ackedBy?: string; lineId: string; kind: string; severity: string; startedAt: string }

interface CardRefs {
  root: HTMLElement;
  lamp: HTMLElement;
  inFmt: HTMLElement;
  inSub: HTMLElement;
  houseFmt: HTMLElement;
  wire: HTMLElement;
  val: HTMLElement;
  lbl: HTMLElement;
  needle: HTMLElement;
  conf: HTMLElement;
  measure: HTMLButtonElement;
  adopt: HTMLButtonElement;
  stats: HTMLElement;
  ret: HTMLElement;
  rec: HTMLElement;
  alarm: HTMLElement;
  sender: HTMLElement;
  err: HTMLElement;
  modeSeg: HTMLElement;
  sig: string;
}

interface Slot { nodeType?: string; video?: boolean; audio?: boolean; data?: boolean; strict?: boolean; ports?: Record<string, string>; env?: Record<string, string>; params?: Record<string, unknown>; maxFrames?: number }
interface Slots { normalizer?: Slot; converter?: Slot; avdelay?: Slot; splitter?: Slot; matrix?: Slot; monitor?: Slot; multiviewer?: Slot }

class McrView extends HTMLElement {
  #tab: "wall" | "events" | "timeline" | "alarms" | "templates" | "house" = "wall";
  #timeline: Timeline | null = null;
  #alarms: AlarmHistory | null = null;
  #wall: Wall | null = null;
  #events: Obj[] = [];
  #graph: Graph = {};
  #query = "";
  #table = stored("mcr.table", "") === "1";
  #filter = stored("mcr.filter", "open");
  #sel = "";
  #ev: Obj | null = null;
  #watch = new AlarmWatch((c) => this.#showCounts(c));
  #t4 = 0;
  #counts = [h("span", { class: "mcr-count" }), h("span", { class: "mcr-count" })];
  #staleFlag = h("span", { class: "mcr-staleflag", role: "status" });
  #evAt = Date.now(); // letzter gelungene Abruf des gewählten Events
  #status: Obj | null = null;
  #templates: Obj[] = [];
  #global: Obj | null = null;
  #globalChain: Stage[] = [];
  #stageTypes: StageType[] = [];
  #slots: Slots = {};
  #captionLang = "de";
  /** Node-Typen des Katalogs (Auswahllisten der Einstellungen). */
  #catalog: { type: string; label: string }[] = [];
  #isAdmin = false;
  #canManage = true;
  #canLive = true;

  /** Darf die Person am Event handeln? Der Server meldet es je Event (`access`); ohne Angabe gelten die globalen Rechte. */
  #can(ev: Obj | null | undefined, what: "test" | "live" | "edit"): boolean {
    const a = ev?.access as Obj | undefined;
    if (a) return !!a[what];
    return what === "edit" ? this.#canManage : this.#canLive;
  }

  /** Zustandswechsel: Geplant ↔ Test bedient die Technik, alles andere die Leitung. */
  #canStep(ev: Obj, to: string): boolean {
    return this.#can(ev, to === "testing" || to === "planned" ? "test" : "live");
  }
  #t1 = 0;
  #t2 = 0;
  #t3 = 0;
  #cards = new Map<string, CardRefs>();
  #railSig = "";
  #mainSig = "";
  #retention = 30;
  /** Offene Alarme des gewählten Events (Alarmzeile der Karten). */
  #alarmRows: AlarmRow[] = [];
  /** Events, deren Zustandswechsel noch läuft. */
  #busy = new Set<string>();
  #root = h("div", { class: "mcr" });
  #body = h("div", { class: "mcr-body" });
  #clock = h("span", { class: "mcr-clock" });
  #loaded = false;

  connectedCallback() {
    ensureStyle();
    this.style.cssText = "display:block;box-sizing:border-box;width:100%;height:100%;";
    deckTabRegister("mcr", "MCR", this); // Stream Deck: Tab für diese Ansicht (Adapter in der Shell)
    if (!this.#loaded) {
      this.#loaded = true;
      void this.#init();
    } else this.#start();
  }

  disconnectedCallback() {
    document.removeEventListener("keydown", this.#onKey);
    deckTabUnregister("mcr");
    clearInterval(this.#t1);
    clearInterval(this.#t2);
    clearInterval(this.#t3);
    clearInterval(this.#t4);
    this.#wall?.stop();
  }

  async #init() {
    const w = await whoami();
    this.#isAdmin = !!w.isAdmin || !!w.canConfigure || !w.authRequired;
    // Rechte aus den Funktionsrechten der Person (z. B. Gruppe „hkr“): ohne Recht keine Bedienelemente dafür (der Server prüft ohnehin).
    if (w.authRequired) {
      const f = await features().catch(() => null);
      this.#canManage = this.#isAdmin || hasFeature(f, "mcr.manage");
      this.#canLive = this.#isAdmin || hasFeature(f, "mcr.live");
    }
    this.replaceChildren(this.#root);
    this.#root.replaceChildren(this.#tabsBar(), this.#body);
    await Promise.all([this.#loadEvents(), this.#loadTemplates(), this.#loadGlobal(), this.#loadCatalog()]);
    const ref = this.getAttribute("focus-ref");
    if (ref) {
      this.#sel = ref;
      this.#tab = "events";
      this.#root.querySelectorAll(".mcr-tab").forEach((x, i) => x.setAttribute("aria-selected", String(i === 1)));
    }
    this.#paint();
    this.#start();
  }

  #start() {
    document.removeEventListener("keydown", this.#onKey);
    document.addEventListener("keydown", this.#onKey);
    clearInterval(this.#t1);
    clearInterval(this.#t2);
    clearInterval(this.#t3);
    this.#t1 = visibleInterval(() => void this.#pollList(), 5000) as unknown as number;
    this.#t2 = visibleInterval(() => void this.#pollStatus(), 2000) as unknown as number;
    this.#t3 = setInterval(() => this.#tickClock(), 1000) as unknown as number;
    this.#tickClock();
    // Alarme auch außerhalb der Wand verfolgen (und bei verdecktem Fenster, für den Signalton); auf der Wand liefert diese die Daten.
    clearInterval(this.#t4);
    this.#t4 = setInterval(() => {
      if (this.#tab !== "wall") void this.#watch.poll();
    }, 3000) as unknown as number;
    void this.#watch.poll();
    if (this.#tab === "wall") this.#wall?.start();
  }

  /** Kurzbefehle. Zustandswechsel haben bewusst keine Einzeltaste. */
  #onKey = (e: KeyboardEvent) => {
    if (e.defaultPrevented || e.ctrlKey || e.altKey || e.metaKey || !this.isConnected || !this.getClientRects().length) return;
    if (document.querySelector(".mcr-back, .mcr-menu, omp-confirm, omp-prompt")) return;
    const el = (e.composedPath()[0] ?? e.target) as HTMLElement;
    const tabs = Array.from(this.querySelectorAll<HTMLButtonElement>(".mcr-tab"));
    const at = tabs.indexOf(el as HTMLButtonElement);
    if (at >= 0 && (e.key === "ArrowRight" || e.key === "ArrowLeft")) {
      const next = tabs[(at + (e.key === "ArrowRight" ? 1 : tabs.length - 1)) % tabs.length];
      next.click();
      next.focus();
    } else if (el.closest("input, select, textarea, [contenteditable]")) return;
    else if (/^[1-9]$/.test(e.key) && tabs[Number(e.key) - 1]) tabs[Number(e.key) - 1].click();
    else if (e.key === "/") {
      if (this.#tab !== "events") tabs[1]?.click();
      setTimeout(() => this.querySelector<HTMLInputElement>(".mcr-search")?.focus(), 0);
    } else if (e.key === "?") this.#keyHelp();
    else if (e.key.toLowerCase() === "q" && this.#tab === "events" && this.#ev) {
      const a = this.#alarmRows.filter((x) => !x.ackedBy).sort((x, y) => x.startedAt.localeCompare(y.startedAt))[0];
      if (a && this.#can(this.#ev, "test")) void ackAlarms([{ eventId: this.#ev.id, id: a.id }]).then(() => this.#pollStatus());
    } else return;
    e.preventDefault();
  };

  #keyHelp() {
    const body = h("div", { class: "mcr-form" }, ...["tabs", "search", "ack", "wall", "help"].map((k) => h("div", {}, t(`mcr.keys.${k}`))));
    void modal(t("mcr.keys.title"), body, { save: t("mcr.wall.close"), info: true, onSave: () => true });
  }

  #tickClock() {
    this.#clock.textContent = new Date().toLocaleTimeString(dateLocale(), { hour: "2-digit", minute: "2-digit", second: "2-digit" });
    this.#tickTimes();
  }

  // ---- Daten ----------------------------------------------------------------------------------------------------------

  async #loadEvents() {
    const r = await api<{ events: Obj[]; lifecycle: Graph }>("GET", "/events");
    if (r.ok) {
      this.#events = r.data.events ?? [];
      this.#graph = r.data.lifecycle ?? {};
    }
  }
  async #loadTemplates() {
    const r = await api<{ templates: Obj[] }>("GET", "/templates");
    if (r.ok) this.#templates = r.data.templates ?? [];
  }
  async #loadGlobal() {
    const r = await api<{ houseFormat: Obj | null; chain?: Stage[]; stageTypes?: StageType[]; slots?: Slots; captionLanguage?: string }>("GET", "/settings");
    if (r.ok) {
      this.#global = r.data.houseFormat ?? null;
      this.#globalChain = r.data.chain ?? [];
      this.#stageTypes = r.data.stageTypes ?? [];
      this.#slots = r.data.slots ?? {};
      this.#captionLang = r.data.captionLanguage ?? "de";
      this.#retention = (r.data as Obj).alarmRetentionDays ?? 30;
    }
  }
  async #loadCatalog() {
    try {
      const r = await apiFetch("/api/v1/catalog");
      if (r.ok) {
        const list = (await r.json()) as { type: string; label?: string }[];
        this.#catalog = (Array.isArray(list) ? list : []).map((x) => ({ type: x.type, label: x.label || x.type })).sort((a, b) => a.label.localeCompare(b.label));
      }
    } catch { /* ohne Katalog bleibt nur der eingetragene Typ wählbar */ }
  }

  /** Auswahl eines Node-Typs aus dem Katalog; ein eingetragener Typ, der nicht (mehr) im Katalog steht, bleibt mit Hinweis wählbar. */
  #typeSelect(value: string, opts: { emptyLabel?: string } = {}): HTMLSelectElement {
    const options: { value: string; label: string }[] = [];
    if (opts.emptyLabel) options.push({ value: "", label: opts.emptyLabel });
    for (const c of this.#catalog) options.push({ value: c.type, label: c.label === c.type ? c.type : `${c.label} (${c.type})` });
    if (value && !this.#catalog.some((c) => c.type === value)) options.push({ value, label: `${value} — ${t("mcr.slots.notInCatalog")}` });
    const sel = select(options, value);
    sel.disabled = !this.#isAdmin;
    sel.style.cssText = "flex:1 1 150px;min-width:0;max-width:100%"; // gleich breit in jeder Zeile
    return sel;
  }

  async #loadEvent() {
    if (!this.#sel) {
      this.#ev = null;
      return;
    }
    const id = this.#sel;
    const r = await api("GET", `/events/${id}`);
    if (id !== this.#sel) return; // Antwort zu einer früheren Auswahl
    if (r.ok) {
      this.#ev = r.data;
      this.#loaded_();
      return;
    }
    if (r.status === 404) {
      this.#ev = null;
      this.#sel = "";
      this.#loaded_();
      return;
    }
    // Server nicht erreichbar oder Fehler: den letzten Stand behalten und als alt kennzeichnen.
    if (this.#ev?.id !== id) this.#ev = null;
    this.#stale();
  }

  #loaded_() {
    this.#evAt = Date.now();
    this.#staleFlag.textContent = "";
  }

  #stale() {
    this.#staleFlag.textContent = t("mcr.stale.asOf", { time: new Date(this.#evAt).toLocaleTimeString(dateLocale()) });
  }

  #showCounts(c: { fresh: number; open: number }) {
    for (const el of this.#counts) {
      el.title = t("mcr.count.title", c);
      el.replaceChildren(...(c.open ? [h("b", {}, String(c.fresh)), ` / ${c.open}`] : []));
    }
  }

  async #pollList() {
    await this.#loadEvents();
    if (this.#sel) await this.#loadEvent();
    if (this.#tab === "events") this.#paintEvents(false);
  }

  async #pollStatus() {
    if (this.#tab !== "events" || !this.#ev || (this.#ev.state !== "testing" && this.#ev.state !== "live")) return;
    const [r, al] = await Promise.all([
      api("GET", `/events/${this.#sel}/status`),
      api<{ alarms?: AlarmRow[] }>("GET", `/events/${this.#sel}/alarms?open=1`),
    ]);
    if (al.ok) this.#alarmRows = al.data.alarms ?? [];
    if (!r.ok && r.status !== 404) return this.#stale();
    if (r.ok && this.#ev && r.data.eventId === this.#ev.id) {
      this.#loaded_();
      this.#status = r.data;
      this.#updateCards();
    }
  }

  // ---- Rahmen ---------------------------------------------------------------------------------------------------------

  #tabsBar(): HTMLElement {
    const tabs = h("div", { class: "mcr-tabs", role: "tablist" });
    const mk = (id: "wall" | "events" | "timeline" | "alarms" | "templates" | "house", label: string) => {
      const b = h("button", { class: "mcr-tab", role: "tab", type: "button", "aria-selected": String(this.#tab === id) }, label);
      b.addEventListener("click", () => {
        this.#tab = id;
        for (const x of Array.from(tabs.querySelectorAll(".mcr-tab"))) x.setAttribute("aria-selected", "false");
        b.setAttribute("aria-selected", "true");
        this.#paint();
      });
      return b;
    };
    const wallTab = mk("wall", t("mcr.tab.wall")), alarmTab = mk("alarms", t("mcr.tab.alarms"));
    wallTab.append(this.#counts[0]);
    alarmTab.append(this.#counts[1]);
    const sound = h("button", { type: "button", class: "mcr-btn mcr-btn-sm mcr-btn-quiet mcr-sound", title: t("mcr.sound.title") });
    const paintSound = () => {
      sound.textContent = t(this.#watch.sound ? "mcr.sound.on" : "mcr.sound.off");
      sound.setAttribute("aria-pressed", String(this.#watch.sound));
    };
    sound.addEventListener("click", () => {
      this.#watch.sound = !this.#watch.sound;
      paintSound();
    });
    paintSound();
    tabs.append(wallTab, mk("events", t("mcr.tab.events")), mk("timeline", t("mcr.tab.timeline")), alarmTab, ...(this.#canManage ? [mk("templates", t("mcr.tab.templates")), mk("house", t("mcr.tab.house"))] : []), h("span", { class: "mcr-tab-spacer" }), this.#staleFlag, sound, this.#clock);
    return tabs;
  }

  #paint() {
    if (this.#tab !== "wall") this.#wall?.stop();
    if (this.#tab !== "timeline") this.#timeline?.stop();
    if (this.#tab === "wall") this.#paintWall();
    else if (this.#tab === "events") void this.#loadEvent().then(() => this.#paintEvents(true));
    else if (this.#tab === "timeline") this.#paintTimeline();
    else if (this.#tab === "alarms") this.#paintAlarms();
    else if (this.#tab === "templates") this.#paintTemplates();
    else this.#paintHouse();
  }

  #paintTimeline() {
    if (!this.#timeline) {
      this.#timeline = new Timeline((id) => {
        this.#sel = id;
        this.#tab = "events";
        const tabs = this.querySelectorAll(".mcr-tab");
        tabs.forEach((x) => x.setAttribute("aria-selected", "false"));
        tabs[1]?.setAttribute("aria-selected", "true");
        this.#paint();
      });
    }
    this.#timeline.setEvents(this.#events as never);
    this.#body.replaceChildren(this.#timeline.el);
    this.#timeline.start();
  }

  #paintAlarms() {
    const names: Record<string, string> = {};
    for (const e of this.#events) names[e.id] = e.name;
    this.#alarms = new AlarmHistory(names);
    this.#body.replaceChildren(this.#alarms.el);
    this.#alarms.start();
  }

  #paintWall() {
    if (!this.#wall) {
      this.#wall = new Wall(this.#canLive || this.#canManage, (id) => {
        this.#sel = id;
        this.#tab = "events";
        const tabs = this.querySelectorAll(".mcr-tab");
        tabs.forEach((x) => x.setAttribute("aria-selected", "false"));
        tabs[1]?.setAttribute("aria-selected", "true");
        this.#paint();
      }, (events) => this.#watch.ingest(events));
    }
    this.#body.replaceChildren(this.#wall.el);
    this.#wall.start();
  }

  // ---- Events ---------------------------------------------------------------------------------------------------------

  #paintEvents(force: boolean) {
    if (this.#body.firstElementChild?.className !== "mcr-split") {
      this.#railSig = "";
      this.#mainSig = "";
      this.#body.replaceChildren(h("div", { class: "mcr-split" }, h("div", { class: "mcr-rail", id: "mcr-rail" }), h("div", { class: "mcr-main", id: "mcr-main" })));
    }
    this.#paintRail(force);
    this.#paintMain(force);
  }

  #groups() {
    return groupEvents(this.#events as never as RailEvent[], this.#filter, this.#query, Date.now()) as never as { group: string; events: Obj[] }[];
  }

  #paintRail(force: boolean) {
    const rail = this.#body.querySelector("#mcr-rail") as HTMLElement;
    const groups = this.#groups();
    const sig = JSON.stringify([this.#filter, this.#query, this.#sel, groups.map((g) => [g.group, g.events.map((e) => [e.id, e.name, e.state, e.plannedStart, (e.warnings ?? []).length])])]);
    if (!force && sig === this.#railSig) return;
    this.#railSig = sig;
    const chips = h("div", { class: "mcr-chips" });
    for (const [v, label] of [["", t("mcr.filter.all")], ["open", t("mcr.filter.open")], ["live", t("mcr.state.live")], ["testing", t("mcr.state.testing")], ["done", t("mcr.state.done")]] as const) {
      const b = h("button", { class: "mcr-chip", type: "button", "aria-pressed": String(this.#filter === v) }, label);
      b.addEventListener("click", () => {
        this.#filter = v;
        store("mcr.filter", v);
        this.#paintRail(true);
      });
      chips.append(b);
    }
    const add = h("button", { class: "mcr-btn mcr-btn-primary", type: "button" }, t("mcr.event.new"));
    add.addEventListener("click", () => void this.#newEvent());
    add.style.display = this.#canManage ? "" : "none";
    const search = h("input", { type: "search", class: "mcr-search", placeholder: t("mcr.search"), "aria-label": t("mcr.search"), value: this.#query }) as HTMLInputElement;
    search.addEventListener("input", () => {
      this.#query = search.value;
      this.#paintRail(true);
      const again = this.querySelector<HTMLInputElement>(".mcr-search");
      again?.focus();
      again?.setSelectionRange(again.value.length, again.value.length);
    });
    const listEl = h("div", { class: "mcr-rail-list" });
    const now = Date.now();
    for (const g of groups) {
      listEl.append(h("div", { class: "mcr-group" }, t(`mcr.group.${g.group}`)));
      for (const e of g.events) {
      const st = stateColor(e.state);
      const warns = (e.warnings ?? []).length;
      const card = h("button", { class: "mcr-ev", type: "button", style: `--st:${st}`, "aria-current": String(e.id === this.#sel) },
        h("div", { class: "mcr-ev-name" }, e.name),
        h("div", { class: "mcr-ev-sub" }, h("span", { class: "mcr-state", "data-state": e.state }, t(`mcr.state.${e.state}`)), h("span", {}, e.plannedStart ? relTime(e.plannedStart, now, getLang()) : t("mcr.noTime")), warns ? h("span", { class: "mcr-badge", title: t("mcr.warnings") }, String(warns)) : null));
      card.addEventListener("click", () => {
        this.#sel = e.id;
        this.#status = null;
        this.#alarmRows = [];
        void this.#loadEvent().then(() => {
          this.#paintRail(true);
          this.#paintMain(true);
          void this.#pollStatus();
        });
      });
      listEl.append(card);
      }
    }
    if (!groups.length) listEl.append(h("div", { class: "mcr-hint", style: "padding:14px 6px" }, t("mcr.rail.empty")));
    rail.replaceChildren(h("div", { class: "mcr-rail-head" }, add, search, chips), listEl);
  }

  #paintMain(force: boolean) {
    const main = this.#body.querySelector("#mcr-main") as HTMLElement;
    const ev = this.#ev;
    if (!ev) {
      this.#mainSig = "";
      this.#cards.clear();
      const btn = h("button", { class: "mcr-btn mcr-btn-primary", type: "button" }, t("mcr.event.new"));
      btn.addEventListener("click", () => void this.#newEvent());
      main.replaceChildren(h("div", { class: "mcr-empty" }, h("div", {}, h("h3", {}, t("mcr.empty.title")), h("p", {}, t("mcr.empty.text"))), this.#canManage ? btn : null));
      return;
    }
    const sig = JSON.stringify([ev.id, ev.revision, ev.name, ev.state, ev.plannedStart, ev.plannedEnd, ev.houseFormat, ev.warnings, (ev.lines ?? []).map((l: Obj) => [l.id, l.name, l.kind, l.transport, l.houseFormat, l.avsync, l.intercom, l.handover])]);
    if (!force && sig === this.#mainSig) return;
    this.#mainSig = sig;
    this.#cards.clear();
    main.replaceChildren(this.#header(ev), ...this.#warnStrip(ev), this.#grid(ev));
    this.#updateCards();
    this.#tickTimes();
  }

  #header(ev: Obj): HTMLElement {
    const st = stateColor(ev.state);
    const now = Date.now();
    const next = nextStep(ev.state, this.#graph);
    const rank = STATE_INFO[ev.state as keyof typeof STATE_INFO]?.rank ?? -1;
    const steps = h("div", { class: "mcr-steps", style: `--st:${st}` });
    for (const s of STATES) {
      const r = STATE_INFO[s].rank;
      const d = ev.state === "cancelled" ? "future" : r < rank ? "past" : r === rank ? "now" : "future";
      steps.append(h("div", { class: "mcr-step", "data-s": d, style: `--st:${stateColor(s)}` }, t(`mcr.state.${s}`)));
    }
    const actions = h("div", { class: "mcr-actions" });
    if (next && this.#canStep(ev, next)) {
      const labels: Record<string, string> = { testing: t("mcr.act.test"), live: t("mcr.act.live"), teardown: t("mcr.act.teardown"), done: t("mcr.act.done") };
      const b = h("button", { class: `mcr-btn ${next === "live" ? "mcr-btn-live" : "mcr-btn-primary"}`, type: "button" }, labels[next] ?? next);
      b.dataset.step = next;
      b.disabled = this.#busy.has(ev.id);
      b.addEventListener("click", () => void this.#transition(ev, next));
      actions.append(b);
    }
    const others = otherSteps(ev.state, this.#graph).filter((x) => this.#canStep(ev, x));
    for (const to of others.filter((x) => x !== "cancelled")) {
      const b = h("button", { class: "mcr-btn mcr-btn-quiet", type: "button" }, to === "planned" ? t("mcr.act.back") : to);
      b.dataset.step = to;
      b.disabled = this.#busy.has(ev.id);
      b.addEventListener("click", () => void this.#transition(ev, to));
      actions.append(b);
    }
    if (this.#can(ev, "edit") && ["planned", "testing"].includes(ev.state)) {
      const add = h("button", { class: "mcr-btn", type: "button" }, `+ ${t("mcr.line.add")}`);
      add.addEventListener("click", () => void this.#editLine(ev, null));
      actions.append(add);
      if ((ev.lines ?? []).length) {
        const mx = h("button", { class: "mcr-btn", type: "button" }, t("mcr.mx.open"));
        mx.addEventListener("click", () => void this.#matrix(ev));
        actions.append(mx);
      }
    }
    // Kreuzschiene auf Sendung nur zum Ansehen.
    if (ev.state === "live" && (ev.lines ?? []).length) {
      const mx = h("button", { class: "mcr-btn", type: "button" }, t("mcr.mx.open"));
      mx.addEventListener("click", () => void this.#matrix(ev, true));
      actions.append(mx);
    }
    if ((ev.lines ?? []).length > 1) {
      const view = h("button", { class: "mcr-btn mcr-btn-quiet", type: "button", "aria-pressed": String(this.#table) }, t(this.#table ? "mcr.view.cards" : "mcr.view.table"));
      view.addEventListener("click", () => {
        this.#table = !this.#table;
        store("mcr.table", this.#table ? "1" : "");
        this.#paintMain(true);
      });
      actions.append(view);
    }
    const edit = h("button", { class: "mcr-btn", type: "button", disabled: !["planned", "testing", "live"].includes(ev.state) }, t("mcr.event.edit"));
    edit.addEventListener("click", () => void this.#editEvent(ev));
    if (this.#can(ev, "edit")) actions.append(edit);
    const rep = h("button", { class: "mcr-btn mcr-btn-quiet", type: "button" }, t("mcr.rep.button"));
    rep.addEventListener("click", () => void this.#showReport(ev));
    actions.append(rep);
    if (this.#can(ev, "edit") && ["planned", "done", "cancelled"].includes(ev.state)) {
      const del = h("button", { class: "mcr-btn mcr-btn-quiet", type: "button" }, t("mcr.event.delete"));
      del.addEventListener("click", () => void this.#deleteEvent(ev));
      actions.append(del);
    }
    // „Event absagen“ steht bewusst abseits in einem Menü: es ist endgültig.
    if (others.includes("cancelled") || this.#canManage) {
      const more = h("button", { class: "mcr-btn mcr-btn-quiet mcr-more", type: "button", title: t("mcr.act.more"), "aria-label": t("mcr.act.more") }, "⋯");
      more.dataset.step = "cancelled";
      more.disabled = this.#busy.has(ev.id);
      more.addEventListener("click", () => this.#popup(more, [
        ...(this.#canManage ? [{ label: t("mcr.event.duplicate"), run: () => void this.#duplicate(ev) }, { label: t("mcr.event.asTemplate"), run: () => void this.#asTemplate(ev) }] : []),
        ...(others.includes("cancelled") ? [{ label: t("mcr.act.cancel"), danger: true, run: () => void this.#transition(ev, "cancelled") }] : []),
      ]));
      actions.append(more);
    }
    const when = ev.plannedStart ? new Date(ev.plannedStart).toLocaleString(dateLocale(), { dateStyle: "medium", timeStyle: "short" }) : t("mcr.noTime");
    const house = this.#houseSummary(ev);
    const meta = h("div", { class: "mcr-meta" }, h("span", { class: "mcr-state", "data-state": ev.state }, t(`mcr.state.${ev.state}`)), h("span", {}, when, ev.plannedStart ? " · " : "", ev.plannedStart ? h("span", { "data-rel": ev.plannedStart }, relTime(ev.plannedStart, now, getLang())) : null), ev.plannedEnd ? h("span", { class: "mcr-ends", "data-end": ev.plannedEnd, "data-on": ev.state === "live" ? "1" : "0" }) : null, h("span", {}, `${t("mcr.house")}: ${house}`), ev.owner ? h("span", {}, `${t("mcr.owner")}: ${ev.owner}`) : null);
    // Startzustand: fester Platz, damit beim Erscheinen nichts verrutscht.
    const start = h("div", { class: "mcr-start", role: "status" });
    return h("div", { class: "mcr-head" }, h("div", {}, h("h1", { class: "mcr-title", title: ev.name }, ev.name), meta), actions, steps, start);
  }

  /** Zeittexte im Sekundentakt nachführen, ohne die Ansicht neu zu bauen. */
  #tickTimes() {
    const now = Date.now();
    const lang = getLang();
    this.querySelectorAll<HTMLElement>("[data-rel]").forEach((el) => (el.textContent = relTime(el.dataset.rel, now, lang)));
    this.querySelectorAll<HTMLElement>(".mcr-ends").forEach((el) => {
      const end = el.dataset.end!;
      const i = endInfo(end, now);
      const at = new Date(end).toLocaleTimeString(dateLocale(), { hour: "2-digit", minute: "2-digit" });
      const running = el.dataset.on === "1" && i;
      const dur = i ? (i.minutes >= 60 ? `${Math.floor(i.minutes / 60)} h ${String(i.minutes % 60).padStart(2, "0")} min` : `${i.minutes} min`) : "";
      el.textContent = [t("mcr.when.ends", { time: at }), running ? t(i.over ? "mcr.when.over" : "mcr.when.left", { time: dur }) : ""].filter(Boolean).join(" · ");
      el.dataset.over = running && i.over ? "1" : "0";
    });
    this.querySelectorAll<HTMLElement>(".mcr-card-alarm[data-sev='error'], .mcr-card-alarm[data-sev='warning']").forEach((el) => (el.textContent = `${el.dataset.label} · ${elapsed(el.dataset.since, now)}`));
    this.querySelectorAll<HTMLElement>(".mcr-rec[data-since]").forEach((el) => (el.textContent = t("mcr.rec.running", { time: elapsed(el.dataset.since, now) })));
  }

  /** Kopfzeile: Startet der Workflow noch oder ist er gescheitert? */
  #updateStart(ev: Obj) {
    const el = this.querySelector<HTMLElement>(".mcr-start");
    if (!el) return;
    const st = this.#status?.eventId === ev.id ? this.#status : null;
    const running = ev.state === "testing" || ev.state === "live";
    const failed = running && st?.workflowStatus === "failed";
    const starting = running && st?.workflowStatus === "starting";
    const text = failed ? t("mcr.start.failed", { error: st?.workflowError ?? "–" }) : starting ? t("mcr.start.starting", { n: startedLines(ev.lines ?? [], st), total: (ev.lines ?? []).length }) : "";
    if (el.dataset.text === text) return;
    el.dataset.text = text;
    el.dataset.bad = failed ? "1" : "0";
    el.replaceChildren(text);
    if (failed && this.#can(ev, "test")) {
      const b = h("button", { type: "button", class: "mcr-btn mcr-btn-sm" }, t("mcr.start.retry"));
      b.addEventListener("click", async () => {
        const r = await api("POST", `/events/${ev.id}/restart`);
        if (!r.ok) fail(errText(r.data));
        void this.#pollStatus();
      });
      el.append(" ", b);
    }
  }

  /** Lagebild für die Nachfrage vor „Auf Sendung“. */
  async #readyText(ev: Obj): Promise<string> {
    const [status, alarms, cfg] = await Promise.all([
      api("GET", `/events/${ev.id}/status`),
      api<{ alarms?: unknown[] }>("GET", `/events/${ev.id}/alarms?open=1`),
      this.#profiles(),
    ]);
    const found = readiness((ev.lines ?? []) as never, status.ok ? status.data : null, alarms.ok ? (alarms.data.alarms ?? []).length : 0, cfg?.map((p) => p.id) ?? null);
    const lines = [...found.map((f) => `• ${t(f.key, f.params)}`), ...eventMessages(ev).map((m) => `• ${msgText(m)}`)];
    return lines.length ? `${t("mcr.ready.head")}\n${lines.join("\n")}` : `✓ ${t("mcr.ready.ok")}`;
  }

  /** Profile des Ingest; null, wenn sie nicht lesbar sind (z. B. ohne Ingest-Modul). */
  async #profiles(): Promise<{ id: string; label: string }[] | null> {
    try {
      const r = await apiFetch("/api/v1/ingest/config");
      if (!r.ok) return null;
      const c = (await r.json()) as { profiles?: Record<string, { label?: string }> };
      return Object.entries(c.profiles ?? {}).map(([id, p]) => ({ id, label: p.label || id })).sort((a, b) => a.label.localeCompare(b.label));
    } catch {
      return null;
    }
  }

  /** Abschlussbericht ansehen und als druckbare Datei speichern. */
  async #showReport(ev: Obj) {
    const r = await api<Report>("GET", `/events/${ev.id}/report`);
    if (!r.ok) return fail(t("mcr.err.generic"));
    const body = reportHtml(r.data, t, dateLocale());
    const box = h("div", { class: "mcr-report" });
    box.innerHTML = body; // alle Werte sind in reportHtml maskiert
    await modal(t("mcr.rep.button"), box, {
      save: t("mcr.rep.save"), wide: true,
      onSave: () => {
        const a = h("a", { href: URL.createObjectURL(new Blob([reportFile(body, r.data.name, getLang())], { type: "text/html" })), download: `${r.data.name.replace(/[^\p{L}\p{N}_-]+/gu, "_")}-${t("mcr.rep.file")}.html` }) as HTMLAnchorElement;
        a.click();
        URL.revokeObjectURL(a.href);
        return true;
      },
    });
  }

  /** Hausformat des Events: Vorgabe, vom Event überstimmt (Leitungen mit eigenem Format zählen hier nicht). */
  #houseSummary(ev: Obj): string {
    const g = (this.#global ?? {}) as Obj;
    const e = (ev.houseFormat ?? {}) as Obj;
    const video = e.video ?? g.video;
    const audio = e.audio ?? g.audio;
    const v = video ? fmtVideo({ height: video.height, rate: video.rate, scan: video.scan }, decimalSep()) : t("mcr.house.none");
    const a = audio ? `${audio.channels} ch` : "";
    return [v, a].filter(Boolean).join(" · ");
  }

  #warnStrip(ev: Obj): HTMLElement[] {
    const w = eventMessages(ev).map((m) => msgText(m));
    if (!w.length) return [];
    return [h("div", { class: "mcr-warns" }, ...w.map((x) => note(x, "warn")))];
  }

  #grid(ev: Obj): HTMLElement {
    const grid = h("div", { class: "mcr-grid", "data-view": this.#table ? "table" : "cards" });
    for (const l of ev.lines ?? []) grid.append(this.#card(ev, l));
    if (!(ev.lines ?? []).length && !["planned", "testing"].includes(ev.state)) grid.append(note(t("mcr.lines.none")));
    return grid;
  }

  #card(ev: Obj, l: Obj): HTMLElement {
    const root = h("article", { class: "mcr-card", "data-mode": "waiting", "aria-label": l.name });
    const lamp = h("span", { class: "mcr-lamp" });
    const kebab = h("button", { class: "mcr-kebab", type: "button", title: t("mcr.line.menu"), "aria-label": t("mcr.line.menu") }, "⋯");
    kebab.disabled = !["planned", "testing", "live"].includes(ev.state);
    if (!this.#can(ev, "edit")) kebab.style.display = "none";
    kebab.addEventListener("click", () => void this.#lineMenu(ev, l, kebab));
    const hand = (l.handover ?? {}) as Obj;
    const handText = [hand.point, hand.partner, hand.contact].filter(Boolean).join(" · ");
    const sender = h("span", { class: "mcr-hint mcr-sender" });
    const handover = ev.direction === "distribution" ? h("div", { class: "mcr-handover", title: hand.note ?? "" }, h("span", { class: "mcr-hint" }, `${t("mcr.ho.title")}: ${handText || t("mcr.ho.unnamed")}`), sender) : null;
    const head = h("div", { class: "mcr-card-head" }, lamp, h("div", { class: "mcr-card-name", title: l.name }, l.name), h("span", { class: "mcr-kind" }, t(`mcr.kind.${l.kind}`)), kebab);

    const inFmt = h("b", {}, "–");
    const inSub = h("small", {}, t("mcr.in"));
    const houseFmt = h("b", {}, "–");
    const wire = h("div", { class: "mcr-wire" });
    const path = h("div", { class: "mcr-path" }, h("div", { class: "mcr-node" }, inSub, inFmt), wire, h("div", { class: "mcr-node" }, h("small", {}, t("mcr.houseNode")), houseFmt));

    const val = h("div", { class: "mcr-av-val", "data-l": "none" }, "–");
    const lbl = h("div", { class: "mcr-av-lbl" }, t("mcr.av.none"));
    const needle = h("div", { class: "mcr-needle", "data-on": "0" });
    const gauge = h("div", { class: "mcr-gauge", role: "img", "aria-label": t("mcr.av.gauge") }, needle);
    const conf = h("span", { class: "mcr-av-lbl" }, "");
    const measure = h("button", { class: "mcr-btn mcr-btn-sm", type: "button", title: t("mcr.av.measureHint") }, t("mcr.av.measure"));
    measure.addEventListener("click", () => void this.#measure(ev, l));
    const adopt = h("button", { class: "mcr-btn mcr-btn-sm", type: "button", title: t("mcr.av.adoptHint") }, t("mcr.av.adopt"));
    adopt.addEventListener("click", () => void this.#adopt(ev, l));
    const mode = String((l.avsync as Obj | undefined)?.mode ?? "once");
    const modeSeg = segmented([{ value: "off", label: t("mcr.av.off") }, { value: "once", label: t("mcr.av.once"), title: t("mcr.av.onceHint") }, { value: "manual", label: t("mcr.av.manual") }], mode, (v) => void this.#setMode(ev, l, v));
    if (!this.#can(ev, "test")) modeSeg.querySelectorAll("button").forEach((b) => (b.disabled = true));
    const av = h("div", { class: "mcr-av" }, h("div", { class: "mcr-av-top" }, val, lbl, conf, measure, adopt, modeSeg), gauge);

    const stats = h("div", { class: "mcr-stats" });
    const ret = h("span", { class: "mcr-ret" });
    const rec = h("span", { class: "mcr-rec", "data-s": "off" });
    const alarm = h("div", { class: "mcr-card-alarm" });
    const err = h("span", { class: "mcr-hint", style: "overflow:hidden;text-overflow:ellipsis;white-space:nowrap;min-width:0;flex:1" });
    const foot = h("div", { class: "mcr-foot" }, rec, ret, err);
    if (handover) root.dataset.dist = "1";
    root.append(head, ...(handover ? [handover] : []), alarm, path, stats, av, foot);
    this.#cards.set(l.id, { root, lamp, inFmt, inSub, houseFmt, wire, val, lbl, needle, conf, measure, adopt, stats, ret, rec, alarm, err, sender, modeSeg, sig: "" });
    return root;
  }

  /** Werte der Karten aus Status und Event aktualisieren (nur Text/Klassen, keine neuen Elemente außer der Stufenleiste). */
  #updateCards() {
    const ev = this.#ev;
    if (!ev) return;
    const st = new Map<string, Obj>();
    for (const s of this.#status?.lines ?? []) st.set(s.lineId, s);
    const running = ev.state === "testing" || ev.state === "live";
    this.#updateStart(ev);
    for (const l of ev.lines ?? []) {
      const c = this.#cards.get(l.id);
      if (!c) continue;
      const s = (running ? st.get(l.id) : undefined) ?? {}; // nach dem Stoppen gilt der letzte Stand nicht mehr
      const norm: Obj | undefined = s.normalizer;
      const inp: Obj | undefined = s.input;
      const mode = running ? lineMode(norm) : "waiting";
      c.root.dataset.mode = mode;
      c.lamp.style.setProperty("--c", MODE_COLOR[mode]);
      // Format: Eingang → Haus
      let inV: Obj | undefined;
      try {
        inV = norm?.["normalize.inputFormat"] ? JSON.parse(String(norm["normalize.inputFormat"])).video : undefined;
      } catch { /* leer */ }
      const eff = ev.effectiveHouse?.[l.id];
      c.inFmt.textContent = inV ? fmtVideo({ height: inV.height, rate: inV.rate, scan: inV.interlace_mode ?? inV.scan }, decimalSep()) : running ? "–" : this.#transportSummary(l);
      c.inSub.textContent = running ? t("mcr.in") : t("mcr.source");
      c.houseFmt.textContent = eff?.video ? fmtVideo({ height: eff.video.height, rate: eff.video.rate, scan: eff.video.scan }, decimalSep()) : t("mcr.house.none");
      // Verbindung: Stufen oder „durchgereicht“
      const stages = parseStages(norm?.["normalize.stages"]);
      const names = [...stages.video, ...stages.audio.map((x) => `${x}`)];
      const wsig = `${mode}|${running}|${names.join(",")}`;
      if (c.sig !== wsig) {
        c.sig = wsig;
        c.wire.style.setProperty("--wc", MODE_COLOR[mode]);
        c.wire.replaceChildren(...(mode === "convert" && names.length ? names.map((n) => h("span", { class: "mcr-stage" }, t(`mcr.stage.${n}`))) : [h("span", { class: "mcr-pass", "data-k": mode }, t(running ? `mcr.pass.${mode}` : "mcr.pass.idle"))]));
      }
      // A/V
      const measured = typeof norm?.["avsync.measuredMs"] === "number" ? (norm["avsync.measuredMs"] as number) : null;
      const appliedMs = typeof norm?.["avsync.appliedMs"] === "number" ? (norm["avsync.appliedMs"] as number) : 0;
      const shown = measured ?? ((l.avsync as Obj | undefined)?.heldMs ?? null);
      const light = avLight(shown);
      c.val.textContent = fmtMs(shown);
      c.val.dataset.l = light;
      const running2 = norm?.["avsync.running"] === "running";
      c.lbl.textContent = running2 ? t("mcr.av.running") : measured === null ? (shown === null ? t("mcr.av.none") : t("mcr.av.held")) : shown! > 0 ? t("mcr.av.early") : shown! < 0 ? t("mcr.av.late") : t("mcr.av.exact");
      c.needle.dataset.on = shown === null ? "0" : "1";
      if (shown !== null) c.needle.style.left = `${scalePct(shown)}%`;
      c.conf.textContent = measured !== null ? `${t("mcr.av.confidence")} ${fmtConfidence(norm?.["avsync.confidence"] as number)}` : appliedMs !== 0 ? t("mcr.av.applied", { ms: fmtMs(appliedMs) }) : "";
      c.measure.disabled = !this.#can(this.#ev, "test") || !running || running2 || mode === "waiting";
      c.adopt.disabled = !this.#can(this.#ev, "test") || !running || measured === null;
      // Statistik des Eingangs
      c.stats.replaceChildren(...this.#statNodes(l, inp));
      // Rückweg
      const rc = (l.intercom as Obj | undefined)?.return;
      c.ret.replaceChildren(...(rc ? [h("i", { style: `--c:${eventMessages(ev).some((m) => m.params?.line === l.name) ? "var(--omp-cue)" : "var(--omp-preset)"}` }), `${t("mcr.ret.label")}: ${t(`mcr.ret.${rc.mode ?? "mix"}`)}`] : []));
      const ri = (this.#status?.eventId === ev.id ? this.#status?.recording?.[l.id] : undefined) as RecInfo | undefined;
      const rs = recState(!!(l.record as Obj | undefined)?.house, running ? ri : undefined);
      c.rec.dataset.s = rs;
      c.rec.title = ri?.error ?? "";
      if (rs === "running" && ri?.since) c.rec.dataset.since = ri.since;
      else delete c.rec.dataset.since;
      c.rec.textContent = t(`mcr.rec.${rs}`, { time: elapsed(ri?.since, Date.now()) });
      const sn = s.sender as Obj | undefined;
      const snState = String(sn?.params?.["contrib.state"] ?? "");
      c.sender.textContent = !hasSender(l) ? "" : !sn ? `${t("mcr.ho.sender")}: ${l.handover.sender}` : `${l.handover.sender}: ${!sn.found || !sn.online ? t("mcr.ho.down") : snState && snState !== "playing" ? t("mcr.ho.notSending", { state: snState }) : t("mcr.ho.sending")}`;
      const open = this.#alarmRows.filter((a) => a.lineId === l.id);
      c.alarm.dataset.sev = open.length ? (open.some((a) => a.severity === "error") ? "error" : "warning") : "";
      c.alarm.dataset.since = open[0]?.startedAt ?? "";
      c.alarm.dataset.label = open.length ? `${checkLabel(open[0].kind, t)}${open.length > 1 ? ` · ${t("mcr.line.more", { n: open.length - 1 })}` : ""}` : "";
      c.alarm.textContent = open.length ? `${c.alarm.dataset.label} · ${elapsed(open[0].startedAt, Date.now())}` : running && c.root.dataset.mode !== "error" ? t("mcr.line.noAlarm") : "";
      const msg = String(norm?.["normalize.lastError"] ?? inp?.["contrib.lastError"] ?? s.error ?? "");
      c.err.textContent = msg;
      c.err.title = msg;
    }
  }

  #transportSummary(l: Obj): string {
    const tr = (l.transport ?? {}) as Obj;
    // Vorhandene Quelle(n): Name des gewählten Nodes statt der Art; Bild, Ton und Daten dürfen aus verschiedenen Nodes kommen.
    const ex = tr.existing as Obj | undefined;
    if (ex) {
      const v = String(ex.videoNodeLabel ?? ex.nodeLabel ?? ""), a = String(ex.audioNodeLabel ?? ex.nodeLabel ?? ""), d = String(ex.dataNodeLabel ?? "");
      const names = [...new Set([v, a, d].filter(Boolean))];
      if (names.length === 1) return names[0];
      if (names.length > 1) return [v && `${t("mcr.mx.video")} ${v}`, a && `${t("mcr.mx.audio")} ${a}`, d && `${t("mcr.mx.data")} ${d}`].filter(Boolean).join(" · ");
    }
    return String(tr.uri ?? tr.url ?? (tr.videoPort ? `UDP ${tr.videoPort}` : t(`mcr.kind.${l.kind}`)));
  }

  #statNodes(l: Obj, inp?: Obj): (Node | string)[] {
    const n = (k: string): number | null => (typeof inp?.[k] === "number" ? (inp[k] as number) : null);
    const br = n("contrib.bitrateKbps");
    if (br === null && !inp) return [t("mcr.stats.none")];
    const loss = n("contrib.lossPermille");
    const rtt = n("contrib.rttMs");
    const out: (Node | string)[] = [];
    if (br !== null) out.push(h("span", {}, t("mcr.stats.bitrate") + " ", h("b", {}, `${Math.round(br)} kbit/s`)));
    if (loss !== null) out.push(h("span", {}, t("mcr.stats.loss") + " ", h("b", {}, `${(loss / 10).toFixed(1)} %`)));
    if (rtt !== null) out.push(h("span", {}, "RTT ", h("b", {}, `${rtt.toFixed(0)} ms`)));
    if (!out.length) out.push(`${t("mcr.input")}: ${String(inp?.["state"] ?? inp?.["contrib.state"] ?? "–")}`);
    return out;
  }

  // ---- Aktionen -------------------------------------------------------------------------------------------------------

  /** Ein Zustandswechsel je Event zur Zeit: die Knöpfe sind gesperrt, bis die Antwort da ist. */
  async #transition(ev: Obj, to: string) {
    if (this.#busy.has(ev.id)) return;
    this.#busy.add(ev.id);
    this.#lockActions(true);
    try {
      await this.#runTransition(ev, to);
    } finally {
      this.#busy.delete(ev.id);
      this.#lockActions(false);
    }
  }

  #lockActions(on: boolean) {
    this.#body.querySelectorAll<HTMLButtonElement>(".mcr-actions button[data-step]").forEach((b) => (b.disabled = on));
  }

  async #runTransition(ev: Obj, to: string) {
    if (ev.state === "planned" && to === "testing") {
      // Vorprüfung: tragen die Hosts alle Rollen des Events? Nur Warnung, der Bediener entscheidet.
      const c = await api<Obj>("GET", `/events/${ev.id}/precheck`);
      if (c.ok && c.data.ok === false) {
        const lines = eventMessages(c.data).filter((m) => m.key !== "cap.hintProfile").map((m) => msgText(m));
        const text = `${t("mcr.cap.warn", { need: Number(c.data.needCores).toFixed(1), free: Number(c.data.freeCores).toFixed(1) })}\n\n${lines.join("\n")}`;
        if (!(await confirmDialog(text, { confirmLabel: t("mcr.cap.startAnyway") }))) return;
      }
    }
    if (needsConfirm(ev.state, to)) {
      const text = t(`mcr.confirm.${to}`, { name: ev.name }) + (to === "live" ? `\n\n${await this.#readyText(ev)}` : "");
      const ok = await confirmDialog(text, to === "cancelled" ? { confirmLabel: t("mcr.act.cancel"), cancelLabel: t("mcr.act.keep") } : to === "live" ? { confirmLabel: t("mcr.act.live"), cancelLabel: t("mcr.act.keep") } : { confirmLabel: t("mcr.confirmBtn") });
      if (!ok) return;
    }
    const r = await api("POST", `/events/${ev.id}/transition`, { to, confirm: true });
    if (!r.ok) {
      fail(errText(r.data));
      return;
    }
    await this.#pollList();
    this.#paintEvents(true);
    void this.#pollStatus();
  }

  async #deleteEvent(ev: Obj) {
    if (!(await confirmDialog(t("mcr.confirm.delete", { name: ev.name }), { confirmLabel: t("mcr.event.delete") }))) return;
    const r = await api("DELETE", `/events/${ev.id}`);
    if (!r.ok) return fail(errText(r.data));
    this.#sel = "";
    this.#ev = null;
    await this.#loadEvents();
    this.#paintEvents(true);
  }

  async #newEvent(templateId = "") {
    const name = input("", { placeholder: t("mcr.event.namePlaceholder") });
    const tpl = h("select", {}) as HTMLSelectElement;
    tpl.append(h("option", { value: "" }, t("mcr.event.noTemplate")), ...this.#templates.map((x) => h("option", { value: x.id }, `${x.name} (${(x.lines ?? []).length})`)));
    tpl.value = templateId;
    const start = dateTime(toLocalValue(nextFullHour()));
    const dir = h("select", {}) as HTMLSelectElement;
    dir.append(h("option", { value: "incoming" }, t("mcr.dir.incoming")), h("option", { value: "distribution" }, t("mcr.dir.distribution")));
    // Kostenstelle: Zuordnen darf nur die Administration (Abrechnung); ohne Modul bleibt das Feld weg.
    const ccs: Obj[] = this.#isAdmin ? await apiFetch("/api/v1/billing/cost-centers").then(async (r) => (r.ok ? (((await r.json()) as Obj).costCenters ?? []).filter((c: Obj) => c.active) : [])).catch(() => []) : [];
    const cc = h("select", {}) as HTMLSelectElement;
    cc.append(h("option", { value: "" }, t("mcr.cc.none")), ...ccs.map((c) => h("option", { value: c.id }, `${c.number} · ${c.name}`)));
    // Ein Sendeweg läuft dauerhaft: kein Beginn vorbelegen.
    dir.addEventListener("change", () => (start.value = dir.value === "distribution" ? "" : toLocalValue(nextFullHour())));
    const end = dateTime("");
    const startQuick = quickTimes(start, [
      { label: t("mcr.time.now"), at: () => new Date() },
      { label: t("mcr.time.nextHour"), at: () => nextFullHour() },
      { label: t("mcr.time.today20"), at: () => { const d = new Date(); d.setHours(20, 0, 0, 0); return d; } },
      { label: t("mcr.time.tomorrow"), at: () => { const d = new Date(); d.setDate(d.getDate() + 1); d.setHours(12, 0, 0, 0); return d; } },
    ]);
    const endQuick = quickTimes(end, [1, 2, 3].map((hh) => ({ label: t("mcr.time.afterStart", { h: hh }), at: () => new Date((Date.parse(start.value) || Date.now()) + hh * 3600000) })));
    const body = h("div", { class: "mcr-form" }, field(t("mcr.f.name"), name), field(t("mcr.dir.label"), dir, t("mcr.dir.hint")), field(t("mcr.event.template"), tpl, t("mcr.event.templateHint")), ...(ccs.length ? [field(t("mcr.cc.label"), cc)] : []),
      h("div", { class: "mcr-form-grid" }, h("div", {}, field(t("mcr.event.start"), start), startQuick), h("div", {}, field(t("mcr.event.end"), end, t("mcr.event.endHint")), endQuick)));
    const made = await modal<Obj>(t("mcr.event.new"), body, {
      save: t("mcr.event.create"),
      onSave: async () => {
        if (!name.value.trim()) throw new Error(t("mcr.err.line.name"));
        const r = await api("POST", "/events", { name: name.value.trim(), direction: dir.value, templateId: tpl.value, plannedStart: start.value ? new Date(start.value).toISOString() : undefined, plannedEnd: end.value ? new Date(end.value).toISOString() : undefined });
        if (!r.ok) throw new Error(errText(r.data));
        if (cc.value) {
          const a = await apiFetch("/api/v1/billing/assignments", { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ type: "event", id: (r.data as Obj).id, costCenterId: cc.value }) });
          if (!a.ok) fail(t("mcr.cc.failed"));
        }
        return r.data;
      },
    });
    if (!made) return;
    this.#sel = made.id;
    await this.#loadEvents();
    await this.#loadEvent();
    this.#paintEvents(true);
  }

  async #editEvent(shown: Obj) {
    const ev = await this.#fresh(shown);
    if (!ev) return;
    const name = input(ev.name);
    const toLocal = (iso?: string) => (iso ? new Date(new Date(iso).getTime() - new Date().getTimezoneOffset() * 60000).toISOString().slice(0, 16) : "");
    const start = dateTime(toLocal(ev.plannedStart));
    const end = dateTime(toLocal(ev.plannedEnd));
    const own = h("input", { type: "checkbox" }) as HTMLInputElement;
    own.checked = !!ev.houseFormat && Object.keys(ev.houseFormat).length > 0;
    const hf = houseFields(ev.houseFormat);
    const hbox = h("div", {}, hf.el);
    hbox.style.display = own.checked ? "" : "none";
    own.addEventListener("change", () => (hbox.style.display = own.checked ? "" : "none"));
    const chain = chainEditor(ev.chain as Stage[] | null | undefined, this.#stageTypes, { canInherit: true, inheritHint: t("mcr.chain.eventHint") });
    const mayMembers = ev.access ? !!(ev.access as Obj).members : this.#canManage;
    const members = membersEditor((ev.members ?? []) as Member[]);
    const mon = monitorEditor(ev.monitoring as MonCfg | null | undefined, { withReactions: true, lines: (ev.lines ?? []).map((l: Obj) => ({ id: l.id, name: l.name })) });
    const ic = intercomLinksEditor(ev.intercomLinks as LinkSet | undefined, (ev.lines ?? []) as Obj[] as { id?: string; name: string }[]);
    const evSlots = eventSlotsEditor(ev.slots as EventSlots | undefined);
    const body = h("div", { class: "mcr-form" }, field(t("mcr.f.name"), name), h("div", { class: "mcr-form-grid" }, field(t("mcr.event.start"), start), field(t("mcr.event.end"), end)),
      h("div", { class: "mcr-fieldset" }, h("h3", {}, t("mcr.chain.title")), chain.el),
      h("div", { class: "mcr-fieldset" }, h("h3", {}, t("mcr.evslots.title")), evSlots.el),
      h("div", { class: "mcr-fieldset" }, h("h3", {}, t("mcr.mon.title")), mon.el),
      h("div", { class: "mcr-fieldset" }, h("h3", {}, t("mcr.ic.title")), ic.el),
      ...(mayMembers ? [h("div", { class: "mcr-fieldset" }, h("h3", {}, t("mcr.members.title")), members.el)] : []),
      h("div", { class: "mcr-fieldset" }, h("label", { class: "mcr-sw" }, own, t("mcr.event.ownHouse")), note(t("mcr.event.houseHint")), hbox));
    const out = await modal<Obj>(t("mcr.event.edit"), body, {
      wide: true,
      onSave: async () => {
        const upd: Obj = { revision: ev.revision, name: name.value.trim(), plannedStart: start.value ? new Date(start.value).toISOString() : undefined, plannedEnd: end.value ? new Date(end.value).toISOString() : undefined, owner: ev.owner, ownerGroup: ev.ownerGroup, houseFormat: null, chain: chain.read(), monitoring: mon.read(), intercomLinks: ic.read(), slots: evSlots.read() };
        if (own.checked) {
          const hd = hf.read();
          const bad = validateHouse(hd);
          if (bad.length) throw new Error(bad.map((k) => t(`mcr.err.house.${k}`)).join("\n"));
          upd.houseFormat = hd;
        }
        const r = await api("PUT", `/events/${ev.id}`, upd);
        if (!r.ok) throw new Error(errText(r.data));
        if (mayMembers) {
          const mr = await api("PUT", `/events/${ev.id}/members`, { members: members.read() });
          if (!mr.ok) throw new Error(errText(mr.data));
        }
        return r.data;
      },
    });
    if (out?.notApplied) fail(t("mcr.err.notApplied", { error: out.notApplied }));
    if (out) await this.#reload();
  }

  async #reload() {
    await this.#loadEvents();
    await this.#loadEvent();
    this.#paintEvents(true);
  }

  /** Vor jeder Bearbeitung den aktuellen Stand holen: die Knöpfe halten das Objekt vom letzten Zeichnen. */
  async #fresh(ev: Obj): Promise<Obj | null> {
    const r = await api<Obj>("GET", `/events/${ev.id}`);
    if (!r.ok) {
      fail(errText(r.data));
      return null;
    }
    return r.data;
  }

  /** Speichert Leitungen; die Revision des geöffneten Stands verhindert das Überschreiben fremder Änderungen. */
  #putLines(ev: Obj, lines: Obj[]) {
    return api("PUT", `/events/${ev.id}`, { revision: ev.revision, name: ev.name, plannedStart: ev.plannedStart, plannedEnd: ev.plannedEnd, owner: ev.owner, ownerGroup: ev.ownerGroup, houseFormat: ev.houseFormat ?? null, chain: ev.chain ?? null, monitoring: ev.monitoring ?? null, lines });
  }

  async #editLine(shown: Obj, sl: Obj | null) {
    const ev = await this.#fresh(shown);
    if (!ev) return;
    const l = sl ? (ev.lines ?? []).find((x: Obj) => x.id === sl.id) : null;
    if (sl && !l) return void this.#reload();
    const others = (ev.lines ?? []).filter((x: Obj) => !l || x.id !== l.id).map((x: Obj) => ({ id: x.id, name: x.name }));
    const running = ev.state === "testing" || ev.state === "live";
    const house = ((l && ev.effectiveHouse?.[l.id]) || ev.houseFormat || this.#global || {}) as Obj;
    const rate = Number(house.video?.rate?.numerator ?? 25) / Number(house.video?.rate?.denominator ?? 1);
    const out = await openLineForm(l as LineDraft | null, others, {
      house: { channels: Number(house.audio?.channels ?? (this.#global as Obj | null)?.audio?.channels ?? 2), frameMs: 1000 / (rate || 25) },
      structureLocked: ev.state === "live",
      stageTypes: this.#stageTypes,
      distribution: ev.direction === "distribution",
      submit: async (draft) => {
        if (running && l && restartsInput(l, draft) && !(await confirmDialog(t("mcr.confirm.restartInput", { name: l.name }), { confirmLabel: t("mcr.confirm.restartBtn") }))) return false;
        const lines: Obj[] = (ev.lines ?? []).map((x: Obj) => (l && x.id === l.id ? { ...x, ...draft } : x));
        if (!l) lines.push(draft as Obj);
        const r = await this.#putLines(ev, lines);
        if (!r.ok) throw new Error(errText(r.data));
        if (r.data.notApplied) fail(t("mcr.err.notApplied", { error: r.data.notApplied }));
        return true;
      },
    });
    if (out) await this.#reload();
  }

  async #duplicate(ev: Obj) {
    const name = await promptDialog(t("mcr.event.duplicate"), { initial: t("mcr.event.copyName", { name: ev.name }), okLabel: t("mcr.event.create") });
    if (!name?.trim()) return;
    const r = await api("POST", `/events/${ev.id}/duplicate`, { name: name.trim() });
    if (!r.ok) return fail(errText(r.data));
    this.#sel = r.data.id;
    this.#status = null;
    await this.#reload();
  }

  async #asTemplate(ev: Obj) {
    const name = await promptDialog(t("mcr.event.asTemplate"), { initial: ev.name, okLabel: t("mcr.save") });
    if (!name?.trim()) return;
    const r = await api("POST", `/events/${ev.id}/template`, { name: name.trim() });
    if (!r.ok) return fail(errText(r.data));
    await this.#loadTemplates();
    info(t("mcr.tpl.saved", { name: name.trim() }));
  }

  async #matrix(shown: Obj, readonly = false) {
    const ev = await this.#fresh(shown);
    if (!ev) return;
    const out = await openMatrix((ev.lines ?? []) as Obj[] as any[], readonly);
    if (!out || readonly) return;
    const r = await this.#putLines(ev, out as Obj[]);
    if (!r.ok) fail(errText(r.data));
    await this.#reload();
  }

  async #lineMenu(ev: Obj, l: Obj, anchor: HTMLElement) {
    this.#popup(anchor, [
      { label: t("mcr.line.edit"), run: () => void this.#editLine(ev, l) },
      ...(ev.state !== "live" ? [{ label: t("mcr.line.duplicate"), run: () => void this.#duplicateLine(ev, l) }] : []),
      ...(ev.state !== "live" ? [{ label: t("mcr.line.remove"), danger: true, run: () => void this.#removeLine(ev, l) }] : []),
    ]);
  }

  /** Kleines Menü an einem Knopf; schließt bei Klick daneben oder Escape und gibt den Fokus zurück. */
  #popup(anchor: HTMLElement, items: { label: string; run: () => void; danger?: boolean }[]) {
    document.querySelectorAll(".mcr-menu").forEach((m) => m.remove());
    const r = anchor.getBoundingClientRect();
    const menu = h("div", { class: "mcr-menu", role: "menu", style: `position:fixed;z-index:2400;top:${r.bottom + 4}px;left:${Math.max(8, r.right - 180)}px;width:180px;background:var(--omp-surface-raised);border:1px solid var(--omp-border);border-radius:0;padding:4px` });
    const close = (focus = false) => {
      menu.remove();
      document.removeEventListener("mousedown", off, true);
      if (focus) anchor.focus();
    };
    const off = (e: MouseEvent) => {
      if (!menu.contains(e.target as Node)) close();
    };
    for (const it of items) {
      const b = h("button", { type: "button", role: "menuitem", class: "mcr-menuitem", "data-danger": it.danger ? "1" : "0" }, it.label);
      b.addEventListener("click", () => {
        close();
        it.run();
      });
      menu.append(b);
    }
    menu.addEventListener("keydown", (e) => {
      const all = [...menu.querySelectorAll("button")];
      const i = all.indexOf(document.activeElement as HTMLButtonElement);
      if (e.key === "Escape") close(true);
      else if (e.key === "ArrowDown" || e.key === "ArrowUp") all[(i + (e.key === "ArrowDown" ? 1 : all.length - 1)) % all.length]?.focus();
      else return;
      e.preventDefault();
      e.stopPropagation();
    });
    document.body.append(menu);
    menu.querySelector("button")?.focus();
    setTimeout(() => document.addEventListener("mousedown", off, true), 0);
  }

  async #duplicateLine(shown: Obj, sl: Obj) {
    const ev = await this.#fresh(shown);
    const l = (ev?.lines ?? []).find((x: Obj) => x.id === sl.id);
    if (!ev || !l) return;
    const names = new Set((ev.lines ?? []).map((x: Obj) => x.name));
    let name = t("mcr.line.copyName", { name: l.name });
    while (names.has(name)) name = t("mcr.line.copyName", { name });
    const { id: _id, ...copy } = l;
    const r = await this.#putLines(ev, [...ev.lines, { ...copy, name }]);
    if (!r.ok) fail(errText(r.data));
    await this.#reload();
  }

  async #removeLine(shown: Obj, l: Obj) {
    const ev = await this.#fresh(shown);
    if (!ev) return;
    if (!(await confirmDialog(t("mcr.confirm.removeLine", { name: l.name }), { confirmLabel: t("mcr.line.remove") }))) return;
    const r = await this.#putLines(ev, (ev.lines ?? []).filter((x: Obj) => x.id !== l.id));
    if (!r.ok) fail(errText(r.data));
    await this.#reload();
  }

  async #measure(ev: Obj, l: Obj) {
    const r = await api("POST", `/events/${ev.id}/lines/${l.id}/measure`, { seconds: 10 });
    if (!r.ok) fail(errText(r.data));
    else info(t("mcr.av.started"));
    void this.#pollStatus();
  }

  async #putAvsync(ev: Obj, l: Obj, patch: Obj) {
    const cur = { ...((l.avsync as Obj | undefined) ?? {}), ...patch };
    const r = await api("PUT", `/events/${ev.id}/lines/${l.id}/avsync`, cur);
    if (!r.ok) {
      fail(errText(r.data));
      return false;
    }
    l.avsync = cur;
    await this.#loadEvent();
    this.#mainSig = JSON.stringify(this.#ev);
    void this.#pollStatus();
    return true;
  }

  async #adopt(ev: Obj, l: Obj) {
    const m = this.#status?.lines?.find((x: Obj) => x.lineId === l.id)?.normalizer?.["avsync.measuredMs"];
    if (typeof m !== "number") return;
    if (await this.#putAvsync(ev, l, { mode: "once", heldMs: m })) info(t("mcr.av.adopted", { ms: fmtMs(m) }));
  }

  async #setMode(ev: Obj, l: Obj, mode: string) {
    if (mode === "manual") {
      const v = await promptDialog(t("mcr.av.manualPrompt"), { initial: String((l.avsync as Obj | undefined)?.manualMs ?? 0), okLabel: t("mcr.apply") });
      if (v === null) return this.#paintMain(true);
      const ms = Number(v.replace(",", "."));
      if (!Number.isFinite(ms)) {
        fail(t("mcr.av.manualBad"));
        return this.#paintMain(true);
      }
      await this.#putAvsync(ev, l, { mode: "manual", manualMs: ms });
    } else {
      if (ev.state === "live" && !(await confirmDialog(t("mcr.av.liveChange"), { confirmLabel: t("mcr.confirmBtn") }))) return this.#paintMain(true);
      await this.#putAvsync(ev, l, { mode });
    }
  }

  // ---- Vorlagen -------------------------------------------------------------------------------------------------------

  #paintTemplates() {
    const page = h("div", { class: "mcr-page" });
    const add = h("button", { class: "mcr-btn mcr-btn-primary", type: "button" }, t("mcr.tpl.new"));
    add.addEventListener("click", () => void this.#editTemplate(null));
    page.append(h("div", { style: "display:flex;align-items:flex-start;gap:16px;margin-bottom:6px" }, h("div", { style: "flex:1" }, h("h2", {}, t("mcr.tab.templates")), h("p", { class: "mcr-sub" }, t("mcr.tpl.sub"))), add));
    const grid = h("div", { class: "mcr-tpl-grid" });
    for (const tp of this.#templates) {
      const chips = h("div", { class: "mcr-tpl-lines" }, ...(tp.lines ?? []).map((l: Obj) => h("span", { class: "mcr-lchip" }, l.name, h("em", {}, t(`mcr.kind.${l.kind}`)))));
      if (!(tp.lines ?? []).length) chips.append(h("span", { class: "mcr-hint" }, t("mcr.tpl.noLines")));
      const use = h("button", { class: "mcr-btn mcr-btn-sm mcr-btn-primary", type: "button" }, t("mcr.tpl.use"));
      use.addEventListener("click", () => void this.#eventFromTemplate(tp));
      const edit = h("button", { class: "mcr-btn mcr-btn-sm", type: "button" }, t("mcr.tpl.edit"));
      edit.addEventListener("click", () => void this.#editTemplate(tp));
      const del = h("button", { class: "mcr-btn mcr-btn-sm mcr-btn-quiet", type: "button" }, t("mcr.tpl.delete"));
      del.addEventListener("click", () => void this.#deleteTemplate(tp));
      grid.append(h("article", { class: "mcr-tpl" }, h("div", {}, h("h3", {}, tp.name), tp.description ? h("div", { class: "mcr-hint" }, tp.description) : null), chips, h("div", { class: "mcr-foot" }, use, edit, del)));
    }
    if (!this.#templates.length) grid.append(note(t("mcr.tpl.empty")));
    page.append(grid);
    this.#body.replaceChildren(page);
  }

  async #eventFromTemplate(tp: Obj) {
    this.#tab = "events";
    (this.querySelectorAll(".mcr-tab")[1] as HTMLElement | undefined)?.click();
    await this.#newEvent(tp.id);
  }

  async #deleteTemplate(tp: Obj) {
    if (!(await confirmDialog(t("mcr.confirm.deleteTpl", { name: tp.name }), { confirmLabel: t("mcr.tpl.delete") }))) return;
    const r = await api("DELETE", `/templates/${tp.id}`);
    if (!r.ok) return fail(errText(r.data));
    await this.#loadTemplates();
    this.#paintTemplates();
  }

  async #editTemplate(tp: Obj | null) {
    let lines: Obj[] = [...(tp?.lines ?? [])];
    const name = input(tp?.name ?? "");
    const desc = input(tp?.description ?? "");
    const list = h("div", { style: "display:flex;flex-wrap:wrap;gap:8px" });
    const redraw = () => {
      list.replaceChildren(...lines.map((l, i) => {
        const chip = h("span", { class: "mcr-lchip", style: "display:inline-flex;align-items:center;gap:8px;padding:4px 8px" }, l.name, h("em", {}, t(`mcr.kind.${l.kind}`)));
        const ed = h("button", { class: "mcr-btn mcr-btn-sm mcr-btn-quiet", type: "button" }, t("mcr.tpl.edit"));
        ed.addEventListener("click", async () => {
          const o = await openLineForm(l as LineDraft, lines.filter((_, j) => j !== i).map((x) => ({ id: x.id ?? x.name, name: x.name })), { stageTypes: this.#stageTypes });
          if (o) {
            lines[i] = o as Obj;
            redraw();
          }
        });
        const rm = h("button", { class: "mcr-btn mcr-btn-sm mcr-btn-quiet", type: "button", "aria-label": t("mcr.line.remove") }, "✕");
        rm.addEventListener("click", () => {
          lines = lines.filter((_, j) => j !== i);
          redraw();
        });
        chip.append(ed, rm);
        return chip;
      }));
      if (!lines.length) list.append(h("span", { class: "mcr-hint" }, t("mcr.tpl.noLines")));
    };
    redraw();
    const addBtn = h("button", { class: "mcr-btn mcr-btn-sm", type: "button" }, t("mcr.line.add"));
    addBtn.addEventListener("click", async () => {
      const o = await openLineForm(null, lines.map((x) => ({ id: x.id ?? x.name, name: x.name })), { stageTypes: this.#stageTypes });
      if (o) {
        lines.push(o as Obj);
        redraw();
      }
    });
    const own = h("input", { type: "checkbox" }) as HTMLInputElement;
    own.checked = !!tp?.houseFormat && Object.keys(tp.houseFormat).length > 0;
    const hf = houseFields(tp?.houseFormat as HouseDraft | undefined);
    const hbox = h("div", {}, hf.el);
    hbox.style.display = own.checked ? "" : "none";
    own.addEventListener("change", () => (hbox.style.display = own.checked ? "" : "none"));
    const chain = chainEditor(tp?.chain as Stage[] | null | undefined, this.#stageTypes, { canInherit: true, inheritHint: t("mcr.chain.eventHint") });
    const mon = monitorEditor(tp?.monitoring as MonCfg | null | undefined, { withReactions: true, lines: lines.map((l) => ({ id: l.id ?? l.name, name: l.name })) });
    const slots = eventSlotsEditor(tp?.slots as EventSlots | undefined);
    const ic = intercomLinksEditor(tp?.intercomLinks as LinkSet | undefined, lines as { id?: string; name: string }[]);
    const body = h("div", { class: "mcr-form" }, field(t("mcr.f.name"), name), field(t("mcr.tpl.desc"), desc), h("div", { class: "mcr-fieldset" }, h("h3", {}, t("mcr.tpl.lines")), list, addBtn),
      h("div", { class: "mcr-fieldset" }, h("h3", {}, t("mcr.chain.title")), chain.el),
      h("div", { class: "mcr-fieldset" }, h("h3", {}, t("mcr.evslots.title")), slots.el),
      h("div", { class: "mcr-fieldset" }, h("h3", {}, t("mcr.mon.title")), mon.el),
      h("div", { class: "mcr-fieldset" }, h("h3", {}, t("mcr.ic.title")), ic.el),
      h("div", { class: "mcr-fieldset" }, h("label", { class: "mcr-sw" }, own, t("mcr.event.ownHouse")), hbox));
    const out = await modal<Obj>(tp ? t("mcr.tpl.edit") : t("mcr.tpl.new"), body, {
      wide: true,
      onSave: async () => {
        if (!name.value.trim()) throw new Error(t("mcr.err.line.name"));
        let houseFormat: unknown = null;
        if (own.checked) {
          const hd = hf.read();
          const bad = validateHouse(hd);
          if (bad.length) throw new Error(bad.map((k) => t(`mcr.err.house.${k}`)).join("\n"));
          houseFormat = hd;
        }
        const payload = { name: name.value.trim(), description: desc.value.trim(), lines, houseFormat, intercomLinks: ic.read(), chain: chain.read(), monitoring: mon.read(), slots: slots.read() };
        const r = tp ? await api("PUT", `/templates/${tp.id}`, payload) : await api("POST", "/templates", payload);
        if (!r.ok) throw new Error(errText(r.data));
        return r.data;
      },
    });
    if (out) {
      await this.#loadTemplates();
      this.#paintTemplates();
    }
  }

  /** Zugelassene Node-Typen der Kette (nur Administratoren): neue Microservices werden hier eingetragen. */
  #typesEditor(): HTMLElement {
    let rows: StageType[] = this.#stageTypes.map((x) => ({ ...x }));
    const list = h("div", { class: "mcr-chain-params" });
    const out = h("div", { class: "mcr-hint", "aria-live": "polite", style: "min-height:18px" });
    const draw = () => {
      list.replaceChildren(...rows.map((r, i) => {
        const lb = input(r.label ?? "", { placeholder: t("mcr.chain.label") });
        lb.addEventListener("input", () => (r.label = lb.value || undefined));
        const nt = this.#typeSelect(r.nodeType, { emptyLabel: t("mcr.chain.typeNode") });
        nt.addEventListener("change", () => {
          r.nodeType = nt.value;
          // Bezeichnung aus dem Katalog vorbelegen, solange keine eigene steht
          const c = this.#catalog.find((x) => x.type === nt.value);
          if (c && !lb.value.trim()) {
            lb.value = c.label;
            r.label = c.label;
          }
        });
        const cb = (k: "video" | "audio", label: string) => {
          const c = h("input", { type: "checkbox" }) as HTMLInputElement;
          c.checked = r[k];
          c.addEventListener("change", () => (r[k] = c.checked));
          return h("label", { class: "mcr-sw" }, c, label);
        };
        const del = h("button", { type: "button", class: "mcr-btn mcr-btn-sm mcr-btn-quiet", "aria-label": t("mcr.chain.remove") }, "✕");
        del.addEventListener("click", () => {
          rows.splice(i, 1);
          draw();
        });
        return h("div", { class: "mcr-chain-head" }, nt, lb, cb("video", t("mcr.chain.typeVideo")), cb("audio", t("mcr.chain.typeAudio")), del);
      }));
    };
    draw();
    const add = h("button", { type: "button", class: "mcr-btn mcr-btn-sm", disabled: !this.#isAdmin }, `+ ${t("mcr.chain.addType")}`);
    add.addEventListener("click", () => {
      rows.push({ nodeType: "", video: true, audio: false });
      draw();
    });
    const save = h("button", { type: "button", class: "mcr-btn mcr-btn-primary", disabled: !this.#isAdmin }, t("mcr.save"));
    save.addEventListener("click", async () => {
      rows = rows.filter((r) => r.nodeType);
      const r = await api("PUT", "/settings", { stageTypes: rows });
      out.style.color = r.ok ? "var(--omp-preset)" : "var(--omp-error)";
      out.textContent = r.ok ? t("mcr.chain.saved") : errText(r.data);
      if (r.ok) await this.#loadGlobal();
    });
    return h("div", { class: "mcr-form" }, h("div", { class: "mcr-fieldset" }, h("h3", {}, t("mcr.chain.types")), note(t("mcr.chain.typesHint")), list, h("div", { class: "mcr-quick" }, add), h("div", { style: "display:flex;gap:12px;align-items:center" }, save, out)));
  }

  /** Austauschbare Funktionen (106.13h): Node-Typ für Normalizer, Converter und A/V-Delay (nur Administratoren). */
  #slotsEditor(): HTMLElement {
    const cur: Slots = JSON.parse(JSON.stringify(this.#slots));
    const out = h("div", { class: "mcr-hint", "aria-live": "polite", style: "min-height:18px" });
    const slotErrors = new Set<HTMLElement>(); // Felder mit ungültiger Eingabe: Speichern bleibt gesperrt
    const row = (key: keyof Slots, label: string, withKinds: boolean) => {
      const s = (cur[key] ??= { nodeType: "" });
      const nt = this.#typeSelect(s.nodeType ?? "", withKinds && key !== "splitter" && key !== "matrix" ? { emptyLabel: t("mcr.slots.internal") } : {});
      nt.addEventListener("change", () => (s.nodeType = nt.value));
      const cb = (k: "video" | "audio" | "data" | "strict", lbl: string, title?: string) => {
        const c = h("input", { type: "checkbox" }) as HTMLInputElement;
        c.checked = !!s[k];
        if (title) c.title = title;
        c.disabled = !this.#isAdmin;
        c.addEventListener("change", () => (s[k] = c.checked));
        return h("label", { class: "mcr-sw" }, c, lbl);
      };
      const port = (k: string, ph: string) => {
        const i = input(s.ports?.[k] ?? "", { placeholder: ph });
        i.disabled = !this.#isAdmin;
        i.title = t("mcr.slots.portsHint");
        i.addEventListener("input", () => {
          s.ports = { ...(s.ports ?? {}), [k]: i.value.trim() };
          if (!i.value.trim()) delete s.ports[k];
        });
        return i;
      };
      const ports = withKinds ? h("div", { class: "mcr-chain-head", style: "display:grid;grid-template-columns:200px repeat(6,minmax(0,1fr));gap:6px;align-items:center" }, h("span", { class: "mcr-hint" }, t("mcr.slots.ports")), port("videoIn", "Receiver 1"), port("videoOut", "Sender 1"), port("audioIn", "Receiver 2"), port("audioOut", "Sender 2"), port("dataIn", "Daten"), port("dataOut", "Daten")) : null;
      // Erweitert: Start-Umgebung-Vorlage (env), Start-Parameter (params) als JSON-Objekt, Bildobergrenze des Delay-Nodes.
      const json = (k: "env" | "params", ph: string) => {
        const i = input(s[k] && Object.keys(s[k]!).length ? JSON.stringify(s[k]) : "", { placeholder: ph, "data-omp-rule": "object" });
        i.disabled = !this.#isAdmin;
        i.title = t(`mcr.slots.${k}Hint`);
        i.addEventListener("input", () => {
          const txt = i.value.trim();
          if (!txt) {
            delete s[k];
            slotErrors.delete(i);
            i.removeAttribute("aria-invalid");
            return;
          }
          try {
            const v = JSON.parse(txt);
            if (v === null || typeof v !== "object" || Array.isArray(v)) throw new Error("object");
            (s as Record<string, unknown>)[k] = v;
            slotErrors.delete(i);
            i.removeAttribute("aria-invalid");
          } catch {
            slotErrors.add(i);
            i.setAttribute("aria-invalid", "true");
          }
        });
        return i;
      };
      const maxF = key === "avdelay" ? input(s.maxFrames ?? "", { placeholder: "25", inputmode: "numeric" }) : null;
      if (maxF) {
        maxF.disabled = !this.#isAdmin;
        maxF.title = t("mcr.slots.maxFramesHint");
        maxF.addEventListener("input", () => {
          const n = Number(maxF.value);
          if (!maxF.value.trim()) delete s.maxFrames;
          else if (Number.isInteger(n) && n >= 1 && n <= 250) s.maxFrames = n;
          else return void (slotErrors.add(maxF), maxF.setAttribute("aria-invalid", "true"));
          slotErrors.delete(maxF);
          maxF.removeAttribute("aria-invalid");
        });
      }
      const adv = withKinds ? h("details", { class: "mcr-adv" }, h("summary", {}, t("mcr.slots.advanced")),
        h("div", { class: "mcr-chain-head" }, h("span", { style: "min-width:260px", class: "mcr-hint" }, t("mcr.slots.env")), json("env", '{"OMP_WIDTH":"{width}"}')),
        h("div", { class: "mcr-chain-head" }, h("span", { style: "min-width:260px", class: "mcr-hint" }, t("mcr.slots.params")), json("params", '{"delay.slewPermille":5}')),
        ...(maxF ? [h("div", { class: "mcr-chain-head" }, h("span", { style: "min-width:260px", class: "mcr-hint" }, t("mcr.slots.maxFrames")), maxF)] : [])) : null;
      return h("div", {}, h("div", { class: "mcr-chain-head" }, h("span", { style: "min-width:260px" }, label), nt, ...(withKinds ? [cb("video", t("mcr.chain.typeVideo")), cb("audio", t("mcr.chain.typeAudio")), cb("data", t("mcr.mx.data"), t("mcr.slots.dataHint")), ...(key === "converter" ? [cb("strict", t("mcr.slots.strict"), t("mcr.slots.strictHint"))] : [])] : [])), ports, adv);
    };
    const save = h("button", { type: "button", class: "mcr-btn mcr-btn-primary", disabled: !this.#isAdmin }, t("mcr.save"));
    save.addEventListener("click", async () => {
      if (slotErrors.size) {
        out.style.color = "var(--omp-error)";
        out.textContent = t("mcr.slots.invalid");
        return;
      }
      const r = await api("PUT", "/settings", { slots: cur });
      out.style.color = r.ok ? "var(--omp-preset)" : "var(--omp-error)";
      out.textContent = r.ok ? t("mcr.slots.saved") : errText(r.data);
      if (r.ok) await this.#loadGlobal();
    });
    return h("div", { class: "mcr-form", style: "margin-top:18px" }, h("div", { class: "mcr-fieldset" }, h("h3", {}, t("mcr.slots.title")), note(t("mcr.slots.hint")), note(t("mcr.slots.override")),
      h("div", { class: "mcr-chain-params" }, row("normalizer", t("mcr.slots.normalizer"), false), row("converter", t("mcr.slots.converter"), true), row("avdelay", t("mcr.slots.avdelay"), true), row("splitter", t("mcr.slots.splitter"), false), row("matrix", t("mcr.slots.matrix"), false), row("monitor", t("mcr.slots.monitor"), false), row("multiviewer", t("mcr.slots.multiviewer"), false)),
      h("div", { style: "display:flex;gap:12px;align-items:center" }, save, out)));
  }

  // ---- Hausformat -----------------------------------------------------------------------------------------------------

  #paintHouse() {
    const hf = houseFields(this.#global as HouseDraft | null);
    const page = h("div", { class: "mcr-page" });
    const save = h("button", { class: "mcr-btn mcr-btn-primary", type: "button", disabled: !this.#isAdmin }, t("mcr.save"));
    const out = h("div", { class: "mcr-hint", "aria-live": "polite", style: "min-height:18px" });
    save.addEventListener("click", async () => {
      const hd = hf.read();
      const bad = validateHouse(hd);
      if (bad.length) {
        out.textContent = bad.map((k) => t(`mcr.err.house.${k}`)).join(" · ");
        out.style.color = "var(--omp-error)";
        return;
      }
      const r = await api("PUT", "/settings", { houseFormat: Object.keys(hd).length ? hd : null });
      out.style.color = r.ok ? "var(--omp-preset)" : "var(--omp-error)";
      out.textContent = r.ok ? t("mcr.house.saved") : errText(r.data);
      if (r.ok) await this.#loadGlobal();
    });
    const chain = chainEditor(this.#globalChain, this.#stageTypes, { canInherit: false });
    const cout = h("div", { class: "mcr-hint", "aria-live": "polite", style: "min-height:18px" });
    const csave = h("button", { class: "mcr-btn mcr-btn-primary", type: "button", disabled: !this.#isAdmin }, t("mcr.save"));
    csave.addEventListener("click", async () => {
      try {
        const r = await api("PUT", "/settings", { chain: chain.read() ?? [] });
        cout.style.color = r.ok ? "var(--omp-preset)" : "var(--omp-error)";
        cout.textContent = r.ok ? t("mcr.chain.saved") : errText(r.data);
        if (r.ok) await this.#loadGlobal();
      } catch (e) {
        cout.style.color = "var(--omp-error)";
        cout.textContent = String((e as Error).message);
      }
    });
    // Sprache der ins Multiviewer-Bild eingebrannten Beschriftung (gilt für alle).
    const lang = select([{ value: "de", label: "Deutsch" }, { value: "en", label: "English" }], this.#captionLang);
    lang.disabled = !this.#isAdmin;
    const lout = h("div", { class: "mcr-hint", "aria-live": "polite", style: "min-height:18px" });
    const lsave = h("button", { class: "mcr-btn mcr-btn-primary", type: "button", disabled: !this.#isAdmin }, t("mcr.save"));
    lsave.addEventListener("click", async () => {
      const r = await api("PUT", "/settings", { captionLanguage: lang.value });
      lout.style.color = r.ok ? "var(--omp-preset)" : "var(--omp-error)";
      lout.textContent = r.ok ? t("mcr.caption.saved") : errText(r.data);
      if (r.ok) await this.#loadGlobal();
    });
    const captionBox = h("div", { class: "mcr-fieldset" }, h("h3", {}, t("mcr.caption.title")), note(t("mcr.caption.hint")), h("div", { style: "display:flex;gap:12px;align-items:center" }, lang, lsave, lout));
    const types = this.#typesEditor();
    const days = input(this.#retention, { type: "number", min: "1", max: "3650" });
    const rout = h("div", { class: "mcr-hint", "aria-live": "polite", style: "min-height:18px" });
    const rsave = h("button", { class: "mcr-btn mcr-btn-primary", type: "button", disabled: !this.#isAdmin }, t("mcr.save"));
    rsave.addEventListener("click", async () => {
      const r = await api("PUT", "/settings", { alarmRetentionDays: Number(days.value) });
      rout.style.color = r.ok ? "var(--omp-preset)" : "var(--omp-error)";
      rout.textContent = r.ok ? t("mcr.retention.saved") : errText(r.data);
      if (r.ok) await this.#loadGlobal();
    });
    const retentionBox = h("div", { class: "mcr-fieldset" }, h("h3", {}, t("mcr.retention.title")), h("div", { style: "display:flex;gap:12px;align-items:flex-end" }, field(t("mcr.retention.days"), days), rsave, rout));
    const slots = this.#slotsEditor();
    page.append(h("h2", {}, t("mcr.tab.house")), h("p", { class: "mcr-sub" }, t("mcr.house.sub")), h("div", { class: "mcr-form" }, h("div", { class: "mcr-fieldset" }, h("h3", {}, t("mcr.house.global")), hf.el), h("div", { style: "display:flex;gap:12px;align-items:center" }, save, out), this.#isAdmin ? null : note(t("mcr.house.adminOnly"))),
      h("div", { class: "mcr-form", style: "margin-top:18px" }, h("div", { class: "mcr-fieldset" }, h("h3", {}, t("mcr.chain.global")), note(t("mcr.chain.globalHint")), chain.el, h("div", { style: "display:flex;gap:12px;align-items:center" }, csave, cout)), slots, types, captionBox, retentionBox));
    this.#body.replaceChildren(page);
  }
}

if (!customElements.get("omp-mcr-view")) customElements.define("omp-mcr-view", McrView);
