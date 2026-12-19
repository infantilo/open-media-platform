// Grafikspur des News Cut (Platz „graphics“, Entwurf docs/contracts/CONTRACT-GRAPHICS.md): reine Logik, DOM-frei.
// Eine Grafik = Vorlage + Feldwerte + Beginn/Länge in Projekt-Bildern; mehrstufige Vorlagen haben „Fortsetzen“-Marken (Bilder ab Beginn).

export interface Gfx {
  id: string;
  ref: string;
  version?: string;
  label?: string;
  at: number;
  len: number;
  data?: Record<string, unknown>;
  steps?: number[];
  /** Aus-Marke: Beginn der Ausblendung (Bilder ab Beginn); fehlt = automatisch (Ausblendung endet am letzten Bild). */
  out?: number;
}

export const gfxEnd = (g: Gfx): number => g.at + g.len;

/**
 * „Abbrechen“ im Grafikfenster: nur die Grafik des Fensters auf den Stand beim Öffnen zurück (null = eben neu angelegt, also
 * entfernen). Alle anderen Grafiken bleiben, wie sie jetzt sind; wurde die Grafik inzwischen entfernt, bleibt sie entfernt.
 */
export function restoreGfx(gs: Gfx[], id: string, before: Gfx | null): Gfx[] {
  return gs.flatMap((g) => g.id !== id ? [g] : before ? [before] : []);
}

/**
 * Zeile je Grafik auf der Grafikspur: überlagerte Grafiken liegen untereinander (erste freie Zeile nach Beginn), damit keine
 * die andere verdeckt. Platzhalter ohne Vorlage zählen mit.
 */
export function gfxRows(gs: Gfx[]): Map<string, number> {
  const ends: number[] = [];
  const out = new Map<string, number>();
  for (const g of [...gs].sort((a, b) => a.at - b.at)) {
    let r = ends.findIndex((e) => e <= g.at);
    if (r < 0) r = ends.length;
    ends[r] = gfxEnd(g);
    out.set(g.id, r);
  }
  return out;
}

/** Grafiken, die im Bild `frame` sichtbar sind (untere zuerst: spätere Einträge liegen oben). */
export function gfxAt(gs: Gfx[], frame: number): Gfx[] {
  return gs.filter((g) => frame >= g.at && frame < gfxEnd(g));
}

export interface Action {
  timestamp: number;
  action: { type: "playAction" | "stopAction"; params: Record<string, unknown> };
}

/**
 * Zeitplan nach OGraf (`setActionsSchedule`): Einblenden bei 0, je Marke einen Schritt weiter, Ausblenden so, dass die
 * Ausblendung am letzten Bild endet (`outMs` = Dauer der Ausblendung der Vorlage).
 */
export function scheduleFor(g: Gfx, fps: number, outMs: number): Action[] {
  const ms = (f: number) => Math.round((f * 1000) / fps);
  const total = ms(g.len);
  const out: Action[] = [{ timestamp: 0, action: { type: "playAction", params: {} } }];
  for (const s of g.steps ?? []) if (s > 0 && s < g.len) out.push({ timestamp: ms(s), action: { type: "playAction", params: {} } });
  const stop = g.out && g.out > 0 && g.out < g.len ? ms(g.out) : total - Math.max(0, outMs);
  out.push({ timestamp: Math.max(ms(g.steps?.length ? g.steps[g.steps.length - 1] : 0), stop), action: { type: "stopAction", params: {} } });
  return out;
}

/** Dauer in Bildern als „mm:ss“ (bzw. „h:mm:ss“), angefangene Sekunden abgeschnitten, dazu die Restbilder: „00:05“, „00:04+12“. */
export function fmtDur(frames: number, fps: number): string {
  const f = Math.max(0, Math.round(frames));
  const whole = Math.max(1, Math.round(fps));
  const s = Math.floor(f / whole), rest = f % whole;
  const two = (n: number) => String(n).padStart(2, "0");
  const base = s >= 3600 ? `${Math.floor(s / 3600)}:${two(Math.floor(s / 60) % 60)}:${two(s % 60)}` : `${two(Math.floor(s / 60))}:${two(s % 60)}`;
  return rest ? `${base}+${rest}` : base;
}

/** Setzt eine „Fortsetzen“-Marke bei `frame` (ersetzt eine vorhandene in der Nähe nicht, doppelte entfallen); Aus-Marke davor entfällt. */
export function addStep(g: Gfx, frame: number): Partial<Gfx> {
  const f = Math.round(frame);
  if (f <= 0 || f >= g.len) return {};
  const steps = [...new Set([...(g.steps ?? []), f])].sort((a, b) => a - b);
  return { steps, out: g.out && g.out > steps[steps.length - 1] ? g.out : undefined };
}

/** Zeit der Vorlage (ms) im Projektbild `frame`. */
export const timeMs = (g: Gfx, frame: number, fps: number): number => Math.max(0, Math.round(((frame - g.at) * 1000) / fps));

/** Längste Ausblende-Dauer (ms) einer Designer-Szene (Verzögerung + Dauer je Element). */
export function sceneOutMs(scene: { elements?: { anim?: { out?: { ms?: number; delay?: number } } }[] } | null | undefined): number {
  let m = 0;
  for (const e of scene?.elements ?? []) {
    const o = e.anim?.out;
    if (o) m = Math.max(m, (o.delay ?? 0) + (o.ms ?? 400));
  }
  return m;
}

/** „Fortsetzen“-Marken aus Texteingabe („40, 80“): aufsteigend, innerhalb der Länge, ganzzahlig. */
export function parseSteps(text: string, len: number): number[] {
  const out: number[] = [];
  for (const part of text.split(/[,;\s]+/)) {
    const n = Math.round(Number(part));
    if (part !== "" && Number.isFinite(n) && n > 0 && n < len && (out.length === 0 || n > out[out.length - 1])) out.push(n);
  }
  return out;
}

/** Ändert die Grafik `id`; Länge mindestens 1, Beginn mindestens 0, Marken außerhalb der Länge entfallen. */
export function changeGfx(gs: Gfx[], id: string, patch: Partial<Gfx>): Gfx[] {
  return gs.map((g) => {
    if (g.id !== id) return g;
    const n = { ...g, ...patch };
    n.at = Math.max(0, Math.round(n.at));
    n.len = Math.max(1, Math.round(n.len));
    n.steps = (n.steps ?? []).filter((s) => s > 0 && s < n.len);
    if (!n.steps.length) delete n.steps;
    // Aus-Marke nur hinter den Marken und innerhalb der Länge (wie der Server prüft)
    const last = n.steps?.length ? n.steps[n.steps.length - 1] : 0;
    if (n.out !== undefined) n.out = Math.round(n.out);
    if (!n.out || n.out <= last || n.out >= n.len) delete n.out;
    return n;
  });
}
