// Reine Logik der Multiview-Wand (106.13f): welche Events groß mit Bild gezeigt werden und wie die Klickflächen liegen.

export interface WallAlarm { id: string; lineId: string; lineName: string; kind: string; severity: string; text: string; since: string; ackedBy?: string }
export interface Diagnosis {
  rule: string; severity: string; headline: string; cause: string; confidence: "confirmed" | "probable" | "unknown";
  evidence: string[]; steps: string[]; also?: string[]; since?: string;
}
export interface WallLine { id: string; name: string; level: string; umd: string; alarms: string[]; alarmItems?: WallAlarm[]; x: number; y: number; w: number; h: number; diagnosis?: Diagnosis; return?: ReturnStatus; record?: { wanted?: boolean; running?: boolean; since?: string; error?: string } }
export interface ReturnStatus { key: string; name: string; reason: string; onAirCount: number; since: string; warn?: string; video?: boolean }
export interface WallEvent {
  intercom?: string[];
  id: string; name: string; state: string; plannedStart?: string; level: string; previewNodeId?: string;
  canvasW: number; canvasH: number; lines: WallLine[]; alarmCount: number; detection?: "armed" | "waiting";
  hasPip?: boolean; pipLine?: string; pipLock?: string; notices?: WallAlarm[];
  access?: { role?: string; view: boolean; test: boolean; live: boolean; edit: boolean };
}

/** Hinweise, die noch nicht angezeigt wurden (nach Alarmkennung). */
export function newNotices(events: WallEvent[], seen: Set<string>): { event: WallEvent; alarm: WallAlarm }[] {
  const out: { event: WallEvent; alarm: WallAlarm }[] = [];
  for (const e of events) for (const a of e.notices ?? []) if (!seen.has(a.id)) out.push({ event: e, alarm: a });
  return out;
}

/** Höchstens so viele Bilder gleichzeitig (jedes Bild hält einen Multiviewer am Laufen, ~2 Kerne). */
export const MAX_PICTURES = 3;

export const isLive = (e: WallEvent) => e.state === "testing" || e.state === "live";
const urgent = (e: WallEvent) => e.level === "bad" || e.level === "warn";

/** Von Hand ausgeblendetes Bild: Stand beim Ausblenden, damit eine Verschlechterung es wieder holt. */
export interface Hidden { level: string; alarms: string[] }
export const hiddenState = (e: WallEvent): Hidden => ({ level: e.level, alarms: e.lines.flatMap((l) => (l.alarmItems ?? []).map((a) => a.id)) });

/** Ausblendungen aufheben, sobald ein neuer Alarm dazukommt, die Stufe auf „Fehler“ steigt oder das Event wieder ruhig ist. */
export function pruneHidden(events: WallEvent[], hidden: Map<string, Hidden>): void {
  for (const e of events) {
    const was = hidden.get(e.id);
    if (!was) continue;
    const now = hiddenState(e);
    if (!isLive(e) || (urgent({ ...e, level: was.level }) && !urgent(e)) || (e.level === "bad" && was.level !== "bad") || now.alarms.some((a) => !was.alarms.includes(a))) hidden.delete(e.id);
    else was.level = e.level;
  }
}

/** Events mit Fehler oder Warnung kommen automatisch groß ins Bild, dazu die angehefteten; ausgeblendete nicht; höchstens `MAX_PICTURES`. */
export function pictureIds(events: WallEvent[], pinned: Set<string>, hidden: Map<string, Hidden> = new Map()): string[] {
  const out: string[] = [];
  const can = (e: WallEvent) => isLive(e) && !hidden.has(e.id);
  for (const e of events) if (can(e) && urgent(e)) out.push(e.id);
  for (const e of events) if (can(e) && pinned.has(e.id) && !out.includes(e.id)) out.push(e.id);
  return out.slice(0, MAX_PICTURES);
}

/** Klickfläche einer Leitung in Prozent des Multiviewer-Bildes. */
export function hotspot(l: WallLine, w: number, h: number): { left: number; top: number; width: number; height: number } | null {
  if (!w || !h || !l.w || !l.h) return null;
  return { left: (l.x / w) * 100, top: (l.y / h) * 100, width: (l.w / w) * 100, height: (l.h / h) * 100 };
}

export const LEVEL_COLOR: Record<string, string> = { bad: "var(--omp-error)", warn: "var(--omp-cue)", ok: "var(--omp-preset)", "": "var(--omp-text-disabled)" };

