// Bootstrap der OMP-Shell (ARCHITECTURE.md §4.5/§14, UMSETZUNG.md C13):
// entscheidet zwischen Engineering-Ansicht (<omp-flow-canvas>, voller
// Graph) und Console-Ansicht (<omp-console-view>, nur die zugewiesene(n)
// Node-Rolle(n)) anhand der für den angemeldeten Nutzer aufgelösten
// Rollenbindungen (`GET /api/v1/me/consoles`). Kiosk-Route
// `/console/<workflowId>/<nodeRoleId>` (§14: "direkt verlinkbar/
// bookmarkbar") springt direkt auf eine einzelne Konsole.
//
// Echte Anmeldung (UMSETZUNG.md D3 Teil 2, s. ./auth.ts) löst den
// bisherigen, trivial spoofbaren Stub-Nutzer-Header ab (docs/decisions.md
// C13/D3 Teil 2). Solange kein Nutzer im System existiert (Bootstrap-
// Modus, s. authGate im Orchestrator), liefert whoami() authRequired
// false — die Shell verhält sich dann exakt wie vor D3 Teil 2 (kein
// Login-Screen, immer Engineering-Ansicht als Default).
// Getrennter Seiteneffekt-Import nötig: `ConsoleView` wird unten nur in
// Typposition (`as ConsoleView`) verwendet — ein reiner Werte+Typ-Import
// würde vom Bundler als "nur Typ gebraucht" wegoptimiert und damit auch
// das `customElements.define(...)` in console-view.ts stillschweigend
// entfernen (per Browser-Test gefunden: `view.setEntries is not a
// function`, weil das Custom Element nie registriert wurde).
import { visibleInterval } from "../kit/visible-interval.ts";
import "./touch-guard.ts"; // Berührungsschutz (Kontextmenü auf Tasten) vor allen Elementen installieren
import { t } from "./i18n.ts";
import { installToastCodes } from "./errorcodes.ts";
import "./upcoming.ts";
import "./console-view.ts";
import "./desk-view.ts";
import type { DeskView } from "./desk-view.ts";
import type { ConsoleView, ConsoleEntry } from "./console-view.ts";
// Gleicher Grund wie beim console-view.ts-Import oben (sonst optimiert der
// Bundler das customElements.define(...) in console-board.ts weg).
import "./console-board.ts";
// Test-/Simulator-Seite Stream Deck (Kap. 40.2); Seiteneffekt-Import wie oben.
import "./streamdeck/sim.ts";
import type { ConsoleBoard } from "./console-board.ts";
import { whoami, showLoginOverlay, buildUserWidget, redeemSupportLink } from "./auth.ts";
import { attachTaskBadge, landingButton, landingCard, landingGrid, loadWorkTiles, renderLanding, renderTileView } from "./operator-home.ts";
import type { OperatorHome } from "./operator-home.ts";
import { resolveTile, type WorkTile } from "./modules-logic.ts";
import { installListenService } from "./listen.ts";
import { createDeckToggle } from "./streamdeck/panel.ts";
import { createMidiToggle } from "./midi/panel.ts";
import { clientId } from "./client-id.ts";
import { apiFetch, type ConnectionChangeDetail, connectionMonitor } from "./connection.ts";
import { operatorConnectionPill, watchOperatorConnection } from "./connection-status.ts";
// Reiner Seiteneffekt-Import (registriert nur customElements.define) —
// gleicher Grund wie beim console-view.ts-Fall oben. app-shell.ts
// importiert seinerseits flow-canvas.ts/hosts-view.ts/workflows-view.ts
// (UMSETZUNG.md K1-Teil-1: App-Bar mit Tabs statt Floating-Panels).
import "./app-shell.ts";
// ui/kit-Bausteine (ARCHITECTURE.md §22.2) einmal global registrieren —
// s. ui/kit/index.ts für die Begründung (Node-UI-Bundles nutzen sie
// danach ohne eigenen Import).
import "../kit/index.ts";

const KIOSK_ROUTE = /^\/console\/([^/]+)\/([^/]+)$/;
// Kapitel 12 Teil 5 (docs/END-GOAL-FEATURES.md §12.3f): die
// Mehr-Rollen-Konsolen-Route eines Workflows, ohne feste Rolle (anders
// als KIOSK_ROUTE) — "alle operate-Rollen dieses Nutzers in diesem
// Workflow als Tab-Leiste". Muss NACH KIOSK_ROUTE geprüft werden (s.
// renderShell), sonst würde .../<workflowId>/<nodeRoleId> hier schon
// (falsch) matchen.
const WORKFLOW_CONSOLE_ROUTE = /^\/console\/([^/]+)$/;

