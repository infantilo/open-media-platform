// Reine Logik des Analyse-Arbeitsplatzes (analysis-panel.ts): Auswahl und Reihenfolge der Messreihen, Skalen, Lücken.

export interface SeriesInfo {
  subject: string;
  metric: string;
  label: string;
  unit: string;
}
/** [Unix-Sekunden, Mittel, Min, Max] */
export type Point = [number, number, number, number];

export const RANGES = [
  { id: "15m", s: 900 },
  { id: "1h", s: 3600 },
  { id: "6h", s: 6 * 3600 },
  { id: "24h", s: 24 * 3600 },
] as const;
export const MAX_CHARTS = 12;

export const seriesKey = (s: { subject: string; metric: string }) => `${s.subject} ${s.metric}`;

/** Gehört die Reihe zu einer Station der Kette (oder zu einem Rechner)? */
export function relevant(s: SeriesInfo, chain: string[]): boolean {
  if (s.subject.startsWith("host:")) return true;
  return chain.some((n) => s.subject === `node:${n}` || s.subject.startsWith(`node:${n}/`));
}

const METRIC_ORDER = ["rate", "lost", "work_p99_ms", "peak_db", "phase", "still_s", "dark_pct", "shm", "cpu", "ram"];

function rank(s: SeriesInfo, chain: string[]): number {
  const metric = METRIC_ORDER.indexOf(s.metric);
  if (s.subject.startsWith("host:")) return 1000 + metric;
  const station = chain.findIndex((n) => s.subject.startsWith(`node:${n}`));
  // Erst Rate und Verlust jeder Station entlang der Kette, dann Rechenzeit, dann CPU/RAM.
  const group = metric < 2 ? 0 : metric < 7 ? 1 : 2;
  return group * 100 + station * 10 + metric;
}

export function sortSeries(list: SeriesInfo[], chain: string[]): SeriesInfo[] {
  return list.filter((s) => relevant(s, chain)).sort((a, b) => rank(a, chain) - rank(b, chain) || a.label.localeCompare(b.label));
}

/** Voreinstellung: die ersten 12; Rechner-Werte behalten dabei bis zu drei Plätze. */
export function defaultSelection(sorted: SeriesInfo[]): string[] {
  const host = sorted.filter((s) => s.subject.startsWith("host:")).slice(0, 3);
  const node = sorted.filter((s) => !s.subject.startsWith("host:")).slice(0, MAX_CHARTS - host.length);
  return [...node, ...host].map(seriesKey);
}

/** Zusammenhängende Stücke: an einer Lücke wird nicht verbunden. */
export function segments(points: Point[], gaps: [number, number][]): Point[][] {
  const after = new Set(gaps.map((g) => g[1]));
  const out: Point[][] = [];
  for (const p of points) {
    if (!out.length || after.has(p[0])) out.push([]);
    out[out.length - 1].push(p);
  }
  return out;
}

/** Obere Skalengrenze: 1, 2, 5 × Zehnerpotenz; Prozente enden bei 100. */
export function niceMax(max: number, unit: string): number {
  if (unit === "%" && max <= 100) return 100;
  if (max <= 1) return 1;
  const p = 10 ** Math.floor(Math.log10(max));
  return [1, 2, 5, 10].map((f) => f * p).find((v) => v >= max)!;
}

/** Messwert zum Zeitpunkt t; null, wenn dort keiner liegt (Lücke). */
export function valueAt(points: Point[], t: number, step: number): Point | null {
  let best: Point | null = null;
  for (const p of points) if (!best || Math.abs(p[0] - t) < Math.abs(best[0] - t)) best = p;
  return best && Math.abs(best[0] - t) <= step * 1.5 ? best : null;
}

export interface AnalysisQuery {
  node: string;
  range: string;
  /** Fester Ausschnitt [von, bis] in Unix-Sekunden. */
  zoom?: [number, number];
}

export function formatHash(q: AnalysisQuery): string {
  const p = new URLSearchParams({ node: q.node, range: q.range });
  if (q.zoom) p.set("zoom", q.zoom.join("-"));
  return `#analyse?${p}`;
}

export function parseHash(hash: string): AnalysisQuery | null {
  if (!hash.startsWith("#analyse?")) return null;
  const p = new URLSearchParams(hash.slice(9));
  const zoom = p.get("zoom")?.split("-").map(Number);
  const range = RANGES.find((r) => r.id === p.get("range"))?.id ?? "15m";
  return { node: p.get("node") ?? "", range, ...(zoom?.length === 2 && zoom[1] > zoom[0] ? { zoom: [zoom[0], zoom[1]] } : {}) };
}

export interface Graph {
  nodes: { id: string; label: string; inputs: { id: string; format?: string }[]; outputs: { id: string; format?: string }[] }[];
  edges: { fromSender: string; toReceiver: string; media?: { state: string } }[];
}

export interface Link {
  senderId: string;
  from: string;
  to: string;
  state?: string;
}

