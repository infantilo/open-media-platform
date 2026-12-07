// Stream-Deck-Belegung des News Cut (Kapitel 116, Muster Kap. 40): dieselben Handgriffe wie Tastatur und Knöpfe —
// Quelle laufen lassen und Bild für Bild suchen, In/Out setzen, in die Zeitleiste einfügen oder überschreiben,
// speichern und ausgeben. Reine Logik (DOM-frei, `deno test`); die Ansicht führt die Aktionen aus.
import type { AdapterLayout, LayoutContext } from "../../shell/streamdeck/adapter.ts";
import type { DialDef, KeyDef } from "../../shell/streamdeck/render-logic.ts";

export type NcAct =
  | "step-1"
  | "play"
  | "step+1"
  | "in"
  | "out"
  | "insert"
  | "over"
  | "broll"
  | "atmo"
  | "step-10"
  | "step+10"
  | "end"
  | "save"
  | "preview"
  | "mxf"
  | "mp4"
  | "live";

export type NcDial = "jog" | "cursor" | null;

export interface NcJob {
  state: "queued" | "running" | "done" | "failed";
  progress?: number;
}

export interface NcDeckState {
  /** Ein Projekt ist im Editor geöffnet. */
  open: boolean;
  /** Eine Quelle ist gewählt (Quellplayer hat Material). */
  source: boolean;
  playing: boolean;
  /** Timecodes für die Beschriftung (leer = keine Quelle). */
  frameTc: string;
  inTc: string;
  outTc: string;
  cursorTc: string;
  /** Gültiger Bereich In < Out. */
  range: boolean;
  dirty: boolean;
  /** Zeitleiste läuft live (ohne Rendern). */
  live?: boolean;
  /** Jüngster Auftrag je Ausgabeart. */
  jobs: Partial<Record<"preview" | "mxf" | "mp4", NcJob>>;
}

export interface NcLayout extends AdapterLayout {
  acts: (NcAct | null)[][];
  dialActs: NcDial[];
}

type T = (key: string, params?: Record<string, string | number>) => string;

function jobKey(label: string, j: NcJob | undefined, dirty: boolean, t: T): KeyDef {
  if (j?.state === "running") return { label, sub: `${j.progress ?? 0} %`, state: "cue" };
  if (j?.state === "queued") return { label, sub: t("nc.queued"), state: "cue" };
  if (j?.state === "failed") return { label, sub: t("nc.failed"), state: "error", dim: dirty };
  return { label, dim: dirty };
}

/** Alle Tasten in Wichtigkeits-Reihenfolge (fließen zeilenweise ins Raster, Rest auf Folgeseiten). */
export function deckKeys(s: NcDeckState, t: T): { act: NcAct; key: KeyDef }[] {
  const src = !s.source;
  return [
    { act: "step-1", key: { label: "◀ 1", dim: src } },
    { act: "play", key: { label: s.playing ? "❚❚" : "▶", sub: s.frameTc || undefined, state: s.playing ? "onair" : "off", dim: src } },
    { act: "step+1", key: { label: "1 ▶", dim: src } },
    { act: "in", key: { label: "IN", sub: s.inTc || undefined, state: s.range ? "preset" : "off", dim: src } },
    { act: "out", key: { label: "OUT", sub: s.outTc || undefined, state: s.range ? "preset" : "off", dim: src } },
    { act: "insert", key: { label: t("nc.deck.insert"), sub: s.cursorTc, state: s.range ? "cue" : "off", dim: !s.range } },
    { act: "over", key: { label: t("nc.deck.over"), sub: s.cursorTc, dim: !s.range } },
    { act: "broll", key: { label: "B-ROLL", dim: !s.range } },
    { act: "atmo", key: { label: t("nc.deck.atmo"), dim: !s.range } },
    { act: "step-10", key: { label: "◀◀ 10", dim: src } },
    { act: "step+10", key: { label: "10 ▶▶", dim: src } },
    { act: "end", key: { label: t("nc.deck.end"), sub: s.cursorTc } },
    { act: "save", key: { label: t("nc.deck.save"), sub: s.dirty ? t("nc.dirty") : t("nc.saved"), state: s.dirty ? "error" : "off", dim: !s.dirty } },
    // Ausgeben nur mit gespeichertem Stand (wie die Knöpfe): gedimmt, solange ungespeichert
    { act: "preview", key: jobKey(t("nc.deck.preview"), s.jobs.preview, s.dirty, t) },
    { act: "mxf", key: jobKey("MXF", s.jobs.mxf, s.dirty, t) },
    { act: "mp4", key: jobKey("MP4", s.jobs.mp4, s.dirty, t) },
    { act: "live", key: { label: s.live ? "■" : "▶", sub: t("nc.deck.timeline"), state: s.live ? "onair" : "off" } },
  ];
}

/** Raster für das Gerät: Tasten zeilenweise; reicht der Platz nicht, Seiten (letzte Zelle: „Seite weiter“ des Brokers). */
export function layoutNewsCut(s: NcDeckState, ctx: LayoutContext, t: T): NcLayout {
  const rows = Math.max(0, ctx.rows), cols = Math.max(0, ctx.cols);
  const keys: (KeyDef | null)[][] = Array.from({ length: rows }, () => Array(cols).fill(null));
  const acts: (NcAct | null)[][] = Array.from({ length: rows }, () => Array(cols).fill(null));
  const dials: (DialDef | null)[] = [];
  const dialActs: NcDial[] = [];
  if (rows * cols === 0) return { keys, acts, dials, dialActs };
  if (!s.open) {
    keys[0][0] = { label: t("nc.deck.openProject"), dim: true };
    return { keys, acts, dials, dialActs };
  }
  const all = deckKeys(s, t);
  const cells = rows * cols;
  const perPage = all.length > cells ? Math.max(1, cells - 1) : cells;
  const pages = Math.max(1, Math.ceil(all.length / perPage));
  const page = Math.min(Math.max(0, ctx.page), pages - 1);
  all.slice(page * perPage, (page + 1) * perPage).forEach((k, i) => {
    keys[Math.floor(i / cols)][i % cols] = k.key;
    acts[Math.floor(i / cols)][i % cols] = k.act;
  });
  // Drehregler (Stream Deck +): Quelle bildweise suchen (Druck = Abspielen/Halt), Einfügemarke der Zeitleiste
  const all2: [DialDef, NcDial][] = [
    [{ label: t("nc.deck.jog"), value: s.frameTc || "–", dim: !s.source }, "jog"],
    [{ label: t("nc.deck.cursor"), value: s.cursorTc }, "cursor"],
    [{ label: "IN – OUT", value: s.range ? `${s.inTc} – ${s.outTc}` : "–", dim: !s.range }, null],
  ];
  for (const [d, a] of all2.slice(0, Math.max(0, ctx.dials))) {
    dials.push(d);
    dialActs.push(a);
  }
  return { keys, acts, dials, dialActs, pages };
}
