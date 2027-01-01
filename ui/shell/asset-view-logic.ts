import { t as tt } from "./i18n.ts";
// Reine Logik für <omp-asset-view> (Kapitel 21 Phase 6 Teil 3) — DOM-
// frei, per `deno test` geprüft, gleiches Trennungsmuster wie
// console-logic.ts/process-editor-logic.ts.
//
// Wire-Formate identisch zu orchestrator/internal/asset/types.go (JSON-
// Feldnamen 1:1) — eigene, lokale Deklaration statt eines Imports, wie
// jede andere View-Datei in diesem Projekt.

export interface AssetMetadata {
  system?: Record<string, unknown>;
  technical?: Record<string, unknown>;
  descriptive?: Record<string, unknown>;
  editorial?: Record<string, unknown>;
  custom?: Record<string, unknown>;
  ai?: Record<string, unknown>;
}

export interface Asset {
  id: string;
  type: string;
  title: string;
  description?: string;
  status: string;
  currentVersionId?: string;
  metadata: AssetMetadata;
  createdBy: string;
  updatedBy: string;
  rowVersion: number;
  createdAt: string;
  updatedAt: string;
}

export interface AssetVersion {
  id: string;
  assetId: string;
  versionNumber: number;
  parentVersionId?: string;
  status: string;
  changeReason?: string;
  createdBy: string;
  createdAt: string;
}

export interface Representation {
  id: string;
  assetVersionId: string;
  type: string;
  storage: { provider: string; uri: string };
  format?: string;
  codec?: string;
  container?: string;
  width?: number;
  height?: number;
  frameRate?: number;
  sampleRate?: number;
  channels?: number;
  bitrate?: number;
  sizeBytes?: number;
  checksum?: string;
  createdAt: string;
}

// GET /api/v1/asset-lifecycle — erlaubte Übergänge direkt aus
// asset.LifecycleTransitions/VersionTransitions (kein Duplikat hier).
export interface LifecycleGraph {
  asset: Record<string, string[]>;
  version: Record<string, string[]>;
}

// B6: die sechs Metadaten-Kategorien, Reihenfolge = Anzeige-Reihenfolge.
export const METADATA_CATEGORIES: { key: keyof AssetMetadata; label: string }[] = [
  { key: "descriptive", label: tt("avl.093ab0") },
  { key: "editorial", label: tt("avl.02822c") },
  { key: "technical", label: tt("avl.c52083") },
  { key: "custom", label: tt("avl.133411") },
  { key: "ai", label: "KI-generiert" },
  { key: "system", label: tt("avl.a45da9") },
];

// Anzeige-Texte für den Asset-Lifecycle (B8). Unbekannte Zustände
// (Backend erweitert, UI noch nicht) fallen auf den Rohwert zurück.
export const ASSET_STATUS_LABEL: Record<string, string> = {
  ingesting: tt("avl.4bf36f"),
  registered: tt("avl.469b92"),
  processing: "In Verarbeitung",
  ready: tt("avl.379ee8"),
  in_review: tt("avl.9b9437"),
  approved: tt("avl.6bb8d0"),
  published: tt("avl.18a0e4"),
  archived: tt("avl.d11aee"),
  expired: tt("avl.768a27"),
  deleted: tt("avl.b74b71"),
};

export function statusLabel(status: string): string {
  return ASSET_STATUS_LABEL[status] ?? status;
}

// Vorschläge für die freien Typ-Felder (Backend: TEXT ohne Enum, B2/B4)
// — nur <datalist>-Hinweise, jeder andere Wert bleibt erlaubt.
export const ASSET_TYPE_SUGGESTIONS = ["video", "audio", "image", "graphic", "document", "subtitle"];
export const REPRESENTATION_TYPE_SUGGESTIONS = [
  "master",
  "mezzanine",
  "proxy",
  "thumbnail",
  "audio_stem",
  "caption",
  "transcoded",
];
export const STORAGE_PROVIDER_SUGGESTIONS = ["filesystem", "s3", "http", "tams"];

// ---- Metadaten-Editor ------------------------------------------------------------------------

