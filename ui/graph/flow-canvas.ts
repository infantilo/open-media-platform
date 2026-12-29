// <omp-flow-canvas>: rendert /api/v1/graph als SVG-Kacheln mit Pan/Zoom,
// verschiebbaren Nodes (B2), Drag&Drop-Verbindungen (B3), Live-Status (B4)
// und Gruppen/Verschachtelung (B5). Reine Koordinaten-/Kompatibilitäts-/
// Gruppenlogik steckt in geometry.ts/compatibility.ts/groups.ts (dort per
// `deno test` geprüft) — dieses Modul bindet sie nur an DOM-/Fetch-/
// EventSource-APIs.

import { randomId } from "../kit/insecure-context.ts";
import { essenceView, FIELDS as REDUNDANCY_FIELDS, redundantEssences, type Essence as RedundancyEssence, type EssenceView as RedundancyView } from "./redundancy-logic.ts";
import { TallyBoard, tallyLabel } from "./tally-logic.ts";
import { t as tt, tLoose } from "../shell/i18n.ts";
import { type EdgeMedia, edgeMediaLabel, edgeMediaStyle, edgeMediaTitle, edgeMediaValue } from "./edge-media-logic.ts";
import { promptDialog } from "../kit/omp-prompt.ts";
import { clearInvalid, markRejected } from "../kit/validate.ts";
import { originBadge, originDetails } from "../kit/catalog-origin.ts";
import { workflowLook } from "./workflow-status-logic.ts";
import { DEFAULT_DOMAIN, domainColor, type DomainInfo, domainZones, hasNamedDomains, domainTabText, hostChipLabel, hostSummary, instanceDomain, instanceSandboxed, instanceTargetDomain, workflowDomainZone } from "./domain-view-logic.ts";
import { ghostEntriesForZone, type GhostEntry, type PlanInput, type StartPlan, zoneForStoppedWorkflow } from "../shell/workflow-plan-logic.ts";
import {
  type ArrangeEdge,
  type ArrangeNode,
  arrangeByFlow,
  arrangeOptimal,
  bandLayout,
  defaultPosition,
  findFreePosition,
  HEADER_HEIGHT,
  IDENTITY_VIEWPORT,
  MIN_BODY_HEIGHT,
  NODE_WIDTH,
  TITLE_CHAR_WIDTH,
  wrapTitle,
  nodeHeight,
  PREVIEW_HEIGHT,
  PREVIEW_RESERVED,
  PREVIEW_WIDTH,
  type Point,
  type PortSide,
  portPosition,
  type Rect,
  screenToWorld,
  type Viewport,
  worldToScreen,
  zoomAt,
} from "./geometry.ts";
import { portsCompatible } from "./compatibility.ts";
import { sortPorts } from "./port-order.ts";
import { tileIcon } from "./tile-icons.ts";
import { searchNodes } from "./node-search-logic.ts";
import { fromTree, pruneGroups, renameRoleInGroups, type RoleGroup, tileForRole, toTree } from "./workflow-groups-logic.ts";
import { arrangeRank, folderNames, folderSummary, type FolderCounts, visibleInFolder } from "./folder-logic.ts";
import { openFolderDialog } from "./folder-dialog.ts";
import { categoryLabel, fetchCategories, openCategoryDialog, saveCategories } from "../shell/workflow-categories.ts";
import { allCategories } from "../shell/workflow-categories-logic.ts";
import { showToast } from "../kit/omp-toast.ts";
import {
  addMember,
  breadcrumbPath,
  createGroup,
  dissolveGroup,
  emptyTree,
  flattenMembers,
  type GroupTree,
  type PortRef,
  promotedPorts,
  setGroupWorkflowId,
  topLevelItems,
} from "./groups.ts";
import {
  controlKindFor,
  type ControlKind,
  type Descriptor,
  enumValues,
  type MethodSpec,
  numberRange,
  type ParamSpec,
} from "./controls.ts";
import { mountUIBundle } from "../shell/ui-bundle.ts";
import { apiFetch, connectionMonitor } from "../shell/connection.ts";
import { whoami } from "../shell/auth.ts";
import { deckSession } from "../shell/streamdeck/session.ts";
import type { StreamDeckAdapter } from "../shell/streamdeck/adapter.ts";
import { coreIO, xyPanelAdapter } from "../shell/streamdeck/adapters/xy-panel.ts";
import { STANDARD_FORMATS, uniqueRoleName } from "./roles.ts";
import { isAnchorRole, renameRole } from "./role-designer-logic.ts";
import { confirmDialog } from "../kit/omp-confirm.ts";
import { confirmMigrate } from "../shell/migrate-preview.ts";
import { contractLevel } from "../shell/node-contract-logic.ts";
import { openInterfaceDialog } from "./workflow-interface-dialog.ts";
import { type InterfacePort, type InterfaceSide, portNameOf, renameRoleIn, type WorkflowInterface } from "./workflow-interface-logic.ts";
import { openStartDialog } from "./start-dialog.ts";
import type { StartBody } from "./start-dialog-logic.ts";
import { openNodeDiagnosis } from "./node-diagnose-dialog.ts";
import { openPortTagEditor } from "./port-tag-editor.ts";
import {
  bcp008ParamNames,
  bcp008StatusColor,
  bcp008Vocabulary,
  hasBcp008Monitor as hasBcp008MonitorParam,
  isBcp008Param,
  isBcp008Sender,
} from "./bcp008.ts";

const SVG_NS = "http://www.w3.org/2000/svg";
const LAYOUT_NAME = "default";

// Kapitel 13 (docs/END-GOAL-FEATURES.md §13.3/§13.4 Teil 1): feste
// Lane-Breite/Kopfhöhe für die Host-Ansicht — konstant statt vom
// Inhalt abgeleitet (das ist gerade der Punkt der "festen Lanes",
// §13.5 Frage 1), nur die Lane-Höhe wächst mit der tatsächlichen
// Kachel-Anzahl (s. #buildHostZoneLayer). Default-Breite, per Ziehgriff
// je Zone überschreibbar (Nutzerfund 2026-08-14: "brauchen Möglichkeit,
// die Host-Frames zu resizen" — s. #hostZoneWidths/#laneWidth).
const HOST_ZONE_LANE_WIDTH = NODE_WIDTH + 100;
const HOST_ZONE_LANE_GAP = 30;
// Kleiner als das, und selbst eine einzelne Kachel (NODE_WIDTH) hätte
// keinen sichtbaren Rand mehr innerhalb ihrer Lane.
const HOST_ZONE_MIN_LANE_WIDTH = NODE_WIDTH + 40;
const HOST_ZONE_RESIZE_HANDLE_WIDTH = 8;
const HOST_ZONE_HEADER_HEIGHT = 46;
// Kap. 88: Zeilen der Workflow-Pads an der Kachel (Eingänge links, Ausgänge rechts); die Kachel wächst mit der Zahl der Pads.
const WORKFLOW_PAD_FIRST_Y = 12;
const WORKFLOW_PAD_GAP = 18;
function workflowTileHeight(wf: WorkflowSummary | undefined): number {
  const ifc = wf?.definition.interface as WorkflowInterface | undefined;
  const rows = Math.max(ifc?.inputs?.length ?? 0, ifc?.outputs?.length ?? 0, 1);
  return HEADER_HEIGHT + Math.max(MIN_BODY_HEIGHT, 2 * WORKFLOW_PAD_FIRST_Y + (rows - 1) * WORKFLOW_PAD_GAP);
}
// Höhe des "Geplant"-Blocks am Fuß einer Host-Zone (Titelzeile + eine Zeile je nicht gestartetem Workflow).
function ghostBlockHeight(entries: number): number {
  return 36 + entries * 14;
}
// Eigener Unterbereich „Workflows“ je Host-Zone (Nutzerwunsch 2026-10-29): Workflow-Kacheln (gestartet oder nicht) stehen fest
// untereinander unter dem Zonenkopf (und dem „Geplant“-Block), Node-Kacheln beginnen darunter und können sie nie überlappen.
const WORKFLOW_BAND_CAPTION = 20;
const WORKFLOW_BAND_ROW_GAP = 10;
const WORKFLOW_BAND_PAD = 10;
const WORKFLOW_BAND_COLUMN_GAP = 20;
// Rand des Rasters unverbundener Kacheln; über 12, sonst rückt #arrangeIntoLanes die linke Spalte als „klebt am Rand“ zur Mitte.
const ZONE_GRID_PAD = 20;
const ZONE_STAGE_GAP = 60; // Abstand zwischen zwei Verarbeitungsstufen, Platz für die Leitungen
// Kachelraster des Unterbereichs: so viele Spalten, wie die Lane breit ist.
function workflowBand(workflows: WorkflowSummary[], laneWidth: number) {
  return bandLayout(workflows.map(workflowTileHeight), laneWidth - 2 * WORKFLOW_BAND_PAD, NODE_WIDTH, WORKFLOW_BAND_COLUMN_GAP, WORKFLOW_BAND_ROW_GAP);
}
function workflowBandHeight(workflows: WorkflowSummary[], laneWidth: number): number {
  return workflows.length > 0 ? WORKFLOW_BAND_CAPTION + workflowBand(workflows, laneWidth).height + WORKFLOW_BAND_ROW_GAP + WORKFLOW_BAND_PAD : 0;
}
const HOST_ZONE_TILE_GAP = 36; // inkl. Platz für die Reiter (Domain, Host) über der nächsten Kachel
const HOST_ZONE_MARGIN = 24;
// Ein Host gilt als "online", wenn seine letzte Telemetrie nicht älter
// als das Dreifache des Sende-Intervalls ist (host-agent, alle 5s,
// s. host-agent/main.go) — großzügig genug, um einzelne verpasste
// NATS-Zyklen nicht sofort als offline zu werten, aber knapp genug,
// dass ein tatsächlich abgeschalteter Host zeitnah als offline zeigt.
const HOST_ONLINE_THRESHOLD_MS = 15000;
// Nutzerauftrag 2026-09-21 ("aktueller Status ... muss sowohl im
// floweditor in den einzelnen host bordern, als auch in den source
// dropdowns beim starten eines microservices deutlich sichtbar sein"):
// eine einzige Online-Prüfung für #buildHostZoneLayer (Zonen-Rahmen)
// UND #renderPaletteList (Zielhost-Dropdown), statt die
// HOST_ONLINE_THRESHOLD_MS-Vergleichslogik zweimal zu duplizieren.
function isHostOnline(metrics?: HostMetrics): boolean {
  return !!metrics && Date.now() - Date.parse(metrics.receivedAt) < HOST_ONLINE_THRESHOLD_MS;
}
// Kapitel 13 Teil 2 (docs/END-GOAL-FEATURES.md §13.4): identischer
// Transport-URN-Wert wie nodes/omp-node-sdk/src/is04.rs::TRANSPORT_MXL
// (keine gemeinsame Konstante über die Sprachgrenze hinweg möglich) —
// Grundlage der Kanten-Klassifizierung über Host-Zonengrenzen (§13.3:
// "MXL ist host-lokal"). Seit AMWA BCP-007-03 v1.0.0 die standardisierte
// URN (vorher projekteigenes `urn:x-omp:transport:mxl`).
const TRANSPORT_MXL = "urn:x-nmos:transport:mxl";
const MXL_ZONE_WARNING_TITLE =
  tt("flow.90e2ce");

// Gleicher Storage-Key wie `auth.ts`s `TOKEN_KEY`/`connection.ts`s eigene
// Kopie davon, absichtlich dupliziert statt eines gemeinsamen Imports
// (s. `connection.ts`s Begründung: `auth.ts`s Modul-Ladezeit-Seiteneffekt
// bricht unter `deno test`). Gebraucht für den Stream-Proxy (K4,
// docs/END-GOAL-FEATURES.md Kapitel 10 Entscheidungssitzung Punkt 5):
// `<img src>` kann anders als `apiFetch()` keinen `Authorization`-Header
// setzen (Web-Plattform-Einschränkung, identischer Befund wie
// `connection.ts`s eigener `?access_token=`-Fallback für die
// SSE-Verbindung) — ohne den Query-Parameter hier bekäme jede
// Kachel-Vorschau ein stilles 401 statt eines Bildes, sobald ein echter
// Nutzer (außerhalb des Zero-User-Bootstrap-Zustands) angemeldet ist.
const STREAM_TOKEN_KEY = "omp-auth-token";

function streamProxyUrl(nodeId: string, paramName: string): string {
  const token = localStorage.getItem(STREAM_TOKEN_KEY);
  const base = `/api/v1/nodes/${nodeId}/stream/${paramName}`;
  return token ? `${base}?access_token=${encodeURIComponent(token)}` : base;
}

// Kachel-Vorschau: Einzelbild-Polling statt `multipart/x-mixed-replace`
// (2026-08-21 per CDP root-caused, s. `nodes/omp-mediaio/src/preview.rs`-
// Moduldoku — aktuelles Chromium rendert die Multipart-Technik gar nicht
// mehr). `previewUrl` liefert jetzt ein einzelnes `image/jpeg` pro
// Request; hier per Cache-Busting-Query-Parameter alle
// `PREVIEW_POLL_INTERVAL_MS` neu angefragt.
const PREVIEW_POLL_INTERVAL_MS = 500;

function previewSnapshotUrl(nodeId: string): string {
  const base = streamProxyUrl(nodeId, "previewUrl");
  return `${base}${base.includes("?") ? "&" : "?"}_=${Date.now()}`;
}

// Parameter-Panel-Breite (§1.6, docs/END-GOAL-FEATURES.md, 2026-07-17):
// die frühere feste 280px liess Operator-Konsolen-Bundles wie den
// Bildmischer ihre eigentlich horizontale Crosspoint-Reihe umbrechen —
// dasselbe Bundle wie in der Vollbild-Konsole (`ui/shell/console-view.ts`),
// nur zu eng eingefasst. Breiterer Default + Resize-Handle statt einer
// zweiten, festen Zahl.
const PALETTE_WIDTH_STORAGE_KEY = "omp.cataloguePaletteWidth";
const PALETTE_WIDTH_DEFAULT = 220;
const PALETTE_WIDTH_MIN = 160;
const PALETTE_WIDTH_MAX = 600;

function loadPaletteWidth(): number {
  const raw = Number(localStorage.getItem(PALETTE_WIDTH_STORAGE_KEY));
  if (Number.isFinite(raw) && raw >= PALETTE_WIDTH_MIN && raw <= PALETTE_WIDTH_MAX) return raw;
  return PALETTE_WIDTH_DEFAULT;
}

const PANEL_WIDTH_STORAGE_KEY = "omp.parameterPanelWidth";
const PANEL_WIDTH_DEFAULT = 420;
const PANEL_WIDTH_MIN = 240;
const PANEL_WIDTH_MAX = 900;

function loadPanelWidth(): number {
  const raw = Number(localStorage.getItem(PANEL_WIDTH_STORAGE_KEY));
  if (Number.isFinite(raw) && raw >= PANEL_WIDTH_MIN && raw <= PANEL_WIDTH_MAX) return raw;
  return PANEL_WIDTH_DEFAULT;
}

interface GraphPort {
  id: string;
  label: string;
  format: string;
  // Kapitel 13 Teil 2 (docs/END-GOAL-FEATURES.md §13.4): IS-04-Transport-
  // URN unverändert vom Orchestrator durchgereicht (orchestrator/internal/
  // graph.Port), z. B. "urn:x-omp:transport:mxl" — Grundlage für die
  // Kanten-Klassifizierung über Host-Zonengrenzen (#isMxlTransport).
  // Optional: ältere/gemockte Graph-Antworten haben das Feld nicht.
  transport?: string;
}

interface GraphNode {
  id: string;
  label: string;
  inputs: GraphPort[];
  outputs: GraphPort[];
  health: string;
  /** Anstehende Probleme des Nodes (`port` = ID des betroffenen Ein-/Ausgangs). */
  problems?: { port?: string; message: string }[];
  // Gesetzt, wenn der Node vom Instanz-Launcher gestartet wurde
  // (UMSETZUNG.md C8) — Grundlage für den Stop-Control an der Kachel.
  instanceId?: string;
}

interface GraphEdge {
  id: string;
  fromSender: string;
  toReceiver: string;
  state: string;
  media?: EdgeMedia;
}

interface Graph {
  nodes: GraphNode[];
  edges: GraphEdge[];
}

interface LayoutBlob {
  folderPositions?: Record<string, Record<string, Point>>;
  showRunningInRoot?: boolean;
  folderSource?: FolderSource;
  // Zuletzt gewählte Anordnung je Workflow-/Gruppenebene, nach stabilen Schlüsseln (Rolle bzw. Gruppe).
  levelLayouts?: Record<string, Record<string, Point>>;
  positions: Record<string, Point>;
  groups: GroupTree;
  // Optional (ältere gespeicherte Layouts haben das Feld nicht):
  // Pan/Zoom-Zustand, damit ein Reload die zuletzt sichtbare Ansicht
  // wiederherstellt statt immer auf IDENTITY_VIEWPORT zurückzufallen —
  // ohne das landeten gespeicherte Kachel-Positionen nach einem Reload
  // ggf. außerhalb des sichtbaren Bereichs (Nutzerfund 2026-07-12).
  viewport?: Viewport;
  // Kapitel 13 (docs/END-GOAL-FEATURES.md §13.3): "Positionen werden
  // beim Einschalten [der Host-Ansicht] innerhalb der Zone des
  // jeweiligen Hosts angeordnet und separat gemerkt — Ausschalten
  // stellt das freie Layout wieder her." `positions` bleibt IMMER die
  // freie Kachel-Anordnung (auch während die Host-Ansicht aktiv ist,
  // s. #saveLayout); dieses Feld hält nur die Root-Node-Positionen der
  // Lane-Anordnung, separat vom freien Layout. Fehlt bei älteren
  // Layouts — dann berechnet #enableHostView() die Lanes einmalig neu.
  hostViewPositions?: Record<string, Point>;
  // Kap. 103: Lane-Anordnung der Domain-Ansicht (getrennt von der Host-Ansicht, Lanes sind je Ansicht andere) und welche
  // Ansicht zuletzt gewählt war.
  domainViewPositions?: Record<string, Point>;
  zoneMode?: "host" | "domain";
  // Zonen ein oder aus, sobald der Nutzer selbst gewählt hat (fehlt: Auto-Default), und die zuletzt geöffnete Gruppe.
  zoneView?: boolean;
  scope?: string;
  // Nutzerfund 2026-08-14: manuell gesetzte Host-Zone-Breiten (s.
  // #hostZoneWidths-Doku) — fehlt bei älteren Layouts, dann gilt
  // HOST_ZONE_LANE_WIDTH für jede Zone.
  hostZoneWidths?: Record<string, number>;
}

interface SnapshotSummary {
  id: string;
  label: string;
  // §4.6 Punkt 4 (docs/END-GOAL-FEATURES.md, "Mixer-Presets"): nicht
  // leer = ein Node-Preset, kein globaler Szenen-Snapshot — die
  // Snapshot-Leiste hier zeigt nur echte Szenen (s. #renderSnapshotBar),
  // Node-Presets erscheinen stattdessen im UI-Bundle des jeweiligen
  // Nodes selbst (z. B. `omp-audio-mixer/ui/bundle.js`).
  nodeIds?: string[];
}

interface ApplyResult {
  errors: string[];
}

// WorkflowSummary (Kapitel 12 Teil 2, docs/END-GOAL-FEATURES.md §12.3b):
// nur die Felder, die der Editor für den "benannten Rahmen um die
// Kacheln ihrer Runtime-Nodes" braucht — Wire-Format identisch zu
// workflows.Workflow (orchestrator/internal/workflows/types.go).
interface ResolvedInterfaceView {
  outputs: { name: string; members: { portId?: string; port?: string; format?: string; available?: boolean }[] }[];
  inputs: {
    name: string;
    members: { portId?: string; port?: string; format?: string; available?: boolean }[];
    feed?: { workflowId: string; output: string };
    feedSenderIds?: string[];
  }[];
}

interface WorkflowSummary {
  id: string;
  missingRoles?: string[];
  name: string;
  status: string;
  runtime?: Record<string, { instanceId: string; nodeId?: string; hostId?: string }>;
  // Kapitel 12 Teil 3 (§12.3c): für die Platzhalter-Kacheln eines
  // pausierten Workflows — der hat keine Runtime-Nodes mehr (gleiche
  // Ressourcen-Wirkung wie "stopped"), daher Rollenname+Typ+Template-
  // Kanten direkt aus der Definition statt aus Runtime-Node-IDs.
  // Bug 2 (2026-07-24): definition trägt zur Laufzeit weitere, hier nicht
  // typisierte Felder (settings, schedules, title, description, tags,
  // category, ...). Der Bearbeiten-Modus liest/schreibt nur roles/
  // connections, muss die übrigen Felder aber beim PUT unangetastet
  // durchreichen (Object-Spread) statt ein neues Objekt zu bauen.
  ownDomain?: string; // eigene MXL-Domain eines abgeschotteten Workflows
  definition: WorkflowDefinition;
  folder?: string;
  /** Nur bei Ordner-Kacheln (s. folderEntry): kein echter Workflow. */
  folderCounts?: FolderCounts;
  /** Nur bei Ordner-Kacheln: Anzeigename (Kategorien sind übersetzt). */
  folderTitle?: string;
}

// s. WorkflowSummary.definition-Doku — auch der Typ des lokalen
// Bearbeiten-Entwurfs (#workflowEditDraft), da beide dieselbe Form
// haben (ein Entwurf IST eine Definition, nur (noch) nicht gespeichert).
type WorkflowDefinition = {
  // standbyFor (K7 Teil 4, docs/END-GOAL-FEATURES.md §7.4) — s.
  // orchestrator/internal/workflows/types.go Role.StandbyFor.
  roles: { name: string; nodeType: string; standbyFor?: string; hostId?: string; domain?: string }[];
  connections: { fromRole: string; toRole: string }[];
  category?: string;
  groups?: RoleGroup[];
} & Record<string, unknown>;

interface TileSpec {
  id: string;
  label: string;
  inputs: GraphPort[];
  outputs: GraphPort[];
  kind: "node" | "group";
  health: string;
  instanceId?: string;
  // isStandby (K7 Teil 4, docs/END-GOAL-FEATURES.md §7.4, Hot-Standby):
  // gesetzt, wenn dieser Node eine warme, aktuell unverbundene
  // Standby-Rolle erfüllt (Role.StandbyFor in der Workflow-Definition) —
  // nur von #renderRunningWorkflowScope befüllt, s. dortige Doku.
  isStandby?: boolean;
}

// CatalogEntry (UMSETZUNG.md C8) — Wire-Format identisch zu
// orchestrator/internal/launcher.CatalogEntry.
interface CatalogEntry {
  type: string;
  label: string;
  runner: string;
  command: string[];
  env: Record<string, string>;
  // description/expectedResources (§17 Teil 1, docs/END-GOAL-
  // FEATURES.md, 2026-07-17): optional, ein Community-/Fremd-
  // Microservice-Eintrag ohne diese Felder muss weiterhin gültig
  // bleiben.
  description?: string;
  expectedResources?: string;
  // version (§17 Teil 5, docs/END-GOAL-FEATURES.md §17.4 Teil 5): leer
  // für statische Einträge und einfache, unversionierte Importe
  // (unverändertes Verhalten seit §17 Teil 4) — gesetzt, wenn mehrere
  // Versionen desselben Typs parallel importiert wurden.
  version?: string;
  origin?: string;
  vendor?: string;
  softwareVersion?: string;
  license?: string;
  // Ausgangs-Anker (Kapitel 39.6): Rollen dieses Typs sind im Workflow-Editor nicht entfernbar.
  anchor?: boolean;
}

// FailoverEvent — Wire-Format identisch zum "workflow.failover"-SSE-Event
// (orchestrator/internal/workflows/failover.go, K7 Teil 4, Hot-Standby).
interface FailoverEvent {
  workflowId: string;
  role: string;
  fromInstanceId: string;
  toInstanceId: string;
  trigger: "crash-loop" | "host-offline";
  at: string;
}

// LauncherInstance — Wire-Format identisch zu
// orchestrator/internal/launcher.Instance. crashed/crashMessage: Nutzer-
// fund "crash müssen angezeigt werden" — ein Subprozess, der ohne Stop()
// endet (z. B. MXL-Init-Fehler), verschwindet sonst spurlos aus der
// Palette, sobald seine (evtl. nie erfolgte) NMOS-Registrierung ausläuft.
interface LauncherInstance {
  id: string;
  /** extraEnv der Instanz; für die MXL-Domain (Kap. 103) zählt OMP_MXL_DOMAIN_NAME. */
  extraEnv?: Record<string, string>;
  type: string;
  label: string;
  pid: number;
  hostId?: string;
  crashed?: boolean;
  crashMessage?: string;
  // Automatische Neustarts seit dem ursprünglichen Start (K7-Teil-1,
  // docs/END-GOAL-FEATURES.md §7.3a) — auch sichtbar, wenn die Instanz
  // gerade NICHT crashed ist (sie hat sich ja gerade erholt), damit ein
  // Operator eine flatternde Instanz erkennt, nicht nur eine tote.
  restartCount?: number;
  // Kapitel 14 Teil 2 (docs/END-GOAL-FEATURES.md §14.3b): CPU%/RSS der
  // Instanz — für lokale Instanzen von launcher.Launcher.List() selbst
  // gemessen, für entfernte aus der Host-Agent-Telemetrie des Hosts
  // gemischt (orchestrator/internal/httpapi.mergeInstanceMetrics).
  // Fehlt, solange noch kein Sample vorliegt (z. B. direkt nach dem
  // Start) — kein impliziter 0%-Wert.
  cpuPercent?: number;
  rssBytes?: number;
  // version (§17 Teil 5) — die CatalogEntry.Version, mit der diese
  // Instanz gestartet wurde; leer für statische/unversionierte Typen.
  version?: string;
}

// Kapitel 13 (docs/END-GOAL-FEATURES.md §13.3): Momentwert-Telemetrie für
// den Zonen-Kopf im Host-Ansicht-Modus — gleiches Wire-Format wie
// hosts-view.ts' eigene (separate, bewusst duplizierte statt geteilte)
// HostMetrics-Deklaration.
interface HostMetrics {
  cpuPercent: number;
  memUsedBytes: number;
  memTotalBytes: number;
  receivedAt: string;
  gpu?: { count?: number };
}

// HostEntry — Wire-Format identisch zu httpapi.hostResponse
// (ARCHITECTURE.md §18, UMSETZUNG.md D6). Nur die für die Katalog-
// Palette gebrauchten Felder — metrics zusätzlich seit Kapitel 13 für
// den Zonen-Kopf (Live-CPU/RAM, s. #buildHostZoneLayer).
interface HostEntry {
  id: string;
  label: string;
  metrics?: HostMetrics;
  capabilities?: { numCPU?: number };
  /** Von der Hardware gemeldete I/O-Karten (Capture/Ausgabe); Quelle: GET /api/v1/hosts. */
  ioPorts?: { cardType: string; direction: string }[];
  // Wartungsmodus (Kapitel 41, spiegelt maintenance.Status) — gesetzt,
  // solange der Host im Wartungsmodus ist; Zonen-Kopf zeigt es an.
  maintenance?: {
    state: "evacuating" | "drained" | "blocked";
    total: number;
    moved: number;
    remaining?: { instanceId: string; label?: string; reason?: string }[];
  };
}

// Grund-Codes des Wartungsmodus -> Text (Backend liefert nur den Code).
function maintReasonText(reason?: string): string {
  if (!reason) return "";
  const key = `hosts.maintReason.${reason}`;
  const text = tLoose(key);
  return text === key ? reason : text;
}

type HostMaintenance = NonNullable<HostEntry["maintenance"]>;

// ProfileResponse — Wire-Format identisch zu httpapi.profileResponse
// (Kapitel 14 Teil 3, docs/END-GOAL-FEATURES.md §14.3d). known=false
// heißt "erster Start dieses Typs" (weder host-spezifisches noch
// Typ-Fallback-Profil vorhanden) — nie ein stiller Block, nur eine
// Anzeige-Entscheidung ("Bedarf unbekannt" statt Zahlen).
interface ProfileResponse {
  nodeType: string;
  hostId: string;
  known: boolean;
  fallback?: boolean;
  cpuMin?: number;
  cpuAvg?: number;
  cpuMax?: number;
  cpuP95?: number;
  rssMin?: number;
  rssAvg?: number;
  rssMax?: number;
  sampleCount?: number;
  status: "ok" | "knapp" | "ueberbucht" | "lokal" | "unbekannt";
  hostCpuPercent?: number;
  hostMemPercent?: number;
  projectedCpuPercent?: number;
  projectedMemPercent?: number;
}

interface PortLocation {
  tileId: string;
  side: PortSide;
  index: number;
  count: number;
}

type DragState =
  | { kind: "pan"; startScreen: Point; startViewport: Viewport; moved: boolean }
  | { kind: "node"; nodeId: string; startScreen: Point; startWorld: Point; moved: boolean }
  | {
    kind: "connect";
    fromPortId: string;
    fromFormat: string;
    fromWorld: Point;
    currentScreen: Point;
    /** Kap. 88: Quelle ist ein Workflow-Ausgang (virtueller Pad) statt eines echten Sender-Ports. */
    fromWorkflowOutput?: { workflowId: string; output: string };
  }
  | { kind: "select"; startScreen: Point }
  // Bug (Nutzerfund 2026-08-14): "brauchen Möglichkeit, die Host-Frames
  // zu resizen" — Ziehgriff am rechten Rand einer Host-Zone-Box
  // (#buildHostZoneLayer), ändert nur die Breite DIESER einen Zone
  // (#hostZoneWidths), persistiert wie eine Kachel-Position.
  | { kind: "zone-resize"; zoneId: string; startScreen: Point; startWidth: number };

// Event-Typen, die ein volles Neuladen des Graphen auslösen: Node-
// Inventar-Änderungen (registry.Poller) sowie Kanten-Änderungen
// (graph.Service.publish) — letztere fehlten bis zu einem Bugfix nach
// C7: eine per API (nicht per eigenem Drag&Drop) erzeugte/getrennte
// Kante blieb sonst bis zum manuellen Reload unsichtbar, weil nur
// Node-Events ein Neuladen anstießen.
const GRAPH_REFRESH_EVENT_TYPES = new Set([
  "node.problem",
  "node.added",
  "node.updated",
  "node.removed",
  "edge.added",
  "edge.removed",
  // Kapitel 12 Teil 2: ein Workflow-Start/-Stop ändert, welche Nodes
  // gerade zu welchem Workflow-Rahmen gehören — ohne dieses Event bliebe
  // der Rahmen bis zum nächsten Node-Event (oder nie) veraltet.
  "workflow.updated",
]);
// s. #graphRefreshTimer-Doku: knapp über dem Server-seitigen
// `registrationPollInterval` (100ms, orchestrator/internal/workflows/
// service.go), damit ein "node.added" gefolgt von einem
// "workflow.updated" für dieselbe Instanz verlässlich in einen einzigen
// Fetch/Render fällt.
const GRAPH_REFRESH_DEBOUNCE_MS = 150;
const TALLY_EVENT_PREFIX = "omp.tally.";
const DRAG_THRESHOLD_PX = 3;

// Kapitel 13: gleiches Erkennungsmuster für den rohen NATS-Subject-
// Passthrough "omp.host.<id>.metrics" wie hosts-view.ts' eigene (bewusst
// duplizierte, s. dortige Modul-Doku) isRefreshEvent()-Prüfung.
const HOST_METRICS_SUBJECT_PREFIX = "omp.host.";
const HOST_METRICS_SUBJECT_SUFFIX = ".metrics";
function isHostMetricsEvent(type: string): boolean {
  return type.startsWith(HOST_METRICS_SUBJECT_PREFIX) && type.endsWith(HOST_METRICS_SUBJECT_SUFFIX);
}

export class FlowCanvas extends HTMLElement {
  #viewport: Viewport = { ...IDENTITY_VIEWPORT };
  #positions: Record<string, Point> = {};
  #groupTree: GroupTree = emptyTree();
  // Ebenen-Filter der Automatic Multiviewer: erst nach geladenem Gruppenbaum berechnen; je Node zuletzt gesendeter Wert.
  #groupTreeLoaded = false;
  #multiviewerScopeSent: Map<string, string> = new Map();
  #multiviewerScopeBusy = false;
  #scope: string | null = null;
  #selectedIds: Set<string> = new Set();
  #graph: Graph = { nodes: [], edges: [] };
  // Kapitel 12 Teil 2: alle Workflows, für ihre kollabierte
  // Root-Kachel (s. #renderWorkflowTiles) — unabhängig vom Gruppenbaum
  // (#groupTree bleibt B5s rein visuelles Konzept, s. Abgrenzung in
  // docs/END-GOAL-FEATURES.md §12.1).
  #workflows: WorkflowSummary[] = [];
  // Ordner für Workflows. Ein geöffneter Ordner hat eigene Kachelpositionen; Root-Plan, Ausschnitt und Zonenansicht liegen
  // solange in #folderStash.
  #openFolder: string | null = null;
  #folderStash: { positions: Record<string, Point>; viewport: Viewport; hostViewEnabled: boolean } | null = null;
  #folderPositions: Record<string, Record<string, Point>> = {};
  #showRunningInRoot = false;
  // Ordner aus eigenen Ordnernamen oder aus den Kategorien der Workflows.
  #folderSource: FolderSource = "folder";
  #categories: string[] = [];
  #folderToReopen: string | null = null;
  // Ausschnitt vor dem Öffnen eines Workflows: dort passt der Editor auf dessen Kacheln ein, beim Verlassen gilt wieder dieser.
  #viewportBeforeEdit: Viewport | null = null;
  // Gruppen im geöffneten Workflow: geöffnete Gruppe, ungespeicherte Änderung am laufenden Workflow (beim gestoppten steht
  // sie im Entwurf) und die Gruppe, in der ein hier gestarteter, noch nicht gespeicherter Node erschien.
  #wfScope: string | null = null;
  #liveGroups: RoleGroup[] | null = null;
  #extraNodeScope = new Map<string, string | null>();
  // Kap. 88: aufgelöste Schnittstellen laufender Workflows (Sender-/Empfänger-IDs, Zuordnungen) für die Verbindungslinien.
  #workflowInterfaces = new Map<string, ResolvedInterfaceView>();
  // Plan-Vorschau nicht gestarteter Workflows (voraussichtliche Hosts je Rolle) für die Host-Ansicht.
  #workflowPlans = new Map<string, StartPlan>();
  // S6 (docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md: "Flow-Editor-Filter
  // auf die Nodes des gewählten Workflows, globale Sicht bleibt als
  // 'Alle' wählbar") — gesetzt von außen über setWorkflowFilter()
  // (ui/shell/app-shell.ts, dort die eigentliche Auswahl-UI in der
  // App-Bar). null = "Alle", unverändertes Verhalten. Bewusst orthogonal
  // zu #scope (B5-Gruppen-Zoom, s. Abgrenzung oben) — ein aktiver
  // Workflow-Filter umgeht den Gruppenbaum komplett und zeigt flache
  // Node-Kacheln (s. #buildTilesForWorkflowFilter), statt Gruppen-
  // Zugehörigkeit und Workflow-Zugehörigkeit gleichzeitig aufzulösen.
  #workflowFilter: string | null = null;
  // Bugfix 2026-07-26 (Nutzerwunsch: "einen Workflow im Flow-Editor
  // weiter bearbeiten können — Elemente hinzufügen/löschen/verbinden,
  // so wie in einer Gruppe"): Bearbeitungs-Scope für genau einen
  // gestoppten/pausierten Workflow (workflows.Service.Update() erlaubt
  // nur diese beiden Status, s. dortige Doku) — orthogonal zu #scope
  // (B5-Gruppen) und #workflowFilter (reine Lesefilter-Ansicht laufender
  // Workflows): hier werden keine echten Nodes gezeigt, sondern die
  // Rollen der Workflow-**Definition** als editierbare Platzhalter-
  // Kacheln (s. #renderEditableRoleTile). Von außen
  // gesetzt über enterWorkflowEditScope() (ui/shell/app-shell.ts, nach
  // einem Tab-Wechsel aus der Workflows-Ansicht).
  #workflowEditId: string | null = null;
  // Nutzerfund (2026-07-26): PUT bei jeder einzelnen Mutation (erster
  // Anlauf dieses Features) fühlte sich nicht wie ein Editor an — jede
  // Rolle/Verbindung sollte sich wie in einem Formular erst lokal
  // ändern, ein expliziter "Speichern"-Button committet den ganzen
  // Entwurf auf einmal. Geklont beim Betreten (enterWorkflowEditScope),
  // alle #addWorkflowRole/#removeWorkflowRole/#addWorkflowConnection/
  // #removeWorkflowConnection ändern NUR dieses Objekt (kein Netzwerk),
  // #renderWorkflowEditScope liest ausschließlich daraus — erst
  // #saveWorkflowEditDraft() sendet den PUT.
  #workflowEditDraft: WorkflowDefinition | null = null;
  // Nutzerwunsch (2026-07-26, zweite Präzisierung): ein LAUFENDER
  // Workflow lässt sich genauso betreten wie ein gestoppter/pausierter
  // (s. #renderRunningWorkflowScope) — echte Nodes, echte Ports, normales
  // Ziehen/Verbinden/Parameter-Panel, kein Entwurf nötig (jede Änderung
  // wirkt sofort, wie überall sonst im Editor). Diese beiden Felder
  // verfolgen nur, welche Nodes NEU in dieser Sitzung zur Workflow-
  // Ansicht hinzukamen (per Katalog gestartet, während dieser Scope
  // offen war) — #buildTilesForWorkflowFilter() allein kennt nur
  // wf.Runtime (den Stand beim letzten Start), ein frisch hinzugefügter
  // Node gehört noch zu keiner Rolle. #workflowScopePendingInstanceIds
  // hält Instanz-IDs, deren Node-ID noch unbekannt ist (Start-Response
  // kommt vor der NMOS-Registrierung zurück, s. #startInstance) — sobald
  // ein #graph.nodes-Eintrag mit passender instanceId auftaucht, wandert
  // die ID nach #workflowScopeExtraNodeIds (s. #reconcileWorkflowScopePendingInstances).
  #workflowScopeExtraNodeIds: Set<string> = new Set();
  #workflowScopePendingInstanceIds: Set<string> = new Set();
  // Typ/Host der noch nicht registrierten Instanzen und die in dieser Sitzung schon vergebenen Laufzeit-Rollennamen: Beim
  // Auftauchen des Nodes in einem LAUFENDEN Workflow wird die Instanz als Laufzeit-Rolle angemeldet (#adoptStartedInstance).
  #workflowScopePendingInfo: Map<string, { type: string; hostId?: string }> = new Map();
  #workflowScopeReservedRoles: Set<string> = new Set();
  // Nutzerreport 2026-07-30 ("in einer Gruppe neue Nodes hinzufügen
  // landet im Root"): dasselbe Zeitfenster-Problem wie oben
  // (#workflowScopePendingInstanceIds), nur fürs B5-Gruppenmodell statt
  // Workflow-Scopes — die beiden Container-Konzepte sind laut #render()
  // strikt getrennt (Workflow-Bearbeiten-Modus überspringt
  // #buildTilesAtScope() komplett), #startInstance kannte bisher nur
  // den Workflow-Fall. Wert = groupId, in der das Node bei Klick auf den
  // Katalog-Button landen soll (nicht einfach "die aktuelle Gruppe" zum
  // Reconcile-Zeitpunkt — der Nutzer kann die Gruppe zwischen Klick und
  // NMOS-Registrierung bereits wieder verlassen haben).
  #groupScopePendingInstances: Map<string, string> = new Map();
  // Klick-zu-Verbinden-Zustand (kein Drag möglich — Platzhalter-Kacheln
  // haben keine echten Ports, da ihr Node nicht läuft): erster Klick
  // markiert die Quellrolle, zweiter Klick auf eine andere Rolle legt
  // die Verbindung an, erneuter Klick auf dieselbe Rolle bricht ab.
  #connectFromRole: string | null = null;
  // Nutzerwunsch 2026-07-30 ("sprechender Name" je Service/Stream, s.
  // `renameRole`-Doku in role-designer-logic.ts): Rollenkachel im
  // Bearbeiten-Modus, deren Name gerade per Doppelklick umbenannt wird.
  #editingWorkflowRoleName: string | null = null;
  /** Tally je Quelle und Geber (Kapitel 51): mehrere Mischer können dieselbe Quelle auf Sendung haben. */
  #tally = new TallyBoard();
  // ARCHITECTURE.md §25.3 (UMSETZUNG.md D20) — s. #highlightTrace-Doku.
  #traceHighlightNodeIds: Set<string> | null = null;
  #drag: DragState | null = null;
  // „Messwerte an allen Leitungen“ (Schalter in der Legende, je Browser gemerkt).
  #showEdgeValues = (() => {
    try {
      return localStorage.getItem("omp.flow.edgeValues") === "1";
    } catch {
      return false;
    }
  })();
  #rubberBand: SVGPathElement | null = null;
  #selectionRect: SVGRectElement | null = null;
  #selectedEdgeId: string | null = null;
  // Kap. 88: gewählte Verbindungslinie der Workflow-Schnittstelle (key = Linienkennung, edgeId = echte Kante, input = Eingang).
  #selectedIfcEdge: { key: string; edgeId?: string; input?: { workflowId: string; name: string } } | null = null;
  #portLocation: Map<string, PortLocation> = new Map();
  // Kapitel 13 Teil 2: Transport-URN je Port-ID, unabhängig vom aktuell
  // sichtbaren Scope (anders als #portLocation) — eine Gruppen-Kachel
  // promotet fremde Port-IDs unverändert (s. groups.ts::promotedPorts),
  // die Transport-Zugehörigkeit bleibt also über die ID auffindbar, egal
  // ob der Port gerade an seiner Node- oder an einer Gruppen-Kachel
  // hängt. Aus #graph.nodes befüllt (#fetchAndRender), nicht aus tiles.
  #portTransport: Map<string, string> = new Map();
  #tileHeightById: Map<string, number> = new Map();
  // Inline-Vorschau auf der Kachel selbst (nicht nur im geöffneten
  // Parameter-Panel) für Nodes mit einem "previewUrl"-Parameter (bisher
  // nur omp-viewer, C6) — hält seit K4 (docs/END-GOAL-FEATURES.md
  // Kapitel 10 Entscheidungssitzung Punkt 5) nur noch, OB ein Node eine
  // Vorschau hat (`false` = geprüft, keine vorhanden), nicht mehr die
  // aufgelöste Node-URL selbst — das <img> zeigt stattdessen auf den
  // generischen Orchestrator-Stream-Proxy, der previewUrl intern selbst
  // auflöst (kein direkter Browser-Zugriff auf den Node-Host mehr
  // nötig, gleicher Auth-Schutz wie jeder andere `/api/v1`-Endpunkt).
  // Einmalig pro Node-ID abgefragt, nicht bei jedem Render-Tick erneut.
  #hasPreviewById: Map<string, boolean> = new Map();
  #previewFetchInFlight: Set<string> = new Set();
  #previewPollTimerById: Map<string, ReturnType<typeof setInterval>> = new Map();
  // Wiederverwendete <img>/"nicht verbunden"-Elemente je Node-ID
  // (Nutzerfund 2026-08-24, s. `#renderPreviewThumbnail`-Doku dort).
  #previewElementsById: Map<
    string,
    { fo: SVGForeignObjectElement; img: HTMLImageElement; notConnected: HTMLDivElement; subtitle: HTMLDivElement }
  > = new Map();
  // Untertitel-Overlay (Aux-Eingang „Untertitel“ von Viewer/Multiviewer): false = Node hat keinen `subtitle`-Parameter.
  #subtitleSupportedById: Map<string, boolean> = new Map();

  #svg!: SVGSVGElement;
  #viewportGroup!: SVGGElement;
  #breadcrumbBar!: HTMLDivElement;
  // Von der App eingehängte Bedienelemente (Workflow-Auswahl), überleben das Neuzeichnen der Kopfleiste.
  #toolbarExtra: HTMLElement | null = null;
  #panelContainer!: HTMLDivElement;
  #panelResizeHandle!: HTMLDivElement;
  #panelContent!: HTMLDivElement;
  #panelResizeStartX = 0;
  #panelResizeStartWidth = 0;
  #panelNodeId: string | null = null;
  #snapshotBar!: HTMLDivElement;
  #palette!: HTMLDivElement;
  #hostMigrateMenu!: HTMLDivElement;
  #closeHostMigrateMenuListener: ((ev: PointerEvent) => void) | null = null;
  // Skalierungs-Review D5 (docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md):
  // Suchfeld für den Node-Katalog — Query + zuletzt geholte Daten getrennt
  // von #renderPalette() gehalten, damit ein Tastendruck nur neu filtert
  // (#renderPaletteList()), statt Katalog/Instanzen/Hosts erneut vom
  // Server zu holen.
  #paletteFilterQuery = "";
  #paletteCatalog: CatalogEntry[] | null = null;
  #paletteInstances: LauncherInstance[] = [];
  #paletteHosts: HostEntry[] = [];

  // Kapitel 13 (docs/END-GOAL-FEATURES.md §13): Host-Zonen im
  // Flow-Editor. #hostViewEnabled ist nur bei #scope===null relevant
  // (root) — s. #buildHostZoneLayer/#renderBreadcrumb. #hostViewUserSet
  // unterscheidet "noch nie manuell umgeschaltet" (dann greift der
  // Auto-Default ab >1 Host, §13.5 Frage 2, Nutzerentscheidung
  // 2026-08-10) von einer bewussten Nutzerwahl, die der Auto-Default
  // danach nicht mehr überschreibt. #hostViewPositions ist die separat
  // gemerkte Lane-Anordnung (persistiert, s. LayoutBlob); #freeRoot
  // Positions ist nur ein Laufzeit-Backup der freien Layout-Positionen
  // der Root-Node-Kacheln für die Dauer der aktiven Host-Ansicht (s.
  // #enableHostView/#saveLayout) — kein eigenes Persistenzfeld nötig,
  // #positions selbst bleibt bei ausgeschalteter Host-Ansicht ohnehin
  // die freie Wahrheit.
  #hostViewEnabled = false;
  #hostViewUserSet = false;
  // Gespeicherte Wahl „Zonen ein“, noch nicht angewandt: dafür müssen erst Instanzen und Hosts geladen sein.
  #zoneRestorePending = false;
  #hostViewPositions: Record<string, Point> = {};
  // Kap. 103: Zonen nach Host (Standard) oder nach MXL-Domain. #hostViewPositions gehört immer zur AKTIVEN Ansicht, die
  // der anderen liegt in #inactiveLanePositions (Tausch in #setZoneMode).
  #zoneMode: "host" | "domain" = "host";
  #inactiveLanePositions: Record<string, Point> = {};
  #domains: DomainInfo[] = [];
  // Ob die Domain-Verwaltung erreichbar ist (Admin-Recht): dann gibt es die Schaltfläche „Domain-Ansicht“ auch ohne angelegte Domain.
  #domainsOk = false;
  #freeRootPositions: Record<string, Point> = {};
  // Nutzerfund 2026-08-14 ("brauchen Möglichkeit, die Host-Frames zu
  // resizen"): Breiten-Override je Zonen-ID, per Ziehgriff gesetzt
  // (#buildHostZoneLayer/#laneWidth) — fehlt ein Eintrag, gilt
  // HOST_ZONE_LANE_WIDTH wie bisher. Persistiert wie #hostViewPositions
  // (s. #loadLayout/#saveLayout), nicht session-lokal wie
  // #collapsedZoneIds: eine bewusst gewählte Breite soll einen Reload
  // überleben.
  #hostZoneWidths: Record<string, number> = {};
  // Kapitel 13 Teil 2 (docs/END-GOAL-FEATURES.md §13.4: "Zone
  // einklappbar (analog B5-Gruppe)"): rein session-lokal wie
  // #hostViewEnabled selbst (kein Persistenzbedarf — anders als
  // #hostViewPositions ist "eingeklappt" ein reiner Sichtbarkeits-,
  // kein Layout-Zustand, eine neue Sitzung startet wieder vollständig
  // ausgeklappt).
  #collapsedZoneIds: Set<string> = new Set();

  // Serialisiert #fetchAndRender()-Aufrufe (siehe #queueFetchAndRender).
  #renderQueue: Promise<void> = Promise.resolve();
  #viewportSaveTimer: ReturnType<typeof setTimeout> | undefined;
  // Nutzerfund 2026-09-07: Bugfix Nachtrag 992ff (service.go) reduziert das
  // Fenster, in dem `GET /api/v1/workflows` eine gerade registrierte
  // Rollen-Node-ID noch nicht kennt, auf max. `registrationPollInterval`
  // (100ms) — schließt es aber nicht vollständig. Innerhalb dieses
  // Fensters feuert für dieselbe Instanz typischerweise ERST ein eigenes
  // "node.added"-SSE-Event (Registry-Poller) und kurz danach ein separates
  // "workflow.updated"-Event (Rollen-Bindung) — jedes löst bislang sofort
  // sein eigenes #queueFetchAndRender() aus, wodurch der erste Fetch/Render
  // den Node noch unfiltert als eigene Root-Kachel zeichnet (inkl.
  // #arrangeIntoLanes-Reflow aller Host-Canvas-Nachbarn), bevor der zweite
  // Fetch ihn Sekundenbruchteile später wieder in die kollabierte
  // Workflow-Kachel einsortiert. #scheduleGraphRefresh() bündelt solche
  // Event-Bursts stattdessen zu einem einzigen, um `#graphRefreshDebounceMs`
  // verzögerten Fetch/Render — der Zwischenzustand wird dadurch nie
  // gezeichnet, statt nur schneller wieder korrigiert.
  #graphRefreshTimer: ReturnType<typeof setTimeout> | undefined;
  // Bindung an den geteilten ConnectionMonitor (UMSETZUNG.md K1-Teil-1)
  // statt einer eigenen EventSource — s. #onSseMessage/connectedCallback.
  #onSseMessage = (ev: Event) => this.#handleServerEvent((ev as CustomEvent<string>).detail);
  // Gesetzt von #loadLayout(), wenn kein gespeicherter Viewport vorliegt —
  // #fetchAndRender() zentriert dann einmalig auf den (bereits bereinigten)
  // Kachel-Bestand, s. #pruneStalePositions().
  #viewportNeedsFit = false;

  #onKeyDown = (ev: KeyboardEvent) => {
    if (ev.key === "Delete" || ev.key === "Backspace") {
      if (this.#selectedEdgeId) {
        ev.preventDefault();
        this.#deleteSelectedEdge();
      } else if (this.#selectedIfcEdge) {
        ev.preventDefault();
        void this.#disconnectInterfaceEdge();
      }
      return;
    }
    if ((ev.key === "g" || ev.key === "G") && this.#selectedIds.size >= 2) {
      ev.preventDefault();
      this.#groupSelection();
    }
  };

  // Stream-Deck-Anbindung des Engineering-Arbeitsplatzes: Kreuzschiene
  // (Quelle → Ziel) über die Kern-API, dieselben Tasten wie am X/Y-Panel.
  // Nur für Nutzer mit `configure`; der Tab heißt „Flow“.
  #deckAdapter: (StreamDeckAdapter & { onChange: () => void; onError: (e: unknown) => void }) | null = null;
  get streamDeck(): StreamDeckAdapter {
    return (this.#deckAdapter ??= xyPanelAdapter(coreIO()));
  }

  connectedCallback() {
    void whoami().then((w) => {
      if (this.isConnected && (w.canConfigure ?? w.isAdmin)) deckSession.registerTab("flow-editor", "Flow", this, "");
    }).catch(() => {});
    this.#buildSkeleton();
    document.addEventListener("keydown", this.#onKeyDown);
    this.#init();
    // Geteilte EventSource-Verbindung (UMSETZUNG.md K1-Teil-1):
    // connectionMonitor.start() ist idempotent, die App-Bar
    // (app-shell.ts) ruft sie unabhängig ebenfalls auf — hier wird nur
    // noch auf rohe SSE-Payloads gehorcht, nicht mehr selbst verbunden/
    // reconnectet (das übernimmt jetzt ausschließlich connection.ts).
    connectionMonitor.addEventListener("sse-message", this.#onSseMessage);
    connectionMonitor.start();
  }

  disconnectedCallback() {
    deckSession.unregisterTab("flow-editor");
    document.removeEventListener("keydown", this.#onKeyDown);
    connectionMonitor.removeEventListener("sse-message", this.#onSseMessage);
    clearTimeout(this.#viewportSaveTimer);
    this.#closeHostMigrateMenu();
    for (const timer of this.#previewPollTimerById.values()) clearInterval(timer);
    this.#previewPollTimerById.clear();
  }

  async #init() {
    await this.#loadLayout();
    await this.#queueFetchAndRender();
    await this.#renderSnapshotBar();
    await this.#renderPalette();
  }

  async #loadLayout() {
    try {
      const response = await apiFetch(`/api/v1/layouts/${LAYOUT_NAME}`);
      if (response.ok) {
        const blob = (await response.json()) as Partial<LayoutBlob>;
        this.#positions = blob.positions ?? {};
        this.#groupTree = blob.groups ?? emptyTree();
        this.#groupTreeLoaded = true;
        this.#zoneMode = blob.zoneMode === "domain" ? "domain" : "host";
        this.#hostViewPositions = (this.#zoneMode === "domain" ? blob.domainViewPositions : blob.hostViewPositions) ?? {};
        this.#inactiveLanePositions = (this.#zoneMode === "domain" ? blob.hostViewPositions : blob.domainViewPositions) ?? {};
        this.#hostZoneWidths = blob.hostZoneWidths ?? {};
        this.#folderPositions = blob.folderPositions ?? {};
        this.#showRunningInRoot = blob.showRunningInRoot === true;
        this.#levelLayouts = blob.levelLayouts ?? {};
        this.#folderSource = blob.folderSource === "category" ? "category" : "folder";
        if (typeof blob.zoneView === "boolean") {
          this.#hostViewUserSet = true;
          this.#zoneRestorePending = blob.zoneView;
        }
        if (blob.scope && this.#groupTree.groups[blob.scope]) {
          this.#scope = blob.scope;
          this.#levelReady = `g:${blob.scope}`;
        }
        // Gespeicherte Layouts von vor diesem Fix (2026-07-12) haben kein
        // `viewport`-Feld — dann auf den Kachel-Bestand zentrieren statt
        // stur auf IDENTITY_VIEWPORT zurückzufallen (Nutzerfund: nach
        // einem Reload lagen gespeicherte Positionen außerhalb des
        // sichtbaren Bereichs). Das Zentrieren selbst passiert erst in
        // `#fetchAndRender()`, NACH `#pruneStalePositions()` — an dieser
        // Stelle hier ist der Graph (und damit die Menge tatsächlich noch
        // existierender Nodes) noch gar nicht bekannt, eine Bounding-Box
        // über `#positions` wäre durch längst verwaiste Einträge verzerrt.
        if (blob.viewport) {
          this.#viewport = blob.viewport;
          this.#applyViewportTransform();
        } else {
          this.#viewportNeedsFit = true;
        }
        return;
      }
    } catch {
      // Server (noch) nicht erreichbar — mit leerem Layout starten.
    }
    this.#positions = {};
    this.#groupTree = emptyTree();
  }

  // Kapitel 13: solange die Host-Ansicht aktiv ist, hält #positions für
  // die Root-Node-Kacheln die Lane-Anordnung, nicht das freie Layout —
  // ein naives `positions: this.#positions` würde das freie Layout beim
  // Speichern also stillschweigend mit Lane-Koordinaten überschreiben
  // (bei einem Reload während aktiver Host-Ansicht sonst dauerhaft
  // verloren). #hostViewPositions wird hier zusätzlich aus dem
  // aktuellen #positions synchronisiert (deckt auch ein Verschieben
  // einer Kachel INNERHALB der Host-Ansicht ab, nicht nur den
  // Ein-/Ausschalt-Übergang selbst).
  // Automatic Multiviewer zeigt nur Quellen seiner eigenen Ebene (Root bzw. direkte Mitglieder seiner Gruppe):
  // der Node kennt den Gruppenbaum nicht, deshalb schickt der Flow-Editor die erlaubten Node-IDs als Parameter.
  async #syncMultiviewerScopes() {
    if (!this.#groupTreeLoaded || this.#multiviewerScopeBusy) return;
    this.#multiviewerScopeBusy = true;
    try {
      const res = await apiFetch("/api/v1/instances");
      if (!res.ok) return;
      const instances = (await res.json()) as LauncherInstance[];
      const mvTypes = new Set(instances.filter((i) => i.type === "omp-multiviewer").map((i) => i.id));
      const allIds = this.#graph.nodes.map((n) => n.id);
      for (const node of this.#graph.nodes) {
        if (!node.instanceId || !mvTypes.has(node.instanceId)) continue;
        const group = Object.values(this.#groupTree.groups).find((g) => g.nodeIds.includes(node.id));
        const ids = (group ? [...group.nodeIds] : topLevelItems(this.#groupTree, null, allIds).nodeIds).sort();
        const value = JSON.stringify(ids);
        if (this.#multiviewerScopeSent.get(node.id) === value) continue;
        const r = await apiFetch(`/api/v1/nodes/${node.id}/params/scopeNodeIds`, {
          method: "PATCH",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ value }),
        });
        if (r.ok) this.#multiviewerScopeSent.set(node.id, value);
      }
    } catch {
      // best effort; nächster Abruf versucht es erneut
    } finally {
      this.#multiviewerScopeBusy = false;
    }
  }

  // Anordnung je Ebene: beim ersten Betreten „Optimal anordnen“, danach so wie beim Verlassen. Eigene Schlüssel, weil ein
  // neu gestarteter Workflow neue Node-IDs (also neue Kachel-IDs) bekommt, die Rollennamen aber bleiben.
  #levelLayouts: Record<string, Record<string, Point>> = {};
  #levelReady: string | null = null;

  #levelKey(): string | null {
    if (this.#workflowEditId) return `w:${this.#workflowEditId}:${this.#wfScope ?? ""}`;
    return this.#scope === null ? null : `g:${this.#scope}`;
  }

  #stableTileKeys(tileIds: string[]): Map<string, string> {
    const wf = this.#workflows.find((w) => w.id === this.#workflowEditId);
    const roles = new Map<string, string>();
    for (const r of wf?.definition.roles ?? []) roles.set(pausedPlaceholderId(wf!.id, r.name), r.name);
    for (const [name, rt] of Object.entries(wf?.runtime ?? {})) if (rt.nodeId) roles.set(rt.nodeId, name);
    return new Map(tileIds.map((id) => [id, roles.get(id) ?? id]));
  }

  #rememberLevel() {
    const key = this.#levelKey();
    if (key === null || key !== this.#levelReady) return;
    const keys = this.#stableTileKeys(this.#workflowLevelTileIds());
    if (keys.size === 0) return;
    const saved: Record<string, Point> = {};
    for (const [id, stable] of keys) if (this.#positions[id]) saved[stable] = { ...this.#positions[id] };
    this.#levelLayouts[key] = saved;
  }

  // Nach dem Zeichnen einer betretenen Ebene aufrufen.
  #openLevel() {
    const key = this.#levelKey();
    const ids = this.#workflowLevelTileIds();
    if (key === null || ids.length === 0) return;
    const saved = this.#levelLayouts[key];
    if (!saved) {
      this.#levelReady = key;
      this.#autoArrange();
      return;
    }
    for (const [id, stable] of this.#stableTileKeys(ids)) if (saved[stable]) this.#positions[id] = { ...saved[stable] };
    this.#levelReady = key;
    this.#viewport = this.#fitViewportToIds(ids.filter((id) => !!this.#positions[id]));
    this.#applyViewportTransform();
    this.#render();
    this.#saveLayout();
  }

  async #saveLayout() {
    this.#rememberLevel();
    // Im geöffneten Ordner gilt fürs Speichern der Root-Stand; der Ordner-Stand kommt in folderPositions.
    const stash = this.#folderStash;
    let folderLive: { positions: Record<string, Point>; viewport: Viewport; hostViewEnabled: boolean } | null = null;
    if (stash && this.#openFolder !== null) {
      this.#folderPositions[this.#folderKey(this.#openFolder)] = this.#positions;
      folderLive = { positions: this.#positions, viewport: this.#viewport, hostViewEnabled: this.#hostViewEnabled };
      this.#positions = stash.positions;
      this.#viewport = stash.viewport;
      this.#hostViewEnabled = stash.hostViewEnabled;
    }
    let positionsToPersist = this.#positions;
    let hostViewPositionsToPersist = this.#hostViewPositions;
    if (this.#hostViewEnabled) {
      // Nutzerfund 2026-08-14 ("Neue Gruppe"-Position in der Host-Ansicht
      // ging nach jedem Refresh/Reload verloren): #enableHostView/
      // #disableHostView zählen Workflow-Kacheln (#allWorkflowTileIds)
      // schon lange zu den Root-IDs — hier fehlten sie, #hostViewPositions
      // wurde für eine gezogene Workflow-Kachel also NIE aktualisiert.
      // #arrangeIntoLanes liest beim nächsten Lauf ausschließlich
      // #hostViewPositions (nicht #positions direkt), fiel für sie damit
      // jedes Mal auf die Default-Stapelposition zurück — die Kachel
      // "vergaß" ihre Position, obwohl der Drag im Moment selbst sichtbar
      // funktionierte.
      const rootIds = [...this.#rootZoneTileIdsFlat(), ...this.#allWorkflowTileIds()];
      const syncedHostViewPositions = { ...this.#hostViewPositions };
      const freeOverride: Record<string, Point> = {};
      for (const id of rootIds) {
        if (this.#positions[id]) syncedHostViewPositions[id] = this.#positions[id];
        if (this.#freeRootPositions[id]) freeOverride[id] = this.#freeRootPositions[id];
      }
      hostViewPositionsToPersist = syncedHostViewPositions;
      positionsToPersist = { ...this.#positions, ...freeOverride };
      for (const id of rootIds) {
        if (!this.#freeRootPositions[id]) delete positionsToPersist[id];
      }
      this.#hostViewPositions = syncedHostViewPositions;
    }
    const blob: LayoutBlob = {
      levelLayouts: this.#levelLayouts,
      positions: positionsToPersist,
      groups: this.#groupTree,
      // Gespeichert wird der Ausschnitt des Plans, nicht der des gerade geöffneten Workflows (Neuladen zeigte sonst Leere).
      viewport: (this.#workflowEditId && this.#viewportBeforeEdit) || this.#viewport,
      hostViewPositions: this.#zoneMode === "host" ? hostViewPositionsToPersist : this.#inactiveLanePositions,
      domainViewPositions: this.#zoneMode === "domain" ? hostViewPositionsToPersist : this.#inactiveLanePositions,
      zoneMode: this.#zoneMode,
      zoneView: this.#hostViewUserSet ? this.#zoneRestorePending || this.#hostViewEnabled : undefined,
      scope: this.#scope ?? undefined,
      hostZoneWidths: this.#hostZoneWidths,
      folderPositions: this.#folderPositions,
      showRunningInRoot: this.#showRunningInRoot,
      folderSource: this.#folderSource,
    };
    const body = JSON.stringify(blob);
    if (folderLive) {
      stash!.positions = this.#positions;
      this.#positions = folderLive.positions;
      this.#viewport = folderLive.viewport;
      this.#hostViewEnabled = folderLive.hostViewEnabled;
    }
    try {
      const response = await apiFetch(`/api/v1/layouts/${LAYOUT_NAME}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body,
      });
      if (!response.ok) {
        this.#showToast(tt("flow.616b70", { p0: response.status }));
      } else {
        void this.#syncMultiviewerScopes();
      }
    } catch (err) {
      this.#showToast(tt("flow.616b70", { p0: err }));
    }
  }

  // Reagiert auf Live-Status-Overlay-Events (UMSETZUNG.md B4), die der
  // geteilte ConnectionMonitor (connection.ts, K1-Teil-1) roh
  // weiterreicht: Node-Inventar-Änderungen (A6) und Kanten-Änderungen
  // (graph.Service, auch von fremden Clients/Skripten) lösen ein
  // Neuladen des Graphen aus, Tally-Events (omp.tally.<id>) färben die
  // betroffene Kachel rot. Verbindungsaufbau/-abbruch/Reconnect-Backoff
  // sind nicht mehr Sache dieser Klasse.
  #handleServerEvent(data: string) {
    let parsed: { type: string; data: unknown };
    try {
      parsed = JSON.parse(data);
    } catch {
      return;
    }

    if (GRAPH_REFRESH_EVENT_TYPES.has(parsed.type)) {
      // Ein entfernter Node als Tally-Geber meldet nicht mehr „off“ — seine Einträge fallen weg (sonst bliebe die Quelle rot).
      if (parsed.type === "node.removed") {
        const id = (parsed.data as { id?: string; nodeId?: string } | null)?.id ?? (parsed.data as { nodeId?: string } | null)?.nodeId;
        if (id && this.#tally.dropGiver(id)) this.#render();
      }
      this.#scheduleGraphRefresh();
      // Live-Fund 2026-09-11 (beim Verifizieren des #arrangeIntoLanes-
      // Fixes oben): eine frisch erschienene Instanz braucht ihre
      // Instanz→Host-Zuordnung (#paletteInstances) für die korrekte
      // Zonen-Einordnung in der Host-Ansicht (#zoneIdForNodeId fällt
      // ohne passenden #paletteInstances-Eintrag auf "local" zurück) —
      // die füllt bisher nur #renderPalette(), ausgelöst beim Mount
      // sowie bei den selteneren Events unten (host.registered,
      // instance.crashed/-restarted). Der hier weitaus häufigere
      // "node.added" löste bisher KEINEN Palette-Refresh aus: eine ganz
      // normal gestartete Instanz landete dadurch live beobachtet
      // dauerhaft in der "Orchestrator-Host (lokal)"-Lane statt ihrer
      // echten Host-Zone, bis zufällig eines der anderen Events feuerte
      // oder neu geladen wurde.
      // Auch mit mehreren MXL-Domains: die Domain-Grenze beim Verbinden wird aus den Instanzdaten erkannt.
      if (parsed.type === "node.added" && (this.#hostViewEnabled || this.#domains.length > 1)) void this.#renderPalette();
      return;
    }

    // Zustandswechsel einer Leitung: an Ort und Stelle übernehmen, ohne den Graphen neu zu laden.
    if (parsed.type === "edge.media") {
      const d = parsed.data as { id?: string; media?: EdgeMedia } | null;
      const edge = this.#graph.edges.find((e) => e.id === d?.id);
      if (edge) {
        edge.media = d?.media;
        this.#render();
      }
      return;
    }

    if (parsed.type.startsWith(TALLY_EVENT_PREFIX)) {
      const nodeId = parsed.type.slice(TALLY_EVENT_PREFIX.length);
      const data = parsed.data as { on?: boolean; src?: string } | null;
      this.#setTally(nodeId, data?.on === true, data?.src);
      return;
    }

    // Kapitel 13: ein neu registrierter Host kann den Auto-Default
    // (§13.5 Frage 2) umschalten — voller #renderPalette()-Refresh wie
    // beim Crash-/Neustart-Pfad unten (seltenes Event, kein Performance-
    // Thema). Reine CPU/RAM-Ticks (alle 5s pro Host) bekommen dagegen
    // den leichtgewichtigen Pfad, damit nicht bei jedem Tick Katalog +
    // Instanzen unnötig neu geholt werden.
    if (parsed.type === "host.registered" || parsed.type === "host.maintenance") {
      void this.#renderPalette();
      return;
    }
    if (isHostMetricsEvent(parsed.type)) {
      if (this.#hostViewEnabled) void this.#refreshHostMetrics();
      return;
    }

    // Nutzerfund "crash müssen angezeigt werden": launcher.Launcher
    // meldet einen unerwarteten Prozess-Exit separat von den Registry-
    // Inventar-Events oben, weil eine Instanz, deren MXL-Init-Fehler noch
    // vor jeder NMOS-Registrierung auftritt, sonst nie ein "node.added"/
    // "node.removed" auslöst und damit für JEDEN verbundenen Client
    // spurlos bliebe — nicht nur den, der sie gestartet hat.
    if (parsed.type === "instance.crashed") {
      const inst = parsed.data as LauncherInstance;
      this.#showToast(tt("flow.6b0072", { p0: inst.label, p1: inst.crashMessage || tt("flow.49602e") }));
      void this.#renderPalette();
      return;
    }

    // K7-Teil-1 (docs/END-GOAL-FEATURES.md §7.3a): der Launcher hat eine
    // abgestürzte Instanz automatisch neu gestartet, ohne dass jemand
    // eingegriffen hat — sichtbar, aber bewusst unauffälliger als
    // "instance.crashed" (kein andauerndes Problem, sondern eine bereits
    // behobene Störung).
    if (parsed.type === "instance.restarted") {
      const inst = parsed.data as LauncherInstance;
      this.#showToast(tt("flow.a2865c", { p0: inst.label, p1: inst.restartCount ?? "?" }));
      void this.#renderPalette();
      return;
    }

    // K7 Teil 4 (docs/END-GOAL-FEATURES.md §7.4, Hot-Standby): eine
    // Rolle wurde automatisch auf ihre warme Standby-Instanz umgeschaltet
    // — das begleitende "workflow.updated"-Event (promoteStandby,
    // failover.go) lässt GRAPH_REFRESH_EVENT_TYPES oben bereits neu
    // laden, hier nur der zusätzliche, erklärende Toast (§7.6: der
    // Operator soll unmerklich weiterarbeiten können, aber trotzdem
    // erfahren, DASS/WARUM gerade umgeschaltet wurde).
    if (parsed.type === "workflow.failover") {
      const ev = parsed.data as FailoverEvent;
      const reason = ev.trigger === "host-offline" ? tt("flow.879697") : tt("flow.08e5ad");
      this.#showToast(tt("flow.20b36c", { p0: ev.role, p1: reason }));
    }
  }

  #setTally(nodeId: string, on: boolean, src?: string | null) {
    // Neu zeichnen auch, wenn nur die Geberliste wechselt (Anzahl/Tooltip), nicht nur der Gesamtzustand.
    const before = this.#tally.givers(nodeId).join(",");
    this.#tally.apply(nodeId, on, src);
    if (this.#tally.givers(nodeId).join(",") !== before) this.#render();
  }

  #buildSkeleton() {
    this.style.display ||= "block";
    this.style.position ||= "relative";

    // Breite der Katalog-Palette (per Ziehen am rechten Rand änderbar, persistiert).
    this.style.setProperty("--omp-palette-w", `${loadPaletteWidth()}px`);
    const svg = document.createElementNS(SVG_NS, "svg");
    svg.style.touchAction = "none";
    svg.style.userSelect = "none";
    svg.style.backgroundColor = "var(--omp-bg)";
    svg.style.backgroundImage = "radial-gradient(circle, rgba(147,161,186,0.22) 1px, transparent 1.2px)";
    // Links Platz für die Katalog-Palette lassen (UMSETZUNG.md C8) —
    // sonst landen frisch platzierte Kacheln (defaultPosition startet
    // nahe world x=0) optisch unter der Palette. #screenPoint() liest
    // bei jedem Pointer-Event getBoundingClientRect() der svg neu, die
    // Pan/Zoom-Koordinatenrechnung bleibt dadurch unverändert korrekt.
    svg.style.position = "absolute";
    svg.style.top = "0";
    svg.style.left = "var(--omp-palette-w)";
    svg.style.width = "calc(100% - var(--omp-palette-w))";
    svg.style.height = "100%";

    const viewportGroup = document.createElementNS(SVG_NS, "g");
    viewportGroup.setAttribute("data-role", "viewport");
    svg.appendChild(viewportGroup);

    svg.addEventListener("pointerdown", (ev) => this.#onPointerDown(ev));
    svg.addEventListener("pointermove", (ev) => this.#onPointerMove(ev));
    svg.addEventListener("pointerup", (ev) => this.#onPointerUp(ev));
    svg.addEventListener("pointercancel", (ev) => this.#onPointerUp(ev));
    svg.addEventListener("wheel", (ev) => this.#onWheel(ev), { passive: false });

    // Nutzerfund: `left:0` reichte bis unter die Katalog-Palette (auch
    // `left:0`, 160px breit, gleicher z-index, aber später im DOM
    // angehängt — deckt die Breadcrumb-Leiste in diesem Bereich optisch
    // UND für Klicks ab). Live per `elementFromPoint` bestätigt: sowohl
    // der komplette Breadcrumb-Pfad ("Root"/Gruppenname, wenn kurz genug)
    // als auch — bei kurzem Gruppennamen — der "Alle einpassen"-Button
    // direkt danach lagen unklickbar in dieser Zone. Gleiche Lösung wie
    // beim SVG-Kanvas selbst (das hat `left:160px` schon immer): die
    // Breadcrumb-Leiste beginnt jetzt ebenfalls erst nach der Palette.
    const breadcrumb = document.createElement("div");
    breadcrumb.setAttribute("data-role", "breadcrumb");
    breadcrumb.style.cssText =
      "position:absolute;top:0;left:var(--omp-palette-w);right:0;padding:var(--omp-space-2) var(--omp-space-3);" +
      "background:rgba(15,21,34,0.88);backdrop-filter:blur(6px);color:var(--omp-text);font-family:var(--omp-font);font-size:var(--omp-font-size-sm);" +
      "display:flex;flex-wrap:wrap;gap:var(--omp-space-2);align-items:center;z-index:10;border-bottom:1px solid var(--omp-border);";

    const panel = document.createElement("div");
    panel.setAttribute("data-role", "parameter-panel");
    panel.style.cssText =
      `position:absolute;top:0;right:0;bottom:0;width:${loadPanelWidth()}px;` +
      "background:var(--omp-surface);color:var(--omp-text);font-family:var(--omp-font);" +
      "font-size:var(--omp-font-size-sm);padding:var(--omp-space-2);padding-top:36px;overflow-y:auto;" +
      "display:none;z-index:20;border-left:1px solid var(--omp-border);box-sizing:border-box;";

    const panelResizeHandle = document.createElement("div");
    panelResizeHandle.setAttribute("data-role", "parameter-panel-resize-handle");
    panelResizeHandle.style.cssText =
      "position:absolute;top:0;left:-4px;bottom:0;width:8px;cursor:ew-resize;z-index:21;";
    panel.appendChild(panelResizeHandle);
    panelResizeHandle.addEventListener("pointerdown", (ev) => this.#onPanelResizeStart(ev));

    // Eigenständiges Content-Element: die Render-Methoden unten leeren/
    // befüllen nur dieses (via replaceChildren) statt `panel` selbst —
    // sonst würde jedes Neu-Rendern den Resize-Handle mit wegwischen.
    const panelContent = document.createElement("div");
    panelContent.setAttribute("data-role", "parameter-panel-content");
    panel.appendChild(panelContent);

    const snapshotBar = document.createElement("div");
    snapshotBar.setAttribute("data-role", "snapshot-bar");
    snapshotBar.style.cssText =
      "position:absolute;bottom:0;left:0;right:0;padding:var(--omp-space-2) var(--omp-space-3);" +
      "background:var(--omp-surface);color:var(--omp-text);font-family:var(--omp-font);font-size:var(--omp-font-size-sm);" +
      "display:flex;gap:var(--omp-space-2);align-items:center;z-index:10;" +
      "border-top:1px solid var(--omp-border);box-sizing:border-box;";

    // Katalog-Palette (UMSETZUNG.md C8): Node-Typen aus /api/v1/catalog
    // mit Start-Button, symmetrisch zum Parameter-Panel auf der rechten
    // Seite platziert.
    const palette = document.createElement("div");
    palette.setAttribute("data-role", "palette");
    // Breite 160px→220px (Nutzerauftrag 2026-09-02, "moderner und
    // übersichtlicher") — die Katalog-Karten unten (Beschreibung +
    // Ressourcen-Schätzung + Profil-Ampel + laufende Instanzen je Eintrag)
    // waren bei 160px auf 9px-Schrift angewiesen, um überhaupt lesbar zu
    // bleiben; 220px erlaubt die normale --omp-font-size-xs-Stufe.
    palette.style.cssText =
      "position:absolute;top:0;left:0;bottom:0;width:var(--omp-palette-w);" +
      "background:var(--omp-surface);color:var(--omp-text);font-family:var(--omp-font);font-size:var(--omp-font-size-sm);" +
      "padding:var(--omp-space-2);padding-top:0;overflow-y:auto;overflow-x:hidden;" +
      "z-index:10;border-right:1px solid var(--omp-border);box-sizing:border-box;";

    // Kontextmenü für den Host-Umzug (Bug 1, Nutzerentscheidung
    // 2026-08-14: Drag bleibt in der eigenen Zone geklemmt, Umzug läuft
    // stattdessen über den ⇄-Knopf im Kachelkopf (seit 2026-10-09, vorher
    // Rechtsklick), s.
    // #openHostMigrateMenu) — leichtgewichtiges HTML-Overlay statt
    // SVG-Untermenü, gleiches Grundprinzip wie Palette/Panel oben.
    const hostMigrateMenu = document.createElement("div");
    hostMigrateMenu.setAttribute("data-role", "host-migrate-menu");
    // .omp-popover (design-tokens.css, 2026-09-02) bündelt die
    // Fläche/Rahmen/Schatten-Formel, die hier vorher inline dupliziert
    // war — Positionierung (fixed/min-width/padding/z-index) bleibt
    // hier, weil sie zu dieser konkreten Aufrufstelle gehört.
    hostMigrateMenu.className = "omp-popover";
    hostMigrateMenu.style.cssText = "position:fixed;display:none;min-width:160px;padding:4px 0;z-index:30;";

    // Eigenes Geschwister-Element (nicht Kind der Palette): deren Inhalt wird bei jedem
    // Rendern per replaceChildren geleert.
    const paletteResizeHandle = document.createElement("div");
    paletteResizeHandle.setAttribute("data-role", "palette-resize-handle");
    paletteResizeHandle.style.cssText =
      "position:absolute;top:0;bottom:0;left:calc(var(--omp-palette-w) - 4px);width:8px;cursor:ew-resize;z-index:11;";
    paletteResizeHandle.addEventListener("pointerdown", (ev) => {
      ev.preventDefault();
      const startX = ev.clientX;
      const startW = palette.getBoundingClientRect().width;
      paletteResizeHandle.setPointerCapture(ev.pointerId);
      const move = (e: PointerEvent) => {
        const w = Math.min(PALETTE_WIDTH_MAX, Math.max(PALETTE_WIDTH_MIN, startW + e.clientX - startX));
        this.style.setProperty("--omp-palette-w", `${w}px`);
      };
      const end = (e: PointerEvent) => {
        paletteResizeHandle.removeEventListener("pointermove", move);
        paletteResizeHandle.removeEventListener("pointerup", end);
        paletteResizeHandle.removeEventListener("pointercancel", end);
        paletteResizeHandle.releasePointerCapture(e.pointerId);
        localStorage.setItem(PALETTE_WIDTH_STORAGE_KEY, String(Math.round(palette.getBoundingClientRect().width)));
      };
      paletteResizeHandle.addEventListener("pointermove", move);
      paletteResizeHandle.addEventListener("pointerup", end);
      paletteResizeHandle.addEventListener("pointercancel", end);
    });

    this.replaceChildren(svg, breadcrumb, panel, palette, paletteResizeHandle, snapshotBar, hostMigrateMenu, this.#buildEdgeLegend());
    this.#svg = svg;
    this.#viewportGroup = viewportGroup;
    this.#breadcrumbBar = breadcrumb;
    this.#panelContainer = panel;
    this.#panelResizeHandle = panelResizeHandle;
    this.#panelContent = panelContent;
    this.#snapshotBar = snapshotBar;
    this.#palette = palette;
    this.#hostMigrateMenu = hostMigrateMenu;
  }

  async #fetchAndRender() {
    const response = await apiFetch("/api/v1/graph");
    this.#graph = await response.json();
    for (const node of this.#graph.nodes) {
      node.inputs = sortPorts(node.inputs);
      node.outputs = sortPorts(node.outputs);
    }
    void this.#syncMultiviewerScopes();
    // Node beendet, während sein Parameter-Tab offen ist: Tab schließen, sonst pollt das Panel-Bundle (Mischer-Monitor
    // 25×/s, Graph-Abruf alle 2 s) ins Leere und hängt die Seite auf.
    if (this.#panelNodeId !== null && !this.#graph.nodes.some((n) => n.id === this.#panelNodeId)) this.#closePanel();
    this.#cleanupStalePreviewState();
    this.#portTransport.clear();
    for (const node of this.#graph.nodes) {
      for (const p of [...node.inputs, ...node.outputs]) {
        if (p.transport) this.#portTransport.set(p.id, p.transport);
      }
    }
    // Kapitel 12 Teil 2: best effort — ein fehlgeschlagener Workflow-
    // Abruf (z. B. fehlende Rechte) lässt den Graphen selbst unberührt,
    // nur die Rahmen bleiben dann leer statt den ganzen Refresh
    // abzubrechen.
    try {
      const workflowsRes = await apiFetch("/api/v1/workflows");
      this.#workflows = workflowsRes.ok ? await workflowsRes.json() : [];
    } catch {
      this.#workflows = [];
    }
    if (this.#folderSource === "category") this.#categories = await fetchCategories();
    if (this.#openFolder !== null && !this.#workflows.some((wf) => this.#groupOf(wf) === this.#openFolder)) this.#leaveFolder(false);
    // Kap. 88: Schnittstellen laufender Workflows auflösen (für die Linien zu den Pads), best effort.
    try {
      const withIfc = this.#workflows.filter((wf) =>
        wf.status === "started" &&
        (((wf.definition.interface as WorkflowInterface | undefined)?.outputs?.length ?? 0) +
              ((wf.definition.interface as WorkflowInterface | undefined)?.inputs?.length ?? 0)) > 0
      );
      const resolved = await Promise.all(
        withIfc.map(async (wf): Promise<[string, ResolvedInterfaceView] | null> => {
          const res = await apiFetch(`/api/v1/workflows/${encodeURIComponent(wf.id)}/interface`);
          return res.ok ? [wf.id, (await res.json()) as ResolvedInterfaceView] : null;
        }),
      );
      this.#workflowInterfaces = new Map(resolved.filter((r): r is [string, ResolvedInterfaceView] => r !== null));
    } catch {
      this.#workflowInterfaces = new Map();
    }
    // Nicht gestartete Workflows: voraussichtliche Hosts je Rolle (best effort, ohne Plan gilt "lokal"/Rollen-Host).
    try {
      const idle = this.#workflows.filter((wf) => !wf.runtime || Object.keys(wf.runtime).length === 0);
      const plans = await Promise.all(
        idle.map(async (wf): Promise<[string, StartPlan] | null> => {
          const res = await apiFetch(`/api/v1/workflows/${encodeURIComponent(wf.id)}/plan`);
          return res.ok ? [wf.id, (await res.json()) as StartPlan] : null;
        }),
      );
      this.#workflowPlans = new Map(plans.filter((p): p is [string, StartPlan] => p !== null));
    } catch {
      this.#workflowPlans = new Map();
    }
    // Beide geben nur zurück, *ob* sich #positions geändert hat, statt
    // selbst zu speichern — sonst würde ein Zwischen-Save mit dem noch
    // unangepassten Viewport (IDENTITY_VIEWPORT vor dem Fit unten)
    // persistiert und ein späterer Reload fiele fälschlich nicht mehr auf
    // #fitViewportToPositions() zurück, weil `blob.viewport` dann schon
    // (falsch) gesetzt wäre.
    let changed = this.#pruneStalePositions();
    changed = this.#pruneStaleHostViewPositions() || changed;
    changed = this.#reconcileGroupScopePendingInstances() || changed;
    changed = this.#assignMissingPositions(false) || changed;
    // Kapitel 13: zwischenzeitlich neu erschienene Root-Node-Kacheln
    // (z. B. per Instanz-Launcher gestartet, während die Host-Ansicht
    // bereits aktiv ist) bekämen sonst erst beim nächsten manuellen
    // Ein-/Ausschalten eine Lane-Position statt der generischen
    // #assignMissingPositions()-Rasterposition oben.
    // Nicht im geöffneten Workflow: dort stehen die Workflow-Nodes als freie Kacheln, die Lane-Anordnung des Roots würde sie
    // bei jedem Abruf auf Lane-Plätze weit unten setzen (Kacheln verschwanden nach etwa einer Sekunde aus dem Bild).
    if (this.#hostViewEnabled && !this.#workflowEditId) {
      changed = this.#arrangeIntoLanes(this.#rootZoneTiles()) || changed;
    }
    if (this.#viewportNeedsFit) {
      this.#viewportNeedsFit = false;
      this.#viewport = this.#fitViewportToPositions();
      this.#applyViewportTransform();
      changed = true;
    }
    if (changed) this.#saveLayout();
    this.#render();
  }

  // Entfernt Positions-Einträge für Nodes/Gruppen, die nicht mehr
  // existieren (z. B. gestoppte Instanzen, UMSETZUNG.md C8) — ohne das
  // wächst `#positions` über viele Sitzungen unbegrenzt: `#assignMissing
  // Positions()`s Index zählt alle jemals gespeicherten Einträge, verwaiste
  // Einträge schieben neue Kacheln immer weiter nach unten/rechts, und
  // seit dem Viewport-Persistenz-Fix (2026-07-12) verzerren sie auch
  // `#fitViewportToPositions()`s Bounding-Box (Nutzerfund: Kacheln lagen
  // nach mehreren Sitzungen weit außerhalb des sichtbaren Bereichs).
  // `workflowMemberIds` seit dem Nutzerfund 2026-09-03 (s. `#assign
  // MissingPositions`-Doku) zusätzlich aus `validIds` AUSGESCHLOSSEN
  // (nicht nur beim Neu-Vergeben, auch hier beim Aufräumen): ohne das
  // wäre ein durch die verbleibende, kleine Backend-Timing-Lücke (s.
  // `awaitRegistration`) einmal fälschlich vergebener Root-Positions-
  // Eintrag für einen Workflow-Mitgliedsknoten PERMANENT — der Knoten
  // bleibt ja ein gültiger `#graph.nodes`-Eintrag, nur eben keine
  // eigene Root-Kachel mehr. Mit dem Ausschluss räumt sich ein solcher
  // Ausrutscher spätestens im NÄCHSTEN `#fetchAndRender()`-Lauf von
  // selbst wieder auf, statt für die Lebensdauer der Instanz stehen zu
  // bleiben.
  #pruneStalePositions(): boolean {
    const workflowMemberIds = this.#scope === null ? this.#allWorkflowMemberNodeIds() : new Set<string>();
    const validIds = new Set<string>([
      ...this.#graph.nodes.map((n) => n.id).filter((id) => !workflowMemberIds.has(id)),
      ...Object.keys(this.#groupTree.groups),
      ...this.#workflowEditRolePlaceholderIds(),
      ...this.#allWorkflowTileIds(),
      ...this.#allWorkflowGroupTileIds(),
    ]);
    let changed = false;
    for (const id of Object.keys(this.#positions)) {
      if (!validIds.has(id)) {
        delete this.#positions[id];
        changed = true;
      }
    }
    return changed;
  }

  // Kapitel 13: Gegenstück zu #pruneStalePositions() für die separat
  // gemerkte Lane-Anordnung (#hostViewPositions) — enthält Root-Node-IDs,
  // Root-Gruppen-IDs (seit dem Nutzerfund 2026-08-12, s.
  // #rootZoneTileIds-Doku) UND seit Kapitel 13 Teil 4 auch Workflow-
  // Kacheln-IDs (s. #arrangeIntoLanes), sonst wächst sie über viele
  // Sitzungen unbegrenzt mit längst entfernten Instanzen/aufgelösten
  // Gruppen/Workflows weiter. `workflowMemberIds`-Ausschluss seit dem
  // Nutzerfund 2026-09-03 — s. `#pruneStalePositions`-Doku, hier live
  // reproduziert: `hostViewPositions` sammelte trotz Nachtrag 169/171s
  // Backend-Timing-Fixes weiterhin Einträge für Workflow-Mitgliedsknoten
  // an (per CDP-Test bestätigt), weil ein einmal in der kleinen
  // verbleibenden Backend-Lücke zugewiesener Lane-Eintrag hier bisher
  // NIE wieder aufgeräumt wurde.
  #pruneStaleHostViewPositions(): boolean {
    const workflowMemberIds = this.#scope === null ? this.#allWorkflowMemberNodeIds() : new Set<string>();
    const validIds = new Set([
      ...this.#graph.nodes.map((n) => n.id).filter((id) => !workflowMemberIds.has(id)),
      ...Object.keys(this.#groupTree.groups),
      ...this.#allWorkflowTileIds(),
    ]);
    let changed = false;
    for (const id of Object.keys(this.#hostViewPositions)) {
      if (!validIds.has(id)) {
        delete this.#hostViewPositions[id];
        changed = true;
      }
    }
    return changed;
  }

  // Löst #groupScopePendingInstances gegen den aktuellen #graph.nodes-
  // Stand auf (s. dortige Doku) — Gegenstück zu
  // #reconcileWorkflowScopePendingInstances, nur fürs B5-Gruppenmodell.
  // Läuft bei jedem #fetchAndRender(), nicht nur während eine Gruppe
  // offen ist: die Ziel-Gruppe steht schon fest (im Map-Value), der
  // Nutzer kann also zwischenzeitlich woanders hin navigiert sein, ohne
  // dass das Node deshalb am Root landen soll.
  #reconcileGroupScopePendingInstances(): boolean {
    if (this.#groupScopePendingInstances.size === 0) return false;
    let changed = false;
    for (const node of this.#graph.nodes) {
      if (!node.instanceId) continue;
      const groupId = this.#groupScopePendingInstances.get(node.instanceId);
      if (groupId === undefined) continue;
      this.#groupScopePendingInstances.delete(node.instanceId);
      this.#groupTree = addMember(this.#groupTree, groupId, node.id);
      changed = true;
    }
    return changed;
  }

  // Serialisiert #fetchAndRender()-Aufrufe über eine Promise-Kette.
  // Ohne das können mehrere SSE-Events kurz hintereinander (z. B. mehrere
  // vom Instanz-Launcher gestartete Nodes, die binnen Sekunden alle
  // registrieren, UMSETZUNG.md C8) überlappende #fetchAndRender()-Läufe
  // auslösen: jeder liest #positions, bevor der vorherige Lauf seine
  // frisch zugewiesene defaultPosition() zurückgeschrieben hat, wodurch
  // mehrere neue Kacheln denselben Index/dieselbe Default-Position
  // bekommen und sich optisch stapeln (in der Praxis beobachtet: vier
  // gleichzeitig gestartete Instanzen landeten alle auf (40,40)).
  #queueFetchAndRender(): Promise<void> {
    this.#renderQueue = this.#renderQueue.catch(() => {}).then(() => this.#fetchAndRender());
    return this.#renderQueue;
  }

  // Debounced Gegenstück zu #queueFetchAndRender() für SSE-getriebene
  // Refreshes (s. #graphRefreshTimer-Doku) — bündelt einen Event-Burst
  // (z. B. "node.added" + kurz danach "workflow.updated" derselben
  // Instanz) zu einem einzigen Fetch/Render, statt den Zwischenzustand
  // erst zu zeichnen und Sekundenbruchteile später zu korrigieren. Direkte
  // Aufrufer (Nutzeraktionen wie enterWorkflowEditScope) wollen dagegen
  // weiterhin sofort frische Daten und rufen bewusst #queueFetchAndRender()
  // selbst auf, nicht diese Methode.
  #scheduleGraphRefresh(): void {
    if (this.#graphRefreshTimer !== undefined) clearTimeout(this.#graphRefreshTimer);
    this.#graphRefreshTimer = setTimeout(() => {
      this.#graphRefreshTimer = undefined;
      this.#queueFetchAndRender();
    }, GRAPH_REFRESH_DEBOUNCE_MS);
  }

  // `save=false` lässt den Aufrufer selbst entscheiden, wann gespeichert
  // wird (s. #fetchAndRender(): dort soll ein einziger, konsolidierter
  // Save nach Pruning + Default-Zuweisung + ggf. Viewport-Fit passieren,
  // nicht mehrere Zwischen-Saves mit noch unfertigem Zustand).
  // Nutzerfund 2026-09-03 ("beim Workflow-Start werden die kollabierten
  // Workflow-Kacheln nach unten verschoben"): `#itemsAtScope()` liefert
  // (anders als `#buildTilesAtScope()`, das über `workflowMemberIds`
  // exakt diese IDs herausfiltert, s. dortige Doku) ALLE Root-Node-IDs
  // ungefiltert — auch die, die (sobald ihre Workflow-Rollenbindung beim
  // Server ankommt, s. `awaitRegistration`) gar nie als eigene Kachel
  // gerendert werden, weil `#buildTilesAtScope` sie ausblendet. Ohne
  // diesen Schnitt verbrauchte ein gerade erst registrierter, aber noch
  // ungebundener Workflow-Mitgliedsknoten trotzdem einen `nextIndex`-
  // Slot in der Positions-Vergabe unten — beim ALLERERSTEN Start eines
  // Workflows (noch keine gespeicherte Position für seine kollabierte
  // Kachel) schob das die spätere `workflowTileId(wf.id)`-Zuweisung
  // (Zeile unten, Teil derselben Schleife) sichtbar nach unten, obwohl
  // der Mitgliedsknoten selbst nie als eigene Kachel erschien. Dieselbe
  // `this.#scope === null`-Bedingung wie in `#buildTilesAtScope` — nur
  // am Root gilt die Kollabierung, innerhalb einer B5-Gruppe bleiben
  // Mitglieder normal sichtbar/positionierbar.
  #assignMissingPositions(save = true): boolean {
    const items = this.#itemsAtScope();
    const workflowMemberIds = this.#scope === null ? this.#allWorkflowMemberNodeIds() : new Set<string>();
    const changed = this.#assignMissingPositionsForIds([
      ...items.nodeIds.filter((nodeId) => !workflowMemberIds.has(nodeId)),
      // Dieselbe Ausnahme wie in `#buildTilesAtScope` für eine Gruppe,
      // die zugleich eine Workflow-Definition ist — ihre kollabierte
      // Darstellung ist die Workflow-Kachel unten, nicht die Gruppe
      // selbst (sonst dieselbe Slot-Verschwendung wie oben, nur für
      // Gruppen statt einzelne Knoten).
      ...items.groupIds.filter((groupId) => !(this.#scope === null && this.#groupTree.groups[groupId]?.workflowId)),
      ...this.#workflowEditRolePlaceholderIds(),
      ...this.#visibleWorkflowTileIds(),
    ]);
    if (changed && save) this.#saveLayout();
    return changed;
  }

  // Kern von #assignMissingPositions() (Kollisionsvermeidung per
  // findFreePosition), aber gezielt für eine übergebene ID-Liste statt
  // immer nur für #itemsAtScope() aufrufbar — s. #renderRunningWorkflowScope
  // Live-Fund 2026-09-11 ("Nodes im laufenden Workflow überlappen beim
  // Doppelklick"): dessen Rollen-Nodes sind über #assignMissingPositions()
  // selbst NIE erreichbar, weil `workflowMemberIds` sie dort (§ oben:
  // "kollabierte EINE Wurfklappe-Kachel am Root") absichtlich ausschließt
  // — ohne einen eigenen Aufruf blieben frisch gestartete (neue Instanz-
  // ID bei jedem Workflow-Neustart) Rollen-Nodes komplett ohne Position
  // und landeten alle bei `#renderTile`s `{x:0,y:0}`-Fallback exakt
  // übereinander.
  #assignMissingPositionsForIds(ids: string[]): boolean {
    let changed = false;
    // Index für defaultPosition() startet bei der Anzahl bereits
    // bekannter Positionen, nicht bei 0 innerhalb dieses Aufrufs: die
    // Reihenfolge von items.nodeIds folgt der Registry-Rückgabe (z. B.
    // nach letzter Aktivität sortiert, nicht nach Registrierungs-
    // reihenfolge) und ist zwischen Aufrufen instabil. Erscheinen neue
    // Nodes einzeln nacheinander (UMSETZUNG.md C8: mehrere Instanzen
    // kurz hintereinander aus der GUI gestartet), landet der jeweils
    // einzige neue Eintrag sonst bei jedem Aufruf erneut auf Index 0 und
    // alle stapeln sich auf derselben Default-Position — beobachtet mit
    // vier gestarteten Instanzen, die alle auf (40,40) landeten.
    let nextIndex = Object.keys(this.#positions).length;
    // Bug: eine neue Kachel landete stur auf ihrem Grid-Slot, auch wenn
    // dort längst eine manuell verschobene Kachel saß (defaultPosition()
    // kennt nur den Index, nicht die tatsächliche Belegung) — sie
    // stapelten sich sichtbar. `occupied` sammelt alle bereits bekannten
    // Kachel-Rechtecke, findFreePosition() überspringt besetzte
    // Grid-Slots; jede neu vergebene Position wird sofort mit
    // aufgenommen, damit zwei neue Kacheln im selben Aufruf sich nicht
    // gegenseitig überlappen.
    const occupied: Rect[] = Object.entries(this.#positions).map(([id, pos]) => ({
      x: pos.x,
      y: pos.y,
      width: NODE_WIDTH,
      height: this.#tileHeightById.get(id) ?? nodeHeight(0, 0),
    }));
    for (const id of ids) {
      if (!this.#positions[id]) {
        const height = this.#tileHeightById.get(id) ?? nodeHeight(0, 0);
        const pos = findFreePosition(occupied, nextIndex, NODE_WIDTH, height);
        this.#positions[id] = pos;
        occupied.push({ x: pos.x, y: pos.y, width: NODE_WIDTH, height });
        nextIndex++;
        changed = true;
      }
    }
    return changed;
  }

  // Positionen der Rollen-Kacheln INNERHALB des gerade bearbeiteten
  // Workflows (s. #renderWorkflowEditScope) — aus dem lokalen Entwurf,
  // nicht aus dem zuletzt gespeicherten Stand, sonst bekäme eine gerade
  // erst im Entwurf hinzugefügte, noch ungespeicherte Rolle nie eine
  // Position zugewiesen.
  #workflowEditRolePlaceholderIds(): string[] {
    if (!this.#workflowEditId || !this.#workflowEditDraft) return [];
    const workflowId = this.#workflowEditId;
    return this.#workflowEditDraft.roles.map((role) => pausedPlaceholderId(workflowId, role.name));
  }

  // Eine einzige, kollabierte Kachel-Position pro Workflow — JEDER
  // Status, nicht nur gestoppt/pausiert (s. #renderWorkflowTiles):
  // Nutzerwunsch 2026-07-26: "im Root soll ein Workflow aussehen wie
  // eine Gruppe", auch während er läuft — also eine Position pro
  // Workflow statt (wie vorher, nur für laufende) einer pro Runtime-Node.
  #workflowTileHeightById(tileId: string): number {
    return workflowTileHeight(this.#workflowsInScope().find((w) => w.id === workflowIdFromTileId(tileId)));
  }

  // Alle Workflow- und Ordner-Kacheln, auch gerade verdeckte: ihre Positionen dürfen nicht aufgeräumt werden.
  #allWorkflowTileIds(): string[] {
    return [
      ...this.#workflows.map((wf) => wf.id),
      ...folderNames(this.#workflows).map((n) => folderEntryId("folder", n)),
      ...folderNames(this.#workflows, (wf) => wf.definition.category).map((n) => folderEntryId("category", n)),
    ].map(workflowTileId);
  }

  // Alle Node-IDs, die zur Runtime IRGENDEINES Workflows gehören — am
  // Root-Scope ausgeschlossen aus der normalen Kachel-Liste
  // (#buildTilesAtScope), weil sie stattdessen als Teil ihrer
  // kollabierten Workflow-Kachel gezählt werden (s. dortige Doku, sonst
  // erschiene ein laufender Workflow doppelt: als Kachel UND als seine
  // einzelnen Mitglieder).
  // Domain-Ansicht: ein laufender Workflow, dessen Instanzen in verschiedenen MXL-Domains laufen (z. B. die Zonentrennungs-
  // Demo), wird nicht als eine Sammelkachel gezeigt, sondern aufgeklappt: seine Nodes stehen einzeln in den Zonen ihrer
  // Domain. Sonst ließe sich die Trennung am Root nicht sehen.
  #expandedWorkflowIds(): Set<string> {
    const out = new Set<string>();
    if (this.#zoneMode !== "domain") return out;
    for (const wf of this.#workflows) {
      const rts = Object.values(wf.runtime ?? {});
      if (rts.length === 0) continue;
      const doms = new Set(rts.map((rt) => instanceDomain(this.#paletteInstances.find((i) => i.id === rt.instanceId))));
      if (doms.size > 1) out.add(wf.id);
    }
    return out;
  }

  #allWorkflowMemberNodeIds(): Set<string> {
    const ids = new Set<string>();
    // Im geöffneten Workflow sind seine Nodes echte Kacheln mit eigenen Positionen: sie dürfen weder aus #positions
    // aufgeräumt noch neu vergeben werden (sonst springen sie nach „Auto anordnen“ beim nächsten Abruf nach unten aus dem Bild).
    if (this.#workflowEditId) return ids;
    const expanded = this.#expandedWorkflowIds();
    for (const wf of this.#workflows) {
      if (expanded.has(wf.id)) continue;
      for (const rt of Object.values(wf.runtime ?? {})) {
        if (rt.nodeId) ids.add(rt.nodeId);
      }
    }
    return ids;
  }

  #itemsAtScope(): { nodeIds: string[]; groupIds: string[] } {
    if (this.#openFolder !== null) return { nodeIds: [], groupIds: [] };
    return topLevelItems(
      this.#groupTree,
      this.#scope,
      this.#graph.nodes.map((n) => n.id),
    );
  }

  // Kapitel 13 (docs/END-GOAL-FEATURES.md §13): dieselbe Node-/Gruppen-
  // Auswahl wie #itemsAtScope()/#buildTilesAtScope() für den Root-Scope,
  // aber bewusst UNABHÄNGIG vom aktuell offenen #scope — die Host-Ansicht
  // betrifft immer die Root-Kacheln, auch wenn der Aufruf (z. B.
  // #saveLayout während einer Kachel-Verschiebung innerhalb einer
  // Gruppe) gerade in einem anderen Scope passiert. Workflow-Kacheln
  // bleiben hier außen vor — eigener Renderpfad (#renderWorkflowTiles),
  // eigene TileSpec-lose ID-Liste, dafür aber seit dem Nutzerfund
  // 2026-08-13 ("Regie 1 sollte multihost sein, wird aber im
  // Host-Fenster nicht gezeichnet") separat in #arrangeIntoLanes/
  // #hostZones/#buildHostZoneLayer eingebunden (s. #zoneIdForWorkflow) —
  // sie verharren also NICHT mehr komplett außerhalb der Lanes wie vor
  // Kapitel 13 Teil 4, nur eben nicht über diese Node-/Gruppen-Liste.
  // Echte B5-Gruppen bekommen seit dem Nutzerfund 2026-08-12 ("Gruppen-
  // Nodes werden nicht in der Host-Ansicht angezeigt") ebenfalls eine
  // Zone (s. #zoneIdForTile-Doku), statt wie zuvor komplett außerhalb
  // der Lanes an ihrer alten Freilayout-Position zu verharren.
  #rootZoneTileIds(): { nodeIds: string[]; groupIds: string[] } {
    const items = topLevelItems(this.#groupTree, null, this.#graph.nodes.map((n) => n.id));
    const workflowMemberIds = this.#allWorkflowMemberNodeIds();
    const nodeIds = items.nodeIds.filter((id) => !workflowMemberIds.has(id));
    // Eine Gruppe, die zugleich einen Workflow repräsentiert, erscheint
    // am Root bereits über #renderWorkflowTiles() (s. #buildTilesAtScope-
    // Kommentar zu group.workflowId) — dieselbe Ausnahme gilt hier.
    const groupIds = items.groupIds.filter((id) => !this.#groupTree.groups[id]?.workflowId);
    return { nodeIds, groupIds };
  }

  #rootZoneTileIdsFlat(): string[] {
    const { nodeIds, groupIds } = this.#rootZoneTileIds();
    return [...nodeIds, ...groupIds];
  }

  #rootZoneTiles(): TileSpec[] {
    const { nodeIds, groupIds } = this.#rootZoneTileIds();
    const nodeIdSet = new Set(nodeIds);
    const tiles: TileSpec[] = [];
    for (const node of this.#graph.nodes) {
      if (!nodeIdSet.has(node.id)) continue;
      tiles.push({
        id: node.id,
        label: node.label,
        inputs: node.inputs,
        outputs: node.outputs,
        kind: "node",
        health: node.health,
        instanceId: node.instanceId,
      });
    }
    if (groupIds.length > 0) {
      const allPorts = this.#allPortRefs();
      for (const groupId of groupIds) {
        const group = this.#groupTree.groups[groupId];
        if (!group) continue;
        const { inputs, outputs } = promotedPorts(this.#groupTree, groupId, allPorts, this.#graph.edges);
        tiles.push({
          id: groupId,
          label: group.label,
          inputs: inputs.map((p) => ({ id: p.portId, label: p.label, format: p.format })),
          outputs: outputs.map((p) => ({ id: p.portId, label: p.label, format: p.format })),
          kind: "group",
          health: "",
        });
      }
    }
    return tiles;
  }

  // Welche Zone (Host) eine Root-Gruppen-Kachel zugeordnet ist: die
  // gemeinsame Zone all ihrer (rekursiven) Mitglieder-Nodes, sofern
  // eindeutig — eine Gruppe KANN Nodes auf verschiedenen Hosts
  // enthalten (deshalb ursprünglich ganz von der Zonen-Zuordnung
  // ausgenommen), landet dann aber in der eigenen "Gruppen über mehrere
  // Hosts"-Lane statt gar nicht angezeigt zu werden. Eine leere Gruppe
  // (nur verschachtelte Untergruppen ohne eigene Nodes, praktisch nie
  // der Fall) zählt ebenfalls als gemischt — es gibt keine sinnvollere
  // Einzel-Zone dafür.
  #zoneIdForGroup(groupId: string): string {
    const memberIds = flattenMembers(this.#groupTree, groupId);
    const zones = new Set(memberIds.map((id) => this.#zoneIdForNodeId(id)));
    return zones.size === 1 ? [...zones][0] : "mixed";
  }

  // Zone einer Workflow-Kachel (Kapitel 13 Teil 4, Nutzerfund 2026-08-13:
  // "Regie 1 sollte multihost sein, wird aber im Host-Fenster nicht
  // gezeichnet") — analog #zoneIdForGroup, aber direkt aus
  // wf.runtime[role].hostId statt über #paletteInstances-Join (die
  // Workflow-API liefert hostId bereits inline pro Rolle mit, s.
  // orchestrator/internal/httpapi/workflow_handlers.go). Kein Runtime
  // (gestoppt/pausiert) oder eine Rolle ohne hostId (lokal gestartet)
  // zählt als "local", uneinheitliche Rollen-Hosts als "mixed" (gleiche
  // Bedeutung wie bei #zoneIdForGroup).
  #zoneIdForWorkflow(wf: WorkflowSummary): string {
    const runtime = wf.runtime;
    if (this.#zoneMode === "domain") {
      // Läuft der Workflow, zählen die Domains seiner Instanzen, sonst die Definition (Workflow- und Rollen-Domain).
      if (runtime && Object.keys(runtime).length > 0) {
        const set = new Set(Object.values(runtime).map((rt) => instanceDomain(this.#paletteInstances.find((i) => i.id === rt.instanceId))));
        return set.size === 1 ? [...set][0] : "mixed";
      }
      return workflowDomainZone(wf.definition?.roles, wf.definition?.settings as { domain?: string } | undefined, wf.ownDomain);
    }
    // Nicht gestartet: Zone aus der Planung (voraussichtlicher Host je Rolle); verteilt sich der Workflow auf
    // mehrere Hosts, steht die Kachel in "mixed" und jede beteiligte Zone zeigt einen "Geplant"-Eintrag.
    if (!runtime || Object.keys(runtime).length === 0) return zoneForStoppedWorkflow(this.#planInput(wf));
    const zones = new Set(Object.values(runtime).map((rt) => rt.hostId || "local"));
    return zones.size === 1 ? [...zones][0] : "mixed";
  }

  #planInput(wf: WorkflowSummary): PlanInput {
    return {
      name: wf.name,
      hasRuntime: !!wf.runtime && Object.keys(wf.runtime).length > 0,
      plan: this.#workflowPlans.get(wf.id),
      roles: (wf.definition?.roles ?? []).map((r) => ({ name: r.name, hostId: r.hostId })),
    };
  }

  // "Geplant"-Einträge einer Host-Zone: nicht gestartete Workflows, die sich über mehrere Zonen verteilen.
  #zoneTopInset(zoneId: string): number {
    if (this.#collapsedZoneIds.has(zoneId)) return 0;
    return this.#ghostBlockInset(zoneId) + workflowBandHeight(this.#workflowsForZone(zoneId), this.#laneWidth(zoneId));
  }
  #ghostBlockInset(zoneId: string): number {
    const n = this.#ghostsForZone(zoneId).length;
    return n > 0 ? ghostBlockHeight(n) : 0;
  }
  // Workflows einer Zone in fester, stabiler Reihenfolge (Name, dann ID) — Reihenfolge des Unterbereichs.
  #workflowsForZone(zoneId: string): WorkflowSummary[] {
    return this.#workflowsInScope()
      .filter((wf) => this.#zoneIdForWorkflow(wf) === zoneId)
      .sort((a, b) => Number(!a.folderCounts) - Number(!b.folderCounts) || a.name.localeCompare(b.name) || a.id.localeCompare(b.id));
  }
  #ghostsForZone(zoneId: string): GhostEntry[] {
    if (this.#zoneMode === "domain") return []; // "Geplant"-Einträge gibt es nur je Host
    return ghostEntriesForZone(zoneId, this.#workflowsInScope().filter((wf) => !wf.folderCounts).map((wf) => this.#planInput(wf)));
  }

  // Anzeigename des Hosts einer Kachel (Domain-Ansicht: Host je Node sichtbar). "" = unbekannt/kein Launcher-Node.
  #hostLabelForTileId(tileId: string): string {
    const node = this.#graph.nodes.find((n) => n.id === tileId);
    if (!node?.instanceId) return "";
    const inst = this.#paletteInstances.find((i) => i.id === node.instanceId);
    if (!inst) return "";
    if (!inst.hostId) return tt("flow.hostChip.local");
    return this.#paletteHosts.find((h) => h.id === inst.hostId)?.label ?? inst.hostId;
  }

  #zoneIdForNodeId(nodeId: string): string {
    const node = this.#graph.nodes.find((n) => n.id === nodeId);
    // Domain-Ansicht (Kap. 103): Nodes ohne Launcher-Instanz liegen, soweit bekannt, in der Standarddomain.
    if (this.#zoneMode === "domain") {
      return instanceDomain(node?.instanceId ? this.#paletteInstances.find((i) => i.id === node.instanceId) : undefined);
    }
    if (!node?.instanceId) return "unassigned";
    const inst = this.#paletteInstances.find((i) => i.id === node.instanceId);
    if (!inst || !inst.hostId) return "local";
    return inst.hostId;
  }

  // Welcher Zone (Host) eine Root-Kachel zugeordnet ist — reine
  // Client-Arbeit (§13.1: "der Join graph.instanceId → instances.hostId
  // → hosts.label ist reine Client-Arbeit, für Teil 1 ist kein neuer
  // Endpunkt nötig"). "local" = kein instanceId→hostId (lokal gestartet
  // oder Instanz-Liste kurzzeitig veraltet), "unassigned" = gar kein
  // instanceId (manuell gestartet, kein Launcher-Node, C8), "mixed" =
  // Gruppen-Kachel mit Mitgliedern auf uneinheitlichen Zonen
  // (#zoneIdForGroup-Doku).
  #zoneIdForTile(tile: TileSpec): string {
    return this.#zoneIdForTileId(tile.id);
  }

  // Wie #zoneIdForTile, aber ohne TileSpec — für Kapitel 13 Teil 2s
  // Kanten-Klassifizierung (#renderEdge), die nur die tileId aus
  // #portLocation kennt, keine volle TileSpec.
  //
  // Live-Fund 2026-08-14 ("Neue Gruppe" verschwand beim Ziehen in der
  // Host-Ansicht, erst nach Reload zurück): eine kollabierte Workflow-
  // Kachel (`workflow-tile:<id>`, s. #renderWorkflowTiles) ist WEDER eine
  // #groupTree-Gruppe NOCH ein echter #graph.nodes-Eintrag — fiel bislang
  // auf #zoneIdForNodeId() durch, das für eine unbekannte ID "unassigned"
  // zurückgab. #clampToOwnZone (Bug 1, selbe Sitzung) klemmte den Drag
  // dadurch auf die X-Spanne der "Unzugeordnet"-Lane statt der Lane, in
  // der die Kachel tatsächlich gerendert wird (#zoneIdForWorkflow) — die
  // Kachel sprang optisch in eine andere Lane und verschwand dort
  // faktisch (kein Re-Render bringt sie zurück, nur #fetchAndRender()
  // nach einem Reload berechnet ihre Position über #arrangeIntoLanes neu
  // und "repariert" sie). Own-Zone-Auflösung jetzt IDENTISCH zu der, die
  // #renderWorkflowTiles/#arrangeIntoLanes/#buildHostZoneLayer für
  // dieselbe ID verwenden.
  #zoneIdForTileId(tileId: string): string {
    const workflowId = workflowIdFromTileId(tileId);
    if (workflowId !== null) {
      const wf = this.#workflowsInScope().find((w) => w.id === workflowId);
      return wf ? this.#zoneIdForWorkflow(wf) : "unassigned";
    }
    return this.#groupTree.groups[tileId] ? this.#zoneIdForGroup(tileId) : this.#zoneIdForNodeId(tileId);
  }

  // Zonen-Reihenfolge für die festen Lanes (§13.5 Frage 1, Nutzerwahl
  // 2026-08-10: "feste vertikale Lanes"): immer zuerst die lokale Zone
  // (Orchestrator-Host selbst registriert sich nie als eigener Host-
  // Datensatz, s. §13.1), dann alle registrierten Remote-Hosts in
  // API-Reihenfolge, danach — nur falls tatsächlich betroffen —
  // "Unzugeordnet", zuletzt "Gruppen über mehrere Hosts" (Nutzerfund
  // 2026-08-12: Gruppen-Kacheln mit uneinheitlichen Mitglieder-Zonen,
  // s. #zoneIdForGroup-Doku).
  #hostZones(tiles: TileSpec[]): { id: string; label: string; metrics?: HostMetrics; maintenance?: HostMaintenance; subtitle?: string }[] {
    if (this.#zoneMode === "domain") {
      const used = this.#paletteInstances.map((i) => instanceDomain(i));
      const own = new Map(this.#workflows.flatMap((wf) => (wf.ownDomain ? [[wf.ownDomain, wf.name] as const] : [])));
      for (const wf of this.#workflowsInScope()) if (wf.ownDomain) used.push(wf.ownDomain);
      const zones: { id: string; label: string; subtitle?: string }[] = domainZones(this.#domains, used, own);
      const wfMixed = this.#workflowsInScope().some((wf) => this.#zoneIdForWorkflow(wf) === "mixed");
      if (wfMixed || tiles.some((t) => this.#zoneIdForTile(t) === "mixed")) zones.push({ id: "mixed", label: tt("flow.28a45c") });
      return zones;
    }
    const zones: { id: string; label: string; metrics?: HostMetrics; maintenance?: HostMaintenance }[] = [
      { id: "local", label: tt("flow.b40ef3") },
      ...this.#paletteHosts.map((h) => ({ id: h.id, label: h.label, metrics: h.metrics, maintenance: h.maintenance })),
    ];
    if (tiles.some((t) => this.#zoneIdForTile(t) === "unassigned")) {
      zones.push({ id: "unassigned", label: tt("flow.02d6ca") });
    }
    // Workflow-Kacheln (Kapitel 13 Teil 4) landen ebenfalls in der
    // "mixed"-Lane, wenn ihre Rollen auf uneinheitlichen Hosts laufen —
    // dieselbe Lane wie gemischte B5-Gruppen, eigene Prüfung nötig, weil
    // Workflow-Kacheln nicht Teil von `tiles` sind (s. #rootZoneTileIds).
    if (
      tiles.some((t) => this.#zoneIdForTile(t) === "mixed") ||
      this.#workflowsInScope().some((wf) => this.#zoneIdForWorkflow(wf) === "mixed")
    ) {
      zones.push({ id: "mixed", label: tt("flow.28a45c") });
    }
    return zones;
  }

  /** Kurzzeile „8 Kerne · GPU · 2× Capture“ aus Host-Fähigkeiten, GPU-Telemetrie und gemeldeten I/O-Karten. */
  #hostHardwareText(hostId: string): { text: string; title: string } | null {
    const h = this.#paletteHosts.find((x) => x.id === hostId);
    if (!h) return null;
    const parts: string[] = [];
    const tips: string[] = [];
    if (h.capabilities?.numCPU) {
      parts.push(tt("flow.hw.cores", { p0: h.capabilities.numCPU }));
      tips.push(`CPU: ${tt("flow.hw.cores", { p0: h.capabilities.numCPU })}`);
    }
    if (h.metrics?.gpu) {
      const n = h.metrics.gpu.count || 1;
      parts.push(n > 1 ? `${n}× GPU` : "GPU");
      tips.push(`GPU: ${n}`);
    }
    const cards = (h.ioPorts ?? []).filter((p) => p.direction === "in").length;
    const outs = (h.ioPorts ?? []).length - cards;
    if (cards) parts.push(`${cards}× ${tt("flow.hw.capture")}`);
    if (outs) parts.push(`${outs}× ${tt("flow.hw.output")}`);
    const types = [...new Set((h.ioPorts ?? []).map((p) => p.cardType))];
    if (types.length) tips.push(`${tt("flow.hw.cards")}: ${types.join(", ")}`);
    return parts.length ? { text: parts.join(" · "), title: tips.join("\n") } : null;
  }

  // Breite EINER Lane — HOST_ZONE_LANE_WIDTH, falls der Nutzer sie nicht
  // per Ziehgriff überschrieben hat (#hostZoneWidths).
  #laneWidth(zoneId: string): number {
    return this.#hostZoneWidths[zoneId] ?? HOST_ZONE_LANE_WIDTH;
  }

  // Kumulative Start-X jeder Lane, EINMAL berechnet aus #hostZones()s
  // fester Reihenfolge — #zoneXRange/#arrangeIntoLanes/
  // #buildHostZoneLayer nutzen alle diese eine Quelle. Nötig, weil eine
  // per Ziehgriff (#hostZoneWidths) geänderte Breite ALLE nachfolgenden
  // Lanes nach rechts verschiebt — drei getrennte `x +=`-Schleifen mit
  // je eigener Breitenannahme würden sonst leicht auseinanderlaufen.
  #laneOffsets(tiles: TileSpec[]): Map<string, number> {
    const offsets = new Map<string, number>();
    let x = HOST_ZONE_MARGIN;
    for (const zone of this.#hostZones(tiles)) {
      offsets.set(zone.id, x);
      x += this.#laneWidth(zone.id) + HOST_ZONE_LANE_GAP;
    }
    return offsets;
  }

  // Ordnet jede der übergebenen Root-Node-Kacheln in die Lane ihrer
  // Zone ein — bereits in #hostViewPositions gemerkte Kacheln behalten
  // ihre (ggf. innerhalb der Lane verschobene) Position, nur wirklich
  // neue bekommen eine Default-Stapelposition innerhalb ihrer Lane.
  // Rein additiv zu #positions (schreibt nur die übergebenen IDs) —
  // aufrufbar sowohl beim Einschalten (alle Root-Node-Kacheln) als auch
  // nach einem #fetchAndRender() für zwischenzeitlich neu erschienene
  // Kacheln (s. dortiger Aufruf).
  //
  // Live-Fund 2026-08-12 (beim Verifizieren von Kapitel 13 Teil 2 mit
  // einem zweiten Host): eine "gemerkte" Position ist nur INNERHALB
  // ihrer eigenen Lane vertrauenswürdig — registriert sich ein neuer
  // Host, verschiebt sich die Lane-Reihenfolge (z. B. rückt
  // "Unzugeordnet" von Index 1 auf Index 2), und eine alte gemerkte
  // Position landet dann optisch in einer FREMDEN Lane, obwohl die
  // Kachel weiterhin korrekt der richtigen Zone zugeordnet ist (rein
  // datengetrieben über #zoneIdForTile, unabhängig von #positions).
  // Ein `remembered.x`-Abgleich gegen die Lane-Grenzen der AKTUELLEN
  // Zone verwirft eine so verwaiste Position statt sie blind zu
  // übernehmen.
  #arrangeIntoLanes(tiles: TileSpec[]): boolean {
    let changed = false;
    const zones = this.#hostZones(tiles);
    // Kapitel 13 Teil 4: Workflow-Kacheln (eigener Renderpfad, s.
    // #renderWorkflowTiles) bekommen hier eine eigene Liste aus
    // {id, height}-Einträgen — sie sind keine TileSpecs (kein Graph-Node,
    // keine Ports), teilen sich aber denselben Lane-Stapel wie die echten
    // Root-Kacheln ihrer Zone (#zoneIdForWorkflow), sonst bleiben sie wie
    // vor diesem Fix frei schwebend außerhalb des Host-Fensters.
    const workflowEntries = this.#workflowsInScope().map((wf) => ({
      id: workflowTileId(wf.id),
      zoneId: this.#zoneIdForWorkflow(wf),
      height: workflowTileHeight(wf),
    }));
    const laneOffsets = this.#laneOffsets(tiles);
    for (const zone of zones) {
      const x = laneOffsets.get(zone.id)!;
      const laneWidth = this.#laneWidth(zone.id);
      const zoneEntries: { id: string; height: number }[] = [
        ...tiles.filter((t) => this.#zoneIdForTile(t) === zone.id).map((t) => ({
          id: t.id,
          height: this.#tileHeightById.get(t.id) ?? nodeHeight(t.inputs.length, t.outputs.length),
        })),
        ...workflowEntries.filter((e) => e.zoneId === zone.id),
      ];
      // Live-Fund 2026-09-11 (Nutzerreport: "bestehende Kacheln
      // verschieben sich, wenn neue Nodes gestartet werden, und legen
      // sich übereinander"): der frühere Ein-Durchlauf-Ansatz (Live-Fund
      // 2026-08-14, s. Git-Historie) verwarf eine gemerkte Position,
      // sobald irgendeine ANDERE Kachel — auch eine gerade erst neu
      // erschienene — in DIESEM Durchlauf zufällig zuerst denselben
      // Platz beanspruchte. `zoneEntries`-Reihenfolge ist instabil (s.
      // #assignMissingPositions-Doku: Registry-Rückgabe nach letzter
      // Aktivität sortiert, nicht nach Registrierungsreihenfolge) — bei
      // jedem Poll (`#fetchAndRender`, läuft bei aktiver Host-Ansicht
      // nach jedem Refresh) konnte so eine ANDERE, längst bestehende
      // Kachel den "verworfen"-Fall treffen und sichtbar an eine neue
      // Stapelposition springen, nur weil eine neu gestartete Instanz
      // im selben Durchlauf zufällig zuerst verarbeitet wurde.
      //
      // Fix: zwei Durchgänge statt einem. Zuerst bekommen ALLE Kacheln
      // mit einer in dieser Lane gültigen gemerkten Position ihren Platz
      // reserviert — in einer von der Registry-Reihenfolge UNABHÄNGIGEN,
      // stabilen Sortierung (nach gemerktem Y, dann ID), damit das
      // Ergebnis bei gleichem gespeicherten Zustand immer identisch ist,
      // egal in welcher Reihenfolge #fetchAndRender() die Kacheln diesmal
      // zurückbekam. Erst danach bekommen Kacheln OHNE gültige gemerkte
      // Position (wirklich neue) eine freie Lücke zwischen den bereits
      // reservierten Plätzen zugewiesen — eine neue Kachel kann einer
      // bestehenden ihren Platz damit nie mehr wegnehmen.
      const GAP = HOST_ZONE_TILE_GAP;
      const reserved: { x: number; y: number; width: number; height: number }[] = [];
      // „Geplant“-Block steht oben direkt unter dem Zonenkopf: Kacheln beginnen darunter.
      const ghostInset = this.#zoneTopInset(zone.id);
      if (ghostInset > 0) reserved.push({ x: x, y: 0, width: laneWidth, height: HOST_ZONE_HEADER_HEIGHT + ghostInset });
      const blocks = (r: (typeof reserved)[number], cx: number, cy: number, height: number) =>
        cx < r.x + r.width && cx + NODE_WIDTH > r.x && cy < r.y + r.height + GAP && cy + height + GAP > r.y;
      const overlapsReserved = (at: Point, height: number) => reserved.some((r) => blocks(r, at.x, at.y, height));

      const finalPos = new Map<string, Point>();
      // Workflow-Kacheln haben ihren festen Platz im Unterbereich „Workflows“ (ohne gemerkte Position): Geplant-Block, dann
      // Überschrift, dann eine Kachel je Zeile. Die Node-Kacheln beginnen darunter (Reservierung über `ghostInset`).
      const bandTop = HOST_ZONE_HEADER_HEIGHT + this.#ghostBlockInset(zone.id) + WORKFLOW_BAND_CAPTION;
      const bandWorkflows = this.#workflowsForZone(zone.id);
      const band = workflowBand(bandWorkflows, laneWidth);
      const bandX = x + Math.max(WORKFLOW_BAND_PAD, Math.floor((laneWidth - band.width) / 2));
      bandWorkflows.forEach((wf, i) => {
        finalPos.set(workflowTileId(wf.id), { x: bandX + band.offsets[i].x, y: bandTop + band.offsets[i].y });
      });
      // Kacheln stehen mittig in der Lane (wie die Workflow-Kacheln), nicht bündig auf dem Zonenrand; gemerkte Positionen
      // von früher, die am Rand klebten, rücken hierher.
      const tileX = x + Math.max(WORKFLOW_BAND_PAD, Math.floor((laneWidth - NODE_WIDTH) / 2));
      const rememberedCandidates = zoneEntries
        .filter((entry) => workflowIdFromTileId(entry.id) === null)
        .map((entry) => ({ entry, remembered: this.#hostViewPositions[entry.id] }))
        .filter(({ remembered }) => !!remembered && remembered.x >= x - 1 && remembered.x < x + laneWidth)
        // Kacheln nicht gestarteter Workflows zuerst: sie bleiben, wo sie sind (Übersicht); wächst oder erscheint eine Node-Kachel
        // darüber, weicht diese aus, nicht die Workflow-Kachel (sonst rutschen sie bei jedem Start weiter nach unten).
        .sort((a, b) => Number(workflowIdFromTileId(b.entry.id) !== null) - Number(workflowIdFromTileId(a.entry.id) !== null) || a.remembered!.y - b.remembered!.y || a.entry.id.localeCompare(b.entry.id));
      for (const { entry, remembered } of rememberedCandidates) {
        if (overlapsReserved(remembered!, entry.height)) continue;
        const keep = remembered!.x - x < 12 ? { x: tileX, y: remembered!.y } : remembered!;
        finalPos.set(entry.id, keep);
        reserved.push({ x: keep.x, y: keep.y, width: NODE_WIDTH, height: entry.height });
      }

      // Freie Kacheln (kein oder ein in dieser Lane kollidierendes
      // Erinnern) ebenfalls stabil nach ID sortiert — sonst könnten sich
      // zwei gleichzeitig neu erschienene Kacheln je nach Registry-
      // Reihenfolge noch untereinander die Stapelposition streitig
      // machen (geringeres Problem als oben, aber derselbe Grund).
      const freeEntries = zoneEntries
        .filter((e) => !finalPos.has(e.id))
        .sort((a, b) =>
          (this.#zoneMode === "domain" ? this.#hostLabelForTileId(a.id).localeCompare(this.#hostLabelForTileId(b.id)) : 0) ||
          a.id.localeCompare(b.id)
        );
      let y = HOST_ZONE_HEADER_HEIGHT + HOST_ZONE_MARGIN;
      for (const entry of freeEntries) {
        let candidateY = y;
        let blocked = true;
        while (blocked) {
          blocked = false;
          for (const r of reserved) {
            if (blocks(r, tileX, candidateY, entry.height)) {
              candidateY = r.y + r.height + GAP;
              blocked = true;
            }
          }
        }
        finalPos.set(entry.id, { x: tileX, y: candidateY });
        reserved.push({ x: tileX, y: candidateY, width: NODE_WIDTH, height: entry.height });
        y = candidateY + entry.height + GAP;
      }

      for (const entry of zoneEntries) {
        const pos = finalPos.get(entry.id)!;
        if (!this.#positions[entry.id] || this.#positions[entry.id].x !== pos.x || this.#positions[entry.id].y !== pos.y) {
          this.#positions[entry.id] = pos;
          changed = true;
        }
        this.#hostViewPositions[entry.id] = pos;
      }
    }
    return changed;
  }

  // Auto-Default (§13.5 Frage 2, Nutzerentscheidung 2026-08-10: "ja,
  // automatisch ab 2 Hosts"): greift nur, solange der Nutzer die
  // Host-Ansicht in dieser Sitzung noch nicht selbst umgeschaltet hat
  // (#hostViewUserSet) — danach hat die bewusste Wahl Vorrang, auch
  // wenn sich die Host-Zahl danach nochmal ändert. Von #renderPalette()
  // nach jedem Host-Abruf aufgerufen (dort wird #paletteHosts befüllt).
  #updateHostViewAutoDefault() {
    if (this.#zoneRestorePending) {
      this.#zoneRestorePending = false;
      this.#toggleHostView(true, false);
      this.#ensureZonesVisible();
    }
    if (this.#hostViewUserSet) return;
    const shouldEnable = this.#paletteHosts.length > 1;
    if (shouldEnable !== this.#hostViewEnabled) this.#toggleHostView(shouldEnable, false);
    this.#ensureZonesVisible();
  }

  // Kapitel 13 Teil 2 (§13.4: "Zone einklappbar, analog B5-Gruppe") —
  // reiner Sichtbarkeits-Toggle, s. #collapsedZoneIds-Doku.
  #toggleZoneCollapsed(zoneId: string) {
    if (this.#collapsedZoneIds.has(zoneId)) {
      this.#collapsedZoneIds.delete(zoneId);
    } else {
      this.#collapsedZoneIds.add(zoneId);
    }
    this.#render();
  }

  // Kap. 103: Umschalter Host-/Domain-Ansicht. Ein Klick auf die gerade aktive Ansicht schaltet die Zonen aus, ein Klick auf
  // die andere wechselt direkt (ohne Umweg über „aus“).
  #chooseZoneView(mode: "host" | "domain") {
    this.#hostViewUserSet = true;
    this.#zoneRestorePending = false;
    if (this.#hostViewEnabled && this.#zoneMode === mode) {
      this.#toggleHostView(false);
      return;
    }
    this.#setZoneMode(mode);
    if (!this.#hostViewEnabled) this.#toggleHostView(true);
    // Der gespeicherte Ausschnitt gehört zur vorigen Ansicht (anderes Layout, anderer Maßstab): auf die neue einpassen.
    this.#fitAllToViewport();
  }

  // Beim ersten Anzeigen der Zonen nach dem Laden gehört der gespeicherte Ausschnitt oft zu einer anderen Ansicht (z. B. der
  // verkleinerten freien Ansicht) und schiebt die Zonen zur Seite oder aus dem Bild: einmal einpassen, wenn sie nicht
  // vollständig und halbwegs mittig sichtbar sind. Danach bleibt der Ausschnitt dem Nutzer überlassen.
  #zonesEnsured = false;
  #ensureZonesVisible() {
    if (this.#zonesEnsured || !this.#hostViewEnabled || this.#scope !== null || this.#workflowEditId) return;
    const tiles = this.#rootZoneTiles();
    const zones = this.#hostZones(tiles);
    const last = zones[zones.length - 1];
    const offsets = this.#laneOffsets(tiles);
    const rect = this.#svg.getBoundingClientRect();
    if (!last || rect.width <= 0) return;
    this.#zonesEnsured = true;
    const minX = HOST_ZONE_MARGIN;
    const maxX = offsets.get(last.id)! + this.#laneWidth(last.id);
    const sx1 = this.#viewport.x + minX * this.#viewport.scale;
    const sx2 = this.#viewport.x + maxX * this.#viewport.scale;
    const off = sx1 < 0 || sx2 > rect.width || sx1 > rect.width * 0.2;
    if (off || this.#viewport.scale < 0.15 || this.#viewport.scale > 1.01) this.#fitAllToViewport();
  }

  // Tauscht die gemerkten Lane-Positionen der beiden Ansichten (Lanes sind je Ansicht andere) und ordnet neu ein.
  #setZoneMode(mode: "host" | "domain") {
    if (mode === this.#zoneMode) return;
    if (this.#hostViewEnabled) {
      for (const id of [...this.#rootZoneTileIdsFlat(), ...this.#allWorkflowTileIds()]) {
        if (this.#positions[id]) this.#hostViewPositions[id] = this.#positions[id];
      }
    }
    const active = this.#hostViewPositions;
    this.#hostViewPositions = this.#inactiveLanePositions;
    this.#inactiveLanePositions = active;
    this.#zoneMode = mode;
    this.#collapsedZoneIds.clear(); // Zonen-IDs gelten nur innerhalb einer Ansicht
    if (this.#hostViewEnabled) {
      for (const id of [...this.#rootZoneTileIdsFlat(), ...this.#allWorkflowTileIds()]) delete this.#positions[id];
      this.#arrangeIntoLanes(this.#rootZoneTiles());
      this.#render();
      this.#saveLayout();
    }
  }

  #toggleHostView(enabled: boolean, userInitiated = true) {
    if (userInitiated) this.#hostViewUserSet = true;
    if (enabled === this.#hostViewEnabled) return;
    if (enabled) this.#enableHostView();
    else this.#disableHostView();
  }

  // s. #hostViewEnabled-Doku: #positions hält für die Root-Node-Kacheln
  // ab hier die Lane-Anordnung statt des freien Layouts — #freeRoot
  // Positions sichert das freie Layout für #disableHostView().
  #enableHostView() {
    // Kapitel 13 Teil 4: Workflow-Kacheln-IDs gehören hier mit dazu (s.
    // #arrangeIntoLanes-Doku) — sonst überlebt ihre freie Vor-Host-Ansicht-
    // Position #disableHostView() nicht (würde sonst stumm gelöscht statt
    // wiederhergestellt).
    const rootIds = [...this.#rootZoneTileIdsFlat(), ...this.#allWorkflowTileIds()];
    this.#freeRootPositions = {};
    for (const id of rootIds) {
      if (this.#positions[id]) this.#freeRootPositions[id] = this.#positions[id];
    }
    this.#hostViewEnabled = true;
    this.#arrangeIntoLanes(this.#rootZoneTiles());
    this.#render();
    this.#saveLayout();
  }

  #disableHostView() {
    const rootIds = [...this.#rootZoneTileIdsFlat(), ...this.#allWorkflowTileIds()];
    for (const id of rootIds) {
      if (this.#positions[id]) this.#hostViewPositions[id] = this.#positions[id];
    }
    this.#hostViewEnabled = false;
    for (const id of rootIds) {
      if (this.#freeRootPositions[id]) this.#positions[id] = this.#freeRootPositions[id];
      else delete this.#positions[id];
    }
    this.#assignMissingPositions(false);
    this.#render();
    this.#saveLayout();
  }

  #allPortRefs(): PortRef[] {
    const refs: PortRef[] = [];
    for (const node of this.#graph.nodes) {
      for (const p of node.inputs) {
        refs.push({ nodeId: node.id, portId: p.id, side: "input", label: p.label, format: p.format });
      }
      for (const p of node.outputs) {
        refs.push({ nodeId: node.id, portId: p.id, side: "output", label: p.label, format: p.format });
      }
    }
    return refs;
  }

  // S6: von ui/shell/app-shell.ts aufgerufen, wenn die Workflow-Auswahl
  // in der App-Bar wechselt (auch beim (Wieder-)Mounten des Flow-Editor-
  // Tabs, damit eine zuvor getroffene Auswahl erhalten bleibt — die
  // App-Bar hält den Filter, nicht die Kachel selbst, die bei jedem
  // Tab-Wechsel neu erzeugt wird).
  setToolbarExtra(el: HTMLElement) {
    this.#toolbarExtra = el;
    if (this.#breadcrumbBar) this.#renderBreadcrumbInner();
  }

  setWorkflowFilter(workflowId: string | null) {
    if (workflowId !== null) this.#leaveFolder(false);
    this.#workflowFilter = workflowId;
    this.#render();
  }

  // Von außen aufgerufen (ui/shell/app-shell.ts, nach Tab-Wechsel aus
  // der Workflows-Ansicht heraus) — s. #workflowEditId-Doku oben. Ein
  // laufender Workflow lässt sich nicht bearbeiten (Backend lehnt
  // Update() dafür ab, s. dort) — hier schon vorab abgefangen, damit
  // der Nutzer nicht erst nach einem fehlgeschlagenen Schreibversuch
  // erfährt, dass der Workflow läuft.
  // Async statt eines synchronen Lookups gegen #workflows: wird von
  // app-shell.ts direkt nach dem Tab-Wechsel auf "flow" aufgerufen
  // (s. #switchTab), also potenziell BEVOR die frisch gemountete Kachel
  // ihre eigene #init()-Ladephase abgeschlossen hat. #queueFetchAndRender
  // reiht sich hinter einen bereits laufenden Fetch ein (eigene
  // Promise-Kette, s. dortige Doku) statt einen zweiten parallel
  // loszuschicken — dieser Await liefert deshalb garantiert frische Daten,
  // ganz gleich ob #workflows schon gefüllt war oder nicht.
  async enterWorkflowEditScope(workflowId: string) {
    if (this.#workflowEditId === workflowId) return; // bereits offen
    if (this.#workflowEditId !== null && !(await this.#confirmDiscardDraft())) return;
    if (this.#openFolder !== null) {
      this.#folderToReopen = this.#openFolder;
      this.#leaveFolder(false);
    }
    await this.#queueFetchAndRender();
    const wf = this.#workflows.find((w) => w.id === workflowId);
    if (!wf) {
      this.#showToast(tt("flow.ef06dd"));
      return;
    }
    // Kapitel 12 Teil 1/orchestrator workflows.Service.Update(): erlaubt
    // "stopped"/"paused"/"started" (2026-07-26 erweitert, s. dortige
    // Doku) — die übrigen Status sind transiente Zwischenzustände, in
    // denen weder eine Vorlagen- noch eine Live-Ansicht sinnvoll wäre.
    const editable = wf.status === "stopped" || wf.status === "paused" || wf.status === "started";
    if (!editable) {
      this.#showToast(tt("flow.ea2b0e", { p0: wf.name, p1: wf.status }));
      return;
    }
    this.#rememberLevel();
    this.#levelReady = null;
    this.#viewportBeforeEdit ??= { ...this.#viewport };
    this.#workflowEditId = workflowId;
    this.#resetWorkflowGroups();
    this.#connectFromRole = null;
    this.#selectedIds = new Set();
    // Nutzerfund 2026-09-07: "neuer Node landet unzugeordnet im Root",
    // solange der bearbeitete Workflow gestoppt/pausiert ist — anders als
    // beim laufenden Workflow (s. #renderRunningWorkflowScope) parkte
    // #renderWorkflowEditScope() neu gestartete Nodes bisher gar nicht,
    // weil #workflowScopeExtraNodeIds/#workflowScopePendingInstanceIds nur
    // im Live-Zweig zurückgesetzt wurden — jede Sitzung startet jetzt in
    // BEIDEN Fällen mit einer leeren Extra-Node-Menge.
    this.#workflowScopeExtraNodeIds = new Set();
    this.#workflowScopePendingInstanceIds = new Set();
    this.#workflowScopePendingInfo = new Map();
    this.#workflowScopeReservedRoles = new Set();
    this.#workflowEditDraft = this.#isIdleWorkflow(wf) ? structuredClone(wf.definition) : null;
    this.#assignMissingPositions();
    this.#render();
    this.#openLevel();
  }

  async #exitWorkflowEditScope() {
    if (!(await this.#confirmDiscardDraft())) return;
    this.#rememberLevel();
    this.#levelReady = null;
    this.#workflowEditId = null;
    this.#workflowEditDraft = null;
    this.#workflowScopeExtraNodeIds = new Set();
    this.#workflowScopePendingInstanceIds = new Set();
    this.#workflowScopePendingInfo = new Map();
    this.#workflowScopeReservedRoles = new Set();
    this.#connectFromRole = null;
    this.#resetWorkflowGroups();
    this.#selectedIds = new Set();
    const reopen = this.#folderToReopen;
    this.#folderToReopen = null;
    this.#restoreViewportAfterEdit();
    if (reopen !== null && this.#workflows.some((wf) => this.#groupOf(wf) === reopen)) this.#enterFolder(reopen);
  }

  // Zurück auf den Ausschnitt vor dem Bearbeiten; liegt dort keine Kachel (mehr) im Bild, wird eingepasst.
  #restoreViewportAfterEdit() {
    if (this.#viewportBeforeEdit) this.#viewport = this.#viewportBeforeEdit;
    this.#viewportBeforeEdit = null;
    this.#applyViewportTransform();
    this.#render();
    const frame = this.#svg.getBoundingClientRect();
    const visible = [...this.#viewportGroup.querySelectorAll('[data-role="workflow-tile"], [data-role="folder-tile"], [data-role="node"], [data-role="group-tile"]')]
      .some((el) => {
        const r = el.getBoundingClientRect();
        return r.right > frame.left && r.left < frame.right && r.bottom > frame.top && r.top < frame.bottom;
      });
    if (visible) this.#saveLayout();
    else this.#fitAllToViewport();
  }

  // Reiner JSON-Vergleich Entwurf vs. zuletzt vom Server geladener
  // Stand — beide entstehen aus derselben Struktur (Klon bei
  // enterWorkflowEditScope), Feldreihenfolge bleibt beim Mutieren über
  // Object-Spread stabil genug für diesen Zweck. Ein falsches "dirty"
  // bei zufälliger Schlüsselreihenfolge wäre nur eine unnötige
  // Rückfrage, kein Datenverlust — anders herum (fälschlich "clean")
  // wäre ein stilles Verwerfen echter Änderungen, deshalb im Zweifel
  // eher zu oft nachfragen als zu selten.
  //
  // Für einen LAUFENDEN Workflow gibt es keinen Entwurf (Positions-/
  // Verbindungsänderungen wirken dort sofort, wie überall sonst) —
  // "dirty" bedeutet hier: seit dem Betreten wurden neue Nodes
  // hinzugefügt, die noch nicht per "Im Workflow speichern" in der
  // Definition verankert sind.
  #isDraftDirty(): boolean {
    if (this.#workflowScopeExtraNodeIds.size > 0) return true;
    const wf = this.#workflows.find((w) => w.id === this.#workflowEditId);
    if (wf && !this.#workflowEditDraft && !this.#isIdleWorkflow(wf)) {
      // Laufender Workflow: auch eine neue/entfernte Verbindung ist
      // ungespeichert (Nutzerfund 2026-10-14: Button blieb deaktiviert,
      // die Verkabelung kam nach jedem Neustart in alter Form zurück).
      const roleNameByNodeId = new Map<string, string>();
      for (const [roleName, rt] of Object.entries(wf.runtime ?? {})) {
        if (rt.nodeId) roleNameByNodeId.set(rt.nodeId, roleName);
      }
      if (roleNameByNodeId.size === 0) return false;
      // Eine Rolle, deren Node nicht mehr läuft (im laufenden Workflow gestoppt), ist ebenfalls eine Änderung: Speichern
      // nimmt sie aus der Definition.
      for (const nodeId of roleNameByNodeId.keys()) if (!this.#graph.nodes.some((n) => n.id === nodeId)) return true;
      const key = (c: { fromRole: string; fromSender?: string; toRole: string; toReceiver?: string }) =>
        [c.fromRole, c.fromSender ?? "", c.toRole, c.toReceiver ?? ""].join("\u0000");
      if (this.#liveGroups && JSON.stringify(this.#liveGroups) !== JSON.stringify(wf.definition?.groups ?? [])) return true;
      const live = new Set(this.#liveConnections(roleNameByNodeId).map(key));
      const saved = new Set((wf.definition?.connections ?? []).map(key));
      if (live.size !== saved.size) return true;
      for (const k of live) if (!saved.has(k)) return true;
      return false;
    }
    if (!wf || !this.#workflowEditDraft) return false;
    return JSON.stringify(this.#workflowEditDraft) !== JSON.stringify(wf.definition);
  }

  // Nutzerwunsch (2026-07-26): kein stilles Verwerfen ungespeicherter
  // Änderungen beim Verlassen des Bearbeiten-Modus — nur nachfragen,
  // wenn der Entwurf tatsächlich vom gespeicherten Stand abweicht.
  async #confirmDiscardDraft(): Promise<boolean> {
    if (!this.#isDraftDirty()) return true;
    return await confirmDialog(tt("flow.a7431c"), { confirmLabel: tt("kit.ok") });
  }

  // Löst #workflowScopePendingInstanceIds gegen den aktuellen
  // #graph.nodes-Stand auf (s. #startInstance/#workflowScopeExtraNodeIds-
  // Doku) — am Anfang jedes #renderRunningWorkflowScope()-Laufs, da
  // dieser nach jedem SSE-getriebenen Refetch neu läuft.
  #reconcileWorkflowScopePendingInstances() {
    if (this.#workflowScopePendingInstanceIds.size === 0) return;
    for (const node of this.#graph.nodes) {
      if (node.instanceId && this.#workflowScopePendingInstanceIds.has(node.instanceId)) {
        this.#workflowScopePendingInstanceIds.delete(node.instanceId);
        this.#workflowScopeExtraNodeIds.add(node.id);
        const info = this.#workflowScopePendingInfo.get(node.instanceId);
        this.#workflowScopePendingInfo.delete(node.instanceId);
        if (info) void this.#adoptStartedInstance(node.id, node.instanceId, info);
      }
    }
  }

  // Nutzerwunsch 2026-11-19: ein im geöffneten, LAUFENDEN Workflow neu gestarteter Microservice gehört zu diesem Workflow
  // und nicht in „Unzugeordnet“. Er wird als Laufzeit-Rolle angemeldet (stoppt mit dem Workflow); dauerhaft wird er erst
  // durch „Im Workflow speichern“ (#saveRunningWorkflowFromLiveTopology übernimmt die Rolle samt Namen in die Definition).
  async #adoptStartedInstance(nodeId: string, instanceId: string, info: { type: string; hostId?: string }) {
    const wfId = this.#workflowEditId;
    const wf = wfId ? this.#workflows.find((w) => w.id === wfId) : undefined;
    if (!wfId || !wf || wf.status !== "started") return;
    const used = new Set<string>([
      ...(wf.definition?.roles ?? []).map((r) => r.name),
      ...Object.keys(wf.runtime ?? {}),
      ...this.#workflowScopeReservedRoles,
    ]);
    const role = uniqueRoleName(info.type, used);
    this.#workflowScopeReservedRoles.add(role);
    try {
      const res = await apiFetch(`/api/v1/workflows/${encodeURIComponent(wfId)}/runtime-roles`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ role, instanceId, nodeId, hostId: info.hostId ?? "" }),
      });
      if (!res.ok) this.#showToast(tt("flow.adoptFailed", { p0: info.type, p1: (await res.text()).trim() || res.status }));
    } catch (err) {
      this.#showToast(tt("flow.adoptFailed", { p0: info.type, p1: String(err) }));
    }
  }

  // Nutzerwunsch (2026-07-26, zweite Präzisierung): "wenn der Workflow
  // gestartet ist... doppelklicke... darin bin und Änderungen vornehme
  // (Position, neues Node)... muss ich das im Workflow speichern
  // können." Zeigt die ECHTEN Runtime-Nodes dieses Workflows (+ diese
  // Sitzung neu hinzugekommene, s. #workflowScopeExtraNodeIds) über die
  // GANZ NORMALE Kachel-/Kanten-Pipeline (#renderTile/#renderEdge) —
  // echte Ports, Ziehen, Verbinden per Port-Ziehen, Parameter-Panel,
  // nichts davon ist neu, nur die Knotenmenge ist gefiltert (exakt das
  // Muster von #buildTilesForWorkflowFilter, dessen #portLocation-
  // Aufbau #renderEdge() implizit auf sichtbare Kanten begrenzt, s.
  // dort). Positions-/Verbindungsänderungen wirken sofort wie überall
  // im Editor; "Im Workflow speichern"
  // (#saveRunningWorkflowFromLiveTopology) erfasst diesen Stand
  // zusätzlich als neue Definition fürs nächste Mal.
  #renderRunningWorkflowScope() {
    const workflowId = this.#workflowEditId;
    const wf = this.#workflows.find((w) => w.id === workflowId);
    if (!wf) {
      this.#workflowEditId = null;
      this.#restoreViewportAfterEdit();
      return;
    }
    this.#reconcileWorkflowScopePendingInstances();

    const memberIds = new Set(
      Object.values(wf.runtime ?? {})
        .map((rt) => rt.nodeId)
        .filter((id): id is string => !!id),
    );
    for (const id of this.#workflowScopeExtraNodeIds) memberIds.add(id);

    // K7 Teil 4: nodeId -> Rollenname (Runtime), Rollenname -> ob sie eine
    // Standby-Rolle ist (Definition) — zwei kleine lokale Lookups statt
    // einer dauerhaften Struktur, nur für diesen Render-Durchlauf gebraucht.
    const roleNameByNodeId = new Map<string, string>();
    for (const [roleName, rt] of Object.entries(wf.runtime ?? {})) {
      if (rt.nodeId) roleNameByNodeId.set(rt.nodeId, roleName);
    }
    const standbyRoleNames = new Set(
      wf.definition.roles.filter((r) => !!r.standbyFor).map((r) => r.name),
    );

    // Nur die Ebene der geöffneten Gruppe: Rollen-Nodes dort, neue Nodes dort, wo sie erschienen, je Untergruppe eine Kachel.
    const tree = this.#workflowGroupTree();
    const level = topLevelItems(tree, this.#wfScope, [...roleNameByNodeId.values()]);
    const levelRoles = new Set(level.nodeIds);
    const shown = (nodeId: string) => {
      const role = roleNameByNodeId.get(nodeId);
      return role ? levelRoles.has(role) : (this.#extraNodeScope.get(nodeId) ?? null) === this.#wfScope;
    };
    for (const id of this.#workflowScopeExtraNodeIds) if (!this.#extraNodeScope.has(id)) this.#extraNodeScope.set(id, this.#wfScope);

    const tiles: TileSpec[] = this.#graph.nodes
      .filter((n) => memberIds.has(n.id) && shown(n.id))
      .map((n) => ({
        id: n.id,
        label: n.label,
        inputs: n.inputs,
        outputs: n.outputs,
        kind: "node" as const,
        health: n.health,
        instanceId: n.instanceId,
        isStandby: standbyRoleNames.has(roleNameByNodeId.get(n.id) ?? ""),
      }));
    if (level.groupIds.length > 0) {
      // Ports der Gruppen-Kacheln: dieselbe Durchreichung wie bei Root-Gruppen, mit den Rollennamen als Mitgliedern.
      const ports = this.#allPortRefs().flatMap((p) => {
        const role = roleNameByNodeId.get(p.nodeId);
        return role ? [{ ...p, nodeId: role }] : [];
      });
      for (const groupId of level.groupIds) {
        const { inputs, outputs } = promotedPorts(tree, groupId, ports, this.#graph.edges);
        tiles.push({
          id: workflowGroupTileId(wf.id, groupId),
          label: tree.groups[groupId].label,
          inputs: inputs.map((p) => ({ id: p.portId, label: p.label, format: p.format })),
          outputs: outputs.map((p) => ({ id: p.portId, label: p.label, format: p.format })),
          kind: "group",
          health: "",
        });
      }
    }

    this.#portLocation.clear();
    this.#tileHeightById.clear();
    for (const tile of tiles) {
      const hasPreview = !!this.#hasPreviewById.get(tile.id);
      this.#tileHeightById.set(tile.id, nodeHeight(tile.inputs.length, tile.outputs.length, hasPreview));
      tile.inputs.forEach((p, i) =>
        this.#portLocation.set(p.id, { tileId: tile.id, side: "input", index: i, count: tile.inputs.length })
      );
      tile.outputs.forEach((p, i) =>
        this.#portLocation.set(p.id, { tileId: tile.id, side: "output", index: i, count: tile.outputs.length })
      );
    }

    // Live-Fund 2026-09-11 (Nutzerreport: "im Workflow doppelclickt...
    // siehst du darin die Nodes überlappt"): ein Rollen-Node bekommt bei
    // JEDEM Workflow-Start eine neue Instanz-/Node-ID (kein stabiler
    // Bezug über Neustarts hinweg) und ist über die normale
    // #assignMissingPositions() nie erreichbar — die schließt Workflow-
    // Mitgliedsknoten am Root bewusst aus (kollabierte EINE Kachel dort,
    // s. dortige Doku). Ohne einen eigenen Aufruf hier blieb jeder
    // frisch gestartete Rollen-Node komplett ohne gespeicherte Position
    // und landete bei #renderTile()s `{x:0,y:0}`-Fallback exakt
    // übereinander mit allen anderen. #tileHeightById ist an dieser
    // Stelle bereits mit den echten Port-Höhen dieser Runde befüllt (s.
    // Schleife oben), findFreePosition() bekommt also reale statt
    // geratener Kachelgrößen.
    if (this.#assignMissingPositionsForIds(tiles.map((t) => t.id))) this.#saveLayout();

    for (const tile of tiles) {
      this.#viewportGroup.appendChild(this.#renderTile(tile));
    }
    for (const edge of this.#graph.edges) {
      const edgeEl = this.#renderEdge(edge);
      if (edgeEl) this.#viewportGroup.insertBefore(edgeEl, this.#viewportGroup.firstChild);
    }
  }

  // Bug 2: Bearbeiten-Modus-Renderpfad — eine Kachel pro Rolle
  // (editierbar, s. #renderEditableRoleTile), eine klickbare gestrichelte
  // Linie pro Verbindung (Klick = trennen). Liest ausschließlich aus dem
  // lokalen Entwurf (#workflowEditDraft), NICHT aus wf.definition — erst
  // #saveWorkflowEditDraft() schreibt zurück. Nutzt dieselben
  // synthetischen Positionen wie die Pause-Platzhalter
  // (pausedPlaceholderId), damit ein Wechsel pausiert-Ansicht ↔
  // Bearbeiten-Modus das Layout nicht springen lässt.
  #renderWorkflowEditScope() {
    const wf = this.#workflows.find((w) => w.id === this.#workflowEditId);
    const draft = this.#workflowEditDraft;
    if (!wf || !draft) {
      this.#workflowEditId = null;
      this.#workflowEditDraft = null;
      this.#restoreViewportAfterEdit();
      return;
    }
    // s. #startInstance/#workflowScopeExtraNodeIds-Doku ("Bug 2" oben,
    // Nutzerfund 2026-09-07): löst #workflowScopePendingInstanceIds gegen
    // #graph.nodes auf, genau wie #reconcileWorkflowScopePendingInstances
    // es für den Live-Zweig bereits am Anfang jedes
    // #renderRunningWorkflowScope()-Laufs tut.
    this.#reconcileWorkflowScopePendingInstances();
    // Gegenstück zu #renderRunningWorkflowScope()s eigenem Clear (dortige
    // Doku) — nötig, seit hier unten auch echte Node-Kacheln (Extra-Nodes)
    // #portLocation/#tileHeightById befüllen, sonst blieben Einträge einer
    // inzwischen gestoppten Extra-Instanz stehen.
    this.#portLocation.clear();
    this.#tileHeightById.clear();

    const height = MIN_BODY_HEIGHT + HEADER_HEIGHT;
    const tree = this.#workflowGroupTree();
    const level = topLevelItems(tree, this.#wfScope, draft.roles.map((r) => r.name));
    const groupTiles = level.groupIds.map((gid) => workflowGroupTileId(wf.id, gid));
    if (this.#assignMissingPositionsForIds(groupTiles)) this.#saveLayout();
    // Kachel, für die eine Rolle in dieser Ebene steht (null = außerhalb der geöffneten Gruppe).
    const tileOf = (role: string): string | null => {
      const t = tileForRole(tree, this.#wfScope, role);
      return t === null ? null : t === "" ? pausedPlaceholderId(wf.id, role) : workflowGroupTileId(wf.id, t);
    };
    for (const conn of draft.connections) {
      const fromTile = tileOf(conn.fromRole);
      const toTile = tileOf(conn.toRole);
      if (!fromTile || !toTile || fromTile === toTile) continue;
      const fromPos = this.#positions[fromTile];
      const toPos = this.#positions[toTile];
      if (!fromPos || !toPos) continue;

      const line = document.createElementNS(SVG_NS, "line");
      line.setAttribute("data-role", "workflow-edit-connection");
      line.setAttribute("data-from-role", conn.fromRole);
      line.setAttribute("data-to-role", conn.toRole);
      line.setAttribute("x1", String(fromPos.x + NODE_WIDTH / 2));
      line.setAttribute("y1", String(fromPos.y + height / 2));
      line.setAttribute("x2", String(toPos.x + NODE_WIDTH / 2));
      line.setAttribute("y2", String(toPos.y + height / 2));
      line.setAttribute("stroke", "#5b9bd5");
      line.setAttribute("stroke-width", "3");
      line.setAttribute("stroke-dasharray", "4 4");
      line.style.cursor = "pointer";
      line.addEventListener("pointerdown", (ev) => ev.stopPropagation());
      line.addEventListener("click", (ev) => {
        ev.stopPropagation();
        this.#removeWorkflowConnection(conn.fromRole, conn.toRole);
      });
      const title = document.createElementNS(SVG_NS, "title");
      title.textContent = tt("flow.3a12ad");
      line.appendChild(title);
      this.#viewportGroup.appendChild(line);
    }

    const levelRoles = new Set(level.nodeIds);
    for (const role of draft.roles) {
      if (levelRoles.has(role.name)) this.#viewportGroup.appendChild(this.#renderEditableRoleTile(wf.id, role));
    }
    for (const gid of level.groupIds) {
      const id = workflowGroupTileId(wf.id, gid);
      this.#tileHeightById.set(id, nodeHeight(0, 0));
      const g = this.#renderTile({ id, label: tree.groups[gid].label, inputs: [], outputs: [], kind: "group", health: "" });
      const count = document.createElementNS(SVG_NS, "text");
      count.setAttribute("x", "8");
      count.setAttribute("y", String(HEADER_HEIGHT + 16));
      count.setAttribute("fill", "var(--omp-text-dim)");
      count.setAttribute("font-size", "11");
      count.setAttribute("pointer-events", "none");
      count.textContent = tt("wfgroup.roles", { p0: flattenMembers(tree, gid).length });
      g.appendChild(count);
      this.#viewportGroup.appendChild(g);
    }

    // Nutzerfund 2026-09-07 ("neuer Node im geöffneten Workflow landet
    // unzugeordnet im Root"): während dieser Bearbeiten-Sitzung gestartete
    // Nodes werden hier als ganz normale, echte Kacheln neben den
    // synthetischen Rollen-Platzhaltern geparkt (analog zum Live-Zweig,
    // #renderRunningWorkflowScope) — bewusst KEINE automatische Rollen-
    // Bindung, die Zuordnung zu einer Rolle bleibt eine explizite
    // Nutzeraktion. Position kommt aus dem normalen `this.#positions`-
    // Eintrag des Nodes (als am Root noch unzugeordneter Node bereits von
    // #assignMissingPositions vergeben, s. dortige `workflowMemberIds`-
    // Ausnahme), nicht aus den synthetischen Platzhalter-Positionen oben.
    for (const nodeId of this.#workflowScopeExtraNodeIds) {
      const node = this.#graph.nodes.find((n) => n.id === nodeId);
      if (!node) continue;
      if (!this.#extraNodeScope.has(nodeId)) this.#extraNodeScope.set(nodeId, this.#wfScope);
      if (this.#extraNodeScope.get(nodeId) !== this.#wfScope) continue;
      const tile: TileSpec = {
        id: node.id,
        label: node.label,
        inputs: node.inputs,
        outputs: node.outputs,
        kind: "node",
        health: node.health,
        instanceId: node.instanceId,
      };
      const hasPreview = !!this.#hasPreviewById.get(tile.id);
      this.#tileHeightById.set(tile.id, nodeHeight(tile.inputs.length, tile.outputs.length, hasPreview));
      tile.inputs.forEach((p, i) =>
        this.#portLocation.set(p.id, { tileId: tile.id, side: "input", index: i, count: tile.inputs.length })
      );
      tile.outputs.forEach((p, i) =>
        this.#portLocation.set(p.id, { tileId: tile.id, side: "output", index: i, count: tile.outputs.length })
      );
      this.#viewportGroup.appendChild(this.#renderTile(tile));
    }
  }

  // Textfeld-Ersatz für die Namens-`<text>` einer Bearbeiten-Modus-
  // Kachel (`#editingWorkflowRoleName`) — gleiches Muster wie
  // `RoleDesigner#renderRoleNameEditor`, eigene Kopie statt geteilter
  // Helfer: unterschiedliche Host-Klassen (`this` ist hier `FlowCanvas`,
  // dort `RoleDesigner`), reine JSON-Logik (`renameRole`) ist bereits
  // geteilt, nur das DOM-Rendering nicht.
  #renderWorkflowRoleNameEditor(oldName: string): SVGForeignObjectElement {
    const editObject = document.createElementNS(SVG_NS, "foreignObject") as SVGForeignObjectElement;
    editObject.setAttribute("x", "6");
    editObject.setAttribute("y", "2");
    editObject.setAttribute("width", String(NODE_WIDTH - 16));
    editObject.setAttribute("height", String(HEADER_HEIGHT - 4));
    editObject.addEventListener("pointerdown", (ev) => ev.stopPropagation());

    const input = document.createElement("input");
    input.type = "text";
    input.value = oldName;
    input.style.cssText =
      "width:100%;height:100%;box-sizing:border-box;font-size:12px;font-family:inherit;" +
      "background:var(--omp-bg);color:var(--omp-text);border:1px solid var(--omp-info);border-radius:0;padding:0 3px;";

    let settled = false;
    const commit = () => {
      if (settled) return;
      settled = true;
      this.#renameWorkflowRole(oldName, input.value);
    };
    const cancel = () => {
      if (settled) return;
      settled = true;
      this.#editingWorkflowRoleName = null;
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
    queueMicrotask(() => {
      input.focus();
      input.select();
    });
    return editObject;
  }

  // Ziehbare Rollen-Kachel im Bearbeiten-Modus (wie eine echte Node-
  // Kachel, s. #onTilePointerDown-Aufruf unten). Ein reiner Klick (keine
  // Bewegung) startet/beendet den Verbindungs-Modus (s.
  // #onWorkflowEditRoleClick) — ohne echte Ports, eine Rollen-Verbindung
  // im Template kennt keine Port-Geometrie, daher Kachel-zu-Kachel statt
  // Port-zu-Port. "×"-Knopf entfernt die Rolle.
  #renderEditableRoleTile(workflowId: string, role: { name: string; nodeType: string }): SVGGElement {
    const id = pausedPlaceholderId(workflowId, role.name);
    const pos = this.#positions[id] ?? { x: 0, y: 0 };
    const height = MIN_BODY_HEIGHT + HEADER_HEIGHT;
    const armed = this.#connectFromRole === role.name;

    const g = document.createElementNS(SVG_NS, "g");
    g.setAttribute("data-role", "workflow-edit-role");
    g.setAttribute("data-role-name", role.name);
    g.setAttribute("transform", `translate(${pos.x},${pos.y})`);

    const body = document.createElementNS(SVG_NS, "rect");
    body.setAttribute("width", String(NODE_WIDTH));
    body.setAttribute("height", String(height));
    body.setAttribute("rx", "0");
    body.setAttribute("fill", armed ? "#2d3a4d" : "#2d2d2d");
    const selected = this.#selectedIds.has(id);
    body.setAttribute("stroke", armed || selected ? "#ffcc00" : "#5b9bd5");
    body.setAttribute("stroke-width", armed || selected ? "3" : "2");
    body.setAttribute("stroke-dasharray", "6 3");
    body.style.cursor = "pointer";
    const bodyTitle = document.createElementNS(SVG_NS, "title");
    bodyTitle.textContent = armed
      ? tt("flow.26927b")
      : tt("flow.26ea5c");
    body.appendChild(bodyTitle);
    g.appendChild(body);

    // Nutzerwunsch (2026-07-26): "wie eine Gruppe bearbeiten" — dieselbe
    // Zieh-Logik wie bei echten Node-/Gruppen-Kacheln (#onTilePointerDown
    // ist ID-agnostisch), damit sich Rollen-Kacheln frei positionieren
    // lassen. Ein reiner Klick ohne Bewegung (#onPointerUp, kind==="node")
    // erkennt anhand von workflowEditRoleName(), dass `id` eine Rollen-
    // Kachel ist, und ruft #onWorkflowEditRoleClick() statt
    // #openParameterPanel() auf.
    g.addEventListener("pointerdown", (ev) => this.#onTilePointerDown(ev, id));

    if (this.#editingWorkflowRoleName === role.name) {
      g.appendChild(this.#renderWorkflowRoleNameEditor(role.name));
    } else {
      const nameText = document.createElementNS(SVG_NS, "text");
      nameText.setAttribute("data-role", "workflow-edit-role-name");
      nameText.setAttribute("x", "8");
      nameText.setAttribute("y", String(HEADER_HEIGHT / 2 + 4));
      nameText.setAttribute("fill", "#f0f0f0");
      nameText.setAttribute("font-size", "12");
      nameText.textContent = role.name;
      nameText.style.cursor = "text";
      // Muss Pointer-Events selbst fangen (dblclick zum Umbenennen) —
      // dafür wie bei `closeBtn` explizit stoppen, sonst startet
      // derselbe Klick zusätzlich #onTilePointerDown/den Verbinden-Klick.
      nameText.addEventListener("pointerdown", (ev) => ev.stopPropagation());
      nameText.addEventListener("dblclick", (ev) => {
        ev.stopPropagation();
        this.#editingWorkflowRoleName = role.name;
        this.#render();
      });
      const nameTitle = document.createElementNS(SVG_NS, "title");
      nameTitle.textContent =
        tt("flow.50a83a");
      nameText.appendChild(nameTitle);
      g.appendChild(nameText);
    }

    const typeText = document.createElementNS(SVG_NS, "text");
    typeText.setAttribute("x", "8");
    typeText.setAttribute("y", String(HEADER_HEIGHT + 16));
    typeText.setAttribute("fill", "#999");
    typeText.setAttribute("font-size", "11");
    typeText.setAttribute("pointer-events", "none");
    typeText.textContent = role.nodeType;
    g.appendChild(typeText);

    const closeBtn = document.createElementNS(SVG_NS, "text");
    closeBtn.setAttribute("x", String(NODE_WIDTH - 8));
    closeBtn.setAttribute("y", String(HEADER_HEIGHT / 2 + 4));
    closeBtn.setAttribute("text-anchor", "end");
    closeBtn.setAttribute("fill", "#e05050");
    closeBtn.setAttribute("font-size", "12");
    closeBtn.style.cursor = "pointer";
    closeBtn.setAttribute("data-role", "remove-workflow-role");
    closeBtn.textContent = "×";
    const closeTitle = document.createElementNS(SVG_NS, "title");
    closeTitle.textContent = tt("flow.fc94ec");
    // Ausgangs-Anker (Kapitel 39.6): Schloss statt „×“, Entfernen wird abgelehnt.
    if (isAnchorRole(role, this.#paletteCatalog ?? [])) {
      closeBtn.textContent = "🔒";
      closeBtn.setAttribute("fill", "#9aa");
      closeTitle.textContent = tt("anchor.tooltip");
    }
    closeBtn.appendChild(closeTitle);
    closeBtn.addEventListener("pointerdown", (ev) => ev.stopPropagation());
    closeBtn.addEventListener("click", (ev) => {
      ev.stopPropagation();
      this.#removeWorkflowRole(role.name);
    });
    g.appendChild(closeBtn);

    return g;
  }

  // Erster Klick auf eine Rolle merkt sie als Verbindungs-Quelle
  // (#connectFromRole, optisch hervorgehoben). Zweiter Klick auf
  // dieselbe Rolle bricht ab, auf eine andere Rolle legt die Verbindung
  // im Entwurf an (rein lokal, kein Netzwerk — s. #mutateWorkflowDraft).
  #onWorkflowEditRoleClick(roleName: string) {
    if (this.#connectFromRole === null) {
      this.#connectFromRole = roleName;
      this.#render();
      return;
    }
    if (this.#connectFromRole === roleName) {
      this.#connectFromRole = null;
      this.#render();
      return;
    }
    const fromRole = this.#connectFromRole;
    this.#connectFromRole = null;
    this.#addWorkflowConnection(fromRole, roleName);
  }

  // Gemeinsamer Mutations-Helfer für alle Bearbeiten-Modus-Aktionen:
  // ändert NUR den lokalen Entwurf (#workflowEditDraft), sendet nichts —
  // erst #saveWorkflowEditDraft() PUTet. `mutate` bekommt eine flache
  // Kopie des aktuellen Entwurfs (Object-Spread) — unbekannte Felder
  // (settings, schedules, title, ...) bleiben dadurch erhalten, ohne
  // dass diese Datei ihre volle Struktur kennen muss (s.
  // WorkflowSummary.definition-Doku). `null` bricht klientenseitig ab
  // (z. B. doppelte Verbindung).
  #mutateWorkflowDraft(mutate: (draft: WorkflowDefinition) => WorkflowDefinition | null) {
    if (!this.#workflowEditDraft) return;
    const next = mutate({ ...this.#workflowEditDraft });
    if (next === null) return;
    this.#workflowEditDraft = next;
    this.#assignMissingPositions();
    this.#render();
  }

  #addWorkflowRole(nodeType: string) {
    if (!this.#workflowEditDraft) return;
    const usedNames = new Set(this.#workflowEditDraft.roles.map((r) => r.name));
    const roleName = uniqueRoleName(nodeType, usedNames);
    this.#mutateWorkflowDraft((draft) => ({
      ...draft,
      roles: [...draft.roles, { name: roleName, nodeType }],
    }));
  }

  #removeWorkflowRole(roleName: string) {
    if (!this.#workflowEditDraft) return;
    const target = this.#workflowEditDraft.roles.find((r) => r.name === roleName);
    if (target && isAnchorRole(target, this.#paletteCatalog ?? [])) {
      this.#showToast(tt("anchor.noRemove"));
      return;
    }
    if (this.#workflowEditDraft.roles.length <= 1) {
      this.#showToast(tt("flow.19bea4"));
      return;
    }
    if (this.#connectFromRole === roleName) this.#connectFromRole = null;
    this.#mutateWorkflowDraft((draft) => ({
      ...draft,
      roles: draft.roles.filter((r) => r.name !== roleName),
      connections: draft.connections.filter((c) => c.fromRole !== roleName && c.toRole !== roleName),
      interface: renameRoleIn(draft.interface as WorkflowInterface | undefined, roleName, null),
      ...withGroups(pruneGroups(
        renameRoleInGroups(draft.groups ?? [], roleName, null),
        new Set(draft.roles.map((r) => r.name).filter((n) => n !== roleName)),
      )),
    }));
  }

  #renameWorkflowRole(oldName: string, newName: string) {
    this.#editingWorkflowRoleName = null;
    if (!this.#workflowEditDraft) return;
    const result = renameRole(this.#workflowEditDraft.roles, this.#workflowEditDraft.connections, oldName, newName);
    if (!result.ok) {
      if (newName.trim() && newName.trim() !== oldName) {
        this.#showToast(tt("flow.a65046", { p0: newName.trim() }));
      }
      this.#render();
      return;
    }
    if (this.#connectFromRole === oldName) this.#connectFromRole = newName.trim();
    const workflowId = this.#workflowEditId;
    if (workflowId) {
      const oldId = pausedPlaceholderId(workflowId, oldName);
      const newId = pausedPlaceholderId(workflowId, newName.trim());
      if (this.#positions[oldId]) {
        this.#positions[newId] = this.#positions[oldId];
        delete this.#positions[oldId];
      }
    }
    this.#mutateWorkflowDraft((draft) => ({
      ...draft,
      roles: result.roles,
      connections: result.connections,
      interface: renameRoleIn(draft.interface as WorkflowInterface | undefined, oldName, newName.trim()),
      ...withGroups(renameRoleInGroups(draft.groups ?? [], oldName, newName.trim())),
    }));
  }

  #addWorkflowConnection(fromRole: string, toRole: string) {
    this.#mutateWorkflowDraft((draft) => {
      if (draft.connections.some((c) => c.fromRole === fromRole && c.toRole === toRole)) {
        this.#showToast(tt("flow.50ba57"));
        return null;
      }
      return { ...draft, connections: [...draft.connections, { fromRole, toRole }] };
    });
  }

  #removeWorkflowConnection(fromRole: string, toRole: string) {
    this.#mutateWorkflowDraft((draft) => ({
      ...draft,
      connections: draft.connections.filter((c) => !(c.fromRole === fromRole && c.toRole === toRole)),
    }));
  }

  // Einziger PUT-Aufruf des Bearbeiten-Modus, ausgelöst durch den
  // "Speichern"-Button (Nutzerwunsch 2026-07-26: explizites Speichern
  // statt PUT bei jeder einzelnen Mutation). Bleibt nach Erfolg im
  // Bearbeiten-Modus (der Entwurf entspricht jetzt dem gespeicherten
  // Stand, kein erneutes Klonen nötig) — #queueFetchAndRender aktualisiert
  // wf.status/updatedAt u. Ä. für den Rest der Ansicht.
  async #saveWorkflowEditDraft() {
    const workflowId = this.#workflowEditId;
    const wf = this.#workflows.find((w) => w.id === workflowId);
    if (!workflowId || !wf || !this.#workflowEditDraft) return;
    try {
      const res = await apiFetch(`/api/v1/workflows/${encodeURIComponent(workflowId)}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name: wf.name, definition: this.#workflowEditDraft }),
      });
      if (!res.ok) {
        const text = await res.text();
        this.#showToast(tt("flow.616d9c", { p0: text || res.status }));
        return;
      }
      this.#showToast(tt("flow.00d76f"));
      await this.#queueFetchAndRender();
      // Entwurf gegen den frisch vom Server bestätigten Stand neu klonen
      // (statt einfach unverändert zu lassen) — sonst könnte #isDraftDirty
      // durch bloße JSON-Schlüsselreihenfolge-Unterschiede (Go-Encoding
      // vs. Browser-Klon) fälschlich "dirty" melden, obwohl gerade erst
      // erfolgreich gespeichert wurde.
      const refreshed = this.#workflows.find((w) => w.id === workflowId);
      if (refreshed) this.#workflowEditDraft = structuredClone(refreshed.definition);
    } catch (err) {
      this.#showToast(tt("flow.616d9c", { p0: err }));
    }
  }

  // Nutzerwunsch (2026-07-26, zweite Präzisierung, wörtlich): "wenn ich
  // dann doppelklicke und darin bin und Änderungen vornehme (Position,
  // neues Node) muss ich die Möglichkeit haben, das im Workflow zu
  // speichern." Leitet Rollen+Verbindungen aus dem AKTUELLEN Live-Stand
  // ab — Runtime-Mitglieder plus diese Sitzung neu hinzugekommene Extra-
  // Nodes (#workflowScopeExtraNodeIds) — exakt nach demselben Muster wie
  // #saveGroupAsWorkflow(), aber: (a) PUT auf den EXISTIERENDEN Workflow
  // statt POST eines neuen, (b) bereits bekannte Rollen behalten ihren
  // Namen (aus wf.runtime aufgelöst) statt neu vergeben zu werden. Setzt
  // voraus, dass workflows.Service.Update() jetzt auch "started"
  // akzeptiert (2026-07-26 gelockert, s. dortige Doku) — sicher, weil
  // die neue Definition per Konstruktion exakt dem entspricht, was
  // gerade läuft; sie wirkt erst beim NÄCHSTEN Start, nicht rückwirkend
  // auf die laufenden Prozesse.
  // Live-Kanten zwischen Workflow-Rollen als Definition.connections.
  // Gleiche fromSender/toReceiver-Logik wie #saveGroupAsWorkflow: nur
  // gesetzt, wenn die jeweilige Node mehr als einen Port auf dieser
  // Seite hat (s. dortige ausführliche Begründung).
  #liveConnections(
    roleNameByNodeId: Map<string, string>,
  ): { fromRole: string; fromSender?: string; toRole: string; toReceiver?: string }[] {
    const portOwner = new Map<string, { nodeId: string; label: string; siblingCount: number }>();
    for (const node of this.#graph.nodes) {
      for (const p of node.outputs) portOwner.set(p.id, { nodeId: node.id, label: p.label, siblingCount: node.outputs.length });
      for (const p of node.inputs) portOwner.set(p.id, { nodeId: node.id, label: p.label, siblingCount: node.inputs.length });
    }
    const connections: { fromRole: string; fromSender?: string; toRole: string; toReceiver?: string }[] = [];
    for (const edge of this.#graph.edges) {
      const from = portOwner.get(edge.fromSender);
      const to = portOwner.get(edge.toReceiver);
      if (!from || !to) continue;
      const fromRole = roleNameByNodeId.get(from.nodeId);
      const toRole = roleNameByNodeId.get(to.nodeId);
      if (!fromRole || !toRole) continue;
      connections.push({
        fromRole,
        fromSender: from.siblingCount > 1 ? from.label : undefined,
        toRole,
        toReceiver: to.siblingCount > 1 ? to.label : undefined,
      });
    }
    return connections;
  }

  async #saveRunningWorkflowFromLiveTopology() {
    const workflowId = this.#workflowEditId;
    const wf = this.#workflows.find((w) => w.id === workflowId);
    if (!workflowId || !wf) return;

    const existingRoleNameByNodeId = new Map<string, string>();
    for (const [roleName, rt] of Object.entries(wf.runtime ?? {})) {
      if (rt.nodeId) existingRoleNameByNodeId.set(rt.nodeId, roleName);
    }
    const memberIds = new Set(existingRoleNameByNodeId.keys());
    for (const id of this.#workflowScopeExtraNodeIds) memberIds.add(id);

    let instances: LauncherInstance[];
    try {
      const res = await apiFetch("/api/v1/instances");
      instances = res.ok ? ((await res.json()) as LauncherInstance[]) : [];
    } catch {
      instances = [];
    }
    const instanceById = new Map(instances.map((i) => [i.id, i]));

    const roleNameByNodeId = new Map<string, string>();
    const roles: { name: string; nodeType: string; hostId?: string }[] = [];
    const missing: string[] = [];
    // Rollen, deren Node nicht mehr läuft (z. B. im laufenden Workflow gestoppt): sie fallen beim Speichern aus der Definition.
    const stoppedRoles: string[] = [];
    const usedNames = new Set<string>(existingRoleNameByNodeId.values());

    for (const nodeId of memberIds) {
      const node = this.#graph.nodes.find((n) => n.id === nodeId);
      if (!node) {
        // Der Workflow führt die Rolle noch, ihr Node ist aber nicht (mehr) in der Registry: Prozess gestoppt. Das ist
        // etwas anderes als „nicht über den Katalog gestartet“. Eine Rolle wird dann beim Speichern entfernt (s. u.);
        // eine verwaiste Extra-Kachel ohne Rolle ist einfach weg.
        const roleName = existingRoleNameByNodeId.get(nodeId);
        if (roleName) stoppedRoles.push(roleName);
        continue;
      }
      const inst = node.instanceId ? instanceById.get(node.instanceId) : undefined;
      if (!inst) {
        missing.push(node.label);
        continue;
      }
      const roleName = existingRoleNameByNodeId.get(nodeId) ?? uniqueRoleName(inst.type, usedNames);
      usedNames.add(roleName);
      roleNameByNodeId.set(nodeId, roleName);
      roles.push({ name: roleName, nodeType: inst.type, hostId: inst.hostId });
    }

    if (missing.length > 0) {
      this.#showToast(
        tt("flow.b2892b", { p0: 
          missing.join(", ")
         }),
      );
      return;
    }
    if (roles.length === 0) {
      this.#showToast(tt("flow.303686"));
      return;
    }

    if (stoppedRoles.length > 0) {
      // Im laufenden Workflow gestoppte Rollen: speichern heißt, sie samt ihren Verbindungen aus dem Workflow zu nehmen.
      // Das ändert die Definition dauerhaft, darum erst nach Bestätigung.
      const ok = await confirmDialog(tt("flow.removeStoppedRoles", { p0: stoppedRoles.join(", ") }), { confirmLabel: tt("kit.ok") });
      if (!ok) return;
    }

    const connections = this.#liveConnections(roleNameByNodeId);

    // Bereits bekannte Rollen behalten alle übrigen Felder (Format,
    // MixerLevels, Env, Placement …) — nur Name/Typ/Host kommen aus dem
    // Live-Stand.
    const existingRoles = new Map((wf.definition?.roles ?? []).map((r) => [r.name, r]));
    for (let i = 0; i < roles.length; i++) {
      const prev = existingRoles.get(roles[i].name);
      if (prev) roles[i] = { ...prev, ...roles[i] };
    }

    // Neue Rollen gehören in die Gruppe, in der ihr Node erschienen ist; entfernte fallen heraus.
    let groups = this.#workflowGroups();
    for (const [nodeId, roleName] of roleNameByNodeId) {
      const target = existingRoleNameByNodeId.has(nodeId) ? null : this.#extraNodeScope.get(nodeId);
      if (target) groups = groups.map((g) => (g.id === target ? { ...g, roles: [...(g.roles ?? []), roleName] } : g));
    }
    groups = pruneGroups(groups, new Set(roles.map((r) => r.name)));

    try {
      const res = await apiFetch(`/api/v1/workflows/${encodeURIComponent(workflowId)}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          name: wf.name,
          definition: {
            ...wf.definition,
            roles,
            connections,
            groups: groups.length > 0 ? groups : undefined,
            // Mitglieder der Schnittstelle entfernter Rollen fallen mit weg (sonst lehnt der Orchestrator die Definition ab).
            interface: stoppedRoles.reduce(
              (ifc, role) => renameRoleIn(ifc, role, null),
              wf.definition.interface as WorkflowInterface | undefined,
            ),
          },
        }),
      });
      if (!res.ok) {
        const text = await res.text();
        this.#showToast(tt("misc.wfSaveFailed", { p0: text || res.status }));
        return;
      }
      this.#workflowScopeExtraNodeIds = new Set();
      this.#workflowScopePendingInstanceIds = new Set();
    this.#workflowScopePendingInfo = new Map();
    this.#workflowScopeReservedRoles = new Set();
      this.#showToast(tt("flow.3fa58b"));
      this.#liveGroups = null;
      this.#extraNodeScope = new Map();
      await this.#queueFetchAndRender();
    } catch (err) {
      this.#showToast(tt("misc.wfSaveFailed", { p0: err }));
    }
  }

  // Flache Node-Kacheln nur der Runtime-Rollen eines einzelnen
  // Workflows — bewusst ohne Gruppen-/Scope-Auflösung (s. #workflowFilter
  // -Doku oben): ein gefilterter Workflow zeigt immer seine tatsächlichen
  // Instanzen, unabhängig davon, ob eine davon zufällig Mitglied einer
  // B5-Gruppe ist.
  #buildTilesForWorkflowFilter(workflowId: string): TileSpec[] {
    const wf = this.#workflows.find((w) => w.id === workflowId);
    if (!wf) return [];
    const nodeIds = new Set(
      Object.values(wf.runtime ?? {})
        .map((rt) => rt.nodeId)
        .filter((id): id is string => !!id),
    );
    return this.#graph.nodes
      .filter((n) => nodeIds.has(n.id))
      .map((n) => ({
        id: n.id,
        label: n.label,
        inputs: n.inputs,
        outputs: n.outputs,
        kind: "node" as const,
        health: n.health,
        instanceId: n.instanceId,
      }));
  }

  #buildTilesAtScope(): TileSpec[] {
    if (this.#workflowFilter) return this.#buildTilesForWorkflowFilter(this.#workflowFilter);

    const items = this.#itemsAtScope();
    const tiles: TileSpec[] = [];

    // Nutzerwunsch (2026-07-26): jeder Workflow erscheint im Root als
    // EINE kollabierte Kachel (s. #renderWorkflowTiles), nicht mehr
    // zusätzlich als seine einzelnen Runtime-Nodes — sonst erschiene ein
    // laufender Workflow doppelt. Nur am Root relevant: innerhalb einer
    // B5-Gruppe (#scope !== null) bleiben ihre Mitglieder normal
    // sichtbar, auch wenn die Gruppe zugleich über "Als Workflow
    // speichern" einen Workflow repräsentiert (Kapitel 12 Teil 2).
    const workflowMemberIds = this.#scope === null ? this.#allWorkflowMemberNodeIds() : new Set<string>();

    for (const nodeId of items.nodeIds) {
      if (workflowMemberIds.has(nodeId)) continue;
      const node = this.#graph.nodes.find((n) => n.id === nodeId);
      if (!node) continue;
      tiles.push({
        id: node.id,
        label: node.label,
        inputs: node.inputs,
        outputs: node.outputs,
        kind: "node",
        health: node.health,
        instanceId: node.instanceId,
      });
    }

    if (items.groupIds.length > 0) {
      const allPorts = this.#allPortRefs();
      for (const groupId of items.groupIds) {
        const group = this.#groupTree.groups[groupId];
        if (!group) continue;
        // Live gefundener Bug (Nutzerreport 2026-07-29: "regiplatz 1
        // doppelt im floweditor"): eine Gruppe mit `workflowId` wird am
        // Root bereits über #renderWorkflowTiles() als EINE kollabierte
        // Kachel gezeigt (s. Kommentar zu workflowMemberIds oben, exakt
        // dieselbe Begründung — nur dort bisher nur für die einzelnen
        // Mitglieds-NODES angewendet, nicht für die Gruppen-Kachel
        // selbst). Ohne diesen Schnitt rendert eine solche Gruppe
        // zusätzlich hier noch ein zweites Mal als eigene Gruppen-Kachel.
        if (this.#scope === null && group.workflowId) continue;
        const { inputs, outputs } = promotedPorts(this.#groupTree, groupId, allPorts, this.#graph.edges);
        tiles.push({
          id: groupId,
          label: group.label,
          inputs: inputs.map((p) => ({ id: p.portId, label: p.label, format: p.format })),
          outputs: outputs.map((p) => ({ id: p.portId, label: p.label, format: p.format })),
          kind: "group",
          health: "",
        });
      }
    }

    return tiles;
  }

  // Während des Ziehens einer neuen Verbindung darf nichts neu gezeichnet werden: periodische Aktualisierungen (Host-Telemetrie alle
  // 5 s je Host, Graph-/Workflow-Events) würden Anschlüsse, Hervorhebung und Gummiband mitten im Ziehen verwerfen. Das Neuzeichnen wird
  // nachgeholt, sobald die Maustaste losgelassen ist.
  #renderDeferred = false;

  #render() {
    if (this.#drag?.kind === "connect") {
      this.#renderDeferred = true;
      return;
    }
    this.#viewportGroup.replaceChildren();
    this.#applyViewportTransform();
    this.#renderBreadcrumb();

    // Bug 2 (2026-07-24, erweitert 2026-07-26): Bearbeiten-Modus ist ein
    // eigener Renderpfad, kein weiterer Scope innerhalb
    // #buildTilesAtScope(). Zwei Varianten je nach Status: ein gestoppter/
    // pausierter Workflow hat keine laufenden Runtime-Nodes (Vorlagen-
    // Rollen als Platzhalter, s. #renderWorkflowEditScope); ein
    // LAUFENDER Workflow zeigt dagegen seine echten Nodes mit echten
    // Ports (s. #renderRunningWorkflowScope) — beide skippen die normale
    // Root-Kachel-Liste komplett.
    if (this.#workflowEditId) {
      const wf = this.#workflows.find((w) => w.id === this.#workflowEditId);
      if (wf && !this.#isIdleWorkflow(wf)) {
        this.#renderRunningWorkflowScope();
      } else {
        this.#renderWorkflowEditScope();
      }
      return;
    }

    const tiles = this.#buildTilesAtScope();

    // Kapitel 13 Teil 2 ("Zone einklappbar"): Kacheln einer eingeklappten
    // Zone bekommen bewusst WEDER eine #portLocation- NOCH eine
    // #tileHeightById-Eintragung — #renderEdge()s bestehender
    // `!fromLoc || !toLoc`-Guard blendet ihre Kanten dadurch automatisch
    // mit aus, ohne eigene Kanten-Filterlogik. Nur am Root relevant
    // (s. #buildHostZoneLayer-Doku).
    const hiddenTileIds = this.#hostViewEnabled && this.#scope === null
      ? new Set(tiles.filter((t) => this.#collapsedZoneIds.has(this.#zoneIdForTile(t))).map((t) => t.id))
      : new Set<string>();

    this.#portLocation.clear();
    this.#tileHeightById.clear();
    for (const tile of tiles) {
      if (hiddenTileIds.has(tile.id)) continue;
      const hasPreview = !!this.#hasPreviewById.get(tile.id);
      this.#tileHeightById.set(tile.id, nodeHeight(tile.inputs.length, tile.outputs.length, hasPreview));
      tile.inputs.forEach((p, i) =>
        this.#portLocation.set(p.id, { tileId: tile.id, side: "input", index: i, count: tile.inputs.length })
      );
      tile.outputs.forEach((p, i) =>
        this.#portLocation.set(p.id, { tileId: tile.id, side: "output", index: i, count: tile.outputs.length })
      );
    }

    // Kapitel 13: Zonen-Hintergrund ist die unterste Ebene der Canvas —
    // vor allem anderen angehängt, damit Kanten/Kacheln optisch darüber
    // liegen (s. #buildHostZoneLayer-Doku für die Scope-Einschränkung).
    // `tiles` ist hier bereits die volle Root-Liste (Nodes UND Gruppen,
    // s. #buildTilesAtScope) — seit dem Nutzerfund 2026-08-12 bekommen
    // auch Gruppen-Kacheln eine Zone (#zoneIdForTile), ein Filtern auf
    // `kind === "node"` würde ihre Lane sonst wieder ohne Hintergrund/
    // Kopfzeile lassen.
    const zoneLayer = (this.#hostViewEnabled && this.#scope === null)
      ? this.#buildHostZoneLayer(tiles)
      : null;
    if (zoneLayer) this.#viewportGroup.appendChild(zoneLayer);

    for (const workflowTile of this.#renderWorkflowTiles()) {
      this.#viewportGroup.appendChild(workflowTile);
    }
    for (const tile of tiles) {
      if (hiddenTileIds.has(tile.id)) continue;
      this.#viewportGroup.appendChild(this.#renderTile(tile));
    }
    // Kap. 88: Linien zwischen Workflow-Pads und echten Ports bzw. anderen Pads.
    // Über den Kacheln (nicht anklickbar): untereinander liegende Workflow-Kacheln würden die Linie sonst verdecken.
    for (const line of this.#renderWorkflowInterfaceEdges()) this.#viewportGroup.appendChild(line);
    for (const edge of this.#graph.edges) {
      const edgeEl = this.#renderEdge(edge);
      if (edgeEl) {
        // Kanten sollen über dem Zonen-Hintergrund, aber unter den
        // Kacheln liegen — ohne zoneLayer bleibt es beim bisherigen
        // Verhalten (ganz vorne, s. Git-Historie vor Kapitel 13).
        this.#viewportGroup.insertBefore(edgeEl, zoneLayer ? zoneLayer.nextSibling : this.#viewportGroup.firstChild);
      }
    }
  }

  // Kapitel 12 Teil 2 (docs/END-GOAL-FEATURES.md §12.3b): "der Editor
  // rendert laufende Workflows als benannten Rahmen um die Kacheln ihrer
  // Runtime-Nodes (Zuordnung über wf.Runtime[role].NodeID, liegt im
  // Workflow-Objekt bereits vor)". Rein additiv/lesend — kennt weder
  // #groupTree noch verändert es Positionen; ein Rahmen erscheint nur,
  // wenn ALLE Runtime-Nodes des Workflows gerade als eigene Kachel im
  // aktuellen Scope sichtbar sind (z. B. keine davon in einer fremden
  // B5-Gruppe versteckt) — sonst still übersprungen statt eine
  // unvollständige Box zu zeichnen.
  // S6: bei aktivem Workflow-Filter zeigen Rahmen/Platzhalter-Kacheln/
  // -Kanten nur noch den einen ausgewählten Workflow — sonst blieben
  // fremde Workflow-Rahmen/-Platzhalter im gefilterten Bild sichtbar,
  // obwohl #buildTilesForWorkflowFilter() bereits nur dessen eigene
  // Node-Kacheln zeigt (widersprüchliches Bild sonst).
  #workflowsInScope(): WorkflowSummary[] {
    if (this.#workflowFilter) return this.#workflows.filter((wf) => wf.id === this.#workflowFilter);
    const expanded = this.#expandedWorkflowIds();
    const all = expanded.size === 0 ? this.#workflows : this.#workflows.filter((wf) => !expanded.has(wf.id));
    const view = visibleInFolder(all, this.#openFolder, this.#showRunningInRoot, (wf) => this.#groupOf(wf));
    return [
      ...view.folders.map((f) => folderEntry(this.#folderSource, f.name, this.#folderTitle(f.name), f.members)),
      ...view.workflows,
    ];
  }

  #groupOf(wf: WorkflowSummary): string | undefined {
    return this.#folderSource === "category" ? wf.definition.category : wf.folder;
  }

  #folderTitle(name: string): string {
    return this.#folderSource === "category" ? categoryLabel(name) : name;
  }

  // Gemerkte Positionen je Ordner; Kategorien getrennt, damit gleiche Namen sich nicht vermischen.
  #folderKey(name: string): string {
    return this.#folderSource === "category" ? `category:${name}` : name;
  }

  #visibleWorkflowTileIds(): string[] {
    return this.#workflowsInScope().map((wf) => workflowTileId(wf.id));
  }

  // Bug 2 Nachfund (2026-07-26): "stopped" und "paused" haben beide keine
  // Runtime-Nodes mehr (Kapitel 12 Teil 3), sind also für die Rahmen-/
  // Platzhalter-Darstellung ununterscheidbar — vorher war das hier auf
  // "paused" verengt, wodurch ein gestoppter Workflow im Root-Scope
  // komplett unsichtbar war (kein Rahmen, keine Kacheln) und sich damit
  // gar nicht per Doppelklick erreichen ließ, obwohl "stopped" der
  // Regelfall für einen zu bearbeitenden Workflow ist.
  #isIdleWorkflow(wf: WorkflowSummary): boolean {
    return wf.status === "stopped" || wf.status === "paused";
  }

  // Kap. 88: Position eines Workflow-Pads in Weltkoordinaten (null, wenn die Kachel/der Pad nicht gezeichnet ist).
  #padWorld(workflowId: string, side: "input" | "output", name: string): Point | null {
    const wf = this.#workflows.find((w) => w.id === workflowId);
    const ifc = wf?.definition.interface as WorkflowInterface | undefined;
    const ports = (side === "input" ? ifc?.inputs : ifc?.outputs) ?? [];
    const idx = ports.findIndex((p) => p.name === name);
    const pos = this.#positions[workflowTileId(workflowId)];
    if (idx < 0 || !pos || !this.#workflowsInScope().some((w) => w.id === workflowId)) return null;
    if (this.#hostViewEnabled && this.#scope === null && wf && this.#collapsedZoneIds.has(this.#zoneIdForWorkflow(wf))) return null;
    return {
      x: pos.x + (side === "input" ? 0 : NODE_WIDTH),
      y: pos.y + HEADER_HEIGHT + WORKFLOW_PAD_FIRST_Y + idx * WORKFLOW_PAD_GAP,
    };
  }

  // Kap. 88: gewählte Schnittstellen-Linie trennen — echte Kante löschen und/oder die Zuordnung des Eingangs lösen
  // (Orchestrator: Feed löschen, Quellen im Mischer abheften).
  async #disconnectInterfaceEdge() {
    const sel = this.#selectedIfcEdge;
    if (!sel) return;
    this.#selectedIfcEdge = null;
    try {
      if (sel.edgeId) {
        const res = await apiFetch(`/api/v1/graph/edges/${encodeURIComponent(sel.edgeId)}`, { method: "DELETE" });
        if (!res.ok) {
          this.#showToast(tt("flow.e6871e", { p0: (await res.text()).trim() || res.status }), this.#traceToastAction(res));
          this.#render();
          return;
        }
      }
      if (sel.input) {
        const res = await apiFetch(
          `/api/v1/workflows/${encodeURIComponent(sel.input.workflowId)}/interface/inputs/${encodeURIComponent(sel.input.name)}/disconnect`,
          { method: "POST" },
        );
        if (!res.ok) {
          this.#showToast(tt("flow.e6871e", { p0: (await res.text()).trim() || res.status }));
          this.#render();
          return;
        }
      }
      this.#showToast(tt("wfi.disconnected"));
      await this.#queueFetchAndRender();
    } catch (err) {
      this.#showToast(tt("flow.e6871e", { p0: err }));
    }
  }

  // Kap. 88: Verbindungslinien der Workflow-Schnittstelle. Es entstehen drei Arten, jeweils nur wenn mindestens ein Ende ein
  // Pad ist (reine Port-zu-Port-Kanten zeichnet #renderEdge): (1) echte Kanten, deren Port ein Mitglied eines Pads ist,
  // (2) dauerhafte Zuordnungen (Ausgang → Eingang), (3) aktuell speisende Sender eines Eingangs (z. B. im Mischer angeheftet).
  // Die Linien sind gestrichelt und wählbar (Klick, dann Entf oder ×-Knopf trennt: echte Kante löschen bzw. Zuordnung lösen).
  #renderWorkflowInterfaceEdges(): SVGGElement[] {
    if (this.#scope !== null) return [];
    const outPad = new Map<string, { wf: string; name: string }>();
    const inPad = new Map<string, { wf: string; name: string }>();
    for (const [wfId, ifc] of this.#workflowInterfaces) {
      for (const o of ifc.outputs) for (const m of o.members) if (m.portId) outPad.set(m.portId, { wf: wfId, name: o.name });
      for (const i of ifc.inputs) for (const m of i.members) if (m.portId) inPad.set(m.portId, { wf: wfId, name: i.name });
    }
    const senderPoint = (id: string): { pt: Point; key: string } | null => {
      const pad = outPad.get(id);
      if (pad) {
        const pt = this.#padWorld(pad.wf, "output", pad.name);
        return pt ? { pt, key: `o:${pad.wf}:${pad.name}` } : null;
      }
      const loc = this.#portLocation.get(id);
      return loc ? { pt: this.#portWorldPosition(loc), key: `p:${id}` } : null;
    };
    const receiverPoint = (id: string): { pt: Point; key: string } | null => {
      const pad = inPad.get(id);
      if (pad) {
        const pt = this.#padWorld(pad.wf, "input", pad.name);
        return pt ? { pt, key: `i:${pad.wf}:${pad.name}` } : null;
      }
      const loc = this.#portLocation.get(id);
      return loc ? { pt: this.#portWorldPosition(loc), key: `p:${id}` } : null;
    };

    const seen = new Set<string>();
    const lines: SVGGElement[] = [];
    type IfcAction = { edgeId?: string; input?: { workflowId: string; name: string } };
    const inputOf = (key: string): IfcAction["input"] => {
      const [kind, wf, ...rest] = key.split(":");
      return kind === "i" ? { workflowId: wf, name: rest.join(":") } : undefined;
    };
    const add = (
      from: { pt: Point; key: string } | null,
      to: { pt: Point; key: string } | null,
      active: boolean,
      title: string,
      action: IfcAction,
    ) => {
      if (!from || !to) return;
      const isPad = (k: string) => k.startsWith("o:") || k.startsWith("i:");
      if (!isPad(from.key) && !isPad(to.key)) return; // Port-zu-Port zeichnet #renderEdge
      const key = `${from.key}>${to.key}`;
      if (seen.has(key) || from.key.split(":")[1] === to.key.split(":")[1] && isPad(from.key) && isPad(to.key)) return;
      seen.add(key);
      // Läuft die Verbindung „rückwärts“ (Ausgang rechts, Eingang weiter links, z. B. Kacheln untereinander), würde die
      // übliche S-Kurve durch die Kacheln gehen: dann außen herum führen, damit sie sichtbar bleibt.
      const backwards = to.pt.x <= from.pt.x + 20;
      const c1x = backwards ? from.pt.x + 70 : (from.pt.x + to.pt.x) / 2;
      const c2x = backwards ? to.pt.x - 70 : (from.pt.x + to.pt.x) / 2;
      const d = `M ${from.pt.x} ${from.pt.y} C ${c1x} ${from.pt.y}, ${c2x} ${to.pt.y}, ${to.pt.x} ${to.pt.y}`;
      const selected = this.#selectedIfcEdge?.key === key;
      const group = document.createElementNS(SVG_NS, "g");
      group.setAttribute("data-role", "workflow-interface-edge");
      group.setAttribute("data-edge-key", key);
      const path = document.createElementNS(SVG_NS, "path");
      path.setAttribute("d", d);
      path.setAttribute("fill", "none");
      path.setAttribute("stroke", selected ? "#ffffff" : active ? "#e0a030" : "#777");
      path.setAttribute("stroke-width", selected ? "3" : "2");
      path.setAttribute("stroke-dasharray", "6 3");
      path.style.pointerEvents = "none";
      // Unsichtbarer, breiter Treffer-Pfad: die 2-px-Linie wäre kaum zu treffen.
      const hit = document.createElementNS(SVG_NS, "path");
      hit.setAttribute("d", d);
      hit.setAttribute("fill", "none");
      hit.setAttribute("stroke", "transparent");
      hit.setAttribute("stroke-width", "14");
      hit.style.pointerEvents = "stroke";
      hit.style.cursor = "pointer";
      const tip = document.createElementNS(SVG_NS, "title");
      tip.textContent = title;
      hit.appendChild(tip);
      hit.addEventListener("pointerdown", (ev) => {
        ev.stopPropagation();
        this.#selectedEdgeId = null;
        this.#selectedIfcEdge = { key, ...action };
        this.#render();
      });
      group.append(path, hit);
      if (selected) {
        // ×-Knopf in der Mitte der Linie (Kurvenmitte bei t=0,5), zusätzlich zur Entf-Taste.
        const mx = (from.pt.x + 3 * c1x + 3 * c2x + to.pt.x) / 8;
        const my = (from.pt.y + 3 * from.pt.y + 3 * to.pt.y + to.pt.y) / 8;
        const btn = document.createElementNS(SVG_NS, "g");
        btn.setAttribute("data-role", "workflow-interface-edge-delete");
        btn.style.cursor = "pointer";
        const bg = document.createElementNS(SVG_NS, "circle");
        bg.setAttribute("cx", String(mx));
        bg.setAttribute("cy", String(my));
        bg.setAttribute("r", "9");
        bg.setAttribute("fill", "#b03030");
        bg.setAttribute("stroke", "#fff");
        const x = document.createElementNS(SVG_NS, "text");
        x.setAttribute("x", String(mx));
        x.setAttribute("y", String(my + 4));
        x.setAttribute("text-anchor", "middle");
        x.setAttribute("fill", "#fff");
        x.setAttribute("font-size", "13");
        x.setAttribute("pointer-events", "none");
        x.textContent = "×";
        const btnTip = document.createElementNS(SVG_NS, "title");
        btnTip.textContent = tt("wfi.disconnect");
        btn.append(bg, x, btnTip);
        btn.addEventListener("pointerdown", (ev) => ev.stopPropagation());
        btn.addEventListener("click", (ev) => {
          ev.stopPropagation();
          void this.#disconnectInterfaceEdge();
        });
        group.appendChild(btn);
      }
      lines.push(group);
    };

    for (const edge of this.#graph.edges) {
      const from = outPad.has(edge.fromSender) || inPad.has(edge.toReceiver) ? senderPoint(edge.fromSender) : null;
      const to = from ? receiverPoint(edge.toReceiver) : null;
      // Eine echte Kante wird gelöscht; endet sie an einem Workflow-Eingang, wird dessen Zuordnung ebenfalls gelöst.
      add(from, to, edge.state === "active", tt("wfi.edgeTip"), { edgeId: edge.id, input: to ? inputOf(to.key) : undefined });
    }
    for (const wf of this.#workflowsInScope()) {
      const ifc = this.#workflowInterfaces.get(wf.id);
      for (const input of ifc?.inputs ?? []) {
        const to = (() => {
          const pt = this.#padWorld(wf.id, "input", input.name);
          return pt ? { pt, key: `i:${wf.id}:${input.name}` } : null;
        })();
        if (input.feed) {
          const pt = this.#padWorld(input.feed.workflowId, "output", input.feed.output);
          add(pt ? { pt, key: `o:${input.feed.workflowId}:${input.feed.output}` } : null, to, (input.feedSenderIds?.length ?? 0) > 0, tt("wfi.feedTip"), {
            input: { workflowId: wf.id, name: input.name },
          });
        }
        for (const sid of input.feedSenderIds ?? []) {
          add(senderPoint(sid), to, true, tt("wfi.feedTip"), { input: { workflowId: wf.id, name: input.name } });
        }
      }
    }
    return lines;
  }

  // Kap. 88: Pads der Workflow-Schnittstelle am Rand der Workflow-Kachel — Eingänge links, Ausgänge rechts, eine Zeile
  // je Port.
  #appendWorkflowInterfacePads(g: SVGGElement, workflowId: string, status: string, ifc: WorkflowInterface, tilePos: Point) {
    const MAX_DOTS = 4;
    const DOT_STEP = 11;
    const live = status === "started";
    const resolved = this.#workflowInterfaces.get(workflowId);
    // Je Mitglied eine Kugel in der Farbe seiner Medienart (Bild/Ton/Daten); ohne aufgelöste Schnittstelle (Workflow läuft
    // nicht) ist die Art unbekannt: graue Kugeln, eine je definiertem Mitglied.
    const dotsOf = (side: "input" | "output", port: InterfacePort): { format: string; label: string; available: boolean }[] => {
      const list = side === "input" ? resolved?.inputs : resolved?.outputs;
      const r = list?.find((x) => x.name === port.name);
      if (r && r.members.length > 0) {
        return r.members.map((m, k) => ({ format: m.format ?? "", label: m.port ?? port.members[k]?.port ?? "", available: m.available !== false }));
      }
      return port.members.map((m) => ({ format: "", label: m.port ?? "", available: false }));
    };
    const draw = (ports: InterfacePort[], side: "input" | "output") => {
      const dir = side === "input" ? 1 : -1;
      const edgeX = side === "input" ? 0 : NODE_WIDTH;
      for (let i = 0; i < ports.length; i++) {
        const y = HEADER_HEIGHT + WORKFLOW_PAD_FIRST_Y + i * WORKFLOW_PAD_GAP;
        const dots = dotsOf(side, ports[i]).slice(0, MAX_DOTS);
        const portName = ports[i].name;
        dots.forEach((d, k) => {
          const x = edgeX + dir * k * DOT_STEP;
          const pad = document.createElementNS(SVG_NS, "circle");
          pad.setAttribute("data-role", `workflow-${side}-pad`);
          pad.setAttribute("data-pad-name", portName);
          pad.setAttribute("data-format", d.format);
          pad.setAttribute("cx", String(x));
          pad.setAttribute("cy", String(y));
          pad.setAttribute("r", "4.5");
          pad.setAttribute("fill", d.format ? portColor(d.format, d.label) : live ? "#4caf50" : "#777");
          pad.setAttribute("stroke", side === "input" ? "#5b9bd5" : "#70ad47");
          pad.setAttribute("stroke-width", "1.5");
          if (!d.available && d.format) pad.setAttribute("opacity", "0.45");
          pad.setAttribute("data-workflow-id", workflowId);
          pad.style.cursor = side === "output" ? "crosshair" : "copy";
          // Kap. 88: Ausgang ist Ziehquelle, Eingang Ablageziel (s. #finishConnect). Die Kugeln einer Gruppe gehören zusammen:
          // gezogen/abgelegt wird immer die ganze Schnittstellengruppe, die Farben zeigen nur, was sie enthält.
          pad.addEventListener("pointerdown", (ev) => {
            ev.stopPropagation();
            if (side === "output") {
              this.#startWorkflowOutputDrag(ev, workflowId, ports[i].name, { x: tilePos.x + edgeX, y: tilePos.y + y });
            }
          });
          const tip = document.createElementNS(SVG_NS, "title");
          const kind = d.format ? formatAbbrev(d.format, d.label) : "";
          tip.textContent = `${ports[i].label || ports[i].name}${kind ? ` — ${kind}${d.label ? ` ${d.label}` : ""}` : ""}`;
          pad.appendChild(tip);
          g.appendChild(pad);
        });
        const text = document.createElementNS(SVG_NS, "text");
        const textX = edgeX + dir * ((dots.length - 1) * DOT_STEP + 9);
        text.setAttribute("x", String(textX));
        text.setAttribute("y", String(y + 4));
        text.setAttribute("text-anchor", side === "input" ? "start" : "end");
        text.setAttribute("fill", "#d8d8d8");
        text.setAttribute("font-size", "10");
        text.setAttribute("pointer-events", "none");
        text.textContent = truncateTileTitle(ports[i].label || ports[i].name, Math.max(6, 13 - 2 * (dots.length - 1)));
        g.appendChild(text);
      }
    };
    draw(ifc.inputs ?? [], "input");
    draw(ifc.outputs ?? [], "output");
  }

  // Kap. 88: Schnittstellen-Dialog des gerade bearbeiteten Workflows. Gestoppt/pausiert: ändert nur den Entwurf (Speichern wie
  // gewohnt). Laufend: sofort per PUT — die Schnittstelle ist reine Zuordnung und ändert die laufenden Prozesse nicht.
  async #editWorkflowInterface() {
    const workflowId = this.#workflowEditId;
    const wf = this.#workflows.find((w) => w.id === workflowId);
    if (!workflowId || !wf) return;
    const live = !this.#isIdleWorkflow(wf);
    const base = live ? wf.definition : this.#workflowEditDraft;
    if (!base) return;
    const portsOf = (role: string, side: InterfaceSide): string[] => {
      const nodeId = wf.runtime?.[role]?.nodeId;
      const node = this.#graph.nodes.find((n) => n.id === nodeId);
      if (!node) return [];
      const ports = side === "outputs" ? node.outputs : node.inputs;
      return [...new Set(ports.map((p) => portNameOf(p.label, node.label)))];
    };
    const result = await openInterfaceDialog({
      workflowName: wf.name,
      roles: base.roles.map((r) => r.name),
      initial: base.interface as WorkflowInterface | undefined,
      portsOf,
      nameOfWorkflow: (id) => this.#workflows.find((w) => w.id === id)?.name ?? id,
    });
    if (result === null) return;
    if (!live) {
      this.#mutateWorkflowDraft((draft) => ({ ...draft, interface: result }));
      return;
    }
    try {
      const res = await apiFetch(`/api/v1/workflows/${encodeURIComponent(workflowId)}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name: wf.name, definition: { ...wf.definition, interface: result } }),
      });
      if (!res.ok) {
        this.#showToast(tt("flow.616d9c", { p0: (await res.text()) || res.status }));
        return;
      }
      this.#showToast(tt("flow.00d76f"));
      await this.#queueFetchAndRender();
    } catch (err) {
      this.#showToast(tt("flow.616d9c", { p0: err }));
    }
  }

  // Nutzerwunsch (2026-07-26, wörtlich, zweite Präzisierung): "ein
  // Workflow soll im Root (oder Parent) aussehen wie eine Gruppe...
  // aber wenn er läuft, ist er im Floweditor maximiert und sieht nicht
  // aus wie eine geschlossene Gruppe. Soll aber so aussehen (andere
  // Farbe)." Jeder Workflow — unabhängig vom Status — erscheint im
  // Root als EINE kollabierte Kachel, optisch wie eine echte
  // Gruppen-Kachel (gleiche Form/Farben wie der isGroup-Zweig in
  // #renderTile), nur der Rahmen wechselt die Farbe je Status
  // (WORKFLOW_FRAME_COLORS, bisher nur für den jetzt entfernten
  // laufenden-Rahmen genutzt). Doppelklick öffnet aber
  // enterWorkflowEditScope() statt #enterScope() — ein Workflow ist
  // keine echte B5-Gruppe (viele haben gar keine, s.
  // #workflowEditId-Doku), daher ein eigener, aber optisch identischer
  // Renderpfad statt Wiederverwendung der TileSpec/#renderTile-Pipeline
  // (deren dblclick fest auf #enterScope zeigt und eine echte
  // groupTree-ID erwartet). Nur im Root-Scope — ein Workflow ist nicht
  // innerhalb einer Gruppe verschachtelbar.
  #renderWorkflowTiles(): SVGGElement[] {
    if (this.#scope !== null) return [];
    const tiles: SVGGElement[] = [];

    // Kapitel 13 Teil 4: dieselbe Einklapp-Ausblendung wie für echte
    // Root-Kacheln (s. #render()s hiddenTileIds) — sonst bliebe eine
    // Workflow-Kachel in einer eingeklappten Zone trotzdem sichtbar,
    // während ihre Zonen-Box selbst zusammengeklappt ist.
    const hostViewHiding = this.#hostViewEnabled && this.#scope === null;
    for (const wf of this.#workflowsInScope()) {
      if (hostViewHiding && this.#collapsedZoneIds.has(this.#zoneIdForWorkflow(wf))) continue;
      const id = workflowTileId(wf.id);
      const pos = this.#positions[id];
      if (!pos) continue;
      if (wf.folderCounts) {
        tiles.push(this.#renderFolderTile(wf, wf.folderCounts, id, pos));
        continue;
      }
      const missing = wf.missingRoles ?? [];
      const look = workflowLook(wf.status, missing);
      const color = look.color;
      const stateKey = look.level === "busy" ? wf.status : look.labelKey;

      const height = workflowTileHeight(wf);
      const g = document.createElementNS(SVG_NS, "g");
      g.setAttribute("data-role", "workflow-tile");
      g.setAttribute("data-workflow-id", wf.id);
      g.setAttribute("data-workflow-status", wf.status);
      g.setAttribute("transform", `translate(${pos.x},${pos.y})`);

      const body = document.createElementNS(SVG_NS, "rect");
      body.setAttribute("width", String(NODE_WIDTH));
      body.setAttribute("height", String(height));
      body.setAttribute("rx", "0");
      body.setAttribute("fill", look.bodyFill);
      body.style.filter = look.glow
        ? `drop-shadow(0 0 7px ${color}) drop-shadow(0 4px 10px rgba(0,0,0,0.45))`
        : "drop-shadow(0 4px 10px rgba(0,0,0,0.45))";
      body.setAttribute("stroke", color);
      body.setAttribute("stroke-width", String(look.strokeWidth));
      g.appendChild(body);

      const header = document.createElementNS(SVG_NS, "rect");
      header.setAttribute("width", String(NODE_WIDTH));
      header.setAttribute("height", String(HEADER_HEIGHT));
      header.setAttribute("rx", "0");
      header.setAttribute("fill", look.headerFill);
      header.setAttribute("pointer-events", "none");
      g.appendChild(header);

      // Statusmarke rechts in der Kopfzeile: Punkt (blinkt bei Übergang/Störung/Fehler) + Zustandswort in Rahmenfarbe.
      const stateLabels: Record<string, string> = {
        running: tt("wf.state.running"), starting: tt("wf.state.starting"), stopping: tt("wf.state.stopping"), pausing: tt("wf.state.pausing"),
        disturbed: tt("wf.state.disturbed"), failed: tt("wf.state.failed"), paused: tt("wf.state.paused"), stopped: tt("wf.state.stopped"),
      };
      const stateLabel = stateLabels[stateKey] ?? stateLabels.stopped;
      const pillW = 78;
      const pill = document.createElementNS(SVG_NS, "g");
      pill.setAttribute("data-role", "workflow-state");
      pill.setAttribute("data-level", look.level);
      pill.setAttribute("pointer-events", "none");
      const pillBg = document.createElementNS(SVG_NS, "rect");
      pillBg.setAttribute("x", String(NODE_WIDTH - 8 - pillW));
      pillBg.setAttribute("y", String((HEADER_HEIGHT - 18) / 2));
      pillBg.setAttribute("width", String(pillW));
      pillBg.setAttribute("height", "18");
      pillBg.setAttribute("rx", "0");
      pillBg.setAttribute("fill", "#0d1117");
      pillBg.setAttribute("stroke", color);
      pillBg.setAttribute("stroke-width", "1.5");
      const dot = document.createElementNS(SVG_NS, "circle");
      dot.setAttribute("cx", String(NODE_WIDTH - 8 - pillW + 10));
      dot.setAttribute("cy", String(HEADER_HEIGHT / 2));
      dot.setAttribute("r", "4");
      dot.setAttribute("fill", color);
      if (look.blink) {
        const blink = document.createElementNS(SVG_NS, "animate");
        blink.setAttribute("attributeName", "opacity");
        blink.setAttribute("values", "1;0.2;1");
        blink.setAttribute("dur", "1.2s");
        blink.setAttribute("repeatCount", "indefinite");
        dot.appendChild(blink);
      }
      const pillText = document.createElementNS(SVG_NS, "text");
      pillText.setAttribute("x", String(NODE_WIDTH - 8 - pillW + 19));
      pillText.setAttribute("y", String(HEADER_HEIGHT / 2 + 3.5));
      pillText.setAttribute("fill", color);
      pillText.setAttribute("font-size", "10");
      pillText.setAttribute("font-weight", "700");
      pillText.setAttribute("letter-spacing", "0.4");
      pillText.textContent = stateLabel;
      pill.append(pillBg, dot, pillText);

      const fullLabel = `▣ ${wf.name}`;
      const title = this.#createTitle(fullLabel, (NODE_WIDTH - 28 - pillW) / (TITLE_CHAR_WIDTH * 1.15));
      title.setAttribute("pointer-events", "none");
      g.appendChild(title);
      g.appendChild(pill);
      if (missing.length) {
        const tip = document.createElementNS(SVG_NS, "title");
        tip.textContent = `${stateLabel}: ${tt("wf.disturbedTip", { p0: missing.join(", ") })}`;
        g.appendChild(tip);
      }

      const subtitle = document.createElementNS(SVG_NS, "text");
      subtitle.setAttribute("x", "8");
      subtitle.setAttribute("y", String(HEADER_HEIGHT + 16));
      subtitle.setAttribute("fill", color);
      subtitle.setAttribute("font-size", "11");
      subtitle.setAttribute("pointer-events", "none");
      // Nutzerfund 2026-08-14: ungekürzt ragte "started — Doppelklick zum
      // Bearbeiten" (u. Ä. bei längeren Status-Wörtern) über den rechten
      // Kachel-Rand hinaus — gleiches Kürzungsmuster wie beim Titel oben
      // (truncateTileTitle), nur mit größerem Budget (kleinere Schrift,
      // 11px statt 12px).
      const fullSubtitle = missing.length ? tt("wf.disturbedTip", { p0: missing.join(", ") }) : tt("flow.224cb4", { p0: stateLabel });
      subtitle.textContent = truncateTileTitle(fullSubtitle, 26);
      if (fullSubtitle.length > 26) {
        const subtitleTooltip = document.createElementNS(SVG_NS, "title");
        subtitleTooltip.textContent = fullSubtitle;
        subtitle.appendChild(subtitleTooltip);
      }
      const ifc = wf.definition.interface as WorkflowInterface | undefined;
      const hasPads = (ifc?.outputs?.length ?? 0) + (ifc?.inputs?.length ?? 0) > 0;
      if (hasPads) {
        // Kap. 88: mit Schnittstelle zeigt der Körper die Pads (Status steht im Rahmen und Tooltip), sonst den Status.
        subtitle.textContent = "";
        this.#appendWorkflowInterfacePads(g, wf.id, wf.status, ifc!, pos);
      }
      g.appendChild(subtitle);

      // Wie eine echte Gruppen-Kachel: ziehbar (#onTilePointerDown ist ID-
      // agnostisch, arbeitet nur über #positions/#drag) UND per Doppelklick
      // zu öffnen. #onTilePointerDown ruft bei einem reinen Klick (keine
      // Bewegung) #openParameterPanel(id) auf — die bricht für eine ID
      // ohne Graph-Node-Treffer bereits selbst früh ab (s. dortige Doku),
      // also ungefährlich für diese synthetische ID.
      g.addEventListener("pointerdown", (ev) => this.#onTilePointerDown(ev, id));
      g.addEventListener("dblclick", (ev) => {
        ev.stopPropagation();
        this.enterWorkflowEditScope(wf.id);
      });

      tiles.push(g);
    }
    return tiles;
  }

  // Ordner-Kachel: bewusst eine andere Form als eine Workflow-Kachel (Mappe mit Reiter und Blatt dahinter, eigene Farbe, keine
  // Statusmarke). Der Zustand steht im Rahmen, in je einem Kästchen pro Workflow und als Text.
  #renderFolderTile(wf: WorkflowSummary, counts: FolderCounts, id: string, pos: Point): SVGGElement {
    const height = workflowTileHeight(wf);
    const look = workflowLook(wf.status, wf.missingRoles ?? []);
    const quiet = look.level === "stopped";
    const make = <K extends keyof SVGElementTagNameMap>(tag: K, attrs: Record<string, string | number>): SVGElementTagNameMap[K] => {
      const el = document.createElementNS(SVG_NS, tag);
      for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, String(v));
      return el;
    };
    const g = make("g", { "data-role": "folder-tile", "data-folder": wf.name, transform: `translate(${pos.x},${pos.y})` });
    const tabWidth = NODE_WIDTH * 0.42;
    const outline = `M0 0 H${tabWidth} L${tabWidth + 10} 10 H${NODE_WIDTH} V${height} H0 Z`;
    const stroke = quiet ? FOLDER_COLOR : look.color;
    g.append(
      make("path", { d: outline, transform: "translate(6,5)", fill: "#1a1730", stroke: FOLDER_COLOR, "stroke-width": 1, opacity: 0.7 }),
      make("path", { d: outline, fill: "#2b2550", stroke, "stroke-width": quiet ? 1.5 : look.strokeWidth }),
      make("rect", { width: tabWidth, height: 5, fill: FOLDER_COLOR, "pointer-events": "none" }),
    );
    const text = (content: string, attrs: Record<string, string | number>) => {
      const t = make("text", { "pointer-events": "none", fill: "var(--omp-text)", ...attrs });
      t.textContent = content;
      g.appendChild(t);
      return t;
    };
    const label = wf.folderTitle ?? wf.name;
    text(truncateTileTitle(label, 20), { x: 10, y: 30, "font-size": 15, "font-weight": 700 });
    g.appendChild(make("rect", { x: NODE_WIDTH - 40, y: 16, width: 32, height: 20, fill: FOLDER_COLOR, "pointer-events": "none" }));
    text(String(counts.total), { x: NODE_WIDTH - 24, y: 30, "font-size": 12, "font-weight": 700, "text-anchor": "middle", fill: "#14122a" });

    const shown = Math.min(counts.levels.length, FOLDER_MAX_MARKS);
    const member = (i: number) => `${counts.names[i]} · ${tt(`wf.state.${counts.states[i]}` as Parameters<typeof tt>[0])}`;
    counts.levels.slice(0, shown).forEach((level, i) => {
      const colour = workflowLook(level === "running" ? "started" : level === "busy" ? "starting" : level === "disturbed" ? "started" : level,
        level === "disturbed" ? ["x"] : []).color;
      const mark = make("rect", { x: 10 + i * 13, y: 42, width: 9, height: 9, fill: colour });
      const markTip = make("title", {});
      markTip.textContent = member(i);
      mark.appendChild(markTip);
      if (level === "disturbed" || level === "failed") {
        mark.appendChild(make("animate", { attributeName: "opacity", values: "1;0.2;1", dur: "1.2s", repeatCount: "indefinite" }));
      }
      g.appendChild(mark);
    });
    if (counts.levels.length > shown) {
      const more = text(`+${counts.levels.length - shown}`, { x: 12 + shown * 13, y: 50, "font-size": 10 });
      more.setAttribute("pointer-events", "all");
      const moreTip = make("title", {});
      moreTip.textContent = counts.levels.slice(shown).map((_, i) => member(shown + i)).join("\n");
      more.appendChild(moreTip);
    }

    const state = [
      ...(counts.running ? [tt("folder.running", { p0: counts.running })] : []),
      ...(counts.disturbed ? [tt("folder.disturbed", { p0: counts.disturbed })] : []),
    ].join(" · ");
    text(state || tt("folder.idle"), { x: 10, y: 68, "font-size": 11, fill: quiet ? "var(--omp-text-dim)" : look.color });

    const tip = make("title", {});
    tip.textContent = [label, tt("folder.count", { p0: counts.total }), state, ...(wf.missingRoles ?? [])].filter(Boolean).join(" · ");
    g.appendChild(tip);
    g.addEventListener("pointerdown", (ev) => this.#onTilePointerDown(ev, id));
    g.addEventListener("dblclick", (ev) => {
      ev.stopPropagation();
      this.#enterFolder(wf.name);
    });
    return g;
  }

  // Die Kopfleiste wird bei jedem Neuzeichnen (Poll, SSE) neu aufgebaut. Das Suchfeld darin darf dabei weder den Fokus noch die
  // offene Trefferliste verlieren: Fokus und Cursor werden nach dem Aufbau wiederhergestellt.
  #renderBreadcrumb() {
    const input = this.#nodeSearchEl?.querySelector("input") ?? null;
    const hadFocus = !!input && document.activeElement === input;
    const sel: [number | null, number | null] = input ? [input.selectionStart, input.selectionEnd] : [null, null];
    this.#renderBreadcrumbInner();
    if (hadFocus && input && input.isConnected) {
      input.focus({ preventScroll: true });
      if (sel[0] !== null && sel[1] !== null) input.setSelectionRange(sel[0], sel[1]);
    }
  }

  #renderBreadcrumbInner() {
    this.#breadcrumbBar.replaceChildren();
    if (this.#toolbarExtra) this.#breadcrumbBar.appendChild(this.#toolbarExtra);

    // Bug 2: eigener Breadcrumb statt Gruppen-Pfad — der bearbeitete
    // Workflow ist keine B5-Gruppe (viele haben gar keine, s.
    // #workflowEditId-Doku), #scope bleibt dabei unverändert im
    // Hintergrund stehen, damit "Verlassen" exakt dorthin zurückkehrt.
    if (this.#workflowEditId) {
      const wf = this.#workflows.find((w) => w.id === this.#workflowEditId);
      const rootLink = document.createElement("a");
      rootLink.textContent = "Root";
      rootLink.href = "#";
      rootLink.style.color = "var(--omp-accent-cyan)";
      rootLink.addEventListener("click", (ev) => {
        ev.preventDefault();
        this.#exitWorkflowEditScope();
      });
      this.#breadcrumbBar.appendChild(rootLink);
      const sep = document.createElement("span");
      sep.textContent = "›";
      this.#breadcrumbBar.appendChild(sep);
      const isLive = !!wf && !this.#isIdleWorkflow(wf);
      const labelText = isLive
        ? tt("flow.010533", { p0: wf?.name ?? this.#workflowEditId })
        : tt("flow.f3e350", { p0: wf?.name ?? this.#workflowEditId });
      const groupPath = breadcrumbPath(this.#workflowGroupTree(), this.#wfScope);
      const crumb = (text: string, groupId: string | null) => {
        const link = document.createElement("a");
        link.textContent = text;
        link.href = "#";
        link.style.color = "var(--omp-accent-cyan)";
        link.addEventListener("click", (ev) => {
          ev.preventDefault();
          this.#enterWorkflowGroup(groupId);
        });
        return link;
      };
      if (groupPath.length === 0) {
        const label = document.createElement("span");
        label.textContent = labelText;
        this.#breadcrumbBar.appendChild(label);
      } else {
        this.#breadcrumbBar.appendChild(crumb(labelText, null));
        groupPath.forEach((g, i) => {
          const arrow = document.createElement("span");
          arrow.textContent = "›";
          if (i === groupPath.length - 1) {
            const here = document.createElement("span");
            here.setAttribute("data-role", "wfgroup-crumb");
            here.textContent = `▣ ${g.label}`;
            this.#breadcrumbBar.append(arrow, here);
          } else {
            this.#breadcrumbBar.append(arrow, crumb(`▣ ${g.label}`, g.id));
          }
        });
      }

      // Nutzerwunsch (2026-07-26): expliziter Speichern-Button statt
      // PUT bei jeder einzelnen Mutation (s. #saveWorkflowEditDraft-
      // Doku) — nur aktiv, wenn etwas ungespeichert ist
      // (#isDraftDirty() deckt beide Fälle ab: Entwurf-Abweichung beim
      // gestoppten/pausierten Workflow, neue Extra-Nodes beim
      // laufenden). Bei einem laufenden Workflow speichert der Button
      // den aktuellen LIVE-Stand (#saveRunningWorkflowFromLiveTopology)
      // statt eines Entwurfs — Positions-/Verbindungsänderungen
      // wirken dort ohnehin schon sofort, nur neue Nodes müssen noch
      // in der Definition verankert werden.
      // Nutzerfund 2026-08-14: fehlte hier komplett (Bug 3 hatte den
      // Button nur im freien Root-/Gruppen-Layout verdrahtet) — der
      // Bearbeiten-Modus ist aus Nutzersicht "auch nur eine Gruppe".
      // #autoArrange() erkennt #workflowEditId selbst und verzweigt in
      // #autoArrangeWorkflowEdit() (live vs. pausiert/Entwurf).
      const ifcBtn = document.createElement("button");
      ifcBtn.setAttribute("data-role", "workflow-interface-button");
      ifcBtn.textContent = tt("wfi.button");
      ifcBtn.title = tt("wfi.buttonTitle");
      ifcBtn.style.cssText = "margin-left:auto;font-size:var(--omp-font-size-xs);";
      ifcBtn.addEventListener("click", () => void this.#editWorkflowInterface());
      this.#breadcrumbBar.appendChild(ifcBtn);

      const arrangeBtn = document.createElement("button");
      arrangeBtn.textContent = tt("flow.arrangeOptimal");
      arrangeBtn.style.cssText = "font-size:var(--omp-font-size-xs);";
      arrangeBtn.title = tt("flow.arrangeOptimalTitle");
      arrangeBtn.addEventListener("click", () => this.#autoArrange());
      this.#breadcrumbBar.appendChild(arrangeBtn);

      const groupButton = (role: string, text: string, onClick: () => void) => {
        const b = document.createElement("button");
        b.setAttribute("data-role", role);
        b.textContent = text;
        b.style.cssText = "font-size:var(--omp-font-size-xs);";
        b.addEventListener("click", onClick);
        this.#breadcrumbBar.appendChild(b);
        return b;
      };
      groupButton("wfgroup-create", tt("wfgroup.create"), () => void this.#groupWorkflowSelection()).title = tt("wfgroup.createTitle");
      if (this.#wfScope !== null) {
        groupButton("wfgroup-rename", tt("folder.rename"), () => void this.#renameWorkflowGroup());
        groupButton("wfgroup-dissolve", tt("flow.5c618d"), () => this.#dissolveWorkflowGroup());
      }

      const dirty = this.#isDraftDirty();
      const saveBtn = document.createElement("button");
      saveBtn.textContent = isLive ? tt("flow.saveInWorkflow") : tt("flow.b97d23");
      if (dirty) saveBtn.className = "omp-btn-primary";
      saveBtn.style.cssText = "font-size:var(--omp-font-size-xs);";
      // Laufender Workflow: immer speicherbar. Einstellungen der Nodes (Muster, Keyer, Kanäle …) lassen sich nicht billig mit dem
      // gespeicherten Startzustand vergleichen; Speichern erfasst sie und pinnt sie als Startzustand.
      saveBtn.disabled = !dirty && !isLive;
      saveBtn.title = dirty ? "" : isLive ? tt("flow.save_live_state") : tt("flow.27e3d2");
      saveBtn.addEventListener("click", () => {
        if (isLive) this.#saveRunningWorkflowFromLiveTopology();
        else this.#saveWorkflowEditDraft();
      });
      this.#breadcrumbBar.appendChild(saveBtn);

      const exitBtn = document.createElement("button");
      exitBtn.textContent = tt("flow.82f357");
      exitBtn.style.cssText = "font-size:11px;cursor:pointer;";
      exitBtn.addEventListener("click", () => this.#exitWorkflowEditScope());
      this.#breadcrumbBar.appendChild(exitBtn);
      return;
    }

    const path = breadcrumbPath(this.#groupTree, this.#scope);
    this.#breadcrumbBar.appendChild(this.#breadcrumbLink("Root", null));
    if (this.#openFolder !== null) {
      const sep = document.createElement("span");
      sep.textContent = "›";
      const label = document.createElement("span");
      label.setAttribute("data-role", "folder-crumb");
      label.textContent = `▤ ${this.#folderTitle(this.#openFolder)}`;
      this.#breadcrumbBar.append(sep, label);
    }
    for (const group of path) {
      const sep = document.createElement("span");
      sep.textContent = "›";
      this.#breadcrumbBar.appendChild(sep);
      this.#breadcrumbBar.appendChild(this.#breadcrumbLink(group.label, group.id));
    }

    // Nutzerfund: `margin-left:8px` statt `auto` innerhalb einer Gruppe
    // ließ den Button bei kurzen Gruppen-/Workflow-Namen im Bereich der
    // Katalog-Palette (`left:0`, 160px breit) landen — Breadcrumb-Leiste
    // und Palette liegen beide bei `left:0`/`z-index:10`, die Palette
    // (später im DOM) deckt den Button dann optisch UND für Klicks ab.
    // Immer `auto`, unabhängig vom Scope — schiebt den Button (und die
    // beiden folgenden, nur innerhalb einer Gruppe sichtbaren Knöpfe)
    // zuverlässig an den rechten Rand, außerhalb der Palette-Spalte.
    this.#breadcrumbBar.appendChild(this.#buildNodeSearch());
    const fitBtn = document.createElement("button");
    fitBtn.textContent = tt("flow.05b4ea");
    fitBtn.style.cssText = "font-size:var(--omp-font-size-xs);";
    fitBtn.addEventListener("click", () => this.#fitAllToViewport());
    this.#breadcrumbBar.appendChild(fitBtn);

    const arrangeBtn = document.createElement("button");
    arrangeBtn.setAttribute("data-role", "arrange-optimal");
    arrangeBtn.textContent = tt("flow.arrangeOptimal");
    arrangeBtn.title = tt("flow.arrangeOptimalTitle");
    arrangeBtn.style.cssText = "font-size:var(--omp-font-size-xs);";
    arrangeBtn.addEventListener("click", () => this.#autoArrange());
    this.#breadcrumbBar.appendChild(arrangeBtn);
    if (this.#scope === null && !this.#workflowFilter) this.#appendFolderTools();

    // Kapitel 13 (docs/END-GOAL-FEATURES.md §13.3: "Umschaltbar:
    // Toolbar-Toggle 'Host-Ansicht'") — nur am Root sinnvoll, s.
    // #buildHostZoneLayer-Doku (Zonen bilden immer die GESAMTE
    // Root-Ebene ab, nicht den Inhalt einer B5-Gruppe).
    if (this.#scope === null && this.#openFolder === null) {
      const hostViewBtn = document.createElement("button");
      hostViewBtn.setAttribute("data-role", "host-view-toggle");
      const hostActive = this.#hostViewEnabled && this.#zoneMode === "host";
      hostViewBtn.textContent = hostActive ? tt("flow.981290") : tt("flow.7818c8");
      if (hostActive) hostViewBtn.className = "omp-btn-primary";
      hostViewBtn.style.cssText = "font-size:var(--omp-font-size-xs);";
      hostViewBtn.addEventListener("click", () => this.#chooseZoneView("host"));
      this.#breadcrumbBar.appendChild(hostViewBtn);
      // Domain-Ansicht (Kap. 103): immer anbieten, solange die Domain-Verwaltung erreichbar ist; ohne benannte Domain erklärt der
      // Hinweis, wie man eine anlegt (sonst wirkte die Funktion „verschwunden“).
      if (this.#domainsOk || this.#zoneMode === "domain") {
        const domainBtn = document.createElement("button");
        domainBtn.setAttribute("data-role", "domain-view-toggle");
        const domainActive = this.#hostViewEnabled && this.#zoneMode === "domain";
        domainBtn.textContent = domainActive ? tt("flow.domainView.on") : tt("flow.domainView.off");
        const noDomain = !hasNamedDomains(this.#domains) && !this.#workflows.some((wf) => wf.ownDomain) && !domainActive;
        domainBtn.title = noDomain ? tt("flow.domainView.noDomains") : tt("flow.domainView.hint");
        if (domainActive) domainBtn.className = "omp-btn-primary";
        domainBtn.style.cssText = "font-size:var(--omp-font-size-xs);" + (noDomain ? "opacity:.6;" : "");
        domainBtn.addEventListener("click", () => {
          if (noDomain) {
            this.#showToast(tt("flow.domainView.noDomains"));
            return;
          }
          this.#chooseZoneView("domain");
        });
        this.#breadcrumbBar.appendChild(domainBtn);
      }
    }

    // Die Ansicht-Umschalter gehören zusammen: beim Umbruch der Leiste wandern sie gemeinsam in die nächste Zeile.
    const views = [...this.#breadcrumbBar.querySelectorAll(':scope > [data-role="folder-show-running"], :scope > [data-role$="-view-toggle"]')];
    if (views.length > 1) {
      const together = document.createElement("span");
      together.setAttribute("data-role", "view-toggles");
      together.style.cssText = "display:flex;gap:var(--omp-space-2);flex-shrink:0;";
      views[0].before(together);
      together.append(...views);
    }

    if (this.#scope !== null) {
      const dissolveBtn = document.createElement("button");
      dissolveBtn.textContent = tt("flow.5c618d");
      dissolveBtn.style.cssText = "font-size:11px;cursor:pointer;";
      dissolveBtn.addEventListener("click", () => this.#dissolveCurrentGroup());
      this.#breadcrumbBar.appendChild(dissolveBtn);

      // Kapitel 12 Teil 2 (§12.3b): "die Brücke Editor ↔ Workflow" — eine
      // Gruppe (Regieplatz-Kandidat) als startbaren Workflow speichern.
      const saveAsWorkflowBtn = document.createElement("button");
      saveAsWorkflowBtn.textContent = tt("flow.1b8280");
      saveAsWorkflowBtn.style.cssText = "font-size:11px;cursor:pointer;";
      saveAsWorkflowBtn.addEventListener("click", () => this.#saveGroupAsWorkflow());
      this.#breadcrumbBar.appendChild(saveAsWorkflowBtn);
    }
  }

  // Manuelles Gegenstück zum Auto-Fit in #loadLayout (nur beim allerersten
  // Laden ohne gespeicherten Viewport): holt Kacheln zurück in den
  // sichtbaren Bereich, wenn sie z. B. nach vielen Sitzungen mit
  // verwaisten/neu hinzugekommenen Positionen (siehe #pruneStalePositions,
  // #assignMissingPositions) optisch außerhalb liegen — Nutzerfund: neu
  // per Instanz-Launcher gestartete Nodes waren im Graph vorhanden
  // (`/api/v1/graph`), aber im aktuellen Scroll-/Zoom-Zustand nicht
  // sichtbar. Fittet nur auf die im aktuellen Scope sichtbaren Kacheln,
  // nicht auf `#positions` insgesamt — sonst würde bei verschachtelten
  // Gruppen die Bounding-Box durch Kind-Positionen verzerrt, die auf
  // dieser Ebene gar nicht gerendert werden.
  #fitAllToViewport() {
    // Host-Ansicht am Root: über ALLE Zonen (Hosts) einpassen, nicht nur
    // auf die Kacheln der lokalen Zone — Bounding-Box = Lane-Rahmen.
    if (this.#hostViewEnabled && this.#scope === null && !this.#workflowEditId) {
      const tiles = this.#rootZoneTiles();
      const zones = this.#hostZones(tiles);
      const offsets = this.#laneOffsets(tiles);
      const last = zones[zones.length - 1];
      const rect = this.#svg.getBoundingClientRect();
      if (last && rect.width > 0 && rect.height > 0) {
        const minX = HOST_ZONE_MARGIN;
        const maxX = offsets.get(last.id)! + this.#laneWidth(last.id);
        let maxY = 0;
        for (const z of zones) {
          const b = this.#collapsedZoneIds.has(z.id)
            ? HOST_ZONE_HEADER_HEIGHT + HOST_ZONE_MARGIN * 2
            : this.#zoneContentBottom(z.id, tiles);
          maxY = Math.max(maxY, b);
        }
        // Die Breadcrumb-Leiste (mit „Alle einpassen“) liegt deckend über dem oberen Rand der Zeichenfläche: der Inhalt beginnt
        // darunter, sonst verschwinden die Host-Rahmen oben aus dem Bild.
        const pad = 24;
        const top = this.#fitInsetTop() + pad;
        const scale = Math.min(1, (rect.width - 2 * pad) / (maxX - minX), (rect.height - top - pad) / maxY);
        this.#viewport = {
          x: rect.width / 2 - ((minX + maxX) / 2) * scale,
          y: top,
          scale,
        };
        this.#applyViewportTransform();
        this.#saveLayout();
        return;
      }
    }
    const ids = this.#itemsAtScope();
    // Am Root stehen die kollabierten Workflow-Kacheln mit auf der Fläche — sie gehören zum Einpassen (ohne laufende Nodes
    // bestehen sie allein den ganzen Inhalt).
    const workflowIds = this.#scope === null && !this.#workflowEditId ? this.#visibleWorkflowTileIds().filter((id) => !!this.#positions[id]) : [];
    this.#viewport = this.#fitViewportToIds([...ids.nodeIds, ...ids.groupIds, ...workflowIds]);
    this.#applyViewportTransform();
    this.#saveLayout();
  }

  // Bug 3: "Auto-Anordnen"-Button — ordnet die Kacheln im aktuellen Scope
  // per arrangeByFlow() (geometry.ts) nach Signalfluss-Tiefe an, Quellen
  // links, Senken rechts. Nutzerfund 2026-08-14: der Button fehlte im
  // Bearbeiten-Modus eines Workflows (#workflowEditId) komplett — dessen
  // Kachel-Menge kommt NICHT über #itemsAtScope() (das kennt nur echte
  // B5-Gruppen/#scope, keine Workflow-Rollen), also eigener Zweig
  // #autoArrangeWorkflowEdit() statt des freien Root-/Gruppen-Layouts.
  // Ob eine Kachel ein Vorschaubild hat, kommt erst nach dem Zeichnen (previewUrl wird asynchron gelesen) und macht sie höher.
  // Wurde mit den alten Höhen angeordnet, überlappen die Kacheln danach und rutschen aus dem Bild: nach dem Anordnen einmal
  // wiederholen, sobald alle Abfragen beantwortet sind (höchstens 15 s lang).
  #reArrangeUntil = 0;
  #autoArrange(again = false) {
    if (!again) this.#reArrangeUntil = Date.now() + 15_000;
    if (this.#workflowEditId) {
      this.#autoArrangeWorkflowEdit();
      return;
    }
    // Zonenansicht (Host/Domain): je Zone für sich anordnen — der freie Flussplan über die ganze Fläche kennt weder die
    // Lanes noch die Workflow-Bänder und ließ Kacheln übereinander und auf Zonenrändern landen.
    if (this.#hostViewEnabled && this.#scope === null) {
      this.#autoArrangeZones(); // Host- wie Domain-Ansicht: je Lane nach Signalfluss, ohne Lücken
      return;
    }
    const ids = this.#itemsAtScope();
    const tileIds = [...ids.nodeIds, ...ids.groupIds];
    // Am Root stehen die kollabierten Workflow-Kacheln mit auf der Fläche: ohne sie in der Rechnung liegen Nodes darauf.
    // Reihenfolge im Raster: Ordner, gestörte, laufende, gestoppte Workflows, dann Nodes.
    const rank = (wf: WorkflowSummary) => arrangeRank(wf, !!wf.folderCounts);
    const workflows = this.#scope === null
      ? this.#workflowsInScope().sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name))
      : [];
    const workflowIds = workflows.map((wf) => workflowTileId(wf.id));
    if (tileIds.length === 0 && workflowIds.length === 0) return;
    const nodes: ArrangeNode[] = [
      ...workflowIds.map((id) => ({ id, width: NODE_WIDTH, height: this.#workflowTileHeightById(id) })),
      ...tileIds.map((id) => ({
        id,
        width: NODE_WIDTH,
        height: this.#tileHeightById.get(id) ?? nodeHeight(0, 0),
      })),
    ];
    const edges = [...this.#edgesAmongTiles(new Set(tileIds)), ...this.#interfaceTileEdges()];
    this.#applyAutoArrange([...workflowIds, ...tileIds], nodes, edges);
  }

  // Auto-Anordnen in der Zonenansicht: jede Zone für sich. Verbundene Kacheln stehen nebeneinander in Flussrichtung (Quellen
  // links, je Verarbeitungsstufe eine Spalte), mit Platz für die Reiter über jeder Kachel und unterhalb des Workflow-Bandes der
  // Zone. Unverbundene folgen darunter als Raster (bis vier Spalten); die Zone wird dafür bei Bedarf breiter.
  #autoArrangeZones() {
    const tiles = this.#rootZoneTiles();
    const linked = new Set(this.#edgesAmongTiles(new Set(tiles.map((t) => t.id))).flatMap((e) => e.from === e.to ? [] : [e.from, e.to]));
    const inZone = (zoneId: string) => tiles.filter((t) => this.#zoneIdForTile(t) === zoneId);
    const columnsWidth = (n: number) => n * NODE_WIDTH + (n - 1) * WORKFLOW_BAND_COLUMN_GAP;
    const looseColumns = new Map<string, number>();
    const heightOf = (t: TileSpec) => this.#tileHeightById.get(t.id) ?? nodeHeight(t.inputs.length, t.outputs.length);
    // Verbundene Kacheln einer Zone, je Verarbeitungsstufe eine Spalte (Stufen ohne Kachel dieser Zone entfallen).
    const stages = (members: TileSpec[]): TileSpec[][] => {
      const own = members.filter((t) => linked.has(t.id));
      const flow = arrangeByFlow(own.map((t) => ({ id: t.id, width: NODE_WIDTH, height: heightOf(t) })), this.#edgesAmongTiles(new Set(own.map((t) => t.id))));
      return [...new Set(own.map((t) => flow[t.id].x))].sort((a, b) => a - b).map((x) =>
        own.filter((t) => flow[t.id].x === x).sort((a, b) =>
          (this.#zoneMode === "domain" ? this.#hostLabelForTileId(a.id).localeCompare(this.#hostLabelForTileId(b.id)) : 0) ||
          a.id.localeCompare(b.id)
        )
      );
    };
    const stagesWidth = (n: number) => n * NODE_WIDTH + (n - 1) * ZONE_STAGE_GAP;
    // Zonen mit vielen Workflows oder unverbundenen Kacheln so weit verbreitern, dass es mehrspaltig wird (nie schmaler als gewählt).
    for (const zone of this.#hostZones(tiles)) {
      const loose = inZone(zone.id).filter((t) => !linked.has(t.id)).length;
      const fitting = Math.floor((this.#laneWidth(zone.id) - 2 * ZONE_GRID_PAD + WORKFLOW_BAND_COLUMN_GAP) / (NODE_WIDTH + WORKFLOW_BAND_COLUMN_GAP));
      const grid = Math.max(1, Math.min(loose, Math.max(fitting, Math.min(4, Math.ceil(Math.sqrt(loose))))));
      looseColumns.set(zone.id, grid);
      const workflows = Math.min(4, Math.round(Math.sqrt(this.#workflowsForZone(zone.id).length)));
      const needed = Math.max(
        workflows > 1 ? columnsWidth(workflows) + 2 * WORKFLOW_BAND_PAD : 0,
        grid > 1 ? columnsWidth(grid) + 2 * ZONE_GRID_PAD : 0,
        stages(inZone(zone.id)).length > 1 ? stagesWidth(stages(inZone(zone.id)).length) + 2 * ZONE_GRID_PAD : 0,
      );
      if (needed > this.#laneWidth(zone.id)) this.#hostZoneWidths = { ...this.#hostZoneWidths, [zone.id]: needed };
    }
    const offsets = this.#laneOffsets(tiles);
    const rowGap = HOST_ZONE_TILE_GAP;
    for (const zone of this.#hostZones(tiles)) {
      const laneX = offsets.get(zone.id);
      if (laneX === undefined) continue;
      const members = inZone(zone.id);
      if (members.length === 0) continue;
      const place = (id: string, pos: Point) => {
        this.#positions[id] = pos;
        this.#hostViewPositions[id] = pos;
      };
      const top = HOST_ZONE_HEADER_HEIGHT + HOST_ZONE_MARGIN + this.#zoneTopInset(zone.id) + 16;
      let y = top;
      const columns = stages(members);
      const flowX = laneX + Math.max(WORKFLOW_BAND_PAD, Math.floor((this.#laneWidth(zone.id) - stagesWidth(Math.max(1, columns.length))) / 2));
      columns.forEach((column, i) => {
        let columnY = top;
        for (const t of column) {
          place(t.id, { x: flowX + i * (NODE_WIDTH + ZONE_STAGE_GAP), y: columnY });
          columnY += heightOf(t) + rowGap;
        }
        y = Math.max(y, columnY);
      });
      const loose = members.filter((t) => !linked.has(t.id)).sort((a, b) =>
        (this.#zoneMode === "domain" ? this.#hostLabelForTileId(a.id).localeCompare(this.#hostLabelForTileId(b.id)) : 0) ||
        a.id.localeCompare(b.id)
      );
      const grid = bandLayout(loose.map(heightOf), columnsWidth(looseColumns.get(zone.id) ?? 1), NODE_WIDTH, WORKFLOW_BAND_COLUMN_GAP, rowGap);
      const gridX = laneX + Math.max(WORKFLOW_BAND_PAD, Math.floor((this.#laneWidth(zone.id) - grid.width) / 2));
      loose.forEach((t, i) => place(t.id, { x: gridX + grid.offsets[i].x, y: y + grid.offsets[i].y }));
    }
    // Workflow-Kacheln und Bänder ordnet #arrangeIntoLanes selbst; hier nur die Reste (Gemerkte) abgleichen.
    this.#arrangeIntoLanes(tiles);
    this.#render();
    this.#fitAllToViewport();
    this.#saveLayout();
  }

  // Zwei Fälle, je nachdem ob der bearbeitete Workflow gerade läuft oder
  // pausiert/gestoppt ist (s. #renderBreadcrumb "Bearbeiten (live)"-
  // Unterscheidung über #isIdleWorkflow):
  // - Live (#renderRunningWorkflowScope): echte Graph-Nodes/-Ports, exakt
  //   dieselbe Kanten-Übersetzung wie im freien Layout oben, nur auf die
  //   Workflow-Mitglieder eingeschränkt.
  // - Pausiert/Entwurf (#renderWorkflowEditScope): synthetische
  //   Platzhalter-Kacheln (pausedPlaceholderId) ohne echte Ports, Kanten
  //   kommen direkt aus draft.connections (Rollenname-basiert), nicht aus
  //   #graph.edges/#portLocation.
  #autoArrangeWorkflowEdit() {
    const workflowId = this.#workflowEditId;
    const wf = workflowId ? this.#workflows.find((w) => w.id === workflowId) : undefined;
    if (!workflowId || !wf) return;

    // Angeordnet wird die gezeichnete Ebene.
    const tileIds = this.#workflowLevelTileIds();
    if (tileIds.length === 0) return;
    const nodes: ArrangeNode[] = tileIds.map((id) => ({
      id,
      width: NODE_WIDTH,
      height: this.#tileHeightById.get(id) ?? MIN_BODY_HEIGHT + HEADER_HEIGHT,
    }));
    if (!this.#isIdleWorkflow(wf)) {
      this.#applyAutoArrange(tileIds, nodes, this.#edgesAmongTiles(new Set(tileIds)));
      return;
    }
    const tree = this.#workflowGroupTree();
    const tileOf = (role: string): string => {
      const t = tileForRole(tree, this.#wfScope, role);
      return t === null ? "" : t === "" ? pausedPlaceholderId(workflowId, role) : workflowGroupTileId(workflowId, t);
    };
    const edges: ArrangeEdge[] = (this.#workflowEditDraft?.connections ?? []).map((c) => ({ from: tileOf(c.fromRole), to: tileOf(c.toRole) }));
    this.#applyAutoArrange(tileIds, nodes, edges);
  }

  // Übersetzt #graph.edges (fromSender/toReceiver-Port-IDs) in
  // Kachel-zu-Kachel-Kanten über #portLocation — nur Kanten, deren BEIDE
  // Enden in `tileIdSet` sichtbar sind, zählen (dieselbe Einschränkung
  // wie z. B. #renderEdge), sonst würde eine Kante zu einer aktuell nicht
  // gerenderten Kachel (anderer Scope) die Ebenen-Berechnung verfälschen.
  #edgesAmongTiles(tileIdSet: Set<string>): ArrangeEdge[] {
    const edges: ArrangeEdge[] = [];
    for (const edge of this.#graph.edges) {
      const fromLoc = this.#portLocation.get(edge.fromSender);
      const toLoc = this.#portLocation.get(edge.toReceiver);
      if (!fromLoc || !toLoc) continue;
      if (!tileIdSet.has(fromLoc.tileId) || !tileIdSet.has(toLoc.tileId)) continue;
      edges.push({ from: fromLoc.tileId, to: toLoc.tileId });
    }
    return edges;
  }

  // Gemeinsamer Abschluss aller drei #autoArrange*-Zweige: Layout
  // berechnen, Positionen übernehmen, Viewport drauf einpassen,
  // rendern, speichern.
  #applyAutoArrange(tileIds: string[], nodes: ArrangeNode[], edges: ArrangeEdge[]) {
    const rect = this.#svg.getBoundingClientRect();
    const arranged = arrangeOptimal(nodes, edges, rect.height > 0 ? rect.width / rect.height : 16 / 9);
    for (const [id, pos] of Object.entries(arranged)) {
      this.#positions[id] = pos;
    }
    this.#viewport = this.#fitViewportToIds(tileIds);
    this.#applyViewportTransform();
    this.#render();
    this.#saveLayout();
  }

  #breadcrumbLink(label: string, scopeGroupId: string | null): HTMLAnchorElement {
    const link = document.createElement("a");
    link.textContent = label;
    link.href = "#";
    link.style.color = "var(--omp-accent-cyan)";
    link.addEventListener("click", (ev) => {
      ev.preventDefault();
      this.#enterScope(scopeGroupId);
    });
    return link;
  }

  // Node-Suche in der Kopfleiste: Treffer aus allen Gruppen; Auswahl wechselt in die Gruppe des Nodes,
  // markiert ihn und zentriert die Ansicht darauf. Das Element bleibt über Neuzeichnen erhalten (Fokus/Text).
  #nodeSearchEl?: HTMLElement;
  #nodeSearchQuery = "";

  #buildNodeSearch(): HTMLElement {
    if (this.#nodeSearchEl) {
      const old = this.#nodeSearchEl.querySelector("input");
      if (old && old.value !== this.#nodeSearchQuery) old.value = this.#nodeSearchQuery;
      return this.#nodeSearchEl;
    }
    const wrap = document.createElement("span");
    wrap.setAttribute("data-role", "node-search");
    wrap.style.cssText = "position:relative;margin-left:auto;display:inline-block;";
    const input = document.createElement("input");
    input.type = "search";
    input.className = "omp-search-input";
    input.setAttribute("data-role", "node-search-input");
    input.placeholder = tt("flow.nodeSearch.placeholder");
    input.title = tt("flow.nodeSearch.title");
    input.setAttribute("aria-label", tt("flow.nodeSearch.title"));
    input.style.cssText = "width:200px;font-size:var(--omp-font-size-xs);box-sizing:border-box;";
    const list = document.createElement("div");
    list.setAttribute("data-role", "node-search-results");
    list.className = "omp-popover";
    list.style.cssText = "position:absolute;right:0;top:100%;min-width:260px;max-height:320px;overflow-y:auto;display:none;z-index:40;padding:4px 0;";
    let active = -1;
    let hits: ReturnType<typeof searchNodes> = [];
    const close = () => {
      list.style.display = "none";
      active = -1;
    };
    const paint = () => {
      list.replaceChildren();
      if (this.#nodeSearchQuery.trim() === "") return close();
      if (hits.length === 0) {
        const none = document.createElement("div");
        none.textContent = tt("flow.nodeSearch.none");
        none.style.cssText = "padding:6px 12px;color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);";
        list.appendChild(none);
      }
      hits.forEach((h, i) => {
        const row = document.createElement("div");
        row.setAttribute("data-node-id", h.id);
        row.style.cssText = "padding:5px 12px;cursor:pointer;font-size:var(--omp-font-size-xs);" + (i === active ? "background:var(--omp-surface-raised);" : "");
        const name = document.createElement("div");
        name.textContent = h.label;
        row.appendChild(name);
        if (h.groupPath) {
          const sub = document.createElement("div");
          sub.textContent = h.groupPath;
          sub.style.cssText = "color:var(--omp-text-dim);font-size:10px;";
          row.appendChild(sub);
        }
        row.addEventListener("pointerdown", (ev) => {
          ev.preventDefault(); // Fokus im Eingabefeld behalten, bis die Auswahl ausgeführt ist
          pick(i);
        });
        list.appendChild(row);
      });
      list.style.display = "block";
    };
    const pick = (i: number) => {
      const h = hits[i];
      if (!h) return;
      close();
      this.#revealNode(h.id, h.groupId);
    };
    input.addEventListener("input", () => {
      this.#nodeSearchQuery = input.value;
      hits = searchNodes(this.#graph.nodes, this.#groupTree, input.value);
      active = hits.length > 0 ? 0 : -1;
      paint();
    });
    input.addEventListener("keydown", (ev) => {
      if (ev.key === "ArrowDown" || ev.key === "ArrowUp") {
        if (hits.length === 0) return;
        ev.preventDefault();
        active = (active + (ev.key === "ArrowDown" ? 1 : -1) + hits.length) % hits.length;
        paint();
      } else if (ev.key === "Enter") {
        ev.preventDefault();
        pick(Math.max(active, 0));
      } else if (ev.key === "Escape") {
        input.value = "";
        this.#nodeSearchQuery = "";
        hits = [];
        close();
      }
    });
    // Verzögert und nur, wenn der Fokus wirklich woanders ist: beim Umhängen der Kopfleiste (Neuzeichnen) kommt der Fokus sofort zurück.
    input.addEventListener("blur", () => setTimeout(() => { if (document.activeElement !== input) close(); }, 150));
    input.addEventListener("focus", () => {
      if (input.value.trim() !== "") {
        hits = searchNodes(this.#graph.nodes, this.#groupTree, input.value);
        paint();
      }
    });
    wrap.append(input, list);
    this.#nodeSearchEl = wrap;
    return wrap;
  }

  // Zeigt einen Node: in seine Gruppe wechseln, auswählen, Ansicht darauf zentrieren (Zoom bleibt).
  async #revealNode(nodeId: string, groupId: string | null) {
    if (this.#workflowEditId) await this.#exitWorkflowEditScope();
    this.#leaveFolder(false);
    if (this.#scope !== groupId) this.#enterScope(groupId);
    else this.#assignMissingPositions();
    const pos = this.#positions[nodeId];
    const visible = this.#buildTilesAtScope().some((t) => t.id === nodeId);
    if (!pos || !visible) {
      const label = this.#graph.nodes.find((n) => n.id === nodeId)?.label ?? nodeId;
      showToast(tt("flow.nodeSearch.hidden", { p0: label }));
      return;
    }
    const rect = this.#svg.getBoundingClientRect();
    const height = this.#tileHeightById.get(nodeId) ?? nodeHeight(0, 0);
    const scale = this.#viewport.scale;
    this.#selectedIds = new Set([nodeId]);
    this.#selectedEdgeId = null;
    this.#viewport = {
      scale,
      x: rect.width / 2 - (pos.x + NODE_WIDTH / 2) * scale,
      y: rect.height / 2 - (pos.y + height / 2) * scale,
    };
    this.#render();
    this.#saveLayout();
  }

  // Verbindungen über Workflow-Schnittstellen als Kanten zwischen den Kacheln (fürs Anordnen).
  #interfaceTileEdges(): ArrangeEdge[] {
    const tileOfPort = new Map<string, string>();
    for (const [wfId, ifc] of this.#workflowInterfaces) {
      for (const port of [...ifc.outputs, ...ifc.inputs]) {
        for (const m of port.members) if (m.portId) tileOfPort.set(m.portId, workflowTileId(wfId));
      }
    }
    return this.#graph.edges.flatMap((e) => {
      const from = tileOfPort.get(e.fromSender) ?? this.#portLocation.get(e.fromSender)?.tileId;
      const to = tileOfPort.get(e.toReceiver) ?? this.#portLocation.get(e.toReceiver)?.tileId;
      return from && to ? [{ from, to }] : [];
    });
  }

  #enterFolder(name: string) {
    if (this.#openFolder !== null || this.#scope !== null) return;
    this.#folderStash = { positions: this.#positions, viewport: this.#viewport, hostViewEnabled: this.#hostViewEnabled };
    this.#openFolder = name;
    this.#positions = { ...this.#folderPositions[this.#folderKey(name)] };
    this.#hostViewEnabled = false;
    this.#selectedIds = new Set();
    this.#selectedEdgeId = null;
    if (Object.keys(this.#positions).length === 0) {
      this.#autoArrange();
      return;
    }
    this.#assignMissingPositions(false);
    this.#render();
    this.#fitAllToViewport();
  }

  #leaveFolder(render = true) {
    const stash = this.#folderStash;
    if (!stash || this.#openFolder === null) return;
    this.#folderPositions[this.#folderKey(this.#openFolder)] = this.#positions;
    this.#openFolder = null;
    this.#folderStash = null;
    this.#positions = stash.positions;
    this.#viewport = stash.viewport;
    this.#hostViewEnabled = stash.hostViewEnabled;
    this.#applyViewportTransform();
    this.#assignMissingPositions(false);
    if (this.#hostViewEnabled) this.#arrangeIntoLanes(this.#rootZoneTiles());
    this.#saveLayout();
    if (render) this.#render();
  }

  #appendFolderTools() {
    const button = (role: string, label: string, onClick: () => void) => {
      const b = document.createElement("button");
      b.setAttribute("data-role", role);
      b.textContent = label;
      b.style.cssText = "font-size:var(--omp-font-size-xs);";
      b.addEventListener("click", onClick);
      this.#breadcrumbBar.appendChild(b);
    };
    const byCategory = this.#folderSource === "category";
    if (this.#openFolder === null) {
      const select = document.createElement("select");
      select.setAttribute("data-role", "folder-source");
      select.title = tt("folder.sourceTitle");
      select.style.cssText = "font-size:var(--omp-font-size-xs);";
      select.append(new Option(tt("folder.sourceFolder"), "folder"), new Option(tt("folder.sourceCategory"), "category"));
      select.value = this.#folderSource;
      select.addEventListener("change", () => void this.#setFolderSource(select.value === "category" ? "category" : "folder"));
      this.#breadcrumbBar.appendChild(select);
    }
    button("folder-manage", tt(byCategory ? "category.assign" : "folder.manage"), () => void this.#manageFolders());
    if (byCategory) button("category-manage", tt("category.manage"), () => void this.#manageCategories());
    if (this.#openFolder !== null) {
      button("folder-rename", tt("folder.rename"), () => void this.#renameFolder());
      button("folder-dissolve", tt("folder.dissolve"), () => void this.#dissolveFolder());
      button("folder-leave", tt("folder.leave"), () => this.#leaveFolder());
    } else if (folderNames(this.#workflows, (wf) => this.#groupOf(wf)).length > 0) {
      // Umschalter im selben Stil wie „Host-Ansicht“/„Domain-Ansicht“: Text nennt den Zustand, aktiv = Primärfarbe.
      const toggle = document.createElement("button");
      toggle.setAttribute("data-role", "folder-show-running");
      toggle.textContent = tt(this.#showRunningInRoot ? "folder.showRunning.on" : "folder.showRunning.off");
      if (this.#showRunningInRoot) toggle.className = "omp-btn-primary";
      toggle.style.cssText = "font-size:var(--omp-font-size-xs);";
      toggle.addEventListener("click", () => {
        this.#showRunningInRoot = !this.#showRunningInRoot;
        this.#assignMissingPositions(false);
        if (this.#hostViewEnabled) this.#arrangeIntoLanes(this.#rootZoneTiles());
        this.#render();
        this.#saveLayout();
      });
      this.#breadcrumbBar.appendChild(toggle);
    }
  }

  async #setFolderSource(source: FolderSource) {
    this.#folderSource = source;
    if (source === "category") this.#categories = await fetchCategories();
    this.#assignMissingPositions(false);
    if (this.#hostViewEnabled) this.#arrangeIntoLanes(this.#rootZoneTiles());
    this.#render();
    this.#saveLayout();
  }

  #allCategories(): string[] {
    return allCategories(this.#categories, this.#workflows.map((wf) => wf.definition.category));
  }

  async #manageFolders() {
    const byCategory = this.#folderSource === "category";
    const changes = await openFolderDialog(
      this.#workflows.map((wf) => ({ id: wf.id, name: wf.name, folder: this.#folderTitle(this.#groupOf(wf) ?? "") })),
      (byCategory ? this.#allCategories() : folderNames(this.#workflows)).map((n) => this.#folderTitle(n)),
      byCategory,
    );
    if (!changes) return;
    // Eingetippte Anzeigenamen mitgelieferter Kategorien zurück auf ihren Wert.
    const value = new Map(byCategory ? this.#allCategories().map((c) => [categoryLabel(c), c]) : []);
    await this.#assignFolders(Object.fromEntries(Object.entries(changes).map(([id, name]) => [id, value.get(name) ?? name])));
  }

  async #manageCategories() {
    const plan = await openCategoryDialog(this.#allCategories(), (c) => this.#workflows.filter((wf) => wf.definition.category === c).length);
    if (!plan) return;
    const open = this.#openFolder;
    this.#leaveFolder(false);
    if (await this.#changeCategories(plan)) {
      const next = open === null ? "" : plan.renames[open] ?? open;
      if (next && this.#workflows.some((wf) => wf.definition.category === next)) this.#enterFolder(next);
      else this.#render();
    }
  }

  async #renameFolder() {
    const old = this.#openFolder;
    if (old === null) return;
    const title = this.#folderTitle(old);
    const name = (await promptDialog(tt("folder.renamePrompt"), { initial: title, okLabel: tt("kit.ok") }))?.trim();
    if (!name || name === title) return;
    const merged = this.#workflows.some((wf) => this.#groupOf(wf) === name);
    const oldKey = this.#folderKey(old);
    this.#leaveFolder(false);
    if (this.#folderSource === "category") {
      const categories = [...new Set(this.#allCategories().map((c) => (c === old ? name : c)))];
      if (!(await this.#changeCategories({ categories, renames: { [old]: name } }))) return;
    } else {
      const members = this.#workflows.filter((wf) => wf.folder === old);
      if (!(await this.#assignFolders(Object.fromEntries(members.map((wf) => [wf.id, name]))))) return;
    }
    if (!merged && this.#folderPositions[oldKey]) this.#folderPositions[this.#folderKey(name)] = this.#folderPositions[oldKey];
    delete this.#folderPositions[oldKey];
    this.#enterFolder(name);
  }

  async #dissolveFolder() {
    const name = this.#openFolder;
    if (name === null) return;
    const message = tt(this.#folderSource === "category" ? "category.dissolveConfirm" : "folder.dissolveConfirm", { p0: this.#folderTitle(name) });
    if (!(await confirmDialog(message, { confirmLabel: tt("folder.dissolve") }))) return;
    const members = this.#workflows.filter((wf) => this.#groupOf(wf) === name);
    const key = this.#folderKey(name);
    this.#leaveFolder(false);
    if (await this.#assignFolders(Object.fromEntries(members.map((wf) => [wf.id, ""])))) delete this.#folderPositions[key];
  }

  async #changeCategories(change: Parameters<typeof saveCategories>[0]): Promise<boolean> {
    try {
      await saveCategories(change);
    } catch (err) {
      this.#showToast(tt("folder.saveFailed", { p0: err instanceof Error ? err.message : String(err) }));
      return false;
    }
    await this.#queueFetchAndRender();
    return true;
  }

  #dropOnFolder(tileId: string) {
    const workflowId = workflowIdFromTileId(tileId);
    if (workflowId === null || workflowId.startsWith(FOLDER_PREFIX) || this.#openFolder !== null) return;
    const pos = this.#positions[tileId];
    if (!pos) return;
    const centre = { x: pos.x + NODE_WIDTH / 2, y: pos.y + this.#workflowTileHeightById(tileId) / 2 };
    const target = this.#workflowsInScope().find((entry) => {
      const at = this.#positions[workflowTileId(entry.id)];
      return !!entry.folderCounts && !!at && centre.x >= at.x && centre.x <= at.x + NODE_WIDTH &&
        centre.y >= at.y && centre.y <= at.y + workflowTileHeight(entry);
    });
    if (target) void this.#assignFolders({ [workflowId]: target.name });
  }

  async #assignFolders(assignments: Record<string, string>): Promise<boolean> {
    if (Object.keys(assignments).length === 0) return true;
    // Auf der neuen Ebene bekommen die verschobenen Workflows einen freien Platz.
    for (const id of Object.keys(assignments)) delete (this.#folderStash?.positions ?? this.#positions)[workflowTileId(id)];
    if (this.#folderSource === "category") return await this.#changeCategories({ assignments });
    try {
      const res = await apiFetch("/api/v1/workflow-folders", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ assignments }),
      });
      if (!res.ok) throw new Error(`${res.status} ${await res.text()}`);
    } catch (err) {
      this.#showToast(tt("folder.saveFailed", { p0: err instanceof Error ? err.message : String(err) }));
      return false;
    }
    await this.#queueFetchAndRender();
    return true;
  }

  #resetWorkflowGroups() {
    this.#wfScope = null;
    this.#liveGroups = null;
    this.#extraNodeScope = new Map();
  }

  #workflowGroups(): RoleGroup[] {
    const wf = this.#workflows.find((w) => w.id === this.#workflowEditId);
    if (this.#workflowEditDraft) return this.#workflowEditDraft.groups ?? [];
    return this.#liveGroups ?? wf?.definition.groups ?? [];
  }

  // Die geöffnete Gruppe kann anderswo entfernt worden sein: dann gilt die oberste Ebene.
  #workflowGroupTree(): GroupTree {
    const tree = toTree(this.#workflowGroups());
    if (this.#wfScope !== null && !tree.groups[this.#wfScope]) this.#wfScope = null;
    return tree;
  }

  #setWorkflowGroups(groups: RoleGroup[]) {
    if (this.#workflowEditDraft) {
      const { groups: _old, ...rest } = this.#workflowEditDraft;
      this.#workflowEditDraft = { ...rest, ...withGroups(groups) } as WorkflowDefinition;
    } else {
      this.#liveGroups = groups;
    }
  }

  // Gezeichnete Kacheln der Workflow-Ebene (Rollen, Nodes, Gruppen).
  #workflowLevelTileIds(): string[] {
    const found = this.#viewportGroup.querySelectorAll('[data-role="node"], [data-role="group-tile"], [data-role="workflow-edit-role"]');
    const workflowId = this.#workflowEditId ?? "";
    return [...found].map((el) => el.getAttribute("data-id") ?? pausedPlaceholderId(workflowId, el.getAttribute("data-role-name") ?? ""));
  }

  #allWorkflowGroupTileIds(): string[] {
    const ids = this.#workflows.flatMap((wf) => (wf.definition.groups ?? []).map((g) => workflowGroupTileId(wf.id, g.id)));
    const editing = this.#workflowEditId;
    return editing ? [...ids, ...this.#workflowGroups().map((g) => workflowGroupTileId(editing, g.id))] : ids;
  }

  #enterWorkflowGroup(groupId: string | null) {
    this.#rememberLevel();
    this.#levelReady = null;
    this.#wfScope = groupId;
    this.#selectedIds = new Set();
    this.#selectedEdgeId = null;
    this.#render();
    this.#openLevel();
  }

  async #groupWorkflowSelection() {
    const workflowId = this.#workflowEditId;
    const wf = this.#workflows.find((w) => w.id === workflowId);
    if (!workflowId || !wf) return;
    // Auswahl → Rollen und Untergruppen dieser Ebene; ein noch nicht gespeicherter Node hat keine Rolle.
    const roleByTile = new Map<string, string>(
      this.#workflowEditDraft
        ? this.#workflowEditDraft.roles.map((r) => [pausedPlaceholderId(workflowId, r.name), r.name])
        : Object.entries(wf.runtime ?? {}).flatMap(([name, rt]) => (rt.nodeId ? [[rt.nodeId, name] as [string, string]] : [])),
    );
    const roles = [...this.#selectedIds].flatMap((id) => roleByTile.get(id) ?? []);
    const groupIds = [...this.#selectedIds].flatMap((id) => workflowGroupIdFromTileId(id) ?? []);
    if (roles.length + groupIds.length < 2) {
      this.#showToast(tt(roles.length + groupIds.length < this.#selectedIds.size ? "wfgroup.unsaved" : "wfgroup.selectTwo"));
      return;
    }
    const label = (await promptDialog(tt("flow.566f18"), { initial: tt("flow.14466a"), okLabel: tt("kit.ok") }))?.trim();
    if (!label) return;

    const groupId = randomId();
    const tree = createGroup(this.#workflowGroupTree(), groupId, label.slice(0, 60), this.#wfScope, roles, groupIds);
    const points = [...this.#selectedIds].map((id) => this.#positions[id]).filter((p): p is Point => !!p);
    if (points.length > 0) {
      this.#positions[workflowGroupTileId(workflowId, groupId)] = {
        x: points.reduce((sum, p) => sum + p.x, 0) / points.length,
        y: points.reduce((sum, p) => sum + p.y, 0) / points.length,
      };
    }
    this.#setWorkflowGroups(fromTree(tree));
    this.#selectedIds = new Set();
    this.#render();
    this.#saveLayout();
  }

  async #renameWorkflowGroup() {
    const id = this.#wfScope;
    const group = id === null ? undefined : this.#workflowGroups().find((g) => g.id === id);
    if (!group) return;
    const name = (await promptDialog(tt("flow.566f18"), { initial: group.name, okLabel: tt("kit.ok") }))?.trim();
    if (!name || name === group.name) return;
    this.#setWorkflowGroups(this.#workflowGroups().map((g) => (g.id === group.id ? { ...g, name: name.slice(0, 60) } : g)));
    this.#render();
  }

  #dissolveWorkflowGroup() {
    const id = this.#wfScope;
    if (id === null) return;
    const tree = this.#workflowGroupTree();
    const parent = tree.groups[id]?.parentId ?? null;
    this.#setWorkflowGroups(fromTree(dissolveGroup(tree, id)));
    this.#enterWorkflowGroup(parent);
  }

  // Untergruppen einer Root-Gruppe als Workflow-Gruppen ("Als Workflow speichern").
  #subGroupsAsRoleGroups(rootId: string, roleNameByNodeId: Map<string, string>): RoleGroup[] {
    const out: RoleGroup[] = [];
    const walk = (parentId: string) => {
      for (const childId of this.#groupTree.groups[parentId]?.groupIds ?? []) {
        const child = this.#groupTree.groups[childId];
        if (!child) continue;
        out.push({
          id: child.id,
          name: child.label,
          ...(parentId === rootId ? {} : { parent: parentId }),
          roles: child.nodeIds.flatMap((n) => roleNameByNodeId.get(n) ?? []),
        });
        walk(childId);
      }
    };
    walk(rootId);
    return out;
  }

  #enterScope(groupId: string | null) {
    this.#rememberLevel();
    this.#levelReady = null;
    this.#leaveFolder(false);
    this.#scope = groupId;
    this.#selectedIds = new Set();
    this.#selectedEdgeId = null;
    this.#assignMissingPositions();
    this.#render();
    // Gruppen: angeordnet bzw. wiederhergestellt; der oberste Plan behält seine von Hand gewählte Ordnung.
    this.#openLevel();
    this.#saveLayout();
  }

  #dissolveCurrentGroup() {
    if (this.#scope === null) return;
    const parent = this.#groupTree.groups[this.#scope]?.parentId ?? null;
    this.#groupTree = dissolveGroup(this.#groupTree, this.#scope);
    this.#scope = parent;
    this.#selectedIds = new Set();
    this.#saveLayout();
    this.#render();
  }

  async #groupSelection() {
    if (this.#workflowEditId) return await this.#groupWorkflowSelection();
    const label = await promptDialog(tt("flow.566f18"), { initial: tt("flow.14466a"), okLabel: tt("kit.ok") });
    if (!label) return;

    const items = this.#itemsAtScope();
    const memberNodeIds = items.nodeIds.filter((id) => this.#selectedIds.has(id));
    const memberGroupIds = items.groupIds.filter((id) => this.#selectedIds.has(id));
    if (memberNodeIds.length + memberGroupIds.length < 2) return;

    const newGroupId = randomId();
    this.#groupTree = createGroup(this.#groupTree, newGroupId, label, this.#scope, memberNodeIds, memberGroupIds);

    const memberPositions = [...memberNodeIds, ...memberGroupIds]
      .map((id) => this.#positions[id])
      .filter((p): p is Point => !!p);
    if (memberPositions.length > 0) {
      this.#positions[newGroupId] = {
        x: memberPositions.reduce((s, p) => s + p.x, 0) / memberPositions.length,
        y: memberPositions.reduce((s, p) => s + p.y, 0) / memberPositions.length,
      };
    }

    // Nutzerfund 2026-09-10: eine neue Gruppe mit Mitgliedern auf
    // uneinheitlichen Hosts landet in der "mixed"-Lane (#zoneIdForGroup),
    // aber die Mittelpunkt-Position oben ist der Durchschnitt der
    // Mitglieder-LANE-Koordinaten (z. B. lokale + Regie-Host-B-Lane) und
    // fällt damit fast nie in die tatsächliche "mixed"-Lane, die erst
    // NACH allen Host-Lanes beginnt — die Kachel rendert dadurch
    // irgendwo zwischen fremden Lanes und wirkt verschwunden, bis der
    // nächste #fetchAndRender() (SSE-getrieben, kein Timer) sie über
    // #arrangeIntoLanes neu einordnet. Dieselbe Klasse Bug wie beim
    // Ziehen (s. #zoneIdForTileId-Doku), hier aber im Erzeugen selbst —
    // sofort korrigieren statt auf den nächsten Refresh zu warten.
    if (this.#hostViewEnabled && this.#scope === null) {
      this.#arrangeIntoLanes(this.#rootZoneTiles());
    }

    this.#selectedIds = new Set();
    this.#saveLayout();
    this.#render();
  }

  // Kapitel 12 Teil 2 (§12.3b): "leitet aus den Gruppenmitgliedern die
  // Rollen ab (graph.instanceId → Instanz-Typ über /api/v1/instances;
  // Nodes ohne Launcher-Instanz sind nicht ableitbar → verständliche
  // Fehlermeldung statt stillem Auslassen) und aus den gruppeninternen
  // Kanten das port-genaue Template". Rollenname = Node-Typ
  // (+ laufender Suffix bei mehreren Rollen desselben Typs) — der
  // Nutzer kann ihn danach im Workflows-Tab per "Bearbeiten" (Kapitel 12
  // Teil 1, PUT) umbenennen, dieser Schritt braucht keinen eigenen
  // Namens-Dialog.
  async #saveGroupAsWorkflow() {
    if (this.#scope === null) return;
    const group = this.#groupTree.groups[this.#scope];
    if (!group) return;

    const memberNodeIds = flattenMembers(this.#groupTree, this.#scope);
    if (memberNodeIds.length === 0) {
      this.#showToast(tt("flow.ec7506"));
      return;
    }

    let instances: LauncherInstance[];
    try {
      const res = await apiFetch("/api/v1/instances");
      instances = res.ok ? ((await res.json()) as LauncherInstance[]) : [];
    } catch {
      instances = [];
    }
    const instanceById = new Map(instances.map((i) => [i.id, i]));

    const roleNameByNodeId = new Map<string, string>();
    const roles: { name: string; nodeType: string; hostId?: string }[] = [];
    const missing: string[] = [];
    const usedNames = new Set<string>();
    // Nutzerwunsch (2026-07-21): die Gruppenmitglieder laufen zum
    // Speicherzeitpunkt bereits — der neue Workflow soll das
    // widerspiegeln (Status "started", nicht "stopped") statt so
    // auszusehen, als wäre er nie gestartet worden. Jede Rolle kennt
    // hier bereits ihre echte, gerade laufende Instanz/Node-ID (woher
    // sonst käme roleName?), also direkt mitschicken statt separat neu
    // aufzulösen.
    const adoptRuntime: Record<string, { instanceId: string; nodeId: string }> = {};

    for (const nodeId of memberNodeIds) {
      const node = this.#graph.nodes.find((n) => n.id === nodeId);
      const inst = node?.instanceId ? instanceById.get(node.instanceId) : undefined;
      if (!node || !inst) {
        missing.push(node?.label ?? nodeId);
        continue;
      }
      const roleName = uniqueRoleName(inst.type, usedNames);
      usedNames.add(roleName);
      roleNameByNodeId.set(nodeId, roleName);
      roles.push({ name: roleName, nodeType: inst.type, hostId: inst.hostId });
      adoptRuntime[roleName] = { instanceId: inst.id, nodeId: node.id };
    }

    if (missing.length > 0) {
      this.#showToast(
        tt("flow.2bd04d", { p0: 
          missing.join(", ")
         }),
      );
      return;
    }

    // Nur Kanten, deren BEIDE Enden Gruppenmitglieder sind, werden Teil
    // des Templates (die gruppenexternen sind Sache der jeweils anderen
    // Rolle/eines anderen Workflows). fromSender/toReceiver werden nur
    // gesetzt, wenn die jeweilige Node mehr als einen Port auf dieser
    // Seite hat — bei genau einem Port ist der Kompatibilitäts-Fallback
    // (erster Sender/Receiver) robuster als ein eingefrorenes Label: bei
    // Node-Typen ohne explizites `SenderSpec.label` (z. B. omp-source)
    // hängt das Auto-Label vom Launcher-vergebenen `OMP_LABEL` ab, das
    // sich mit jedem Neustart der Rolle ändert (live gefunden
    // 2026-07-18, docs/decisions.md Nachtrag 17) — ein Label nur dann
    // einzufrieren, wenn es zur Auflösung wirklich gebraucht wird, hält
    // das Template robuster gegen genau diese Instabilität.
    const memberSet = new Set(memberNodeIds);
    const portOwner = new Map<string, { nodeId: string; label: string; siblingCount: number }>();
    for (const node of this.#graph.nodes) {
      for (const p of node.outputs) portOwner.set(p.id, { nodeId: node.id, label: p.label, siblingCount: node.outputs.length });
      for (const p of node.inputs) portOwner.set(p.id, { nodeId: node.id, label: p.label, siblingCount: node.inputs.length });
    }

    const connections: { fromRole: string; fromSender?: string; toRole: string; toReceiver?: string }[] = [];
    for (const edge of this.#graph.edges) {
      const from = portOwner.get(edge.fromSender);
      const to = portOwner.get(edge.toReceiver);
      if (!from || !to) continue;
      if (!memberSet.has(from.nodeId) || !memberSet.has(to.nodeId)) continue;
      connections.push({
        fromRole: roleNameByNodeId.get(from.nodeId)!,
        fromSender: from.siblingCount > 1 ? from.label : undefined,
        toRole: roleNameByNodeId.get(to.nodeId)!,
        toReceiver: to.siblingCount > 1 ? to.label : undefined,
      });
    }

    try {
      const res = await apiFetch("/api/v1/workflows", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          name: group.label,
          definition: { roles, connections, ...withGroups(this.#subGroupsAsRoleGroups(this.#scope, roleNameByNodeId)) },
          adoptRuntime,
        }),
      });
      if (!res.ok) {
        this.#showToast(tt("flow.dc80a2", { p0: await res.text() }));
        return;
      }
      const wf = (await res.json()) as { id: string };
      // Verknüpfung merken (s. GroupNode.workflowId-Doku) — damit die
      // Kachel dieser Gruppe im Root-Editor einen Stop-Button bekommt,
      // ohne raten zu müssen, welcher Workflow zu welcher Gruppe gehört.
      this.#groupTree = setGroupWorkflowId(this.#groupTree, this.#scope, wf.id);
      this.#saveLayout();
      this.#render();
      this.#showToast(tt("flow.bec446", { p0: group.label }));
    } catch (err) {
      this.#showToast(tt("flow.dc80a2", { p0: err }));
    }
  }

  #applyViewportTransform() {
    const { x, y, scale } = this.#viewport;
    this.#viewportGroup.setAttribute("transform", `translate(${x},${y}) scale(${scale})`);
    // Punktraster wandert und zoomt mit der Zeichenfläche (24 Welteinheiten Rasterweite).
    const cell = 24 * scale;
    this.#svg.style.backgroundSize = `${cell}px ${cell}px`;
    this.#svg.style.backgroundPosition = `${x}px ${y}px`;
  }

  // Zentriert die Bounding-Box aller bekannten Kachel-Positionen im
  // sichtbaren SVG-Bereich (scale=1, keine Zoom-Anpassung) — Fallback für
  // Layouts ohne gespeicherten Viewport (s. #loadLayout).
  #fitViewportToPositions(): Viewport {
    return this.#fitViewportToIds(Object.keys(this.#positions));
  }

  // Gemeinsame Bounding-Box-Logik für den Auto-Fit beim allerersten Laden
  // (#fitViewportToPositions, alle bekannten Positionen) und den manuellen
  // "Alle einpassen"-Button (#fitAllToViewport, nur die im aktuellen Scope
  // sichtbaren Kacheln).
  #fitViewportToIds(ids: string[]): Viewport {
    // Echte Kachelhöhen (Workflow-Kacheln: Standardhöhe), links/rechts eine Kachelbreite, oben Platz für die Reiter (Domain/Host).
    const boxes = ids
      .map((id) => {
        const p = this.#positions[id];
        if (!p) return null;
        const h = workflowIdFromTileId(id) !== null ? this.#workflowTileHeightById(id) : this.#tileHeightById.get(id) ?? MIN_BODY_HEIGHT + HEADER_HEIGHT;
        return { x1: p.x, y1: p.y - 16, x2: p.x + NODE_WIDTH, y2: p.y + h };
      })
      .filter((b): b is { x1: number; y1: number; x2: number; y2: number } => b !== null);
    if (boxes.length === 0) return { ...IDENTITY_VIEWPORT };

    const minX = Math.min(...boxes.map((b) => b.x1));
    const maxX = Math.max(...boxes.map((b) => b.x2));
    const minY = Math.min(...boxes.map((b) => b.y1));
    const maxY = Math.max(...boxes.map((b) => b.y2));
    const rect = this.#svg.getBoundingClientRect();
    // Mitte des sichtbaren Bereichs unterhalb der Breadcrumb-Leiste, nicht der ganzen Zeichenfläche.
    const top = this.#fitInsetTop();
    // Passt der Inhalt nicht in den sichtbaren Bereich, wird verkleinert (nie vergrößert): „Alle einpassen“ zeigt alles.
    const pad = 24;
    const w = Math.max(1, maxX - minX);
    const h = Math.max(1, maxY - minY);
    const fit = rect.width > 0 && rect.height > top ? Math.min((rect.width - 2 * pad) / w, (rect.height - top - 2 * pad) / h) : 1;
    const scale = Math.max(0.1, Math.min(1, fit));

    return {
      x: rect.width / 2 - ((minX + maxX) / 2) * scale,
      y: top + (rect.height - top) / 2 - ((minY + maxY) / 2) * scale,
      scale,
    };
  }

  // Höhe des Streifens am oberen Rand der Zeichenfläche, den die Breadcrumb-Leiste verdeckt (0 ohne Leiste/Messung).
  #fitInsetTop(): number {
    const bar = this.#breadcrumbBar.getBoundingClientRect();
    const svg = this.#svg.getBoundingClientRect();
    return Math.max(0, Math.round(bar.bottom - svg.top));
  }

  // Untere Kante der Zonen-Box (Kapitel 13 Teil 4-Doku bei
  // #buildHostZoneLayer): wächst mit der tatsächlichen Kachel-Stapelhöhe
  // der Zone (Root-Nodes + Workflow-Kacheln), NIE mit fremden Zonen.
  #zoneContentBottom(zoneId: string, rootTiles: TileSpec[]): number {
    let bottom = HOST_ZONE_HEADER_HEIGHT + HOST_ZONE_MARGIN * 2;
    for (const tile of rootTiles) {
      if (this.#zoneIdForTile(tile) !== zoneId) continue;
      const pos = this.#positions[tile.id];
      if (!pos) continue;
      const height = this.#tileHeightById.get(tile.id) ?? nodeHeight(tile.inputs.length, tile.outputs.length);
      bottom = Math.max(bottom, pos.y + height + HOST_ZONE_MARGIN); // Abstand unter der letzten Kachel
    }
    for (const wf of this.#workflowsInScope()) {
      if (this.#zoneIdForWorkflow(wf) !== zoneId) continue;
      const pos = this.#positions[workflowTileId(wf.id)];
      if (!pos) continue;
      bottom = Math.max(bottom, pos.y + workflowTileHeight(wf) + HOST_ZONE_MARGIN);
    }
    // Der „Geplant“-Block liegt oben; leere Zonen brauchen trotzdem Platz dafür.
    bottom = Math.max(bottom, HOST_ZONE_HEADER_HEIGHT + this.#zoneTopInset(zoneId) + HOST_ZONE_MARGIN * 2);
    return bottom;
  }

  // Kapitel 13 (docs/END-GOAL-FEATURES.md §13.3): der Hintergrund-Ebene
  // "ein Zonen-Rechteck mit Kopfzeile (Label, Online-Punkt, CPU/RAM
  // live) pro registriertem Host". Nur am Root sinnvoll (#render() ruft
  // dies auch nur dort auf) — Zonen bilden immer die GESAMTE Fläche ab,
  // eine B5-Gruppe zeigt nur einen Ausschnitt ihrer Mitglieder, deren
  // Host-Zugehörigkeit hier keine sinnvolle Lane-Aussage mehr hätte.
  // `pointer-events:none` auf jedem Element: reines Hintergrundbild,
  // Klicks (Pan/Rubber-Band-Select) müssen unverändert bis zur Canvas
  // durchgereicht werden.
  #buildHostZoneLayer(rootTiles: TileSpec[]): SVGGElement {
    const layer = document.createElementNS(SVG_NS, "g");
    layer.setAttribute("data-role", "host-zones");
    layer.setAttribute("pointer-events", "none");

    const zones = this.#hostZones(rootTiles);
    // Kapitel 13 Teil 4: Workflow-Kacheln zählen für Höhe/Kachel-Anzahl
    // einer Zone mit (s. #arrangeIntoLanes-Doku) — ohne das wäre die
    // Zonen-Box zu kurz und die Workflow-Kachel ragte unten heraus.
    const workflowZoneIds = this.#workflowsInScope().map((wf) => ({
      id: workflowTileId(wf.id),
      zoneId: this.#zoneIdForWorkflow(wf),
    }));
    const laneOffsets = this.#laneOffsets(rootTiles);
    for (const zone of zones) {
      const x = laneOffsets.get(zone.id)!;
      const laneWidth = this.#laneWidth(zone.id);
      const zoneTiles = rootTiles.filter((t) => this.#zoneIdForTile(t) === zone.id);
      const zoneWorkflowTileIds = workflowZoneIds.filter((e) => e.zoneId === zone.id).map((e) => e.id);
      const collapsed = this.#collapsedZoneIds.has(zone.id);
      const bottom = collapsed
        ? HOST_ZONE_HEADER_HEIGHT + HOST_ZONE_MARGIN * 2
        : this.#zoneContentBottom(zone.id, rootTiles);

      const g = document.createElementNS(SVG_NS, "g");
      g.setAttribute("data-role", "host-zone");
      g.setAttribute("data-host-id", zone.id);
      g.setAttribute("transform", `translate(${x},0)`);

      // Nutzerauftrag 2026-09-21: der Zonen-Rahmen selbst (nicht nur der
      // kleine Kopf-Punkt weiter unten) muss einen offline-Host deutlich
      // zeigen — sonst fällt der Status erst beim genauen Hinsehen im
      // Kopf auf. "local"/"unassigned"/"mixed" sind keine echten Hosts
      // (s. Doku beim Punkt weiter unten) und bleiben daher immer im
      // neutralen Rahmen.
      const isRealHost = this.#zoneMode === "host" && zone.id !== "local" && zone.id !== "unassigned" && zone.id !== "mixed";
      const hostOnline = !isRealHost || isHostOnline(zone.metrics);

      const rect = document.createElementNS(SVG_NS, "rect");
      rect.setAttribute("x", "0");
      rect.setAttribute("y", "0");
      rect.setAttribute("width", String(laneWidth));
      rect.setAttribute("height", String(bottom));
      rect.setAttribute("rx", "0");
      rect.setAttribute("fill", "rgba(23,32,51,0.45)");
      const maint = isRealHost ? zone.maintenance : undefined;
      rect.setAttribute("stroke", !hostOnline ? "#c0392b" : maint ? "#e0a030" : "var(--omp-border)");
      rect.setAttribute("stroke-width", hostOnline && !maint ? "1" : "2");
      if (maint) rect.setAttribute("stroke-dasharray", "6 4");
      g.appendChild(rect);

      const header = document.createElementNS(SVG_NS, "rect");
      header.setAttribute("x", "0");
      header.setAttribute("y", "0");
      header.setAttribute("width", String(laneWidth));
      header.setAttribute("height", String(HOST_ZONE_HEADER_HEIGHT));
      header.setAttribute("rx", "0");
      header.setAttribute("fill", !hostOnline ? "#3a1c22" : maint ? "#3a3220" : "rgba(34,48,73,0.7)");
      g.appendChild(header);

      // Online-Punkt (§13.3) nur für echte Hosts (Metriken kommen per
      // NATS vom Host-Agent, s. HOST_ONLINE_THRESHOLD_MS-Doku) — die
      // lokale Zone hat keinen eigenen Host-Agent (der Orchestrator
      // selbst registriert sich nie als Host, s. §13.1), "Unzugeordnet"
      // und "Gruppen über mehrere Hosts" (Nutzerfund 2026-08-12) sind
      // beide keine echten Hosts, also kein Punkt für alle drei. Offline
      // ist jetzt Rot statt dem vorherigen neutralen Grau (Nutzerauftrag
      // 2026-09-21: reines Grau fiel gegen den dunklen Zonen-Hintergrund
      // kaum auf und war von "keine Metriken empfangen" nicht zu
      // unterscheiden).
      let labelX = 10;
      if (isRealHost) {
        const dot = document.createElementNS(SVG_NS, "text");
        dot.setAttribute("x", "10");
        dot.setAttribute("y", "18");
        dot.setAttribute("fill", hostOnline ? "#4caf50" : "#e05252");
        dot.setAttribute("font-size", "12");
        dot.textContent = "●";
        const dotTitle = document.createElementNS(SVG_NS, "title");
        dotTitle.textContent = hostOnline
          ? tt("flow.514366")
          : zone.metrics
            ? tt("flow.eda8d2", { p0: new Date(zone.metrics.receivedAt).toLocaleTimeString() })
            : tt("flow.61ea4b");
        dot.appendChild(dotTitle);
        g.appendChild(dot);
        labelX = 22;
      }

      const label = document.createElementNS(SVG_NS, "text");
      label.setAttribute("x", String(labelX));
      label.setAttribute("y", "18");
      label.setAttribute("fill", "#e0e0e0");
      label.setAttribute("font-size", "12");
      label.textContent = truncateTileTitle(zone.label, 26);
      if (zone.label.length > 26) {
        const tooltip = document.createElementNS(SVG_NS, "title");
        tooltip.textContent = zone.label;
        label.appendChild(tooltip);
      }
      g.appendChild(label);

      // Domain-Ansicht (Kap. 103): farbiger Streifen am Zonenrand, Zähler und Beschreibung im Kopf.
      if (this.#zoneMode === "domain" && zone.id !== "mixed") {
        const color = domainColor(zone.id);
        // Zone in der Domain-Farbe: Rahmen und leichte Tönung der Fläche, Farbleiste oben im Kopf (kein Seitenstreifen,
        // der die Kacheln berührt).
        rect.setAttribute("stroke", domainColor(zone.id, 0.55));
        rect.setAttribute("fill", domainColor(zone.id, 0.07));
        header.setAttribute("fill", domainColor(zone.id, 0.16));
        const bar = document.createElementNS(SVG_NS, "rect");
        bar.setAttribute("x", "10");
        bar.setAttribute("y", "0");
        bar.setAttribute("width", String(Math.max(0, laneWidth - 20)));
        bar.setAttribute("height", "3");
        bar.setAttribute("rx", "0");
        bar.setAttribute("fill", color);
        g.appendChild(bar);
        label.setAttribute("fill", color);
        label.setAttribute("font-weight", "600");
        label.setAttribute("font-size", "13");
        if (!collapsed) {
          const info = document.createElementNS(SVG_NS, "text");
          info.setAttribute("x", String(labelX));
          info.setAttribute("y", "34");
          info.setAttribute("fill", "#9aa0a6");
          info.setAttribute("font-size", "10");
          const sub = (zone as { subtitle?: string }).subtitle ?? "";
          const count = tt("flow.domainView.nodes", { n: zoneTiles.length + zoneWorkflowTileIds.length });
          // Auf welchen Hosts die Kacheln dieser Domain laufen (Domain-Ansicht zeigt sonst den Host nicht).
          const hosts = hostSummary(zoneTiles.map((t) => this.#hostLabelForTileId(t.id)));
          const hostPart = hosts.count > 0 ? tt("flow.domainView.hosts", { n: hosts.count }) : "";
          const parts = [count, hostPart, sub].filter((x) => x !== "");
          info.textContent = truncateTileTitle(parts.join(" · "), Math.max(16, Math.floor((laneWidth - 24) / 6)));
          if (hosts.text) {
            const hostTitle = document.createElementNS(SVG_NS, "title");
            hostTitle.textContent = `${tt("flow.domainView.hostsTitle")}: ${hosts.text}`;
            info.appendChild(hostTitle);
          }
          g.appendChild(info);
        }
      }

      // Nutzerauftrag 2026-09-21: ein offline echter Host zeigt hier
      // "Offline" statt (veralteter oder fehlender) CPU/RAM-Zahlen —
      // sonst blieb die Zeile bei einem Host, der noch nie Telemetrie
      // gesendet hat, einfach leer und der Status war nur am kleinen
      // Kopf-Punkt erkennbar.
      if (isRealHost && !hostOnline && !collapsed) {
        const offlineText = document.createElementNS(SVG_NS, "text");
        offlineText.setAttribute("x", String(labelX));
        offlineText.setAttribute("y", "34");
        offlineText.setAttribute("fill", "#e05252");
        offlineText.setAttribute("font-size", "10");
        offlineText.textContent = zone.metrics
          ? tt("flow.1efb39", { p0: new Date(zone.metrics.receivedAt).toLocaleTimeString() })
          : tt("flow.7bb93c");
        g.appendChild(offlineText);
      } else if (zone.metrics && !collapsed && !maint) {
        const metricsText = document.createElementNS(SVG_NS, "text");
        metricsText.setAttribute("x", String(labelX));
        metricsText.setAttribute("y", "34");
        metricsText.setAttribute("fill", "#9aa0a6");
        metricsText.setAttribute("font-size", "10");
        const gb = (bytes: number) => (bytes / 1024 / 1024 / 1024).toFixed(1);
        metricsText.textContent =
          `CPU ${zone.metrics.cpuPercent.toFixed(0)}% · RAM ${gb(zone.metrics.memUsedBytes)}/${gb(zone.metrics.memTotalBytes)} GB`;
        g.appendChild(metricsText);
      }

      // Hardware des Hosts (Nutzerwunsch 2026-12-18): CPU-Kerne, GPU, Capture-/Ausgabekarten in einer Zeile unter dem Namen.
      if (isRealHost && !collapsed && !maint) {
        const hw = this.#hostHardwareText(zone.id);
        if (hw) {
          const hwText = document.createElementNS(SVG_NS, "text");
          hwText.setAttribute("x", String(labelX));
          hwText.setAttribute("y", "44");
          hwText.setAttribute("fill", "#7f8a9a");
          hwText.setAttribute("font-size", "9");
          hwText.textContent = hw.text;
          const hwTitle = document.createElementNS(SVG_NS, "title");
          hwTitle.textContent = hw.title;
          hwText.appendChild(hwTitle);
          g.appendChild(hwText);
        }
      }

      // Wartungsmodus (Nutzerwunsch 2026-10-14): Zustand im Zonen-Kopf, wie
      // das Abzeichen in der Hosts-Ansicht (hosts-view.ts, gleiche Texte).
      if (maint && !collapsed && hostOnline) {
        const text =
          maint.state === "evacuating"
            ? tt("hosts.maintEvacuating", { p0: maint.moved, p1: maint.total })
            : maint.state === "drained"
              ? tt("hosts.maintDrained")
              : tt("hosts.maintBlocked", { p0: (maint.remaining ?? []).length });
        const maintText = document.createElementNS(SVG_NS, "text");
        maintText.setAttribute("x", String(labelX));
        maintText.setAttribute("y", "34");
        maintText.setAttribute("fill", maint.state === "drained" ? "#4caf50" : maint.state === "blocked" ? "#e0a030" : "#4a90e2");
        maintText.setAttribute("font-size", "10");
        maintText.textContent = `🛠 ${text}`;
        const maintTitle = document.createElementNS(SVG_NS, "title");
        maintTitle.textContent = (maint.remaining ?? []).map((i) => `${i.label || i.instanceId}${i.reason ? ` (${maintReasonText(i.reason)})` : ""}`).join("\n");
        maintText.appendChild(maintTitle);
        g.appendChild(maintText);
      }

      // Großes Banner im Rahmen (Nutzerwunsch 2026-10-14) — auch bei
      // zugeklappter Zone nicht nötig, dort zeigt der Rahmen es schon.
      if (maint && !collapsed) {
        const word = tt("hosts.maintBanner");
        const size = Math.max(12, Math.min(30, Math.floor((laneWidth - 20) / (word.length * 0.75))));
        const banner = document.createElementNS(SVG_NS, "text");
        banner.setAttribute("x", String(laneWidth / 2));
        banner.setAttribute("y", String(HOST_ZONE_HEADER_HEIGHT + 12 + size));
        banner.setAttribute("text-anchor", "middle");
        banner.setAttribute("fill", "#e0a030");
        banner.setAttribute("fill-opacity", "0.45");
        banner.setAttribute("font-size", String(size));
        banner.setAttribute("font-weight", "700");
        banner.setAttribute("letter-spacing", "2");
        banner.textContent = word;
        g.appendChild(banner);
      }

      const ghosts = collapsed ? [] : this.#ghostsForZone(zone.id);
      if (ghosts.length > 0) {
        const blockH = ghostBlockHeight(ghosts.length);
        const y0 = HOST_ZONE_HEADER_HEIGHT + 2;
        const frame = document.createElementNS(SVG_NS, "rect");
        frame.setAttribute("x", "8");
        frame.setAttribute("y", String(y0));
        frame.setAttribute("width", String(laneWidth - 16));
        frame.setAttribute("height", String(blockH - 8));
        frame.setAttribute("rx", "0");
        frame.setAttribute("fill", "none");
        frame.setAttribute("stroke", "#7c8798");
        frame.setAttribute("stroke-dasharray", "4 3");
        g.appendChild(frame);
        const cap = document.createElementNS(SVG_NS, "text");
        cap.setAttribute("x", "16");
        cap.setAttribute("y", String(y0 + 14));
        cap.setAttribute("fill", "#9aa0a6");
        cap.setAttribute("font-size", "10");
        cap.textContent = tt("flow.17b308");
        g.appendChild(cap);
        ghosts.forEach((e, i) => {
          const t = document.createElementNS(SVG_NS, "text");
          t.setAttribute("x", "16");
          t.setAttribute("y", String(y0 + 28 + i * 14));
          t.setAttribute("fill", "#c8ced6");
          t.setAttribute("font-size", "11");
          const full = `▣ ${e.workflow}: ${e.roles.join(", ")}`;
          t.textContent = truncateTileTitle(full, Math.max(16, Math.floor((laneWidth - 32) / 6.3)));
          const tip = document.createElementNS(SVG_NS, "title");
          tip.textContent = full;
          t.appendChild(tip);
          g.appendChild(t);
        });
      }

      const bandCount = collapsed ? 0 : this.#workflowsForZone(zone.id).length;
      if (bandCount > 0) {
        const bandY = HOST_ZONE_HEADER_HEIGHT + this.#ghostBlockInset(zone.id);
        const bandFrame = document.createElementNS(SVG_NS, "rect");
        bandFrame.setAttribute("x", "8");
        bandFrame.setAttribute("y", String(bandY));
        bandFrame.setAttribute("width", String(laneWidth - 16));
        bandFrame.setAttribute("height", String(workflowBandHeight(this.#workflowsForZone(zone.id), this.#laneWidth(zone.id)) - 4));
        bandFrame.setAttribute("rx", "0");
        bandFrame.setAttribute("fill", "#262b33");
        bandFrame.setAttribute("stroke", "#4a5568");
        bandFrame.setAttribute("data-role", "workflow-band");
        g.appendChild(bandFrame);
        const bandCap = document.createElementNS(SVG_NS, "text");
        bandCap.setAttribute("x", "16");
        bandCap.setAttribute("y", String(bandY + 14));
        bandCap.setAttribute("fill", "#9aa0a6");
        bandCap.setAttribute("font-size", "10");
        bandCap.textContent = tt("flow.workflowBand");
        g.appendChild(bandCap);
      }

      if (collapsed) {
        const countText = document.createElementNS(SVG_NS, "text");
        countText.setAttribute("x", String(labelX));
        countText.setAttribute("y", "34");
        countText.setAttribute("fill", "#9aa0a6");
        countText.setAttribute("font-size", "10");
        const totalCount = zoneTiles.length + zoneWorkflowTileIds.length;
        countText.textContent = totalCount === 1 ? tt("y.oneTile") : tt("flow.4d543b", { p0: totalCount });
        g.appendChild(countText);
      }

      // Einklapp-Toggle (§13.4 Teil 2: "Zone einklappbar, analog
      // B5-Gruppe") — einziges interaktive Element innerhalb der sonst
      // rein dekorativen, `pointer-events:none`-Ebene (s. #buildHostZoneLayer
      // -Doku); SVG erlaubt pro-Element-Overrides, `stopPropagation()`
      // verhindert, dass derselbe Klick zusätzlich die Canvas-Pan-Logik
      // auf der Ebene darunter auslöst.
      const toggle = document.createElementNS(SVG_NS, "text");
      toggle.setAttribute("x", String(laneWidth - 18));
      toggle.setAttribute("y", "18");
      toggle.setAttribute("fill", "#9aa0a6");
      toggle.setAttribute("font-size", "11");
      toggle.setAttribute("pointer-events", "auto");
      toggle.setAttribute("data-role", "host-zone-toggle");
      toggle.style.cursor = "pointer";
      toggle.textContent = collapsed ? "▸" : "▾";
      const toggleTitle = document.createElementNS(SVG_NS, "title");
      toggleTitle.textContent = collapsed ? tt("flow.8f9c92") : tt("flow.f98ead");
      toggle.appendChild(toggleTitle);
      toggle.addEventListener("pointerdown", (ev) => {
        ev.stopPropagation();
        this.#toggleZoneCollapsed(zone.id);
      });
      g.appendChild(toggle);

      // Ziehgriff (Nutzerfund 2026-08-14: "brauchen Möglichkeit, die
      // Host-Frames zu resizen") — schmaler, sonst unsichtbarer Streifen
      // am rechten Rand, der auf Hover sichtbar wird; `pointer-events:auto`
      // durchbricht bewusst das sonst rein dekorative
      // `pointer-events:none` der Ebene (gleiches Prinzip wie der
      // Einklapp-Toggle oben).
      const resizeHandle = document.createElementNS(SVG_NS, "rect");
      resizeHandle.setAttribute("x", String(laneWidth - HOST_ZONE_RESIZE_HANDLE_WIDTH / 2));
      resizeHandle.setAttribute("y", "0");
      resizeHandle.setAttribute("width", String(HOST_ZONE_RESIZE_HANDLE_WIDTH));
      resizeHandle.setAttribute("height", String(bottom));
      resizeHandle.setAttribute("fill", "transparent");
      resizeHandle.setAttribute("pointer-events", "auto");
      resizeHandle.setAttribute("data-role", "host-zone-resize-handle");
      resizeHandle.style.cursor = "ew-resize";
      resizeHandle.addEventListener("pointerenter", () => resizeHandle.setAttribute("fill", "#5b9bd5"));
      resizeHandle.addEventListener("pointerleave", () => {
        if (this.#drag?.kind !== "zone-resize" || this.#drag.zoneId !== zone.id) {
          resizeHandle.setAttribute("fill", "transparent");
        }
      });
      const resizeTitle = document.createElementNS(SVG_NS, "title");
      resizeTitle.textContent = tt("flow.db1020");
      resizeHandle.appendChild(resizeTitle);
      resizeHandle.addEventListener("pointerdown", (ev) => {
        ev.stopPropagation();
        (ev.currentTarget as Element).setPointerCapture(ev.pointerId);
        this.#drag = {
          kind: "zone-resize",
          zoneId: zone.id,
          startScreen: this.#screenPoint(ev),
          startWidth: laneWidth,
        };
      });
      g.appendChild(resizeHandle);

      layer.appendChild(g);
    }
    return layer;
  }

  #renderTile(tile: TileSpec): SVGGElement {
    const pos = this.#positions[tile.id] ?? { x: 0, y: 0 };
    const height = this.#tileHeightById.get(tile.id) ?? nodeHeight(tile.inputs.length, tile.outputs.length);
    const selected = this.#selectedIds.has(tile.id);
    const onTally = this.#tally.isOn(tile.id);
    const isGroup = tile.kind === "group";
    // ARCHITECTURE.md §25.3 (UMSETZUNG.md D20) — "Blast-Radius"-
    // Hervorhebung hat höchste Priorität (auch über Auswahl/Tally): sie
    // ist eine bewusst vom Admin angeforderte Diagnose-Ansicht, kein
    // Dauerzustand, soll also nicht von anderen Färbungen verdeckt
    // werden, solange sie aktiv ist (10s, s. #highlightTrace).
    const traceHighlighted = this.#traceHighlightNodeIds?.has(tile.id) === true;

    const g = document.createElementNS(SVG_NS, "g");
    g.setAttribute("data-role", isGroup ? "group-tile" : "node");
    g.setAttribute("data-id", tile.id);
    g.setAttribute("transform", `translate(${pos.x},${pos.y})`);

    const body = document.createElementNS(SVG_NS, "rect");
    body.setAttribute("width", String(NODE_WIDTH));
    body.setAttribute("height", String(height));
    body.setAttribute("rx", "0");
    body.setAttribute("fill", onTally ? "#5c1618" : isGroup ? "#17263d" : "var(--omp-surface)");
    body.style.filter = "drop-shadow(0 4px 10px rgba(0,0,0,0.45))";
    body.setAttribute(
      "stroke",
      traceHighlighted
        ? "#00e5ff"
        : selected
          ? "#ffcc00"
          : onTally
            ? "#ff3b3b"
            : tile.isStandby
              ? "#e0a020"
              : isGroup
                ? "#3f78b5"
                : healthColor(tile.health),
    );
    body.setAttribute("stroke-width", traceHighlighted ? "4" : selected || onTally ? "2.5" : "1.5");
    if (traceHighlighted) {
      const traceTitle = document.createElementNS(SVG_NS, "title");
      traceTitle.textContent = tt("flow.abd1ab");
      g.appendChild(traceTitle);
    }
    if (selected) {
      body.setAttribute("stroke-dasharray", "6 3");
    } else if (tile.isStandby) {
      // K7 Teil 4 (Hot-Standby): gestrichelter Rahmen statt eines
      // durchgezogenen — visuell "wartet, ist noch nicht das aktive
      // Signal", analog dem Muster für ausgewählte Kacheln oben, nur
      // engmaschiger gestrichelt, um beide Zustände unterscheidbar zu
      // halten.
      body.setAttribute("stroke-dasharray", "3 3");
      const standbyTitle = document.createElementNS(SVG_NS, "title");
      standbyTitle.textContent = tt("flow.25b847");
      body.appendChild(standbyTitle);
    }
    g.appendChild(body);

    // Reiter über dem Kopf (Kap. 103): links die MXL-Domain (nur eine benannte), daneben — in der Domain-Ansicht — der Host,
    // auf dem der Node läuft. So bleibt beides erkennbar, ohne Titel und Knöpfe im Kopf zu verdrängen.
    if (!isGroup && tile.instanceId) {
      const tileInst = this.#paletteInstances.find((i) => i.id === tile.instanceId);
      const dom = instanceDomain(tileInst);
      const bridgeTarget = instanceTargetDomain(tileInst);
      const showHost = this.#hostViewEnabled && this.#zoneMode === "domain";
      let tabX = 8;
      const addTab = (text: string, fill: string, textFill: string, tip: string, role: string, stroke?: string) => {
        const w = Math.round(text.length * 6.2) + 14;
        const tab = document.createElementNS(SVG_NS, "g");
        tab.setAttribute("data-role", role);
        tab.setAttribute("pointer-events", "none");
        const tr = document.createElementNS(SVG_NS, "rect");
        tr.setAttribute("x", String(tabX));
        tr.setAttribute("y", "-14");
        tr.setAttribute("width", String(w));
        tr.setAttribute("height", "15");
        tr.setAttribute("rx", "0");
        tr.setAttribute("fill", fill);
        if (stroke) {
          tr.setAttribute("stroke", stroke);
          tr.setAttribute("stroke-width", "1");
        }
        const tx = document.createElementNS(SVG_NS, "text");
        tx.setAttribute("x", String(tabX + 7));
        tx.setAttribute("y", "-3");
        tx.setAttribute("font-size", "10");
        tx.setAttribute("font-weight", "600");
        tx.setAttribute("fill", textFill);
        tx.textContent = text;
        const ttl = document.createElementNS(SVG_NS, "title");
        ttl.textContent = tip;
        tab.append(tr, tx, ttl);
        g.appendChild(tab);
        tabX += w + 4;
      };
      if (bridgeTarget) {
        // Domain-Brücke: Eingang → Ziel, zweifarbig (links Eingangs-, rechts Zieldomain).
        const text = `⬡ ${truncateTileTitle(domainTabText(dom, bridgeTarget), 24)}`;
        addTab(text, domainColor(dom), "#10151f", tt("flow.domainView.bridgeTip", { from: dom, to: bridgeTarget }), "domain-tab");
      } else if (dom !== DEFAULT_DOMAIN) {
        const lock = instanceSandboxed(tileInst) ? "🔒 " : "";
        addTab(`⬡ ${lock}${truncateTileTitle(dom, 14)}`, domainColor(dom), "#10151f", tt("flow.domainView.tabHint", { name: dom }) + (lock ? ` — ${tt("flow.domainView.sandboxTip")}` : ""), "domain-tab");
      }
      if (showHost) {
        const full = this.#hostLabelForTileId(tile.id);
        if (full) {
          addTab(`@ ${hostChipLabel(full, tt("flow.hostChip.local"), 15)}`, "rgba(18,24,36,0.92)", "#cfd6e4", tt("flow.hostChip.tip", { name: full }), "host-tab", "rgba(160,172,190,0.55)");
        }
      }
    }

    // Kopf: nur oben abgerundet (passt zum Kachelradius), darunter feine Trennlinie.
    const header = document.createElementNS(SVG_NS, "path");
    const hr = 8;
    header.setAttribute(
      "d",
      `M0 ${HEADER_HEIGHT} V${hr} Q0 0 ${hr} 0 H${NODE_WIDTH - hr} Q${NODE_WIDTH} 0 ${NODE_WIDTH} ${hr} V${HEADER_HEIGHT} Z`,
    );
    header.setAttribute("fill", onTally ? "#7a1f22" : isGroup ? "#223a5a" : "var(--omp-surface-raised)");
    header.setAttribute("pointer-events", "none");
    g.appendChild(header);
    const headerLine = document.createElementNS(SVG_NS, "line");
    headerLine.setAttribute("x1", "0");
    headerLine.setAttribute("x2", String(NODE_WIDTH));
    headerLine.setAttribute("y1", String(HEADER_HEIGHT));
    headerLine.setAttribute("y2", String(HEADER_HEIGHT));
    headerLine.setAttribute("stroke", "var(--omp-border)");
    headerLine.setAttribute("pointer-events", "none");
    g.appendChild(headerLine);

    // Nutzerfund: bei längeren Labels überlappte der Titel den
    // Stop-Button (⏹, vorhanden bei tile.instanceId ODER — Nutzerfund
    // 2026-07-21 — einer Gruppe mit verknüpftem Workflow) — SVG-Text
    // bricht/kürzt nicht von selbst. Fester Zeichen-Budget-Ansatz statt
    // Live-Messung (`getComputedTextLength()` bräuchte das Element
    // bereits im Dokument, `g` wird aber erst vom Aufrufer angehängt) —
    // gleiches Prinzip wie `portShortLabel` unten, nur mit größerem
    // Budget (volle Kachelbreite statt Port-Label-Platz). Der volle
    // Titel bleibt über das `<title>`-Tooltip (Hover) erreichbar.
    const fullLabel = isGroup ? `▣ ${tile.label}` : tile.label;
    const hasStopButton = isGroup ? !!this.#groupTree.groups[tile.id]?.workflowId : !!tile.instanceId;
    const hasTagButton = !isGroup && tile.inputs.length + tile.outputs.length > 0;
    // Host-Umzug per Knopf statt Kontextmenü (nur eigenständige Instanz-Kacheln in der Host-Ansicht).
    const hasMigrateButton = !isGroup && !!tile.instanceId && this.#hostViewEnabled && this.#scope === null;
    // Zeichenbudget je Zeile: Kachelbreite minus Ränder minus die Knöpfe rechts (je ≈ 18 px).
    // Diagnose (🩺, Kap. 72.7): an jeder Node-Kachel, nicht an Gruppen.
    const hasDiagButton = !isGroup;
    // Alarm-Symbol: abgestürzt, wiederholt neu gestartet oder nicht mehr erreichbar.
    const alarmText = isGroup ? "" : this.#alarmTextForTile(tile);
    const buttonsWidth = (hasStopButton ? 18 : 0) + (hasTagButton ? 18 : 0) + (hasMigrateButton ? 18 : 0) + (hasDiagButton ? 18 : 0) + (alarmText ? 18 : 0);
    const title = this.#createTitle(fullLabel, (NODE_WIDTH - 16 - buttonsWidth) / TITLE_CHAR_WIDTH);
    g.appendChild(title);

    if (hasMigrateButton) {
      const migBtn = tileIcon("migrate", NODE_WIDTH - (hasStopButton ? 26 : 8), HEADER_HEIGHT / 2, "var(--omp-text-dim)");
      migBtn.setAttribute("data-role", "migrate-instance");
      const migTitle = document.createElementNS(SVG_NS, "title");
      migTitle.textContent = this.#zoneMode === "domain" ? tt("flow.domainView.moveButton") : tt("flow.migrateButton");
      migBtn.appendChild(migTitle);
      migBtn.addEventListener("pointerdown", (ev) => ev.stopPropagation());
      migBtn.addEventListener("click", (ev) => {
        ev.stopPropagation();
        this.#openHostMigrateMenu(ev as MouseEvent, tile.id);
      });
      g.appendChild(migBtn);
    }

    // Tag-Editor (🏷): EXPLICIT-Tags der Ports dieser Kachel bearbeiten.
    if (hasTagButton) {
      const tagBtn = tileIcon("tag", NODE_WIDTH - (hasStopButton ? 26 : 8) - (hasMigrateButton ? 18 : 0), HEADER_HEIGHT / 2, "var(--omp-text-dim)");
      tagBtn.setAttribute("data-role", "edit-port-tags");
      const tagTitle = document.createElementNS(SVG_NS, "title");
      tagTitle.textContent = tt("portTags.button");
      tagBtn.appendChild(tagTitle);
      tagBtn.addEventListener("pointerdown", (ev) => ev.stopPropagation());
      tagBtn.addEventListener("click", (ev) => {
        ev.stopPropagation();
        const targets = [
          ...tile.outputs.map((p) => ({ side: "output" as const, portId: p.id, label: p.label })),
          ...tile.inputs.map((p) => ({ side: "input" as const, portId: p.id, label: p.label })),
        ];
        void openPortTagEditor({ x: ev.clientX, y: ev.clientY }, targets, (m) => this.#showToast(m));
      });
      g.appendChild(tagBtn);
    }

    // Diagnose (🩺): was ist mit diesem Node los — Befunde mit „Was tun?“, Pipeline, Ereignisse, Meldungen. Rechtsklick auf die Kachel öffnet sie ebenfalls.
    if (hasDiagButton) {
      const diagBtn = tileIcon("diagnosis", NODE_WIDTH - (hasStopButton ? 26 : 8) - (hasMigrateButton ? 18 : 0) - (hasTagButton ? 18 : 0), HEADER_HEIGHT / 2, "var(--omp-text-dim)");
      diagBtn.setAttribute("data-role", "node-diagnosis");
      const diagTitle = document.createElementNS(SVG_NS, "title");
      diagTitle.textContent = tt("nd.button");
      diagBtn.appendChild(diagTitle);
      diagBtn.addEventListener("pointerdown", (ev) => ev.stopPropagation());
      diagBtn.addEventListener("click", (ev) => {
        ev.stopPropagation();
        openNodeDiagnosis(tile.id, tile.label);
      });
      g.appendChild(diagBtn);
      if (alarmText) {
        const alarm = tileIcon("alarm", NODE_WIDTH - (hasStopButton ? 26 : 8) - (hasMigrateButton ? 18 : 0) - (hasTagButton ? 18 : 0) - 18, HEADER_HEIGHT / 2, "#ff5252");
        alarm.setAttribute("data-role", "node-alarm");
        const alarmTitle = document.createElementNS(SVG_NS, "title");
        alarmTitle.textContent = alarmText;
        alarm.appendChild(alarmTitle);
        alarm.addEventListener("pointerdown", (ev) => ev.stopPropagation());
        alarm.addEventListener("click", (ev) => {
          ev.stopPropagation();
          openNodeDiagnosis(tile.id, tile.label);
        });
        g.appendChild(alarm);
      }
      g.addEventListener("contextmenu", (ev) => {
        ev.preventDefault();
        ev.stopPropagation();
        openNodeDiagnosis(tile.id, tile.label);
      });
    }

    // Stop-Control (UMSETZUNG.md C8): nur an Kacheln, deren Node einen
    // Instanz-Tag trägt — manuell gestartete/entdeckte Nodes (alle vor
    // C8) haben keinen Stop-Weg vom Orchestrator aus.
    if (!isGroup && tile.instanceId) {
      const instanceId = tile.instanceId;
      const stopBtn = tileIcon("stop", NODE_WIDTH - 8, HEADER_HEIGHT / 2, "var(--omp-error)");
      stopBtn.setAttribute("data-role", "stop-instance");
      const stopTitle = document.createElementNS(SVG_NS, "title");
      stopTitle.textContent = tt("flow.0fb497");
      stopBtn.appendChild(stopTitle);
      stopBtn.addEventListener("pointerdown", (ev) => ev.stopPropagation());
      stopBtn.addEventListener("click", (ev) => {
        ev.stopPropagation();
        this.#stopInstance(instanceId, tile.label);
      });
      g.appendChild(stopBtn);
    } else if (isGroup && this.#groupTree.groups[tile.id]?.workflowId) {
      // Nutzerfund (2026-07-21): eine Gruppe, die per "Als Workflow
      // speichern" einen Workflow angelegt hat, hatte keinen Stop-Weg im
      // Root-Editor — nur über den separaten Workflows-Tab stoppbar.
      // Gleiche Optik wie der Instanz-Stop-Button oben, ruft aber den
      // Workflow-Stop auf (stoppt alle Rollen gebündelt).
      const workflowId = this.#groupTree.groups[tile.id]!.workflowId!;
      const stopBtn = tileIcon("stop", NODE_WIDTH - 8, HEADER_HEIGHT / 2, "var(--omp-error)");
      stopBtn.setAttribute("data-role", "stop-workflow");
      const stopTitle = document.createElementNS(SVG_NS, "title");
      stopTitle.textContent = tt("flow.3c5208");
      stopBtn.appendChild(stopTitle);
      stopBtn.addEventListener("pointerdown", (ev) => ev.stopPropagation());
      stopBtn.addEventListener("click", (ev) => {
        ev.stopPropagation();
        this.#stopWorkflow(workflowId, tile.label);
      });
      g.appendChild(stopBtn);
    }

    const reserved = tile.kind !== "group" && this.#hasPreviewById.get(tile.id) ? PREVIEW_RESERVED : 0;
    tile.inputs.forEach((port, i) => {
      this.#renderPort(port, i, tile.inputs.length, "input", pos, height, g, reserved);
    });
    tile.outputs.forEach((port, i) => {
      const circle = this.#renderPort(port, i, tile.outputs.length, "output", pos, height, g, reserved);
      circle.addEventListener("pointerdown", (ev) => this.#onOutputPortPointerDown(ev, port));
    });

    if (!isGroup) {
      const previewEl = this.#renderPreviewThumbnail(tile.id);
      if (previewEl) {
        previewEl.setAttribute("y", String(height - PREVIEW_HEIGHT - 4));
        g.appendChild(previewEl);
      }
    }

    if (onTally) {
      // Kapitel 51: wer hat die Quelle auf Sendung? Mitte der Kachel: „PGM“ bzw. „PGM ×2“, Geber im Tooltip.
      const { badge, tooltip } = tallyLabel(this.#tally.givers(tile.id), (id) => this.#graph.nodes.find((n) => n.id === id)?.label);
      const tag = document.createElementNS(SVG_NS, "text");
      tag.setAttribute("x", String(NODE_WIDTH / 2));
      tag.setAttribute("y", String(HEADER_HEIGHT + 14));
      tag.setAttribute("text-anchor", "middle");
      tag.setAttribute("font-size", "10");
      tag.setAttribute("font-weight", "bold");
      tag.setAttribute("fill", "#ffb4b4");
      tag.textContent = `● ${badge}`;
      if (tooltip) {
        const tip = document.createElementNS(SVG_NS, "title");
        tip.textContent = tt("flow.tallyFrom", { p0: tooltip });
        tag.appendChild(tip);
      }
      g.appendChild(tag);
    }

    g.addEventListener("pointerdown", (ev) => this.#onTilePointerDown(ev, tile.id));
    if (isGroup) {
      g.addEventListener("dblclick", (ev) => {
        ev.stopPropagation();
        const inWorkflow = workflowGroupIdFromTileId(tile.id);
        if (inWorkflow !== null) this.#enterWorkflowGroup(inWorkflow);
        else this.#enterScope(tile.id);
      });
    }
    // Umzug auf einen anderen Host: ⇄-Knopf im Kachelkopf statt Drag, s.
    // #openHostMigrateMenu-Doku (Bug 1).

    return g;
  }

  // Kachel-Inline-Vorschau ("Probe"): rendert das node-eigene
  // `previewUrl` (bisher `omp-viewer`/C6, jetzt auch `omp-multiviewer`)
  // als <img> in einem `<foreignObject>` direkt unter dem Kachel-Header —
  // dieselbe MJPEG-multipart/x-mixed-replace-URL, die das Parameter-Panel
  // (omp-viewer/ui/bundle.js) schon nutzt, hier aber ohne den Panel zu
  // öffnen. `nodeHeight()` reserviert für Nodes mit previewUrl genug
  // Platz (PREVIEW_HEIGHT, geometry.ts) — das Bild bleibt dadurch
  // innerhalb des Kachel-Rahmens (Nutzerfund 2026-07-12: überragte vorher
  // sichtbar den Rahmen).
  /** Titel im Kachel-Kopf: eine Zeile mittig, sonst bis zu zwei Zeilen; bei Kürzung steht der volle Titel im Tooltip. */
  #createTitle(fullLabel: string, perLine: number): SVGTextElement {
    const { lines, truncated } = wrapTitle(fullLabel, perLine, 2);
    const title = document.createElementNS(SVG_NS, "text");
    title.setAttribute("fill", "var(--omp-text)");
    title.setAttribute("font-size", "12");
    title.setAttribute("font-weight", "600");
    title.setAttribute("pointer-events", "none");
    if (lines.length === 1) {
      title.setAttribute("x", "8");
      title.setAttribute("y", String(HEADER_HEIGHT / 2 + 4));
      title.textContent = lines[0];
    } else {
      lines.forEach((line, i) => {
        const span = document.createElementNS(SVG_NS, "tspan");
        span.setAttribute("x", "8");
        span.setAttribute("y", String(i === 0 ? 15 : 29));
        span.textContent = line;
        title.appendChild(span);
      });
    }
    if (truncated) {
      const tip = document.createElementNS(SVG_NS, "title");
      tip.textContent = fullLabel;
      title.appendChild(tip);
    }
    return title;
  }

  #renderPreviewThumbnail(nodeId: string): SVGForeignObjectElement | null {
    this.#maybeFetchPreviewUrl(nodeId);
    if (!this.#hasPreviewById.get(nodeId)) return null;
    this.#ensurePreviewPolling(nodeId);

    // Wiederverwendung statt Neubau (Nutzerfund 2026-08-24: "beim Ziehen
    // JEDES Nodes flackert der Multiviewer/Viewer kurz auf 'nicht
    // verbunden'", ursprünglich vermutet als GStreamer-Pipeline-Bug am
    // Video-Mixer — live widerlegt, tatsächlich rein clientseitig).
    // #onPointerMove ruft bei JEDEM Drag-Tick #render() auf (auch beim
    // Ziehen eines VÖLLIG unbeteiligten Nodes, s. dortiger Kommentar) —
    // #render() baut die komplette Kachel-<g> neu auf. Ein hier frisch
    // erzeugtes <img> beginnt IMMER ungeladen ("nicht verbunden"),
    // unabhängig vom tatsächlichen Verbindungsstatus, bis sein nächster
    // load-Event feuert — und `previewSnapshotUrl`s Cache-Busting-
    // Query-Parameter erzwingt bei jedem Neubau einen echten neuen
    // Netzwerk-Request statt eines Browser-Cache-Treffers. appendChild
    // eines bereits vorhandenen Elements VERSCHIEBT es im DOM (kein
    // Klon) — Wiederverwendung überspringt den Reset komplett und lässt
    // `#ensurePreviewPolling`s `img.complete`-Guard (Nutzerfund
    // 2026-08-21) tatsächlich greifen, statt bei jedem Re-Render
    // umgangen zu werden.
    const cached = this.#previewElementsById.get(nodeId);
    if (cached) return cached.fo;

    const fo = document.createElementNS(SVG_NS, "foreignObject");
    fo.setAttribute("x", "8");
    fo.setAttribute("y", "0");
    fo.setAttribute("width", String(PREVIEW_WIDTH));
    fo.setAttribute("height", String(PREVIEW_HEIGHT));
    fo.style.pointerEvents = "none"; // Ziehen/Auswählen der Kachel bleibt unverändert möglich.

    const img = document.createElement("img");
    img.dataset.previewNodeId = nodeId;
    img.src = previewSnapshotUrl(nodeId);
    img.alt = tt("flow.a50d91");
    img.style.cssText = `display:none;width:${PREVIEW_WIDTH}px;height:${PREVIEW_HEIGHT}px;object-fit:cover;background:var(--omp-bg);border:1px solid var(--omp-border);border-radius:0;`;

    // Nutzerfund 2026-08-21: ohne Sender (kein verbundener Edge) liefert
    // `/preview` 503 statt eines JPEGs — dann zeigte der Browser sein
    // natives "broken image"-Icon, ohne jede Erklärung. Jetzt bleibt das
    // `<img>` bis zum ersten erfolgreichen Frame versteckt, ein Text
    // "nicht verbunden" füllt die Kachel stattdessen; `#ensurePreviewPolling`
    // setzt `img.src` alle 200ms neu, load/error toggeln dieselben zwei
    // Elemente bei jedem Poll erneut.
    const notConnected = document.createElement("div");
    notConnected.textContent = tt("flow.08fd3e");
    notConnected.style.cssText = `display:flex;align-items:center;justify-content:center;width:${PREVIEW_WIDTH}px;height:${PREVIEW_HEIGHT}px;background:var(--omp-bg);border:1px solid var(--omp-border);border-radius:0;color:var(--omp-text-dim,#888);font-size:11px;`;
    img.addEventListener("load", () => {
      img.style.display = "block";
      notConnected.style.display = "none";
    });
    img.addEventListener("error", () => {
      img.style.display = "none";
      notConnected.style.display = "flex";
    });

    // Untertitel als HTML-Overlay über der Vorschau (nicht ins Bild gerendert).
    const subtitle = document.createElement("div");
    subtitle.style.cssText =
      `position:absolute;left:4%;right:4%;bottom:12%;text-align:center;color:#fff;font-weight:600;` +
      `font-size:${Math.max(8, Math.round(PREVIEW_WIDTH / 22))}px;line-height:1.2;white-space:pre-line;pointer-events:none;` +
      `text-shadow:0 0 2px #000,0 0 2px #000,1px 1px 1px #000;`;

    fo.appendChild(img);
    fo.appendChild(notConnected);
    fo.appendChild(subtitle);
    this.#previewElementsById.set(nodeId, { fo, img, notConnected, subtitle });
    return fo;
  }

  // Räumt Vorschau-Zustand (Wiederverwendungs-Cache, Poll-Timer,
  // "hat Vorschau"-Flag) für Node-IDs auf, die im frisch geladenen Graph
  // nicht mehr vorkommen — ohne das liefe der 500ms-Poll-Timer eines
  // gelöschten Nodes über die gesamte restliche Sitzungsdauer leer
  // weiter (CPU-/Netzwerk-Leck, s. Nutzerwarnung 2026-08-24 "achte auf
  // CPU burning" — bestand bereits vor dem Wiederverwendungs-Cache oben,
  // der zusätzlich ein <img>-Element pro je einmal gesehener Node-ID
  // hielte, wenn hier nicht aufgeräumt würde). Läuft nach jedem
  // `#fetchAndRender()` (Poll-Intervall bzw. SSE-getriggerter Refresh),
  // O(aktuelle Node-Zahl) statt O(jemals gesehene Node-Zahl).
  #cleanupStalePreviewState() {
    const liveIds = new Set(this.#graph.nodes.map((n) => n.id));
    for (const [nodeId, timer] of this.#previewPollTimerById) {
      if (liveIds.has(nodeId)) continue;
      clearInterval(timer);
      this.#previewPollTimerById.delete(nodeId);
      this.#previewElementsById.delete(nodeId);
      this.#subtitleSupportedById.delete(nodeId);
      this.#hasPreviewById.delete(nodeId);
    }
  }

  // Ein Timer pro Node-ID, unabhängig von `#render()`-Aufrufen gestartet
  // (sonst müsste jeder Poll-Tick einen vollen Canvas-Re-Render auslösen,
  // s. `previewSnapshotUrl`-Kommentar) — aktualisiert stattdessen direkt
  // das/die im DOM stehende(n) `<img>`, falls die Kachel gerade sichtbar
  // gerendert ist.
  #ensurePreviewPolling(nodeId: string) {
    if (this.#previewPollTimerById.has(nodeId)) return;
    const timer = setInterval(() => {
      const url = previewSnapshotUrl(nodeId);
      this.#svg.querySelectorAll<HTMLImageElement>(`img[data-preview-node-id="${nodeId}"]`).forEach((img) => {
        // Nutzerfund 2026-08-21 ("viewer/multiviewer zeigt immer wieder
        // 'not connected' für einzelne Frames"): `img.src` wurde hier
        // BLIND im Takt neu gesetzt, unabhängig davon, ob der vorherige
        // Request schon fertig war. War der Server bei EINEM Tick auch
        // nur etwas langsamer als das Poll-Intervall (normale Jitter
        // unter Last, kein echter Verbindungsabbruch), riss das
        // Neusetzen von `src` den noch laufenden Request ab — und ein
        // vom Browser abgebrochener Bild-Request feuert `error`, exakt
        // wie ein echter Fehler. `img.complete` ist erst wahr, sobald
        // der vorherige Request (Erfolg ODER Fehler) tatsächlich
        // abgeschlossen ist — bis dahin diesen Tick überspringen, statt
        // ihn abzubrechen.
        if (!img.complete) return;
        img.src = url;
      });
      // Untertitel-Text nachführen (nur Nodes mit `subtitle`-Parameter)
      if (this.#subtitleSupportedById.get(nodeId) !== false) {
        apiFetch(`/api/v1/nodes/${nodeId}/params/subtitle`)
          .then((res) => {
            if (!res.ok) {
              this.#subtitleSupportedById.set(nodeId, false);
              return null;
            }
            this.#subtitleSupportedById.set(nodeId, true);
            return res.json();
          })
          .then((body) => {
            const el = this.#previewElementsById.get(nodeId)?.subtitle;
            if (el && body) el.textContent = typeof body.value === "string" ? body.value : "";
          })
          .catch(() => {});
      }
    }, PREVIEW_POLL_INTERVAL_MS);
    this.#previewPollTimerById.set(nodeId, timer);
  }

  #maybeFetchPreviewUrl(nodeId: string) {
    if (this.#hasPreviewById.has(nodeId) || this.#previewFetchInFlight.has(nodeId)) return;
    this.#previewFetchInFlight.add(nodeId);
    apiFetch(`/api/v1/nodes/${nodeId}/params/previewUrl`)
      .then((res) => (res.ok ? res.json() : null))
      .then((body) => {
        const has = !!(body && typeof body.value === "string" && body.value);
        this.#hasPreviewById.set(nodeId, has);
        if (has) this.#render();
      })
      .catch(() => {
        this.#hasPreviewById.set(nodeId, false);
      })
      .finally(() => {
        this.#previewFetchInFlight.delete(nodeId);
        if (this.#reArrangeUntil > 0 && this.#previewFetchInFlight.size === 0) {
          const pending = Date.now() < this.#reArrangeUntil;
          this.#reArrangeUntil = 0;
          if (pending) this.#autoArrange(true);
        }
      });
  }

  #renderPort(
    port: GraphPort,
    index: number,
    count: number,
    side: PortSide,
    nodePos: Point,
    height: number,
    parent: SVGGElement,
    reservedBottom = 0,
  ): SVGCircleElement {
    const world = portPosition(
      nodePos.x,
      nodePos.y,
      height,
      index,
      count,
      side,
      reservedBottom,
    );
    const cx = world.x - nodePos.x;
    const cy = world.y - nodePos.y;
    const circle = document.createElementNS(SVG_NS, "circle");
    circle.setAttribute("cx", String(cx));
    circle.setAttribute("cy", String(cy));
    circle.setAttribute("r", "5.5");
    // Farbe primär nach Format (Nutzerfund 2026-07-12: zwei Output-Ports
    // desselben Nodes — z. B. omp-sources Video-/Audio-Sender — waren
    // beide gleich eingefärbt, nur nach input/output unterscheidbar, nicht
    // nach Format); input/output bleibt über die Randfarbe erkennbar.
    circle.setAttribute("fill", portColor(port.format, port.label));
    circle.setAttribute("stroke", "var(--omp-surface)");
    circle.setAttribute("stroke-width", "1.5");
    circle.setAttribute("data-role", "port");
    circle.setAttribute("data-port-id", port.id);
    circle.setAttribute("data-port-side", side);
    circle.setAttribute("data-format", port.format);
    const titleEl = document.createElementNS(SVG_NS, "title");
    titleEl.textContent = port.label;
    circle.appendChild(titleEl);
    // Immer sichtbares Kurz-Label (Nutzerfund 2026-07-16): bisher stand
    // der Port-Name nur im Hover-Tooltip — an einer Kachel mit mehreren
    // Ports desselben Typs (PGM/PST, Fill/Key) war von außen nicht
    // erkennbar, welcher Port welches Signal führt. `pointer-events:none`,
    // damit der Text keine eigenen Drag/Click-Events abfängt (die bleiben
    // exklusiv am `circle`, s. Aufrufer).
    //
    // Format-Kürzel (V/A/D/K, Nutzerfund 2026-07-16 Nachtrag: Farbe
    // allein verlangt, die Legende auswendig zu kennen) als eigenes,
    // in der Port-Farbe eingefärbtes `<tspan>` vor dem Rollen-Text —
    // steht so IM Text selbst, nicht nur an der (evtl. schwer zu
    // unterscheidenden) Kreisfarbe.
    const text = document.createElementNS(SVG_NS, "text");
    text.setAttribute("y", String(cy + 3));
    text.setAttribute("font-size", "9");
    text.setAttribute("pointer-events", "none");
    if (side === "input") {
      text.setAttribute("x", String(cx + 8));
    } else {
      text.setAttribute("x", String(cx - 8));
      text.setAttribute("text-anchor", "end");
    }
    const formatTspan = document.createElementNS(SVG_NS, "tspan");
    formatTspan.setAttribute("fill", portColor(port.format, port.label));
    formatTspan.setAttribute("font-weight", "bold");
    formatTspan.textContent = formatAbbrev(port.format, port.label);
    const roleTspan = document.createElementNS(SVG_NS, "tspan");
    roleTspan.setAttribute("fill", "var(--omp-text-dim)");
    roleTspan.textContent = ` ${portShortLabel(port.label)}`;
    // Reihenfolge im Markup bleibt Format-vor-Rolle unabhängig von der
    // Seite — bei Ausgängen (rechte Kante) sorgt `text-anchor=end`
    // allein für die optische Rechtsbündigkeit.
    text.append(formatTspan, roleTspan);
    parent.appendChild(text);
    parent.appendChild(circle);
    return circle;
  }

  // Legende der Verbindungsfarben (unten links, einklappbar; Zustand je Browser gemerkt). Die Farben stehen in #renderEdge.
  #buildEdgeLegend(): HTMLElement {
    const KEY = "omp.flow.edgeLegend";
    let open = true;
    try {
      open = localStorage.getItem(KEY) !== "0";
    } catch { /* ohne Speicher: offen */ }
    const box = document.createElement("div");
    box.setAttribute("data-role", "edge-legend");
    box.style.cssText =
      "position:absolute;left:calc(var(--omp-palette-w) + 10px);bottom:44px;z-index:9;box-sizing:border-box;" +
      "background:var(--omp-surface);color:var(--omp-text);border:1px solid var(--omp-border);" +
      "font-family:var(--omp-font);font-size:var(--omp-font-size-xs);padding:4px 8px;";
    const head = document.createElement("button");
    head.style.cssText = "all:unset;cursor:pointer;font-weight:600;display:flex;justify-content:space-between;gap:12px;width:100%;";
    head.title = tt("flow.legend.toggle");
    const rows = document.createElement("div");
    const entries: [string, string, string][] = [
      ["var(--omp-accent-cyan)", "", tt("flow.legend.active")],
      ["var(--omp-error)", "8 5", tt("flow.legend.stalled")],
      ["var(--omp-warning, #e8a33d)", "8 5", tt("flow.legend.degraded")],
      ["#5b8def", "16 6", tt("flow.legend.throttled")],
      ["#6b7590", "1 6", tt("flow.legend.unmeasured")],
      ["#4a5a78", "", tt("flow.legend.idle")],
      ["#ffffff", "", tt("flow.legend.selected")],
      ["#b794f6", "6 4", tt("flow.legend.bridge")],
      ["var(--omp-error)", "6 4", tt("flow.legend.zone")],
    ];
    for (const [color, dash, text] of entries) {
      const row = document.createElement("div");
      row.style.cssText = "display:flex;align-items:center;gap:8px;min-height:18px;white-space:nowrap;";
      const svg = document.createElementNS(SVG_NS, "svg");
      svg.setAttribute("width", "28");
      svg.setAttribute("height", "6");
      const ln = document.createElementNS(SVG_NS, "line");
      for (const [k, v] of Object.entries({ x1: "1", y1: "3", x2: "27", y2: "3", stroke: color, "stroke-width": "2", "stroke-linecap": "round" })) ln.setAttribute(k, v);
      if (dash) ln.setAttribute("stroke-dasharray", dash);
      svg.appendChild(ln);
      row.append(svg, document.createTextNode(text));
      rows.appendChild(row);
    }
    const values = document.createElement("label");
    values.style.cssText = "display:flex;align-items:center;gap:6px;min-height:22px;cursor:pointer;white-space:nowrap;border-top:1px solid var(--omp-border);margin-top:4px;";
    const check = document.createElement("input");
    check.type = "checkbox";
    check.checked = this.#showEdgeValues;
    check.addEventListener("change", () => {
      this.#showEdgeValues = check.checked;
      try {
        localStorage.setItem("omp.flow.edgeValues", check.checked ? "1" : "0");
      } catch { /* nur Komfort */ }
      this.#render();
    });
    values.append(check, document.createTextNode(tt("flow.legend.values")));
    rows.appendChild(values);
    const apply = () => {
      const label = document.createElement("span");
      label.textContent = tt("flow.legend.title");
      const sign = document.createElement("span");
      sign.textContent = open ? "–" : "+";
      head.replaceChildren(label, sign);
      rows.style.display = open ? "block" : "none";
    };
    head.addEventListener("click", () => {
      open = !open;
      try {
        localStorage.setItem(KEY, open ? "1" : "0");
      } catch { /* nur Komfort */ }
      apply();
    });
    apply();
    box.append(head, rows);
    return box;
  }

  #renderEdge(edge: GraphEdge): SVGElement | null {
    const fromLoc = this.#portLocation.get(edge.fromSender);
    const toLoc = this.#portLocation.get(edge.toReceiver);
    if (!fromLoc || !toLoc) return null;
    if (fromLoc.tileId === toLoc.tileId) return null; // auf dieser Ebene vollständig intern

    const from = this.#portWorldPosition(fromLoc);
    const to = this.#portWorldPosition(toLoc);

    const selected = edge.id === this.#selectedEdgeId;
    const mxlZoneWarning = this.#isCrossZoneMxlEdge(edge, fromLoc.tileId, toLoc.tileId);
    // Domain-Ansicht: eine Kante über die Zonengrenze kann es nur über eine Domain-Brücke geben (die API lehnt alles andere
    // ab) — sie ist gewollt und wird deshalb nicht als Warnung (rot) gezeichnet, sondern als Brücken-Kante.
    const bridgeEdge = mxlZoneWarning && this.#zoneMode === "domain";
    const midX = (from.x + to.x) / 2;
    const path = document.createElementNS(SVG_NS, "path");
    path.setAttribute(
      "d",
      `M ${from.x} ${from.y} C ${midX} ${from.y}, ${midX} ${to.y}, ${to.x} ${to.y}`,
    );
    // Der Empfänger (oder Sender) dieser Leitung meldet ein Problem: rot, gestrichelt, mit Warnzeichen und Text.
    const problem = this.#graph.nodes
      .flatMap((n) => n.problems ?? [])
      .filter((p) => p.port === edge.toReceiver || p.port === edge.fromSender)
      .map((p) => p.message)
      .join("\n");
    // Gemessener Zustand (steht, gedrosselt …): nur an angelegten, aktiven Leitungen und nach Problemen/Warnungen.
    const media = edge.state === "active" && !problem ? edge.media : undefined;
    const mediaStyle = edgeMediaStyle(media);
    const locale = document.documentElement.lang === "en" ? "en-GB" : "de-DE";
    path.setAttribute("fill", "none");
    path.setAttribute(
      "stroke",
      selected ? "#ffffff" : problem ? "var(--omp-error)" : bridgeEdge ? "#b794f6" : mxlZoneWarning ? "var(--omp-error)" : edge.state !== "active" ? "#4a5a78" : mediaStyle?.color ?? "var(--omp-accent-cyan)",
    );
    if (mediaStyle?.dash) path.setAttribute("stroke-dasharray", mediaStyle.dash);
    if (media) path.setAttribute("data-media", media.state);
    path.setAttribute("stroke-width", selected ? "3" : "2");
    path.setAttribute("stroke-linecap", "round");
    if (mxlZoneWarning || problem) path.setAttribute("stroke-dasharray", "6 4");
    if (problem) path.setAttribute("data-problem", "true");
    path.setAttribute("data-role", "edge");
    path.setAttribute("data-id", edge.id);
    path.style.cursor = "pointer";
    const mediaTitle = edgeMediaTitle(media, tLoose, locale);
    if (mxlZoneWarning || mediaTitle) {
      const title = document.createElementNS(SVG_NS, "title");
      title.textContent = [mxlZoneWarning ? (bridgeEdge ? tt("flow.domainView.bridgeEdge") : MXL_ZONE_WARNING_TITLE) : null, mediaTitle].filter(Boolean).join("\n");
      path.appendChild(title);
    }
    path.addEventListener("pointerdown", (ev) => {
      ev.stopPropagation();
      this.#selectedEdgeId = edge.id;
      this.#selectedIfcEdge = null;
      this.#render();
    });
    const short = this.#showEdgeValues ? edgeMediaValue(media, tLoose, locale) : edgeMediaLabel(media, tLoose, locale);
    if (!problem && short) {
      // Kurztext nur bei Abweichung, als Überlagerung (ändert keine Anordnung).
      const group = document.createElementNS(SVG_NS, "g");
      const note = document.createElementNS(SVG_NS, "text");
      note.setAttribute("x", String(midX));
      note.setAttribute("y", String((from.y + to.y) / 2 - 6));
      note.setAttribute("text-anchor", "middle");
      note.setAttribute("data-role", "edge-media");
      note.setAttribute("style", `fill:${mediaStyle?.color ?? "var(--omp-text)"};font:600 12px var(--omp-font);paint-order:stroke;stroke:var(--omp-bg,#111);stroke-width:3px;pointer-events:none;`);
      note.textContent = short;
      group.append(path, note);
      return group;
    }
    if (!problem) return path;
    path.setAttribute("stroke-width", "3");
    const group = document.createElementNS(SVG_NS, "g");
    const mark = document.createElementNS(SVG_NS, "text");
    mark.setAttribute("x", String(midX));
    mark.setAttribute("y", String((from.y + to.y) / 2 - 6));
    mark.setAttribute("text-anchor", "middle");
    mark.setAttribute("data-role", "edge-problem");
    mark.setAttribute("style", "fill:var(--omp-error);font:600 12px var(--omp-font);paint-order:stroke;stroke:var(--omp-bg,#111);stroke-width:3px;cursor:help;");
    // Kurztext an der Leitung (ohne Fehlercode, bis zum ersten Doppelpunkt/Klammer), alles Weitere im Tooltip.
    mark.textContent = `⚠ ${problem.replace(/^\[OMP-\d+\] /, "").split(/[:(\n]/)[0].trim().slice(0, 48)}`;
    const title = document.createElementNS(SVG_NS, "title");
    title.textContent = problem;
    mark.appendChild(title);
    const target = this.#graph.nodes.find((n) => n.inputs.some((p) => p.id === edge.toReceiver));
    mark.addEventListener("pointerdown", (ev) => ev.stopPropagation());
    mark.addEventListener("click", (ev) => {
      ev.stopPropagation();
      if (target) openNodeDiagnosis(target.id, target.label);
    });
    group.append(path, mark);
    return group;
  }

  // Kapitel 13 Teil 2 (docs/END-GOAL-FEATURES.md §13.3): "eine Kante
  // zwischen Kacheln verschiedener Zonen, deren Ports MXL-Format
  // tragen, wird im Warn-Stil gerendert" — advisory, kein Blockieren
  // (harte Durchsetzung wäre Graph-API-Arbeit, bewusst spätere Stufe).
  // Nur relevant, solange die Host-Ansicht tatsächlich sichtbar ist
  // (Root-Scope, s. #buildHostZoneLayer-Doku) — außerhalb hat "Zone"
  // keine Bedeutung.
  #isCrossZoneMxlEdge(edge: GraphEdge, fromTileId: string, toTileId: string): boolean {
    if (!this.#hostViewEnabled || this.#scope !== null) return false;
    if (this.#portTransport.get(edge.fromSender) !== TRANSPORT_MXL) return false;
    // Gruppen im geöffneten Workflow haben keine eigene Zone: maßgeblich ist der Node hinter dem Port.
    const nodeOf = (tileId: string, portId: string) =>
      workflowGroupIdFromTileId(tileId) === null
        ? tileId
        : this.#graph.nodes.find((n) => [...n.inputs, ...n.outputs].some((p) => p.id === portId))?.id ?? tileId;
    return this.#zoneIdForTileId(nodeOf(fromTileId, edge.fromSender)) !== this.#zoneIdForTileId(nodeOf(toTileId, edge.toReceiver));
  }

  #portWorldPosition(loc: PortLocation): Point {
    const tilePos = this.#positions[loc.tileId] ?? { x: 0, y: 0 };
    const height = this.#tileHeightById.get(loc.tileId) ?? nodeHeight(0, 0);
    return portPosition(
      tilePos.x,
      tilePos.y,
      height,
      loc.index,
      loc.count,
      loc.side,
      this.#hasPreviewById.get(loc.tileId) ? PREVIEW_RESERVED : 0,
    );
  }

  #findPortWorldPosition(portId: string): Point | null {
    const loc = this.#portLocation.get(portId);
    return loc ? this.#portWorldPosition(loc) : null;
  }

  #onTilePointerDown(ev: PointerEvent, tileId: string) {
    ev.stopPropagation();
    // Nur die linke Taste startet einen Drag.
    if (ev.button !== 0) return;
    if (ev.shiftKey) {
      this.#toggleSelection(tileId);
      return;
    }
    // Nur neu rendern, wenn sich die Auswahl tatsächlich ändert — ein
    // Re-Render bei jedem Klick tauscht den DOM-Knoten aus und verhindert,
    // dass der Browser einen Doppelklick auf dieselbe Kachel erkennt.
    if (this.#selectedIds.size > 0) {
      this.#selectedIds = new Set();
      this.#render();
    }
    (ev.currentTarget as Element).setPointerCapture(ev.pointerId);
    const startWorld = this.#positions[tileId] ?? { x: 0, y: 0 };
    this.#drag = {
      kind: "node",
      nodeId: tileId,
      startScreen: this.#screenPoint(ev),
      startWorld,
      moved: false,
    };
  }

  #toggleSelection(tileId: string) {
    if (this.#selectedIds.has(tileId)) {
      this.#selectedIds.delete(tileId);
    } else {
      this.#selectedIds.add(tileId);
    }
    this.#render();
  }

  #onOutputPortPointerDown(ev: PointerEvent, port: GraphPort) {
    ev.stopPropagation();
    if (ev.button !== 0) return; // nur linke Taste verbindet
    this.#svg.setPointerCapture(ev.pointerId);
    const fromWorld = this.#findPortWorldPosition(port.id) ?? { x: 0, y: 0 };
    this.#drag = {
      kind: "connect",
      fromPortId: port.id,
      fromFormat: port.format,
      fromWorld,
      currentScreen: this.#screenPoint(ev),
    };
    this.#highlightIncompatiblePorts(port.format);
    this.#updateRubberBand();
  }

  // Kap. 88: Ziehen von einem Workflow-Ausgang (virtueller Pad). Gleiche Gummiband-Mechanik wie beim echten Port; die
  // Zielprüfung nach Format geschieht erst beim Ablegen, weil ein Ausgang mehrere Medienarten bündeln kann.
  #startWorkflowOutputDrag(ev: PointerEvent, workflowId: string, output: string, fromWorld: Point) {
    if (ev.button !== 0) return;
    this.#svg.setPointerCapture(ev.pointerId);
    this.#drag = {
      kind: "connect",
      fromPortId: `workflow-output:${workflowId}:${output}`,
      fromFormat: "",
      fromWorld,
      currentScreen: this.#screenPoint(ev),
      fromWorkflowOutput: { workflowId, output },
    };
    this.#updateRubberBand();
  }

  async #workflowInterface(workflowId: string): Promise<
    { outputs: { name: string; members: { portId?: string; format?: string; available: boolean }[] }[] } | null
  > {
    try {
      const res = await apiFetch(`/api/v1/workflows/${encodeURIComponent(workflowId)}/interface`);
      return res.ok ? await res.json() : null;
    } catch {
      return null;
    }
  }

  // Sender-IDs (mit Format) eines Workflow-Ausgangs; leer, wenn der Workflow nicht läuft.
  async #workflowOutputSenders(workflowId: string, output: string): Promise<{ id: string; format: string }[]> {
    const ifc = await this.#workflowInterface(workflowId);
    const out = ifc?.outputs.find((o) => o.name === output);
    return (out?.members ?? []).filter((m) => m.available && m.portId).map((m) => ({ id: m.portId!, format: m.format ?? "" }));
  }

  // Schaltet Sender auf einen Workflow-Eingang (Orchestrator: IS-05 bzw. Anheften im Mischer).
  async #connectToWorkflowInput(
    workflowId: string,
    input: string,
    senderIds: string[],
    feed?: { workflowId: string; output: string },
  ) {
    if (senderIds.length === 0) {
      this.#showToast(tt("wfi.notRunning"));
      return;
    }
    try {
      const res = await apiFetch(
        `/api/v1/workflows/${encodeURIComponent(workflowId)}/interface/inputs/${encodeURIComponent(input)}/connect`,
        { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ senderIds, feed }) },
      );
      if (!res.ok) {
        this.#showToast(tt("flow.eeaf61", { p0: (await res.text()).trim() || res.status }), this.#traceToastAction(res));
        return;
      }
      this.#showToast(tt("wfi.connected", { p0: input }));
      await this.#queueFetchAndRender();
    } catch (err) {
      this.#showToast(tt("flow.eeaf61", { p0: err }));
    }
  }

  #onPointerDown(ev: PointerEvent) {
    if (this.#drag) return;
    this.#selectedEdgeId = null;
    if (this.#selectedIfcEdge) {
      this.#selectedIfcEdge = null;
      this.#render();
    }

    if (ev.shiftKey) {
      this.#svg.setPointerCapture(ev.pointerId);
      this.#drag = { kind: "select", startScreen: this.#screenPoint(ev) };
      return;
    }

    if (this.#selectedIds.size > 0) {
      this.#selectedIds = new Set();
      this.#render();
    }
    this.#svg.setPointerCapture(ev.pointerId);
    this.#drag = {
      kind: "pan",
      startScreen: this.#screenPoint(ev),
      startViewport: { ...this.#viewport },
      moved: false,
    };
  }

  #onPointerMove(ev: PointerEvent) {
    if (!this.#drag) return;
    const current = this.#screenPoint(ev);

    if (this.#drag.kind === "pan") {
      const dx = current.x - this.#drag.startScreen.x;
      const dy = current.y - this.#drag.startScreen.y;
      if (Math.hypot(dx, dy) >= DRAG_THRESHOLD_PX) this.#drag.moved = true;
      this.#viewport = {
        x: this.#drag.startViewport.x + dx,
        y: this.#drag.startViewport.y + dy,
        scale: this.#drag.startViewport.scale,
      };
      this.#applyViewportTransform();
      return;
    }

    if (this.#drag.kind === "connect") {
      this.#drag = { ...this.#drag, currentScreen: current };
      this.#updateRubberBand();
      return;
    }

    if (this.#drag.kind === "select") {
      this.#updateSelectionRect(this.#drag.startScreen, current);
      return;
    }

    if (this.#drag.kind === "zone-resize") {
      const dxScreen = current.x - this.#drag.startScreen.x;
      const dxWorld = dxScreen / this.#viewport.scale;
      const width = Math.max(HOST_ZONE_MIN_LANE_WIDTH, Math.round(this.#drag.startWidth + dxWorld));
      this.#hostZoneWidths[this.#drag.zoneId] = width;
      this.#render();
      return;
    }

    const dxScreen = current.x - this.#drag.startScreen.x;
    const dyScreen = current.y - this.#drag.startScreen.y;
    // Klick-Toleranz: Mausjitter unterhalb der Schwelle löst noch keinen
    // Re-Render aus — sonst tauscht ein "zittriger" Klick den DOM-Knoten
    // aus und der Browser erkennt einen nachfolgenden Doppelklick nicht
    // mehr auf derselben Kachel.
    if (Math.hypot(dxScreen, dyScreen) < DRAG_THRESHOLD_PX) return;
    this.#drag.moved = true;

    const dxWorld = dxScreen / this.#viewport.scale;
    const dyWorld = dyScreen / this.#viewport.scale;
    let nextPos = {
      x: this.#drag.startWorld.x + dxWorld,
      y: this.#drag.startWorld.y + dyWorld,
    };
    // Nutzerentscheidung 2026-08-14: Drag bleibt in der Host-Ansicht immer
    // innerhalb der eigenen (datengetriebenen) Zonen-Box geklemmt — sie
    // "hüpft" also nie mehr über den Rahmen hinaus oder landet in der
    // Lücke zwischen zwei Lanes (Nutzerfund). Umzug auf einen anderen Host
    // läuft seitdem ausschließlich über das Kontextmenü
    // (#openHostMigrateMenu), nicht mehr per Drag über die Zonengrenze.
    // Nicht in der geöffneten Workflow-Ansicht: dort gibt es keine Zonen, die Klemme risse die Kachel nach unten weg.
    if (this.#hostViewEnabled && this.#scope === null && !this.#workflowEditId) {
      nextPos = this.#clampToOwnZone(this.#drag.nodeId, nextPos);
    }
    this.#positions[this.#drag.nodeId] = nextPos;
    this.#render();
  }

  #onPointerUp(ev: PointerEvent) {
    if (this.#drag?.kind === "node") {
      if (this.#drag.moved) {
        this.#dropOnFolder(this.#drag.nodeId);
        if (this.#hostViewEnabled && this.#scope === null && workflowIdFromTileId(this.#drag.nodeId) !== null) {
          this.#arrangeIntoLanes(this.#rootZoneTiles());
          this.#renderDeferred = true;
        }
        this.#saveLayout();
      } else {
        // Ein reiner Klick (keine Bewegung) auf eine Rollen-Kachel des
        // gerade bearbeiteten Workflows (s. #renderEditableRoleTile)
        // steuert den Klick-zu-Verbinden-Zustand statt das (für so eine
        // synthetische ID ohnehin wirkungslose) Parameter-Panel zu
        // öffnen.
        const roleName = this.#workflowEditId
          ? workflowEditRoleName(this.#workflowEditId, this.#drag.nodeId)
          : null;
        if (roleName !== null) {
          this.#onWorkflowEditRoleClick(roleName);
        } else {
          this.#openParameterPanel(this.#drag.nodeId);
        }
      }
    } else if (this.#drag?.kind === "connect") {
      this.#finishConnect(ev);
    } else if (this.#drag?.kind === "select") {
      this.#finishSelection(ev);
    } else if (this.#drag?.kind === "pan") {
      if (this.#drag.moved) {
        // Pan-Zustand mitpersistieren (Nutzerfund 2026-07-12): sonst
        // zeigt ein Reload wieder IDENTITY_VIEWPORT, auch wenn die
        // gespeicherten Kachel-Positionen längst außerhalb davon liegen.
        this.#saveLayout();
      } else {
        this.#closePanel();
      }
    } else if (this.#drag?.kind === "zone-resize") {
      this.#saveLayout();
    }
    this.#drag = null;
    if (this.#renderDeferred) {
      this.#renderDeferred = false;
      this.#render();
    }
  }

  // Nutzerfund 2026-08-14 ("Bug 1"): Kacheln durften beim Ziehen in der
  // Host-Ansicht beliebig weit aus ihrer Zonen-Box heraus wandern — z. B.
  // in die Lücke zwischen zwei Lanes, wo kein Drop-Ziel mehr erkannt wurde
  // und die Kachel dort einfach liegen blieb (kein gültiges Umzugsziel,
  // aber auch kein Zurückspringen). Klemmt eine Kachel-Position auf die
  // X-Spanne ihrer eigenen (datengetriebenen, s. #zoneIdForTileId) Zone
  // und mindestens auf die Höhe unterhalb des Zonen-Headers — sie kann
  // die eigene Box also nie mehr optisch verlassen. Umzug auf einen
  // anderen Host läuft seitdem nur noch übers Kontextmenü
  // (#openHostMigrateMenu), nicht mehr per Drag über die Zonengrenze
  // (Nutzerentscheidung 2026-08-14).
  //
  // Nutzerfund 2026-08-14 (Nachtrag, Revert): eine feste Obergrenze für Y
  // (analog zur X-Obergrenze, "Geschwister-Höhe ohne die gezogene
  // Kachel") klang symmetrisch, fror eine Kachel aber komplett fest,
  // sobald sie die EINZIGE ihrer Zone war (Geschwister-Höhe = leere
  // Box, praktisch kein Spielraum — "Neue Gruppe" als einzige Kachel in
  // "Orchestrator-Host (lokal)" ließ sich dadurch gar nicht mehr nach
  // unten bewegen, die Box "skalierte nicht mehr mit"). Y bekommt daher
  // bewusst NUR eine Untergrenze, X dagegen beide (dort ist "die Lane
  // hat eine feste Breite" der eigentliche, gewünschte Fall) — die Box
  // wächst nach unten weiterhin frei mit (#zoneContentBottom, von
  // #buildHostZoneLayer gelesen), wie sie es schon vor Bug 1 tat.
  #clampToOwnZone(tileId: string, pos: Point): Point {
    // Workflow-Kacheln sitzen fest im Unterbereich „Workflows“ ihrer Zone.
    // Gibt es Ordner, lassen sie sich ziehen (auf den Ordner ablegen); sonst rücken sie beim Loslassen zurück.
    const workflowId = workflowIdFromTileId(tileId);
    if (workflowId !== null && this.#positions[tileId]) {
      return !workflowId.startsWith(FOLDER_PREFIX) && this.#workflowsInScope().some((wf) => wf.folderCounts) ? pos : this.#positions[tileId];
    }
    const rootTiles = this.#rootZoneTiles();
    const zoneId = this.#zoneIdForTileId(tileId);
    const range = this.#zoneXRange(rootTiles, zoneId);
    if (!range) return pos;
    const minX = range.xMin + 8;
    const maxX = Math.max(minX, range.xMax - NODE_WIDTH - 8);
    const minY = HOST_ZONE_HEADER_HEIGHT + HOST_ZONE_MARGIN + this.#zoneTopInset(zoneId);
    return {
      x: Math.min(Math.max(pos.x, minX), maxX),
      y: Math.max(pos.y, minY),
    };
  }

  // Liefert die X-Spanne [xMin, xMax) der Lane einer bekannten Zonen-ID,
  // für #clampToOwnZone oben — dieselbe Lane-Reihenfolge/-Breite wie
  // #arrangeIntoLanes/#buildHostZoneLayer (#laneOffsets/#laneWidth).
  #zoneXRange(tiles: TileSpec[], zoneId: string): { xMin: number; xMax: number } | null {
    const laneX = this.#laneOffsets(tiles).get(zoneId);
    if (laneX === undefined) return null;
    return { xMin: laneX, xMax: laneX + this.#laneWidth(zoneId) };
  }

  // Kapitel 13 Teil 3 (§13.4: "Umzug"), Umsetzung seit Bug 1 (2026-08-14)
  // per ⇄-Knopf statt Drag (s. #clampToOwnZone-Doku; früher Rechtsklick) — der Knopf an
  // einer Instanz-Kachel in der Host-Ansicht öffnet ein Menü mit
  // allen anderen echten Hosts. Für eine eigenständige Instanz ruft die
  // Auswahl #confirmAndMigrateInstance() (wie zuvor der Drag-Pfad); für
  // eine Workflow-Rollen-Kachel (nur über die Workflow-Filter-Ansicht in
  // der App-Bar sichtbar, s. #buildTilesForWorkflowFilter — am Root sind
  // Rollen-Nodes sonst zu EINER Workflow-Kachel kollabiert,
  // #renderWorkflowTiles) stattdessen #confirmAndMigrateWorkflowRole()
  // gegen den seit Kapitel 13 Teil 3 fertigen Rollen-Migrate-Endpunkt
  // (`POST /workflows/{id}/roles/{role}/migrate`, s. dortige Backend-
  // Doku in workflow_handlers.go) — bis hierhin (2026-09-11) blockierte
  // ein Toast diesen Zweig als "noch nicht unterstützt", obwohl das
  // Backend bereits fertig war.
  #openHostMigrateMenu(ev: MouseEvent, tileId: string) {
    // Räumt einen etwaigen noch offenen Menü-Zustand (samt seines
    // outsideClick-Listeners) VOR dem Neuaufbau auf — nicht danach: sonst
    // schließt dieser Aufruf sein eigenes, gerade erst sichtbar gemachtes
    // Menü wieder (Bug live gefunden: das Menü blitzte nur für einen
    // synchronen Moment auf und war beim nächsten Check schon wieder
    // `display:none`).
    this.#closeHostMigrateMenu();

    const node = this.#graph.nodes.find((n) => n.id === tileId);
    if (!node || !node.instanceId) return;
    const instanceId = node.instanceId;
    const roleBinding = this.#workflowRoleForNodeId(tileId);

    const currentZone = this.#zoneIdForNodeId(tileId);
    const domainMode = this.#zoneMode === "domain";
    // Domain-Ansicht: ⇄ verschiebt in eine andere MXL-Domain (nicht auf einen anderen Host); Workflow-Rollen ändern ihre
    // Domain in der Workflow-Definition.
    if (domainMode && roleBinding) {
      this.#showToast(tt("flow.domainView.moveWorkflow"));
      return;
    }
    const targets = this.#hostZones(this.#rootZoneTiles()).filter(
      (z) => z.id !== currentZone && z.id !== "unassigned" && z.id !== "mixed",
    );
    if (targets.length === 0) {
      this.#showToast(domainMode ? tt("flow.domainView.moveNone") : tt("flow.7cfa62"));
      return;
    }

    this.#hostMigrateMenu.replaceChildren();
    for (const zone of targets) {
      const item = document.createElement("button");
      item.type = "button";
      item.textContent = zone.label;
      item.style.cssText =
        "display:block;width:100%;text-align:left;padding:6px 12px;background:none;border:none;" +
        "color:inherit;font:inherit;cursor:pointer;white-space:nowrap;";
      item.addEventListener("mouseenter", () => (item.style.background = "var(--omp-surface-raised)"));
      item.addEventListener("mouseleave", () => (item.style.background = "none"));
      item.addEventListener("click", () => {
        this.#closeHostMigrateMenu();
        if (domainMode) {
          void this.#confirmAndChangeDomain(instanceId, node.label, zone.id);
        } else if (roleBinding) {
          void this.#confirmAndMigrateWorkflowRole(roleBinding.workflowId, roleBinding.role, node.label, zone.id, tileId);
        } else {
          void this.#confirmAndMigrateInstance(instanceId, node.label, zone.id);
        }
      });
      this.#hostMigrateMenu.appendChild(item);
    }

    this.#hostMigrateMenu.style.left = `${ev.clientX}px`;
    this.#hostMigrateMenu.style.top = `${ev.clientY}px`;
    this.#hostMigrateMenu.style.display = "block";

    // Schließt bei jedem Klick außerhalb des Menüs — per capture-Phase
    // registriert, damit ein Klick auf eine andere Kachel/den Canvas
    // dahinter zuerst das Menü schließt, nicht dessen eigene Handler
    // auslöst (gleiches Prinzip wie der `blur`-Schutz beim Add-Source-
    // Picker in den Mixer-Node-Bundles).
    const outsideClick = (closeEv: PointerEvent) => {
      if (this.#hostMigrateMenu.contains(closeEv.target as Node)) return;
      this.#closeHostMigrateMenu();
    };
    this.#closeHostMigrateMenuListener = outsideClick;
    document.addEventListener("pointerdown", outsideClick, { capture: true });
  }

  #closeHostMigrateMenu() {
    this.#hostMigrateMenu.style.display = "none";
    if (this.#closeHostMigrateMenuListener) {
      document.removeEventListener("pointerdown", this.#closeHostMigrateMenuListener, { capture: true });
      this.#closeHostMigrateMenuListener = null;
    }
  }

  // Rollenbindung einer Node-ID in einem laufenden Workflow, falls
  // vorhanden — s. #openHostMigrateMenu-Doku.
  #workflowRoleForNodeId(nodeId: string): { workflowId: string; role: string } | null {
    for (const wf of this.#workflows) {
      if (wf.status !== "started") continue;
      for (const [role, rt] of Object.entries(wf.runtime ?? {})) {
        if (rt.nodeId === nodeId) return { workflowId: wf.id, role };
      }
    }
    return null;
  }

  // Domain-Ansicht: eine freistehende Instanz in eine andere MXL-Domain legen (Stop + Start, neue Instanz-ID). Die API lehnt
  // Workflow-Rollen und Instanzen mit Verbindungen ab und sagt warum.
  async #confirmAndChangeDomain(instanceId: string, nodeLabel: string, targetDomain: string) {
    const inst = this.#paletteInstances.find((i) => i.id === instanceId);
    const confirmed = await confirmDialog(tt("flow.domainView.moveConfirm", { node: nodeLabel, domain: targetDomain }), {
      confirmLabel: tt("flow.domainView.moveDo"),
    });
    if (!confirmed) return;
    try {
      const body: Record<string, string> = { domain: targetDomain };
      // Eine Brücke behält ihre Zieldomain.
      const target = instanceTargetDomain(inst);
      if (target) body.targetDomain = target;
      const res = await apiFetch(`/api/v1/instances/${encodeURIComponent(instanceId)}/domain`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      });
      if (!res.ok) this.#showToast(tt("flow.domainView.moveFail", { msg: (await res.text()).trim() || String(res.status) }));
    } catch (err) {
      this.#showToast(tt("flow.domainView.moveFail", { msg: String(err) }));
    }
  }

  async #confirmAndMigrateInstance(instanceId: string, nodeLabel: string, targetZoneId: string) {
    const targetLabel = this.#hostZones(this.#rootZoneTiles()).find((z) => z.id === targetZoneId)?.label ?? targetZoneId;
    const hostId = targetZoneId === "local" ? "" : targetZoneId;
    const zones = this.#hostZones(this.#rootZoneTiles());
    const confirmed = await confirmMigrate(
      instanceId,
      hostId,
      tt("flow.3d4180", { p0: nodeLabel, p1: targetLabel }),
      tt("flow.cc0806"),
      (id) => zones.find((z) => z.id === (id === "" ? "local" : id))?.label ?? (id === "" ? tt("flow.b40ef3") : id),
    );
    if (!confirmed) return;

    try {
      const res = await apiFetch(`/api/v1/instances/${encodeURIComponent(instanceId)}/migrate`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ targetHostId: targetZoneId === "local" ? "" : targetZoneId }),
      });
      if (!res.ok) {
        const text = await res.text();
        this.#showToast(tt("flow.f6dbd5", { p0: text || res.status }));
      }
    } catch (err) {
      this.#showToast(tt("flow.f6dbd5", { p0: err }));
    }
  }

  // Rollen-Pendant zu #confirmAndMigrateInstance: statt der Instanz-ID
  // geht workflowId+role an den Kapitel-13-Teil-3-Backend-Endpunkt
  // (`Service.MigrateRole`), der intern denselben Make-before-Break-
  // Umzug wie D6 Teil 4 fährt (neue Instanz am Zielhost, Bedienzustand/
  // Connections übernehmen, ERST DANACH die alte stoppen) statt eines
  // einfachen Stop/Start — Bestätigungstext entsprechend angepasst.
  async #confirmAndMigrateWorkflowRole(workflowId: string, role: string, nodeLabel: string, targetZoneId: string, nodeId: string) {
    const targetLabel = this.#hostZones(this.#rootZoneTiles()).find((z) => z.id === targetZoneId)?.label ?? targetZoneId;
    // Vorab warnen, wenn der Node keinen Zustand liefert (404 = keine Route; andere Fehler sagen nichts).
    const noState = (await apiFetch(`/api/v1/nodes/${nodeId}/state`).then((r) => r.status === 404, () => false));
    const confirmed = await confirmDialog(
      tt("flow.e16d95", { p0: nodeLabel, p1: targetLabel }) + (noState ? `\n\n${tt("mig.noState")}` : ""),
      { confirmLabel: tt("flow.cc0806") },
    );
    if (!confirmed) return;

    try {
      const res = await apiFetch(
        `/api/v1/workflows/${encodeURIComponent(workflowId)}/roles/${encodeURIComponent(role)}/migrate`,
        {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ targetHostId: targetZoneId === "local" ? "" : targetZoneId }),
        },
      );
      if (!res.ok) {
        const text = await res.text();
        this.#showToast(tt("flow.07f4ca", { p0: text || res.status }));
      }
    } catch (err) {
      this.#showToast(tt("flow.07f4ca", { p0: err }));
    }
  }

  #onWheel(ev: WheelEvent) {
    ev.preventDefault();
    const factor = ev.deltaY < 0 ? 1.1 : 1 / 1.1;
    this.#viewport = zoomAt(this.#viewport, this.#screenPoint(ev), factor);
    this.#applyViewportTransform();
    // Debounced (Wheel-Events feuern viel zu oft für einen Save pro
    // Event) — derselbe Persistenzgrund wie beim Pan-Ende oben.
    clearTimeout(this.#viewportSaveTimer);
    this.#viewportSaveTimer = setTimeout(() => this.#saveLayout(), 500);
  }

  #screenPoint(ev: MouseEvent): Point {
    const rect = this.#svg.getBoundingClientRect();
    return { x: ev.clientX - rect.left, y: ev.clientY - rect.top };
  }

  #updateSelectionRect(start: Point, current: Point) {
    const x = Math.min(start.x, current.x);
    const y = Math.min(start.y, current.y);
    const w = Math.abs(current.x - start.x);
    const h = Math.abs(current.y - start.y);

    if (!this.#selectionRect) {
      const rect = document.createElementNS(SVG_NS, "rect");
      rect.setAttribute("fill", "rgba(91,155,213,0.15)");
      rect.setAttribute("stroke", "#5b9bd5");
      rect.setAttribute("stroke-dasharray", "4 4");
      rect.setAttribute("data-role", "selection-rect");
      this.#svg.appendChild(rect);
      this.#selectionRect = rect;
    }
    this.#selectionRect.setAttribute("x", String(x));
    this.#selectionRect.setAttribute("y", String(y));
    this.#selectionRect.setAttribute("width", String(w));
    this.#selectionRect.setAttribute("height", String(h));
  }

  #removeSelectionRect() {
    this.#selectionRect?.remove();
    this.#selectionRect = null;
  }

  #finishSelection(ev: PointerEvent) {
    if (this.#drag?.kind !== "select") return;
    const end = this.#screenPoint(ev);
    const worldStart = screenToWorld(this.#drag.startScreen, this.#viewport);
    const worldEnd = screenToWorld(end, this.#viewport);
    this.#removeSelectionRect();

    const minX = Math.min(worldStart.x, worldEnd.x);
    const maxX = Math.max(worldStart.x, worldEnd.x);
    const minY = Math.min(worldStart.y, worldEnd.y);
    const maxY = Math.max(worldStart.y, worldEnd.y);

    const items = this.#itemsAtScope();
    // Im Workflow sind die gezeichneten Kacheln wählbar (Rollen und Gruppen), nicht die des Root-Plans.
    const candidates = this.#workflowEditId ? this.#workflowLevelTileIds() : [...items.nodeIds, ...items.groupIds];
    const selected = candidates.filter((id) => {
      const pos = this.#positions[id];
      if (!pos) return false;
      return pos.x >= minX && pos.x <= maxX && pos.y >= minY && pos.y <= maxY;
    });

    this.#selectedIds = new Set(selected);
    this.#render();
  }

  #highlightIncompatiblePorts(fromFormat: string) {
    // Kap. 88: auch die Kugeln der Workflow-Eingänge — unpassende Medienarten blass, damit man sieht, was dort ankommen kann.
    this.#viewportGroup.querySelectorAll('[data-role="workflow-input-pad"]').forEach((el) => {
      const format = el.getAttribute("data-format") ?? "";
      (el as SVGElement).style.opacity = !format || portsCompatible(fromFormat, format) ? "1" : "0.25";
    });
    const inputs = this.#viewportGroup.querySelectorAll('[data-port-side="input"]');
    inputs.forEach((el) => {
      const format = el.getAttribute("data-format") ?? "";
      const compatible = portsCompatible(fromFormat, format);
      const svgEl = el as SVGElement;
      svgEl.style.opacity = compatible ? "1" : "0.25";
      svgEl.style.pointerEvents = compatible ? "auto" : "none";
    });
  }

  #clearPortHighlights() {
    this.#viewportGroup.querySelectorAll('[data-role="workflow-input-pad"]').forEach((el) => {
      (el as SVGElement).style.opacity = "";
    });
    const ports = this.#viewportGroup.querySelectorAll('[data-role="port"]');
    ports.forEach((el) => {
      const svgEl = el as SVGElement;
      svgEl.style.opacity = "1";
      svgEl.style.pointerEvents = "auto";
    });
  }

  #updateRubberBand() {
    if (this.#drag?.kind !== "connect") return;
    const toWorld = screenToWorld(this.#drag.currentScreen, this.#viewport);
    const from = this.#drag.fromWorld;
    const midX = (from.x + toWorld.x) / 2;
    const d = `M ${from.x} ${from.y} C ${midX} ${from.y}, ${midX} ${toWorld.y}, ${toWorld.x} ${toWorld.y}`;

    if (!this.#rubberBand) {
      const path = document.createElementNS(SVG_NS, "path");
      path.setAttribute("fill", "none");
      path.setAttribute("stroke", "#ffffff");
      path.setAttribute("stroke-width", "2");
      path.setAttribute("stroke-dasharray", "4 4");
      path.setAttribute("data-role", "rubber-band");
      // Kapitel 12 Teil 6 (§22.3 Punkt 1, Rollen-Designer): beim Bau des
      // dortigen, analogen Verbindungs-Drags per Live-Test gefunden und
      // hierher zurückübertragen — ohne dies liegt die Linie beim Loslassen
      // direkt über dem Ziel-Port (ihr Endpunkt IST der Mauszeiger), und
      // document.elementFromPoint() in #finishConnect trifft dann die
      // Linie statt den darunterliegenden Port, die Verbindung scheitert
      // lautlos genau am Zielpunkt. pointer-events:none nimmt die rein
      // dekorative Vorschau-Linie aus dem Hit-Test heraus.
      path.style.pointerEvents = "none";
      this.#viewportGroup.appendChild(path);
      this.#rubberBand = path;
    }
    this.#rubberBand.setAttribute("d", d);
  }

  #removeRubberBand() {
    this.#rubberBand?.remove();
    this.#rubberBand = null;
  }

  #finishConnect(ev: PointerEvent) {
    if (this.#drag?.kind !== "connect") return;
    const fromPortId = this.#drag.fromPortId;

    this.#clearPortHighlights();
    this.#removeRubberBand();

    const virtualFrom = this.#drag.fromWorkflowOutput;
    const target = document.elementFromPoint(ev.clientX, ev.clientY);

    // Kap. 88: Ablage auf einem Workflow-Eingang (virtueller Pad).
    const padEl = target?.closest('[data-role="workflow-input-pad"]');
    if (padEl) {
      const workflowId = padEl.getAttribute("data-workflow-id");
      const input = padEl.getAttribute("data-pad-name");
      if (!workflowId || !input) return;
      if (virtualFrom) {
        void this.#workflowOutputSenders(virtualFrom.workflowId, virtualFrom.output).then((senders) =>
          // Quelle ist ein Workflow-Ausgang: Zuordnung wird dauerhaft gespeichert (überlebt Neustarts beider Workflows).
          this.#connectToWorkflowInput(workflowId, input, senders.map((x) => x.id), {
            workflowId: virtualFrom.workflowId,
            output: virtualFrom.output,
          })
        );
      } else {
        void this.#connectToWorkflowInput(workflowId, input, [fromPortId]);
      }
      return;
    }

    const portEl = target?.closest('[data-role="port"][data-port-side="input"]');
    if (!portEl) return; // Drop außerhalb eines kompatiblen Ports: Kante wird nicht gezeichnet.

    const toPortId = portEl.getAttribute("data-port-id");
    if (!toPortId) return;

    if (virtualFrom) {
      // Workflow-Ausgang auf echten Empfänger: der Sender des Ausgangs mit passender Medienart wird verbunden.
      const toFormat = portEl.getAttribute("data-format") ?? "";
      void this.#workflowOutputSenders(virtualFrom.workflowId, virtualFrom.output).then((senders) => {
        const match = senders.find((x) => portsCompatible(x.format, toFormat));
        if (!match) this.#showToast(senders.length === 0 ? tt("wfi.notRunning") : tt("wfi.noMatch"));
        else void this.#createEdge(match.id, toPortId);
      });
      return;
    }
    this.#createEdge(fromPortId, toPortId);
  }

  // ARCHITECTURE.md §25.1/§25.3 (UMSETZUNG.md D20): der Orchestrator
  // trägt die trace_id einer IS-05-Graph-Operation seit D19 immer im
  // Response-Header X-OMP-Trace-Id, Erfolg UND Fehler (s. httpapi/
  // graph_handlers.go). Ein "Diagnose öffnen"-Toast-Button ist damit
  // ohne jede zusätzliche Anfrage möglich — genau die vom Nutzer
  // benannte Anforderung "wenn z. B. IS-05 fehlschlägt" konkret bedient.
  #traceToastAction(response: Response): { label: string; onClick: () => void } | undefined {
    const traceId = response.headers.get("X-OMP-Trace-Id");
    if (!traceId) return undefined;
    return {
      label: tt("flow.c23a7f"),
      onClick: () => {
        this.dispatchEvent(new CustomEvent("omp-view-trace", { detail: traceId, bubbles: true, composed: true }));
        void this.#highlightTrace(traceId);
      },
    };
  }

  /** MXL-Domains der beiden Enden, wenn sie verschieden sind (dann braucht die Verbindung eine Brücke). */
  #domainCrossing(fromSender: string, toReceiver: string): { from: string; to: string } | null {
    const instanceOf = (side: "inputs" | "outputs", port: string) => {
      const node = this.#graph.nodes.find((n) => n[side].some((p) => p.id === port));
      return node?.instanceId ? this.#paletteInstances.find((i) => i.id === node.instanceId) : undefined;
    };
    const source = instanceOf("outputs", fromSender);
    const from = instanceTargetDomain(source) || instanceDomain(source);
    const to = instanceDomain(instanceOf("inputs", toReceiver));
    return from === to ? null : { from, to };
  }

  /** Verbindung über die Domain-Grenze: nach Rückfrage startet der Orchestrator die Brücke (oder nutzt eine passende). */
  async #createBridgedEdge(fromSender: string, toReceiver: string, domains: { from: string; to: string }) {
    const ok = await confirmDialog(tt("flow.bridge.confirm", { from: domains.from, to: domains.to }), { confirmLabel: tt("flow.bridge.ok") });
    if (!ok) return;
    this.#showToast(tt("flow.bridge.starting"));
    try {
      const response = await apiFetch("/api/v1/graph/domain-bridges", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ from: fromSender, to: toReceiver }),
      });
      if (!response.ok) {
        const text = await response.text();
        this.#showToast(tt("flow.eeaf61", { p0: text || response.status }), this.#traceToastAction(response));
      } else {
        const res = (await response.json()) as { created: boolean };
        this.#showToast(tt(res.created ? "flow.bridge.created" : "flow.bridge.reused"));
      }
      await this.#queueFetchAndRender();
    } catch (err) {
      this.#showToast(tt("flow.eeaf61", { p0: err }));
    }
  }

  async #createEdge(fromSender: string, toReceiver: string) {
    const crossing = this.#domainCrossing(fromSender, toReceiver);
    if (crossing) return await this.#createBridgedEdge(fromSender, toReceiver, crossing);
    try {
      const response = await apiFetch("/api/v1/graph/edges", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ from: fromSender, to: toReceiver }),
      });
      if (!response.ok) {
        const text = await response.text();
        this.#showToast(tt("flow.eeaf61", { p0: text || response.status }), this.#traceToastAction(response));
        return;
      }
      await this.#queueFetchAndRender();
    } catch (err) {
      this.#showToast(tt("flow.eeaf61", { p0: err }));
    }
  }

  #deleteSelectedEdge() {
    const edgeId = this.#selectedEdgeId;
    if (!edgeId) return;
    this.#removeEdge(edgeId);
  }

  async #removeEdge(edgeId: string) {
    try {
      const response = await apiFetch(`/api/v1/graph/edges/${encodeURIComponent(edgeId)}`, {
        method: "DELETE",
      });
      if (!response.ok) {
        const text = await response.text();
        this.#showToast(tt("flow.e6871e", { p0: text || response.status }), this.#traceToastAction(response));
        return;
      }
      this.#selectedEdgeId = null;
      await this.#queueFetchAndRender();
    } catch (err) {
      this.#showToast(tt("flow.e6871e", { p0: err }));
    }
  }

  // --- Parameter-Panel (UMSETZUNG.md B6) ---

  // Panel-Breite per Pointer-Drag am linken Rand, persistiert in
  // localStorage (§1.6 — vor einer echten Nutzer-Präferenz-API,
  // Kapitel 1 §1.3c/§1.4 Teil 4, ist das der pragmatische Zwischenstand).
  #onPanelResizeStart(ev: PointerEvent) {
    ev.preventDefault();
    this.#panelResizeStartX = ev.clientX;
    this.#panelResizeStartWidth = this.#panelContainer.getBoundingClientRect().width;
    this.#panelResizeHandle.setPointerCapture(ev.pointerId);
    this.#panelResizeHandle.addEventListener("pointermove", this.#onPanelResizeMove);
    this.#panelResizeHandle.addEventListener("pointerup", this.#onPanelResizeEnd);
    this.#panelResizeHandle.addEventListener("pointercancel", this.#onPanelResizeEnd);
  }

  #onPanelResizeMove = (ev: PointerEvent) => {
    // Panel sitzt rechtsbündig — nach links ziehen (kleineres clientX)
    // muss die Breite VERGRÖSSERN.
    const delta = this.#panelResizeStartX - ev.clientX;
    const width = Math.min(
      PANEL_WIDTH_MAX,
      Math.max(PANEL_WIDTH_MIN, this.#panelResizeStartWidth + delta),
    );
    this.#panelContainer.style.width = `${width}px`;
  };

  #onPanelResizeEnd = (ev: PointerEvent) => {
    this.#panelResizeHandle.removeEventListener("pointermove", this.#onPanelResizeMove);
    this.#panelResizeHandle.removeEventListener("pointerup", this.#onPanelResizeEnd);
    this.#panelResizeHandle.removeEventListener("pointercancel", this.#onPanelResizeEnd);
    this.#panelResizeHandle.releasePointerCapture(ev.pointerId);
    localStorage.setItem(
      PANEL_WIDTH_STORAGE_KEY,
      String(Math.round(this.#panelContainer.getBoundingClientRect().width)),
    );
  };

  #panelOpened = 0;
  async #openParameterPanel(nodeId: string) {
    if (!this.#graph.nodes.some((n) => n.id === nodeId)) return; // Gruppen haben keinen Descriptor
    this.#panelNodeId = nodeId;
    this.#panelContainer.style.display = "block";
    this.#panelContent.replaceChildren();
    const loading = document.createElement("p");
    loading.textContent = tt("flow.3b7344");
    this.#panelContent.appendChild(loading);

    const opened = ++this.#panelOpened;
    const mounted = await mountUIBundle(this.#panelContent, `/api/v1/nodes/${nodeId}`);
    if (opened !== this.#panelOpened) return; // inzwischen erneut geöffnet (z. B. Doppelklick)
    if (mounted) {
      this.#panelContent.insertBefore(this.#panelButtonBar(nodeId), this.#panelContent.firstChild);
      return;
    }

    await this.#renderGenericPanel(nodeId);
  }

  #closePanel() {
    if (this.#panelNodeId === null) return;
    this.#panelNodeId = null;
    this.#panelContainer.style.display = "none";
    this.#panelContent.replaceChildren();
  }

  // Schließen + „Als Operator ansehen" (§1.6, docs/END-GOAL-FEATURES.md,
  // 2026-07-17): dieselbe Konsolen-Route (`ui/shell/shell.ts` KIOSK_ROUTE),
  // die auch ein dedizierter Operator sieht — Admin muss dafür nicht
  // raten/separat navigieren, sondern bekommt sie direkt am Node.
  #panelButtonBar(nodeId: string): HTMLDivElement {
    const bar = document.createElement("div");
    bar.style.cssText = "position:absolute;top:8px;right:8px;display:flex;gap:6px;z-index:22;";

    const node = this.#graph.nodes.find((n) => n.id === nodeId);
    const roleId = node?.instanceId || nodeId; // s. orchestrator/internal/consoles/resolve.go NodeRoleID
    const operatorLink = document.createElement("a");
    operatorLink.textContent = tt("flow.c9533f");
    operatorLink.href = `/console/default/${encodeURIComponent(roleId)}`;
    operatorLink.target = "_blank";
    operatorLink.rel = "noopener";
    operatorLink.style.cssText =
      "font-size:11px;color:var(--omp-text-dim);text-decoration:none;" +
      "border:1px solid var(--omp-border);border-radius:0;padding:3px 6px;white-space:nowrap;";
    bar.appendChild(operatorLink);

    const closeBtn = document.createElement("button");
    closeBtn.textContent = "✕";
    closeBtn.style.cssText = "cursor:pointer;";
    closeBtn.addEventListener("click", () => this.#closePanel());
    bar.appendChild(closeBtn);

    return bar;
  }

  /** Web-Port der eigenen Oberfläche, wenn der Node eine Fremdfunktion ist (Instanz mit gleichem Namen), sonst 0. */
  async #foreignWeb(nodeId: string): Promise<{ port: number; host: string }> {
    const none = { port: 0, host: "" };
    try {
      const node = this.#graph.nodes.find((n) => n.id === nodeId);
      const res = await apiFetch("/api/v1/instances");
      if (!res.ok || !node) return none;
      const list = (await res.json()) as { id: string; label: string; webPort?: number; webHost?: string }[];
      // Zuordnung über das Instanz-Tag (NMOS_TAGS im Katalogeintrag); ältere Instanzen ohne Tag: über den Namen.
      const byId = node.instanceId ? list.find((i) => i.webPort && i.id === node.instanceId) : undefined;
      const inst = byId ?? list.find((i) => i.webPort && i.label === node.label);
      return inst?.webPort ? { port: inst.webPort, host: inst.webHost || location.hostname } : none;
    } catch {
      return none;
    }
  }

  async #renderGenericPanel(nodeId: string) {
    let descriptor: Descriptor;
    try {
      const res = await apiFetch(`/api/v1/nodes/${nodeId}/descriptor`);
      if (!res.ok) throw new Error(String(res.status));
      descriptor = await res.json();
    } catch (err) {
      this.#panelContent.replaceChildren();
      this.#panelContent.appendChild(this.#panelButtonBar(nodeId));
      const p = document.createElement("p");
      const foreign = await this.#foreignWeb(nodeId);
      if (foreign.port) {
        // Fremdfunktion ohne Node-Contract: keine Parameter hier, aber eine eigene Weboberfläche.
        p.textContent = tt("flow.foreign1");
        const a = document.createElement("a");
        a.href = `${location.protocol}//${foreign.host}:${foreign.port}/`;
        a.target = "_blank";
        a.rel = "noopener";
        a.textContent = tt("flow.foreign2");
        a.style.cssText = "display:inline-block;margin-top:8px;";
        this.#panelContent.appendChild(p);
        this.#panelContent.appendChild(a);
        return;
      }
      p.textContent = tt("flow.d7db68", { p0: err });
      this.#panelContent.appendChild(p);
      return;
    }

    this.#panelContent.replaceChildren();
    this.#panelContent.appendChild(this.#panelButtonBar(nodeId));

    const node = this.#graph.nodes.find((n) => n.id === nodeId);
    const title = document.createElement("h3");
    title.textContent = node?.label ?? nodeId;
    title.style.cssText = "margin:0 0 8px 0;font-size:14px;";
    this.#panelContent.appendChild(title);
    const contract = document.createElement("div");
    contract.textContent = tt("contract.line", { p0: tt(`contract.${contractLevel(descriptor)}`) });
    contract.style.cssText = "margin:-4px 0 8px 0;font-size:12px;opacity:0.7;";
    this.#panelContent.appendChild(contract);

    // Rollen-Zielformat (Nutzerwunsch 2026-07-29: "scaler hat immer noch
    // keine Auswahl im Property-Editor für Format") — nur für Node-Typen
    // ohne eigenes UI-Bundle relevant (omp-scaler/omp-source landen hier
    // im generischen Panel; role.Format ist aber ein workflow-weiter
    // Mechanismus, kein scaler-spezifischer, s. formats.go). Setzt
    // NICHT live per PATCH /params (alle Scaler-Parameter sind bewusst
    // readonly, die Zielauflösung ist am MXL-Ausgangs-Flow fest verankert)
    // — startet stattdessen NUR diese eine Rolle neu (Orchestrator-
    // Entscheidung 2026-07-29: kein Live-Rekonfigurations-Risiko wie bei
    // der früheren swap_input_resolution-Baustelle), Rest des Workflows
    // läuft unterbrechungsfrei weiter.
    const roleInfo = await this.#findRunningRoleForNode(nodeId);
    if (roleInfo) {
      this.#panelContent.appendChild(this.#buildRoleFormatSection(roleInfo));
    }

    // AMWA BCP-008 (Nutzerauftrag 2026-09-11 "führe das BCP.008 im
    // readme noch wichtig an ... eigenes Statuspanel bauen"): erkannt
    // wie beim MXF-Player-Sonderfall oben — über das Vorhandensein
    // eines charakteristischen, node-typ-unabhängigen Param-Namens
    // (`monitor.overallStatus`, den `omp_node_sdk::bcp008::Monitor`
    // auf JEDEM Node setzt, der ihn einbindet), nicht über einen
    // Node-"type"-Vergleich. Blendet die 18 rohen `monitor.*`-Zeilen
    // aus der generischen Liste unten aus (s. `isBcp008Param` weiter
    // unten) — die gruppierte, farbcodierte Darstellung hier ersetzt
    // sie vollständig, statt sie nur zu ergänzen (anders als beim
    // MXF-Sonderfall, wo die generische Liste weiterhin auch
    // programGroups/shufflePresets zeigt).
    const hasBcp008Monitor = hasBcp008MonitorParam(descriptor);
    if (hasBcp008Monitor) {
      this.#panelContent.appendChild(await this.#buildBcp008Section(nodeId, descriptor));
    }
    const hasPtp = descriptor.parameters.some((p) => p.name === "ptp.gmid");
    if (hasPtp) {
      this.#panelContent.appendChild(await this.#buildPtpSection(nodeId));
    }
    const redundant = redundantEssences(descriptor.parameters.map((p) => p.name));
    if (redundant.length) {
      this.#panelContent.appendChild(this.#buildRedundancySection(nodeId, redundant));
    }

    for (const param of descriptor.parameters) {
      if (hasBcp008Monitor && isBcp008Param(param.name)) continue;
      // Messwerte zeigt der Redundanz-Block; die Einstellwerte (redundancy.legTimeoutMs …) bleiben als Zeilen.
      if (/^redundancy\.(video|audio|anc)\./.test(param.name)) continue;
      if (hasPtp && param.name.startsWith("ptp.")) continue;
      const value = await this.#fetchParamValue(nodeId, param.name);
      this.#panelContent.appendChild(this.#buildParamRow(nodeId, param, value));
    }

    // `monitor.resetCountersAndMessages` bekommt schon einen eigenen
    // Button im BCP-008-Abschnitt oben — hier nicht doppelt zeigen.
    const remainingMethods = descriptor.methods.filter(
      (m) => !(hasBcp008Monitor && m.name === "monitor.resetCountersAndMessages"),
    );
    if (remainingMethods.length > 0) {
      const hr = document.createElement("hr");
      hr.style.borderColor = "var(--omp-border)";
      this.#panelContent.appendChild(hr);
    }
    for (const method of remainingMethods) {
      const btn = document.createElement("button");
      btn.textContent = method.name;
      btn.style.cssText = "display:block;margin:6px 0;cursor:pointer;";
      btn.addEventListener("click", () => this.#invokeMethod(nodeId, method));
      this.#panelContent.appendChild(btn);
    }
  }

  // Löst nodeId auf ein (workflowId, roleName, aktuelles role.Format) auf
  // — nur für Rollen eines aktuell GESTARTETEN Workflows (RestartRole
  // verlangt genau das, s. dortige Doku); sonst `null`, die Format-
  // Sektion bleibt dann einfach weg (z. B. Node ganz ohne Workflow-
  // Zugehörigkeit, oder Workflow gerade nicht "started"). Kein neuer
  // Backend-Endpunkt nötig: GET /api/v1/workflows liefert `runtime`
  // bereits vollständig, gleiches Musters wie omp-audio-mixers
  // `loadFollowTargets` (ui/bundle.js).
  async #findRunningRoleForNode(
    nodeId: string,
  ): Promise<{ workflowId: string; roleName: string; format: string } | null> {
    try {
      const res = await apiFetch("/api/v1/workflows");
      if (!res.ok) return null;
      const list = (await res.json()) as Array<{
        id: string;
        status: string;
        definition: { roles: Array<{ name: string; format?: string }> };
        runtime?: Record<string, { nodeId?: string }>;
      }>;
      for (const wf of list) {
        if (wf.status !== "started") continue;
        for (const [roleName, rt] of Object.entries(wf.runtime ?? {})) {
          if (rt.nodeId !== nodeId) continue;
          const role = wf.definition.roles.find((r) => r.name === roleName);
          return { workflowId: wf.id, roleName, format: role?.format ?? "" };
        }
      }
    } catch {
      // Sektion bleibt weg — kein harter Fehler fürs übrige Panel.
    }
    return null;
  }

  #buildRoleFormatSection(info: { workflowId: string; roleName: string; format: string }): HTMLElement {
    const wrapper = document.createElement("div");
    wrapper.setAttribute("data-role", "role-format-row");
    wrapper.style.cssText =
      "margin:8px 0 14px 0;padding:8px;border:1px solid var(--omp-border,#444);border-radius:0;";

    const label = document.createElement("label");
    label.textContent = tt("flow.6f8bd9");
    label.style.cssText = "display:block;margin-bottom:var(--omp-space-1);color:var(--omp-text-dim);";
    wrapper.appendChild(label);

    const select = document.createElement("select");
    select.style.cssText = "width:100%;";
    const defaultOpt = document.createElement("option");
    defaultOpt.value = "";
    defaultOpt.textContent = tt("flow.386c76");
    select.appendChild(defaultOpt);
    for (const name of STANDARD_FORMATS) {
      const opt = document.createElement("option");
      opt.value = name;
      opt.textContent = name;
      if (name === info.format) opt.selected = true;
      select.appendChild(opt);
    }
    wrapper.appendChild(select);

    const applyBtn = document.createElement("button");
    applyBtn.textContent = tt("flow.c3d104");
    applyBtn.style.cssText = "display:block;margin-top:6px;cursor:pointer;";
    applyBtn.addEventListener("click", async () => {
      const confirmed = await confirmDialog(
        tt("flow.dbf07d", { p0: info.roleName }),
      );
      if (!confirmed) return;
      applyBtn.disabled = true;
      try {
        const res = await apiFetch(
          `/api/v1/workflows/${info.workflowId}/roles/${encodeURIComponent(info.roleName)}/restart`,
          {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ format: select.value }),
          },
        );
        if (!res.ok) {
          this.#showToast(tt("flow.7b8028", { p0: await res.text() }));
        } else {
          this.#showToast(tt("flow.459c64", { p0: info.roleName }));
        }
      } catch (err) {
        this.#showToast(tt("flow.7b8028", { p0: err }));
      } finally {
        applyBtn.disabled = false;
      }
    });
    wrapper.appendChild(applyBtn);

    return wrapper;
  }

  // AMWA BCP-008 (`docs/decisions.md` BCP-008-Nachtrag, Nutzerwunsch
  // 2026-09-11 "eigenes Statuspanel bauen"): gruppierte, farbcodierte
  // Darstellung von Overall/Link/Sync/Connection-oder-Transmission/
  // Stream-oder-Essenz statt der 18 rohen `monitor.*`-Zeilen aus der
  // generischen Liste (die werden für Nodes mit BCP-008-Support
  // deshalb oben per `isBcp008Param` ausgeblendet). Receiver- vs.
  // Sender-Vokabular (`connectionStatus`/`streamStatus` vs.
  // `transmissionStatus`/`essenceStatus`) wird am Vorhandensein von
  // `monitor.transmissionStatus` erkannt, exakt wie `omp_node_sdk::
  // bcp008::Monitor::activity_name`/`content_name` es serverseitig
  // schon unterscheiden.
  async #buildBcp008Section(nodeId: string, descriptor: Descriptor): Promise<HTMLElement> {
    const isSender = isBcp008Sender(descriptor);
    const vocab = bcp008Vocabulary(isSender);
    const { activityName, contentName } = vocab;

    const names = bcp008ParamNames(vocab);
    const entries = await Promise.all(
      names.map(async (n) => [n, await this.#fetchParamValue(nodeId, n)] as const),
    );
    const values = Object.fromEntries(entries) as Record<string, unknown>;

    const wrapper = document.createElement("div");
    wrapper.setAttribute("data-role", "bcp008-section");
    wrapper.style.cssText =
      "margin:8px 0 14px 0;padding:8px;border:1px solid var(--omp-border,#444);border-radius:0;";

    const heading = document.createElement("div");
    heading.style.cssText = "display:flex;align-items:center;gap:6px;margin-bottom:6px;font-weight:600;";
    const overallStatus = String(values["monitor.overallStatus"] ?? "");
    const overallDot = document.createElement("span");
    overallDot.style.cssText =
      `display:inline-block;width:10px;height:10px;border-radius:50%;flex-shrink:0;` +
      `background:${bcp008StatusColor(overallStatus)};`;
    const overallLabel = document.createElement("span");
    overallLabel.textContent = `BCP-008: ${overallStatus || "–"}`;
    heading.append(overallDot, overallLabel);
    wrapper.appendChild(heading);

    const overallMessage = values["monitor.overallStatusMessage"];
    if (overallMessage) {
      const msgEl = document.createElement("div");
      msgEl.style.cssText = "font-size:11px;color:var(--omp-text-dim,#888);margin:0 0 8px 0;";
      msgEl.textContent = String(overallMessage);
      wrapper.appendChild(msgEl);
    }

    const grid = document.createElement("div");
    grid.style.cssText = "display:grid;grid-template-columns:1fr 1fr;gap:6px 10px;font-size:11px;";
    const domainRows: Array<[string, string, string]> = [
      ["Link", "monitor.linkStatus", "monitor.linkStatusMessage"],
      ["Sync", "monitor.externalSynchronizationStatus", "monitor.externalSynchronizationStatusMessage"],
      [isSender ? "Transmission" : "Connection", `monitor.${activityName}`, `monitor.${activityName}Message`],
      [isSender ? "Essence" : "Stream", `monitor.${contentName}`, `monitor.${contentName}Message`],
    ];
    for (const [label, valueName, msgName] of domainRows) {
      const row = document.createElement("div");
      row.style.cssText = "display:flex;align-items:center;gap:5px;";
      const status = String(values[valueName] ?? "");
      const dot = document.createElement("span");
      dot.style.cssText =
        `display:inline-block;width:8px;height:8px;border-radius:50%;flex-shrink:0;` +
        `background:${bcp008StatusColor(status)};`;
      const text = document.createElement("span");
      text.textContent = `${label}: ${status || "–"}`;
      const message = values[msgName];
      if (message) row.title = String(message);
      row.append(dot, text);
      grid.appendChild(row);
    }
    wrapper.appendChild(grid);

    const syncSource = values["monitor.synchronizationSourceId"];
    if (syncSource) {
      const syncRow = document.createElement("div");
      syncRow.style.cssText = "font-size:11px;color:var(--omp-text-dim,#888);margin-top:6px;";
      syncRow.textContent = tt("flow.502f11", { p0: syncSource });
      wrapper.appendChild(syncRow);
    }

    const controls = document.createElement("div");
    controls.style.cssText =
      "display:flex;align-items:center;gap:10px;margin-top:8px;font-size:11px;flex-wrap:wrap;";

    const autoResetLabel = document.createElement("label");
    autoResetLabel.style.cssText = "display:flex;align-items:center;gap:4px;cursor:pointer;";
    const autoResetCheckbox = document.createElement("input");
    autoResetCheckbox.type = "checkbox";
    autoResetCheckbox.checked = values["monitor.autoResetCountersAndMessages"] === true;
    autoResetCheckbox.addEventListener("change", async () => {
      const res = await apiFetch(`/api/v1/nodes/${nodeId}/params/monitor.autoResetCountersAndMessages`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ value: autoResetCheckbox.checked }),
      });
      if (!res.ok) this.#showToast(tt("flow.ab3278", { p0: (await res.text()) || res.status }));
    });
    autoResetLabel.append(autoResetCheckbox, document.createTextNode(tt("flow.30f273")));
    controls.appendChild(autoResetLabel);

    const delayLabel = document.createElement("label");
    delayLabel.style.cssText = "display:flex;align-items:center;gap:4px;";
    const delayInput = document.createElement("input");
    delayInput.type = "number";
    delayInput.min = "0";
    delayInput.style.width = "64px";
    delayInput.value = String(values["monitor.statusReportingDelay"] ?? "");
    delayInput.addEventListener("change", async () => {
      const res = await apiFetch(`/api/v1/nodes/${nodeId}/params/monitor.statusReportingDelay`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ value: Number(delayInput.value) || 0 }),
      });
      if (!res.ok) this.#showToast(tt("flow.68212a", { p0: (await res.text()) || res.status }));
    });
    delayLabel.append(document.createTextNode(tt("flow.7b2ec4")), delayInput);
    controls.appendChild(delayLabel);

    const resetBtn = document.createElement("button");
    resetBtn.textContent = tt("flow.e4dd8e");
    resetBtn.style.cssText = "cursor:pointer;";
    resetBtn.addEventListener("click", async () => {
      try {
        const res = await apiFetch(`/api/v1/nodes/${nodeId}/methods/monitor.resetCountersAndMessages`, {
          method: "POST",
        });
        if (!res.ok) {
          this.#showToast(tt("flow.926b5a", { p0: (await res.text()) || res.status }));
          return;
        }
        await this.#renderGenericPanel(nodeId);
      } catch (err) {
        this.#showToast(tt("flow.926b5a", { p0: err }));
      }
    });
    controls.appendChild(resetBtn);

    wrapper.appendChild(controls);
    return wrapper;
  }

  // PTP je Node (Kapitel 115.10): Werte beim Öffnen des Panels.
  async #buildPtpSection(nodeId: string): Promise<HTMLElement> {
    const wrapper = document.createElement("div");
    wrapper.setAttribute("data-role", "ptp-section");
    wrapper.style.cssText = "margin:8px 0 14px 0;padding:8px;border:1px solid var(--omp-border,#444);border-radius:0;font-size:11px;font-variant-numeric:tabular-nums;";
    const heading = document.createElement("div");
    heading.style.cssText = "font-weight:600;font-size:13px;margin-bottom:6px;";
    heading.textContent = tt("ptp.title");
    wrapper.appendChild(heading);
    const fields = ["domain", "gmid", "masterId", "masterPort", "discontinuityNs", "meanPathDelayNs", "rSquared"];
    const values = await Promise.all(fields.map((f) => this.#fetchParamValue(nodeId, `ptp.${f}`)));
    fields.forEach((f, i) => {
      const row = document.createElement("div");
      row.style.cssText = "display:flex;justify-content:space-between;gap:8px;";
      const name = document.createElement("span");
      name.style.color = "var(--omp-text-dim,#888)";
      name.textContent = tLoose(`ptp.field.${f}`);
      const value = document.createElement("span");
      value.textContent = String(values[i] ?? "–");
      row.append(name, value);
      wrapper.appendChild(row);
    });
    return wrapper;
  }

  // ST 2022-7 je Weg (Kapitel 115.5). Feste Zeilen und Spalten, nur Texte und Farben ändern sich beim Auffrischen.
  #buildRedundancySection(nodeId: string, essences: RedundancyEssence[]): HTMLElement {
    const wrapper = document.createElement("div");
    wrapper.setAttribute("data-role", "redundancy-section");
    wrapper.style.cssText = "margin:8px 0 14px 0;padding:8px;border:1px solid var(--omp-border,#444);border-radius:0;font-size:11px;font-variant-numeric:tabular-nums;";
    const heading = document.createElement("div");
    heading.style.cssText = "font-weight:600;font-size:13px;margin-bottom:6px;";
    heading.textContent = tt("red.title");
    wrapper.appendChild(heading);
    const colors = { ok: "#3fb950", warn: "#d29922", bad: "#f85149", idle: "#6e7681" };
    const cell = (css = "") => {
      const e = document.createElement("div");
      e.style.cssText = `white-space:nowrap;overflow:hidden;text-overflow:ellipsis;${css}`;
      return e;
    };
    const dot = () => {
      const d = document.createElement("span");
      d.style.cssText = `display:inline-block;width:8px;height:8px;border-radius:50%;margin-right:5px;background:${colors.idle};`;
      return d;
    };
    const rows = essences.map((essence) => {
      const box = document.createElement("div");
      box.dataset.essence = essence;
      box.style.cssText = "margin-top:6px;";
      const head = cell("display:flex;align-items:center;height:18px;");
      const headDot = dot();
      const headText = cell("font-weight:600;");
      head.append(headDot, headText);
      const legs = [0, 1].map(() => {
        const row = cell("display:grid;grid-template-columns:14px 52px 1fr 1fr;height:16px;align-items:center;");
        const parts = { dot: dot(), name: cell(), rate: cell(), lost: cell() };
        row.append(parts.dot, parts.name, parts.rate, parts.lost);
        return { row, ...parts };
      });
      const foot = cell("height:16px;color:var(--omp-text-dim,#888);");
      box.append(head, legs[0].row, legs[1].row, foot);
      wrapper.appendChild(box);
      return { essence, headDot, headText, legs, foot };
    });
    let views = new Map<string, RedundancyView>();
    let last = 0;
    const refresh = async () => {
      const names = essences.flatMap((e) => REDUNDANCY_FIELDS.map((f) => `redundancy.${e}.${f}`));
      const values = Object.fromEntries(await Promise.all(names.map(async (n) => [n, await this.#fetchParamValue(nodeId, n)] as const)));
      const now = Date.now();
      const seconds = last ? (now - last) / 1000 : 0;
      last = now;
      const next = new Map<string, RedundancyView>();
      for (const r of rows) {
        const v = essenceView(r.essence, values, views.get(r.essence), seconds);
        next.set(r.essence, v);
        r.headDot.style.background = colors[v.tone];
        r.headText.textContent = `${tt(`red.essence.${r.essence}`)}: ${tLoose(`red.state.${v.state}`)}`;
        v.legs.forEach((leg, i) => {
          const c = r.legs[i];
          c.dot.style.background = leg.up === null ? colors.idle : leg.up ? colors.ok : colors.bad;
          c.name.textContent = tt("red.leg", { p0: i === 0 ? "A" : "B" });
          c.rate.textContent = tt("red.rate", { p0: leg.rate ?? "–" });
          c.lost.textContent = tt("red.lost", { p0: leg.lost ?? "–" });
        });
        r.foot.textContent = tt("red.delay", { p0: v.delayMs }) + (v.ssrcMismatch ? ` · ${tt("red.ssrc")}` : "");
        r.foot.title = r.foot.textContent;
      }
      views = next;
    };
    // Auffrischen, solange der Block im Panel hängt; beim Neuaufbau oder Schließen endet die Kette von selbst.
    const loop = async (first: boolean) => {
      if (!first && !wrapper.isConnected) return;
      await refresh();
      setTimeout(() => void loop(false), 2000);
    };
    void loop(true);
    return wrapper;
  }

  async #fetchParamValue(nodeId: string, name: string): Promise<unknown> {
    try {
      const res = await apiFetch(`/api/v1/nodes/${nodeId}/params/${name}`);
      if (res.ok) return (await res.json()).value;
    } catch {
      // Steuerelement zeigt dann einen Platzhalter.
    }
    return null;
  }

  #buildParamRow(nodeId: string, param: ParamSpec, value: unknown): HTMLElement {
    const wrapper = document.createElement("div");
    wrapper.setAttribute("data-role", "param-row");
    wrapper.setAttribute("data-param-name", param.name);
    wrapper.style.cssText = "margin:8px 0;";

    const label = document.createElement("label");
    label.textContent = param.name + (param.unit ? ` (${param.unit})` : "");
    label.style.cssText = "display:block;margin-bottom:2px;color:var(--omp-text-dim);";
    wrapper.appendChild(label);

    const control = this.#buildControlElement(controlKindFor(param), param, value, (newValue) => {
      this.#patchParam(nodeId, param, newValue, wrapper);
    });
    wrapper.appendChild(control);
    return wrapper;
  }

  #buildControlElement(
    kind: ControlKind,
    param: ParamSpec,
    value: unknown,
    onCommit: (newValue: unknown) => void,
  ): HTMLElement {
    switch (kind) {
      case "slider": {
        const container = document.createElement("div");
        container.style.cssText = "display:flex;gap:6px;align-items:center;";

        const range = numberRange(param);
        const slider = document.createElement("input");
        slider.type = "range";
        if (range) {
          slider.min = String(range.min);
          slider.max = String(range.max);
        }
        slider.value = String(value ?? 0);
        slider.style.flex = "1";

        const numberField = document.createElement("input");
        numberField.type = "number";
        numberField.value = String(value ?? 0);
        numberField.style.width = "56px";
        if (range) {
          numberField.min = String(range.min);
          numberField.max = String(range.max);
        }
        numberField.required = true;

        const commit = (raw: string) => {
          slider.value = raw;
          numberField.value = raw;
          onCommit(Number(raw));
        };
        slider.addEventListener("input", () => commit(slider.value));
        numberField.addEventListener("change", () => commit(numberField.value));

        container.append(slider, numberField);
        return container;
      }
      case "toggle": {
        const checkbox = document.createElement("input");
        checkbox.type = "checkbox";
        checkbox.checked = value === true;
        checkbox.addEventListener("change", () => onCommit(checkbox.checked));
        return checkbox;
      }
      case "select": {
        const select = document.createElement("select");
        for (const option of enumValues(param)) {
          const opt = document.createElement("option");
          opt.value = option;
          opt.textContent = option;
          if (option === value) opt.selected = true;
          select.appendChild(opt);
        }
        select.addEventListener("change", () => onCommit(select.value));
        return select;
      }
      case "text": {
        const input = document.createElement("input");
        input.type = "text";
        input.value = String(value ?? "");
        input.addEventListener("change", () => onCommit(input.value));
        return input;
      }
      case "readonly":
      default: {
        // Manche readonly-String-Params tragen bereits geparstes JSON
        // (Arrays/Objekte, z. B. omp-player/omp-audio-mixer/omp-mxf-player
        // items/mediaLibrary/programGroups/shufflePresets) — `String(value)`
        // ergäbe "[object Object]" statt einer lesbaren Darstellung.
        if (value !== null && typeof value === "object") {
          const pre = document.createElement("pre");
          pre.style.cssText =
            "margin:0;white-space:pre-wrap;word-break:break-word;max-height:160px;overflow:auto;font-size:11px;";
          pre.textContent = JSON.stringify(value, null, 2);
          return pre;
        }
        const span = document.createElement("span");
        span.textContent = String(value ?? "–");
        return span;
      }
    }
  }

  // Optimistisches UI: der Control-Wert wurde bereits geändert, bevor
  // dieser PATCH-Aufruf startet. Schlägt er fehl, wird der tatsächliche
  // Server-Wert neu abgefragt und die Zeile damit neu aufgebaut — der
  // Server-Wert ist die Wahrheit (UMSETZUNG.md B6), nicht der zuletzt
  // versuchte Client-Wert.
  async #patchParam(nodeId: string, param: ParamSpec, newValue: unknown, wrapper: HTMLElement) {
    try {
      const res = await apiFetch(`/api/v1/nodes/${nodeId}/params/${param.name}`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ value: newValue }),
      });
      const field = wrapper.querySelector<HTMLInputElement>('input:not([type="range"]), select');
      if (res.ok) {
        if (field) clearInvalid(field);
        return;
      }
      const text = await res.text();
      // Abgelehnter Wert (400): die Eingabe bleibt stehen, rot und mit Grund, damit man sie korrigieren kann.
      if (res.status === 400 && field && (param.type === "string" || param.type === "number")) {
        let reason = text;
        try {
          reason = (JSON.parse(text) as { error?: string }).error || text;
        } catch { /* Klartext */ }
        markRejected(field, reason === "invalid value" ? tt("val.rejected") : reason);
        return;
      }
      this.#showToast(tt("flow.418e13", { p0: param.name, p1: text || res.status }));
    } catch (err) {
      this.#showToast(tt("flow.418e13", { p0: param.name, p1: err }));
    }

    const serverValue = await this.#fetchParamValue(nodeId, param.name);
    wrapper.replaceWith(this.#buildParamRow(nodeId, param, serverValue));
  }

  async #invokeMethod(nodeId: string, method: MethodSpec) {
    let body: Record<string, unknown> | undefined;
    if (method.args.length > 0) {
      body = {};
      for (const arg of method.args) {
        const rule = arg.type === "number" ? "number" : arg.type === "boolean" ? "bool" : undefined;
        const raw = await promptDialog(tt("flow.a5a7f7", { p0: arg.name, p1: arg.type }), { okLabel: tt("kit.ok"), rule });
        if (raw === null) return; // Abbruch
        body[arg.name] = arg.type === "number" ? Number(raw) : arg.type === "boolean" ? raw === "true" : raw;
      }
    }

    try {
      const res = await apiFetch(`/api/v1/nodes/${nodeId}/methods/${method.name}`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: body ? JSON.stringify(body) : undefined,
      });
      if (!res.ok) {
        const text = await res.text();
        this.#showToast(tt("flow.f19b62", { p0: method.name, p1: text || res.status }));
        return;
      }
      await this.#renderGenericPanel(nodeId);
    } catch (err) {
      this.#showToast(tt("flow.f19b62", { p0: method.name, p1: err }));
    }
  }

  // --- Snapshots/Szenen (UMSETZUNG.md B7) ---
  // Der Knopf "Snapshot speichern" ist entfallen (Nutzerentscheidung
  // 2026-09-30, nicht mehr nötig) — vorhandene Szenen lassen sich weiter
  // per Chip anwenden.

  async #renderSnapshotBar() {
    this.#snapshotBar.replaceChildren();

    const list = document.createElement("div");
    list.style.cssText = "display:flex;gap:6px;overflow-x:auto;min-width:0;flex:1;";
    this.#snapshotBar.appendChild(list);

    try {
      const res = await apiFetch("/api/v1/snapshots");
      if (res.ok) {
        const snaps = (await res.json()) as SnapshotSummary[];
        // Node-Presets (§4.6 Punkt 4) gehören ins UI-Bundle ihres Nodes,
        // nicht in diese workflow-weite Szenen-Leiste.
        for (const snap of snaps.filter((s) => !s.nodeIds || s.nodeIds.length === 0)) {
          const name = snap.label || snap.id.slice(0, 8);
          const group = document.createElement("span");
          group.style.cssText = "display:inline-flex;flex-shrink:0;gap:2px;";
          const chip = document.createElement("button");
          chip.textContent = name;
          chip.title = tt("flow.1644b5");
          chip.style.cssText = "cursor:pointer;white-space:nowrap;";
          chip.addEventListener("click", () => this.#applySnapshot(snap.id));
          const del = document.createElement("button");
          del.textContent = "×";
          del.title = tt("flow.sceneDelete");
          del.setAttribute("aria-label", tt("flow.sceneDelete"));
          del.style.cssText = "cursor:pointer;padding:0 6px;";
          del.addEventListener("click", () => this.#deleteSnapshot(snap.id, name));
          group.append(chip, del);
          list.appendChild(group);
        }
        list.scrollLeft = list.scrollWidth;
      }
    } catch {
      // Liste bleibt leer, wenn der Server (noch) nicht erreichbar ist.
    }
    // Ohne Szenen bleibt sonst eine leere Leiste am unteren Rand stehen.
    this.#snapshotBar.style.display = list.childElementCount === 0 ? "none" : "flex";
  }

  async #deleteSnapshot(id: string, name: string) {
    if (!(await confirmDialog(tt("flow.sceneDeleteConfirm", { p0: name }), { confirmLabel: tt("flow.sceneDelete") }))) return;
    try {
      const res = await apiFetch(`/api/v1/snapshots/${encodeURIComponent(id)}`, { method: "DELETE" });
      if (!res.ok && res.status !== 404) {
        this.#showToast(tt("flow.sceneDeleteFailed", { p0: res.status }));
        return;
      }
    } catch (err) {
      this.#showToast(tt("flow.sceneDeleteFailed", { p0: String(err) }));
      return;
    }
    await this.#renderSnapshotBar();
  }

  async #applySnapshot(id: string) {
    try {
      const res = await apiFetch(`/api/v1/snapshots/${id}/apply`, { method: "POST" });
      if (!res.ok) {
        this.#showToast(tt("flow.0087f5", { p0: res.status }));
        return;
      }
      const result = (await res.json()) as ApplyResult;
      if (result.errors.length > 0) {
        this.#showToast(tt("flow.28c94f", { p0: result.errors.length }));
      }
      await this.#queueFetchAndRender();
      if (this.#panelNodeId !== null) {
        await this.#openParameterPanel(this.#panelNodeId);
      }
    } catch (err) {
      this.#showToast(tt("flow.0087f5", { p0: err }));
    }
  }

  // --- Instanz-Launcher (UMSETZUNG.md C8) ---

  async #renderPalette() {
    try {
      const [catalogRes, instancesRes, hostsRes, domainsRes] = await Promise.all([
        apiFetch("/api/v1/catalog"),
        apiFetch("/api/v1/instances"),
        apiFetch("/api/v1/hosts"),
        apiFetch("/api/v1/admin/mxl/domains").catch(() => null),
      ]);
      // Domains (Kap. 103): Admin-Endpunkt, ohne Recht oder ohne Verwaltung (403/404) bleibt die Liste leer.
      const prevDomains = JSON.stringify(this.#domains.map((d) => d.name)) + String(this.#domainsOk);
      this.#domainsOk = !!domainsRes?.ok;
      this.#domains = domainsRes?.ok ? (((await domainsRes.json()) as { domains?: DomainInfo[] }).domains ?? []) : [];
      if (JSON.stringify(this.#domains.map((d) => d.name)) + String(this.#domainsOk) !== prevDomains) {
        this.#renderBreadcrumb();
        if (this.#hostViewEnabled && this.#zoneMode === "domain") this.#render();
      }
      if (!catalogRes.ok) {
        this.#paletteCatalog = null;
        this.#renderPaletteList();
        return;
      }
      this.#paletteCatalog = (await catalogRes.json()) as CatalogEntry[];
      this.#paletteInstances = instancesRes.ok ? ((await instancesRes.json()) as LauncherInstance[]) : [];
      // Remote-Hosts (ARCHITECTURE.md §18, UMSETZUNG.md D6 Teil 2) sind
      // optional — kein Fehler, wenn der Endpunkt (noch) nichts liefert
      // oder der Nutzer keine Admin-Sicht hat (403 möglich, D3 Teil 2).
      this.#paletteHosts = hostsRes.ok ? await hostsRes.json() : [];
      this.#updateHostViewAutoDefault();
    } catch {
      this.#paletteCatalog = null;
    }
    this.#renderPaletteList();
    // Kapitel 13: neue/aktualisierte Host-Metriken bzw. ein per
    // Auto-Default umgeschalteter Modus wirken sich auf den Zonen-Kopf
    // im Canvas aus, nicht nur auf die Palette-Liste selbst.
    if (this.#hostViewEnabled) this.#render();
  }

  // Kapitel 13: leichtgewichtiges Gegenstück zu #renderPalette() für
  // die 5s-CPU/RAM-Ticks (omp.host.<id>.metrics) — nur der Hosts-Abruf,
  // ohne Katalog/Instanzen erneut zu holen und ohne die Palette-Liste
  // (inkl. Fokus-Erhalt-Logik) neu aufzubauen, die sich durch reine
  // Metrik-Änderungen nie ändert.
  async #refreshHostMetrics() {
    try {
      const res = await apiFetch("/api/v1/hosts");
      if (!res.ok) return;
      this.#paletteHosts = (await res.json()) as HostEntry[];
    } catch {
      return;
    }
    this.#updateHostViewAutoDefault();
    if (this.#hostViewEnabled) this.#render();
  }

  // Reiner DOM-Aufbau aus den zuletzt per #renderPalette() geholten Daten
  // (kein Netzwerk-Zugriff) — wird sowohl nach einem frischen Fetch als
  // auch bei jedem Tastendruck im Suchfeld aufgerufen. Erhält Fokus +
  // Cursor-Position des Suchfelds über den Rebuild hinweg (gleiche
  // Fokus-Erhalt-Linie wie Nachtrag 72, hier seltener nötig, da
  // #renderPalette() nur bei Instanz-Crash/-Neustart/-Start/-Stop
  // erneut aufgerufen wird, nicht auf einem festen Poll-Timer).
  #renderPaletteList() {
    const searchWasFocused = this.#palette.querySelector<HTMLInputElement>('[data-role="palette-search"]') ===
      document.activeElement;
    const searchSelectionStart = searchWasFocused
      ? (document.activeElement as HTMLInputElement).selectionStart
      : null;

    this.#palette.replaceChildren();

    // Titel + Suchfeld bleiben beim Scrollen der Liste stehen (sticky).
    const header = document.createElement("div");
    header.style.cssText =
      "position:sticky;top:0;z-index:1;background:var(--omp-surface);padding-top:36px;padding-bottom:var(--omp-space-2);";
    this.#palette.appendChild(header);

    const heading = document.createElement("div");
    heading.textContent = tt("flow.322f5f");
    heading.className = "omp-h1";
    heading.style.cssText = "font-size:var(--omp-font-size-md);margin-bottom:var(--omp-space-2);";
    header.appendChild(heading);

    const catalog = this.#paletteCatalog;
    if (catalog === null) return;

    if (catalog.length === 0) {
      const empty = document.createElement("p");
      empty.textContent = tt("flow.191493");
      empty.className = "omp-empty";
      this.#palette.appendChild(empty);
      return;
    }

    const searchWrap = document.createElement("span");
    searchWrap.className = "omp-search-wrap";
    searchWrap.style.cssText = "display:block;";
    const searchInput = document.createElement("input");
    searchInput.setAttribute("data-role", "palette-search");
    searchInput.className = "omp-search-input";
    searchInput.type = "search";
    searchInput.placeholder = tt("flow.26fdfa");
    searchInput.value = this.#paletteFilterQuery;
    searchInput.style.cssText = "width:100%;box-sizing:border-box;";
    searchInput.addEventListener("input", () => {
      this.#paletteFilterQuery = searchInput.value;
      this.#renderPaletteList();
    });
    searchWrap.appendChild(searchInput);
    header.appendChild(searchWrap);
    if (searchWasFocused) {
      searchInput.focus();
      if (searchSelectionStart !== null) searchInput.setSelectionRange(searchSelectionStart, searchSelectionStart);
    }

    const query = this.#paletteFilterQuery.trim().toLowerCase();
    const filtered = (query === ""
      ? catalog
      : catalog.filter((entry) => `${entry.label} ${entry.type} ${entry.vendor ?? ""} ${entry.license ?? ""}`.toLowerCase().includes(query)))
      // Nutzerwunsch 2026-07-28: alphabetisch statt in deploy/catalog.json-
      // Dateireihenfolge (historisch gewachsen, kein bewusstes Ordnungs-
      // prinzip) — localeCompare für Umlaute/Groß-Kleinschreibung korrekt.
      .slice()
      .sort((a, b) => a.label.localeCompare(b.label));

    if (filtered.length === 0) {
      const empty = document.createElement("p");
      empty.textContent = tt("flow.c977e2");
      empty.className = "omp-empty";
      this.#palette.appendChild(empty);
      return;
    }

    const instances = this.#paletteInstances;
    const hosts = this.#paletteHosts;
    for (const entry of filtered) {
      // Nutzerauftrag 2026-09-02 ("moderner und übersichtlicher"): Start-
      // Button, Beschreibung/Ressourcen-Schätzung, Profil-Ampel UND
      // laufende Instanzen dieses Katalog-Eintrags stehen jetzt in EINER
      // umrandeten Karte statt als lose Geschwister-Divs — bei vielen
      // Einträgen war vorher auf den ersten Blick nicht erkennbar, welche
      // Zeile zu welchem Eintrag gehört.
      const card = document.createElement("div");
      card.className = "omp-card-compact";
      card.style.cssText = "margin-bottom:var(--omp-space-2);";

      // Nutzerwunsch 2026-10-27: der Katalogname war zugleich der Start-Knopf — unübersichtlich. Jetzt steht der Name als Titel der Karte, daneben ein
      // eigener Knopf; Name, Zielhost, I/O-Port und die Einstellungen des Node-Typs stellt der Startdialog (ui/graph/start-dialog.ts) vor dem Start ein.
      const runningCount = instances.filter((i) => i.type === entry.type && (i.version || "") === (entry.version || "")).length;
      const row = document.createElement("div");
      row.style.cssText = "display:flex;align-items:center;gap:8px;";
      const titleEl = document.createElement("div");
      titleEl.style.cssText = "flex:1;min-width:0;font-weight:600;overflow-wrap:anywhere;";
      titleEl.textContent = entry.label;
      if (entry.version) {
        const v = document.createElement("span");
        v.textContent = ` (${entry.version})`;
        v.style.cssText = "font-weight:400;color:var(--omp-text-dim);";
        titleEl.appendChild(v);
      }
      titleEl.title = [entry.label, entry.description, entry.expectedResources].filter((p): p is string => !!p).join(" — ");
      row.appendChild(titleEl);
      if (runningCount > 0) {
        const badge = document.createElement("span");
        badge.textContent = tt("flow.sd.running", { p0: runningCount });
        badge.style.cssText = "font-size:var(--omp-font-size-xs);color:var(--omp-preset);white-space:nowrap;";
        row.appendChild(badge);
      }
      const btn = document.createElement("button");
      btn.setAttribute("data-role", "catalog-start");
      const addsRole = (() => {
        if (!this.#workflowEditId) return false;
        const wf = this.#workflows.find((w) => w.id === this.#workflowEditId);
        return !!wf && this.#isIdleWorkflow(wf);
      })();
      btn.textContent = addsRole ? tt("flow.sd.addRoleBtn") : tt("flow.sd.startBtn");
      btn.title = `${entry.label} ${addsRole ? tt("flow.sd.addRoleBtn") : tt("flow.sd.startBtn")}`;
      btn.style.cssText = "flex:none;white-space:nowrap;";
      btn.addEventListener("click", () => {
        if (this.#workflowEditId) {
          const wf = this.#workflows.find((w) => w.id === this.#workflowEditId);
          if (wf && this.#isIdleWorkflow(wf)) {
            this.#addWorkflowRole(entry.type);
            return;
          }
        }
        void (async () => {
        // Kap. 85: ein importierter Container-Microservice läuft nur auf Hosts, auf die er verteilt wurde und wo er bereit ist.
        let allowedHosts: Set<string> | null = null;
        if (entry.runner === "podman") {
          try {
            const res = await apiFetch("/api/v1/catalog/distribution");
            if (res.ok) {
              const dist = (await res.json()) as { type: string; version: string; hostId: string; desired: string; state: string }[];
              const mine = dist.filter((r) => r.type === entry.type && r.version === (entry.version ?? ""));
              if (mine.length > 0 || entry.version) {
                allowedHosts = new Set(mine.filter((r) => r.desired === "present" && r.state === "ok").map((r) => r.hostId));
              }
            }
          } catch {
            // ohne Auskunft bleibt die Auswahl unverändert; der Orchestrator lehnt einen unpassenden Host beim Start ab
          }
        }
        void openStartDialog({
          entry,
          captureCard: entry.type === "omp-capture-card",
          hosts: hosts.filter((h) => !allowedHosts || allowedHosts.has(h.id)).map((h) => {
            const online = isHostOnline(h.metrics);
            return {
              id: h.id,
              label: h.label,
              online,
              title: online ? tt("flow.514366") : h.metrics ? tt("flow.eda8d2", { p0: new Date(h.metrics.receivedAt).toLocaleTimeString() }) : tt("flow.61ea4b"),
            };
          }),
          fillProfile: (target, hostId) => void this.#applyProfileTag(target as HTMLDivElement, entry.type, hostId),
          submit: (body) => this.#startInstance(body),
        });
        })();
      });
      row.appendChild(btn);
      card.appendChild(row);

      // Herkunft immer sichtbar: nativ oder Drittanbieter, wer, welche Version, welche Lizenz.
      const origin = document.createElement("div");
      origin.style.cssText = "display:flex;flex-wrap:wrap;align-items:center;gap:6px;margin-top:2px;";
      origin.append(originBadge(entry), originDetails(entry));
      card.appendChild(origin);

      // §17 Teil 1 (docs/END-GOAL-FEATURES.md, 2026-07-17): sichtbare
      // Kurzbeschreibung + grobe Ressourcen-Schätzung statt nur eines
      // Labels — vermutete Ressourcen sind bewusst als Freitext-Hinweis
      // gekennzeichnet ("~"), keine Messung (bewusst weiterhin
      // Freitext statt der echten Kapitel-14-Teil-3-Messung unten:
      // dieser Hinweis kommt vom Katalog-Eintrag selbst, unabhängig
      // davon, ob der Node-Typ je gemessen wurde).
      if (entry.description || entry.expectedResources) {
        const meta = document.createElement("div");
        meta.style.cssText = "margin:var(--omp-space-1) 0;color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);line-height:1.3;";
        if (entry.description) {
          const desc = document.createElement("div");
          desc.textContent = entry.description;
          meta.appendChild(desc);
        }
        if (entry.expectedResources) {
          const res = document.createElement("div");
          res.textContent = `~ ${entry.expectedResources}`;
          res.style.cssText = "font-style:italic;";
          meta.appendChild(res);
        }
        card.appendChild(meta);
      }

      // Kapitel 14 Teil 3 (docs/END-GOAL-FEATURES.md §14.3d):
      // profilbasierte Start-Vorprüfung/Warnung — echte gemessene
      // Werte statt des Freitext-Hinweises oben, sobald der Node-Typ
      // mindestens einmal gelaufen ist. Aktualisiert sich beim
      // Wechsel der Host-Auswahl neu (anderer Host = andere freie
      // Kapazität).
      const profileTag = document.createElement("div");
      profileTag.setAttribute("data-role", "profile-tag");
      profileTag.style.cssText = "margin:var(--omp-space-1) 0;font-size:var(--omp-font-size-xs);line-height:1.3;";
      card.appendChild(profileTag);
      void this.#applyProfileTag(profileTag, entry.type, "");

      // §17 Teil 5: nach (Type, Version) filtern, nicht nur Type —
      // sonst würde jede laufende Instanz eines Typs unter JEDER
      // seiner Versions-Karten doppelt auftauchen, sobald mehrere
      // Versionen desselben Typs importiert sind.
      for (const inst of instances.filter((i) => i.type === entry.type && (i.version || "") === (entry.version || ""))) {
        card.appendChild(this.#renderInstanceRow(inst, hosts));
      }
      this.#palette.appendChild(card);
    }
  }

  // Kapitel 14 Teil 3 (docs/END-GOAL-FEATURES.md §14.3d): holt das
  // Verbrauchsprofil für (nodeType, hostId) und befüllt tag damit — "~"
  // Freitext-Vorahnung (oben) wird hier durch echte Zahlen ergänzt,
  // sobald mindestens ein Sample existiert. known=false zeigt ehrlich
  // "Bedarf unbekannt (erster Start dieses Typs)", nie einen stillen
  // Fehlschlag oder ein erratenes Ergebnis.
  async #applyProfileTag(tag: HTMLDivElement, nodeType: string, hostId: string) {
    tag.textContent = "";
    try {
      const res = await apiFetch(`/api/v1/profiles?nodeType=${encodeURIComponent(nodeType)}&hostId=${encodeURIComponent(hostId)}`);
      if (!res.ok) return;
      const profile = (await res.json()) as ProfileResponse;
      if (!profile.known) {
        tag.textContent = tt("flow.b6057c");
        tag.style.color = "var(--omp-text-dim)";
        return;
      }

      const cpu = `${(profile.cpuAvg ?? 0).toFixed(0)}–${(profile.cpuMax ?? 0).toFixed(0)}% CPU`;
      const rss = `${((profile.rssAvg ?? 0) / 1024 / 1024).toFixed(0)} MB RAM`;
      const fallbackNote = profile.fallback ? tt("flow.bd6623") : "";

      const dotColor: Record<ProfileResponse["status"], string> = {
        ok: "#4caf50",
        knapp: "#f0ad4e",
        ueberbucht: "#c0392b",
        lokal: "#888",
        unbekannt: "#888",
      };
      const dot = document.createElement("span");
      dot.textContent = "●";
      dot.style.cssText = `color:${dotColor[profile.status]};margin-right:3px;`;
      tag.appendChild(dot);

      const text = document.createElement("span");
      text.style.cssText = "color:var(--omp-text-dim);";
      let label = `typisch ${cpu} · ${rss}${fallbackNote}`;
      if (profile.status === "ok" || profile.status === "knapp" || profile.status === "ueberbucht") {
        const free = 100 - (profile.hostCpuPercent ?? 0);
        label += ` — frei: ${free.toFixed(0)}% CPU`;
      }
      text.textContent = label;
      tag.appendChild(text);
    } catch {
      // Ampel bleibt leer, wenn der Server (noch) nicht erreichbar ist —
      // gleiche Degradations-Linie wie #renderPalette selbst.
    }
  }

  // Zeigt eine laufende oder abgestürzte Instanz unter ihrem Katalog-
  // Eintrag — Nutzerfund "crash müssen angezeigt werden": eine per MXL-
  // Init-Fehler abgestürzte Instanz hat oft nie eine NMOS-Registrierung
  // (also nie eine Kachel im Graph) bekommen, verschwand also bis hierhin
  // komplett spurlos. Bleibt sichtbar (rot markiert, mit Fehlertext), bis
  // sie per "Entfernen" weggeklickt oder neu gestartet wird.
  // Text für das Alarm-Symbol einer Kachel (leer = kein Alarm).
  #alarmTextForTile(tile: TileSpec): string {
    const inst = tile.instanceId ? this.#paletteInstances.find((i) => i.id === tile.instanceId) : undefined;
    if (inst?.crashed) return inst.crashMessage ? `${tt("flow.alarm.crashed")}: ${inst.crashMessage}` : tt("flow.alarm.crashed");
    if (inst?.restartCount) return tt("flow.alarm.restarts", { n: inst.restartCount });
    if (tile.health === "offline") return tt("flow.alarm.offline");
    // Vom Node gemeldete Probleme: bei einer Ordner-/Gruppenkachel zählt, welche Ports sie zeigt.
    const ports = new Set([...tile.inputs, ...tile.outputs].map((p) => p.id));
    return this.#graph.nodes
      .flatMap((n) => (n.problems ?? []).filter((p) => n.id === tile.id || (p.port && ports.has(p.port))))
      .map((p) => p.message)
      .join("\n");
  }

  #renderInstanceRow(inst: LauncherInstance, hosts: HostEntry[] = []): HTMLDivElement {
    const row = document.createElement("div");
    row.setAttribute("data-role", "instance-row");
    row.setAttribute("data-instance-id", inst.id);
    // Oberer Rahmen statt des früheren reinen Einrückungs-Abstands
    // (Nutzerauftrag 2026-09-02) — trennt sichtbar von der Start-Zeile/
    // Metadaten desselben Katalog-Eintrags oberhalb, jetzt dass beide im
    // selben `.omp-card-compact` stecken.
    row.style.cssText =
      `margin-top:var(--omp-space-2);padding:var(--omp-space-2) var(--omp-space-2) var(--omp-space-2) 6px;` +
      `border-top:1px solid var(--omp-border);font-size:var(--omp-font-size-xs);border-radius:0;` +
      `border-left:3px solid ${inst.crashed ? "var(--omp-error)" : "var(--omp-preset)"};` +
      `background:${inst.crashed ? "rgba(239,83,80,0.12)" : "rgba(67,160,71,0.08)"};`;

    const label = document.createElement("div");
    label.textContent = inst.label;
    row.appendChild(label);

    // K7-Teil-1: ein Restart-Zähler > 0 ist auch dann sichtbar, wenn die
    // Instanz gerade läuft — eine Instanz, die alle paar Sekunden neu
    // startet, ist ein eigener Alarm-würdiger Zustand ("flatternd"), kein
    // "ist ja wieder online" (docs/END-GOAL-FEATURES.md §7.2, PIPELINE-
    // CONTROLLER-Vorbild `supervisor.js:412`).
    if (inst.restartCount) {
      const restartTag = document.createElement("div");
      restartTag.textContent = tt("flow.3cfe9b", { p0: inst.restartCount });
      restartTag.style.cssText = "color:var(--omp-cue);font-size:var(--omp-font-size-xs);margin-top:1px;";
      row.appendChild(restartTag);
    }

    if (inst.hostId) {
      const hostLabel = hosts.find((h) => h.id === inst.hostId)?.label || inst.hostId;
      const hostTag = document.createElement("div");
      hostTag.textContent = tt("flow.f1da4b", { p0: hostLabel });
      hostTag.style.cssText = "color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);";
      row.appendChild(hostTag);
    }

    // Kapitel 14 Teil 2: nur anzeigen, wenn bereits ein Sample vorliegt
    // (cpuPercent undefined heißt "noch nicht gemessen", nicht "0%").
    if (inst.cpuPercent !== undefined) {
      const resourceTag = document.createElement("div");
      const rss = inst.rssBytes !== undefined ? `${(inst.rssBytes / 1024 / 1024).toFixed(0)} MB` : "?";
      resourceTag.textContent = `CPU ${inst.cpuPercent.toFixed(0)}% · RAM ${rss}`;
      resourceTag.style.cssText = "color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);";
      row.appendChild(resourceTag);
    }

    if (inst.crashed) {
      const msg = document.createElement("div");
      msg.textContent = inst.crashMessage || tt("flow.03a35d");
      msg.style.cssText = "color:var(--omp-error);white-space:pre-wrap;word-break:break-word;margin-top:2px;";
      row.appendChild(msg);
    }

    const stopBtn = document.createElement("button");
    stopBtn.textContent = inst.crashed ? tt("flow.513d30") : tt("flow.11a755");
    stopBtn.style.cssText = "font-size:var(--omp-font-size-xs);cursor:pointer;margin-top:3px;";
    stopBtn.className = "omp-btn-danger";
    stopBtn.addEventListener("click", () => this.#stopInstance(inst.id, inst.label));
    row.appendChild(stopBtn);

    return row;
  }

  /** Startet eine Instanz aus dem Startdialog. Liefert eine Fehlermeldung (Dialog bleibt offen) oder null bei Erfolg. */
  async #startInstance(startBody: StartBody): Promise<string | null> {
    const type = startBody.type;
    const workflowId = this.#workflowEditId ?? undefined;
    try {
      const res = await apiFetch("/api/v1/instances", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ...startBody, workflowId }),
      });
      if (!res.ok) {
        const text = await res.text();
        // Fehlercode des Servers (X-Omp-Error-Code) voranstellen: der Startdialog zeigt dazu Ursache und Schritte.
        const code = res.headers.get("X-Omp-Error-Code");
        return tt("flow.f6d6b4", { p0: (code ? `[${code}] ` : "") + (text.trim() || res.status) });
      }
      // Kein #fetchAndRender() nötig: die Instanz registriert sich
      // selbst bei der NMOS-Registry, was ein "node.added"-SSE-Event
      // auslöst (registry.Poller) — der Graph lädt sich dadurch von
      // selbst neu, sobald die Instanz tatsächlich erschienen ist. Die
      // Palette dagegen zeigt die Instanz (laufend oder später
      // abgestürzt) unabhängig von einer NMOS-Registrierung, deshalb
      // hier explizit neu rendern.
      //
      // Läuft gerade der Live-Scope eines laufenden Workflows (s.
      // #renderRunningWorkflowScope), soll die neue Instanz dort
      // erscheinen, sobald sie sich registriert — die Antwort liefert
      // die Instanz-ID sofort (vor der NMOS-Registrierung), die
      // zugehörige Node-ID kennen wir erst, sobald sie in #graph.nodes
      // auftaucht (s. #reconcileWorkflowScopePendingInstances, am
      // Anfang jedes #renderRunningWorkflowScope()-Laufs aufgerufen).
      //
      // Nutzerfund 2026-09-07: dieselbe Parkung gilt jetzt auch, wenn der
      // bearbeitete Workflow gerade gestoppt/pausiert ist — vorher griff
      // die Bedingung nur beim LAUFENDEN Workflow (#isIdleWorkflow-
      // Ausschluss), #renderWorkflowEditScope() parkt die aufgelöste
      // Node-ID inzwischen genauso als Extra-Kachel neben den Rollen-
      // Platzhaltern (s. dortige Doku).
      const scopedWf = this.#workflowEditId ? this.#workflows.find((w) => w.id === this.#workflowEditId) : undefined;
      // Sonst, falls stattdessen eine echte B5-Gruppe offen ist (s.
      // #groupScopePendingInstances-Doku): gleiches Prinzip, andere
      // Zielstruktur (#groupTree statt Workflow-Runtime).
      if (scopedWf || (!this.#workflowEditId && this.#scope !== null)) {
        const inst = (await res.json()) as { id: string; type?: string; hostId?: string };
        if (scopedWf) {
          this.#workflowScopePendingInstanceIds.add(inst.id);
          this.#workflowScopePendingInfo.set(inst.id, { type: inst.type ?? type, hostId: inst.hostId });
        } else if (this.#scope !== null) {
          this.#groupScopePendingInstances.set(inst.id, this.#scope);
        }
      }
      this.#showToast(tt("flow.f0052e", { p0: type }));
      await this.#renderPalette();
      return null;
    } catch (err) {
      return tt("flow.f6d6b4", { p0: err });
    }
  }

  // UX-Audit 2026-08-07 (Nachtrag 126): bislang KEINE Bestätigung — ein
  // versehentlicher Klick auf das kleine "⏹"-Icon einer Kachel (oder den
  // "Stop"-Knopf in der generischen Instanz-Zeile, s. dortigen Aufrufer)
  // beendete die Instanz sofort, ohne Rückfrage. Gleiches Muster wie
  // #stopWorkflow oben (confirmDialog, "confirmLabel" statt der
  // englischen Default-Beschriftung).
  async #stopInstance(instanceId: string, label: string) {
    if (!(await confirmDialog(tt("flow.cb1616", { p0: label }), { confirmLabel: tt("flow.4c4650") }))) return;
    try {
      const res = await apiFetch(`/api/v1/instances/${encodeURIComponent(instanceId)}`, {
        method: "DELETE",
      });
      if (!res.ok) {
        const text = await res.text();
        this.#showToast(tt("flow.a271df", { p0: text || res.status }));
        return;
      }
      // Die Kachel verschwindet, sobald der Node aus der Registry
      // ausläuft (registration_expiry_interval) und ein "node.removed"
      // die #fetchAndRender() auslöst — kein optimistisches Entfernen
      // hier, das wäre eine zweite, potenziell falsche Zustandsquelle.
      // Die Palette-Zeile dagegen entfernt DELETE serverseitig sofort aus
      // Launcher.instances (auch für eine bereits abgestürzte Instanz
      // ohne jede NMOS-Registrierung), deshalb hier direkt neu rendern.
      this.#showToast(tt("flow.f876c0"));
      await this.#renderPalette();
    } catch (err) {
      this.#showToast(tt("flow.a271df", { p0: err }));
    }
  }

  // Stop-Button am Gruppen-Tile (Nutzerfund 2026-07-21, s. GroupNode.
  // workflowId-Doku) — stoppt alle Rollen des Workflows gebündelt über
  // dessen eigenen Lifecycle, statt jede Mitglieds-Instanz einzeln zu
  // suchen/stoppen. `confirm:true` immer mitgeschickt, gleiches Muster
  // wie workflows-view.ts#stopWorkflow (der Orchestrator wertet es nur
  // aus, wenn der Workflow selbst `settings.confirmStop` gesetzt hat).
  async #stopWorkflow(workflowId: string, label: string) {
    if (!(await confirmDialog(tt("flow.b5f13f", { p0: label }), { confirmLabel: tt("flow.4c4650") }))) return;
    try {
      const res = await apiFetch(`/api/v1/workflows/${encodeURIComponent(workflowId)}/stop`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ confirm: true }),
      });
      if (!res.ok) {
        const text = await res.text();
        this.#showToast(tt("flow.f38594", { p0: text || res.status }));
        return;
      }
      this.#showToast(tt("flow.75b57f", { p0: label }));
    } catch (err) {
      this.#showToast(tt("flow.f38594", { p0: err }));
    }
  }

  // action (ARCHITECTURE.md §25.1/§25.3, UMSETZUNG.md D20) — optionaler
  // Klick-Button neben der Meldung, bislang genutzt für "Diagnose
  // öffnen" bei einer fehlgeschlagenen IS-05-Operation (#createEdge/
  // #removeEdge). Optionaler Parameter statt einer zweiten Methode:
  // alle ~30 bestehenden Aufrufstellen bleiben unverändert gültig.
  #showToast(message: string, action?: { label: string; onClick: () => void }) {
    const toast = document.createElement("div");
    toast.setAttribute("data-role", "toast");
    toast.style.cssText =
      "position:fixed;bottom:16px;left:50%;transform:translateX(-50%);" +
      "display:flex;align-items:center;gap:var(--omp-space-3);" +
      "background:var(--omp-error);color:#fff;padding:var(--omp-space-2) var(--omp-space-4);" +
      "border-radius:0;font-family:var(--omp-font);font-size:var(--omp-font-size-md);" +
      "z-index:1000;opacity:0.95;";
    const text = document.createElement("span");
    text.textContent = message;
    toast.appendChild(text);
    if (action) {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.textContent = action.label;
      btn.style.cssText =
        "background:rgba(255,255,255,0.15);color:#fff;border:1px solid rgba(255,255,255,0.4);" +
        "border-radius:0;padding:2px 10px;font-size:var(--omp-font-size-sm);" +
        "font-family:var(--omp-font);cursor:pointer;white-space:nowrap;";
      btn.addEventListener("click", () => {
        action.onClick();
        toast.remove();
      });
      toast.appendChild(btn);
    }
    this.appendChild(toast);
    // Ein Toast mit Aktion bleibt länger stehen (8s statt 4s) — die
    // reine Fehlermeldung liest sich in einem Blick, "erst lesen, dann
    // ggf. klicken" braucht mehr Zeit, bevor er von selbst verschwindet.
    setTimeout(() => toast.remove(), action ? 8000 : 4000);
  }

  // ARCHITECTURE.md §25.1/§25.3 (UMSETZUNG.md D20) — Kreativ-Zusatz
  // "Blast-Radius-Overlay": markiert genau die Kacheln, deren Node-ID in
  // mindestens einer Log-Zeile dieses Trace auftaucht, direkt im
  // laufenden Graphen (statt nur in einer Tabelle im Diagnose-Tab) —
  // der Admin sieht sofort, welcher Teil der Facility tatsächlich
  // betroffen war. Klingt nach 10s selbst wieder ab (kein manuelles
  // Aufräumen nötig, keine Dauermarkierung, die veraltet aussehen
  // könnte). Zusätzlich zum bestehenden "omp-view-trace"-Event (öffnet
  // das Diagnose-Cockpit) — beides passiert parallel, nicht alternativ.
  async #highlightTrace(traceId: string) {
    try {
      const res = await apiFetch(`/api/v1/logs?traceId=${encodeURIComponent(traceId)}`);
      if (!res.ok) return;
      const entries: { nodeId?: string }[] = await res.json();
      const nodeIds = new Set(entries.map((e) => e.nodeId).filter((id): id is string => !!id));
      if (nodeIds.size === 0) return;
      this.#traceHighlightNodeIds = nodeIds;
      this.#render();
      setTimeout(() => {
        this.#traceHighlightNodeIds = null;
        this.#render();
      }, 10000);
    } catch {
      // Rein visueller Zusatz — ein Fehlschlag hier darf die eigentliche
      // Trace-Navigation (omp-view-trace, bereits ausgelöst) nicht stören.
    }
  }
}

// Kapitel 12 Teil 3 (§12.3c): synthetische Tile-ID für die Platzhalter-
// Kachel einer Rolle in einem pausierten Workflow — ein pausierter
// Workflow hat keine Runtime-Node-IDs mehr (Runtime wird beim Pausieren
// geleert, gleiche Ressourcen-Wirkung wie "stopped"), also keine
// natürliche ID, an die sich eine Position hängen ließe. Diese
// synthetische ID nimmt exakt am selben Positions-Zuweisungs-/Pruning-
// Mechanismus wie echte Node-/Gruppen-IDs teil (#assignMissingPositions/
// #pruneStalePositions) — die Platzhalter-Position ist damit über
// Reloads hinweg stabil, genau wie bei jeder anderen Kachel.
function pausedPlaceholderId(workflowId: string, role: string): string {
  return `paused:${workflowId}:${role}`;
}

// Rückrichtung zu pausedPlaceholderId — liefert den Rollennamen zurück,
// wenn `id` eine Rollen-Kachel DES angegebenen (gerade bearbeiteten)
// Workflows ist, sonst null. Wird von #onPointerUp gebraucht, um einen
// beendeten Klick-Drag auf so einer Kachel von einem echten Node-/
// Gruppen-Klick zu unterscheiden (s. dortige Doku).
function workflowEditRoleName(workflowId: string, id: string): string | null {
  const prefix = pausedPlaceholderId(workflowId, "");
  return id.startsWith(prefix) ? id.slice(prefix.length) : null;
}

// Position der EINEN kollabierten Wurzel-Kachel eines Workflows, jeder
// Status (s. #renderWorkflowTiles) — eigener Namensraum
// ("workflow-tile:"), damit er nicht mit einer Rollen-Platzhalter-ID
// (pausedPlaceholderId) kollidieren kann, falls ein Workflow zufällig
// eine Rolle namens z. B. dem eigenen Namen hätte.
// Ordner-Kacheln laufen als Workflow-Kacheln mit: Kennung mit Präfix, Zustand aus den Workflows des Ordners.
const FOLDER_PREFIX = "folder:";
const FOLDER_COLOR = "#9d8cff";
const FOLDER_MAX_MARKS = 12;
type FolderSource = "folder" | "category";

function folderEntryId(source: FolderSource, name: string): string {
  return FOLDER_PREFIX + (source === "category" ? "category:" : "") + name;
}

function folderEntry(source: FolderSource, name: string, title: string, members: WorkflowSummary[]): WorkflowSummary {
  const summary = folderSummary(members);
  return {
    id: folderEntryId(source, name),
    name,
    folderTitle: title,
    status: summary.status,
    missingRoles: summary.missingRoles,
    folderCounts: summary.counts,
    runtime: Object.fromEntries(members.flatMap((wf) => Object.entries(wf.runtime ?? {}).map(([role, rt]) => [`${wf.id}/${role}`, rt]))),
    definition: { roles: members.flatMap((wf) => wf.definition?.roles ?? []), connections: [] },
  };
}

// Gruppen-Kachel innerhalb eines geöffneten Workflows.
function workflowGroupTileId(workflowId: string, groupId: string): string {
  return `wfgroup:${workflowId}:${groupId}`;
}

function workflowGroupIdFromTileId(id: string): string | null {
  return id.startsWith("wfgroup:") ? id.slice(id.indexOf(":", "wfgroup:".length) + 1) : null;
}

// Keine leere Liste in der Definition: der Server lässt das Feld dann weg (sonst gälte der Entwurf als geändert).
function withGroups(groups: RoleGroup[]): { groups?: RoleGroup[] } {
  return { groups: groups.length > 0 ? groups : undefined };
}

function workflowTileId(workflowId: string): string {
  return `workflow-tile:${workflowId}`;
}

// Rückrichtung zu workflowTileId — liefert die Workflow-ID zurück, falls
// id eine kollabierte Workflow-Wurzel-Kachel ist, sonst null (s.
// #zoneIdForTileId-Doku).
function workflowIdFromTileId(id: string): string | null {
  const prefix = "workflow-tile:";
  return id.startsWith(prefix) ? id.slice(prefix.length) : null;
}

function healthColor(health: string): string {
  switch (health) {
    case "ok":
      return "#3fae5a";
    case "offline":
      return "#5f6b82";
    default:
      return "#e0a030";
  }
}

// Port-Füllfarbe nach IS-04-Format-URN (unverändert aus dem Graph-API,
// gleiches Vokabular wie compatibility.ts) — unbekanntes/leeres Format
// (z. B. Sender ohne aufgelösten Flow, A5) bekommt eine neutrale Farbe
// statt fälschlich einer der bekannten Formatfarben.
//
// Key/Alpha (Nutzerfund 2026-07-16): IS-04 kennt kein eigenes Format
// dafür — ein Key-Signal (z. B. omp-ografs Fill+Key, `UMSETZUNG.md`
// K5-Teil-1) ist protokollseitig ein ganz normaler
// `urn:x-nmos:format:video`-Sender, nur inhaltlich eine Alpha-Maske
// statt eines Bilds. Statt einer Protokollerweiterung wird das über
// das Port-Label erkannt (heuristisch, aber robust genug: die einzige
// Quelle für "Key" im Label ist `SenderSpec::label`, das die Nodes
// selbst setzen — kein geratener String-Match auf beliebigen
// Fremdtext). Gemeinsame Erkennung für `portColor()` und
// `formatAbbrev()`, damit beide konsistent bleiben.
function isKeyPort(format: string, label: string): boolean {
  return format === "urn:x-nmos:format:video" && /\bkey\b/i.test(label);
}

function portColor(format: string, label: string): string {
  if (isKeyPort(format, label)) return "#e05de0";
  switch (format) {
    case "urn:x-nmos:format:video":
      return "#3fa7ff";
    case "urn:x-nmos:format:audio":
      return "#ffb300";
    case "urn:x-nmos:format:data":
      return "#b47cff";
    default:
      return "#999";
  }
}

// Explizites Format-Kürzel fürs Port-Label (Nutzerfund 2026-07-16:
// „ich kann anhand des Labels noch nicht erkennen, ob es ein Video-,
// Audio- oder Daten-Ein-/Ausgang ist" — Farbe allein verlangt, die
// Legende auswendig zu kennen; das Kürzel macht es aus dem Text selbst
// lesbar, ohne dass der Rollen-Teil des Labels — "PGM"/"Fill"/
// "Sender 2" — dafür Platz verlieren muss).
function formatAbbrev(format: string, label: string): string {
  if (isKeyPort(format, label)) return "K";
  switch (format) {
    case "urn:x-nmos:format:video":
      return "V";
    case "urn:x-nmos:format:audio":
      return "A";
    case "urn:x-nmos:format:data":
      return "D";
    default:
      return "?";
  }
}

// Kurzform eines Port-Labels für die immer sichtbare Beschriftung neben
// dem Port (Nutzerfund 2026-07-16: bisher nur als Hover-Tooltip
// vorhanden — an einer Kachel mit mehreren Ports desselben Typs, z. B.
// PGM/PST oder Fill/Key, war von außen nicht erkennbar, welcher Port
// welches Signal führt).
//
// Live-Test-Fund beim ersten Versuch (reines Kappen von vorne auf 10
// Zeichen): zwei Ports derselben Kachel — z. B. "OGraf Grafik (id) Fill"
// und "... Key" — teilen sich den langen Node-Namen als Präfix, eine
// Kürzung von VORNE zeigte für beide identisch "OGraf Gra…" und verlor
// genau das unterscheidende letzte Wort. Fix: das letzte Wort bevorzugen
// (meist die eigentliche Rolle — "Fill"/"Key"/"PGM"), außer es ist eine
// nackte Zahl (generische "<Label> Sender N"-Fallback-Namen ohne eigenes
// Label, s. `omp_node_sdk::node::run`) — dann die letzten zwei Wörter
// ("Sender 1"), damit wenigstens Video-/Audio-Sender-Nummer erkennbar
// bleibt (Farbe unterscheidet Video/Audio ohnehin zusätzlich).
// s. #renderTile-Aufrufstelle: fester Zeichen-Budget-Kürzung statt
// Live-Textmessung (gleiches Prinzip wie portShortLabel unten). Labels
// folgen überwiegend dem Muster "<Beschreibung> (<Instanz-ID-Präfix>)"
// (main.rs-Konvention aller Nodes) — die ID-Klammer ist gerade bei
// mehreren Instanzen desselben Typs das eigentlich unterscheidende
// Merkmal (s. DSK-Fill/Key-Diskussion), deshalb wird sie bevorzugt
// erhalten und nur der Beschreibungsteil gekürzt, statt blind vom Ende
// abzuschneiden.
function truncateTileTitle(label: string, maxLen: number): string {
  if (label.length <= maxLen) return label;
  const match = label.match(/^(.*) (\([0-9a-fA-F]{4,}\))$/);
  if (match) {
    const [, prefix, suffix] = match;
    const prefixBudget = maxLen - 1 - suffix.length;
    if (prefixBudget >= 3) {
      return `${prefix.slice(0, prefixBudget)}…${suffix}`;
    }
  }
  return `${label.slice(0, maxLen - 1)}…`;
}

function portShortLabel(label: string): string {
  const words = label.trim().split(/\s+/);
  const last = words[words.length - 1] ?? label;
  const isBareNumber = /^\d+$/.test(last);
  const candidate = isBareNumber && words.length >= 2 ? words.slice(-2).join(" ") : last;
  const max = 10;
  return candidate.length > max ? `${candidate.slice(0, max - 1)}…` : candidate;
}

// Re-export für Tests/andere Module, die die reinen Helfer direkt
// brauchen, ohne den Custom Element selbst zu laden.
export { screenToWorld, worldToScreen };

customElements.define("omp-flow-canvas", FlowCanvas);
