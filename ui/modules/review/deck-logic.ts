// Stream-Deck-Belegung von Review & Conform: dieselben Handgriffe wie Tastatur und Knöpfe des Players —
// Abspielen, Bild/10-Bild-Schritte, In/Out, Segment übernehmen, Bereich probehören, Tonspuren schalten.
// Reine Logik (DOM-frei, `deno test`); die Ansicht führt die Aktionen aus.
import type { AdapterLayout, LayoutContext } from "../../shell/streamdeck/adapter.ts";
import type { DialDef, KeyDef } from "../../shell/streamdeck/render-logic.ts";

export type RvAct =
  | "play" | "stop" | "step-1" | "step+1" | "step-10" | "step+10" | "start" | "end"
  | "in" | "out" | "segment" | "range" | "clear"
  | "rev" | "fwd2"
  | `track${number}` | `solo${number}`;
export type RvDial = "jog" | "shuttle" | null;

export interface RvDeckState {
  /** Ein Auftrag ist geöffnet und der Player da. */
  open: boolean;
  playing: boolean;
  speed: number;
  frameTc: string;
  inTc: string;
  outTc: string;
  range: boolean;
  /** Segmente dürfen angelegt werden (Auftrag in Bearbeitung). */
  canEdit: boolean;
  /** Je Tonspur: an / solo. */
  tracks: { on: boolean; solo: boolean }[];
}

export interface RvLayout extends AdapterLayout {
  acts: (RvAct | null)[][];
  dialActs: RvDial[];
}

type T = (key: string, params?: Record<string, string | number>) => string;

export function deckKeys(s: RvDeckState, t: T): { act: RvAct; key: KeyDef }[] {
  const out: { act: RvAct; key: KeyDef }[] = [
    { act: "step-1", key: { label: "◀ 1" } },
    { act: "play", key: { label: s.playing ? "❚❚" : "▶", sub: s.frameTc, state: s.playing ? "onair" : "off" } },
    { act: "step+1", key: { label: "1 ▶" } },
    { act: "in", key: { label: "IN", sub: s.inTc || undefined, state: s.range ? "preset" : "off" } },
    { act: "out", key: { label: "OUT", sub: s.outTc || undefined, state: s.range ? "preset" : "off" } },
    { act: "segment", key: { label: "＋ " + t("rv.player.addsegment"), state: s.range ? "cue" : "off", dim: !s.range || !s.canEdit } },
    { act: "range", key: { label: "▶ " + t("rv.player.previewrange"), dim: !s.range } },
    { act: "stop", key: { label: "■", sub: "Cue" } },
    { act: "step-10", key: { label: "◀◀ 10" } },
    { act: "step+10", key: { label: "10 ▶▶" } },
    { act: "start", key: { label: "⏮" } },
    { act: "end", key: { label: "⏭" } },
    { act: "rev", key: { label: "◀◀", sub: "−2×", state: s.speed < 0 ? "onair" : "off" } },
    { act: "fwd2", key: { label: "▶▶", sub: "2×", state: s.speed === 2 ? "onair" : "off" } },
    { act: "clear", key: { label: "IN/OUT ✕", dim: !s.range && !s.inTc && !s.outTc } },
  ];
  s.tracks.forEach((tr, i) => {
    out.push({ act: `track${i}`, key: { label: `A${i + 1}`, sub: tr.solo ? "Solo" : tr.on ? "" : "off", state: tr.on || tr.solo ? "preset" : "off" } });
  });
  s.tracks.forEach((tr, i) => {
    out.push({ act: `solo${i}`, key: { label: `S${i + 1}`, sub: "Solo", state: tr.solo ? "onair" : "off" } });
  });
  return out;
}

export function layoutReview(s: RvDeckState, ctx: LayoutContext, t: T): RvLayout {
  const rows = Math.max(0, ctx.rows), cols = Math.max(0, ctx.cols);
  const keys: (KeyDef | null)[][] = Array.from({ length: rows }, () => Array(cols).fill(null));
  const acts: (RvAct | null)[][] = Array.from({ length: rows }, () => Array(cols).fill(null));
  const dials: (DialDef | null)[] = [];
  const dialActs: RvDial[] = [];
  if (rows * cols === 0) return { keys, acts, dials, dialActs };
  if (!s.open) {
    keys[0][0] = { label: t("rv.deck.openJob"), dim: true };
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
  const all2: [DialDef, RvDial][] = [
    [{ label: t("rv.deck.jog"), value: s.frameTc || "–" }, "jog"],
    [{ label: t("rv.deck.shuttle"), value: s.speed === 0 ? "0×" : `${s.speed}×` }, "shuttle"],
    [{ label: "IN – OUT", value: s.range ? `${s.inTc} – ${s.outTc}` : "–", dim: !s.range }, null],
  ];
  for (const [d, a] of all2.slice(0, Math.max(0, ctx.dials))) {
    dials.push(d);
    dialActs.push(a);
  }
  return { keys, acts, dials, dialActs, pages };
}

/** Nächste Shuttle-Stufe: ganzzahlige Schritte −4…4 (0 = Halt). */
export function shuttleStep(speed: number, delta: number): number {
  const steps = [-4, -2, -1, 0, 1, 2, 4];
  const i = steps.indexOf(speed);
  const at = i < 0 ? steps.indexOf(0) : i;
  return steps[Math.max(0, Math.min(steps.length - 1, at + (delta > 0 ? 1 : -1)))];
}