// Eine Zeile im Schlüssel/Wert-Editor. json=true: der Wert war im
// Original kein String (Zahl/Bool/Objekt/Liste) und wird als JSON
// bearbeitet — sonst würde ein Speichern ohne jede Änderung z. B. eine
// Zahl stillschweigend in einen String verwandeln. Neue Zeilen sind
// immer Strings (json=false): ein Titel "2024" darf nicht zur Zahl
// werden, nur weil er wie eine aussieht.
export interface MetadataRow {
  key: string;
  value: string;
  json: boolean;
}

export type MetadataRows = Record<keyof AssetMetadata, MetadataRow[]>;

export function metadataToRows(meta: AssetMetadata | undefined): MetadataRows {
  const out = {} as MetadataRows;
  for (const { key } of METADATA_CATEGORIES) {
    const entries = Object.entries(meta?.[key] ?? {});
    out[key] = entries.map(([k, v]) =>
      typeof v === "string" ? { key: k, value: v, json: false } : { key: k, value: JSON.stringify(v), json: true }
    );
  }
  return out;
}

// rowsToMetadata: Rückweg mit Validierung — leere Zeilen (Schlüssel UND
// Wert leer) werden ignoriert, ein leerer Schlüssel mit Wert, doppelte
// Schlüssel je Kategorie und ungültiges JSON sind Fehler (mit Kategorie
// + Schlüssel im Text, damit die Meldung ohne Technik-Wissen auffindbar
// ist). Leere Kategorien werden weggelassen (Backend: omitempty).
export function rowsToMetadata(rows: MetadataRows): { ok: true; metadata: AssetMetadata } | { ok: false; error: string } {
  const metadata: AssetMetadata = {};
  for (const { key: cat, label } of METADATA_CATEGORIES) {
    const obj: Record<string, unknown> = {};
    for (const row of rows[cat] ?? []) {
      const k = row.key.trim();
      if (!k && !row.value.trim()) continue;
      if (!k) return { ok: false, error: tt("avl.29cb3a", { p0: label, p1: row.value }) };
      if (k in obj) return { ok: false, error: tt("y.dupField", { p0: label, p1: k }) };
      if (row.json) {
        try {
          obj[k] = JSON.parse(row.value);
        } catch {
          return { ok: false, error: tt("avl.70ac00", { p0: label, p1: k }) };
        }
      } else {
        obj[k] = row.value;
      }
    }
    if (Object.keys(obj).length > 0) metadata[cat] = obj;
  }
  return { ok: true, metadata };
}

// ---- Anzeige-Formatierung --------------------------------------------------------------------

export function formatBytes(n: number | undefined): string {
  if (n === undefined || n === null) return "";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let v = n;
  let i = 0;
  while (v >= 1000 && i < units.length - 1) {
    v /= 1000;
    i++;
  }
  return i === 0 ? `${v} B` : `${v.toFixed(v < 10 ? 1 : 0)} ${units[i]}`;
}

export function formatBitrate(bps: number | undefined): string {
  if (bps === undefined || bps === null) return "";
  if (bps >= 1_000_000) return tt("avl.d94f16", { p0: +(bps / 1_000_000).toFixed(1) });
  if (bps >= 1000) return `${+(bps / 1000).toFixed(0)} kbit/s`;
  return `${bps} bit/s`;
}

// Kompakte technische Zusammenfassung einer Representation — nur
// tatsächlich gesetzte Felder (B4: nicht jede Representation hat z. B.
// eine Framerate), "·"-getrennt.
export function representationSummary(r: Representation): string {
  const parts: string[] = [];
  if (r.width && r.height) parts.push(`${r.width}×${r.height}`);
  if (r.frameRate) parts.push(`${+r.frameRate.toFixed(3)} fps`);
  const codec = [r.codec, r.container || r.format].filter(Boolean).join("/");
  if (codec) parts.push(codec);
  if (r.sampleRate) parts.push(`${+(r.sampleRate / 1000).toFixed(1)} kHz`);
  if (r.channels) parts.push(`${r.channels} ch`);
  if (r.bitrate) parts.push(formatBitrate(r.bitrate));
  if (r.sizeBytes) parts.push(formatBytes(r.sizeBytes));
  return parts.join(" · ");
}

