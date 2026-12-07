// Laufende und wartende ffmpeg-Prozesse (Job-Dispatcher, Kapitel 52) für die Ansichten Hosts und Instanzen.
// Reine Logik (DOM-frei, `deno test`). Die Einstellungen der Job-Verteilung liegen unter Administration → ffmpeg-Jobs.

export interface FfJob {
  id: string;
  spec: { caller: string; tool: string; label?: string; class?: string };
  state: string;
  host?: string;
  created: string;
  started?: string;
  progress?: string;
  paused?: boolean;
  wait?: string;
}

export interface FfHost {
  ID: string;
  Label: string;
  Local?: boolean;
}

/** Aufrufer mit eigener Beschriftung (übrige: Schlüssel selbst). */
export const KNOWN_CALLERS = ["script", "qc", "proxy", "convert", "newscut", "newscut-proxy", "preview", "manual"] as const;

/** Nur aktive Jobs: laufend zuerst, dann wartend; jeweils älteste zuerst (stabile Reihenfolge beim Abfragen). */
export function activeJobs(jobs: FfJob[]): FfJob[] {
  const rank = (s: string) => (s === "running" ? 0 : s === "queued" ? 1 : 2);
  return jobs
    .filter((j) => j.state === "running" || j.state === "queued")
    .sort((a, b) => rank(a.state) - rank(b.state) || a.created.localeCompare(b.created) || a.id.localeCompare(b.id));
}

/** Je Host die laufenden Jobs; Hosts ohne Jobs fehlen. Reihenfolge: Orchestrator-Rechner zuerst, dann nach Beschriftung. */
export function byHost(jobs: FfJob[], hosts: FfHost[]): { host: string; label: string; jobs: FfJob[] }[] {
  const label = (id: string) => hosts.find((h) => h.ID === id)?.Label || id;
  const m = new Map<string, FfJob[]>();
  for (const j of activeJobs(jobs)) {
    if (j.state !== "running" || !j.host) continue;
    m.set(j.host, [...(m.get(j.host) ?? []), j]);
  }
  return [...m.entries()]
    .map(([host, js]) => ({ host, label: label(host), jobs: js }))
    .sort((a, b) => (a.host === "local" ? -1 : b.host === "local" ? 1 : a.label.localeCompare(b.label)));
}

/** Laufzeit seit Start (oder Wartezeit seit Anlage) als „12 s“, „3:05 min“, „1:02 h“. */
export function since(j: FfJob, now: number): string {
  const from = new Date(j.started ?? j.created).getTime();
  const s = Math.max(0, Math.floor((now - from) / 1000));
  if (s < 60) return `${s} s`;
  if (s < 3600) return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")} min`;
  return `${Math.floor(s / 3600)}:${String(Math.floor((s % 3600) / 60)).padStart(2, "0")} h`;
}

/**
 * Fortschrittszeile von ffmpeg kurz gefasst: `out_time=00:01:02.5` bzw. `time=…` → „00:01:02“; `frame=613` (Zeilen von
 * `-progress`) → „613“ mit Präfix `frameLabel`; sonst leer.
 */
export function progressText(p: string | undefined, frameLabel = "Bild"): string {
  if (!p) return "";
  const m = /(?:out_time|time)=(\d+:\d\d:\d\d)/.exec(p);
  if (m) return m[1];
  const f = /^frame=\s*(\d+)\s*$/.exec(p.trim());
  return f ? `${frameLabel} ${f[1]}` : "";
}
