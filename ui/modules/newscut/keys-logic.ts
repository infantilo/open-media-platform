// Tastaturbefehle des Schnittplatzes (rein, ohne DOM): übliche Medientasten, Wirkung je nach Fokusbereich in view.ts.

export type FocusArea = "source" | "output" | "timeline";

export type KeyAction =
  | { kind: "playPause" | "play" | "stop" | "live" | "delete" | "deleteRipple" | "undo" | "redo" | "save" | "markIn" | "markOut" }
  | { kind: "step"; frames: number }
  | { kind: "second"; dir: -1 | 1 }
  | { kind: "cut"; dir: -1 | 1 }
  | { kind: "jump"; to: "start" | "end" };

export interface KeyLike {
  key: string;
  shiftKey?: boolean;
  ctrlKey?: boolean;
  metaKey?: boolean;
  altKey?: boolean;
}

export function keyAction(e: KeyLike): KeyAction | null {
  if (e.altKey) return null;
  const k = e.key.length === 1 ? e.key.toLowerCase() : e.key;
  if (e.ctrlKey || e.metaKey) {
    if (k === "z") return { kind: e.shiftKey ? "redo" : "undo" };
    if (k === "y") return { kind: "redo" };
    if (k === "s") return { kind: "save" };
    return null; // übrige Kürzel gehören dem Browser
  }
  switch (k) {
    case " ":
    case "MediaPlayPause":
      return { kind: "playPause" };
    case "k":
    case "MediaStop":
    case "Escape":
      return { kind: "stop" };
    case "l":
      return { kind: "play" };
    case "j":
      return { kind: "second", dir: -1 };
    case "Enter":
      return { kind: "live" };
    case "i":
      return { kind: "markIn" };
    case "o":
      return { kind: "markOut" };
    case "ArrowLeft":
      return { kind: "step", frames: e.shiftKey ? -10 : -1 };
    case "ArrowRight":
      return { kind: "step", frames: e.shiftKey ? 10 : 1 };
    case "ArrowUp":
      return { kind: "cut", dir: -1 };
    case "ArrowDown":
      return { kind: "cut", dir: 1 };
    case "Home":
      return { kind: "jump", to: "start" };
    case "End":
      return { kind: "jump", to: "end" };
    case "Delete":
    case "Backspace":
      return { kind: e.shiftKey ? "deleteRipple" : "delete" };
    default:
      return null;
  }
}

/** Nächste Schnittkante vor (dir −1) bzw. hinter (dir 1) der Position; ohne eine solche bleibt die Position. */
export function nextCut(edges: number[], position: number, dir: -1 | 1): number {
  const sorted = [...new Set([0, ...edges])].sort((a, b) => a - b);
  const hit = dir < 0 ? sorted.filter((e) => e < position).pop() : sorted.find((e) => e > position);
  return hit ?? position;
}

/** „L“ mehrfach: 1× → 2× → 4× → 1×. */
export const nextRate = (rate: number): number => (rate >= 4 ? 1 : rate * 2);
