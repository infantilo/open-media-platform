// Reine Logik der As-Run-Timeline (element.ts): Balken aus Fernseh- und Radio-As-Run, Spuren, Zeitachse.

export type Tone = "ok" | "warn" | "bad" | "neutral";

export interface Bar {
  /** Spur (Zeilengruppe): events | children | warnings | triggers | operator. */
  track: string;
  label: string;
  /** Unix-ms. Ohne `end` ist es ein Zeitpunkt. */
  start: number;
  end?: number;
  plannedStart?: number;
  plannedEnd?: number;
  tone: Tone;
  /** Parallelansicht: Channel des Balkens und seine Reihenfolge. */
  group?: string;
  groupIndex?: number;
  /** Zusatzzeilen für die Auswahl. */
  detail: string[];
}

export const TRACKS = ["events", "children", "warnings", "triggers", "operator"] as const;

/** Zeile des Fernseh-As-Run (Auszug). */
export interface TvRow {
  kind: string;
  recordedAt: string;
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
  operator?: string;
  action?: string;
}

const time = (iso?: string): number | undefined => {
  const t = iso ? Date.parse(iso) : NaN;
  return Number.isFinite(t) ? t : undefined;
};

export function tvTone(r: TvRow): Tone {
  if (r.kind === "warning") return "warn";
  if (r.status === "COMPLETED") return "ok";
  if (r.status === "FAILED") return "bad";
  if (r.status === "STOPPED" || r.status === "INTERRUPTED" || r.status === "SKIPPED") return "warn";
  return "neutral";
}

export function tvBars(rows: readonly TvRow[], now: number): Bar[] {
  const track: Record<string, string> = { primary: "events", child: "children", warning: "warnings", trigger: "triggers", operator: "operator" };
  const starts = rows.filter((r) => r.kind === "primary").map((r) => time(r.actualStart)).filter((t): t is number => t !== undefined).sort((a, b) => a - b);
  return rows.map((r) => {
    const planned = time(r.plannedStart);
    const start = time(r.actualStart) ?? planned ?? time(r.recordedAt) ?? 0;
    const length = r.plannedDurationMs && r.plannedDurationMs > 0 ? r.plannedDurationMs : undefined;
    const timed = r.kind === "primary" || r.kind === "child";
    // Laufende Ereignisse wachsen bis jetzt, sonst gilt das protokollierte Ende bzw. die Plandauer.
    // Ein liegen gebliebenes „läuft“ (ohne Ende) endet spätestens, wo die nächste Sendung begann.
    const running = r.kind === "primary" ? Math.min(Math.max(now, start), starts.find((t) => t > start) ?? Infinity) : now - start < 12 * 3_600_000 ? Math.max(now, start) : undefined; // alter Einschub ohne Ende: Ende unbekannt
    const end = !timed ? undefined : time(r.actualEnd) ?? (r.status === "RUNNING" || r.status === "ACTIVE" ? running : length ? start + length : undefined);
    const label = r.kind === "operator" ? `${r.operator ?? "?"}: ${r.action ?? ""}` : r.label || r.childId || r.reason || r.kind;
    return {
      track: track[r.kind] ?? "triggers",
      label,
      start,
      end,
      plannedStart: timed ? planned : undefined,
      plannedEnd: timed && planned !== undefined && length ? planned + length : undefined,
      tone: tvTone(r),
      detail: [[r.status, r.reason].filter(Boolean).join(" — "), [r.source, r.asset].filter(Boolean).join(" · ")].filter(Boolean),
    };
  });
}

/** Ereignis des Radio-As-Run (Node `omp-radio-automation`). */
export interface RadioEvent {
  event: string;
  atUnixMs?: number;
  endUnixMs?: number;
  durationMs?: number;
  leadMs?: number;
  id?: string;
  title?: string;
  label?: string;
  text?: string;
  by?: string;
  index?: number;
  residualMs?: number;
}