interface ConsolesResponse {
  hasEngineeringAccess: boolean;
  // hasOperateBindings (Bugfix 2026-07-27): unabhängig von consoles —
  // true, sobald der Nutzer IRGENDEINE operate-Bindung besitzt, auch
  // wenn gerade nichts läuft, das dazu passt. consoles selbst enthält
  // nur die aktuell LAUFENDE Teilmenge (orchestrator/internal/consoles/
  // resolve.go) — ohne dieses Signal ließe sich "hat Bindungen, aber
  // gerade läuft nichts" nicht von "hat gar keine Bindungen" unterscheiden,
  // beides ergab bislang identisch consoles.length===0 und fiel deshalb
  // fälschlich auf die volle Engineering-Ansicht zurück (Nutzerfund:
  // operator1 landete mit scheinbar vollem Zugriff im Flow-Editor).
  hasOperateBindings: boolean;
  consoles: ConsoleEntry[];
}

// Kapitel 13 Teil 4 (Nutzerfund 2026-08-13: "im Regieplatz expandiert ist
// nicht ersichtlich, welcher Node wo gehostet ist"): reiner Client-Join,
// gleiches Muster wie ui/graph/flow-canvas.ts §13.1 ("graph.instanceId →
// instances.hostId → hosts.label ist reine Client-Arbeit, kein neuer
// Endpunkt nötig") — GET /api/v1/instances und /api/v1/hosts sind beide
// nur hinter requireAuth (kein Konfigurations-/Admin-Recht nötig, s.
// orchestrator/internal/httpapi/server.go), ein reiner Operator (der
// einzige Aufrufer dieses Codepfads) kann beide also lesen.
// `nodeRoleId` einer ConsoleEntry IST die Launcher-Instanz-ID
// (orchestrator/internal/consoles/resolve.go NodeRoleID), identisch zum
// `id`-Feld von GET /api/v1/instances.
interface InstanceEntry {
  id: string;
  hostId?: string;
}
interface HostEntry {
  id: string;
  label: string;
}

async function fetchHostLabelsByInstanceId(): Promise<Map<string, string>> {
  const byInstance = new Map<string, string>();
  try {
    const [instancesRes, hostsRes] = await Promise.all([
      fetch("/api/v1/instances"),
      fetch("/api/v1/hosts"),
    ]);
    if (!instancesRes.ok || !hostsRes.ok) return byInstance;
    const instances = (await instancesRes.json()) as InstanceEntry[] | null;
    const hosts = (await hostsRes.json()) as HostEntry[] | null;
    const hostLabelById = new Map((hosts ?? []).map((h) => [h.id, h.label]));
    for (const inst of instances ?? []) {
      byInstance.set(inst.id, inst.hostId ? hostLabelById.get(inst.hostId) ?? inst.hostId : t("op.hostLocal"));
    }
  } catch {
    // Best effort — eine fehlgeschlagene Anreicherung lässt die Konsole
    // selbst unberührt, es fehlt dann nur die Host-Anzeige (s.
    // ConsoleEntry.hostLabel-Doku), kein Grund den ganzen Refresh
    // abzubrechen.
  }
  return byInstance;
}

async function fetchConsoles(keepOnError = false): Promise<ConsolesResponse> {
  const res = await apiFetch("/api/v1/me/consoles");
  // Beim Auffrischen einer offenen Konsole lieber den letzten Stand behalten als sie mit einer leeren Liste zu überschreiben.
  if (!res.ok && keepOnError) throw new Error(`HTTP ${res.status}`);
  // Kein erreichbarer Orchestrator/Fehler: auf die vor C13 einzig
  // existierende Ansicht zurückfallen, statt eine leere Seite zu zeigen.
  if (!res.ok) return { hasEngineeringAccess: true, hasOperateBindings: false, consoles: [] };
  const body = (await res.json()) as ConsolesResponse;
  // Gos `[]ConsoleEntry` serialisiert als JSON `null`, wenn der Slice nie
  // befüllt wurde (kein Treffer für den Nutzer, z. B. weil noch keine
  // Rollenbindungen existieren) — hier einmalig auf `[]` normalisiert,
  // statt an jeder Verwendungsstelle unten gegen `null` absichern zu
  // müssen (per Browser-Test gefunden: "Cannot read properties of null
  // (reading 'length')").
  const consoles = body.consoles ?? [];
  if (consoles.length > 0) {
    const hostLabelByInstance = await fetchHostLabelsByInstanceId();
    for (const entry of consoles) {
      entry.hostLabel = hostLabelByInstance.get(entry.nodeRoleId);
    }
  }
  return {
    hasEngineeringAccess: body.hasEngineeringAccess,
    hasOperateBindings: body.hasOperateBindings,
    consoles,
  };
}

