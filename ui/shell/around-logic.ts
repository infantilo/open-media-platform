// Reine Logik des Rückblicks (around-view.ts, UMSETZUNG.md Kap. 134).
import type { TLItem } from "./timeline-logic.ts";

/** Ereignis „omp-open-around“: start/end in ms; ohne end ist es ein Zeitpunkt. */
export interface AroundRequest {
  start: number;
  end?: number;
  title?: string;
}

export const LEAD_MS = 5 * 60_000;
export const TAIL_MS = 2 * 60_000;
export const STEP_MS = 5 * 60_000;
export const MAX_MS = 6 * 3_600_000;

/** Fenster um ein Ereignis, um earlier/later Schritte erweitert, höchstens MAX_MS. */
export function windowFor(r: AroundRequest, earlier = 0, later = 0): { from: number; to: number } {
  const from = r.start - LEAD_MS - earlier * STEP_MS;
  const to = Math.max(r.end ?? r.start, r.start) + TAIL_MS + later * STEP_MS;
  return { from, to: Math.min(to, from + MAX_MS) };
}

/** Abstand zum Beginn als „−02:10“ / „+00:05“ (ab einer Stunde mit Stunden). */
export function offset(atMs: number, startMs: number): string {
  const s = Math.round((atMs - startMs) / 1000);
  const a = Math.abs(s);
  const two = (n: number) => String(n).padStart(2, "0");
  const h = Math.floor(a / 3600);
  return `${s < 0 ? "−" : "+"}${h ? `${h}:` : ""}${two(Math.floor(a / 60) % 60)}:${two(a % 60)}`;
}

export interface Group {
  item: TLItem;
  count: number;
  first: number;
  last: number;
}

/** Fasst gleichartige Zeilen zusammen (Zahlen und IDs zählen nicht); Reihenfolge = erstes Auftreten. */
export function group(items: TLItem[], text: (i: TLItem) => string): Group[] {
  const out = new Map<string, Group>();
  for (const i of items) {
    const key = `${i.source}|${i.kind}|${i.subject ?? ""}|${text(i).replace(/[0-9a-f]{8}-[0-9a-f-]{27}|\d+/gi, "#")}`;
    const at = Date.parse(i.at);
    const g = out.get(key);
    if (g) {
      g.count++;
      g.last = Math.max(g.last, at);
    } else out.set(key, { item: i, count: 1, first: at, last: at });
  }
  return [...out.values()];
}

/** Akteur ist eine Maschine (Node-/Dienstkennung aus Hex), keine Person. */
export const isMachine = (actor: string | undefined): boolean => !!actor && /^[0-9a-f]{32}$|^[0-9a-f]{8}-[0-9a-f-]{27}$/i.test(actor);