// parseOptionalNumber: Formularfeld → Zahl oder "nicht gesetzt". Leer =
// undefined (Feld wird weggelassen), ungültig = Fehler statt stiller 0.
export function parseOptionalNumber(
  text: string,
  opts: { integer?: boolean } = {},
): { ok: true; value: number | undefined } | { ok: false } {
  const t = text.trim().replace(",", ".");
  if (!t) return { ok: true, value: undefined };
  const n = Number(t);
  if (!Number.isFinite(n) || n < 0) return { ok: false };
  if (opts.integer && !Number.isInteger(n)) return { ok: false };
  return { ok: true, value: n };
}

// filterAssets: clientseitige Filterung — Freitext über Titel/
// Beschreibung/Typ, plus Typ/Status exakt. Gelöschte Assets (B8-
// Endzustand, bleiben als Datensatz erhalten) sind standardmäßig
// ausgeblendet, außer es wird explizit nach Status "deleted" gefiltert
// oder showDeleted gesetzt. Bewusst clientseitig statt ?type=&status=:
// die Typ-Auswahl leitet sich aus der geladenen Gesamtliste ab und
// würde bei serverseitiger Filterung mitschrumpfen.
export interface AssetFilter {
  query: string;
  type: string;
  status: string;
  showDeleted: boolean;
  /** Dateizustand (Kapitel 86): "" = alle, "problem" = fehlt/teilweise/nicht erreichbar, sonst genau ein Zustand. */
  fileState?: string;
}

/** Zustand der Dateien eines Assets (GET /api/v1/files/asset-states). */
export type FileState = "ok" | "missing" | "partial" | "unreachable" | "unchecked" | "none";

export const FILE_FILTERS = ["problem", "ok", "missing", "partial", "unreachable", "unchecked", "none"] as const;

/** Passt der Dateizustand eines Assets zum Filter? Ohne Angabe zum Asset (Modul aus) zählt es als „nie geprüft“. */
export function matchesFileState(filter: string | undefined, state: string | undefined): boolean {
  if (!filter) return true;
  const s = state ?? "unchecked";
  if (filter === "problem") return s === "missing" || s === "partial" || s === "unreachable";
  return s === filter;
}

export function filterAssets(assets: Asset[], f: AssetFilter, fileStates?: Map<string, string>): Asset[] {
  const q = f.query.trim().toLowerCase();
  return assets.filter((a) => {
    if (f.type && a.type !== f.type) return false;
    if (!matchesFileState(f.fileState, fileStates?.get(a.id))) return false;
    if (f.status && a.status !== f.status) return false;
    if (!f.status && !f.showDeleted && a.status === "deleted") return false;
    if (!q) return true;
    return a.title.toLowerCase().includes(q) || (a.description ?? "").toLowerCase().includes(q) ||
      a.type.toLowerCase().includes(q);
  });
}

// ---- Feld-Registry (Kapitel 78.1) -----------------------------------------------------------------

// GET /api/v1/asset-fields: registrierte und mitgelieferte Metadatenfelder.
export interface MetaFieldDef {
  id: string;
  assetType?: string;
  category: keyof AssetMetadata;
  key: string;
  label: string;
  description?: string;
  dataType: "text" | "longtext" | "integer" | "number" | "boolean" | "date" | "datetime" | "enum" | "url" | "table";
  required?: boolean;
  multiple?: boolean;
  enumValues?: string[];
  ebucoreTarget?: string;
  builtin?: boolean;
}

function coerceScalar(def: MetaFieldDef, v: unknown): unknown {
  if (typeof v !== "string") return v;
  const s = v.trim();
  switch (def.dataType) {
    case "integer":
    case "number": {
      if (s === "") return v;
      const n = Number(s);
      return Number.isFinite(n) ? n : v; // unlesbar: Text lassen, das Backend meldet den Fehler mit Feldnamen
    }
    case "boolean":
      if (/^(true|ja|yes|1)$/i.test(s)) return true;
      if (/^(false|nein|no|0)$/i.test(s)) return false;
      return v;
    default:
      return v;
  }
}