// §7.6-Ergänzung (docs/END-GOAL-FEATURES.md, 2026-07-17: "Operator-UI
// muss der Übernahme unmerklich folgen"): eine bereits offene Kiosk-
// Konsole hielt vor diesem Schritt für immer die beim Seitenaufbau
// aufgelöste `uiBundleUrl` — nach einem Prozess-Neustart (K7-Teil-1,
// gleiche Rollen-/Instanz-ID, aber neue NMOS-Node-ID) zeigte sie
// unbemerkt weiter auf den toten alten Node, bis jemand von Hand neu
// lud. watchConsoleEntries() löst `/api/v1/me/consoles` deshalb erneut
// auf, sobald sich das Node-Inventar ändert (SSE) bzw. spätestens alle
// 30s (Poll-Fallback, falls SSE gerade "degraded"/"disconnected" ist) —
// dieselbe SSE-first-mit-Poll-Fallback-Kadenz wie hosts-view.ts/
// alarm-view.ts. `console-view.ts#setEntries` selbst erkennt eine
// geänderte `uiBundleUrl` für die aktive Rolle und remountet nur dann
// (kein sichtbarer Effekt bei einem Refresh ohne echte Änderung).
// Bewusst NICHT Teil dieses Schritts: ein Wechsel des ganzen
// Ansicht-Modus (Engineering↔Console, Ein-↔Mehr-Workflow-Auswahl) durch
// geänderte Rollenbindungen selbst — das behandelt §7.6 nicht, hier
// geht es nur um "dieselbe schon offene Konsolen-Rolle folgt einem
// Prozesswechsel", nicht um Autorisierungsänderungen mitten in der
// Sitzung.
// Kap. 109: eine Standby-Übernahme ändert nur die Zuordnung Rolle -> Node (kein node.added/-removed zur selben Zeit): die Kachel der
// Primärrolle muss sofort auf den übernommenen Node zeigen, nicht erst nach dem 30-s-Poll.
const CONSOLE_REFRESH_EVENT_TYPES = new Set(["node.added", "node.removed", "lost-events", "workflow.updated", "workflow.failover", "workflow.standby"]);
const CONSOLE_POLL_FALLBACK_INTERVAL_MS = 30000;

// Gemeinsames Interface für <omp-console-view> (Tab-Leiste, ein aktiver
// Eintrag) und <omp-console-board> (Kachel-Board, Kapitel 12 Teil 5
// Ergänzung 2026-07-22: alle Einträge gleichzeitig sichtbar) — beide werden
// von watchConsoleEntries() identisch aktualisiert. `preselectNodeRoleId`
// ergibt für das Board keinen Sinn (nichts ist dort "aktiv"), wird von
// dessen setEntries() einfach ignoriert.
interface ConsoleHost {
  setEntries(entries: ConsoleEntry[], preselectNodeRoleId?: string): void | Promise<void>;
}

// Wählt die passende Konsolen-Darstellung: bei genau einem Eintrag die
// bisherige Vollbild-Ansicht (kein unnötiges Kachel-Chrome für ein
// einzelnes Panel), bei mehreren das Kachel-Board — echter Live-Betrieb
// braucht mehrere Instrumente gleichzeitig im Blick, nicht nacheinander
// weggetabbt (Nutzerwunsch 2026-07-22, docs/decisions.md Nachtrag 77).
function createConsoleHost(entries: ConsoleEntry[], workflowId: string): ConsoleView | ConsoleBoard {
  if (entries.length > 1) {
    const board = document.createElement("omp-console-board") as ConsoleBoard;
    board.setWorkflowId(workflowId);
    return board;
  }
  return document.createElement("omp-console-view") as ConsoleView;
}

