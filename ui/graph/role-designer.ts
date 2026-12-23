// <omp-role-designer> — grafischer Workflow-Designer (Kapitel 12 Teil 6,
// docs/END-GOAL-FEATURES.md §12.3g, ARCHITECTURE.md §22.3 Punkt 1:
// "technisch eine Variante des bestehenden SVG-Graph-Editors ... aber
// auf Rollen statt konkreten Node-Instanzen ... Derselbe Zeichen-/
// Gruppierungs-Code (ui/graph/*), andere Datenquelle (Workflow-Objekt
// statt Live-Registry) — keine zweite Implementierung").
//
// Bewusst ein eigenes, zweites DOM-bindendes Element statt eines
// "Design-Modus"-Flags in <omp-flow-canvas> selbst: flow-canvas.ts ist
// laut seinem eigenen Kopfkommentar bereits in "reine Koordinaten-/
// Kompatibilitäts-/Gruppenlogik" (geometry.ts/compatibility.ts/
// groups.ts, per `deno test` geprüft, DOM-frei) und einen DOM-/Fetch-/
// EventSource-bindenden Rest aufgeteilt — genau diese reine
// Koordinatenlogik (geometry.ts: Pan/Zoom, Kachel-/Port-Layout) wird
// hier eins zu eins wiederverwendet, "derselbe Code" also für den Teil,
// der tatsächlich geteilt werden kann, ohne die SSE-/Live-Registry-
// gekoppelte flow-canvas.ts (2400+ Zeilen, zentrale Datei für den
// produktiven Betrieb) um einen zweiten, grundverschiedenen
// Datenquellen-Pfad zu erweitern — das Regressionsrisiko dafür wäre
// erheblich größer als der Nutzen einer einzigen gemeinsamen Klasse
// (docs/decisions.md 2026-07-18).
//
// Deckt Rollen + Rolle→Rolle-Verbindungs-Template ab (die eigentliche
// "Graph"-Substanz eines Workflows) — Titel/Beschreibung/Tags/
// Kategorie/Auflösung/Zeitpläne bleiben bewusst beim bestehenden
// Text-Formular (ui/shell/workflows-view.ts, Kapitel 12 Teil 1/6):
// derselbe Workflow lässt sich abwechselnd grafisch (Topologie) und
// per Formular (Metadaten) bearbeiten, keine doppelte Formular-UI für
// bereits vollständig vorhandene Felder.
import { setRule } from "../kit/validate.ts";
import { t, t as tt } from "../shell/i18n.ts";
import {
  defaultPosition,
  HEADER_HEIGHT,
  IDENTITY_VIEWPORT,
  MIN_BODY_HEIGHT,
  NODE_WIDTH,
  type Point,
  screenToWorld,
  type Viewport,
  zoomAt,
} from "./geometry.ts";
import { STANDARD_FORMATS, uniqueRoleName } from "./roles.ts";
import {
  addConnection,
  type DraftConnection,
  type DraftRole,
  isAnchorRole,
  removeRole,
  renameRole,
  standbyCandidates,
} from "./role-designer-logic.ts";
import { apiFetch } from "../shell/connection.ts";
import { type RoleGroup, renameRoleInGroups } from "./workflow-groups-logic.ts";
import { showToast } from "../kit/omp-toast.ts";
import { confirmDialog } from "../kit/omp-confirm.ts";
import { CARD_TYPES } from "./capture-card-logic.ts";

export type { DraftConnection, DraftRole };

const SVG_NS = "http://www.w3.org/2000/svg";
const DRAG_THRESHOLD_PX = 3;
// Nutzerwunsch 2026-07-29: Scaler-Zielformat war im grafischen Designer
// nirgends wählbar (nur im Text-Formular, workflows-view.ts) — die
// Kachel bekommt deshalb eine zusätzliche Zeile für das
// Format-Dropdown, TILE_HEIGHT wächst entsprechend (Anker-/
// Body-Positionen hängen unten bereits dynamisch von TILE_HEIGHT ab,
// keine weiteren Anpassungen nötig).
const FORMAT_ROW_HEIGHT = 22;
// K7 Teil 4 (docs/END-GOAL-FEATURES.md §7.4, Hot-Standby): zweite Zeile
// unter dem Format-Dropdown für "Standby für: <Rolle>" — gleiches Muster
// wie FORMAT_ROW_HEIGHT seinerzeit, TILE_HEIGHT wächst entsprechend.
const STANDBY_ROW_HEIGHT = 22;
// D6 Teil 4 (ARCHITECTURE.md §6.1 Erweiterung 2026-07-13 Punkt 2): dritte
// Zeile für die Placement-Eskalation dieser Rolle — gleiches Muster wie
// FORMAT_ROW_HEIGHT/STANDBY_ROW_HEIGHT.
const PLACEMENT_ROW_HEIGHT = 22;
// Nutzerfund 2026-08-13 ("Rollen-Editor muss intuitiver werden"): der
// Host war bisher nur beim Anlegen einer Rolle über die Toolbar wählbar
// (Text "nodeType @ hostId" danach nur noch statisch angezeigt) — vierte
// Zeile macht ihn nachträglich änderbar, gleiches Baumuster wie
// FORMAT_ROW_HEIGHT.
const HOST_ROW_HEIGHT = 22;
// Nutzerwunsch 2026-08-14 ("dynamische Anzahl an Mischerebenen... jede
// mit eigenem Output", Teil 3): fünfte Zeile für role.mixerLevels —
// gleiches Baumuster wie FORMAT_ROW_HEIGHT/HOST_ROW_HEIGHT, aber ihr
// Inhalt bleibt für jede Rolle AUSSER nodeType==="omp-video-mixer-me"
// leer/versteckt (s. `#renderRoleTile`) statt die Zeile ganz wegzulassen
// — vermeidet eine pro-Rolle unterschiedliche TILE_HEIGHT (hätte alle
// zwölf TILE_HEIGHT-Verwendungsstellen, u. a. Anker-/Verbindungs-
// Positionen, auf eine Pro-Rolle-Funktion umstellen müssen), Kosten ist
// eine minimal höhere Kachel für Nicht-Mixer-Rollen.
const MIXER_LEVELS_ROW_HEIGHT = 22;
// Nutzerauftrag 2026-08-20 (im Anschluss an den DeckLink-Crash-Loop-Fix,
// s. role-designer-logic.ts DraftRole.requiredIoPort-Doku): sechste Zeile
// für die Richtung des geclaimten physischen I/O-Ports — gleiches
// Baumuster wie MIXER_LEVELS_ROW_HEIGHT, nur für nodeType==="omp-capture-card"
// sichtbar, jede andere Rolle lässt die Zeile leer/versteckt.
const IO_PORT_ROW_HEIGHT = 22;
const TILE_HEIGHT =
  MIN_BODY_HEIGHT +
  HEADER_HEIGHT +
  HOST_ROW_HEIGHT +
  FORMAT_ROW_HEIGHT +
  STANDBY_ROW_HEIGHT +
  PLACEMENT_ROW_HEIGHT +
  MIXER_LEVELS_ROW_HEIGHT +
  IO_PORT_ROW_HEIGHT;
// Nutzerfund 2026-08-13: 6px-Anker waren ein zu kleines, präzisions-
// abhängiges Ziel zum Verbinden — auf 9px vergrößert (weiterhin klein
// genug, um bei TILE_HEIGHT nicht zu dominieren).
const ANCHOR_RADIUS = 9;

interface CatalogEntry {
  type: string;
  label: string;
  // Ausgangs-Anker (Kapitel 39.6): Rollen dieses Typs sind nicht entfernbar.
  anchor?: boolean;
}

// Nutzerauftrag 2026-09-21 ("role-designer.ts Host-Selects auch damit
// ergänzen"): gleiches Wire-Format wie flow-canvas.ts' eigene (bewusst
// duplizierte, s. dortige Moduldoku) HostMetrics-Deklaration.
interface HostMetrics {
  cpuPercent: number;
  memUsedBytes: number;
  memTotalBytes: number;
  receivedAt: string;
}

interface HostEntry {
  id: string;
  label: string;
  metrics?: HostMetrics;
}

// Gleicher Schwellwert wie flow-canvas.ts'/hosts-view.ts'
// HOST_ONLINE_THRESHOLD_MS: ein Host gilt als online, wenn seine letzte
// Telemetrie nicht älter als das Dreifache des Host-Agent-Sende-
// Intervalls (5s) ist.
const HOST_ONLINE_THRESHOLD_MS = 15000;

function isHostOnline(metrics?: HostMetrics): boolean {
  return !!metrics && Date.now() - Date.parse(metrics.receivedAt) < HOST_ONLINE_THRESHOLD_MS;
}

// Baut Label-Präfix + Options-Farbe/Tooltip für einen Host-Options-
// Eintrag — von beiden Host-Selects (Toolbar-#hostPreference und
// per-Rolle) genutzt, damit online/offline an beiden Stellen gleich
// aussieht.
function hostOptionStatus(host: HostEntry): { online: boolean; prefix: string; color: string; title: string } {
  const online = isHostOnline(host.metrics);
  return {
    online,
    prefix: online ? "● " : "○ ",
    color: online ? "" : "#e05252",
    title: online
      ? t("rd.514366")
      : host.metrics
        ? t("rd.eda8d2", { p0: new Date(host.metrics.receivedAt).toLocaleTimeString() })
        : t("rd.61ea4b"),
  };
}

// Färbt das GESCHLOSSENE <select> selbst rot ein, wenn der aktuell
// gewählte Host offline ist — der Options-Präfix oben ist nur beim
// Aufklappen sichtbar (gleiches Muster wie flow-canvas.ts'
// #renderPaletteList).
function applyHostSelectStatus(select: HTMLSelectElement, hosts: HostEntry[]) {
  const selected = hosts.find((h) => h.id === select.value);
  const offline = !!selected && !isHostOnline(selected.metrics);
  select.style.color = offline ? "#e05252" : "";
  select.style.borderColor = offline ? "#c0392b" : "";
}

// Wire-Format identisch zu workflows.Workflow (nur die für den Designer
// gebrauchten Felder) — s. orchestrator/internal/workflows/types.go.
interface WorkflowDto {
  id: string;
  name: string;
  status: string;
  definition: {
    roles: DraftRole[];
    connections: DraftConnection[];
    settings?: { isolated?: boolean };
    groups?: RoleGroup[];
  };
}