// Wandelt die im Editor als Text getippten Werte registrierter Felder in ihren Datentyp (Zahl, Ja/Nein) und
// verpackt Mehrfachfelder als Liste. Werte freier Schlüssel bleiben unverändert (Editor-Regel: Text bleibt Text).
export function coerceMetadata(metadata: AssetMetadata, defs: MetaFieldDef[]): AssetMetadata {
  const byKey = new Map(defs.map((d) => [`${d.category}.${d.key}`, d]));
  const out: AssetMetadata = {};
  for (const { key: cat } of METADATA_CATEGORIES) {
    const block = metadata[cat];
    if (!block) continue;
    const next: Record<string, unknown> = {};
    for (const [k, v] of Object.entries(block)) {
      const def = byKey.get(`${cat}.${k}`);
      if (!def) {
        next[k] = v;
        continue;
      }
      if (def.dataType === "table") {
        next[k] = v;
      } else if (def.multiple) {
        const items = Array.isArray(v) ? v : [v];
        next[k] = items.map((x) => coerceScalar(def, x));
      } else {
        next[k] = coerceScalar(def, v);
      }
    }
    out[cat] = next;
  }
  return out;
}

// ---- TAMS-Verweise (Kapitel 105.6) ---------------------------------------------------------------------------------------------
// Eine Aufnahme in einen TAMS-Speicher ist kein Datei-Asset, sondern ein Verweis: Darstellung `tams-video`/`tams-audio` mit
// Anbieter `tams` und URI `tams://<Flow-ID>?timerange=[<von>_<bis>)` (Zeiten als Sekunden:Nanosekunden).

export interface TamsRef {
  flowId: string;
  start: string;
  end: string;
}

export function parseTamsUri(uri: string): TamsRef | null {
  const m = /^tams:\/\/([0-9a-fA-F-]{36})\?timerange=(.+)$/.exec(uri);
  if (!m) return null;
  let range: string;
  try {
    range = decodeURIComponent(m[2]);
  } catch {
    return null;
  }
  const r = /^\[(-?\d+:\d+)_(-?\d+:\d+)\)$/.exec(range);
  return r ? { flowId: m[1], start: r[1], end: r[2] } : null;
}

export interface TamsPlay {
  videoFlow: string;
  audioFlow: string;
  start: string;
  end: string;
}

/** Argumente für `tams.play` aus den Darstellungen einer Version; `null`, wenn keine TAMS-Verweise darin liegen. */
export function tamsPlayArgs(reps: Representation[]): TamsPlay | null {
  let video: TamsRef | null = null;
  let audio: TamsRef | null = null;
  for (const r of reps) {
    if (r.storage.provider !== "tams") continue;
    const ref = parseTamsUri(r.storage.uri);
    if (!ref) continue;
    if (r.type === "tams-video") video ??= ref;
    else if (r.type === "tams-audio") audio ??= ref;
  }
  const base = video ?? audio;
  if (!base) return null;
  return { videoFlow: video?.flowId ?? "", audioFlow: audio?.flowId ?? "", start: base.start, end: base.end };
}

/** Ob ein Node-Descriptor die Wiedergabe-Methode des TAMS-Lesers anbietet. */
export function hasTamsPlay(descriptor: { methods?: { name?: string }[] } | null | undefined): boolean {
  return !!descriptor?.methods?.some((m) => m.name === "tams.play");
}

// ---- Export-Datei auf einem anderen Host (Kapitel 105.6) ------------------------------------------------------------------------
// Der Wiedergabe-Node legt die Datei auf SEINEM Rechner ab. Läuft er auf einem anderen Host als der Orchestrator, wird sie über die
// Datei-Übertragung (Dateien → Übertragen) zu einem Dateiort des Orchestrators kopiert und erst dann als Asset registriert.

export interface FileRoot {
  id: string;
  name: string;
  /** "" = Rechner des Orchestrators */
  hostId: string;
  path: string;
  readOnly?: boolean;
  shared?: boolean;
  hosts?: string[];
}

/** Dateiort auf `hostId`, der den absoluten Pfad enthält (der längste gewinnt), samt Pfad relativ zum Ort. */
export function findRootForPath(roots: FileRoot[], hostId: string, abs: string): { root: FileRoot; rel: string } | null {
  let best: { root: FileRoot; rel: string } | null = null;
  for (const r of roots) {
    const serves = r.hostId === hostId || (r.shared === true && (r.hosts ?? []).includes(hostId));
    if (!serves) continue;
    const base = r.path.replace(/\/+$/, "");
    if (!abs.startsWith(base + "/")) continue;
    const rel = abs.slice(base.length + 1);
    if (!rel || rel.split("/").includes("..")) continue;
    if (!best || base.length > best.root.path.replace(/\/+$/, "").length) best = { root: r, rel };
  }
  return best;
}