function watchConsoleEntries(
  view: ConsoleHost,
  selectEntries: (consoles: ConsoleEntry[]) => ConsoleEntry[],
  preselectNodeRoleId?: string,
) {
  // Ereignisse kommen gehäuft (workflow.updated + failover + standby innerhalb von Millisekunden): läuft schon ein Abruf, wird danach
  // höchstens einer nachgeholt. Hängt ein Durchlauf (z. B. ein Kachel-Aufbau wartet auf einen toten Node), gibt ihn nach 8 s ein neuer
  // Abruf frei — sonst blieben alle weiteren Ereignisse wirkungslos.
  let startedAt = 0;
  let again = false;
  const refresh = async () => {
    if (startedAt !== 0 && Date.now() - startedAt < 8000) {
      again = true;
      return;
    }
    startedAt = Date.now();
    const mine = startedAt;
    try {
      do {
        again = false;
        const { consoles } = await fetchConsoles(true);
        await view.setEntries(selectEntries(consoles), preselectNodeRoleId);
      } while (again && startedAt === mine);
    } catch {
      // Orchestrator nicht erreichbar: das zeigt die Verbindungsanzeige; nächster Versuch per Ereignis oder Poll.
    } finally {
      if (startedAt === mine) startedAt = 0;
    }
  };

  // "sse-raw" statt "sse-message": s. connection.ts#start.
  connectionMonitor.addEventListener("sse-raw", (ev: Event) => {
    let parsed: { type: string };
    try {
      parsed = JSON.parse((ev as CustomEvent<string>).detail);
    } catch {
      return;
    }
    if (CONSOLE_REFRESH_EVENT_TYPES.has(parsed.type)) void refresh();
  });
  // Nach einem Verbindungsabbruch sofort neu auflösen statt erst beim nächsten Ereignis oder Poll.
  let lost = false;
  connectionMonitor.addEventListener("statechange", (ev: Event) => {
    const { state } = (ev as CustomEvent<ConnectionChangeDetail>).detail;
    if (state === "disconnected") lost = true;
    else if (lost) {
      lost = false;
      void refresh();
    }
  });
  // Kein disconnectedCallback-Äquivalent nötig: die Kiosk-Route ist kein
  // SPA-Router-Ziel (jeder Routenwechsel ist ein echter Seitenwechsel,
  // s. Datei-Kommentar oben zu spaFallback) — Listener/Intervall leben
  // ohnehin nur so lange wie die Seite selbst.
  visibleInterval(() => void refresh(), CONSOLE_POLL_FALLBACK_INTERVAL_MS);
}

interface ShellContext {
  homeHref?: string;
  /** Arbeitsplatz-Modus (Kapitel 44): Home-Knopf heißt „Arbeitsplatz“, das Widget zeigt das Aufgaben-Badge. */
  workstation: boolean;
  tiles: WorkTile[];
}

// Benutzer-Widget unten rechts samt Stream-Deck-Knopf. Gemeinsam für den normalen Start und den Login ohne Reload —
// sonst fehlte der Knopf nach dem Login (dort wurde das Widget früher ohne ihn gebaut).
function mountUserWidget(root: HTMLElement, username: string, homeHref: string | undefined, workstation: boolean, tiles: Parameters<typeof attachTaskBadge>[1]) {
  const widget = buildUserWidget(username, homeHref, workstation);
  attachTaskBadge(widget, tiles);
  // Die Engineering-Ansicht (omp-app-shell) hat den Stream-Deck-Knopf in der App-Leiste; reine
  // Operator-Ansichten haben keine App-Leiste, dort sitzt er im Benutzer-Widget.
  if (!root.querySelector("omp-app-shell")) {
    const deck = createDeckToggle(
      "font-size:var(--omp-font-size-xs);padding:2px var(--omp-space-2);border:1px solid var(--omp-border);" +
        "border-radius:0;background:var(--omp-surface-raised);color:var(--omp-text);cursor:pointer;",
    );
    deck.button.setAttribute("data-role", "deck-toggle");
    widget.appendChild(operatorConnectionPill());
    widget.insertBefore(deck.button, widget.firstChild);
    document.body.appendChild(deck.panel);
    const midi = createMidiToggle(deck.button.style.cssText);
    midi.button.setAttribute("data-role", "midi-toggle");
    widget.insertBefore(midi.button, deck.button.nextSibling);
    document.body.appendChild(midi.panel);
  }
  // Engineering-Ansicht: das Widget klappt zu einem kleinen Namensfeld zusammen, sonst verdeckt es Knöpfe unten rechts in den Ansichten
  // (z. B. Entfernen/Rendern im Schnitt). Operator-Ansichten behalten es offen (Stream-Deck-, MIDI-Knopf, Aufgaben-Badge).
  if (root.querySelector("omp-app-shell")) collapseUserWidget(widget, username);
  document.body.appendChild(widget);
  dockUserWidget(root, widget);
}