// Nutzerwunsch 2026-08-13 ("drag-and-drop und undo/redo bauen"): ein
// Snapshot deckt bewusst NUR die Graph-Substanz ab (Rollen, Verbindungen,
// Positionen) — nicht #name (Workflow-Name-Textfeld hat sein eigenes,
// natives Undo im Browser) und nicht #editingRoleName/#drag (reiner
// UI-Zustand, kein fachlicher Bearbeitungsschritt).
interface DesignerSnapshot {
  roles: DraftRole[];
  connections: DraftConnection[];
  positions: Record<string, Point>;
}

type DesignerDragState =
  | { kind: "pan"; startScreen: Point; startViewport: Viewport; moved: boolean }
  | { kind: "tile"; role: string; startScreen: Point; startWorld: Point; moved: boolean; snapshotBefore: DesignerSnapshot }
  | { kind: "connect"; fromRole: string; fromWorld: Point; currentScreen: Point };

// Kapitel 12 Teil 1 (§12.3c): Bearbeiten einer bestehenden Definition
// ist nur in "stopped"/"paused" erlaubt (workflows.Service.Update) —
// derselbe Zustand, den auch das Text-Formular voraussetzt
// (ui/shell/workflows-view.ts #renderWorkflowRow "isIdle"). Der
// Designer öffnet sich für andere Zustände erst gar nicht (s.
// workflows-view.ts #openRoleDesigner).
export class RoleDesigner extends HTMLElement {
  #workflowId: string | null = null;
  #name = "";
  #roles: DraftRole[] = [];
  #connections: DraftConnection[] = [];
  #positions: Record<string, Point> = {};
  #viewport: Viewport = { ...IDENTITY_VIEWPORT };
  #catalog: CatalogEntry[] = [];
  #hosts: HostEntry[] = [];
  // Kap. 103: Namen der angelegten MXL-Domains (ohne Standard) für die Domain-Auswahl je Rolle.
  #domainNames: string[] = [];
  // Abgeschotteter Workflow: die Auswahl bietet zusätzlich „workflow“ (die eigene Domain, für Brücken) an.
  #isolated = false;
  // Die geladene Definition: beim Speichern bleiben Felder erhalten, die der Designer nicht bearbeitet
  // (Einstellungen, Zeitpläne, Beschreibung) — sonst gingen sie verloren.
  #loadedDefinition: WorkflowDto["definition"] | null = null;
  #drag: DesignerDragState | null = null;
  #saving = false;
  // Nutzerwunsch 2026-07-30 ("sprechender Name" je Service/Stream, s.
  // `renameRole`-Doku in role-designer-logic.ts): welche Kachel gerade
  // per Doppelklick auf ihren Namen im Umbenennen-Modus ist (Textfeld
  // statt statischem `<text>`) — nur eine gleichzeitig, `#render()`
  // baut bei jeder Mutation ohnehin alle Kacheln neu auf.
  #editingRoleName: string | null = null;
  // Nutzerwunsch 2026-08-13 ("drag-and-drop und undo/redo bauen"): Katalog-
  // Palette links (Ziehen ODER Klicken legt eine Rolle an) ersetzt das
  // bisherige toolbar-typeSelect-Dropdown; #hostPreference ist der globale
  // "Zielhost der nächsten Rolle"-Wert, den vorher nur die toolbar-
  // Closure kannte — jetzt auch von #renderPalette()/Drop-Handler
  // gebraucht, deshalb als Feld statt lokaler Variable.
  #paletteFilterQuery = "";
  #hostPreference = "";
  // Undo/Redo: Stapel von Snapshots VOR der jeweiligen Änderung (klassisches
  // Command-Pattern-light ohne eigene Command-Objekte — bei der über-
  // schaubaren Datengröße hier (wenige Rollen/Verbindungen) ist ein voller
  // Struktur-Snapshot pro Schritt einfacher und robuster als differenzielle
  // Undo-Operationen je Aktionstyp). Deckelung auf 50 Einträge, damit ein
  // sehr langer Bearbeitungsmarathon nicht unbegrenzt Speicher aufbaut.
  #undoStack: DesignerSnapshot[] = [];
  #redoStack: DesignerSnapshot[] = [];
  #undoBtn: HTMLButtonElement | null = null;
  #redoBtn: HTMLButtonElement | null = null;
  #onKeyDown = (ev: KeyboardEvent) => {
    const active = document.activeElement;
    if (active instanceof HTMLInputElement || active instanceof HTMLSelectElement || active instanceof HTMLTextAreaElement) {
      return; // natives Undo/Redo im Textfeld (z. B. Rollen-Umbenennen) nicht überschreiben.
    }
    if (!(ev.ctrlKey || ev.metaKey)) return;
    const key = ev.key.toLowerCase();
    if (key === "z" && !ev.shiftKey) {
      ev.preventDefault();
      this.#undo();
    } else if (key === "y" || (key === "z" && ev.shiftKey)) {
      ev.preventDefault();
      this.#redo();
    }
  };

  #svg!: SVGSVGElement;
  #viewportGroup!: SVGGElement;
  #toolbar!: HTMLElement;
  #palette!: HTMLDivElement;
  #rubberBand: SVGLineElement | null = null;

  connectedCallback() {
    this.style.cssText = "display:block;position:relative;width:100%;height:100%;box-sizing:border-box;";

    const svg = document.createElementNS(SVG_NS, "svg") as SVGSVGElement;
    svg.setAttribute("data-role", "role-designer-canvas");
    // `height:100%` explizit setzen, nicht nur `top`/`bottom`: SVG ist ein
    // "replaced element" — dessen `auto`-Höhe wird bei `position:absolute`
    // NICHT aus `top`+`bottom` berechnet (das gilt nur für Nicht-Replaced-
    // Elemente, CSS2.1 §10.6.4 vs. §10.6.5), sondern fällt ohne explizite
    // Höhe auf die UA-Standardgröße für Replaced-Elemente zurück (300×150,
    // live per CDP gemessen: exakt 150px unabhängig von der Fenstergröße).
    // Rollen-Kacheln in einer zweiten/weiteren Zeile (ab `translate(x,200)`)
    // lagen dadurch zwar sichtbar (SVG `overflow:visible`), aber außerhalb
    // der eigentlichen Hit-Test-Box des Canvas — `document.elementFromPoint`
    // (in `#finishConnect`) traf dort nie den Anker, jede Verbindung zu/von
    // einer zweiten Zeile ging beim Speichern verloren (Bug-Report: Viewer
    // ohne Vorschau, weil PGM→Viewer nie tatsächlich gezogen werden konnte).
    // left:180px statt 0: Katalog-Palette (s. #renderPalette) nimmt den
    // Platz links ein, gleiches Layout-Muster wie flow-canvas.ts' eigene
    // Palette (dort width:160px, hier 180px wegen etwas längerer Labels).
    svg.style.cssText = "position:absolute;top:40px;left:180px;right:0;width:calc(100% - 180px);height:calc(100% - 40px);background:#1e1e1e;touch-action:none;";
    const viewportGroup = document.createElementNS(SVG_NS, "g");
    svg.appendChild(viewportGroup);
    this.#svg = svg;
    this.#viewportGroup = viewportGroup;

    svg.addEventListener("pointerdown", (ev) => this.#onCanvasPointerDown(ev));
    svg.addEventListener("pointermove", (ev) => this.#onPointerMove(ev));
    svg.addEventListener("pointerup", (ev) => this.#onPointerUp(ev));
    svg.addEventListener("pointercancel", (ev) => this.#onPointerUp(ev));
    svg.addEventListener("wheel", (ev) => this.#onWheel(ev), { passive: false });
    // Drag-and-Drop (Nutzerwunsch 2026-08-13): dragover MUSS preventDefault()
    // aufrufen, sonst verweigert der Browser den drop komplett (Standard-
    // verhalten: kein gültiges Drop-Ziel).
    svg.addEventListener("dragover", (ev) => {
      ev.preventDefault();
      if (ev.dataTransfer) ev.dataTransfer.dropEffect = "copy";
    });
    svg.addEventListener("drop", (ev) => {
      ev.preventDefault();
      const nodeType = ev.dataTransfer?.getData("text/plain");
      if (!nodeType) return;
      const world = screenToWorld(this.#screenPoint(ev), this.#viewport);
      // Kachel unter dem Cursor zentrieren statt ihre Ecke an den Drop-Punkt
      // zu setzen — fühlt sich beim Ziehen sonst spürbar "verschoben" an.
      this.#addRole(nodeType, this.#hostPreference, { x: world.x - NODE_WIDTH / 2, y: world.y - TILE_HEIGHT / 2 });
    });

    const toolbar = document.createElement("div");
    toolbar.setAttribute("data-role", "role-designer-toolbar");
    toolbar.style.cssText =
      "position:absolute;top:0;left:0;right:0;height:40px;background:#252525;color:#ddd;" +
      "font-family:var(--omp-font,sans-serif);font-size:12px;display:flex;align-items:center;" +
      "gap:8px;padding:0 8px;box-sizing:border-box;z-index:10;";
    this.#toolbar = toolbar;

    const palette = document.createElement("div");
    palette.setAttribute("data-role", "role-designer-palette");
    palette.style.cssText =
      "position:absolute;top:40px;left:0;bottom:0;width:180px;background:#252525;color:#ddd;" +
      "font-family:var(--omp-font,sans-serif);padding:8px;overflow-y:auto;box-sizing:border-box;" +
      "border-right:1px solid #444;z-index:10;";
    this.#palette = palette;

    this.append(toolbar, palette, svg);
    window.addEventListener("keydown", this.#onKeyDown);
    this.#loadCatalogAndHosts();
    this.#renderToolbar();
    this.#renderPalette();
    this.#render();
  }

  disconnectedCallback() {
    window.removeEventListener("keydown", this.#onKeyDown);
  }

  // Öffnet den Designer für einen neuen, noch nicht gespeicherten
  // Entwurf (workflowId=null) oder zum Bearbeiten einer bestehenden,
  // bereits gestoppten/pausierten Definition.
  async open(workflowId: string | null) {
    this.#workflowId = workflowId;
    this.#loadedDefinition = null;
    this.#isolated = false;
    if (workflowId) {
      try {
        const res = await apiFetch(`/api/v1/workflows/${workflowId}`);
        if (res.ok) {
          const wf = (await res.json()) as WorkflowDto;
          this.#name = wf.name;
          this.#roles = wf.definition.roles.map((r) => ({ ...r }));
          this.#isolated = wf.definition.settings?.isolated === true;
          this.#loadedDefinition = wf.definition;
          this.#connections = wf.definition.connections.map((c) => ({ ...c }));
        }
      } catch {
        showToast(t("rd.cc1bd0"));
      }
    } else {
      this.#name = "";
      this.#roles = [];
      this.#connections = [];
    }
    this.#positions = {};
    this.#roles.forEach((r, i) => {
      this.#positions[r.name] = defaultPosition(i);
    });
    // Neuer Workflow/neue Definition geladen — eine alte Undo-Historie
    // würde sonst über den Wechsel hinweg fälschlich auf diesem neuen
    // Stand weiterarbeiten.
    this.#undoStack = [];
    this.#redoStack = [];
    this.#renderToolbar();
    this.#render();
  }

  async #loadCatalogAndHosts() {
    try {
      const [catalogRes, hostsRes, domainsRes] = await Promise.all([
        apiFetch("/api/v1/catalog"),
        apiFetch("/api/v1/hosts"),
        apiFetch("/api/v1/admin/mxl/domains").catch(() => null),
      ]);
      if (catalogRes.ok) this.#catalog = await catalogRes.json();
      if (hostsRes.ok) this.#hosts = await hostsRes.json();
      if (domainsRes?.ok) {
        const d = (await domainsRes.json()) as { domains?: { name: string; default?: boolean }[] };
        this.#domainNames = (d.domains ?? []).filter((x) => !x.default).map((x) => x.name);
      }
      this.#renderToolbar();
      this.#renderPalette();
      // Bug (gefunden bei Nutzerauftrag 2026-09-21, "role-designer.ts
      // Host-Selects auch damit ergänzen"): ohne diesen Re-Render blieb
      // #render() beim ersten synchronen Aufruf in connectedCallback()
      // (VOR Abschluss dieses Fetches) auf #hosts=[] eingefroren — jeder
      // Rollen-Host-Select zeigte dauerhaft nur "(lokal)", ein bereits
      // gesetzter, real registrierter hostId erschien fälschlich als
      // "nicht registriert", bis irgendeine andere Mutation (Rolle
      // hinzufügen, Ziehen, Undo) zufällig einen Re-Render auslöste.
      this.#render();
    } catch {
      // Katalog/Hosts optional für die Palette — "+ Rolle" bleibt ohne
      // sie funktionslos (leere Auswahl), kein harter Fehler.
    }
  }

  // `position` optional: gesetzt vom Drop-Handler (Ziehen aus der Palette
  // an eine bestimmte Canvas-Stelle), sonst Standardposition wie bisher
  // (Klick auf einen Palette-Eintrag).
  #addRole(nodeType: string, hostId: string, position?: Point) {
    if (!nodeType) return;
    this.#pushUndo();
    const used = new Set(this.#roles.map((r) => r.name));
    const name = uniqueRoleName(nodeType, used);
    // requiredIoPort (s. role-designer-logic.ts DraftRole-Doku): eine
    // Capture-Card-Rolle ohne geclaimten Port kann mit echter Hardware
    // ohnehin nie funktionieren (kein Anschluss gewählt) — direkt
    // beim Anlegen gesetzt statt einer Rolle, die erst nachträglich per
    // Dropdown "scharf" gemacht werden müsste. Default "in" (Ingest,
    // Teil 1) — Nutzer kann unten auf "out" umstellen.
    const requiredIoPort = nodeType === "omp-capture-card" ? { cardType: "decklink", direction: "in" } : undefined;
    this.#roles.push({ name, nodeType, hostId: hostId || undefined, requiredIoPort });
    this.#positions[name] = position ?? this.#nextDefaultPosition();
    this.#render();
  }

  #nextDefaultPosition(): Point {
    return defaultPosition(this.#roles.length - 1);
  }

  // --- Undo/Redo (Nutzerwunsch 2026-08-13) ---

  #snapshot(): DesignerSnapshot {
    return {
      roles: this.#roles.map((r) => ({ ...r })),
      connections: this.#connections.map((c) => ({ ...c })),
      positions: Object.fromEntries(Object.entries(this.#positions).map(([k, v]) => [k, { ...v }])),
    };
  }

  // Snapshot des Zustands VOR der jetzt beginnenden Änderung — jede
  // mutierende Aktion ruft dies unmittelbar vor der eigentlichen Mutation
  // auf. Löscht den Redo-Stapel (klassisches Undo/Redo-Verhalten: ein neuer
  // Schritt macht die alte "Zukunft" ungültig).
  #pushUndo() {
    this.#pushUndoSnapshot(this.#snapshot());
  }

  #pushUndoSnapshot(snapshot: DesignerSnapshot) {
    this.#undoStack.push(snapshot);
    if (this.#undoStack.length > 50) this.#undoStack.shift();
    this.#redoStack = [];
    this.#updateHistoryButtons();
  }

  #applySnapshot(snapshot: DesignerSnapshot) {
    this.#roles = snapshot.roles.map((r) => ({ ...r }));
    this.#connections = snapshot.connections.map((c) => ({ ...c }));
    this.#positions = Object.fromEntries(Object.entries(snapshot.positions).map(([k, v]) => [k, { ...v }]));
    this.#editingRoleName = null;
    this.#drag = null;
    this.#render();
    this.#updateHistoryButtons();
  }

  #undo() {
    if (this.#undoStack.length === 0) return;
    const previous = this.#undoStack.pop()!;
    this.#redoStack.push(this.#snapshot());
    this.#applySnapshot(previous);
  }

  #redo() {
    if (this.#redoStack.length === 0) return;
    const next = this.#redoStack.pop()!;
    this.#undoStack.push(this.#snapshot());
    this.#applySnapshot(next);
  }

  #updateHistoryButtons() {
    if (this.#undoBtn) this.#undoBtn.disabled = this.#undoStack.length === 0;
    if (this.#redoBtn) this.#redoBtn.disabled = this.#redoStack.length === 0;
  }

  // Nutzerfund 2026-08-13 ("Rollen-Editor muss intuitiver werden"): das
  // Entfernen einer Rolle hatte bisher KEINE Bestätigung, obwohl es
  // still ihre Verbindungen UND jede Standby-Zuordnung darauf mitreißt
  // (s. removeRole-Doku, role-designer-logic.ts) — ein einzelner
  // Fehlklick auf das kleine "×" konnte unbemerkt Verkabelung verlieren.
  // Nachricht nennt den tatsächlichen Umfang des Verlusts, statt immer
  // pauschal zu warnen (eine isolierte Rolle ohne Verbindungen/Standby-
  // Bezug braucht keine dramatische Formulierung).
  async #removeRole(name: string) {
    const target = this.#roles.find((r) => r.name === name);
    if (target && isAnchorRole(target, this.#catalog)) {
      showToast(t("anchor.noRemove"));
      return;
    }
    const hasConnections = this.#connections.some((c) => c.fromRole === name || c.toRole === name);
    const hasStandbyRef = this.#roles.some((r) => r.standbyFor === name);
    let message = t("rd.e80be5", { p0: name });
    if (hasConnections || hasStandbyRef) {
      const losses = [hasConnections && t("rd.14ab7f"), hasStandbyRef && t("rd.30eb50")]
        .filter((x): x is string => !!x)
        .join(t("rd.7ada64"));
      message = t("rd.62beac", { p0: name, p1: losses });
    }
    if (!(await confirmDialog(message, { confirmLabel: t("rd.513d30") }))) return;
    this.#pushUndo();
    const result = removeRole(this.#roles, this.#connections, name);
    this.#roles = result.roles;
    this.#connections = result.connections;
    delete this.#positions[name];
    this.#render();
  }

  #renameRole(oldName: string, newName: string) {
    const result = renameRole(this.#roles, this.#connections, oldName, newName);
    this.#editingRoleName = null;
    if (!result.ok) {
      if (newName.trim() && newName.trim() !== oldName) {
        showToast(t("rd.a65046", { p0: newName.trim() }));
      }
      this.#render();
      return;
    }
    // Gruppen des Flow-Editors (nur durchgereicht) folgen der Umbenennung.
    if (this.#loadedDefinition?.groups) {
      const groups = renameRoleInGroups(this.#loadedDefinition.groups, oldName, newName.trim());
      this.#loadedDefinition = { ...this.#loadedDefinition, groups };
    }
    this.#pushUndo();
    this.#roles = result.roles;
    this.#connections = result.connections;
    if (this.#positions[oldName]) {
      this.#positions[newName.trim()] = this.#positions[oldName];
      delete this.#positions[oldName];
    }
    this.#render();
  }

  #removeConnection(index: number) {
    this.#pushUndo();
    this.#connections = this.#connections.filter((_, i) => i !== index);
    this.#render();
  }

  async #save() {
    const roles = this.#roles.filter((r) => r.name && r.nodeType);
    if (!this.#name || roles.length === 0) {
      showToast(t("rd.fb8aa5"));
      return;
    }
    const body = {
      name: this.#name,
      definition: { ...this.#loadedDefinition, roles, connections: this.#connections },
    };
    this.#saving = true;
    this.#renderToolbar();
    try {
      const res = await apiFetch(this.#workflowId ? `/api/v1/workflows/${this.#workflowId}` : "/api/v1/workflows", {
        method: this.#workflowId ? "PUT" : "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      });
      if (!res.ok) {
        showToast(t("rd.616d9c", { p0: await res.text() }));
        return;
      }
      this.dispatchEvent(new CustomEvent("designer-saved", { bubbles: true }));
    } catch (err) {
      showToast(t("rd.616d9c", { p0: err }));
    } finally {
      this.#saving = false;
      this.#renderToolbar();
    }
  }

  #close() {
    this.dispatchEvent(new CustomEvent("designer-closed", { bubbles: true }));
  }

  // --- Toolbar ---

  #renderToolbar() {
    this.#toolbar.replaceChildren();

    const nameInput = document.createElement("input");
    nameInput.placeholder = t("rd.b2d236");
    nameInput.value = this.#name;
    nameInput.style.cssText = "width:180px;";
    nameInput.addEventListener("input", () => {
      this.#name = nameInput.value;
    });
    this.#toolbar.appendChild(nameInput);

    const hostSelect = document.createElement("select");
    hostSelect.title = t("rd.dc352f");
    const localOpt = document.createElement("option");
    localOpt.value = "";
    localOpt.textContent = "(lokal)";
    hostSelect.appendChild(localOpt);
    for (const host of this.#hosts) {
      const opt = document.createElement("option");
      opt.value = host.id;
      const status = hostOptionStatus(host);
      opt.textContent = `${status.prefix}${host.label}`;
      opt.style.color = status.color;
      opt.title = status.title;
      hostSelect.appendChild(opt);
    }
    hostSelect.value = this.#hostPreference;
    applyHostSelectStatus(hostSelect, this.#hosts);
    hostSelect.addEventListener("change", () => {
      this.#hostPreference = hostSelect.value;
      applyHostSelectStatus(hostSelect, this.#hosts);
    });
    this.#toolbar.appendChild(hostSelect);

    // Nutzerwunsch 2026-08-13 ("drag-and-drop und undo/redo bauen"): das
    // frühere Ein-Klick-Dropdown ("Typ wählen legt sofort an") ist jetzt
    // die Katalog-Palette links (#renderPalette) — Klick dort tut
    // dasselbe (Standardposition), Ziehen zusätzlich mit Positionskontrolle.
    const undoBtn = document.createElement("button");
    undoBtn.textContent = t("rd.008897");
    undoBtn.title = t("rd.281e1f");
    undoBtn.disabled = this.#undoStack.length === 0;
    undoBtn.addEventListener("click", () => this.#undo());
    this.#toolbar.appendChild(undoBtn);
    this.#undoBtn = undoBtn;

    const redoBtn = document.createElement("button");
    redoBtn.textContent = tt("y.redo");
    redoBtn.title = t("rd.d84dd6");
    redoBtn.disabled = this.#redoStack.length === 0;
    redoBtn.addEventListener("click", () => this.#redo());
    this.#toolbar.appendChild(redoBtn);
    this.#redoBtn = redoBtn;

    const spacer = document.createElement("span");
    spacer.style.flex = "1";
    this.#toolbar.appendChild(spacer);

    const hint = document.createElement("span");
    hint.style.cssText = "color:#999;";
    hint.textContent =
      t("rd.c90d8d") +
      t("rd.de5aed") +
      t("rd.e743cd");
    this.#toolbar.appendChild(hint);

    const saveBtn = document.createElement("button");
    saveBtn.textContent = this.#saving ? t("rd.b55aba") : this.#workflowId ? t("rd.b97d23") : t("rd.6212ff");
    saveBtn.className = "omp-btn-primary";
    saveBtn.disabled = this.#saving;
    saveBtn.addEventListener("click", () => this.#save());
    this.#toolbar.appendChild(saveBtn);

    const closeBtn = document.createElement("button");
    closeBtn.textContent = t("rd.8311b9");
    closeBtn.addEventListener("click", () => this.#close());
    this.#toolbar.appendChild(closeBtn);
  }

  // --- Palette (Nutzerwunsch 2026-08-13: "drag-and-drop bauen") ---
  //
  // Ersetzt das frühere toolbar-typeSelect-Dropdown. Jeder Katalog-
  // Eintrag ist sowohl klickbar (legt die Rolle an der Standardposition
  // an, exakt das bisherige Verhalten) als auch per natives HTML5-Drag
  // auf die Fläche ziehbar (legt sie an der Drop-Position an) — dieselbe
  // #addRole()-Methode bedient beide Wege, nur mit/ohne explizite
  // Position. Gleiches Grundmuster (Suchfeld, alphabetisch sortiert,
  // Fokus-Erhalt beim Neu-Rendern) wie flow-canvas.ts' #renderPaletteList,
  // aber bewusst eine eigene, kleinere Kopie statt geteiltem Code — s.
  // Kopfkommentar dieser Datei zur Begründung, warum flow-canvas.ts und
  // der Designer hier getrennt bleiben.
  #renderPalette() {
    const searchWasFocused =
      this.#palette.querySelector<HTMLInputElement>('[data-role="designer-palette-search"]') === document.activeElement;
    const searchSelectionStart = searchWasFocused ? (document.activeElement as HTMLInputElement).selectionStart : null;

    this.#palette.replaceChildren();

    const heading = document.createElement("div");
    heading.textContent = t("rd.322f5f");
    heading.style.cssText = "font-size:12px;font-weight:600;margin-bottom:6px;color:#ddd;";
    this.#palette.appendChild(heading);

    if (this.#catalog.length === 0) {
      const empty = document.createElement("p");
      empty.textContent = t("rd.0926c5");
      empty.style.cssText = "color:#999;font-size:11px;";
      this.#palette.appendChild(empty);
      return;
    }

    const searchInput = document.createElement("input");
    searchInput.setAttribute("data-role", "designer-palette-search");
    searchInput.type = "search";
    searchInput.placeholder = t("rd.26fdfa");
    searchInput.value = this.#paletteFilterQuery;
    searchInput.style.cssText = "width:100%;box-sizing:border-box;margin-bottom:6px;font-size:11px;";
    searchInput.addEventListener("input", () => {
      this.#paletteFilterQuery = searchInput.value;
      this.#renderPalette();
    });
    this.#palette.appendChild(searchInput);
    if (searchWasFocused) {
      searchInput.focus();
      if (searchSelectionStart !== null) searchInput.setSelectionRange(searchSelectionStart, searchSelectionStart);
    }

    const query = this.#paletteFilterQuery.trim().toLowerCase();
    const filtered = (query === ""
      ? this.#catalog
      : this.#catalog.filter((e) => e.label.toLowerCase().includes(query) || e.type.toLowerCase().includes(query)))
      .slice()
      .sort((a, b) => a.label.localeCompare(b.label));

    if (filtered.length === 0) {
      const empty = document.createElement("p");
      empty.textContent = t("rd.c977e2");
      empty.style.cssText = "color:#999;font-size:11px;";
      this.#palette.appendChild(empty);
      return;
    }

    for (const entry of filtered) {
      const item = document.createElement("div");
      item.setAttribute("data-role", "designer-palette-item");
      item.setAttribute("data-node-type", entry.type);
      item.draggable = true;
      item.textContent = `+ ${entry.label}`;
      item.title =
        t("rd.da4ea0", { p0: entry.label }) +
        t("rd.8e078a");
      item.style.cssText =
        "padding:4px 6px;margin-bottom:4px;border:1px solid #444;border-radius:0;cursor:grab;" +
        "background:#2a2a2a;color:#ddd;font-size:11px;user-select:none;";
      item.addEventListener("dragstart", (ev) => {
        ev.dataTransfer?.setData("text/plain", entry.type);
        if (ev.dataTransfer) ev.dataTransfer.effectAllowed = "copy";
      });
      item.addEventListener("click", () => this.#addRole(entry.type, this.#hostPreference));
      this.#palette.appendChild(item);
    }
  }

  // --- Rendering ---

  #render() {
    this.#viewportGroup.replaceChildren();
    this.#viewportGroup.setAttribute("transform", `translate(${this.#viewport.x},${this.#viewport.y}) scale(${this.#viewport.scale})`);

    this.#connections.forEach((conn, i) => {
      this.#viewportGroup.appendChild(this.#renderConnectionLine(conn, i));
    });
    this.#connections.forEach((conn, i) => {
      const marker = this.#renderConnectionDeleteMarker(conn, i);
      if (marker) this.#viewportGroup.appendChild(marker);
    });
    for (const role of this.#roles) {
      this.#viewportGroup.appendChild(this.#renderRoleTile(role));
    }
    if (this.#drag?.kind === "connect") {
      this.#viewportGroup.appendChild(this.#renderRubberBand(this.#drag));
    }
  }

  #tileCenter(name: string): Point {
    const pos = this.#positions[name] ?? { x: 0, y: 0 };
    return { x: pos.x + NODE_WIDTH / 2, y: pos.y + TILE_HEIGHT / 2 };
  }

  #outputAnchor(name: string): Point {
    const pos = this.#positions[name] ?? { x: 0, y: 0 };
    return { x: pos.x + NODE_WIDTH, y: pos.y + TILE_HEIGHT / 2 };
  }

  #inputAnchor(name: string): Point {
    const pos = this.#positions[name] ?? { x: 0, y: 0 };
    return { x: pos.x, y: pos.y + TILE_HEIGHT / 2 };
  }

  // Nutzerfund 2026-08-13 ("Rollen-Editor muss intuitiver werden"):
  // vorher nur über die winzige 8px-"×"-Blase auf der exakten
  // Kantenmitte löschbar (#renderConnectionDeleteMarker, bleibt als
  // präzises Ziel zusätzlich bestehen) — jetzt zusätzlich über die
  // gesamte sichtbare Linie klickbar, per unsichtbarem, breiterem
  // "Hit-Strich" darunter (gleiches Muster wie ein üblicher SVG-
  // Klickziel-Trick: ein breiter, transparenter Strich fängt den Klick,
  // der schmale sichtbare bleibt optisch unverändert). Hover hebt die
  // Linie hervor, damit klar ist, dass sie interaktiv ist.
  #renderConnectionLine(conn: DraftConnection, index: number): SVGGElement {
    const from = this.#outputAnchor(conn.fromRole);
    const to = this.#inputAnchor(conn.toRole);

    const g = document.createElementNS(SVG_NS, "g");
    g.setAttribute("data-role", "template-edge-group");

    const hitLine = document.createElementNS(SVG_NS, "line");
    hitLine.setAttribute("x1", String(from.x));
    hitLine.setAttribute("y1", String(from.y));
    hitLine.setAttribute("x2", String(to.x));
    hitLine.setAttribute("y2", String(to.y));
    hitLine.setAttribute("stroke", "transparent");
    hitLine.setAttribute("stroke-width", "14");
    hitLine.style.cursor = "pointer";

    const line = document.createElementNS(SVG_NS, "line");
    line.setAttribute("data-role", "template-edge");
    line.setAttribute("x1", String(from.x));
    line.setAttribute("y1", String(from.y));
    line.setAttribute("x2", String(to.x));
    line.setAttribute("y2", String(to.y));
    line.setAttribute("stroke", "#5b9bd5");
    line.setAttribute("stroke-width", "2");
    line.setAttribute("stroke-dasharray", "4 4");
    line.style.pointerEvents = "none";

    const title = document.createElementNS(SVG_NS, "title");
    title.textContent = t("rd.64b0b3", { p0: conn.fromRole, p1: conn.toRole });
    hitLine.appendChild(title);

    hitLine.addEventListener("pointerenter", () => line.setAttribute("stroke", "#8ec1ea"));
    hitLine.addEventListener("pointerleave", () => line.setAttribute("stroke", "#5b9bd5"));
    hitLine.addEventListener("pointerdown", (ev) => {
      ev.stopPropagation();
      this.#removeConnection(index);
    });

    g.appendChild(hitLine);
    g.appendChild(line);
    return g;
  }

  // Kleiner klickbarer "×"-Kreis auf der Kantenmitte zum Entfernen einer
  // Verbindung — beide Rollen müssen noch eine gültige Position haben
  // (sollte immer zutreffen, defensiv geprüft statt anzunehmen).
  #renderConnectionDeleteMarker(conn: DraftConnection, index: number): SVGGElement | null {
    if (!this.#positions[conn.fromRole] || !this.#positions[conn.toRole]) return null;
    const from = this.#outputAnchor(conn.fromRole);
    const to = this.#inputAnchor(conn.toRole);
    const mid = { x: (from.x + to.x) / 2, y: (from.y + to.y) / 2 };

    const g = document.createElementNS(SVG_NS, "g");
    g.setAttribute("data-role", "template-edge-delete");
    g.setAttribute("transform", `translate(${mid.x},${mid.y})`);
    g.style.cursor = "pointer";

    const circle = document.createElementNS(SVG_NS, "circle");
    circle.setAttribute("r", "8");
    circle.setAttribute("fill", "#333");
    circle.setAttribute("stroke", "#5b9bd5");
    g.appendChild(circle);

    const text = document.createElementNS(SVG_NS, "text");
    text.setAttribute("x", "-3");
    text.setAttribute("y", "4");
    text.setAttribute("fill", "#ddd");
    text.setAttribute("font-size", "11");
    text.textContent = "×";
    g.appendChild(text);

    g.addEventListener("pointerdown", (ev) => {
      ev.stopPropagation();
      this.#removeConnection(index);
    });
    return g;
  }

  // Textfeld-Ersatz für die Namens-`<text>` einer Kachel im
  // Umbenennen-Modus (`#editingRoleName`) — gleiches `foreignObject`-
  // Muster wie das Format-`<select>` weiter unten.
  #renderRoleNameEditor(oldName: string): SVGForeignObjectElement {
    const editObject = document.createElementNS(SVG_NS, "foreignObject") as SVGForeignObjectElement;
    editObject.setAttribute("x", "6");
    editObject.setAttribute("y", "2");
    editObject.setAttribute("width", String(NODE_WIDTH - 26));
    editObject.setAttribute("height", String(HEADER_HEIGHT - 4));
    editObject.addEventListener("pointerdown", (ev) => ev.stopPropagation());

    const input = document.createElement("input");
    input.type = "text";
    input.value = oldName;
    input.style.cssText =
      "width:100%;height:100%;box-sizing:border-box;font-size:12px;font-family:inherit;" +
      "background:#1e1e1e;color:#f0f0f0;border:1px solid #5b9bd5;border-radius:0;padding:0 3px;";

    let settled = false;
    const commit = () => {
      if (settled) return;
      settled = true;
      this.#renameRole(oldName, input.value);
    };
    const cancel = () => {
      if (settled) return;
      settled = true;
      this.#editingRoleName = null;
      this.#render();
    };
    input.addEventListener("keydown", (ev) => {
      if (ev.key === "Enter") {
        ev.preventDefault();
        commit();
      } else if (ev.key === "Escape") {
        ev.preventDefault();
        cancel();
      }
    });
    input.addEventListener("blur", commit);
    editObject.appendChild(input);
    // `#render()` hängt das Element frisch ein — Fokus erst nach dem
    // eigentlichen DOM-Insert möglich (`g.appendChild` im Aufrufer läuft
    // synchron danach), ein Mikrotask reicht.
    queueMicrotask(() => {
      input.focus();
      input.select();
    });
    return editObject;
  }

  #renderRoleTile(role: DraftRole): SVGGElement {
    const pos = this.#positions[role.name] ?? { x: 0, y: 0 };
    const g = document.createElementNS(SVG_NS, "g");
    g.setAttribute("data-role", "role-tile");
    g.setAttribute("data-role-name", role.name);
    g.setAttribute("transform", `translate(${pos.x},${pos.y})`);

    const body = document.createElementNS(SVG_NS, "rect");
    body.setAttribute("width", String(NODE_WIDTH));
    body.setAttribute("height", String(TILE_HEIGHT));
    body.setAttribute("rx", "0");
    body.setAttribute("fill", "#2a2a2a");
    body.setAttribute("stroke", "#5b9bd5");
    body.setAttribute("stroke-width", "2");
    body.setAttribute("stroke-dasharray", "6 3");
    body.style.cursor = "move";
    body.addEventListener("pointerdown", (ev) => this.#onTilePointerDown(ev, role.name));
    g.appendChild(body);

    if (this.#editingRoleName === role.name) {
      g.appendChild(this.#renderRoleNameEditor(role.name));
    } else {
      const nameText = document.createElementNS(SVG_NS, "text");
      nameText.setAttribute("data-role", "role-tile-name");
      nameText.setAttribute("x", "8");
      nameText.setAttribute("y", String(HEADER_HEIGHT / 2 + 4));
      nameText.setAttribute("fill", "#f0f0f0");
      nameText.setAttribute("font-size", "12");
      nameText.textContent = role.name;
      nameText.style.cursor = "text";
      // Muss Pointer-Events selbst fangen (dblclick zum Umbenennen) —
      // dafür wie bei `removeBtn`/`formatSelect` explizit stoppen, sonst
      // bubbelt derselbe Klick bis zum `<svg>` durch und startet
      // zusätzlich `#onCanvasPointerDown`s Canvas-Pan.
      nameText.addEventListener("pointerdown", (ev) => ev.stopPropagation());
      nameText.addEventListener("dblclick", (ev) => {
        ev.stopPropagation();
        this.#editingRoleName = role.name;
        this.#render();
      });
      const title = document.createElementNS(SVG_NS, "title");
      title.textContent =
        t("rd.50a83a");
      nameText.appendChild(title);
      g.appendChild(nameText);

      // Nutzerfund 2026-08-13: Doppelklick zum Umbenennen war die
      // EINZIGE Möglichkeit und nirgends sichtbar (nur ein <title>-
      // Tooltip) — ein immer sichtbares Stift-Symbol macht die Funktion
      // entdeckbar, ohne das bestehende Doppelklick-Verhalten zu ändern.
      const renameIcon = document.createElementNS(SVG_NS, "text");
      renameIcon.setAttribute("data-role", "role-tile-rename");
      renameIcon.setAttribute("x", String(NODE_WIDTH - 30));
      renameIcon.setAttribute("y", String(HEADER_HEIGHT / 2 + 4));
      renameIcon.setAttribute("fill", "#999");
      renameIcon.setAttribute("font-size", "11");
      renameIcon.textContent = "✎";
      renameIcon.style.cursor = "pointer";
      renameIcon.addEventListener("pointerdown", (ev) => ev.stopPropagation());
      renameIcon.addEventListener("click", (ev) => {
        ev.stopPropagation();
        this.#editingRoleName = role.name;
        this.#render();
      });
      const renameTitle = document.createElementNS(SVG_NS, "title");
      renameTitle.textContent = t("rd.cd85cd");
      renameIcon.appendChild(renameTitle);
      g.appendChild(renameIcon);
    }

    const typeText = document.createElementNS(SVG_NS, "text");
    typeText.setAttribute("x", "8");
    typeText.setAttribute("y", String(HEADER_HEIGHT + 16));
    typeText.setAttribute("fill", "#999");
    typeText.setAttribute("font-size", "11");
    typeText.textContent = role.nodeType;
    typeText.style.pointerEvents = "none";
    g.appendChild(typeText);

    // Nutzerfund 2026-08-13: Host nachträglich änderbar (s.
    // HOST_ROW_HEIGHT-Doku) — gleiches foreignObject-Baumuster wie
    // formatSelect/standbySelect/placementSelect unten.
    const hostObject = document.createElementNS(SVG_NS, "foreignObject");
    hostObject.setAttribute("x", "6");
    hostObject.setAttribute("y", String(HEADER_HEIGHT + MIN_BODY_HEIGHT));
    hostObject.setAttribute("width", String(NODE_WIDTH - 12));
    hostObject.setAttribute("height", String(HOST_ROW_HEIGHT));
    hostObject.addEventListener("pointerdown", (ev) => ev.stopPropagation());
    const hostSelect = document.createElement("select");
    hostSelect.title = t("rd.d9e1ac");
    hostSelect.style.cssText =
      "width:100%;font-size:10px;background:#1e1e1e;color:#ddd;border:1px solid #444;box-sizing:border-box;";
    const hostLocalOpt = document.createElement("option");
    hostLocalOpt.value = "";
    hostLocalOpt.textContent = t("rd.f60d6f");
    if (!role.hostId) hostLocalOpt.selected = true;
    hostSelect.appendChild(hostLocalOpt);
    for (const host of this.#hosts) {
      const opt = document.createElement("option");
      opt.value = host.id;
      const status = hostOptionStatus(host);
      opt.textContent = t("rd.ee4ff2", { p0: status.prefix, p1: host.label });
      opt.style.color = status.color;
      opt.title = status.title;
      if (host.id === role.hostId) opt.selected = true;
      hostSelect.appendChild(opt);
    }
    // Zeigt einen gesetzten, aber unbekannten hostId ehrlich statt ihn
    // stillschweigend als "(lokal)" darzustellen (z. B. ein inzwischen
    // abgemeldeter Host) — verschwindet automatisch, sobald der Host
    // wieder in `#hosts` auftaucht oder der Nutzer aktiv umschaltet.
    if (role.hostId && !this.#hosts.some((h) => h.id === role.hostId)) {
      const unknownOpt = document.createElement("option");
      unknownOpt.value = role.hostId;
      unknownOpt.textContent = t("rd.3b742a", { p0: role.hostId });
      unknownOpt.selected = true;
      hostSelect.appendChild(unknownOpt);
    }
    applyHostSelectStatus(hostSelect, this.#hosts);
    hostSelect.addEventListener("change", () => {
      this.#pushUndo();
      role.hostId = hostSelect.value || undefined;
      applyHostSelectStatus(hostSelect, this.#hosts);
    });
    // Kap. 103: Domain-Auswahl neben dem Host (gleiche Zeile, damit die Kachelhöhe unverändert bleibt) — nur, wenn es
    // angelegte Domains gibt oder die Rolle schon eine trägt.
    if (this.#isolated || this.#domainNames.length > 0 || role.domain || role.nodeType === "omp-mxl-bridge") {
      const row = document.createElement("div");
      row.style.cssText = "display:flex;gap:4px;width:100%;";
      hostSelect.style.width = "58%";
      const domainSelect = document.createElement("select");
      domainSelect.title = t("rd.domain.hint");
      domainSelect.style.cssText =
        "width:42%;font-size:10px;background:#1e1e1e;color:#ddd;border:1px solid #444;box-sizing:border-box;";
      const wfDefault = document.createElement("option");
      wfDefault.value = "";
      wfDefault.textContent = t("rd.domain.inherit");
      domainSelect.appendChild(wfDefault);
      const own = this.#isolated ? ["workflow"] : [];
      const names = [...new Set(["default", ...own, ...this.#domainNames, ...(role.domain ? [role.domain] : [])])];
      for (const n of names) {
        const opt = document.createElement("option");
        opt.value = n;
        opt.textContent = `⬡ ${n}`;
        if (n === role.domain) opt.selected = true;
        domainSelect.appendChild(opt);
      }
      domainSelect.addEventListener("change", () => {
        this.#pushUndo();
        role.domain = domainSelect.value || undefined;
      });
      row.append(hostSelect, domainSelect);
      // Domain-Brücke: dritte Auswahl „→ Ziel“ (Domain der geschriebenen Flows); Domain oben = Eingang.
      if (role.nodeType === "omp-mxl-bridge") {
        hostSelect.style.width = "36%";
        domainSelect.style.width = "32%";
        const targetSelect = document.createElement("select");
        targetSelect.title = t("rd.domain.target");
        targetSelect.style.cssText =
          "width:32%;font-size:10px;background:#1e1e1e;color:#ddd;border:1px solid #444;box-sizing:border-box;";
        const none = document.createElement("option");
        none.value = "";
        none.textContent = t("rd.domain.targetPick");
        targetSelect.appendChild(none);
        for (const n of [...new Set(["default", ...own, ...this.#domainNames, ...(role.targetDomain ? [role.targetDomain] : [])])]) {
          const opt = document.createElement("option");
          opt.value = n;
          opt.textContent = `→ ${n}`;
          if (n === role.targetDomain) opt.selected = true;
          targetSelect.appendChild(opt);
        }
        targetSelect.addEventListener("change", () => {
          this.#pushUndo();
          role.targetDomain = targetSelect.value || undefined;
        });
        row.append(targetSelect);
      }
      hostObject.appendChild(row);
    } else {
      hostObject.appendChild(hostSelect);
    }
    g.appendChild(hostObject);

    const formatObject = document.createElementNS(SVG_NS, "foreignObject");
    formatObject.setAttribute("x", "6");
    formatObject.setAttribute("y", String(HEADER_HEIGHT + MIN_BODY_HEIGHT + HOST_ROW_HEIGHT));
    formatObject.setAttribute("width", String(NODE_WIDTH - 12));
    formatObject.setAttribute("height", String(FORMAT_ROW_HEIGHT));
    // pointerdown darf nicht bis zum <svg> durchbubbeln — sonst startet
    // ein Klick ins Dropdown stattdessen einen Canvas-Pan (kein Listener
    // auf `g` selbst, nur auf `body`/den Ankern, s. Kopfkommentar zur
    // Pointer-Interaktion unten).
    formatObject.addEventListener("pointerdown", (ev) => ev.stopPropagation());
    const formatSelect = document.createElement("select");
    formatSelect.title = t("rd.d48d37");
    formatSelect.style.cssText =
      "width:100%;font-size:10px;background:#1e1e1e;color:#ddd;border:1px solid #444;box-sizing:border-box;";
    const formatDefaultOpt = document.createElement("option");
    formatDefaultOpt.value = "";
    formatDefaultOpt.textContent = t("rd.2c585c");
    formatSelect.appendChild(formatDefaultOpt);
    for (const name of STANDARD_FORMATS) {
      const opt = document.createElement("option");
      opt.value = name;
      opt.textContent = name;
      if (name === role.format) opt.selected = true;
      formatSelect.appendChild(opt);
    }
    formatSelect.addEventListener("change", () => {
      this.#pushUndo();
      role.format = formatSelect.value || undefined;
    });
    formatObject.appendChild(formatSelect);
    g.appendChild(formatObject);

    // K7 Teil 4 (docs/END-GOAL-FEATURES.md §7.4/§7.7, Hot-Standby):
    // "Standby für: <Rolle>"-Dropdown, gleiches Baumuster wie der
    // Format-Dropdown oben. Kandidatenliste kommt aus standbyCandidates
    // (role-designer-logic.ts, reine Funktion) — nur Rollen desselben
    // NodeTypes ohne bereits bestehende Standby-Bindung, das Backend
    // (workflows.validate) bleibt die eigentliche Durchsetzung.
    const standbyObject = document.createElementNS(SVG_NS, "foreignObject");
    standbyObject.setAttribute("x", "6");
    standbyObject.setAttribute("y", String(HEADER_HEIGHT + MIN_BODY_HEIGHT + HOST_ROW_HEIGHT + FORMAT_ROW_HEIGHT));
    standbyObject.setAttribute("width", String(NODE_WIDTH - 12));
    standbyObject.setAttribute("height", String(STANDBY_ROW_HEIGHT));
    standbyObject.addEventListener("pointerdown", (ev) => ev.stopPropagation());
    const standbySelect = document.createElement("select");
    standbySelect.title = t("rd.f53db2");
    standbySelect.style.cssText =
      "width:100%;font-size:10px;background:#1e1e1e;color:#ddd;border:1px solid #444;box-sizing:border-box;";
    const standbyNoneOpt = document.createElement("option");
    standbyNoneOpt.value = "";
    standbyNoneOpt.textContent = t("rd.7ce364");
    standbySelect.appendChild(standbyNoneOpt);
    for (const candidate of standbyCandidates(this.#roles, role)) {
      const opt = document.createElement("option");
      opt.value = candidate.name;
      opt.textContent = t("rd.2238e9", { p0: candidate.name });
      if (candidate.name === role.standbyFor && !role.standbyLive) opt.selected = true;
      standbySelect.appendChild(opt);
      // Kap. 109: Live-Standby (rendert mit, bekommt dieselben Eingänge) — Wert "<Rolle>\u0001live".
      const liveOpt = document.createElement("option");
      liveOpt.value = candidate.name + "\u0001live";
      liveOpt.textContent = t("rd.standbylive", { p0: candidate.name });
      if (candidate.name === role.standbyFor && role.standbyLive) liveOpt.selected = true;
      standbySelect.appendChild(liveOpt);
    }
    standbySelect.addEventListener("change", () => {
      this.#pushUndo();
      const [target, mode] = standbySelect.value.split("\u0001");
      role.standbyFor = target || undefined;
      role.standbyLive = target && mode === "live" ? true : undefined;
      this.#render();
    });
    standbyObject.appendChild(standbySelect);
    g.appendChild(standbyObject);

    // D6 Teil 4 (ARCHITECTURE.md §6.1 Erweiterung 2026-07-13 Punkt 2):
    // Placement-Eskalation bei Host-Überlast — gleiches Baumuster wie
    // Format-/Standby-Dropdown oben. "auto-confirm-window" blendet
    // zusätzlich ein Zahlenfeld für das Bestätigungsfenster (Sekunden)
    // ein, leer = Backend-Default (30s, s. workflows.DefaultConfirmWindowSeconds).
    const placementObject = document.createElementNS(SVG_NS, "foreignObject");
    placementObject.setAttribute("x", "6");
    placementObject.setAttribute(
      "y",
      String(HEADER_HEIGHT + MIN_BODY_HEIGHT + HOST_ROW_HEIGHT + FORMAT_ROW_HEIGHT + STANDBY_ROW_HEIGHT),
    );
    placementObject.setAttribute("width", String(NODE_WIDTH - 12));
    placementObject.setAttribute("height", String(PLACEMENT_ROW_HEIGHT));
    placementObject.addEventListener("pointerdown", (ev) => ev.stopPropagation());
    const placementWrap = document.createElement("div");
    placementWrap.style.cssText = "display:flex;gap:2px;width:100%;box-sizing:border-box;";
    const placementSelect = document.createElement("select");
    placementSelect.title =
      t("rd.b94a25");
    placementSelect.style.cssText =
      "flex:1;min-width:0;font-size:10px;background:#1e1e1e;color:#ddd;border:1px solid #444;box-sizing:border-box;";
    const windowInput = document.createElement("input");
    windowInput.type = "number";
    windowInput.min = "1";
    windowInput.placeholder = "30s";
    windowInput.title = t("rd.a92c96");
    windowInput.style.cssText =
      "width:44px;font-size:10px;background:#1e1e1e;color:#ddd;border:1px solid #444;box-sizing:border-box;";
    windowInput.value = role.placement?.confirmWindowSeconds ? String(role.placement.confirmWindowSeconds) : "";
    windowInput.style.display = role.placement?.escalation === "auto-confirm-window" ? "" : "none";
    windowInput.addEventListener("change", () => {
      this.#pushUndo();
      const n = parseInt(windowInput.value, 10);
      role.placement = {
        escalation: role.placement?.escalation,
        confirmWindowSeconds: Number.isFinite(n) && n > 0 ? n : undefined,
      };
    });
    const placementOptions: Array<[string, string]> = [
      ["", t("rd.dfb4af")],
      ["auto-confirm-window", t("rd.87c900")],
      ["auto", t("rd.41cdd7")],
      ["pinned", t("rd.placementPinned")],
    ];
    for (const [value, label] of placementOptions) {
      const opt = document.createElement("option");
      opt.value = value;
      opt.textContent = label;
      if (value === (role.placement?.escalation ?? "")) opt.selected = true;
      placementSelect.appendChild(opt);
    }
    placementSelect.addEventListener("change", () => {
      this.#pushUndo();
      const escalation = placementSelect.value || undefined;
      role.placement = escalation ? { escalation, confirmWindowSeconds: role.placement?.confirmWindowSeconds } : undefined;
      this.#render();
    });
    placementWrap.appendChild(placementSelect);
    placementWrap.appendChild(windowInput);
    placementObject.appendChild(placementWrap);
    g.appendChild(placementObject);

    // Nutzerwunsch 2026-08-14 ("dynamische Anzahl an Mischerebenen"),
    // bekannte Lücke aus Teil 3 geschlossen: bislang war role.mixerLevels
    // nur per Roh-JSON/API setzbar. Gleiches foreignObject-Baumuster wie
    // die Zeilen oben, aber nur für nodeType==="omp-video-mixer-me"
    // sichtbar (s. MIXER_LEVELS_ROW_HEIGHT-Doku) — jede andere Rolle
    // lässt die Zeile leer/versteckt statt sie ganz wegzulassen.
    const mixerLevelsObject = document.createElementNS(SVG_NS, "foreignObject");
    mixerLevelsObject.setAttribute("x", "6");
    mixerLevelsObject.setAttribute(
      "y",
      String(
        HEADER_HEIGHT + MIN_BODY_HEIGHT + HOST_ROW_HEIGHT + FORMAT_ROW_HEIGHT + STANDBY_ROW_HEIGHT +
          PLACEMENT_ROW_HEIGHT,
      ),
    );
    mixerLevelsObject.setAttribute("width", String(NODE_WIDTH - 12));
    mixerLevelsObject.setAttribute("height", String(MIXER_LEVELS_ROW_HEIGHT));
    mixerLevelsObject.addEventListener("pointerdown", (ev) => ev.stopPropagation());
    if (role.nodeType === "omp-video-mixer-me") {
      const mixerLevelsWrap = document.createElement("div");
      mixerLevelsWrap.style.cssText = "display:flex;align-items:center;gap:4px;width:100%;box-sizing:border-box;";
      const mixerLevelsLabel = document.createElement("span");
      mixerLevelsLabel.textContent = t("rd.0a298f");
      mixerLevelsLabel.style.cssText = "font-size:10px;color:#999;white-space:nowrap;";
      const mixerLevelsInput = document.createElement("input");
      mixerLevelsInput.type = "number";
      mixerLevelsInput.min = "1";
      mixerLevelsInput.max = "8";
      mixerLevelsInput.placeholder = "1";
      mixerLevelsInput.title =
        t("rd.0618c4");
      mixerLevelsInput.style.cssText =
        "width:40px;font-size:10px;background:#1e1e1e;color:#ddd;border:1px solid #444;box-sizing:border-box;";
      mixerLevelsInput.value = role.mixerLevels ? String(role.mixerLevels) : "";
      mixerLevelsInput.addEventListener("change", () => {
        this.#pushUndo();
        const n = parseInt(mixerLevelsInput.value, 10);
        role.mixerLevels = Number.isFinite(n) && n > 1 ? n : undefined;
        mixerLevelsInput.value = role.mixerLevels ? String(role.mixerLevels) : "";
      });
      mixerLevelsWrap.appendChild(mixerLevelsLabel);
      mixerLevelsWrap.appendChild(mixerLevelsInput);
      mixerLevelsObject.appendChild(mixerLevelsWrap);
    } else if (role.nodeType === "omp-gst" || role.nodeType === "omp-gst-pkg") {
      // Eigene GStreamer-Pipeline (Kapitel 110): Vorlage und Startwerte dieser Rolle (Role.Env).
      const row = document.createElement("div");
      row.style.cssText = "display:flex;align-items:center;gap:4px;width:100%;box-sizing:border-box;";
      const listId = `gst-templates-${role.name}`;
      const list = document.createElement("datalist");
      list.id = listId;
      // „web-overlay“ bringt nur das Container-Paket mit.
      const shipped = ["test-pattern", "colour", "rtp-audio-out"];
      for (const id of role.nodeType === "omp-gst-pkg" ? [...shipped, "web-overlay"] : shipped) {
        const o = document.createElement("option");
        o.value = id;
        list.appendChild(o);
      }
      const field = (key: "OMP_GST_TEMPLATE" | "OMP_GST_PARAMS", placeholder: string, title: string) => {
        const input = document.createElement("input");
        input.type = "text";
        input.placeholder = placeholder;
        input.title = title;
        input.setAttribute("aria-label", title);
        input.setAttribute("data-role", key === "OMP_GST_TEMPLATE" ? "gst-template" : "gst-params");
        input.style.cssText =
          "flex:1;min-width:0;font-size:10px;background:#1e1e1e;color:#ddd;border:1px solid #444;box-sizing:border-box;";
        input.value = role.env?.[key] ?? "";
        if (key === "OMP_GST_PARAMS") setRule(input, "object");
        input.addEventListener("change", () => {
          this.#pushUndo();
          const env = { ...(role.env ?? {}) };
          if (input.value.trim()) env[key] = input.value.trim();
          else delete env[key];
          role.env = Object.keys(env).length > 0 ? env : undefined;
          input.value = role.env?.[key] ?? "";
        });
        return input;
      };
      const template = field("OMP_GST_TEMPLATE", "test-pattern", t("gst.templateTitle"));
      template.setAttribute("list", listId);
      row.append(template, field("OMP_GST_PARAMS", t("gst.paramsPlaceholder"), t("gst.paramsTitle")), list);
      mixerLevelsObject.appendChild(row);
    } else if (isAnchorRole(role, this.#catalog)) {
      // Ausgangs-Anker (Kapitel 39.6): Puffertiefe dieses Workflows (Role.Env OMP_BUFFER_MS).
      const depthWrap = document.createElement("div");
      depthWrap.style.cssText = "display:flex;align-items:center;gap:4px;width:100%;box-sizing:border-box;";
      const depthLabel = document.createElement("span");
      depthLabel.textContent = t("anchor.depthLabel");
      depthLabel.style.cssText = "font-size:10px;color:#999;white-space:nowrap;";
      const depthInput = document.createElement("input");
      depthInput.type = "number";
      depthInput.min = "100";
      depthInput.max = "20000";
      depthInput.step = "100";
      depthInput.placeholder = "2500";
      depthInput.title = t("anchor.depthTitle");
      depthInput.setAttribute("data-role", "anchor-depth");
      depthInput.style.cssText =
        "width:64px;font-size:10px;background:#1e1e1e;color:#ddd;border:1px solid #444;box-sizing:border-box;";
      depthInput.value = role.env?.OMP_BUFFER_MS ?? "";
      depthInput.addEventListener("change", () => {
        this.#pushUndo();
        const n = parseInt(depthInput.value, 10);
        const env = { ...(role.env ?? {}) };
        if (Number.isFinite(n) && n >= 100) env.OMP_BUFFER_MS = String(Math.min(n, 20000));
        else delete env.OMP_BUFFER_MS;
        role.env = Object.keys(env).length > 0 ? env : undefined;
        depthInput.value = role.env?.OMP_BUFFER_MS ?? "";
      });
      depthWrap.appendChild(depthLabel);
      depthWrap.appendChild(depthInput);
      mixerLevelsObject.appendChild(depthWrap);
    }
    g.appendChild(mixerLevelsObject);

    // Nutzerauftrag 2026-08-20 (im Anschluss an den DeckLink-Crash-Loop-
    // Fix): Richtung des geclaimten physischen I/O-Ports — gleiches
    // Baumuster wie die mixerLevels-Zeile oben, nur für
    // nodeType==="omp-capture-card" sichtbar. cardType und Richtung wählt der Nutzer
    // (bislang einziges I/O-Karten-nodeType, s. DraftRole-Doku) — nur die
    // Richtung ist wählbar.
    const ioPortObject = document.createElementNS(SVG_NS, "foreignObject");
    ioPortObject.setAttribute("x", "6");
    ioPortObject.setAttribute(
      "y",
      String(
        HEADER_HEIGHT + MIN_BODY_HEIGHT + HOST_ROW_HEIGHT + FORMAT_ROW_HEIGHT + STANDBY_ROW_HEIGHT +
          PLACEMENT_ROW_HEIGHT + MIXER_LEVELS_ROW_HEIGHT,
      ),
    );
    ioPortObject.setAttribute("width", String(NODE_WIDTH - 12));
    ioPortObject.setAttribute("height", String(IO_PORT_ROW_HEIGHT));
    ioPortObject.addEventListener("pointerdown", (ev) => ev.stopPropagation());
    if (role.nodeType === "omp-capture-card") {
      const ioPortSelect = document.createElement("select");
      ioPortSelect.title =
        t("rd.e7cb49");
      ioPortSelect.style.cssText =
        "width:100%;font-size:10px;background:#1e1e1e;color:#ddd;border:1px solid #444;box-sizing:border-box;";
      // Leere Option = kein Claim (unverändertes Alt-Verhalten, gleiche
      // "unset" -Konvention wie formatSelect oben) statt eines
      // irreführenden vorausgewählten "Eingang" für Rollen, die (z. B.
      // aus einer vor diesem Feature gespeicherten Definition) tatsächlich
      // requiredIoPort===undefined haben — #addRole setzt es für NEUE
      // Rollen direkt auf "in", s. dortige Doku.
      // Eine Rolle belegt einen Anschluss (Hersteller + Richtung) oder beide Richtungen eines Geräts; mehrere Anschlüsse einer Karte
      // wählt der Start-Assistent im Node-Katalog (eine Instanz, alle Ein-/Ausgänge). "Ein- und Ausgang" belegt
      // beide Richtungen desselben Geräts (Duplex).
      const ioPortOptions: Array<[string, string]> = [["", t("rd.59d216")]];
      for (const card of CARD_TYPES) {
        ioPortOptions.push(
          [`${card}:in`, `${card}: ${t("cc.in")}`],
          [`${card}:out`, `${card}: ${t("cc.out")}`],
          [`${card}:both`, `${card}: ${t("cc.both")}`],
        );
      }
      const current = role.requiredIoPort ? `${role.requiredIoPort.cardType}:${role.requiredIoPort.direction}` : "";
      for (const [value, label] of ioPortOptions) {
        const opt = document.createElement("option");
        opt.value = value;
        opt.textContent = label;
        if (value === current) opt.selected = true;
        ioPortSelect.appendChild(opt);
      }
      ioPortSelect.addEventListener("change", () => {
        this.#pushUndo();
        const [cardType, direction] = ioPortSelect.value.split(":");
        role.requiredIoPort = ioPortSelect.value ? { cardType, direction } : undefined;
      });
      ioPortObject.appendChild(ioPortSelect);
    }
    g.appendChild(ioPortObject);

    const removeBtn = document.createElementNS(SVG_NS, "text");
    removeBtn.setAttribute("data-role", "role-tile-remove");
    removeBtn.setAttribute("x", String(NODE_WIDTH - 14));
    removeBtn.setAttribute("y", String(HEADER_HEIGHT / 2 + 4));
    removeBtn.setAttribute("fill", "#e57373");
    removeBtn.setAttribute("font-size", "13");
    removeBtn.textContent = "×";
    removeBtn.style.cursor = "pointer";
    removeBtn.addEventListener("pointerdown", (ev) => {
      ev.stopPropagation();
      void this.#removeRole(role.name);
    });
    // Ausgangs-Anker (Kapitel 39.6): statt „×“ ein Schloss, Entfernen wird ohnehin abgelehnt.
    if (isAnchorRole(role, this.#catalog)) {
      removeBtn.textContent = "🔒";
      removeBtn.setAttribute("fill", "#9aa");
      const lockTitle = document.createElementNS(SVG_NS, "title");
      lockTitle.textContent = t("anchor.tooltip");
      removeBtn.appendChild(lockTitle);
    }
    g.appendChild(removeBtn);

    // Nutzerfund 2026-08-13 ("Rollen-Editor muss intuitiver werden"):
    // während eine Verbindung gezogen wird (this.#drag?.kind==="connect"),
    // zeigt jeder Eingangs-Anker präventiv an, ob ein Drop hier gültig
    // wäre (addConnection() rein lesend aufgerufen, kein Zustand
    // verändert — dieselbe Regel, die #finishConnect ohnehin anwendet,
    // hier nur vorab sichtbar statt erst per Toast nach dem Loslassen).
    const connectDrag = this.#drag?.kind === "connect" ? this.#drag : null;
    const inputValidity = connectDrag ? addConnection(this.#connections, connectDrag.fromRole, role.name).ok : null;

    const inputAnchor = document.createElementNS(SVG_NS, "circle");
    inputAnchor.setAttribute("data-role", "role-input-anchor");
    inputAnchor.setAttribute("cx", "0");
    inputAnchor.setAttribute("cy", String(TILE_HEIGHT / 2));
    inputAnchor.setAttribute("r", String(ANCHOR_RADIUS));
    if (inputValidity === false) {
      inputAnchor.setAttribute("fill", "#1e1e1e");
      inputAnchor.setAttribute("stroke", "#555");
      inputAnchor.style.opacity = "0.4";
    } else if (inputValidity === true) {
      inputAnchor.setAttribute("fill", "#2e7d32");
      inputAnchor.setAttribute("stroke", "#8ec97a");
    } else {
      inputAnchor.setAttribute("fill", "#1e1e1e");
      inputAnchor.setAttribute("stroke", "#5b9bd5");
      inputAnchor.addEventListener("pointerenter", () => inputAnchor.setAttribute("stroke", "#8ec1ea"));
      inputAnchor.addEventListener("pointerleave", () => inputAnchor.setAttribute("stroke", "#5b9bd5"));
    }
    inputAnchor.setAttribute("stroke-width", "2");
    g.appendChild(inputAnchor);

    const outputAnchor = document.createElementNS(SVG_NS, "circle");
    outputAnchor.setAttribute("data-role", "role-output-anchor");
    outputAnchor.setAttribute("cx", String(NODE_WIDTH));
    outputAnchor.setAttribute("cy", String(TILE_HEIGHT / 2));
    outputAnchor.setAttribute("r", String(ANCHOR_RADIUS));
    outputAnchor.setAttribute("fill", "#1e1e1e");
    outputAnchor.setAttribute("stroke", "#5b9bd5");
    outputAnchor.setAttribute("stroke-width", "2");
    outputAnchor.style.cursor = "crosshair";
    outputAnchor.addEventListener("pointerenter", () => outputAnchor.setAttribute("stroke", "#8ec1ea"));
    outputAnchor.addEventListener("pointerleave", () => outputAnchor.setAttribute("stroke", "#5b9bd5"));
    outputAnchor.addEventListener("pointerdown", (ev) => this.#onOutputAnchorPointerDown(ev, role.name));
    g.appendChild(outputAnchor);

    return g;
  }

  #renderRubberBand(drag: Extract<DesignerDragState, { kind: "connect" }>): SVGLineElement {
    if (!this.#rubberBand) {
      this.#rubberBand = document.createElementNS(SVG_NS, "line") as SVGLineElement;
      this.#rubberBand.setAttribute("data-role", "rubber-band");
      this.#rubberBand.setAttribute("stroke", "#5b9bd5");
      this.#rubberBand.setAttribute("stroke-width", "2");
      this.#rubberBand.setAttribute("stroke-dasharray", "2 2");
      // Per Live-Test gefunden: ohne dies liegt die Linie direkt über dem
      // Ziel-Anker (ihr Endpunkt IST der Mauszeiger), und
      // document.elementFromPoint() in #finishConnect trifft dann die
      // Linie statt den darunterliegenden Input-Anker — die Verbindung
      // scheitert lautlos genau am Zielpunkt. pointer-events:none nimmt
      // die rein dekorative Vorschau-Linie aus dem Hit-Test heraus.
      this.#rubberBand.style.pointerEvents = "none";
    }
    const currentWorld = screenToWorld(drag.currentScreen, this.#viewport);
    this.#rubberBand.setAttribute("x1", String(drag.fromWorld.x));
    this.#rubberBand.setAttribute("y1", String(drag.fromWorld.y));
    this.#rubberBand.setAttribute("x2", String(currentWorld.x));
    this.#rubberBand.setAttribute("y2", String(currentWorld.y));
    return this.#rubberBand;
  }

  // --- Pointer-Interaktion (spiegelt flow-canvas.ts' Pan/Zoom/Drag-
  // Muster, s. Kopfkommentar zur Begründung, warum das hier eine
  // eigene, kleinere Kopie statt einer geteilten Basisklasse ist:
  // die Zustandsmaschine (DragState) unterscheidet sich genug — kein
  // "select"/"group"-Fall, dafür fromRole statt fromPortId — dass eine
  // gemeinsame Basisklasse mehr Abstraktionsaufwand als Ersparnis
  // bedeutet hätte für nur zwei Nutzer dieser Logik.) ---

  #onCanvasPointerDown(ev: PointerEvent) {
    if (this.#drag) return;
    this.#svg.setPointerCapture(ev.pointerId);
    this.#drag = { kind: "pan", startScreen: this.#screenPoint(ev), startViewport: { ...this.#viewport }, moved: false };
  }

  #onTilePointerDown(ev: PointerEvent, roleName: string) {
    ev.stopPropagation();
    (ev.currentTarget as Element).setPointerCapture(ev.pointerId);
    const startWorld = this.#positions[roleName] ?? { x: 0, y: 0 };
    // Snapshot VOR der Bewegung mitgeführt statt sofort auf den Undo-Stapel
    // gelegt — ein reiner Klick ohne tatsächliche Bewegung (moved bleibt
    // false) soll die Historie nicht mit einem No-op-Eintrag verschmutzen
    // (s. #onPointerUp, das den Snapshot nur bei moved===true committet).
    this.#drag = {
      kind: "tile",
      role: roleName,
      startScreen: this.#screenPoint(ev),
      startWorld,
      moved: false,
      snapshotBefore: this.#snapshot(),
    };
  }

  #onOutputAnchorPointerDown(ev: PointerEvent, roleName: string) {
    ev.stopPropagation();
    this.#svg.setPointerCapture(ev.pointerId);
    this.#drag = {
      kind: "connect",
      fromRole: roleName,
      fromWorld: this.#outputAnchor(roleName),
      currentScreen: this.#screenPoint(ev),
    };
    this.#render();
  }

  #onPointerMove(ev: PointerEvent) {
    if (!this.#drag) return;
    const current = this.#screenPoint(ev);

    if (this.#drag.kind === "pan") {
      const dx = current.x - this.#drag.startScreen.x;
      const dy = current.y - this.#drag.startScreen.y;
      if (Math.hypot(dx, dy) >= DRAG_THRESHOLD_PX) this.#drag.moved = true;
      this.#viewport = { x: this.#drag.startViewport.x + dx, y: this.#drag.startViewport.y + dy, scale: this.#drag.startViewport.scale };
      this.#render();
      return;
    }

    if (this.#drag.kind === "connect") {
      this.#drag = { ...this.#drag, currentScreen: current };
      this.#render();
      return;
    }

    // kind === "tile"
    const dxScreen = current.x - this.#drag.startScreen.x;
    const dyScreen = current.y - this.#drag.startScreen.y;
    if (Math.hypot(dxScreen, dyScreen) < DRAG_THRESHOLD_PX) return;
    this.#drag.moved = true;
    const dxWorld = dxScreen / this.#viewport.scale;
    const dyWorld = dyScreen / this.#viewport.scale;
    this.#positions[this.#drag.role] = { x: this.#drag.startWorld.x + dxWorld, y: this.#drag.startWorld.y + dyWorld };
    this.#render();
  }

  #onPointerUp(ev: PointerEvent) {
    if (this.#drag?.kind === "connect") {
      this.#finishConnect(ev);
    } else if (this.#drag?.kind === "tile" && this.#drag.moved) {
      // Erst jetzt, am Ende einer TATSÄCHLICHEN Verschiebung, auf den
      // Undo-Stapel legen (s. #onTilePointerDown-Kommentar).
      this.#pushUndoSnapshot(this.#drag.snapshotBefore);
    }
    this.#drag = null;
  }

  #finishConnect(ev: PointerEvent) {
    if (this.#drag?.kind !== "connect") return;
    const fromRole = this.#drag.fromRole;
    const target = document.elementFromPoint(ev.clientX, ev.clientY);
    const anchorEl = target?.closest('[data-role="role-input-anchor"]');
    if (!anchorEl) {
      this.#render();
      return;
    }
    const tileEl = anchorEl.closest('[data-role="role-tile"]');
    const toRole = tileEl?.getAttribute("data-role-name");
    if (!toRole) {
      this.#render();
      return;
    }
    const result = addConnection(this.#connections, fromRole, toRole);
    if (!result.ok) {
      showToast(fromRole === toRole ? t("rd.c1ae46") : t("rd.af7d46"));
    } else {
      this.#pushUndo();
    }
    this.#connections = result.connections;
    this.#render();
  }

  #onWheel(ev: WheelEvent) {
    ev.preventDefault();
    const factor = ev.deltaY < 0 ? 1.1 : 1 / 1.1;
    this.#viewport = zoomAt(this.#viewport, this.#screenPoint(ev), factor);
    this.#render();
  }

  #screenPoint(ev: MouseEvent): Point {
    const rect = this.#svg.getBoundingClientRect();
    return { x: ev.clientX - rect.left, y: ev.clientY - rect.top };
  }
}

customElements.define("omp-role-designer", RoleDesigner);
