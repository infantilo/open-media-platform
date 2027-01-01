import { t as tt } from "../host.ts";
// Reine Logik der Playout-Admin-Ansicht (Kapitel 27 / P7) — ohne DOM, testbar.

export interface TriggerRecord {
  id: string;
  correlationId: string;
  originChannel: string;
  targetChannel: string;
  event: string;
  seq: number;
  status: string;
  detail?: string;
  createdAt: string;
  statusAt: string;
  targetTime?: string;
  latePolicy: string;
  attempts: number;
}

export interface TriggerRule {
  id: string;
  origin: string;
  target: string;
}

const STATUS_TEXT: Record<string, string> = {
  published: tt("pal.bcc372"),
  scheduled: tt("pal.371fe9"),
  applied: tt("pal.42d382"),
  applied_late: tt("pal.468b4a"),
  skipped_late: tt("pal.44500e"),
  failed: tt("misc.failed"),
  rejected: tt("pal.3681f2"),
  denied: tt("pal.c6ac2b"),
  expired: tt("pal.c4c5a4"),
};

export function statusText(s: string): string {
  return STATUS_TEXT[s] ?? s;
}

/** Farbklasse: ok / warn / bad / neutral. */
export function statusTone(s: string): "ok" | "warn" | "bad" | "neutral" {
  switch (s) {
    case "applied":
      return "ok";
    case "applied_late":
    case "skipped_late":
    case "scheduled":
      return "warn";
    case "failed":
    case "rejected":
    case "denied":
    case "expired":
      return "bad";
    default:
      return "neutral";
  }
}

/** „channel:abc“ → „Channel National“, „group:regional“ → „Gruppe regional“, „*“ → „alle“. */
export function describeSelector(sel: string, channelName: (id: string) => string): string {
  if (sel === "*") return "alle";
  if (sel.startsWith("group:")) return tt("pal.98a213", { p0: sel.slice(6) });
  if (sel.startsWith("channel:")) return tt("pal.2849e8", { p0: channelName(sel.slice(8)) });
  return sel;
}

export interface TriggerGroup {
  correlationId: string;
  origin: string;
  event: string;
  at: string;
  items: TriggerRecord[];
}

/** Gruppiert Zustellungen nach Korrelations-ID (ein Trigger an eine Gruppe = mehrere Zeilen), neueste zuerst. */
export function groupByCorrelation(list: readonly TriggerRecord[]): TriggerGroup[] {
  const groups = new Map<string, TriggerGroup>();
  for (const r of list) {
    let g = groups.get(r.correlationId);
    if (!g) {
      g = { correlationId: r.correlationId, origin: r.originChannel, event: r.event, at: r.createdAt, items: [] };
      groups.set(r.correlationId, g);
    }
    g.items.push(r);
    if (r.createdAt > g.at) g.at = r.createdAt;
  }
  const out = [...groups.values()];
  for (const g of out) g.items.sort((a, b) => a.seq - b.seq || a.targetChannel.localeCompare(b.targetChannel));
  return out.sort((a, b) => (a.at < b.at ? 1 : -1));
}

// ---- As-Run (Kapitel 27 / P10, Spec §117–119) ----

export interface AsRunRow {
  key: string;
  kind: string; // primary | child | warning | trigger | operator
  recordedAt: string;
  eventId?: string;
  childId?: string;
  label?: string;
  asset?: string;
  source?: string;
  plannedStart?: string;
  actualStart?: string;
  plannedDurationMs?: number;
  actualEnd?: string;
  status?: string;
  reason?: string;
  mode?: string;
  operator?: string;
  action?: string;
  correlationId?: string;
  detail?: { metadata?: AsRunMeta[] };
}

/** Beim Sendestart festgehaltenes Asset-Feld (Kapitel 196). */
export interface AsRunMeta {
  key: string;
  label: string;
  columns?: string[];
  value: unknown;
}

export function metaText(m: AsRunMeta): string {
  const one = (v: unknown): string => {
    if (v && typeof v === "object" && !Array.isArray(v)) {
      const row = v as Record<string, unknown>;
      return (m.columns ?? Object.keys(row)).map((c) => row[c]).filter((x) => x !== undefined && x !== null && x !== "").join(", ");
    }
    return String(v);
  };
  return Array.isArray(m.value) ? m.value.map(one).join(m.columns ? " | " : "; ") : one(m.value);
}

/** Tabellenfelder, die in den Zeilen vorkommen — für die CSV-Aufteilung (eine Zeile je Musiktitel). */
export function tableFields(rows: AsRunRow[]): AsRunMeta[] {
  const found = new Map<string, AsRunMeta>();
  for (const r of rows) for (const m of r.detail?.metadata ?? []) if (m.columns?.length) found.set(m.key, m);
  return [...found.values()];
}

