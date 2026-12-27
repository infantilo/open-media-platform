// Reine Funktionen der Aufräum-Oberfläche (ohne DOM, getestet in logic_test.ts).

export interface RuleSpec {
  hosts?: string[]; roots?: string[]; folder?: string; recursive: boolean; include?: string[]; exclude?: string[]; types?: string[];
  extensions?: string[]; minSizeMb?: number; maxSizeMb?: number; onDiskDays?: number; modifiedDays?: number; playMode: string; playDays?: number;
  assets: string; assetTypes?: string[]; assetStatuses?: string[]; keepNewest?: number; freeBelowPct?: number; freeBelowGb?: number;
  order: string; maxFiles?: number; maxGb?: number; permanent?: boolean;
}
export interface Rule { id?: string; name: string; enabled: boolean; schedule: string; at?: string; everyHours?: number; spec: RuleSpec; lastAutoRun?: string }

export const newRule = (): Rule => ({ name: "", enabled: false, schedule: "manual", spec: { recursive: true, playMode: "notSince", playDays: 90, onDiskDays: 30, assets: "copy", order: "oldest" } });

/** Kommagetrennte Eingabe → Liste ohne Leereinträge. */
export const splitList = (s: string): string[] => s.split(",").map((x) => x.trim()).filter(Boolean);

export function fmtBytes(n: number): string {
  if (!n) return "0 B";
  const u = ["B", "KB", "MB", "GB", "TB", "PB"];
  const i = Math.min(u.length - 1, Math.floor(Math.log(n) / Math.log(1024)));
  return `${(n / 1024 ** i).toFixed(i === 0 ? 0 : 1)} ${u[i]}`;
}

/** Vergleich ohne Rücksicht auf Reihenfolge der Schlüssel und auf leere Werte — für „ungespeicherte Änderungen“. */
export function sameRule(a: Rule, b: Rule): boolean {
  const norm = (v: unknown): unknown => {
    if (Array.isArray(v)) return v.map(norm);
    if (v && typeof v === "object") {
      return Object.fromEntries(Object.entries(v).filter(([k, x]) => k !== "lastAutoRun" && x !== undefined && x !== "" && x !== 0 && x !== false && !(Array.isArray(x) && x.length === 0))
        .sort(([x], [y]) => x.localeCompare(y)).map(([k, x]) => [k, norm(x)]));
    }
    return v;
  };
  return JSON.stringify(norm(a)) === JSON.stringify(norm(b));
}
