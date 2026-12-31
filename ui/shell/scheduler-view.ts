// <omp-scheduler-view> — Workflow-übergreifende Zeitplan-Übersicht +
// Bearbeitung (Nachtrag 97 Folgearbeit, 2026-07-27). Ursprünglich eine
// flache Liste (Nachtrag 98) — Nutzerwunsch direkt im Anschluss:
// "sollte aber als Tag/Woche/Monat im horizontalen (halb-)Stundenplan
// sein", per Rückfrage auf Drag&Drop (statt Klick-öffnet-Formularfelder)
// präzisiert. Jetzt: eine Zeile pro Workflow, horizontale Zeitachse
// (Tag: 24h in 30-Min-Raster; Woche: 7 Tage à 24h, dieselbe
// 30-Min-Auflösung, nur schmaler; Monat: reine Tages-Übersicht ohne
// Uhrzeit-Auflösung, Klick springt in die Tagesansicht — wie in jeder
// verbreiteten Kalender-App das Monatsraster nur Überblick ist, nicht
// direkt editierbar). Balken sind direkt mit der Maus verschieb-/
// größenveränderbar, Speicherung sofort bei Loslassen (kein separater
// Speichern-Schritt — Direktmanipulation "committed on drop" ist hier
// die erwartete Interaktion, anders als das gestufte Text-Formular in
// workflows-view.ts, s. dortige explizite-Speichern-Doku).
//
// Kein neuer Endpunkt: Zeitpläne bleiben Teil von
// `Workflow.definition.schedules`, CRUD läuft über das bestehende
// `PUT /api/v1/workflows/{id}` (immer die GANZE Definition, s.
// orchestrator/internal/workflows/service.go Update() — `wf.Definition
// = def`, kein Partial-Merge) — jede Speicherung schickt daher die
// unverändert übernommene restliche Definition mit, nur `schedules`
// wird ersetzt.
//
// Bewusste Scope-Grenzen dieser Runde (dokumentiert, kein stiller Gap):
// - Monat-Ansicht ist reine Navigation (kein Drag) — Uhrzeit-Auflösung
//   bei 31 Tagen horizontal wäre unlesbar, kein verbreitetes
//   Kalender-App-Muster erlaubt das.
// - "+ Zeitplan" legt ein neues Start+Stop-Paar mit Standardzeiten an
//   (09:00–17:00, Kind aus einer kleinen Auswahl), kein Klick-Zieh-Neu-
//   Anlegen direkt auf leerer Fläche — reduziert Aufwand deutlich, ohne
//   Funktion zu verlieren (danach normal ziehbar).
import { randomId } from "../kit/insecure-context.ts";
import { visibleInterval } from "../kit/visible-interval.ts";
import { t as tt } from "./i18n.ts";
import { confirmDialog } from "../kit/omp-confirm.ts";
import { suggestForLane, type CloudSuggestion, type CloudType } from "./scheduler-cloud-logic.ts";
import { apiFetch, connectionMonitor } from "./connection.ts";
import { showToast } from "../kit/omp-toast.ts";
import {
  addDays,
  AUTO_LANE,
  computeTimeline,
  type Contribution,
  DAY_MINUTES,
  findBottlenecks,
  fmtBytes,
  fmtCores,
  fmtMbps,
  workflowDemand,
  buildRunHistory,
  plannedWindowFor,
  type RunHistory,
  type RunRec,
  isOver,
  hostOfLane,
  isOwnLane,
  laneCapacity,
  machineAliases,
  ownLaneHosts,
  ownLaneId,
  machineSiblings,
  type Level,
  type LaneSlot,
  occurrenceMinutes,
  pairScheduleEvents,
  type PairEnd,
  type ResHost,
  type ResourceModel,
  sameCalendarDate,
  type Schedule,
  slotUtilization,
  startOfDay,
  type Timeline,
  dragFloor,
} from "./scheduler-logic.ts";

// Definition hier bewusst als "unknown-durchgereichtes" Objekt typisiert
// (nicht Feld für Feld wie in workflows-view.ts): dieser Tab ändert nur
// `schedules`, alle anderen Felder werden unverändert durchgereicht.
interface Workflow {
  id: string;
  name: string;
  status: string;
  definition: Record<string, unknown> & { schedules?: Schedule[] };
}

const WEEKDAY_LABELS = ["So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"]; // JS Date.getDay()-Index

const KIND_LABELS: Record<Schedule["kind"], string> = {
  once: "einmalig",
  daily: tt("sched.0d9d6e"),
  weekly: tt("sched.b7ca91"),
};

const POLL_FALLBACK_INTERVAL_MS = 30000;
const REFRESH_EVENT_TYPES = new Set(["workflow.updated", "lost-events"]);

const SNAP_MINUTES = 30;
// Mindest-Mausweg (px), ab dem ein Klick auf die Zeitleiste als Drag zum Anlegen gilt.
const CREATE_DRAG_THRESHOLD_PX = 6;
const MIN_DURATION_MINUTES = 30;
const EDGE_PX = 8; // Randbereich eines Balkens, der als Resize-Griff zählt
const ROW_HEIGHT_PX = 40;
const BAR_HEIGHT_PX = 22;

type ViewMode = "day" | "week" | "month";

function startOfWeek(d: Date): Date {
  // Montag-basiert (JS Date.getDay(): 0=So..6=Sa).
  const day = d.getDay();
  const diffToMonday = day === 0 ? -6 : 1 - day;
  const r = startOfDay(d);
  r.setDate(r.getDate() + diffToMonday);
  return r;
}

function fmtDayLabel(d: Date): string {
  return `${WEEKDAY_LABELS[d.getDay()]} ${String(d.getDate()).padStart(2, "0")}.${String(d.getMonth() + 1).padStart(2, "0")}.`;
}

function fmtMinutes(m: number): string {
  const clamped = Math.max(0, Math.min(DAY_MINUTES, Math.round(m)));
  const h = Math.floor(clamped / 60);
  const mm = clamped % 60;
  return `${String(h).padStart(2, "0")}:${String(mm).padStart(2, "0")}`;
}