/** Beschreibbarer Dateiort auf dem Rechner des Orchestrators (Ziel der Übertragung). */
export function localWritableRoot(roots: FileRoot[]): FileRoot | undefined {
  return roots.find((r) => r.hostId === "" && !r.readOnly && !r.shared) ?? roots.find((r) => (r.hostId === "" || (r.hosts ?? []).includes("")) && !r.readOnly);
}

/** Absoluter Pfad einer Datei `rel` im Dateiort. */
export function absInRoot(root: FileRoot, rel: string): string {
  return root.path.replace(/\/+$/, "") + "/" + rel.replace(/^\/+/, "");
}

// ---- Aufnahmen im Speicher → Ausschnitt als Asset ---------------------------------------------------------------------------

/** Ein Eintrag von `tams.recordings` eines TAMS-Lesers. */
export interface TamsRecording {
  id: string;
  format: "video" | "audio";
  label: string;
  start: string;
  end: string;
}

/** Bild und Ton derselben Aufnahme (gleiche Bezeichnung, überlappende Zeit). */
export interface TamsTake {
  label: string;
  video?: TamsRecording;
  audio?: TamsRecording;
  startNs: bigint;
  endNs: bigint;
}

export function tamsNs(t: string): bigint | null {
  const m = /^(\d+):(\d{1,9})$/.exec(t);
  return m ? BigInt(m[1]) * 1_000_000_000n + BigInt(m[2]) : null;
}

export const tamsTime = (ns: bigint): string => `${ns / 1_000_000_000n}:${ns % 1_000_000_000n}`;

export function groupTamsRecordings(list: TamsRecording[]): TamsTake[] {
  const takes: TamsTake[] = [];
  // Erst die Bilder, damit jeder Ton seinen Partner findet.
  for (const r of [...list].sort((a, b) => Number(a.format === "audio") - Number(b.format === "audio"))) {
    const s = tamsNs(r.start);
    const e = tamsNs(r.end);
    if (s === null || e === null || e <= s) continue;
    const mate = r.format === "audio" ? takes.find((t) => t.video && !t.audio && t.label === r.label && s < t.endNs && e > t.startNs) : undefined;
    if (mate) mate.audio = r;
    else takes.push({ label: r.label, [r.format]: r, startNs: s, endNs: e });
  }
  return takes.sort((a, b) => (a.endNs < b.endNs ? 1 : a.endNs > b.endNs ? -1 : 0));
}

/** Versatz ab Aufnahmebeginn: `Sekunden`, `mm:ss` oder `hh:mm:ss`, jeweils mit Nachkommastellen; `null` bei Unsinn. */
export function parseOffsetNs(text: string): bigint | null {
  const parts = text.trim().replace(",", ".").split(":");
  if (parts.length > 3 || parts.some((p, i) => !(i === parts.length - 1 ? /^\d+(\.\d+)?$/ : /^\d+$/).test(p))) return null;
  const seconds = parts.reduce((sum, p) => sum * 60 + Number(p), 0);
  return BigInt(Math.round(seconds * 1000)) * 1_000_000n;
}

/** TAMS-Verweise eines Ausschnitts (Versatz ab Aufnahmebeginn); `null`, wenn er nicht in der Aufnahme liegt. */
export function tamsExcerpt(take: TamsTake, fromNs: bigint, toNs: bigint): { type: "tams-video" | "tams-audio"; uri: string }[] | null {
  const start = take.startNs + fromNs;
  const end = take.startNs + toNs;
  if (fromNs < 0n || end <= start || end > take.endNs) return null;
  const uri = (id: string) => `tams://${id}?timerange=[${tamsTime(start)}_${tamsTime(end)})`;
  const out: { type: "tams-video" | "tams-audio"; uri: string }[] = [];
  if (take.video) out.push({ type: "tams-video", uri: uri(take.video.id) });
  if (take.audio) out.push({ type: "tams-audio", uri: uri(take.audio.id) });
  return out;
}