// Bedienansichten: als fester Kasten unten rechts lag das Feld über den Fenstern (deren Größen-Griff war dann nicht mehr
// erreichbar). Es ist dort deshalb in allen Ansichten eine Fußzeile mit eigenem Platz unter dem Inhalt.
function dockUserWidget(root: HTMLElement, widget: HTMLElement) {
  if (root.querySelector("omp-app-shell")) return;
  const view = root.querySelector<HTMLElement>(":scope > :not([data-role=console-bar])");
  if (!view) return;
  root.style.display = "flex";
  root.style.flexDirection = "column";
  root.style.height = "100dvh";
  // Inhalt, der höher ist als sein Platz (z. B. eingebettete Seiten mit eigener 100vh-Höhe), darf die Fußzeile nicht
  // aus dem Fenster schieben: die Seite selbst rollt nie, nur die Ansicht darin.
  root.style.overflow = "hidden";
  document.documentElement.style.overflow = "hidden";
  view.style.flex = "1 1 0";
  view.style.minHeight = "0";
  // Konsolen verwalten ihr Rollen selbst; übrige Seiten (Arbeitsplatz, Auswahl) rollen über der Fußzeile.
  if (!/^omp-console-(view|board)$/.test(view.localName)) view.style.overflow = "auto";
  widget.style.position = "static";
  widget.style.boxShadow = "none";
  widget.style.flexShrink = "0";
  widget.style.justifyContent = "flex-end";
  widget.style.borderWidth = "1px 0 0 0";
  widget.style.padding = "2px var(--omp-space-2)";
  root.appendChild(widget);
}

function createConsoleBar(root: HTMLElement, view: HTMLElement): HTMLElement {
  const bar = document.createElement("div");
  bar.dataset.role = "console-bar";
  bar.style.cssText =
    "display:flex;align-items:center;flex-shrink:0;padding:4px var(--omp-space-2);background:var(--omp-surface);" +
    "border-bottom:1px solid var(--omp-border);";
  root.style.display = "flex";
  root.style.flexDirection = "column";
  view.style.flex = "1 1 0";
  view.style.minHeight = "0";
  root.prepend(bar);
  return bar;
}

function collapseUserWidget(widget: HTMLElement, username: string) {
  const inner = document.createElement("div");
  inner.style.cssText = "display:none;gap:var(--omp-space-2);align-items:center;";
  inner.append(...Array.from(widget.childNodes));
  const chip = document.createElement("button");
  chip.type = "button";
  chip.setAttribute("data-role", "user-widget-toggle");
  chip.style.cssText = "font-size:var(--omp-font-size-xs);padding:2px var(--omp-space-2);border:0;background:transparent;color:inherit;cursor:pointer;";
  let timer: ReturnType<typeof setTimeout> | undefined;
  const set = (open: boolean) => {
    inner.style.display = open ? "flex" : "none";
    chip.textContent = open ? "›" : `${username} ‹`;
    chip.setAttribute("aria-expanded", String(open));
  };
  chip.addEventListener("click", () => set(inner.style.display === "none"));
  widget.addEventListener("pointerleave", () => {
    clearTimeout(timer);
    timer = setTimeout(() => set(false), 4000); // von selbst wieder einklappen
  });
  widget.addEventListener("pointerenter", () => clearTimeout(timer));
  widget.append(inner, chip);
  set(false);
}

