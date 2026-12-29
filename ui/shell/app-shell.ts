// <omp-app-shell> — Engineering-App-Chrome (END-GOAL-FEATURES.md §1.3b,
// ARCHITECTURE.md §22.1, UMSETZUNG.md K1-Teil-1). Ersetzt die zwei
// Floating-Toggle-Buttons (vormals shell.ts: buildHostsToggle/
// buildWorkflowsToggle) durch eine echte Top-Bar mit Tabs — Hosts/
// Workflows werden von Floating-Panels zu vollwertigen Ansichten
// (Kapitel-10-Entscheidung 2: "Vollansichten mit Tabs", Abweichung von
// der Dokument-Empfehlung "andockbare Panels"). Nur für die Engineering-
// Ansicht gemountet (shell.ts) — Console-Ansicht (§14) bleibt unverändert
// Vollfläche ohne jede Chrome, wie schon vor diesem Schritt.
import { startDeviceReporting } from "./client-devices.ts";
import "../graph/flow-canvas.ts";
import { createDeckToggle } from "./streamdeck/panel.ts";
import { createMidiToggle } from "./midi/panel.ts";
import type { FlowCanvas } from "../graph/flow-canvas.ts";
import "./hosts-view.ts";
import "./overview-view.ts";
import "./workflows-view.ts";
import { AgentMenu } from "./agent-panel.ts";
import { WorkflowPicker } from "./workflow-picker.ts";
import "./process-view.ts";
import "./asset-view.ts";
import "./instances-view.ts";
import "./alarm-view.ts";
import { withScrollButtons } from "./tab-scroll.ts";
import "./around-view.ts";
import "./alert-bar.ts";
import "./health-view.ts";
import "./signal-path-view.ts";
import "./scheduler-view.ts";
import "./admin-view.ts";
import "./netflows-view.ts";
import { paintConnectionPill, renderConnectionBanner, setConnectionLock, stopConnectionBanner } from "./connection-status.ts";
import { apiFetch, type ConnectionChangeDetail, type ConnectionState, connectionMonitor } from "./connection.ts";
import { whoami } from "./auth.ts";
import { showToast } from "../kit/omp-toast.ts";
import "../kit/omp-qr.ts";
import { freezeNow } from "./freeze.ts";
import { askNote } from "./note-prompt.ts";
import { getLang, type I18nKey, t, t as tt } from "./i18n.ts";
import { ensureBundle, getModules } from "./modules-registry.ts";
import { insertIndex, mainTabs, serviceOfBundle } from "./modules-logic.ts";
import { fetchAlarms } from "./alarms.ts";
import { deckSession } from "./streamdeck/session.ts";

// Kern-Tabs haben feste IDs; Modul-Tabs `mod:<modul>:<tab>` (Kapitel 36.3).
type TabId = string;

const MODULE_TAB_REFRESH_MS = 10_000;

interface TabDef {
  id: TabId;
  labelKey?: I18nKey;
  /** Beschriftung eines Modul-Tabs (aus dem Manifest, schon in der aktuellen Sprache). */
  label?: string;
  element: string;
  /** Modul-Tab: ESM-Bundle, das das Element registriert; scheitert das Laden, zeigt der Tab eine Fehlermeldung. */
  bundle?: string;
  bundleError?: string;
}