/** Die Leitungen zwischen den Stationen der Kette, je Ausgang einmal. */
export function links(g: Graph, chain: string[]): Link[] {
  const owner = new Map<string, { id: string; label: string }>();
  for (const n of g.nodes) for (const p of [...n.inputs, ...n.outputs]) owner.set(p.id, n);
  const seen = new Set<string>();
  return g.edges.flatMap((e) => {
    const a = owner.get(e.fromSender), b = owner.get(e.toReceiver);
    if (!a || !b || !chain.includes(a.id) || !chain.includes(b.id) || seen.has(e.fromSender)) return [];
    seen.add(e.fromSender);
    return [{ senderId: e.fromSender, from: a.label, to: b.label, state: e.media?.state }];
  });
}

/** Alle Stationen oberhalb des Nodes samt ihm selbst, Quellen zuerst. Schleifen enden beim zweiten Besuch. */
export function upstream(g: Graph, node: string): string[] {
  const owner = new Map<string, string>();
  for (const n of g.nodes) for (const p of [...n.inputs, ...n.outputs]) owner.set(p.id, n.id);
  const seen = new Set<string>();
  const out: string[] = [];
  const walk = (id: string) => {
    if (seen.has(id)) return;
    seen.add(id);
    for (const e of g.edges) {
      if (owner.get(e.toReceiver) === id) {
        const from = owner.get(e.fromSender);
        if (from) walk(from);
      }
    }
    out.push(id);
  };
  walk(node);
  return out;
}

export interface Band {
  hour: number;
  median: number;
  low: number;
  high: number;
}

/** Wie weit die Reihe ihren Normalbereich verlässt (0 = innerhalb oder kein Vergleich), in Vielfachen der Bandbreite. */
export function deviation(points: Point[], band: Band[]): number {
  const byHour = new Map(band.map((b) => [b.hour, b]));
  let worst = 0;
  for (const p of points) {
    const b = byHour.get(Math.floor(p[0] / 3600) * 3600);
    if (!b) continue;
    const out = Math.max(0, p[1] - b.high, b.low - p[1]);
    // Ein sehr schmales Band (immer derselbe Wert) darf Kleinigkeiten nicht aufblasen.
    worst = Math.max(worst, out / Math.max(b.high - b.low, Math.abs(b.median) * 0.1, 1));
  }
  return worst;
}

/** [Index, Ankunft in µs, Länge, Ausgang: 0 durch, 1 ausgelassen, 2 abgewiesen] */
export type Frame = [number, number, number, number];
export interface FrameColumn {
  label: string;
  frames: Frame[];
}
/** null = außerhalb des festgehaltenen Zeitraums; "missing" = hätte da sein müssen. */
export type Cell = { ms: number; outcome: number } | "missing" | null;
export interface FrameRow {
  index: number;
  cells: Cell[];
}

/**
 * Bildgenaue Tabelle: Zeile = Bildnummer, Spalte = Station. Gezeigt werden die Umgebungen von Fehlstellen (±3 Bilder),
 * ohne Fehlstellen die letzten Bilder. `bad` zählt alle fehlenden oder abgewiesenen Bilder.
 */
export function frameTable(cols: FrameColumn[], max = 100): { rows: FrameRow[]; bad: number } {
  const maps = cols.map((c) => new Map(c.frames.map((f) => [f[0], f])));
  const ranges = cols.map((c) => c.frames.length ? [c.frames[0][0], c.frames[c.frames.length - 1][0]] : [Infinity, -Infinity]);
  const indices = [...new Set(cols.flatMap((c) => c.frames.map((f) => f[0])))].sort((a, b) => a - b);
  const rows: FrameRow[] = indices.map((index) => {
    const first = Math.min(...maps.map((m) => m.get(index)?.[1] ?? Infinity));
    return {
      index,
      cells: maps.map((m, i): Cell => {
        const f = m.get(index);
        if (f) return { ms: (f[1] - first) / 1000, outcome: f[3] };
        return index > ranges[i][0] && index < ranges[i][1] ? "missing" : null;
      }),
    };
  });
  const isBad = (r: FrameRow) => r.cells.some((c) => c === "missing" || (c !== null && c.outcome === 2));
  const keep = new Set<number>();
  let bad = 0;
  rows.forEach((r, i) => {
    if (!isBad(r)) return;
    bad++;
    for (let k = Math.max(0, i - 3); k <= Math.min(rows.length - 1, i + 3); k++) keep.add(k);
  });
  const chosen = bad ? [...keep].sort((a, b) => a - b).map((i) => rows[i]) : rows;
  return { rows: chosen.slice(-max), bad };
}

/** Wo eine Leitungsprobe möglich ist: Eingang mit freiem Bild und Ton, Messpunkt mit Bild- und Tonausgang. */
export function lineTestChoices(g: Graph): { entries: Graph["nodes"]; exits: Graph["nodes"] } {
  const taken = new Set(g.edges.map((e) => e.toReceiver));
  const first = (ports: { id: string; format?: string }[], kind: string) => ports.find((p) => p.format?.endsWith(kind));
  const both = (ports: { id: string; format?: string }[]) => [first(ports, "video"), first(ports, "audio")];
  return {
    entries: g.nodes.filter((n) => both(n.inputs).every((p) => p && !taken.has(p.id))),
    exits: g.nodes.filter((n) => both(n.outputs).every(Boolean)),
  };
}