async function renderShell(root: HTMLElement, username: string | null): Promise<ShellContext> {
  const kioskMatch = KIOSK_ROUTE.exec(location.pathname);
  const workflowMatch = kioskMatch ? null : WORKFLOW_CONSOLE_ROUTE.exec(location.pathname);
  const { hasEngineeringAccess, hasOperateBindings, consoles } = await fetchConsoles();
  // Nutzerwunsch 2026-09-24 ("Home-Button ... um wieder dorthin zu
  // navigieren"): "dorthin" ist renderWorkflowPicker unten — die gibt es
  // nur für einen reinen Operator mit >1 zugewiesenem Workflow.
  // workflowIds hier hochgezogen (statt nur lokal im else-Zweig unten,
  // wie vor diesem Schritt), weil auch die Kiosk-Route (/console/<wf>/
  // <role>) wissen muss, ob ein Zurück-Ziel existiert.
  const workflowIds = [...new Set(consoles.map((c) => c.workflowId))];
  let homeHref: string | undefined;
  // Kapitel 44: Arbeitsplatz-Kacheln (Aufnahmen, Eingang/QC …) für Personen ohne Engineering-Zugang, die dafür
  // Funktionsrechte haben. Engineering-Nutzer haben dieselben Ansichten als Tabs in der App-Leiste.
  // Ein vorübergehend fehlgeschlagenes Laden der Kacheln darf NIE still zum Flow-Editor führen (Nutzerfund 2026-10-28:
  // Klick auf eine Aufgabe landete im Editor): erst mehrfach versuchen, dann Fehlerseite mit „Erneut versuchen“.
  let tiles: WorkTile[] = [];
  let tilesFailed = false;
  if (!hasEngineeringAccess) {
    for (let attempt = 0; attempt < 3; attempt++) {
      try {
        tiles = await loadWorkTiles();
        tilesFailed = false;
        break;
      } catch {
        tilesFailed = true;
        await new Promise((r) => setTimeout(r, 500 * (attempt + 1)));
      }
    }
  }
  const workstation = tiles.length > 0;
  const tileId = new URLSearchParams(location.search).get("tile");
  const activeTile = tileId ? resolveTile(tiles, tileId) : undefined;

  // Touch-Pult (Kap. 142): nur das Bedienfeld, ohne Fensterrahmen, Kopfleiste und Benutzerfeld.
  if (kioskMatch && new URLSearchParams(location.search).get("view") === "desk") {
    const [, , nodeRoleId] = kioskMatch;
    const selectEntries = (cs: ConsoleEntry[]) => cs.filter((c) => c.nodeRoleId === nodeRoleId);
    const view = document.createElement("omp-desk-view") as DeskView;
    root.replaceChildren(view);
    await view.setEntries(selectEntries(consoles));
    watchConsoleEntries(view, selectEntries);
    return { homeHref, workstation, tiles };
  }

  if (tilesFailed && !kioskMatch && !workflowMatch) {
    renderTilesUnavailable(root);
  } else if (kioskMatch) {
    const [, , nodeRoleId] = kioskMatch;
    const selectEntries = (cs: ConsoleEntry[]) => cs.filter((c) => c.nodeRoleId === nodeRoleId);
    const view = document.createElement("omp-console-view") as ConsoleView;
    root.replaceChildren(view);
    await view.setEntries(selectEntries(consoles), nodeRoleId);
    watchConsoleEntries(view, selectEntries, nodeRoleId);
    if (workflowIds.length > 1 || workstation) homeHref = "/";
  } else if (workstation && !workflowMatch) {
    if (activeTile) {
      await renderTileView(root, activeTile, new URLSearchParams(location.search).get("ref"));
    } else {
      const home = document.createElement("omp-operator-home") as OperatorHome;
      root.replaceChildren(home);
      home.setup(consoles, tiles);
    }
    homeHref = activeTile ? "/" : undefined;
  } else if (hasEngineeringAccess || (!hasOperateBindings && consoles.length === 0)) {
    // Kein Rollenbindungs-Treffer überhaupt (typischerweise: noch keine
    // Rollenbindungen angelegt) fällt bewusst auf Engineering zurück —
    // das vor C13 einzig existierende Verhalten bleibt der Default,
    // solange niemand Rollenbindungen konfiguriert hat. Seit K1-Teil-1
    // ist die Engineering-Ansicht die App-Bar-Shell (Tabs Flow-Editor/
    // Workflows/Hosts) statt des nackten <omp-flow-canvas> + zwei
    // Floating-Toggle-Buttons. Bugfix 2026-07-27: `hasOperateBindings`
    // grenzt das jetzt sauber von "hat echte operate-Bindungen, aber
    // gerade läuft nichts" ab (s. u.) — vorher fielen beide Fälle
    // identisch hierher, ein reiner Operator landete dadurch mit
    // scheinbar vollem Zugriff im Flow-Editor, sobald sein zugewiesener
    // Workflow gerade gestoppt war.
    root.replaceChildren(document.createElement("omp-app-shell"));
  } else if (consoles.length === 0) {
    // Bugfix 2026-07-27: reiner Operator MIT echten Bindungen, aber
    // aktuell läuft keine davon — weder Engineering (er hat dafür keine
    // Rechte) noch die Workflow-Auswahl (die hätte nichts zum Auflisten)
    // sind hier richtig. Eigener, expliziter Leerzustand statt eines der
    // beiden falschen Rückfälle.
    renderNoActiveConsole(root);
  } else {
    // Kapitel 12 Teil 5 (docs/END-GOAL-FEATURES.md §12.3f): reiner
    // Operator (kein configure/admin) — "landet nach dem Login auf
    // einer Workflow-Auswahl … nach Auswahl auf /console/<workflowId>:
    // alle operate-Rollen dieses Nutzers in diesem Workflow als
    // Tab-Leiste". Filterung rein clientseitig (§12 Punkt 3: die
    // Durchsetzung selbst ist längst im Orchestrator passiert —
    // `consoles` enthält ohnehin nur bereits autorisierte Einträge).
    const scoped = workflowMatch ? consoles.filter((c) => c.workflowId === workflowMatch[1]) : [];

    if (workflowMatch && scoped.length > 0) {
      const selectEntries = (cs: ConsoleEntry[]) => cs.filter((c) => c.workflowId === workflowMatch[1]);
      const host = createConsoleHost(scoped, workflowMatch[1]);
      root.replaceChildren(host);
      await host.setEntries(selectEntries(consoles));
      watchConsoleEntries(host, selectEntries);
      if (workflowIds.length > 1 || workstation) homeHref = "/";
    } else if (workflowIds.length <= 1) {
      // Genau ein (oder gar kein) Workflow unter den zugewiesenen
      // Rollen — die Auswahl-Kachel wäre ein unnötiger Umweg zu genau
      // einem Ziel, direkt hinein (Bookmark-fähige
      // /console/<workflowId>-Route bleibt trotzdem gültig, falls sich
      // das später ändert).
      const host = createConsoleHost(consoles, workflowIds[0]);
      root.replaceChildren(host);
      await host.setEntries(consoles);
      watchConsoleEntries(host, (cs) => cs);
    } else {
      // §12.5 offene Frage 5 ("Kachel-Auswahl nach jedem Login (Vorschlag)
      // oder automatisch der zuletzt benutzte Workflow mit Umschalter?"):
      // Vorschlag umgesetzt — Kachel-Auswahl bei jedem Einstieg mit
      // mehreren zugewiesenen Workflows, kein Persistieren einer
      // zuletzt genutzten Wahl.
      renderWorkflowPicker(root, consoles, workflowIds);
    }
  }

  // Die Engineering-Ansicht bringt ihre eigene Verbindungsanzeige mit.
  if (!root.querySelector("omp-app-shell")) watchOperatorConnection(root);
  mountHomeBar(root, homeHref, workstation);
  if (username) mountUserWidget(root, username, homeHref, workstation, tiles);
  return { homeHref, workstation, tiles };
}