const BASE_TABS: TabDef[] = [
  { id: "flow", labelKey: "app.tab.flow", element: "omp-flow-canvas" },
  { id: "workflows", labelKey: "app.tab.workflows", element: "omp-workflows-view" },
  // Kapitel 21 Phase 6 Teil 1: Business-Prozess-Engine (Definitions/
  // Versions/Executions/HumanTasks) — disjunkt vom Workflow-Tab, s.
  // UMSETZUNG.md §6b/21.2 Namenskollisions-Entscheidung.
  { id: "process", labelKey: "app.tab.process", element: "omp-process-view" },
  // Kapitel 21 Phase 6 Teil 3: Asset/Content-Domäne (Assets/Lifecycle/
  // Metadaten/Versionen/Representations), direkt neben "Prozesse" —
  // beide Domänen gehören laut Aufgabenstellung eng zusammen.
  { id: "assets", labelKey: "app.tab.assets", element: "omp-asset-view" },
  { id: "hosts", labelKey: "app.tab.hosts", element: "omp-hosts-view" },
  // §17 Teil 2 (docs/END-GOAL-FEATURES.md, 2026-07-19): "Laufende
  // Instanzen"-Tab — baut auf Kapitel 14 (Ressourcenwerte), kein neuer
  // Backend-Konsument.
  { id: "instances", labelKey: "app.tab.instances", element: "omp-instances-view" },
  // §17 Teil 3 (docs/END-GOAL-FEATURES.md, 2026-07-17): genereller
  // Alarm-View, fünfter Tab neben Flow-Editor/Workflows/Hosts/Instanzen.
  { id: "alarms", labelKey: "app.tab.alarms", element: "omp-alarm-view" },
  // Nutzerauftrag 2026-09-14 ("BCP008 Dashboard"): systemweite Fleet-
  // Übersicht über alle BCP-008-fähigen Instanzen gleichzeitig — anders
  // als das bestehende Statuspanel im Flow-Editor (EIN Node, Nachtrag
  // 214), s. ui/shell/health-view.ts.
  { id: "health", labelKey: "app.tab.health", element: "omp-health-view" },
  // Nutzerauftrag 2026-10-07: Signalweg Quelle → Ziel über die IST-
  // Verbindungen, reine Anzeige, s. ui/shell/signal-path-view.ts.
  { id: "signal-path", labelKey: "app.tab.signalPath", element: "omp-signal-path-view" },
  // Nachtrag 97 Folgearbeit (2026-07-27): workflow-übergreifende
  // Zeitplan-Übersicht/-Bearbeitung, sichtbar für alle wie der
  // Workflows-Tab selbst — kein eigenes Client-Gating, das zugrunde
  // liegende PUT /api/v1/workflows/{id} bleibt serverseitig
  // VerbConfigure-gated (schlägt für Nutzer ohne diesen Verb einfach
  // fehl, exakt wie im bestehenden Workflow-Formular).
  { id: "scheduler", labelKey: "app.tab.scheduler", element: "omp-scheduler-view" },
];

// Kapitel 11 Teil 1 (docs/END-GOAL-FEATURES.md §11.4): eigener Tab statt
// Teil von BASE_TABS, weil er nur bei whoami().isAdmin nachträglich
// angehängt wird (admin-Verb ODER Bootstrap-Modus, s. auth_handlers.go:
// handleWhoami) — für alle anderen Nutzer bleibt die Bar unverändert.
// Startseite für Administratoren (overview-view.ts), erster Reiter und Einstieg nach der Anmeldung.
const OVERVIEW_TAB: TabDef = { id: "overview", labelKey: "app.tab.overview", element: "omp-overview-view" };

const NETFLOWS_TAB: TabDef = { id: "netflows", labelKey: "app.tab.netflows", element: "omp-netflows-view" };

const ADMIN_TAB: TabDef = { id: "admin", labelKey: "app.tab.admin", element: "omp-admin-view" };

const TAB_BUTTON_BASE =
  "border:1px solid transparent;border-radius:0;" +
  "padding:6px 10px;font-size:var(--omp-font-size-sm);font-family:var(--omp-font);cursor:pointer;white-space:nowrap;flex:0 0 auto;";

// S6 (docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md: "Workflow-Auswahl in
// der App-Bar, Flow-Editor-Filter auf die Nodes des gewählten
// Workflows — globale Sicht bleibt als 'Alle' wählbar"). Nur die für
// die Auswahl-Beschriftung gebrauchten Felder — Wire-Format identisch
// zu workflows.Workflow (orchestrator/internal/workflows/types.go).
interface WorkflowOption {
  id: string;
  name: string;
  definition: { title?: string };
}

// SSE-Ereignisse, bei denen die Workflow-Auswahl neu geladen wird
// (gleiches Muster wie ui/shell/workflows-view.ts REFRESH_EVENT_TYPES).
const WORKFLOW_REFRESH_EVENT_TYPES = new Set(["workflow.updated", "lost-events"]);

// Kleines Aufklappmenü für die App-Bar: ein Knopf, darunter eine Spalte mit den (bereits verdrahteten) Knöpfen. Schließt bei
// Klick auf einen Eintrag, Klick daneben und Esc.
function makeBarMenu(label: string, title: string, items: HTMLButtonElement[]): HTMLElement {
  const wrap = document.createElement("div");
  wrap.style.cssText = "position:relative;font-size:var(--omp-font-size-xs);";
  const btn = document.createElement("button");
  btn.type = "button";
  btn.textContent = `${label} ▾`;
  btn.title = title;
  btn.style.cssText =
    "white-space:nowrap;padding:2px 8px;border:1px solid var(--omp-border);border-radius:0;" +
    "background:var(--omp-surface-raised);color:var(--omp-text);cursor:pointer;font-size:inherit;";
  const pop = document.createElement("div");
  pop.style.cssText =
    "display:none;position:absolute;right:0;top:100%;margin-top:4px;z-index:3000;min-width:160px;flex-direction:column;gap:4px;" +
    "background:var(--omp-surface-raised,#1b2233);border:1px solid var(--omp-border);border-radius:0;" +
    "box-shadow:0 6px 24px rgba(0,0,0,.5);padding:6px;box-sizing:border-box;";
  for (const it of items) {
    it.style.width = "100%";
    it.style.textAlign = "left";
    pop.appendChild(it);
  }
  const outside = (ev: Event) => {
    if (!wrap.contains(ev.target as Node)) close();
  };
  const onKey = (ev: KeyboardEvent) => {
    if (ev.key === "Escape") close();
  };
  function close() {
    pop.style.display = "none";
    document.removeEventListener("pointerdown", outside, true);
    document.removeEventListener("keydown", onKey, true);
  }
  btn.addEventListener("click", () => {
    if (pop.style.display !== "none") return close();
    pop.style.display = "flex";
    document.addEventListener("pointerdown", outside, true);
    document.addEventListener("keydown", onKey, true);
  });
  pop.addEventListener("click", () => window.setTimeout(close, 0));
  wrap.append(btn, pop);
  return wrap;
}