/** Signatur der Wand: ändert sich nur, wenn sich Sichtbares ändert (kein Neuaufbau bei jedem Abruf). */
export function wallSignature(events: WallEvent[]): string {
  return events.map((e) => `${e.id}:${e.level}:${e.state}`).join("|");
}

/** Befunde eines Events: Fehler vor Warnungen, ältere zuerst (die längste Störung ist die dringendste). */
export function diagnoses(e: WallEvent): { line: WallLine; d: Diagnosis }[] {
  const rank = (d: Diagnosis) => (d.severity === "error" ? 0 : 1);
  return e.lines
    .flatMap((line) => (line.diagnosis ? [{ line, d: line.diagnosis }] : []))
    .sort((a, b) => rank(a.d) - rank(b.d) || (a.d.since ?? "9").localeCompare(b.d.since ?? "9"));
}

/** Maße der Bühne (px); `SIDE_RATIO`/`INFO_*` entsprechen den Regeln im Stylesheet (mcr-dom.ts). */
export const STAGE_GAP = 12;
export const SIDE_RATIO = 1.6;
const CHROME = 58; // Kopfzeile und Ränder einer Kachel
const INFO_SIDE = 340;
const INFO_BELOW = (h: number) => Math.max(110, Math.min(260, h * 0.3));

/** Drei Bilder auf einer breiten Bühne: das erste (dringendste) bekommt die volle Breite, die zwei anderen darunter. */
export function leadLayout(n: number, w: number, h: number): boolean {
  return n === 3 && w >= 1100 && w / h > 1.2;
}

/** Spaltenzahl der Bühne, bei der die Bilder am größten werden. Rein. */
export function stageColumns(n: number, w: number, h: number, ar = 16 / 9): number {
  let best = 1, width = -1;
  for (let cols = 1; cols <= n; cols++) {
    const rows = Math.ceil(n / cols);
    const tw = (w - STAGE_GAP * (cols - 1)) / cols;
    const th = (h - STAGE_GAP * (rows - 1)) / rows;
    const side = tw / th >= SIDE_RATIO;
    const pic = Math.min(side ? tw - INFO_SIDE : tw - 24, (th - CHROME - (side ? 0 : INFO_BELOW(th))) * ar);
    if (pic > width) [best, width] = [cols, pic];
  }
  return best;
}

/** Prüfungen mit eigenem Namen; unbekannte Arten bleiben, wie sie sind. */
export const CHECK_KINDS = ["black", "freeze", "silence", "clipping", "loudness", "phase", "monoDropout", "signalLoss", "formatMismatch", "gamut", "dataLoss"];

/** „signal-black“ oder „black“ → lesbarer Name über `t("mcr.check.<art>")`. */
export function checkLabel(kind: string, t: (key: string) => string): string {
  const k = kind.replace(/^signal-/, "");
  return CHECK_KINDS.includes(k) || k === "senderDown" || k === "senderLoss" ? t(`mcr.check.${k}`) : k;
}

/** Offene Alarme aller Events: noch nicht quittierte („neu“) und insgesamt. */
export function alarmCounts(events: WallEvent[]): { fresh: number; open: number } {
  let fresh = 0, open = 0;
  for (const e of events) {
    for (const l of e.lines) {
      for (const a of l.alarmItems ?? []) {
        open++;
        if (!a.ackedBy) fresh++;
      }
    }
  }
  return { fresh, open };
}

/** Noch nicht quittierte Alarme, die seit dem letzten Abruf dazugekommen sind (für den Signalton). */
export function newAlarms(events: WallEvent[], seen: Set<string>): WallAlarm[] {
  return events.flatMap((e) => e.lines.flatMap((l) => l.alarmItems ?? [])).filter((a) => !a.ackedBy && !seen.has(a.id));
}

/** Offene Alarme eines Events in Anzeigefolge: neue zuerst, darin Fehler vor Warnung, ältester zuerst. */
export function openAlarms(e: WallEvent): WallAlarm[] {
  const sev = (a: WallAlarm) => (a.severity === "warning" || a.severity === "info" ? 1 : 0);
  return e.lines
    .flatMap((l) => l.alarmItems ?? [])
    .sort((a, b) => Number(!!a.ackedBy) - Number(!!b.ackedBy) || sev(a) - sev(b) || a.since.localeCompare(b.since));
}

/** Zustand der Alarme einer Leitung: `new` = mindestens einer nicht quittiert, `acked` = alle quittiert, leer = keiner offen. */
export function lineAck(l: WallLine): "" | "new" | "acked" {
  const items = l.alarmItems ?? [];
  if (!items.length) return "";
  return items.some((a) => !a.ackedBy) ? "new" : "acked";
}