// Zurück-Knopf oben links in den Bedienansichten: der im Benutzer-Feld unten rechts wird leicht übersehen.
function mountHomeBar(root: HTMLElement, homeHref: string | undefined, workstation: boolean) {
  const view = root.firstElementChild as HTMLElement | null;
  if (!homeHref || !view || !/^omp-console-(view|board)$/.test(view.localName)) return;
  const link = document.createElement("a");
  link.href = homeHref;
  link.dataset.role = "home-bar";
  link.textContent = `← ${t(workstation ? "op.home.back" : "auth.switchWorkflow").replace("🏠 ", "")}`;
  link.style.cssText =
    "font-family:var(--omp-font);font-size:var(--omp-font-size-sm);color:var(--omp-text);text-decoration:none;" +
    "padding:4px 12px;border:1px solid var(--omp-border);background:var(--omp-surface-raised);";
  createConsoleBar(root, view).appendChild(link);
}

// Bugfix 2026-07-27: eigener Leerzustand für einen reinen Operator mit
// echten Bindungen, dessen zugewiesene(r) Workflow(s) aktuell nicht
// laufen — weder Engineering noch Workflow-Auswahl passen hier (s.
// renderShell). Kein Live-Refresh (bewusst dasselbe, bereits
// bestehende Muster wie renderWorkflowPicker direkt darunter — auch
// die Workflow-Auswahl aktualisiert sich nicht selbst, falls währenddessen
// ein weiterer Workflow startet; ein manueller Neu-laden-Knopf reicht,
// symmetrisch zum Nachbar-Screen statt eines Alleingangs nur hier).
function renderTilesUnavailable(root: HTMLElement) {
  const retry = document.createElement("a");
  retry.href = location.href;
  retry.textContent = t("op.tiles.retry");
  retry.className = "oh-btn";
  const center = renderLanding(root, { title: t("op.home.title"), icon: "⚠", body: [retry] });
  const msg = document.createElement("p");
  msg.textContent = t("op.tiles.unavailable");
  msg.className = "oh-text";
  msg.dataset.role = "tiles-unavailable";
  center.insertBefore(msg, retry);
}