class AppShell extends HTMLElement {
  #activeTab: TabId = "flow";
  #userNavigated = false;
  #isAdmin = false;
  #deckAlarmTimer: number | undefined;

  async #pollDeckAlarms() {
    try {
      const open = (await fetchAlarms()).filter((a) => !a.ack);
      const crit = open.filter((a) => a.severity === "critical").length;
      deckSession.setAlarmCount(crit, open.length - crit);
    } catch { /* Verbindung weg: letzter Stand bleibt */ }
  }

  // Stream Deck: Der Admin sieht seine App-Reiter (Übersicht, Flow-Editor, Workflows, …) in der Kopfzeile des Decks und schaltet
  // damit den Bildschirm um. Wird nach jeder Änderung der Reiterliste (Admin-Reiter, Modul-Reiter) neu veröffentlicht.
  #publishDeckNav() {
    if (!this.#isAdmin) return;
    if (this.#deckAlarmTimer === undefined) {
      this.#deckAlarmTimer = window.setInterval(() => void this.#pollDeckAlarms(), 5000);
      setTimeout(() => void this.#pollDeckAlarms(), 300);
    }
    deckSession.setNav({
      tabs: this.#tabs.map((x) => ({ id: x.id, label: x.label ?? t(x.labelKey as I18nKey) })),
      active: this.#activeTab,
      select: (id) => {
        this.#userNavigated = true;
        this.#switchTab(id as TabId);
      },
    });
  }
  #onOpenTab = (ev: Event) => {
    const { tab, adminTab, select } = (ev as CustomEvent<{ tab: string; adminTab?: string; select?: unknown }>).detail;
    // Modul-Reiter heißen `mod:<modul>:<tab>`; „mod:<modul>“ meint den ersten des Moduls.
    const target = this.#tabs.find((x) => x.id === tab || x.id.startsWith(`${tab}:`));
    if (!target) return;
    this.#userNavigated = true;
    this.#switchTab(target.id);
    if (select) (this.#contentEl.firstElementChild as (HTMLElement & { select?(s: unknown): void }) | null)?.select?.(select);
    if (adminTab) (this.#contentEl.querySelector("omp-admin-view") as (HTMLElement & { showTab(id: string): void }) | null)?.showTab(adminTab);
  };
  #tabs: TabDef[] = [...BASE_TABS];
  #lastState: ConnectionState = "connected";
  #tabsWrap!: HTMLElement;
  #loadingTabs = false;
  #moduleTabTimer = 0;
  #pillEl!: HTMLElement;
  #bannerEl!: HTMLElement;
  #contentEl!: HTMLElement;
  #onStateChange = (ev: Event) => {
    this.#applyConnectionState((ev as CustomEvent<ConnectionChangeDetail>).detail);
  };
  // S6: Auswahl lebt in der App-Bar (nicht in <omp-flow-canvas> selbst)
  // — die Kachel wird bei jedem Tab-Wechsel neu erzeugt (#switchTab
  // ersetzt sie per replaceChildren), eine dort gehaltene Auswahl ginge
  // sonst bei jedem Verlassen des Flow-Editor-Tabs verloren.
  #workflowFilter: string | null = null;
  #workflowPicker!: WorkflowPicker;
  // Bug 2: workflows-view.ts feuert dieses Event (bubbles:true) mit der
  // Workflow-ID als detail, wenn der Nutzer dort "Im Flow-Editor
  // bearbeiten" klickt. #switchTab("flow") ersetzt die Tab-Kachel
  // synchron (s. dortige Doku) — enterWorkflowEditScope() ist async und
  // wartet selbst auf frische Daten, hier reicht "fire and forget".
  #onOpenWorkflowInEditor = (ev: Event) => {
    const workflowId = (ev as CustomEvent<string>).detail;
    this.#switchTab("flow");
    const canvas = this.#contentEl.querySelector("omp-flow-canvas") as FlowCanvas | null;
    void canvas?.enterWorkflowEditScope(workflowId);
  };
  // ARCHITECTURE.md §25.1/§25.3 (UMSETZUNG.md D20): flow-canvas.ts feuert
  // dieses Event (bubbles:true), wenn der Nutzer nach einem
  // fehlgeschlagenen IS-05-Connect/Disconnect auf "Diagnose öffnen"
  // klickt — die trace_id steckt bereits im X-OMP-Trace-Id-Response-
  // Header dieses Aufrufs. Gleiches Cross-Tab-Muster wie
  // #onOpenWorkflowInEditor oben. Kein Effekt, falls der Administration-
  // Tab nie gemountet wurde (Nicht-Admin, s. #loadAdminTab) —
  // #switchTab("admin") ist dann ein No-Op, GET /api/v1/logs wäre für
  // diesen Nutzer ohnehin admin-gated abgewiesen worden.
  // Sprung in den Analyse-Arbeitsplatz (Störungsfall, „Warum?“); ohne Administrator-Recht ohne Wirkung.
  #onOpenAnalysis = (ev: Event) => {
    this.#switchTab("admin");
    const admin = this.#contentEl.querySelector("omp-admin-view") as (HTMLElement & { showAnalysis(node: string): void }) | null;
    admin?.showAnalysis((ev as CustomEvent<string>).detail);
  };
  #onViewTrace = (ev: Event) => {
    const traceId = (ev as CustomEvent<string>).detail;
    this.#switchTab("admin");
    const admin = this.#contentEl.querySelector("omp-admin-view") as (HTMLElement & { showTrace(traceId: string): void }) | null;
    admin?.showTrace(traceId);
  };
  #onSseMessage = (ev: Event) => {
    let parsed: { type: string };
    try {
      parsed = JSON.parse((ev as CustomEvent<string>).detail);
    } catch {
      return;
    }
    if (WORKFLOW_REFRESH_EVENT_TYPES.has(parsed.type)) void this.#loadWorkflowOptions();
  };

  connectedCallback() {
    this.style.cssText = "display:flex;flex-direction:column;height:100%;width:100%;box-sizing:border-box;overflow:hidden;";
    this.#buildSkeleton();
    this.#switchTab("flow");
    this.#loadAdminTab();
    void this.#loadModuleTabs();
    // Dienst-Nodes bringen ihre Tabs erst mit, wenn sie laufen: regelmäßig nachsehen statt nur beim Seitenladen.
    this.#moduleTabTimer = window.setInterval(() => void this.#loadModuleTabs(true), MODULE_TAB_REFRESH_MS);
    void this.#loadWorkflowOptions();
    // Bug 2 (2026-07-24): Einstiegspunkt vom Workflows-Tab in den
    // Flow-Editor-Bearbeiten-Modus (ui/graph/flow-canvas.ts
    // enterWorkflowEditScope) — normale bubbling CustomEvent-Zustellung
    // reicht, da keine Shadow-DOM-Grenze zwischen workflows-view.ts und
    // hier liegt (kein composed:true nötig).
    this.#contentEl.addEventListener("open-workflow-in-editor", this.#onOpenWorkflowInEditor);
    this.#contentEl.addEventListener("omp-view-trace", this.#onViewTrace);
    window.addEventListener("omp-open-analysis", this.#onOpenAnalysis);
    this.#contentEl.addEventListener("omp-open-tab", this.#onOpenTab);

    this.#lastState = connectionMonitor.state;
    connectionMonitor.addEventListener("statechange", this.#onStateChange);
    connectionMonitor.addEventListener("sse-message", this.#onSseMessage);
    connectionMonitor.start();
    startDeviceReporting();
    this.#applyConnectionState({ state: connectionMonitor.state, nextRetryAt: connectionMonitor.nextRetryAt });
  }

  // Kapitel 11 Teil 1: Administration-Tab erst nachträglich anhängen,
  // sobald whoami() zurück ist — #buildSkeleton() läuft synchron, damit
  // die restliche Bar sofort nutzbar ist (gleicher Grund wie
  // workflows-view.ts' sofortiges #render() vor dem ersten Poll).
  // Support-Zugang (Kap. 72.9): ein Streifen zeigt, dass nur gelesen wird und bis wann der Zugang gilt; Bedienelemente mit Schreibwirkung
  // (Marker) verschwinden.
  #showSupportBanner(expiresAt?: string, note?: string) {
    if (this.querySelector('[data-role="support-banner"]')) return;
    const bar = document.createElement("div");
    bar.setAttribute("data-role", "support-banner");
    bar.style.cssText =
      "flex:0 0 auto;padding:6px 16px;background:#3b3a1f;color:#f3e9a8;font-size:var(--omp-font-size-sm);font-family:var(--omp-font);text-align:center;border-bottom:1px solid var(--omp-border);";
    const until = expiresAt ? new Date(expiresAt) : undefined;
    const render = () => {
      const left = until ? Math.max(0, Math.round((until.getTime() - Date.now()) / 60000)) : 0;
      bar.textContent = t("sup.access.banner", { until: until ? until.toLocaleString() : "?", min: left }) + (note ? ` — ${note}` : "");
    };
    render();
    window.setInterval(render, 30_000);
    this.#contentEl.before(bar);
    for (const role of ["support-menu"]) {
      const el = this.querySelector<HTMLElement>(`[data-role="${role}"]`);
      if (el) el.style.display = "none";
    }
  }

  async #loadAdminTab() {
    try {
      const me = await whoami();
      if (me.support) this.#showSupportBanner(me.supportExpiresAt, me.supportNote);
      const { isAdmin } = me;
      if (!isAdmin || this.#tabs.some((t) => t.id === "admin")) return;
      this.#tabs.push(ADMIN_TAB);
      this.#tabs.unshift(OVERVIEW_TAB);
      this.#isAdmin = true;
      const overview = this.#buildTabButton(OVERVIEW_TAB);
      this.#tabsWrap.prepend(overview);
      this.#styleTabButton(overview);
      // Nur solange noch niemand selbst gewechselt hat, auf die Übersicht springen.
      if (!this.#userNavigated) this.#switchTab("overview");
      // „Medienflüsse“ steht direkt hinter „Signalweg“ (beide zeigen den Weg der Signale) — nicht am Ende vor der Administration.
      const flowsAt = insertIndex(this.#tabs.map((x) => x.id), "signal-path");
      this.#tabs.splice(flowsAt, 0, NETFLOWS_TAB);
      const flowsBtn = this.#buildTabButton(NETFLOWS_TAB);
      this.#tabsWrap.insertBefore(flowsBtn, this.#tabsWrap.children[flowsAt] ?? null);
      this.#styleTabButton(flowsBtn);
      const btn = this.#buildTabButton(ADMIN_TAB);
      this.#tabsWrap.appendChild(btn);
      this.#styleTabButton(btn);
      this.#publishDeckNav();
    } catch {
      // Kein Administration-Tab ohne bestätigtes isAdmin — sicherer
      // Default, kein Rätselraten bei einem unerreichbaren Orchestrator.
    }
  }

  // Kapitel 36.3: Tabs der Orchestrator-Module kommen aus GET /api/v1/modules statt aus fest verdrahteten Importen. Ein
  // Modul, dessen Bundle nicht lädt, zeigt seinen Tab mit Fehlermeldung — die übrige Shell bleibt unberührt. Der
  // Administration-Tab bleibt immer der letzte (#loadAdminTab hängt ihn an; Modul-Tabs werden davor eingefügt).
  async #loadModuleTabs(force = false) {
    if (this.#loadingTabs) return;
    this.#loadingTabs = true;
    try {
      const tabs = mainTabs(await getModules(force), getLang());
      for (const mt of tabs) {
        const known = this.#tabs.find((x) => x.id === mt.id);
        if (known) {
          // Dienst inzwischen (wieder) gestartet: Oberfläche nachladen und den offenen Tab neu aufbauen.
          if (known.bundleError && !(await ensureBundle(mt.bundle))) {
            known.bundleError = undefined;
            if (this.#activeTab === known.id) this.#switchTab(known.id);
          }
          continue;
        }
        const def: TabDef = { id: mt.id, label: mt.label, element: mt.element, bundle: mt.bundle };
        const err = await ensureBundle(mt.bundle);
        if (err) def.bundleError = err;
        const at = insertIndex(this.#tabs.map((x) => x.id), mt.after);
        this.#tabs.splice(at, 0, def);
        const btn = this.#buildTabButton(def);
        this.#tabsWrap.insertBefore(btn, this.#tabsWrap.children[at] ?? null);
        this.#styleTabButton(btn);
      }
      this.#publishDeckNav();
    } catch {
      // Manifest nicht erreichbar: keine Modul-Tabs; der Kern bleibt voll nutzbar.
    } finally {
      this.#loadingTabs = false;
    }
  }

  disconnectedCallback() {
    connectionMonitor.removeEventListener("statechange", this.#onStateChange);
    connectionMonitor.removeEventListener("sse-message", this.#onSseMessage);
    this.#contentEl.removeEventListener("open-workflow-in-editor", this.#onOpenWorkflowInEditor);
    this.#contentEl.removeEventListener("omp-view-trace", this.#onViewTrace);
    window.removeEventListener("omp-open-analysis", this.#onOpenAnalysis);
    stopConnectionBanner(this.#bannerEl);
    if (this.#isAdmin) deckSession.setNav(null);
    window.clearInterval(this.#deckAlarmTimer);
    window.clearInterval(this.#moduleTabTimer);
  }

  async #loadWorkflowOptions() {
    try {
      const res = await apiFetch("/api/v1/workflows");
      const list: WorkflowOption[] = res.ok ? await res.json() : [];
      this.#renderWorkflowOptions(list);
    } catch {
      // Orchestrator kurzzeitig nicht erreichbar — die Auswahl bleibt auf
      // ihrem letzten Stand, kein harter Fehler für die restliche Bar.
    }
  }

  #renderWorkflowOptions(list: WorkflowOption[]) {
    // Auswahl bleibt erhalten, solange der Workflow existiert — sonst fällt sie auf "Alle" zurück statt einen toten Filter anzuwenden.
    const still = this.#workflowPicker.setOptions(list.map((wf) => ({ id: wf.id, label: wf.definition.title || wf.name })));
    if (!still && this.#workflowFilter !== null) {
      this.#workflowFilter = null;
      this.#applyWorkflowFilter();
    }
  }

  #buildSkeleton() {
    const bar = document.createElement("div");
    bar.setAttribute("data-role", "app-bar");
    bar.style.cssText =
      "display:flex;align-items:center;justify-content:space-between;flex:0 0 auto;" +
      "height:var(--omp-appbar-height);background:#0b1220;" +
      "border-bottom:1px solid var(--omp-border);box-shadow:0 1px 0 rgba(25,211,243,0.08), 0 4px 18px rgba(0,0,0,0.35);padding:0 var(--omp-space-3);box-sizing:border-box;" +
      "font-family:var(--omp-font);color:var(--omp-text);";

    const left = document.createElement("div");
    // min-width:0 + scrollbare Tab-Leiste: bei schmalem Fenster bleibt die rechte Gruppe (Stream Deck, Sprache) sichtbar.
    left.style.cssText = "display:flex;align-items:center;gap:var(--omp-space-4);flex:1 1 auto;min-width:0;";

    const brand = document.createElement("span");
    brand.textContent = "OpenMediaPlatform";
    brand.style.cssText =
      "font-weight:700;font-size:var(--omp-font-size-md);white-space:nowrap;letter-spacing:0.02em;" +
      "background:var(--omp-accent-gradient);-webkit-background-clip:text;background-clip:text;color:transparent;";

    const tabsWrap = document.createElement("div");
    tabsWrap.setAttribute("data-role", "app-tabs");
    tabsWrap.style.cssText = "display:flex;gap:var(--omp-space-1);min-width:0;overflow-x:auto;scrollbar-width:thin;scrollbar-color:var(--omp-border) transparent;";
    this.#tabsWrap = tabsWrap;
    for (const tab of this.#tabs) {
      tabsWrap.appendChild(this.#buildTabButton(tab));
    }
    left.append(brand, withScrollButtons(tabsWrap, { left: t("app.tabs.left"), right: t("app.tabs.right") }));

    const right = document.createElement("div");
    right.style.cssText = "display:flex;align-items:center;gap:var(--omp-space-3);flex:0 0 auto;margin-left:var(--omp-space-3);";

    // S6: Workflow-Auswahl — wirkt nur auf den Flow-Editor-Tab (s. #switchTab/FlowCanvas.setWorkflowFilter) und sitzt
    // deshalb dort in dessen Kopfleiste (Nutzerwunsch 2026-11-12: Platz in der App-Bar sparen). Der Filter bleibt über
    // Tab-Wechsel hinweg erhalten (s. #workflowFilter-Doku), die Auswahl-Kachel gehört weiter der App.
    const picker = new WorkflowPicker();
    picker.onChange = (id) => {
      this.#workflowFilter = id || null;
      this.#applyWorkflowFilter();
    };
    this.#workflowPicker = picker;

    const pill = document.createElement("span");
    pill.setAttribute("data-role", "connection-pill");
    pill.style.cssText = "font-size:var(--omp-font-size-xs);";
    this.#pillEl = pill;
    right.appendChild(pill);
    // Stream Deck (Kap. 40): Verbindung/Simulator gehört der App, nicht einer Ansicht — das Gerät bleibt
    // beim Tab-Wechsel verbunden (Konsole ⇄ Flow-Editor), die Tabs des Brokers wechseln mit der Ansicht.
    const deck = createDeckToggle(
      "white-space:nowrap;padding:2px 8px;border:1px solid var(--omp-border);border-radius:0;" +
        "background:var(--omp-surface-raised);color:var(--omp-text);cursor:pointer;font-size:var(--omp-font-size-xs);",
    );
    deck.button.setAttribute("data-role", "deck-toggle");
    // MIDI-Pulte (Kap. 93): gleiche Haltung wie das Stream Deck — die Sitzung gehört der App.
    const midi = createMidiToggle(deck.button.style.cssText);
    midi.button.setAttribute("data-role", "midi-toggle");
    // Marker „Problem jetzt“ (Kap. 72.6): ein Klick setzt einen Marker auf die Zeitleiste, ohne Tippen — der Support findet später
    // genau diese Minute.
    const mark = document.createElement("button");
    mark.setAttribute("data-role", "timeline-marker");
    mark.textContent = t("tl.mark");
    mark.title = t("tl.mark.title");
    mark.style.cssText =
      "white-space:nowrap;padding:2px 8px;border:1px solid var(--omp-border);border-radius:0;" +
      "background:var(--omp-surface-raised);color:var(--omp-text);cursor:pointer;font-size:var(--omp-font-size-xs);";
    mark.addEventListener("click", async () => {
      const note = await askNote("marker");
      if (note === null) return;
      try {
        const res = await apiFetch("/api/v1/timeline/marker", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ note }) });
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        showToast(t("tl.marked", { time: new Date().toLocaleTimeString() }), { variant: "info" });
      } catch (e) {
        showToast(t("tl.markFailed", { error: String((e as Error).message ?? e) }), { variant: "error" });
      }
    });
    // Einfrieren (Kap. 72.10): die letzten Minuten als Paket sichern, bevor Ringpuffer und Aufbewahrung sie überschreiben.
    const freezeBtn = document.createElement("button");
    freezeBtn.setAttribute("data-role", "freeze-button");
    freezeBtn.textContent = t("fr.button");
    freezeBtn.title = t("fr.button.title");
    freezeBtn.style.cssText = mark.style.cssText;
    freezeBtn.addEventListener("click", async () => {
      const note = await askNote("freeze");
      if (note === null) return;
      freezeBtn.disabled = true;
      freezeBtn.textContent = "❄ …";
      await freezeNow(10, note);
      freezeBtn.textContent = t("fr.button");
      window.setTimeout(() => (freezeBtn.disabled = false), 3000);
    });
    // Rückblick (Kap. 134): alles rund um einen Zeitpunkt, Vorbelegung „gerade eben“.
    const around = document.createElement("button");
    around.setAttribute("data-role", "around-button");
    around.textContent = t("ar.menu");
    around.style.cssText = mark.style.cssText;
    around.addEventListener("click", () => window.dispatchEvent(new CustomEvent("omp-open-around", { detail: { start: Date.now() } })));
    // Platz sparen (Nutzerwunsch 2026-11-12): Stream Deck + MIDI unter „Geräte“, Marker + Einfrieren unter „Support“.
    const devicesMenu = makeBarMenu(t("app.menu.devices"), t("app.menu.devices.title"), [deck.button, midi.button]);
    devicesMenu.setAttribute("data-role", "devices-menu");
    const supportMenu = makeBarMenu(t("app.menu.support"), t("app.menu.support.title"), [around, mark, freezeBtn]);
    supportMenu.setAttribute("data-role", "support-menu");
    // KI-Zugang (Kapitel 119): der Knopf erscheint nur, wenn das Modul eingeschaltet ist.
    const agent = new AgentMenu((doc, title) => this.#importAgentWorkflow(doc, title));
    agent.button.style.display = "none";
    void getModules().then((mods) => {
      if (!mods.some((m) => m.name === "agentaccess" && m.state === "mounted")) return;
      agent.button.style.display = "";
      agent.start();
    }).catch(() => {});
    right.append(agent.button, supportMenu, devicesMenu);

    bar.append(left, right);

    const banner = document.createElement("div");
    banner.setAttribute("data-role", "disconnected-banner");
    banner.style.display = "none";

    const content = document.createElement("div");
    content.setAttribute("data-role", "app-content");
    content.style.cssText = "flex:1 1 auto;min-height:0;position:relative;overflow:auto;background:var(--omp-bg);";

    // Globale Alarmleiste (Footer, Nutzerauftrag 2026-09-21) — auf jedem
    // Tab sichtbar, blendet sich ohne Alarme selbst aus.
    const alertBar = document.createElement("omp-alert-bar");
    alertBar.addEventListener("omp-open-alarms", () => this.#switchTab("alarms"));

    this.replaceChildren(bar, banner, content, alertBar, deck.panel, midi.panel);
    this.#bannerEl = banner;
    this.#contentEl = content;
  }

  // Ein Workflow-Vorschlag läuft durch denselben Import wie eine Datei: Prüfung, Unterschiede, Speichern durch die Person.
  async #importAgentWorkflow(doc: unknown, title: string): Promise<string | null> {
    this.#userNavigated = true;
    this.#switchTab("workflows");
    const view = this.#contentEl.querySelector("omp-workflows-view") as (HTMLElement & { importDocument(d: unknown, name: string): Promise<string | null> }) | null;
    return view ? await view.importDocument(doc, title) : null;
  }

  #buildTabButton(tab: TabDef): HTMLButtonElement {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.textContent = tab.label ?? t(tab.labelKey as I18nKey);
    btn.setAttribute("data-tab-id", tab.id);
    btn.addEventListener("click", () => {
      this.#userNavigated = true;
      this.#switchTab(tab.id);
    });
    return btn;
  }

  // Gemeinsam mit #loadAdminTab() genutzt (Bugfix 2026-07-26): der
  // Administration-Tab wird erst asynchron nach whoami() angehängt,
  // also NACH dem synchronen #switchTab("flow") in connectedCallback()
  // — ohne dieses Neu-Stylen blieb sein Button vollständig ungestylt
  // (kein TAB_BUTTON_BASE, kein aktiv/inaktiv-Zustand) und zeigte damit
  // die native Browser-Button-Optik (hellgrau), die neben den bewusst
  // dunkel/transparent gestylten übrigen Tabs wie "aktiv/ausgewählt"
  // aussah, obwohl der Flow-Editor-Tab tatsächlich aktiv war.
  #styleTabButton(btn: HTMLButtonElement) {
    const isActive = btn.getAttribute("data-tab-id") === this.#activeTab;
    btn.style.cssText =
      TAB_BUTTON_BASE +
      (isActive
        ? "background:rgba(47,140,255,0.12);color:var(--omp-text);border-color:rgba(25,211,243,0.35);"
        : "background:transparent;color:var(--omp-text-dim);");
  }

  #switchTab(id: TabId) {
    this.#activeTab = id;
    if (this.#isAdmin) queueMicrotask(() => deckSession.navChanged(id));
    for (const el of this.#tabsWrap.children) {
      this.#styleTabButton(el as HTMLButtonElement);
    }
    const tab = this.#tabs.find((t) => t.id === id);
    if (!tab) return;
    if (tab.bundleError) {
      const msg = document.createElement("p");
      msg.className = "omp-empty";
      msg.style.cssText = "color:var(--omp-error);padding:var(--omp-space-3);";
      const service = serviceOfBundle(tab.bundle);
      msg.textContent = service ? t("app.service.stopped", { name: service }) : t("app.module.loadFailed", { name: tab.label ?? tab.id });
      msg.title = tab.bundleError;
      this.#contentEl.replaceChildren(msg);
      return;
    }
    this.#contentEl.replaceChildren(document.createElement(tab.element));
    // S6: eine zuvor getroffene Workflow-Auswahl auf den frisch
    // gemounteten Flow-Editor-Tab anwenden — die Kachel selbst hält
    // dazwischen keinen Zustand (s. #workflowFilter-Doku oben).
    if (id === "flow") {
      (this.#contentEl.querySelector("omp-flow-canvas") as FlowCanvas | null)?.setToolbarExtra(this.#workflowPicker.element);
      this.#applyWorkflowFilter();
    }
  }

  #applyWorkflowFilter() {
    const canvas = this.#contentEl.querySelector("omp-flow-canvas") as FlowCanvas | null;
    canvas?.setWorkflowFilter(this.#workflowFilter);
  }

  // Primärsignal (SSE) + Sekundärsignal (apiFetch) laufen hier zusammen
  // in einer Anzeige: Pill immer sichtbar, Banner nur bei "disconnected"
  // (END-GOAL-FEATURES.md §1.3a). Reconnect (disconnected → connected)
  // remountet den aktiven Tab, damit Graph/Panel-Daten einmal frisch
  // geladen werden statt auf dem letzten, evtl. veralteten Stand zu
  // bleiben — der #init()-/connectedCallback()-Pfad der jeweiligen
  // View existiert dafür bereits, kein neuer Reload-Mechanismus nötig.
  #applyConnectionState(detail: ConnectionChangeDetail) {
    const { state, nextRetryAt } = detail;
    const reconnected = state === "connected" && this.#lastState === "disconnected";
    this.#lastState = state;

    paintConnectionPill(this.#pillEl, state);
    setConnectionLock(this.#contentEl, state === "disconnected");
    renderConnectionBanner(this.#bannerEl, state, nextRetryAt);

    if (reconnected) this.#switchTab(this.#activeTab);
  }
}

customElements.define("omp-app-shell", AppShell);