const KIND_TEXT: Record<string, string> = {
  primary: tt("pal.a4ecfc"),
  child: tt("pal.e15d27"),
  warning: tt("pal.d00803"),
  trigger: tt("pal.f698f6"),
  operator: tt("pal.eb2ead"),
};

export function asRunKindText(k: string): string {
  return KIND_TEXT[k] ?? k;
}

/** Abweichung Ist-Start − Plan-Start in Millisekunden (positiv = zu spät), `undefined` ohne Planzeit. */
export function startDeviationMs(r: AsRunRow): number | undefined {
  if (!r.plannedStart || !r.actualStart) return undefined;
  return Date.parse(r.actualStart) - Date.parse(r.plannedStart);
}

/** „+1,2 s“ / „−0,3 s“ / „±0“ bzw. „—“ ohne Planzeit. */
export function deviationText(ms: number | undefined): string {
  if (ms === undefined || Number.isNaN(ms)) return "—";
  if (Math.abs(ms) < 50) return "±0";
  const s = (Math.abs(ms) / 1000).toFixed(1).replace(".", ",");
  return `${ms > 0 ? "+" : "−"}${s} s`;
}

/** Ist-Dauer in ms (Start→Ende), `undefined` solange das Event läuft. */
export function actualDurationMs(r: AsRunRow): number | undefined {
  if (!r.actualStart || !r.actualEnd) return undefined;
  return Date.parse(r.actualEnd) - Date.parse(r.actualStart);
}

/** Dauer als „m:ss“. */
export function durationText(ms: number | undefined): string {
  if (ms === undefined || Number.isNaN(ms)) return "—";
  const t = Math.max(0, Math.round(ms / 1000));
  return `${Math.floor(t / 60)}:${String(t % 60).padStart(2, "0")}`;
}

/** Ton eines Endstatus: ok / warn / bad / neutral. */
export function asRunTone(r: AsRunRow): "ok" | "warn" | "bad" | "neutral" {
  if (r.kind === "warning") return "warn";
  switch (r.status) {
    case "COMPLETED":
      return "ok";
    case "RUNNING":
    case "ACTIVE":
    case "FIRED":
      return "neutral";
    case "FAILED":
      return "bad";
    case "STOPPED":
    case "INTERRUPTED":
      return "warn";
    default:
      return "neutral";
  }
}

/** Filtert nach Art (`""` = alle) und sortiert neueste zuerst. */
export function filterAsRun(rows: readonly AsRunRow[], kind: string): AsRunRow[] {
  return rows.filter((r) => !kind || r.kind === kind).sort((a, b) => (a.recordedAt < b.recordedAt ? 1 : a.recordedAt > b.recordedAt ? -1 : 0));
}

/** Channels, die zu `id` gehören: gleicher Workflow (z. B. Haupt- und Parallelkanal) oder über eine Trigger-Regel verbunden. */
export function linkedChannels(channels: readonly { id: string; name: string; workflowId?: string }[], rules: readonly TriggerRule[], id: string): string[] {
  const own = channels.find((c) => c.id === id);
  if (!own) return [];
  const is = (ref: string, c: { id: string; name: string }) => ref === c.id || ref === c.name;
  return channels.filter((c) => c.id !== id && ((own.workflowId && c.workflowId === own.workflowId) ||
    rules.some((r) => (is(r.origin, own) && is(r.target, c)) || (is(r.origin, c) && is(r.target, own))))).map((c) => c.id);
}

/** Zeitpunkt eines Eintrags auf der gemeinsamen Achse. */
export function asRunTime(r: AsRunRow): number {
  return Date.parse(r.actualStart ?? r.plannedStart ?? r.recordedAt);
}

/** Zeile der Parallel-Tabelle: je Channel höchstens ein Eintrag (Spalte), gleichzeitige stehen nebeneinander. */
export interface ParallelLine {
  time: number;
  cells: (AsRunRow | undefined)[];
}

/** Führt die As-Runs mehrerer Channels zeitlich zusammen (neueste zuerst); Einträge bis `toleranceMs` auseinander teilen eine Zeile. */
export function parallelLines(sets: readonly (readonly AsRunRow[])[], toleranceMs = 1000): ParallelLine[] {
  const all = sets.flatMap((rows, column) => rows.map((row) => ({ row, column, time: asRunTime(row) })));
  all.sort((a, b) => b.time - a.time);
  const out: ParallelLine[] = [];
  for (const e of all) {
    const last = out[out.length - 1];
    if (last && last.time - e.time <= toleranceMs && !last.cells[e.column]) last.cells[e.column] = e.row;
    else {
      const cells = new Array<AsRunRow | undefined>(sets.length).fill(undefined);
      cells[e.column] = e.row;
      out.push({ time: e.time, cells });
    }
  }
  return out;
}