/** Balken aus dem Radio-As-Run (Protokollreihenfolge). Geschickte, dann durch Stopp oder Neuplanung überholte Titel zählen nicht. */
export function radioBars(events: readonly RadioEvent[]): Bar[] {
  const out: Bar[] = [];
  const songs: { bar: Bar; id: string }[] = [];
  const cut = (bar: Bar, at: number) => {
    if (bar.end !== undefined && bar.end > at) bar.end = Math.max(bar.start, at);
  };
  const dropped = new Set<Bar>();
  let openBreak: Bar | undefined;
  for (const e of events) {
    const at = e.atUnixMs;
    if (!at) continue;
    const add = (track: string, label: string, tone: Tone, end?: number, detail: string[] = []) => {
      const bar: Bar = { track, label, start: at, end, tone, detail };
      out.push(bar);
      return bar;
    };
    switch (e.event) {
      case "scheduled": {
        const sent = at - (e.leadMs ?? 0);
        for (const s of songs) {
          if (s.id !== e.id) continue;
          // Noch nicht begonnen, als neu geplant wurde: nie gelaufen; sonst endet er am neuen Einsatz.
          if (s.bar.start >= sent) dropped.add(s.bar);
          else cut(s.bar, at);
        }
        const bar = add("events", e.title || e.id || `#${(e.index ?? 0) + 1}`, "ok", e.durationMs ? at + e.durationMs : undefined, e.id && e.title ? [e.id] : []);
        songs.push({ bar, id: e.id ?? "" });
        break;
      }
      case "stop":
        for (const s of songs) {
          if (s.bar.start >= at) dropped.add(s.bar);
          else cut(s.bar, at);
        }
        // Eine laufende Meldung endet mit dem Stopp (ein eigenes Ende wird dann nicht mehr protokolliert).
        if (openBreak) openBreak.end = Math.min(openBreak.end ?? at, at);
        openBreak = undefined;
        add("operator", "Stop", "warn");
        break;
      case "break":
        openBreak = add("children", e.label ?? "", "neutral", e.endUnixMs);
        break;
      case "break-end": {
        const open = [...out].reverse().find((b) => b.track === "children" && b.label === e.label);
        if (open) open.end = at;
        if (open === openBreak) openBreak = undefined;
        break;
      }
      case "cart":
        add("children", e.label || `#${(e.index ?? 0) + 1}`, "neutral");
        break;
      case "skipped":
      case "break-skipped":
      case "resent":
        add("warnings", e.text ?? e.event, e.event === "resent" ? "warn" : "bad");
        break;
      case "backtiming-result":
        add("triggers", `Backtiming ${e.residualMs ?? 0} ms`, "neutral");
        break;
      default:
        add("triggers", e.text ?? e.event, "neutral");
    }
  }
  return out.filter((b) => !dropped.has(b));
}

/** Ortszeit-Mitternacht des Tages, in dem `ms` liegt. */
export function dayOf(ms: number): number {
  const d = new Date(ms);
  d.setHours(0, 0, 0, 0);
  return d.getTime();
}

/** Ende des Tages (auch bei Zeitumstellung). */
export function dayEnd(day: number): number {
  return dayOf(day + 36 * 3_600_000);
}

/** Tage mit Einträgen, älteste zuerst. */
export function days(bars: readonly Bar[]): number[] {
  return [...new Set(bars.map((b) => dayOf(b.start)))].sort((a, b) => a - b);
}

/** Balken eines Tages; über Mitternacht reichende werden an den Tagesgrenzen beschnitten. */
export function onDay(bars: readonly Bar[], day: number): Bar[] {
  const end = dayEnd(day);
  return bars.filter((b) => b.start < end && (b.end ?? b.start) >= day).map((b) => ({ ...b, start: Math.max(b.start, day), end: b.end === undefined ? undefined : Math.min(b.end, end) }));
}

/** Verteilt zeitlich überlappende Balken auf höchstens `max` Spuren; Rückgabe: Spur je Balken (Reihenfolge wie die Eingabe) und Spurzahl. */
export function lanes(bars: readonly Bar[], max = 4): { lane: number[]; count: number } {
  const lane = new Array<number>(bars.length).fill(0);
  const free: number[] = [];
  const order = bars.map((_, i) => i).sort((a, b) => bars[a].start - bars[b].start);
  for (const i of order) {
    const b = bars[i];
    let n = free.findIndex((t) => t <= b.start);
    // Alles belegt: in die Spur, die am frühesten frei wird.
    if (n < 0) n = free.length < max ? free.length : free.indexOf(Math.min(...free));
    free[n] = b.end ?? b.start;
    lane[i] = n;
  }
  return { lane, count: Math.max(1, free.length) };
}

const STEPS = [1, 2, 5, 10, 15, 30, 60, 120, 300, 600, 900, 1800, 3600, 7200, 14400, 21600, 43200, 86400, 172800, 604800, 1209600, 2592000, 7776000, 31536000].map((s) => s * 1000);

/** Zeitmarken mit mindestens `minPx` Abstand, auf runde Uhrzeiten (`offsetMs` = Zeitzone) ausgerichtet. */
export function ticks(from: number, to: number, pxPerMs: number, offsetMs: number, minPx = 90): number[] {
  const step = STEPS.find((s) => s * pxPerMs >= minPx) ?? STEPS[STEPS.length - 1];
  const out: number[] = [];
  for (let t = Math.ceil((from + offsetMs) / step) * step - offsetMs; t <= to && out.length < 2000; t += step) out.push(t);
  return out;
}