// Wandelt einen gespeicherten ISO-Zeitstempel in den von
// <input type="datetime-local"> erwarteten lokalen Wert um (dieselbe
// Logik wie workflows-view.ts toDatetimeLocalValue — bewusst dupliziert,
// kein gemeinsames Util-Modul zwischen View-Dateien in diesem Projekt).
function toDatetimeLocalValue(iso: string): string {
  const d = new Date(iso);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

// Mauszeiger über einem Balken: Randbereich = Anfang/Ende verschieben (ew-resize), sonst ganzen Balken verschieben (grab).
// Gleiche Randbreite und gleiche Voraussetzungen (Start bzw. Stop vorhanden) wie die Moduswahl in #startDrag.
function barCursor(el: HTMLElement, clientX: number, hasStart: boolean, hasStop: boolean): string {
  const r = el.getBoundingClientRect();
  if (hasStart && clientX - r.left <= EDGE_PX) return "ew-resize";
  if (hasStop && r.right - clientX <= EDGE_PX) return "ew-resize";
  return "grab";
}

function snap(minutes: number): number {
  return Math.round(minutes / SNAP_MINUTES) * SNAP_MINUTES;
}

interface Instance {
  schedule: Schedule;
  minutes: number;
  dateIndex: number; // Index in der sichtbaren Tagesliste (0 bei Tag-Ansicht, 0-6 bei Woche)
}

// Bar ist ein Start+Stop-Paar (oder ein unpaariger Rest) für EINEN
// sichtbaren Tag — Paarung wie zuvor (gleiche kind+weekday-Kombination,
// ein start + ein stop), jetzt zusätzlich pro dateIndex getrennt (ein
// wöchentlicher Zeitplan erscheint z. B. in der Wochenansicht nur an
// seinem einen Wochentag, ein täglicher an allen sieben).
interface Bar {
  start?: Instance;
  stop?: Instance;
}

function buildBarsForDates(schedules: Schedule[], dates: Date[]): Bar[] {
  const toInst = (e: PairEnd | undefined): Instance | undefined => (e ? { schedule: e.schedule, minutes: e.minutes, dateIndex: e.dayOffset } : undefined);
  return pairScheduleEvents(schedules, dates[0], dates.length).map((pr) => ({ start: toInst(pr.start), stop: toInst(pr.stop) }));
}

type DragMode = "move" | "resize-start" | "resize-stop";

class SchedulerView extends HTMLElement {
  #pollHandle: number | undefined;
  #workflows: Workflow[] = [];
  #viewMode: ViewMode = "day";
  #anchorDate: Date = startOfDay(new Date());
  // Während eines Drags werden Poll-getriebene Re-Renders übersprungen
  // (gleiches Muster wie andernorts im Projekt bei Pointer-Interaktionen,
  // z. B. omp-fader/omp-knob #dragging-Guard) — sonst würde ein
  // SSE-getriebener Zwischen-Render das gerade gezogene DOM-Element
  // unter dem Zeiger ersetzen und den Drag abbrechen.
  #dragging = false;
  // Ressourcenmodell (GET /api/v1/scheduler/resources) — Host-Kapazitäten,
  // Bedarf je Rolle. Null, solange nicht geladen (dann keine Ressourcen-
  // Anzeige, der Rest funktioniert unverändert).
  #model: ResourceModel | null = null;
  // Cloud-Anbieter (GET /api/v1/cloud/pricing): buchbare Typen; null = kein Anbieter konfiguriert (dann
  // erscheinen keine Cloud-Vorschläge). Kostenvorberechnungen je Vorschlag (POST /api/v1/cloud/estimate).
  #cloudTypes: CloudType[] | null = null;
  #cloudPools: { name: string; instanceType: string; max: number }[] = [];
  #cloudEstimates = new Map<string, { state: "loading" } | { state: "error" } | { state: "ok"; total: number; currency: string }>();
  // Womit "Neu ziehen" auf einer leeren Fläche einen Zeitplan anlegt.
  #newKind: Schedule["kind"] = "once";
  // Live-Vorschau beim Ziehen: ersetzt die Zeitpläne EINES Workflows nur
  // für die Ressourcen-Berechnung, gespeichert wird erst beim Loslassen.
  #preview: { wfId: string; schedules: Schedule[] } | null = null;
  #resEl: HTMLElement | null = null;
  #resDates: Date[] = [];
  #resRaf = 0;
  // Pro Workflow: Slot-Index -> Engpass-Beschreibung (Markierung der Balken).
  #wfOver = new Map<string, Map<number, string[]>>();
  // Tatsächliche Läufe im sichtbaren Zeitraum (geplant vs. real).
  #runs: RunHistory | undefined;

  connectedCallback() {
    // position:relative ist Pflicht: #openAddMenu positioniert das
    // Add-Menü absolut relativ zu DIESEM Element (per getBoundingClientRect-
    // Differenz berechnet) — ohne eigenen Positionierungskontext hätte
    // "position:absolute" stattdessen relativ zum nächsten positionierten
    // Vorfahren (oder dem Viewport) gewirkt, was das Menü weit außerhalb
    // des sichtbaren Bereichs landen ließ (Nutzerfund 2026-07-27).
    this.style.cssText =
      "display:block;position:relative;background:var(--omp-surface);font-family:var(--omp-font);" +
      "font-size:var(--omp-font-size-sm);color:var(--omp-text);padding:var(--omp-space-3);" +
      "box-sizing:border-box;width:100%;height:100%;overflow-y:auto;user-select:none;";
    this.#poll();
    void this.#loadCostCenters();
    this.#pollHandle = visibleInterval(() => this.#poll(), POLL_FALLBACK_INTERVAL_MS);
    connectionMonitor.addEventListener("sse-message", this.#onSseMessage);
  }

  disconnectedCallback() {
    if (this.#pollHandle !== undefined) window.clearInterval(this.#pollHandle);
    connectionMonitor.removeEventListener("sse-message", this.#onSseMessage);
  }

  #onSseMessage = (ev: Event) => {
    let parsed: { type: string };
    try {
      parsed = JSON.parse((ev as CustomEvent<string>).detail);
    } catch {
      return;
    }
    if (REFRESH_EVENT_TYPES.has(parsed.type)) this.#poll();
  };

  async #poll() {
    if (this.#dragging) return;
    try {
      const dates = this.#visibleDates();
      const runsFrom = startOfDay(dates[0]).toISOString();
      const runsTo = addDays(startOfDay(dates[dates.length - 1]), 1).toISOString();
      const [res, resModel, resRuns, resCloud, resPools] = await Promise.all([
        apiFetch("/api/v1/workflows"),
        apiFetch("/api/v1/scheduler/resources").catch(() => null),
        apiFetch(`/api/v1/workflows/runs?from=${encodeURIComponent(runsFrom)}&to=${encodeURIComponent(runsTo)}`).catch(() => null),
        apiFetch("/api/v1/cloud/pricing").catch(() => null),
        apiFetch("/api/v1/cloud/hosts").catch(() => null),
      ]);
      if (!res.ok) return;
      this.#workflows = await res.json();
      if (resModel && resModel.ok) this.#model = (await resModel.json()) as ResourceModel;
      if (resCloud && resCloud.ok) {
        const c = (await resCloud.json()) as { configured?: boolean; instanceTypes?: CloudType[] };
        this.#cloudTypes = c.configured && c.instanceTypes?.length ? c.instanceTypes : null;
      }
      if (resPools && resPools.ok) {
        const c = (await resPools.json()) as { pools?: { name: string; instanceType: string; max: number }[] };
        this.#cloudPools = c.pools ?? [];
      }
      if (resRuns && resRuns.ok) {
        const body = (await resRuns.json()) as { trackingSince?: string; runs: RunRec[] };
        this.#runs = buildRunHistory(body.runs ?? [], body.trackingSince);
      }
      this.#render();
    } catch {
      // Orchestrator kurzzeitig nicht erreichbar — nächster Poll holt es auf.
    }
  }

  #visibleDates(): Date[] {
    if (this.#viewMode === "day") return [this.#anchorDate];
    if (this.#viewMode === "week") {
      const monday = startOfWeek(this.#anchorDate);
      return Array.from({ length: 7 }, (_, i) => addDays(monday, i));
    }
    // "month": alle Tage des Monats von anchorDate.
    const year = this.#anchorDate.getFullYear();
    const month = this.#anchorDate.getMonth();
    const daysInMonth = new Date(year, month + 1, 0).getDate();
    return Array.from({ length: daysInMonth }, (_, i) => new Date(year, month, i + 1));
  }

  #navigate(deltaUnits: number) {
    if (this.#viewMode === "day") this.#anchorDate = addDays(this.#anchorDate, deltaUnits);
    else if (this.#viewMode === "week") this.#anchorDate = addDays(this.#anchorDate, deltaUnits * 7);
    else {
      const d = new Date(this.#anchorDate);
      d.setMonth(d.getMonth() + deltaUnits, 1);
      this.#anchorDate = startOfDay(d);
    }
    this.#render();
    void this.#poll();
  }

  #setViewMode(mode: ViewMode) {
    this.#viewMode = mode;
    this.#render();
    void this.#poll();
  }

  async #persist(wf: Workflow, schedules: Schedule[]) {
    const body = {
      name: wf.name,
      definition: { ...wf.definition, schedules: schedules.length > 0 ? schedules : undefined },
    };
    try {
      const res = await apiFetch(`/api/v1/workflows/${wf.id}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      });
      if (!res.ok) {
        showToast(tt("sched.616d9c", { p0: await res.text() }));
        return;
      }
    } catch (err) {
      showToast(tt("sched.616d9c", { p0: err }));
      return;
    }
    await this.#poll();
  }

  #addSchedulePair(wf: Workflow, kind: Schedule["kind"]) {
    const schedules = wf.definition.schedules ?? [];
    const start: Schedule = { id: randomId(), kind, action: "start", timeOfDay: "09:00" };
    const stop: Schedule = { id: randomId(), kind, action: "stop", timeOfDay: "17:00" };
    if (kind === "once") {
      const at = new Date(this.#anchorDate);
      const stopAt = new Date(this.#anchorDate);
      at.setHours(9, 0, 0, 0);
      stopAt.setHours(17, 0, 0, 0);
      start.at = at.toISOString();
      stop.at = stopAt.toISOString();
      delete start.timeOfDay;
      delete stop.timeOfDay;
    } else if (kind === "weekly") {
      start.weekday = this.#anchorDate.getDay();
      stop.weekday = this.#anchorDate.getDay();
    }
    void this.#persist(wf, [...schedules, start, stop]);
  }

  #deleteSchedules(wf: Workflow, ids: string[]) {
    const schedules = (wf.definition.schedules ?? []).filter((s) => !ids.includes(s.id));
    void this.#persist(wf, schedules);
  }

  // Offene Eingabe-Popups (Zeiten tippen, Anlegen bestätigen) hängen direkt
  // an diesem Element — #render() ersetzt aber alle Kinder und würde sie bei
  // jedem Poll/SSE-Ereignis (und nach jedem Speichern) wegwischen
  // (Nutzerfund 2026-10-01: Zeit-Popup verschwand nach einer Sekunde).
  // Solange eines offen ist, wird das Neuzeichnen zurückgestellt und beim
  // Schließen nachgeholt.
  #renderPending = false;

  #popoverOpen(): boolean {
    return this.querySelector('[data-role="time-editor"], [data-role="create-confirm"]') !== null;
  }

  #closePopover(panel: HTMLElement) {
    panel.remove();
    // Nachholen leicht verzögert: das Schließen geschieht oft per
    // pointerdown auf ein anderes Bedienelement — ein sofortiges
    // Neuzeichnen würde dessen Klick verschlucken (Element wäre ersetzt,
    // bevor pointerup eintrifft).
    if (this.#renderPending) {
      window.setTimeout(() => {
        if (this.#renderPending) this.#render();
      }, 400);
    }
  }

  #render() {
    if (this.#popoverOpen()) {
      this.#renderPending = true;
      return;
    }
    this.#renderPending = false;
    const container = document.createElement("div");

    container.appendChild(this.#renderToolbar());

    if (this.#workflows.length === 0) {
      const empty = document.createElement("div");
      empty.style.cssText = "color:var(--omp-text-dim);margin-top:8px;";
      empty.textContent = tt("sched.982fb6");
      container.appendChild(empty);
      this.replaceChildren(container);
      return;
    }

    if (this.#viewMode === "month") {
      container.appendChild(this.#renderMonthGrid());
    } else {
      container.appendChild(this.#renderTimeGrid());
    }

    this.replaceChildren(container);
  }

  #renderToolbar(): HTMLElement {
    const toolbar = document.createElement("div");
    toolbar.style.cssText = "display:flex;align-items:center;gap:8px;margin-bottom:10px;flex-wrap:wrap;";

    const heading = document.createElement("div");
    heading.className = "omp-h1";
    heading.style.cssText = "margin-right:var(--omp-space-2);";
    heading.textContent = tt("sched.ffaac1");
    toolbar.appendChild(heading);

    const modeGroup = document.createElement("div");
    modeGroup.style.cssText = "display:flex;gap:2px;";
    (["day", "week", "month"] as const).forEach((mode) => {
      const btn = document.createElement("button");
      btn.textContent = mode === "day" ? tt("sched.c10105") : mode === "week" ? tt("sched.14098f") : tt("sched.1570ac");
      // Aktiver Modus per .omp-btn-primary statt eigener Farb-Inline-
      // Duplikation (Nutzerauftrag 2026-09-02) — der globale
      // button-Reset (design-tokens.css) deckt den Rest bereits ab.
      if (this.#viewMode === mode) btn.className = "omp-btn-primary";
      btn.addEventListener("click", () => this.#setViewMode(mode));
      modeGroup.appendChild(btn);
    });
    toolbar.appendChild(modeGroup);

    const prevBtn = document.createElement("button");
    prevBtn.textContent = "◀";
    prevBtn.addEventListener("click", () => this.#navigate(-1));
    toolbar.appendChild(prevBtn);

    const todayBtn = document.createElement("button");
    todayBtn.textContent = tt("sched.02afda");
    todayBtn.addEventListener("click", () => {
      this.#anchorDate = startOfDay(new Date());
      this.#render();
      void this.#poll();
    });
    toolbar.appendChild(todayBtn);

    const nextBtn = document.createElement("button");
    nextBtn.textContent = "▶";
    nextBtn.addEventListener("click", () => this.#navigate(1));
    toolbar.appendChild(nextBtn);

    const label = document.createElement("span");
    label.style.cssText = "color:var(--omp-text-dim);font-size:var(--omp-font-size-sm);margin-left:4px;";
    label.textContent = this.#rangeLabel();
    toolbar.appendChild(label);

    if (this.#viewMode !== "month") {
      const newLbl = document.createElement("label");
      newLbl.style.cssText = "margin-left:auto;display:flex;align-items:center;gap:4px;color:var(--omp-text-dim);";
      newLbl.title = tt("sched.5f42f2");
      newLbl.append(tt("sched.d050aa"));
      const sel = document.createElement("select");
      (["once", "daily", "weekly"] as const).forEach((k) => {
        const opt = document.createElement("option");
        opt.value = k;
        opt.textContent = KIND_LABELS[k];
        if (k === this.#newKind) opt.selected = true;
        sel.appendChild(opt);
      });
      sel.addEventListener("change", () => (this.#newKind = sel.value as Schedule["kind"]));
      newLbl.appendChild(sel);
      toolbar.appendChild(newLbl);
    }

    return toolbar;
  }

  #rangeLabel(): string {
    if (this.#viewMode === "day") return fmtDayLabel(this.#anchorDate);
    if (this.#viewMode === "week") {
      const monday = startOfWeek(this.#anchorDate);
      return `${fmtDayLabel(monday)} – ${fmtDayLabel(addDays(monday, 6))}`;
    }
    return this.#anchorDate.toLocaleDateString(undefined, { month: "long", year: "numeric" });
  }

  // Gemeinsamer Renderer für Tag- und Wochenansicht: horizontale
  // Zeitachse über `dates.length` Tage (1 oder 7), eine Zeile pro
  // Workflow, Balken absolut positioniert (Prozent relativ zur vollen
  // Zeilenbreite = dates.length * 1440 Minuten) — dieselbe Koordinate
  // für Tag UND Woche, nur die Gesamtspanne unterscheidet sich, s.
  // #startDrag zur Cross-Day-Logik.
  #renderTimeGrid(): HTMLElement {
    const dates = this.#visibleDates();
    const totalMinutes = dates.length * DAY_MINUTES;

    const wrap = document.createElement("div");
    wrap.style.cssText = "overflow-x:auto;";

    const grid = document.createElement("div");
    grid.style.cssText = `display:flex;flex-direction:column;min-width:${dates.length * 640}px;`;

    // Kopfzeile: Tageslabels (+ bei Tag-Ansicht Stundenmarken).
    const header = document.createElement("div");
    header.style.cssText = "display:flex;margin-left:140px;position:relative;height:20px;";
    dates.forEach((date) => {
      const cell = document.createElement("div");
      cell.style.cssText =
        `flex:1;text-align:center;font-size:11px;color:var(--omp-text-dim);` +
        `border-left:1px solid rgba(255,255,255,0.08);`;
      cell.textContent = fmtDayLabel(date);
      header.appendChild(cell);
    });
    grid.appendChild(header);

    if (this.#viewMode === "day") {
      const hourRow = document.createElement("div");
      hourRow.style.cssText = "display:flex;margin-left:140px;position:relative;height:16px;";
      for (let h = 0; h < 24; h += 2) {
        const tick = document.createElement("div");
        tick.style.cssText =
          `position:absolute;left:${(h / 24) * 100}%;font-size:9px;color:var(--omp-text-dim);`;
        tick.textContent = `${String(h).padStart(2, "0")}:00`;
        hourRow.appendChild(tick);
      }
      grid.appendChild(hourRow);
    }

    // Ressourcen-Zeitachse vorab berechnen: die Balken markieren damit
    // Überlast, der Ressourcen-Block darunter zeigt sie im Detail.
    const timeline = this.#computeTimeline(dates, null);
    this.#updateWorkflowOverloads(timeline);

    for (const wf of this.#workflows) {
      grid.appendChild(this.#renderWorkflowRow(wf, dates, totalMinutes));
    }

    if (timeline && this.#model) {
      grid.appendChild(this.#renderResources(dates, timeline));
    }

    wrap.appendChild(grid);
    return wrap;
  }

  // ---- Ressourcen (Nutzerwunsch 2026-09-30) -------------------------------------

  #slotsFor(dates: Date[]): Date[] {
    const out: Date[] = [];
    for (const d of dates) {
      for (let m = 0; m < DAY_MINUTES; m += SNAP_MINUTES) {
        const t = new Date(d);
        t.setHours(0, m, 0, 0);
        out.push(t);
      }
    }
    return out;
  }

  #computeTimeline(dates: Date[], override: { wfId: string; schedules: Schedule[] } | null): Timeline | null {
    if (!this.#model) return null;
    const map = new Map<string, Schedule[]>();
    for (const wf of this.#workflows) {
      map.set(wf.id, override && override.wfId === wf.id ? override.schedules : wf.definition.schedules ?? []);
    }
    return computeTimeline(this.#model, map, this.#slotsFor(dates), SNAP_MINUTES, new Date(), this.#runs);
  }

  // Slot-Index -> Engpass-Text je Workflow, nur für die Lanes, auf denen der
  // Workflow Rollen hat und in Slots, in denen er tatsächlich läuft.
  #updateWorkflowOverloads(timeline: Timeline | null) {
    this.#wfOver = new Map();
    const model = this.#model;
    if (!timeline || !model) return;
    const bottlenecks = findBottlenecks(model, timeline);
    if (bottlenecks.length === 0) return;
    const laneLabel = (id: string) => (id === AUTO_LANE ? tt("sched.880a4f") : model.hosts.find((h) => h.id === id)?.label ?? id);
    for (const mw of model.workflows) {
      const perSlot = new Map<number, string[]>();
      for (const b of bottlenecks) {
        if (!b.wfIds.includes(mw.id)) continue; // trägt in diesem Slot auf dieser Lane nichts bei
        const arr = perSlot.get(b.slotIndex) ?? [];
        arr.push(`${laneLabel(b.laneId)}: ${b.what.join(", ")}`);
        perSlot.set(b.slotIndex, arr);
      }
      if (perSlot.size > 0) this.#wfOver.set(mw.id, perSlot);
    }
  }

  #slotLabel(dates: Date[], slotIndex: number): string {
    const perDay = DAY_MINUTES / SNAP_MINUTES;
    const dayIdx = Math.floor(slotIndex / perDay);
    const minutes = (slotIndex % perDay) * SNAP_MINUTES;
    const time = fmtMinutes(minutes);
    return dates.length > 1 ? `${fmtDayLabel(dates[dayIdx])} ${time}` : time;
  }

  // Aufeinanderfolgende Slot-Indizes zu [von, bis]-Bereichen zusammenfassen.
  #ranges(indices: number[]): [number, number][] {
    const out: [number, number][] = [];
    for (const i of [...indices].sort((a, b) => a - b)) {
      const last = out[out.length - 1];
      if (last && i === last[1] + 1) last[1] = i;
      else out.push([i, i]);
    }
    return out;
  }

  #levelColor(level: Level, pct: number | null, threshold: number): string {
    switch (level) {
      case "over":
        return "rgba(211,51,51,0.9)";
      case "warn":
        return "rgba(224,160,32,0.75)";
      case "ok": {
        const a = 0.22 + 0.4 * Math.min(1, (pct ?? 0) / threshold);
        return `rgba(76,175,80,${a.toFixed(2)})`;
      }
      case "free":
        return "rgba(76,175,80,0.08)";
      default:
        return "rgba(255,255,255,0.10)";
    }
  }

  // Eine Zeile "Cloud-Vorschlag": welche Hosts den Engpass auflösen würden, samt Kosten (Schätzung vom Server).
  #cloudSuggestionLine(sg: CloudSuggestion, dates: Date[]): HTMLElement {
    const key = JSON.stringify(sg.demands);
    const line = document.createElement("div");
    line.dataset.role = "cloud-suggestion";
    line.style.cssText = "font-size:11px;margin-bottom:3px;color:var(--omp-text);";
    const when = `${this.#slotLabel(dates, sg.fromIdx)}–${this.#slotLabel(dates, Math.min(sg.toIdx + 1, dates.length * (DAY_MINUTES / SNAP_MINUTES) - 1))}`;
    const what = tt("cloud.suggest", { p0: when, p1: sg.peakHosts, p2: sg.type.name });
    const est = this.#cloudEstimates.get(key);
    let cost: string;
    if (!est) {
      this.#cloudEstimates.set(key, { state: "loading" });
      cost = tt("cloud.calculating");
      void this.#loadCloudEstimate(key, sg);
    } else if (est.state === "loading") cost = tt("cloud.calculating");
    else if (est.state === "error") cost = tt("cloud.costFailed");
    else cost = tt("cloud.cost", { p0: est.total.toFixed(2), p1: est.currency });
    const text = document.createElement("span");
    text.textContent = `☁ ${what} — ${cost}`;
    text.title = tt("cloud.hint");
    line.appendChild(text);
    // Reservieren legt je Bedarfsabschnitt eine Reservierung im passenden Pool an; der Pool-Controller fährt die
    // Hosts dann (um den Boot-Vorlauf früher) hoch und danach geordnet wieder ab. Kostet Geld → Rückfrage.
    const pool = this.#cloudPools.find((p) => p.instanceType === sg.type.name && p.max >= sg.peakHosts);
    if (pool) {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.textContent = tt("cloud.reserve");
      btn.style.cssText = "margin-left:8px;font-size:11px;cursor:pointer;";
      btn.addEventListener("click", () => void this.#reserveCloud(sg, pool.name, cost));
      line.appendChild(btn);
    }
    return line;
  }

  async #reserveCloud(sg: CloudSuggestion, pool: string, cost: string) {
    if (!(await confirmDialog(tt("cloud.confirm", { p0: sg.peakHosts, p1: sg.type.name, p2: cost }), { confirmLabel: tt("kit.ok") }))) return;
    let failed = "";
    for (const d of sg.demands) {
      const res = await apiFetch("/api/v1/cloud/reservations", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ pool, hostCount: d.count, from: d.from, to: d.to, note: "scheduler" }),
      });
      if (!res.ok) {
        failed = await res.text();
        break;
      }
    }
    showToast(failed ? tt("cloud.reserveFailed", { p0: failed }) : tt("cloud.reserved"));
  }

  async #loadCloudEstimate(key: string, sg: CloudSuggestion) {
    try {
      const res = await apiFetch("/api/v1/cloud/estimate", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ demands: sg.demands }),
      });
      if (!res.ok) throw new Error(String(res.status));
      const e = (await res.json()) as { total: number; currency: string };
      this.#cloudEstimates.set(key, { state: "ok", total: e.total, currency: e.currency });
    } catch {
      this.#cloudEstimates.set(key, { state: "error" });
    }
    this.#repaintResources();
  }

  #renderResources(dates: Date[], timeline: Timeline): HTMLElement {
    const box = document.createElement("div");
    box.dataset.role = "resources";
    box.style.cssText = "margin-top:14px;";
    this.#resEl = box;
    this.#resDates = dates;
    this.#fillResources(box, dates, timeline);
    return box;
  }

  // Live-Neuzeichnen (Ziehen): nur den Ressourcen-Block ersetzen.
  #repaintResources() {
    if (this.#resRaf) return;
    this.#resRaf = requestAnimationFrame(() => {
      this.#resRaf = 0;
      const box = this.#resEl;
      if (!box || !box.isConnected) return;
      const tl = this.#computeTimeline(this.#resDates, this.#preview);
      if (tl) this.#fillResources(box, this.#resDates, tl);
    });
  }

  #fillResources(box: HTMLElement, dates: Date[], timeline: Timeline) {
    const model = this.#model!;
    box.replaceChildren();
    const totalMinutes = dates.length * DAY_MINUTES;
    const perDay = DAY_MINUTES / SNAP_MINUTES;

    const head = document.createElement("div");
    head.style.cssText = "display:flex;align-items:baseline;gap:10px;margin:0 0 4px;flex-wrap:wrap;";
    const title = document.createElement("div");
    title.className = "omp-h1";
    title.style.cssText = "font-size:var(--omp-font-size-md);";
    title.textContent = this.#preview ? tt("sched.1dc921") : tt("sched.7ff6ed");
    head.appendChild(title);
    const legend = document.createElement("div");
    legend.style.cssText = "display:flex;gap:8px;align-items:center;font-size:10px;color:var(--omp-text-dim);";
    for (const [lvl, txt] of [["free", "frei"], ["ok", "ok"], ["warn", "knapp"], ["over", tt("sched.f7d87d")], ["unknown", tt("sched.f6db1b")]] as const) {
      const item = document.createElement("span");
      item.style.cssText = "display:inline-flex;align-items:center;gap:3px;";
      const sw = document.createElement("span");
      sw.style.cssText = `display:inline-block;width:10px;height:10px;border-radius:0;background:${this.#levelColor(lvl, lvl === "ok" ? 60 : null, 85)};`;
      item.append(sw, txt);
      legend.appendChild(item);
    }
    head.appendChild(legend);
    box.appendChild(head);

    const hint = document.createElement("div");
    hint.style.cssText = "font-size:10px;color:var(--omp-text-dim);margin-bottom:6px;";
    hint.textContent =
      tt("sched.0c6e43") +
      tt("sched.449b97") +
      tt("sched.placementHint");
    box.appendChild(hint);

    const ownHosts = ownLaneHosts(model);
    // Je Maschine: erst die Summen-Lane, direkt darunter die einzelnen Hosts.
    const alias = machineAliases(model);
    const laneIds = [
      ...model.hosts.flatMap((h) =>
        (alias.get(h.id) ?? h.id) !== h.id
          ? []
          : [h.id, ...ownHosts.filter((o) => (alias.get(o.id) ?? o.id) === h.id).map((o) => ownLaneId(o.id))]
      ),
      AUTO_LANE,
    ];
    const now = new Date();
    for (const laneId of laneIds) {
      const slots = timeline.get(laneId);
      if (!slots) continue;
      // Weitere Host-Einträge derselben Maschine laufen in der Lane des ersten.
      if (laneId !== AUTO_LANE && !isOwnLane(laneId) && (alias.get(laneId) ?? laneId) !== laneId) continue;
      const cap = laneCapacity(model, laneId);
      const host: ResHost | undefined = model.hosts.find((h) => h.id === hostOfLane(laneId));
      const own = isOwnLane(laneId);
      const isAuto = laneId === AUTO_LANE;

      const anyDemand = slots.some((sl) => sl.cpuCores > 0 || sl.rssBytes > 0 || sl.netRxMbps > 0 || sl.netTxMbps > 0 || sl.gpuPercent > 0 || sl.gpuMemBytes > 0 || Object.keys(sl.io).length > 0 || sl.unknown.length > 0);
      // Veraltete Host-Registrierungen (offline, nichts eingeplant) nur Rauschen.
      if (host && !host.online && !host.local && !anyDemand) continue;
      const utils = slots.map((sl) => slotUtilization(sl, cap, model.thresholds));

      const block = document.createElement("div");
      block.style.cssText = "margin-bottom:10px;padding-bottom:4px;border-bottom:1px solid rgba(255,255,255,0.06);";

      // Kopf: Name, Kapazität, live, Zusammenfassung.
      const bh = document.createElement("div");
      bh.style.cssText = "display:flex;flex-wrap:wrap;align-items:baseline;gap:8px;margin-bottom:3px;";
      const name = document.createElement("span");
      name.style.cssText = "font-weight:600;";
      name.textContent = isAuto
        ? tt("sched.569499")
        : own
        ? tt("sched.ownLane", { p0: host!.label })
        : [host!.label, ...machineSiblings(model, laneId).map((h) => h.label)].join(" + ");
      if (own) name.style.cssText += "font-weight:500;padding-left:14px;";
      bh.appendChild(name);
      const capTxt = document.createElement("span");
      capTxt.style.cssText = "color:var(--omp-text-dim);font-size:11px;";
      const capParts: string[] = [];
      if (cap.cpuCores > 0) capParts.push(tt("sched.446205", { p0: cap.cpuCores }));
      if (cap.memBytes > 0) capParts.push(`${fmtBytes(cap.memBytes)} RAM`);
      if (cap.gpuPercent > 0) capParts.push(`${cap.gpuPercent / 100}× GPU${cap.vramBytes > 0 ? ` (${fmtBytes(cap.vramBytes)} VRAM)` : ""}`);
      if (cap.netMbps > 0) capParts.push(tt("sched.6a3c1a", { p0: fmtMbps(cap.netMbps) }));
      for (const [k, n] of Object.entries(cap.io)) capParts.push(`${n}× ${k}`);
      capTxt.textContent =
        (isAuto ? tt("sched.0595be") : "") + (capParts.length ? capParts.join(" · ") : tt("sched.22b4a1"));
      bh.appendChild(capTxt);
      if (host && !host.online && !host.local) {
        const off = document.createElement("span");
        off.style.cssText = "color:var(--omp-error, #d33);font-size:11px;";
        off.textContent = "offline";
        bh.appendChild(off);
      }
      if (host?.live) {
        const live = document.createElement("span");
        live.style.cssText = "font-size:11px;color:var(--omp-text-dim);";
        live.title = tt("sched.95c28d");
        live.textContent =
          tt("sched.ed7157", { p0: host.live.cpuPercent.toFixed(0), p1: host.live.memPercent.toFixed(0) }) +
          (host.live.netPercent !== undefined ? tt("y.netPct", { p0: host.live.netPercent.toFixed(0) }) : "") +
          (host.live.gpuPercent !== undefined ? ` · GPU ${host.live.gpuPercent.toFixed(0)} %` : "");
        bh.appendChild(live);
      }
      block.appendChild(bh);

      // Zusammenfassung: Engpässe und freie Reserve im sichtbaren Ausschnitt.
      const overIdx = utils.map((u, i) => (isOver(u) ? i : -1)).filter((i) => i >= 0);
      const sum = document.createElement("div");
      sum.style.cssText = "font-size:11px;margin-bottom:3px;";
      if (overIdx.length > 0) {
        const parts = this.#ranges(overIdx).slice(0, 4).map(([a, b]) => {
          const what = new Set<string>();
          for (let i = a; i <= b; i++) {
            if (utils[i].cpuLevel === "over") what.add("CPU");
            if (utils[i].memLevel === "over") what.add("RAM");
            if (utils[i].netLevel === "over") what.add("Netz");
            if (utils[i].gpuLevel === "over") what.add("GPU");
            if (utils[i].vramLevel === "over") what.add("VRAM");
            utils[i].ioOver.forEach((k) => what.add(k));
          }
          return `${this.#slotLabel(dates, a)}–${this.#slotLabel(dates, b + 1 > dates.length * perDay - 1 ? b : b + 1)} (${[...what].join(", ")})`;
        });
        sum.style.color = "var(--omp-error, #e55)";
        sum.textContent = tt("y.bottleneck", { p0: parts.join(" · "), p1: this.#ranges(overIdx).length > 4 ? " …" : "" });
      } else if (anyDemand) {
        const freeC = utils.map((u) => u.freeCores).filter((v): v is number => v !== null);
        const freeM = utils.map((u) => u.freeMemBytes).filter((v): v is number => v !== null);
        const freeV = utils.map((u) => u.freeVramBytes).filter((v): v is number => v !== null);
        const freeG = utils.map((u) => u.freeGpuPercent).filter((v): v is number => v !== null);
        const freeN = utils.map((u) => u.freeNetMbps).filter((v): v is number => v !== null);
        sum.style.color = "var(--omp-text-dim)";
        sum.textContent =
          tt("sched.92e155") +
          [freeC.length ? tt("sched.446205", { p0: fmtCores(Math.min(...freeC)) }) : "", freeM.length ? `${fmtBytes(Math.min(...freeM))} RAM` : "", freeN.length ? tt("sched.a161c7", { p0: fmtMbps(Math.min(...freeN)) }) : "", freeG.length ? `${Math.round(Math.min(...freeG))} % GPU` : "", freeV.length ? `${fmtBytes(Math.min(...freeV))} VRAM` : ""].filter(Boolean).join(" · ");
      } else {
        sum.style.color = "var(--omp-text-dim)";
        sum.textContent = "Im Ausschnitt nichts eingeplant — komplett frei.";
      }
      block.appendChild(sum);
      if (isAuto && overIdx.length > 0 && this.#cloudTypes) {
        const suggestions = suggestForLane(slots, cap, model.thresholds, this.#slotsFor(dates), SNAP_MINUTES, this.#cloudTypes);
        for (const sg of suggestions) block.appendChild(this.#cloudSuggestionLine(sg, dates));
      }

      const rows: { label: string; kind: "cpu" | "mem" | "net" | "gpu" | "vram" | "io"; key?: string }[] = [];
      if (cap.cpuCores > 0 || slots.some((s2) => s2.cpuCores > 0)) rows.push({ label: "CPU", kind: "cpu" });
      if (cap.memBytes > 0 || slots.some((s2) => s2.rssBytes > 0)) rows.push({ label: "RAM", kind: "mem" });
      if (cap.gpuPercent > 0 || slots.some((s2) => s2.gpuPercent > 0)) rows.push({ label: "GPU", kind: "gpu" });
      if (cap.vramBytes > 0 || slots.some((s2) => s2.gpuMemBytes > 0)) rows.push({ label: "VRAM", kind: "vram" });
      if (cap.netMbps > 0 || slots.some((s2) => s2.netRxMbps > 0 || s2.netTxMbps > 0)) rows.push({ label: tt("sched.a98328"), kind: "net" });
      const ioKeys = new Set<string>([...Object.keys(cap.io), ...slots.flatMap((s2) => Object.keys(s2.io))]);
      for (const k of [...ioKeys].sort()) rows.push({ label: k, kind: "io", key: k });

      for (const r of rows) {
        block.appendChild(this.#renderStrip(dates, totalMinutes, slots, utils, cap, r, now));
      }
      box.appendChild(block);
    }
  }

  #renderStrip(
    dates: Date[],
    totalMinutes: number,
    slots: LaneSlot[],
    utils: ReturnType<typeof slotUtilization>[],
    cap: ReturnType<typeof laneCapacity>,
    row: { label: string; kind: "cpu" | "mem" | "net" | "gpu" | "vram" | "io"; key?: string },
    now: Date,
  ): HTMLElement {
    const model = this.#model!;
    const perDay = DAY_MINUTES / SNAP_MINUTES;
    const wrapRow = document.createElement("div");
    wrapRow.style.cssText = "display:flex;align-items:stretch;height:14px;margin-bottom:2px;";
    const lbl = document.createElement("div");
    lbl.style.cssText = "width:140px;flex:0 0 140px;font-size:10px;color:var(--omp-text-dim);padding-right:6px;text-align:right;line-height:14px;";
    lbl.textContent = row.label;
    wrapRow.appendChild(lbl);

    const track = document.createElement("div");
    track.style.cssText = "position:relative;flex:1;display:flex;gap:0;background:rgba(255,255,255,0.03);";

    // Gruppen: Tag/Woche = jeder Slot eine Zelle; Monat = ein Slot-Bündel je Tag.
    const groups: number[][] = [];
    if (this.#viewMode === "month") {
      for (let d = 0; d < dates.length; d++) groups.push(Array.from({ length: perDay }, (_, i) => d * perDay + i));
    } else {
      for (let i = 0; i < slots.length; i++) groups.push([i]);
    }

    const metric = (i: number): number => {
      const u = utils[i];
      if (row.kind === "cpu") return u.cpuPercent ?? 0;
      if (row.kind === "mem") return u.memPercent ?? 0;
      if (row.kind === "gpu") return u.gpuPercent ?? slots[i].gpuPercent / 1e6;
      if (row.kind === "vram") return u.vramPercent ?? slots[i].gpuMemBytes / 1e15;
      if (row.kind === "net") return u.netPercent ?? Math.max(slots[i].netRxMbps, slots[i].netTxMbps) / 1e6;
      const need = slots[i].io[row.key!] ?? 0;
      return need;
    };

    for (const g of groups) {
      let rep = g[0];
      for (const i of g) if (metric(i) > metric(rep)) rep = i;
      const u = utils[rep];
      const slot = slots[rep];
      let level: Level;
      let pct: number | null = null;
      let thr = 85;
      let tip = "";
      const when = this.#slotLabel(dates, rep);
      if (row.kind === "cpu") {
        pct = u.cpuPercent;
        thr = model.thresholds.cpu;
        level = u.cpuLevel;
        tip = tt("sched.cddb50", { p0: when, p1: fmtCores(slot.cpuCores), p2: cap.cpuCores || "?" }) +
          (pct !== null ? ` (${pct.toFixed(0)} %)` : "") +
          (u.freeCores !== null ? tt("sched.c3b17e", { p0: fmtCores(u.freeCores) }) : "");
      } else if (row.kind === "mem") {
        pct = u.memPercent;
        thr = model.thresholds.mem;
        level = u.memLevel;
        tip = tt("sched.21a957", { p0: when, p1: fmtBytes(slot.rssBytes), p2: cap.memBytes ? fmtBytes(cap.memBytes) : "?" }) +
          (pct !== null ? ` (${pct.toFixed(0)} %)` : "") +
          (u.freeMemBytes !== null ? tt("sched.c19736", { p0: fmtBytes(u.freeMemBytes) }) : "");
      } else if (row.kind === "gpu") {
        pct = u.gpuPercent;
        thr = model.thresholds.gpu ?? 85;
        level = u.gpuLevel;
        if (level === "free" && slot.gpuPercent > 0) level = "unknown";
        tip = tt("sched.0a7180", { p0: when, p1: Math.round(slot.gpuPercent), p2: cap.gpuPercent > 0 ? cap.gpuPercent + " %" : "?" }) +
          (pct !== null ? ` (${pct.toFixed(0)} %)` : "") +
          (u.freeGpuPercent !== null ? tt("sched.bd46bd", { p0: Math.round(u.freeGpuPercent) }) : tt("sched.7d0cfb")) +
          tt("sched.3bb3f9");
      } else if (row.kind === "vram") {
        pct = u.vramPercent;
        thr = model.thresholds.mem;
        level = u.vramLevel;
        if (level === "free" && slot.gpuMemBytes > 0) level = "unknown";
        tip = tt("sched.560b4b", { p0: when, p1: fmtBytes(slot.gpuMemBytes), p2: cap.vramBytes > 0 ? fmtBytes(cap.vramBytes) : "?" }) +
          (pct !== null ? ` (${pct.toFixed(0)} %)` : "") +
          (u.freeVramBytes !== null ? tt("sched.c19736", { p0: fmtBytes(u.freeVramBytes) }) : tt("sched.0818ec")) +
          tt("sched.f36f2d");
      } else if (row.kind === "net") {
        pct = u.netPercent;
        thr = model.thresholds.net ?? 85;
        level = u.netLevel;
        // Link unbekannt: Bedarf trotzdem zeigen, aber nicht als "frei" einfärben.
        if (level === "free" && (slot.netRxMbps > 0 || slot.netTxMbps > 0)) level = "unknown";
        const est = slot.netEstimated ? "~" : "";
        tip = `${when}${tt("y.netRxTx", { p0: est + fmtMbps(slot.netRxMbps), p1: est + fmtMbps(slot.netTxMbps) })}` +
          (cap.netMbps > 0
            ? tt("sched.ab0c20", { p0: fmtMbps(cap.netMbps) }) + (pct !== null ? ` (${pct.toFixed(0)} %)` : "") +
              (u.freeNetMbps !== null ? tt("sched.c19736", { p0: fmtMbps(u.freeNetMbps) }) : "")
            : tt("sched.f154b0"));
        if (slot.netEstimated) tip += tt("sched.130aa4");
      } else {
        const need = slot.io[row.key!] ?? 0;
        const total = cap.io[row.key!] ?? 0;
        level = need > total ? "over" : need > 0 ? (need === total ? "warn" : "ok") : "free";
        pct = total > 0 ? (need / total) * 100 : null;
        thr = 100;
        tip = tt("sched.f6ba17", { p0: when, p1: row.key, p2: need, p3: total, p4: Math.max(0, total - need) });
      }
      const contribs: Contribution[] = slot.contribs;
      if (contribs.length > 0 && row.kind !== "io") {
        const val = (c: Contribution): number =>
          row.kind === "cpu" ? c.cpuCores : row.kind === "mem" ? c.rssBytes : row.kind === "gpu" ? c.gpuPercent : row.kind === "vram" ? c.gpuMemBytes : Math.max(c.netRxMbps, c.netTxMbps);
        const fmt = (c: Contribution): string =>
          row.kind === "cpu"
            ? fmtCores(c.cpuCores) + tt("sched.f333a8")
            : row.kind === "mem"
            ? fmtBytes(c.rssBytes)
            : row.kind === "gpu"
            ? `${Math.round(c.gpuPercent)} %`
            : row.kind === "vram"
            ? fmtBytes(c.gpuMemBytes)
            : `${c.netRxMbps > 0 ? "Rx " + fmtMbps(c.netRxMbps) : ""}${c.netTxMbps > 0 ? "Tx " + fmtMbps(c.netTxMbps) : ""}`;
        tip += "\n" + contribs
          .filter((c) => val(c) > 0)
          .sort((a, b) => val(b) - val(a))
          .map((c) => `  ${c.wfName}/${c.role}: ${fmt(c)}`)
          .join("\n");
      }
      const dim = row.kind === "cpu" ? "CPU" : row.kind === "mem" ? "RAM" : row.kind === "net" ? tt("sched.72ce72") : row.kind === "gpu" ? "GPU" : row.kind === "vram" ? "VRAM" : "";
      if (dim && slot.liveFloor.includes(dim)) tip += tt("sched.5baf86");
      if (slot.unknown.length > 0) tip += tt("sched.ce7463", { p0: slot.unknown.join(", ") });
      if (this.#viewMode === "month") tip += tt("sched.fd07d2");

      const cell = document.createElement("div");
      cell.style.cssText = `flex:1;min-width:0;background:${this.#levelColor(level, pct, thr)};`;
      if (slot.unknown.length > 0) {
        cell.style.backgroundImage = "repeating-linear-gradient(45deg, rgba(255,255,255,0.28) 0 2px, transparent 2px 5px)";
      }
      cell.title = tip;
      track.appendChild(cell);
    }

    this.#addNowMarker(track, dates, totalMinutes, now);
    wrapRow.appendChild(track);
    return wrapRow;
  }

  // Senkrechte Linie bei "jetzt", falls im sichtbaren Ausschnitt.
  #addNowMarker(track: HTMLElement, dates: Date[], totalMinutes: number, now: Date) {
    if (this.#viewMode === "month") return;
    const idx = dates.findIndex((d) => sameCalendarDate(d, now));
    if (idx < 0) return;
    const minute = idx * DAY_MINUTES + now.getHours() * 60 + now.getMinutes();
    const line = document.createElement("div");
    line.style.cssText =
      `position:absolute;top:0;bottom:0;left:${(minute / totalMinutes) * 100}%;width:2px;` +
      "background:var(--omp-info, #5b9bd5);pointer-events:none;z-index:2;";
    line.title = "jetzt";
    track.appendChild(line);
  }

  // Reale Läufe als schmale Spur am unteren Rand der Zeile, unter den
  // geplanten Balken: grün = wie geplant/regulär beendet bzw. läuft noch,
  // orange = von Hand VOR dem geplanten Stop beendet (die fehlende Zeit bis
  // zum geplanten Stop schraffiert), rot = fehlgeschlagen, grau = Ende
  // unbekannt. Tooltip: echte vs. geplante Zeiten.
  #renderRunLane(track: HTMLElement, wf: Workflow, dates: Date[], totalMinutes: number) {
    const hist = this.#runs;
    if (!hist) return;
    const runs = hist.byWf.get(wf.id) ?? [];
    if (runs.length === 0) return;
    const rangeStart = startOfDay(dates[0]).getTime();
    const rangeEnd = rangeStart + totalMinutes * 60000;
    const now = Date.now();
    const schedules = wf.definition.schedules ?? [];
    const laneTop = ROW_HEIGHT_PX - 7;
    const fmtT = (t: number) => {
      const d = new Date(t);
      return `${dates.length > 1 || !sameCalendarDate(d, dates[0]) ? fmtDayLabel(d) + " " : ""}${fmtMinutes(d.getHours() * 60 + d.getMinutes())}`;
    };
    const dur = (ms: number) => {
      if (ms < 60000) return `${Math.max(0, Math.round(ms / 1000))} s`;
      const m = Math.round(ms / 60000);
      const h = Math.floor(m / 60);
      return h > 0 ? (m % 60 > 0 ? tt("sched.19706e", { p0: h, p1: m % 60 }) : `${h} h`) : `${m} min`;
    };
    const SRC: Record<string, string> = { manual: tt("sched.ed6c70"), schedule: tt("sched.6131ad"), adopted: tt("sched.96f435"), restored: tt("sched.e8da08") };
    const END: Record<string, string> = { manual: tt("sched.d9d61d"), scheduled: tt("sched.58740c"), failed: tt("misc.failed"), unknown: tt("sched.e98ab7") };
    const place = (from: number, to: number) => {
      const a = Math.max(from, rangeStart), b = Math.min(to, rangeEnd);
      if (b <= a) return null;
      return { left: ((a - rangeStart) / 60000 / totalMinutes) * 100, width: Math.max(0.15, ((b - a) / 60000 / totalMinutes) * 100) };
    };
    for (const iv of runs) {
      const end = iv.end ?? now;
      const pos = place(iv.start, end);
      if (!pos) continue;
      const planned = plannedWindowFor(schedules, new Date(iv.start));
      const plannedStop = planned.stop?.getTime() ?? null;
      const early = iv.end !== null && iv.rec.endReason === "manual" && plannedStop !== null && plannedStop - iv.end > 60000;
      const color = iv.end === null
        ? "var(--omp-success, #5cb85c)"
        : iv.rec.endReason === "failed"
        ? "var(--omp-error, #e55)"
        : iv.rec.endReason === "unknown"
        ? "rgba(160,160,160,0.7)"
        : early
        ? "var(--omp-warning, #e0a030)"
        : "var(--omp-success, #5cb85c)";
      const lines = [tt("sched.f621af", { p0: fmtT(iv.start), p1: SRC[iv.rec.startSource] ?? iv.rec.startSource, p2: iv.end === null ? tt("sched.13ac40") : `${fmtT(iv.end)} (${END[iv.rec.endReason ?? ""] ?? iv.rec.endReason ?? "beendet"})` }),
        tt("sched.23c086", { p0: dur(end - iv.start) })];
      if (planned.start || planned.stop) {
        lines.push(tt("sched.b3259b", { p0: planned.start ? fmtT(planned.start.getTime()) : "—", p1: planned.stop ? fmtT(planned.stop.getTime()) : "—" }));
      }
      if (planned.start && Math.abs(iv.start - planned.start.getTime()) > 60000) {
        const d = iv.start - planned.start.getTime();
        lines.push(tt("sched.722ee1", { p0: dur(Math.abs(d)), p1: d > 0 ? tt("sched.4ff5c9") : tt("sched.17d70d") }));
      }
      if (early) lines.push(tt("sched.ec6aed", { p0: dur(plannedStop! - iv.end!) }));
      if (iv.end !== null && plannedStop !== null && iv.end - plannedStop > 60000) lines.push(tt("sched.700ecf", { p0: dur(iv.end - plannedStop) }));
      const el = document.createElement("div");
      el.dataset.role = "run-bar";
      el.style.cssText =
        `position:absolute;top:${laneTop}px;height:5px;left:${pos.left}%;width:${pos.width}%;` +
        `background:${color};border-radius:0;z-index:1;`;
      el.title = lines.join("\n");
      track.appendChild(el);
      if (early) {
        // Schraffiert: die geplante, aber nicht gelaufene Restzeit.
        const miss = place(iv.end!, plannedStop!);
        if (miss) {
          const gap = document.createElement("div");
          gap.dataset.role = "run-missed";
          gap.style.cssText =
            `position:absolute;top:${laneTop}px;height:5px;left:${miss.left}%;width:${miss.width}%;` +
            "background-image:repeating-linear-gradient(45deg, var(--omp-warning, #e0a030) 0 2px, transparent 2px 5px);" +
            "opacity:0.6;border-radius:0;z-index:1;";
          gap.title = el.title;
          track.appendChild(gap);
        }
      }
    }
  }

  #renderWorkflowRow(wf: Workflow, dates: Date[], totalMinutes: number): HTMLElement {
    const row = document.createElement("div");
    row.style.cssText = `display:flex;align-items:stretch;height:${ROW_HEIGHT_PX}px;`;

    const label = document.createElement("div");
    label.style.cssText =
      "width:140px;flex:0 0 140px;font-size:12px;padding-right:6px;display:flex;align-items:center;" +
      "gap:4px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;";
    label.title = wf.name;
    const labelText = document.createElement("span");
    labelText.style.cssText = "flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;";
    labelText.textContent = wf.name;
    label.appendChild(labelText);
    row.appendChild(label);

    const track = document.createElement("div");
    track.style.cssText =
      "position:relative;flex:1;background:rgba(255,255,255,0.03);" +
      "border-top:1px solid rgba(255,255,255,0.06);";
    track.dataset.role = "schedule-track";
    track.style.touchAction = "none";

    // Tagestrenner (nur optisch, bei Tag-Ansicht ein einziges Segment).
    dates.forEach((_, i) => {
      if (i === 0) return;
      const sep = document.createElement("div");
      sep.style.cssText =
        `position:absolute;top:0;bottom:0;left:${(i / dates.length) * 100}%;` +
        `width:1px;background:rgba(255,255,255,0.1);`;
      sep.dataset.sep = "1";
      track.appendChild(sep);
    });
    this.#addNowMarker(track, dates, totalMinutes, new Date());
    track.title = tt("sched.05f798");
    track.addEventListener("pointerdown", (ev) => this.#startCreateDrag(ev, track, wf, dates, totalMinutes));

    const schedules = wf.definition.schedules ?? [];
    for (const bar of buildBarsForDates(schedules, dates)) {
      track.appendChild(this.#renderBar(wf, bar, dates.length, totalMinutes));
    }
    this.#renderRunLane(track, wf, dates, totalMinutes);

    const addBtn = document.createElement("button");
    addBtn.textContent = "+";
    addBtn.title = tt("sched.162657");
    // In der Namensspalte statt auf der Zeitspur: dort lag der Knopf über den
    // Balken (und deren Löschen-Knopf), wenn sie bis zum rechten Rand reichen.
    addBtn.style.cssText = "flex:0 0 auto;font-size:10px;cursor:pointer;opacity:0.6;padding:1px 5px;";
    addBtn.addEventListener("click", (ev) => {
      ev.stopPropagation();
      this.#openAddMenu(wf, addBtn);
    });
    label.appendChild(addBtn);

    row.appendChild(track);
    return row;
  }

  #openAddMenu(wf: Workflow, anchor: HTMLElement) {
    const existing = this.querySelector('[data-role="add-menu"]');
    if (existing) existing.remove();

    const menu = document.createElement("div");
    menu.dataset.role = "add-menu";
    menu.className = "omp-popover";
    menu.style.cssText = "position:absolute;padding:4px;z-index:10;display:flex;flex-direction:column;gap:2px;";
    const rect = anchor.getBoundingClientRect();
    const hostRect = this.getBoundingClientRect();
    // Der Knopf sitzt in der Namensspalte links: Menü linksbündig darunter.
    menu.style.left = `${Math.max(0, rect.left - hostRect.left)}px`;
    menu.style.top = `${rect.bottom - hostRect.top + 2}px`;

    (["daily", "weekly", "once"] as const).forEach((kind) => {
      const opt = document.createElement("button");
      opt.textContent = KIND_LABELS[kind];
      opt.style.cssText = "cursor:pointer;text-align:left;";
      opt.addEventListener("click", () => {
        menu.remove();
        this.#addSchedulePair(wf, kind);
      });
      menu.appendChild(opt);
    });

    this.appendChild(menu);
    const closeOnOutside = (ev: MouseEvent) => {
      if (!menu.contains(ev.target as Node)) {
        menu.remove();
        document.removeEventListener("pointerdown", closeOnOutside, true);
      }
    };
    window.setTimeout(() => document.addEventListener("pointerdown", closeOnOutside, true), 0);
  }

  #renderBar(wf: Workflow, bar: Bar, dateCount: number, totalMinutes: number): HTMLElement {
    const startAbs = bar.start ? bar.start.dateIndex * DAY_MINUTES + bar.start.minutes : undefined;
    const stopAbs = bar.stop ? bar.stop.dateIndex * DAY_MINUTES + bar.stop.minutes : undefined;
    const fullLeft = startAbs ?? (stopAbs ?? 0) - MIN_DURATION_MINUTES;
    const fullRight = stopAbs ?? (startAbs ?? 0) + MIN_DURATION_MINUTES;
    // Über die Ränder der Ansicht hinausreichende Balken (Tageswechsel) am
    // Rand beschneiden und dort mit einem Pfeil als "geht weiter" markieren.
    const left = Math.max(0, fullLeft);
    const right = Math.min(totalMinutes, fullRight);
    const contLeft = fullLeft < 0;
    const contRight = fullRight > totalMinutes;
    // Tageswechsel innerhalb des Balkens (Stop an einem späteren Tag als Start).
    const dayShift = bar.start && bar.stop ? bar.stop.dateIndex - bar.start.dateIndex : 0;
    // Ziehen geht bei jedem Balken, auch bei solchen über Mitternacht oder über den Rand des Ausschnitts hinaus (Nutzerfund
    // 2026-11-12: ein über Mitternacht geschobener Event ließ sich nicht mehr bewegen). Gerechnet wird mit der vollen, unbeschnittenen
    // Lage (fullLeft/fullRight); Anfasser gibt es nur an echten Rändern (nicht am abgeschnittenen Rand).
    const draggable = true;

    const el = document.createElement("div");
    const isPartial = !bar.start || !bar.stop;
    el.dataset.role = "bar";
    if (contLeft || contRight || dayShift > 0) el.dataset.overnight = "1";
    el.style.cssText =
      `position:absolute;top:${(ROW_HEIGHT_PX - BAR_HEIGHT_PX) / 2}px;height:${BAR_HEIGHT_PX}px;` +
      `left:${(left / totalMinutes) * 100}%;width:${((right - left) / totalMinutes) * 100}%;` +
      `background:${isPartial ? "rgba(224,160,32,0.55)" : "rgba(91,155,213,0.7)"};` +
      `border:1px solid ${isPartial ? "var(--omp-cue)" : "var(--omp-info)"};border-radius:0;cursor:${draggable ? "grab" : "pointer"};` +
      (contLeft ? "border-left-style:dashed;border-top-left-radius:0;border-bottom-left-radius:0;" : "") +
      (contRight ? "border-right-style:dashed;border-top-right-radius:0;border-bottom-right-radius:0;" : "") +
      "box-sizing:border-box;display:flex;align-items:center;justify-content:center;overflow:hidden;";
    const dayTag = (n: number) => (n > 0 ? ` (+${n})` : n < 0 ? ` (${n})` : "");
    el.title =
      (bar.start ? tt("sched.71a8aa", { p0: fmtMinutes(bar.start.minutes) }) : tt("sched.9ed479")) +
      " – " +
      (bar.stop ? tt("sched.c1e806", { p0: fmtMinutes(bar.stop.minutes) }) : tt("sched.a3a320")) +
      (dayShift > 0 ? ` ${dayTag(dayShift)}` : "");
    // Ressourcen-Engpass in der Laufzeit dieses Balkens? (roter Rand + Grund)
    const over = this.#wfOver.get(wf.id);
    if (over && right > left) {
      const from = Math.floor(left / SNAP_MINUTES);
      const to = Math.ceil(right / SNAP_MINUTES);
      const reasons = new Set<string>();
      for (let i = from; i < to; i++) for (const r of over.get(i) ?? []) reasons.add(r);
      if (reasons.size > 0) {
        el.style.borderColor = "var(--omp-error, #e55)";
        el.style.boxShadow = "0 0 0 1px var(--omp-error, #e55)";
        el.title += tt("y.resBottleneck", { p0: [...reasons].join(" · ") });
      }
    }

    const timeLabel = document.createElement("span");
    timeLabel.style.cssText = "font-size:9px;color:var(--omp-text);pointer-events:none;white-space:nowrap;";
    timeLabel.textContent =
      (contLeft ? "◀ " : "") +
      `${bar.start ? fmtMinutes(bar.start.minutes) : "?"}–${bar.stop ? fmtMinutes(bar.stop.minutes) : "?"}${dayShift > 0 ? ` +${dayShift}` : ""}` +
      (contRight ? " ▶" : "");
    el.appendChild(timeLabel);

    // Touch-Fund 2026-09-07: `display:none` bis `pointerenter` machte den
    // Button auf Touch-Geräten unerreichbar — dort feuert `pointerenter`
    // (falls überhaupt) nicht zuverlässig vor einem Tap, der Button blieb
    // unsichtbar genau dort, wo der Finger ihn treffen müsste. Jetzt immer
    // im DOM/klickbar, nur die Deckkraft ändert sich auf Hover (Maus) —
    // dieselbe "dezent, außer man braucht es"-Absicht ohne den Touch-Bruch.
    const delBtn = document.createElement("span");
    delBtn.textContent = "×";
    delBtn.style.cssText =
      "position:absolute;right:1px;top:-1px;font-size:11px;color:var(--omp-text);cursor:pointer;opacity:0.6;" +
      "background:rgba(0,0,0,0.4);border-radius:0;padding:0 3px;line-height:1.3;transition:opacity 0.1s;";
    delBtn.addEventListener("pointerdown", (ev) => ev.stopPropagation());
    delBtn.addEventListener("click", (ev) => {
      ev.stopPropagation();
      const ids = [bar.start?.schedule.id, bar.stop?.schedule.id].filter((id): id is string => !!id);
      this.#deleteSchedules(wf, ids);
    });
    el.appendChild(delBtn);
    // „Jetzt beenden“ nur an dem Balken, der gerade läuft (Workflow gestartet und jetzt innerhalb des Balkens).
    if (wf.status === "started" || wf.status === "starting") {
      const nowD = new Date();
      const dates = this.#visibleDates();
      const di = dates.findIndex((d) => d.toDateString() === nowD.toDateString());
      const nowAbs = di * DAY_MINUTES + nowD.getHours() * 60 + nowD.getMinutes();
      if (di >= 0 && nowAbs >= fullLeft && nowAbs <= fullRight) {
        const stopBtn = document.createElement("span");
        stopBtn.dataset.role = "stop-now";
        stopBtn.textContent = "■";
        stopBtn.title = tt("sched.stopNow");
        stopBtn.style.cssText =
          "position:absolute;left:1px;top:-1px;font-size:11px;color:var(--omp-error,#ef5350);cursor:pointer;" +
          "background:rgba(0,0,0,0.5);border-radius:0;padding:0 3px;line-height:1.3;";
        stopBtn.addEventListener("pointerdown", (ev) => ev.stopPropagation());
        stopBtn.addEventListener("click", (ev) => {
          ev.stopPropagation();
          void this.#stopNow(wf);
        });
        el.appendChild(stopBtn);
      }
    }
    el.addEventListener("pointerenter", () => (delBtn.style.opacity = "1"));
    el.addEventListener("pointerleave", () => (delBtn.style.opacity = "0.6"));

    // Mauszeiger: an den Rändern (Anfang/Ende verschieben) ein Pfeil links-rechts, in der Mitte (ganzen Balken verschieben) die Hand.
    // Nur im Ruhezustand; während des Ziehens setzt #startDrag den Zeiger selbst.
    if (draggable) {
      el.addEventListener("pointermove", (ev) => {
        if (this.#dragging) return;
        el.style.cursor = barCursor(el, ev.clientX, !!bar.start && !contLeft, !!bar.stop && !contRight);
      });
    }
    el.addEventListener("pointerdown", (ev) => {
      if (draggable) this.#startDrag(ev, el, wf, bar, dateCount, totalMinutes, fullLeft, fullRight, contLeft, contRight);
      else ev.stopPropagation(); // sonst startet das Neu-Ziehen der Spur unter dem Balken
    });
    // Doppelklick: exakte HH:MM-Eingabe wie im alten Formular
    // (workflows-view.ts #renderScheduleRow) — Ziehen ist ungenau
    // (30-Min-Snapping), für exakte Zeiten bleibt das Tippen die
    // verlässlichere Alternative (Nutzerfund 2026-07-27).
    el.addEventListener("dblclick", (ev) => {
      ev.stopPropagation();
      this.#openTimeEditor(wf, bar, el);
    });

    return el;
  }

  #openTimeEditor(wf: Workflow, bar: Bar, anchor: HTMLElement) {
    this.querySelector('[data-role="add-menu"]')?.remove();
    this.querySelector('[data-role="time-editor"]')?.remove();

    const panel = document.createElement("div");
    panel.dataset.role = "time-editor";
    panel.className = "omp-popover";
    panel.style.cssText = "position:absolute;padding:6px;z-index:10;display:flex;flex-direction:column;gap:4px;";
    const rect = anchor.getBoundingClientRect();
    const hostRect = this.getBoundingClientRect();
    panel.style.left = `${Math.min(Math.max(0, rect.left - hostRect.left), hostRect.width - 160)}px`;
    panel.style.top = `${rect.bottom - hostRect.top + this.scrollTop + 2}px`;

    // Lokale, veränderbare Kopie: Änderungen wirken erst mit "OK" (ein PUT),
    // "Abbrechen", Escape oder ein Klick daneben verwerfen sie — ein
    // Zwischen-Poll kollidiert so auch nicht mit einer halb bearbeiteten
    // Referenz.
    const schedules = (wf.definition.schedules ?? []).map((s) => ({ ...s }));

    const addRow = (label: string, inst: Instance | undefined) => {
      if (!inst) return;
      const target = schedules.find((s) => s.id === inst.schedule.id);
      if (!target) return;

      const row = document.createElement("div");
      row.style.cssText = "display:flex;align-items:center;gap:4px;";
      const lbl = document.createElement("span");
      lbl.textContent = label;
      lbl.style.cssText = "color:var(--omp-text-dim);width:32px;";
      row.appendChild(lbl);

      if (target.kind === "weekly") {
        const weekdaySelect = document.createElement("select");
        WEEKDAY_LABELS.forEach((wd, idx) => {
          const opt = document.createElement("option");
          opt.value = String(idx);
          opt.textContent = wd;
          if (target.weekday === idx) opt.selected = true;
          weekdaySelect.appendChild(opt);
        });
        weekdaySelect.addEventListener("change", () => {
          target.weekday = Number(weekdaySelect.value);
        });
        row.appendChild(weekdaySelect);
      }

      if (target.kind === "once") {
        const dt = document.createElement("input");
        dt.type = "datetime-local";
        dt.value = target.at ? toDatetimeLocalValue(target.at) : "";
        dt.addEventListener("change", () => {
          target.at = dt.value ? new Date(dt.value).toISOString() : undefined;
        });
        row.appendChild(dt);
      } else {
        const time = document.createElement("input");
        time.type = "time";
        time.value = target.timeOfDay ?? "";
        time.addEventListener("change", () => {
          target.timeOfDay = time.value || undefined;
        });
        row.appendChild(time);
      }

      panel.appendChild(row);
    };

    addRow(tt("sched.a6122a"), bar.start);
    addRow(tt("sched.11a755"), bar.stop);
    const startEntry = schedules.find((x) => x.id === bar.start?.schedule.id);
    const ccRow = startEntry ? this.#costCenterRow(startEntry) : null;
    if (ccRow) panel.appendChild(ccRow);

    const close = () => {
      document.removeEventListener("pointerdown", closeOnOutside, true);
      panel.removeEventListener("keydown", onKey);
      this.#closePopover(panel);
    };
    const commit = () => {
      // Die Eingabefelder melden "change" erst beim Verlassen — Enter im Feld
      // kommt davor an, deshalb Werte hier nicht aus dem Modell, sondern über
      // ein erzwungenes change-Ereignis übernehmen.
      panel.querySelectorAll("input,select").forEach((el) => el.dispatchEvent(new Event("change")));
      close();
      void this.#persist(wf, schedules);
    };
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === "Enter") {
        ev.preventDefault();
        commit();
      } else if (ev.key === "Escape") {
        ev.preventDefault();
        close();
      }
    };
    const buttons = document.createElement("div");
    buttons.style.cssText = "display:flex;justify-content:flex-end;gap:6px;margin-top:2px;";
    const cancelBtn = document.createElement("button");
    cancelBtn.dataset.role = "time-editor-cancel";
    cancelBtn.textContent = tt("kit.cancel");
    cancelBtn.style.cursor = "pointer";
    cancelBtn.addEventListener("click", close);
    const okBtn = document.createElement("button");
    okBtn.dataset.role = "time-editor-ok";
    okBtn.textContent = tt("sched.editOk");
    okBtn.className = "omp-btn-primary";
    okBtn.style.cursor = "pointer";
    okBtn.addEventListener("click", commit);
    buttons.append(cancelBtn, okBtn);
    panel.appendChild(buttons);
    panel.addEventListener("keydown", onKey);

    this.appendChild(panel);
    const closeOnOutside = (ev: MouseEvent) => {
      if (!panel.contains(ev.target as Node)) close(); // Klick daneben = Abbrechen
    };
    window.setTimeout(() => document.addEventListener("pointerdown", closeOnOutside, true), 0);
  }

  #startDrag(
    ev: PointerEvent,
    el: HTMLElement,
    wf: Workflow,
    bar: Bar,
    dateCount: number,
    totalMinutes: number,
    originalLeft: number,
    originalRight: number,
    contLeft: boolean,
    contRight: boolean,
  ) {
    const track = el.parentElement;
    if (!track) return;
    ev.preventDefault();
    ev.stopPropagation();

    const trackRect = track.getBoundingClientRect();
    const elRect = el.getBoundingClientRect();
    const offsetInBarPx = ev.clientX - elRect.left;
    const mode: DragMode =
      offsetInBarPx <= EDGE_PX && bar.start && !contLeft
        ? "resize-start"
        : elRect.right - ev.clientX <= EDGE_PX && bar.stop && !contRight
          ? "resize-stop"
          : "move";

    // "daily" darf beim Ziehen den Tag nicht wechseln (gilt für jeden
    // Tag identisch, ein Tageswechsel wäre bedeutungslos) — auf das
    // Ursprungs-Tagessegment geklemmt, nur die Uhrzeit ändert sich.
    const lockedDateIndex = bar.start?.schedule.kind === "daily" ? Math.floor(originalLeft / DAY_MINUTES) : null;

    this.#dragging = true;
    el.style.cursor = mode === "move" ? "grabbing" : "ew-resize";
    el.setPointerCapture(ev.pointerId);

    // Früheste erlaubte Lage ist „jetzt“: nichts darf in die Vergangenheit verschoben werden. Liegt ein Rand schon davor (laufender oder
    // vergangener Balken), darf er nur nicht noch früher werden. Liegt „jetzt“ links vom sichtbaren Ausschnitt, gilt keine Grenze;
    // liegt der Ausschnitt ganz in der Vergangenheit, bleibt jeder Rand mindestens da, wo er ist.
    const nowAbs = this.#nowAbsMinutes();
    const floorFor = (original: number) => dragFloor(original, nowAbs);
    const minStart = floorFor(originalLeft);
    const minStop = floorFor(originalRight);

    const pxPerMinute = trackRect.width / totalMinutes;
    let currentLeft = originalLeft;
    let currentRight = originalRight;

    const clampToLockedDay = (abs: number): number => {
      if (lockedDateIndex === null) return Math.max(0, Math.min(totalMinutes, abs));
      const dayStart = lockedDateIndex * DAY_MINUTES;
      return Math.max(dayStart, Math.min(dayStart + DAY_MINUTES, abs));
    };

    const onMove = (moveEv: PointerEvent) => {
      const deltaMinutes = snap((moveEv.clientX - ev.clientX) / pxPerMinute);
      if (mode === "move") {
        const duration = originalRight - originalLeft;
        // Der Start bleibt im sichtbaren Ausschnitt bzw. (bei "daily") im Ursprungstag, das ENDE darf hinter Mitternacht oder hinter den
        // Ausschnitt fallen — dann liegt der Stop am Folgetag (Nutzerwunsch 2026-11-12). Ein Balken, der schon vor dem Ausschnitt
        // beginnt (Fortsetzung vom Vortag), darf mit seinem Start auch links davon bleiben.
        const dayLo = lockedDateIndex === null ? Number.NEGATIVE_INFINITY : lockedDateIndex * DAY_MINUTES;
        const latestStart = lockedDateIndex === null ? totalMinutes - SNAP_MINUTES : lockedDateIndex * DAY_MINUTES + DAY_MINUTES - SNAP_MINUTES;
        let newLeft = Math.max(originalLeft + deltaMinutes, minStart, dayLo);
        newLeft = Math.min(newLeft, latestStart);
        currentLeft = newLeft;
        currentRight = newLeft + duration;
      } else if (mode === "resize-start") {
        currentLeft = Math.min(Math.max(clampToLockedDay(originalLeft + deltaMinutes), minStart), originalRight - MIN_DURATION_MINUTES);
      } else {
        currentRight = Math.max(clampToLockedDay(originalRight + deltaMinutes), originalLeft + MIN_DURATION_MINUTES, minStop);
      }
      // Beschnitten an den Rändern des Ausschnitts; dort wie sonst bei Balken über Tageswechsel gestrichelter, offener Rand.
      const shownL = Math.max(0, currentLeft);
      const shownR = Math.min(totalMinutes, currentRight);
      el.style.left = `${(shownL / totalMinutes) * 100}%`;
      el.style.width = `${(Math.max(0, shownR - shownL) / totalMinutes) * 100}%`;
      el.style.borderLeftStyle = currentLeft < 0 ? "dashed" : "solid";
      el.style.borderRightStyle = currentRight > totalMinutes ? "dashed" : "solid";
      // Live-Vorschau der Ressourcen für die neue Position.
      this.#preview = { wfId: wf.id, schedules: this.#dragSchedules(wf, bar, currentLeft, currentRight, mode) };
      this.#repaintResources();
    };

    const onUp = (upEv: PointerEvent) => {
      el.removeEventListener("pointermove", onMove);
      el.removeEventListener("pointerup", onUp);
      el.removeEventListener("pointercancel", onUp);
      el.style.cursor = barCursor(el, upEv.clientX, !!bar.start && !contLeft, !!bar.stop && !contRight);
      this.#dragging = false;
      this.#preview = null;
      // Ein reiner Klick (auch die zwei Klicks eines Doppelklicks für
      // #openTimeEditor) darf keine unnötige PUT auslösen — nur
      // speichern, wenn sich tatsächlich etwas verschoben hat.
      if (currentLeft !== originalLeft || currentRight !== originalRight) {
        const next = this.#dragSchedules(wf, bar, currentLeft, currentRight, mode);
        void this.#confirmMove(wf, next, currentLeft, currentRight, originalLeft, originalRight);
      } else {
        this.#repaintResources();
      }
    };

    el.addEventListener("pointermove", onMove);
    el.addEventListener("pointerup", onUp);
    el.addEventListener("pointercancel", onUp);
  }

  // „Jetzt“ in Minuten ab Mitternacht des ersten sichtbaren Tags (wie die Balken-Koordinaten); negativ, wenn der Ausschnitt in der
  // Zukunft liegt, größer als der Ausschnitt, wenn er in der Vergangenheit liegt. Kalendertage gezählt (Sommerzeit-fest).
  #nowAbsMinutes(): number {
    const first = this.#visibleDates()[0] ?? new Date();
    const now = new Date();
    const dayDiff = Math.round((startOfDay(now).getTime() - startOfDay(first).getTime()) / 86_400_000);
    return dayDiff * DAY_MINUTES + now.getHours() * 60 + now.getMinutes();
  }

  // Abfrage nach dem Ziehen (Verschieben/Verlängern/Verkürzen): zeigt alte und neue Zeit samt neu entstehender Engpässe;
  // erst „Übernehmen“ speichert, sonst springt der Balken zurück.
  async #confirmMove(wf: Workflow, next: Schedule[], newL: number, newR: number, oldL: number, oldR: number) {
    const span = (l: number, r: number) => `${fmtMinutes(((l % DAY_MINUTES) + DAY_MINUTES) % DAY_MINUTES)}–${fmtMinutes(((r % DAY_MINUTES) + DAY_MINUTES) % DAY_MINUTES)}`;
    const kind = newL === oldL ? tt("sched.mv.extend") : newR === oldR ? tt("sched.mv.start") : tt("sched.mv.move");
    const parts = this.#newBottleneckParts(wf, next);
    let msg = tt("sched.mv.confirm", { p0: wf.name, p1: kind, p2: span(oldL, oldR), p3: span(newL, newR) });
    if (parts.length) msg += "\n\n" + tt("sched.48bff0", { p0: parts.join(" · ") });
    if (await confirmDialog(msg, { confirmLabel: tt("sched.mv.ok") })) await this.#persist(wf, next);
    else await this.#poll();
  }

  // „Jetzt beenden“: der laufende Workflow wird sofort gestoppt (ohne Zeitplan zu ändern).
  async #stopNow(wf: Workflow) {
    if (!(await confirmDialog(tt("sched.stopNow.confirm", { p0: wf.name }), { confirmLabel: tt("sched.stopNow") }))) return;
    try {
      const res = await apiFetch(`/api/v1/workflows/${wf.id}/stop`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ confirm: true }),
      });
      if (!res.ok) showToast(tt("sched.616d9c", { p0: await res.text() }));
    } catch (err) {
      showToast(tt("sched.616d9c", { p0: err }));
    }
    await this.#poll();
  }

  // Liefert die Zeitpläne des Workflows mit der gezogenen Position
  // (start und/oder stop verschoben) — OHNE zu speichern; #startDrag nutzt
  // das für die Live-Vorschau der Ressourcen und speichert erst beim
  // Loslassen. dateIndex/weekday werden aus der absoluten Minute
  // (Tag*1440+Minute) zurückgerechnet — bei "weekly" ändert ein Tageswechsel
  // während des Ziehens (nur in der Wochenansicht möglich) also tatsächlich
  // den Wochentag, bei "once" das Datum, bei "daily" bleibt der Tag dank
  // lockedDateIndex ohnehin unverändert (s. #startDrag).
  #dragSchedules(wf: Workflow, bar: Bar, left: number, right: number, mode: DragMode): Schedule[] {
    const dates = this.#visibleDates();
    const schedules = (wf.definition.schedules ?? []).map((s) => ({ ...s }));

    const applyTo = (inst: Instance | undefined, absMinutes: number) => {
      if (!inst) return;
      // Tagesversatz ab dem ersten sichtbaren Tag, auch davor und dahinter (Ende nach Mitternacht des letzten Tags, Start am Vortag):
      // der Tag wird per Kalenderrechnung gezählt statt auf einen sichtbaren Tag zu klemmen.
      const dayOffset = Math.floor(absMinutes / DAY_MINUTES); // auch negativ: Vortag des ersten sichtbaren Tags
      const minutesOfDay = absMinutes - dayOffset * DAY_MINUTES;
      const target = schedules.find((s) => s.id === inst.schedule.id);
      if (!target) return;
      const date = addDays(dates[0], dayOffset);
      if (target.kind === "once") {
        const at = new Date(date);
        at.setHours(0, minutesOfDay, 0, 0);
        target.at = at.toISOString();
      } else {
        target.timeOfDay = fmtMinutes(minutesOfDay);
        if (target.kind === "weekly") target.weekday = date.getDay();
      }
    };

    if (mode === "resize-start") applyTo(bar.start, left);
    else if (mode === "resize-stop") applyTo(bar.stop, right);
    else {
      applyTo(bar.start, left);
      applyTo(bar.stop, right);
    }
    return schedules;
  }

  // Engpässe, die die neuen Zeitpläne erzeugen und die es vorher nicht gab.
  #newBottleneckParts(wf: Workflow, next: Schedule[]): string[] {
    const model = this.#model;
    if (!model) return [];
    const dates = this.#visibleDates();
    const before = this.#computeTimeline(dates, null);
    const after = this.#computeTimeline(dates, { wfId: wf.id, schedules: next });
    if (!before || !after) return [];
    const key = (b: { laneId: string; slotIndex: number }) => `${b.laneId}#${b.slotIndex}`;
    const had = new Set(findBottlenecks(model, before).map(key));
    const fresh = findBottlenecks(model, after).filter((b) => !had.has(key(b)));
    const laneLabel = (id: string) => (id === AUTO_LANE ? tt("sched.880a4f") : model.hosts.find((h) => h.id === id)?.label ?? id);
    const parts = fresh.slice(0, 3).map((b) => `${laneLabel(b.laneId)} ${this.#slotLabel(dates, b.slotIndex)} (${b.what.join(", ")})`);
    if (fresh.length > 3) parts.push(`… (+${fresh.length - 3})`);
    return parts;
  }

  // Warnt beim Loslassen, wenn die neuen Zeitpläne Engpässe erzeugen, die es
  // vorher nicht gab (der Nutzer entscheidet — gespeichert wird trotzdem).
  #warnNewBottlenecks(wf: Workflow, next: Schedule[]) {
    const parts = this.#newBottleneckParts(wf, next);
    if (parts.length > 0) showToast(tt("sched.48bff0", { p0: parts.join(" · ") }));
  }

  // Kostenstellen/Produktionsnummern der Abrechnung; leer, wenn das Modul aus ist.
  #costCenters: { id: string; number: string; name: string; active: boolean }[] = [];

  async #loadCostCenters() {
    try {
      const r = await apiFetch("/api/v1/billing/cost-centers");
      if (r.ok) this.#costCenters = (await r.json()).costCenters ?? [];
    } catch { /* ohne Abrechnung kein Feld */ }
  }

  /** Auswahl für den Start-Eintrag; null, wenn es keine Nummern gibt. */
  #costCenterRow(entry: Schedule): HTMLElement | null {
    const list = this.#costCenters.filter((c) => c.active || c.id === entry.costCenterId);
    if (list.length === 0) return null;
    const row = document.createElement("label");
    row.style.cssText = "display:flex;align-items:center;gap:6px;font-size:12px;";
    const label = document.createElement("span");
    label.style.cssText = "color:var(--omp-text-dim);flex:0 0 76px;";
    label.textContent = tt("sched.costCenter");
    const sel = document.createElement("select");
    sel.dataset.role = "cost-center";
    sel.style.cssText = "flex:1;min-width:0;";
    for (const [value, text] of [["", tt("sched.costCenterDefault")], ...list.map((c) => [c.id, `${c.number} · ${c.name}`])]) {
      const o = document.createElement("option");
      o.value = value;
      o.textContent = text;
      sel.appendChild(o);
    }
    sel.value = entry.costCenterId ?? "";
    sel.addEventListener("change", () => {
      entry.costCenterId = sel.value || undefined;
    });
    row.append(label, sel);
    return row;
  }

  // Sicherheitsabfrage vor dem Anlegen eines per Ziehen erzeugten Zeitplans:
  // zeigt Art, Start/Stop, Dauer, den Ressourcenbedarf des Workflows und
  // neu entstehende Engpässe. Erst "Anlegen" speichert (Nutzerwunsch
  // 2026-10-01); Abbrechen, Esc oder Klick daneben verwirft.
  #confirmCreate(
    wf: Workflow,
    next: Schedule[],
    info: { date: Date; startMin: number; stopMin: number },
    anchorLeftPx: number,
    anchorTopPx: number,
  ) {
    this.querySelector('[data-role="add-menu"]')?.remove();
    this.querySelector('[data-role="time-editor"]')?.remove();
    this.querySelector('[data-role="create-confirm"]')?.remove();

    const panel = document.createElement("div");
    panel.dataset.role = "create-confirm";
    panel.className = "omp-popover";
    panel.tabIndex = -1;
    panel.style.cssText =
      "position:absolute;padding:10px;z-index:20;display:flex;flex-direction:column;gap:6px;width:320px;max-width:calc(100% - 16px);box-sizing:border-box;";
    const hostRect = this.getBoundingClientRect();
    panel.style.left = `${Math.max(8, Math.min(anchorLeftPx - hostRect.left, hostRect.width - 336))}px`;
    panel.style.top = `${anchorTopPx - hostRect.top + this.scrollTop + 4}px`;

    const line = (label: string, value: string, color?: string) => {
      const row = document.createElement("div");
      row.style.cssText = "display:flex;gap:8px;font-size:12px;";
      const l = document.createElement("span");
      l.style.cssText = "color:var(--omp-text-dim);flex:0 0 76px;";
      l.textContent = label;
      const v = document.createElement("span");
      v.style.cssText = `flex:1;${color ? `color:${color};` : ""}`;
      v.textContent = value;
      row.append(l, v);
      panel.appendChild(row);
    };

    const title = document.createElement("div");
    title.style.cssText = "font-weight:600;";
    title.textContent = tt("sched.4c2f74", { p0: wf.name });
    panel.appendChild(title);

    const kind = this.#newKind;
    const art = kind === "once"
      ? tt("sched.9c3ca2", { p0: fmtDayLabel(info.date) })
      : kind === "daily"
      ? tt("sched.045d26")
      : tt("sched.e50e76", { p0: WEEKDAY_LABELS[info.date.getDay()] });
    line("Art", art);
    line(tt("sched.a6122a"), fmtMinutes(info.startMin));
    const stopLabel = fmtMinutes(info.stopMin) + (kind !== "once" && info.stopMin >= DAY_MINUTES ? tt("sched.9a6ec4") : "");
    line(tt("sched.11a755"), stopLabel);
    const dur = info.stopMin - info.startMin;
    line(tt("sched.5daac8"), `${Math.floor(dur / 60) > 0 ? `${Math.floor(dur / 60)} h ` : ""}${dur % 60 > 0 || dur < 60 ? `${dur % 60} min` : ""}`.trim());

    const d = workflowDemand(this.#model, wf.id);
    if (d && d.roles > 0) {
      const parts: string[] = [];
      if (d.cpuCores > 0) parts.push(`CPU ${fmtCores(d.cpuCores)} Kerne`);
      if (d.rssBytes > 0) parts.push(`RAM ${fmtBytes(d.rssBytes)}`);
      if (d.netRxMbps > 0 || d.netTxMbps > 0) {
        parts.push(tt("sched.d86ee9", { p0: d.netRxMbps > 0 ? "Rx " + fmtMbps(d.netRxMbps) : "", p1: d.netRxMbps > 0 && d.netTxMbps > 0 ? " / " : "", p2: d.netTxMbps > 0 ? "Tx " + fmtMbps(d.netTxMbps) : "" }));
      }
      if (d.gpuPercent > 0) parts.push(`GPU ${Math.round(d.gpuPercent)} %`);
      if (d.gpuMemBytes > 0) parts.push(`VRAM ${fmtBytes(d.gpuMemBytes)}`);
      line(tt("sched.b61145"), parts.length > 0 ? parts.join(" · ") : "unbekannt");
      if (d.unknownRoles > 0) {
        line("", tt("sched.ab1867", { p0: d.unknownRoles, p1: d.roles }), "var(--omp-warning, #d9a400)");
      }
    }
    const fresh = this.#newBottleneckParts(wf, next);
    if (fresh.length > 0) line(tt("sched.f7d87d"), `⚠ ${fresh.join(" · ")}`, "var(--omp-error, #e55)");
    else if (this.#model) line(tt("sched.f7d87d"), tt("sched.ba0c15"), "var(--omp-success, #5cb85c)");

    // Die neu angelegten Einträge hängen am Ende von `next`.
    const added = next.slice((wf.definition.schedules ?? []).length).find((x) => x.action === "start");
    const ccRow = added ? this.#costCenterRow(added) : null;
    if (ccRow) panel.appendChild(ccRow);

    const btnRow = document.createElement("div");
    btnRow.style.cssText = "display:flex;gap:6px;justify-content:flex-end;margin-top:4px;";
    const cancel = document.createElement("button");
    cancel.textContent = tt("sched.4b9727");
    const ok = document.createElement("button");
    ok.textContent = tt("sched.6212ff");
    ok.className = "omp-btn-primary";
    btnRow.append(cancel, ok);
    panel.appendChild(btnRow);

    let closed = false;
    const finish = (save: boolean) => {
      if (closed) return;
      closed = true;
      document.removeEventListener("pointerdown", onOutside, true);
      this.#preview = null;
      this.#closePopover(panel);
      this.#repaintResources();
      if (save) void this.#persist(wf, next);
    };
    const onOutside = (ev: Event) => {
      if (!panel.contains(ev.target as Node)) finish(false);
    };
    cancel.addEventListener("click", () => finish(false));
    ok.addEventListener("click", () => finish(true));
    panel.addEventListener("keydown", (ev) => {
      if (ev.key === "Escape") finish(false);
      else if (ev.key === "Enter" && (ev.target as HTMLElement).tagName !== "SELECT") finish(true);
    });

    // Vorschau der Auswirkung bleibt in den Ressourcen-Streifen sichtbar.
    this.#preview = { wfId: wf.id, schedules: next };
    this.#repaintResources();
    this.appendChild(panel);
    ok.focus();
    window.setTimeout(() => document.addEventListener("pointerdown", onOutside, true), 0);
  }

  // Ziehen auf leerer Fläche einer Workflow-Zeile legt einen neuen Zeitplan
  // (Start+Stop) an — Art laut Auswahl in der Werkzeugleiste. Auf EINEN Tag
  // begrenzt (ein Paar gehört immer zu einem Tag).
  #startCreateDrag(ev: PointerEvent, track: HTMLElement, wf: Workflow, dates: Date[], totalMinutes: number) {
    const target = ev.target as HTMLElement;
    if (ev.button !== 0 || (target !== track && !target.dataset.sep)) return;
    ev.preventDefault();
    const rect = track.getBoundingClientRect();
    const toMinute = (clientX: number) =>
      Math.max(0, Math.min(totalMinutes, snap(((clientX - rect.left) / rect.width) * totalMinutes)));
    const anchor = Math.min(toMinute(ev.clientX), totalMinutes - SNAP_MINUTES);
    const dayIdx = Math.min(dates.length - 1, Math.floor(anchor / DAY_MINUTES));
    const dayStart = dayIdx * DAY_MINUTES;
    const dayEnd = dayStart + DAY_MINUTES;

    const ghost = document.createElement("div");
    ghost.style.cssText =
      `position:absolute;top:${(ROW_HEIGHT_PX - BAR_HEIGHT_PX) / 2}px;height:${BAR_HEIGHT_PX}px;` +
      "background:rgba(91,155,213,0.35);border:1px dashed var(--omp-info);border-radius:0;pointer-events:none;box-sizing:border-box;" +
      "display:flex;align-items:center;justify-content:center;font-size:9px;color:var(--omp-text);white-space:nowrap;";
    track.appendChild(ghost);
    track.setPointerCapture(ev.pointerId);
    this.#dragging = true;

    let left = anchor;
    let right = anchor + SNAP_MINUTES;
    const draw = () => {
      ghost.style.left = `${(left / totalMinutes) * 100}%`;
      ghost.style.width = `${((right - left) / totalMinutes) * 100}%`;
      ghost.textContent = `${fmtMinutes(left - dayStart)}–${fmtMinutes(right - dayStart)}`;
    };
    draw();
    ghost.style.display = "none"; // erst bei echtem Ziehen sichtbar

    const pair = (): Schedule[] => this.#buildPair(this.#newKind, dates[dayIdx], left - dayStart, right - dayStart);
    // Ein bloßer Klick (kein Ziehen) legt NICHTS an: erst eine echte Mausbewegung
    // über die Schwelle macht aus dem Klick einen Drag.
    let moved = false;
    const onMove = (m: PointerEvent) => {
      if (!moved) {
        if (Math.abs(m.clientX - ev.clientX) < CREATE_DRAG_THRESHOLD_PX) return;
        moved = true;
        ghost.style.display = "flex";
      }
      const cur = Math.max(dayStart, Math.min(dayEnd, toMinute(m.clientX)));
      left = Math.min(anchor, cur);
      right = Math.max(anchor, cur);
      if (right - left < SNAP_MINUTES) {
        if (cur < anchor) left = Math.max(dayStart, right - SNAP_MINUTES);
        else right = Math.min(dayEnd, left + SNAP_MINUTES);
      }
      draw();
      this.#preview = { wfId: wf.id, schedules: [...(wf.definition.schedules ?? []), ...pair()] };
      this.#repaintResources();
    };
    const cleanup = () => {
      track.removeEventListener("pointermove", onMove);
      track.removeEventListener("pointerup", onUp);
      track.removeEventListener("pointercancel", onCancel);
      ghost.remove();
      this.#dragging = false;
      this.#preview = null;
    };
    const onUp = () => {
      if (!moved) {
        cleanup();
        this.#repaintResources();
        return;
      }
      const created = pair();
      cleanup();
      const next = [...(wf.definition.schedules ?? []), ...created];
      const leftPct = (left / totalMinutes) * rect.width;
      this.#confirmCreate(
        wf,
        next,
        { date: dates[dayIdx], startMin: left - dayStart, stopMin: right - dayStart },
        rect.left + leftPct,
        rect.bottom,
      );
    };
    const onCancel = () => {
      cleanup();
      this.#repaintResources();
    };
    track.addEventListener("pointermove", onMove);
    track.addEventListener("pointerup", onUp);
    track.addEventListener("pointercancel", onCancel);
  }

  #buildPair(kind: Schedule["kind"], date: Date, startMin: number, stopMin: number): Schedule[] {
    const start: Schedule = { id: randomId(), kind, action: "start" };
    const stop: Schedule = { id: randomId(), kind, action: "stop" };
    if (kind === "once") {
      const a = new Date(date);
      a.setHours(0, startMin, 0, 0);
      const b = new Date(date);
      // 24:00 = Mitternacht des Folgetags
      b.setHours(0, stopMin, 0, 0);
      start.at = a.toISOString();
      stop.at = b.toISOString();
    } else {
      // "daily"/"weekly" kennen kein 24:00 — auf 23:59 begrenzen.
      start.timeOfDay = fmtMinutes(Math.min(startMin, DAY_MINUTES - 1));
      stop.timeOfDay = fmtMinutes(Math.min(stopMin, DAY_MINUTES - 1));
      if (kind === "weekly") {
        start.weekday = date.getDay();
        stop.weekday = date.getDay();
      }
    }
    return [start, stop];
  }

  // Monat-Ansicht: reine Übersicht (kein Drag, s. Datei-Kopfkommentar) —
  // pro Workflow eine Zeile, pro Tag eine schmale Zelle, gefüllt wenn an
  // dem Tag mindestens ein Zeitplan feuert. Klick springt in die
  // Tagesansicht dieses Datums.
  #renderMonthGrid(): HTMLElement {
    const dates = this.#visibleDates();
    const wrap = document.createElement("div");
    wrap.style.cssText = "overflow-x:auto;";

    const grid = document.createElement("div");
    grid.style.cssText = `display:flex;flex-direction:column;min-width:${140 + dates.length * 20}px;`;

    const header = document.createElement("div");
    header.style.cssText = "display:flex;margin-left:140px;height:16px;";
    dates.forEach((date) => {
      const cell = document.createElement("div");
      cell.style.cssText =
        "flex:1;text-align:center;font-size:8px;color:var(--omp-text-dim);cursor:pointer;";
      cell.textContent = String(date.getDate());
      cell.title = fmtDayLabel(date);
      cell.addEventListener("click", () => {
        this.#anchorDate = date;
        this.#viewMode = "day";
        this.#render();
      });
      header.appendChild(cell);
    });
    grid.appendChild(header);

    for (const wf of this.#workflows) {
      const row = document.createElement("div");
      row.style.cssText = "display:flex;align-items:center;height:22px;";

      const label = document.createElement("div");
      label.style.cssText =
        "width:140px;flex:0 0 140px;font-size:12px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;";
      label.textContent = wf.name;
      label.title = wf.name;
      row.appendChild(label);

      const schedules = wf.definition.schedules ?? [];
      dates.forEach((date) => {
        const hasAny = schedules.some((s) => occurrenceMinutes(s, date) !== null);
        const cell = document.createElement("div");
        cell.style.cssText =
          `flex:1;height:14px;margin:0 1px;border-radius:0;cursor:pointer;` +
          `background:${hasAny ? "var(--omp-info)" : "rgba(255,255,255,0.05)"};`;
        cell.addEventListener("click", () => {
          this.#anchorDate = date;
          this.#viewMode = "day";
          this.#render();
        });
        row.appendChild(cell);
      });

      grid.appendChild(row);
    }

    // Ressourcen je Tag (ungünstigster Zeitpunkt des Tages) — ein Blick
    // über den Monat zeigt, wo Engpässe drohen und wo Platz ist.
    const timeline = this.#computeTimeline(dates, null);
    if (timeline && this.#model) grid.appendChild(this.#renderResources(dates, timeline));

    wrap.appendChild(grid);
    return wrap;
  }
}

customElements.define("omp-scheduler-view", SchedulerView);
