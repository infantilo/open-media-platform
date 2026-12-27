// Störungsfälle: reine Logik der Karte (ohne DOM).
export interface Incident {
  id: number;
  state: "open" | "recovering" | "handed-over" | "closed";
  openedAt: string;
  lastSeenAt: string;
  closedAt?: string;
  occurrences: number;
  affected: string[];
  root?: string;
  result: { severity: "ok" | "warn" | "error"; headline: string; cause: string; steps?: { text: string }[] };
  entries: { at: string; actor?: string; kind: string; data?: { text?: string; helped?: boolean; freeze?: string } }[];
  feedback?: { helped: number; total: number };
}

/** Geschlossene Fälle stehen nur noch einen Tag in der Liste. */
export function splitIncidents(list: Incident[], now: number): { current: Incident[]; closed: Incident[] } {
  return {
    current: list.filter((i) => i.state !== "closed"),
    closed: list.filter((i) => i.state === "closed" && now - Date.parse(i.lastSeenAt) < 24 * 3600_000),
  };
}