function renderNoActiveConsole(root: HTMLElement) {
  // Countdown bis zum nächsten geplanten Start eines bedienbaren Workflows (blendet sich ohne Plan aus).
  const upcoming = document.createElement("omp-upcoming-start");
  upcoming.style.color = "var(--omp-text)";
  renderLanding(root, {
    title: t("op.noWorkflow.title"),
    text: t("op.noWorkflow.text"),
    icon: "⏳",
    body: [upcoming, landingButton(t("op.reload"), () => location.reload())],
  });
  // Sobald ein zugewiesener Workflow läuft, die Seite selbst neu laden statt auf „Neu laden“ zu warten.
  visibleInterval(async () => {
    try {
      const { consoles } = await fetchConsoles();
      if (consoles.length > 0) location.reload();
    } catch {
      // nächster Versuch in 10 s
    }
  }, 10_000);
}

// Kapitel 12 Teil 5: "Workflow-Auswahl (nur gebundene Workflows, als
// Kachel-Liste — die schmale Vorstufe des §22.3-Katalog-Grids)". Reine
// <a href>-Navigation (kein Client-Router nötig): der Orchestrator
// liefert index.html für jede /console/*-Route bereits per SPA-Fallback
// (httpapi.spaFallback), ein normaler Seitenwechsel reicht.
function renderWorkflowPicker(root: HTMLElement, consoles: ConsoleEntry[], workflowIds: string[]) {
  const grid = landingGrid();
  for (const workflowId of workflowIds) {
    const entriesForWorkflow = consoles.filter((c) => c.workflowId === workflowId);
    const label = entriesForWorkflow[0]?.workflowLabel ?? workflowId;
    grid.append(
      landingCard(`/console/${encodeURIComponent(workflowId)}`, "▣", label, entriesForWorkflow.length === 1 ? t("op.roles.one") : t("op.roles.many", { n: entriesForWorkflow.length }), true),
    );
  }
  renderLanding(root, { title: t("op.pickWorkflow"), body: [grid] });
}

// Einlösen eines Support-Links fehlgeschlagen (abgelaufen, widerrufen, falsch): kurze Meldung über der Anmeldung.
function alert_support_error(root: HTMLElement, message: string) {
  const note = document.createElement("div");
  note.setAttribute("data-role", "support-link-error");
  note.style.cssText = "position:fixed;top:0;left:0;right:0;z-index:5000;padding:10px 16px;background:#7a2a2a;color:#fff;font:14px system-ui,sans-serif;text-align:center;";
  note.textContent = `${t("sup.access.linkFailed")}: ${message}`;
  document.body.append(note);
  setTimeout(() => note.remove(), 12000);
  void root;
}

async function boot() {
  const root = document.getElementById("shell-root");
  if (!root) return;

  // Abhör-Dienst gehört der Shell, nicht dem Panel (s. listen.ts).
  installListenService();

  // Kap. 40.2: Stream-Deck-Test/Simulator, Seite ohne Konsolen-Kontext.
  if (location.pathname === "/streamdeck-sim") {
    root.replaceChildren(document.createElement("omp-streamdeck-sim"));
    return;
  }

  // Support-Link (#support=…): vor der Anmeldeprüfung einlösen, damit der Zugang gleich gilt.
  const supportError = await redeemSupportLink();
  if (supportError) alert_support_error(root, supportError);
  const { authRequired, authenticated, username, bootstrapBlocked } = await whoami();
  if (bootstrapBlocked) {
    const box = document.createElement("div");
    box.setAttribute("data-role", "bootstrap-blocked");
    box.style.cssText = "max-width:640px;margin:10vh auto;padding:24px;font:15px/1.5 system-ui,sans-serif;border:1px solid #888;border-radius:0;";
    const h = document.createElement("h2");
    h.textContent = t("boot.blocked.title");
    const ul = document.createElement("ul");
    for (const k of ["boot.blocked.local", "boot.blocked.open", "boot.blocked.token"] as const) {
      const li = document.createElement("li");
      li.textContent = t(k);
      ul.append(li);
    }
    const p = document.createElement("p");
    p.textContent = t("boot.blocked.intro");
    box.append(h, p, ul);
    root.replaceChildren(box);
    return;
  }
  if (!authRequired || authenticated) installToastCodes();

  if (authRequired && !authenticated) {
    showLoginOverlay(root, () => {
      installToastCodes();
      renderShell(root, null).then(({ homeHref, workstation, tiles }) => {
        // Nutzername erst nach dem Login bekannt — ein zweiter,
        // günstiger whoami()-Aufruf statt den Login-Response-Body
        // durchzureichen, hält showLoginOverlay von Shell-Kenntnis frei.
        whoami().then(({ username }) => {
          if (username) mountUserWidget(root, username, homeHref, workstation, tiles);
        });
      });
    });
    return;
  }

  await renderShell(root, authRequired ? (username ?? null) : null);
}

boot();
