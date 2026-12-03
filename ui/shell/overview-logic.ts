// Reine Logik der Admin-Startseite (overview-view.ts): Gesamtstatus, Störungen der letzten Stunde, Speicher, Hosts, Sicherung.
import type { TLItem } from "./timeline-logic.ts";
import { problemsAt } from "./timeline-logic.ts";

export type Level = "ok" | "warn" | "err";

export interface Incident {
  item: TLItem; // jüngstes Auftreten
  count: number;
  severity: "warn" | "error";
  open: boolean; // zum Zeitpunkt „jetzt“ noch gestört
  log: boolean;
  code: string; // Fehlercode OMP-nnnn bei Log-Zeilen, sonst ""
}

/**
 * Warnungen und Fehler ab `sinceMs`, gleiche Art am gleichen Gegenstand zusammengefasst. Log-Fehler werden je Fehlercode
 * verdichtet (sie kommen sonst zu Hunderten); Audit-Einträge (abgewiesene Zugriffe) sind keine Störung.
 */
export function incidents(items: TLItem[], sinceMs: number, nowMs: number): Incident[] {
  const open = new Set(problemsAt(items, nowMs).map((p) => `${p.item.kind}|${p.item.subject ?? ""}`));
  const map = new Map<string, Incident>();
  for (const i of items) {
    if (i.severity === "info" || (i.source !== "event" && i.source !== "log") || Date.parse(i.at) < sinceMs) continue;
    const log = i.source === "log";
    if (log && i.severity !== "error") continue;
    const code = log ? /OMP-\d{4}/.exec(String(i.data?.message ?? ""))?.[0] ?? "" : "";
    const key = log ? `log|${code}` : `${i.kind}|${i.subject ?? ""}`;
    const cur = map.get(key);
    if (!cur) {
      map.set(key, { item: i, count: 1, severity: i.severity, open: !log && open.has(key), log, code });
      continue;
    }
    cur.count++;
    if (i.severity === "error") cur.severity = "error";
    if (Date.parse(i.at) > Date.parse(cur.item.at)) cur.item = i;
  }
  // Noch offen zuerst, dann Ereignisse vor Log-Meldungen, Fehler vor Warnungen, neueste zuerst.
  const rank = (x: Incident) => (x.open ? 0 : 4) + (x.log ? 2 : 0) + (x.severity === "error" ? 0 : 1);
  return [...map.values()].sort((a, b) => rank(a) - rank(b) || Date.parse(b.item.at) - Date.parse(a.item.at));
}

/** Gesamtstatus: kritische Alarme oder Selbsttest-Fehler = rot; offene Warnungen/Hinweise = gelb. */
export function overallLevel(critical: number, warnings: number, selftest: Level | undefined): Level {
  if (critical > 0 || selftest === "err") return "err";
  return warnings > 0 || selftest === "warn" ? "warn" : "ok";
}

export function storageLevel(free: number, total: number): Level {
  if (total <= 0) return "err";
  const share = free / total;
  return share < 0.05 ? "err" : share < 0.1 ? "warn" : "ok";
}

export function gib(bytes: number): string {
  const g = bytes / 1024 ** 3;
  return g >= 100 ? `${Math.round(g)} GiB` : `${g.toFixed(1)} GiB`;
}

export const HOST_ONLINE_MS = 15000;

export function hostOnline(receivedAt: string | undefined, nowMs: number): boolean {
  return !!receivedAt && nowMs - Date.parse(receivedAt) < HOST_ONLINE_MS;
}

/** Zeitpunkt der neuesten Sicherung aus Dateinamen `omp-YYYYMMDDTHHMMSSZ.…`; null ohne Sicherung. */
export function latestBackup(names: string[]): number | null {
  let best: number | null = null;
  for (const n of names) {
    const m = /(\d{4})(\d\d)(\d\d)T(\d\d)(\d\d)(\d\d)Z/.exec(n);
    if (!m) continue;
    const at = Date.UTC(+m[1], +m[2] - 1, +m[3], +m[4], +m[5], +m[6]);
    if (best === null || at > best) best = at;
  }
  return best;
}
