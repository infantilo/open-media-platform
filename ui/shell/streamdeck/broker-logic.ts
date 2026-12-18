// Broker-Logik (Kap. 40.4): Kopfzeile (Home + Tabs + Blättern) und
// Komposition mit dem Inhalt des aktiven Tabs. Rein, ohne DOM/Gerät.

import type { AdapterLayout } from "./adapter.ts";
import type { DeckModel } from "./models.ts";
import type { DialDef, KeyDef } from "./render-logic.ts";

export interface TabInfo {
  id: string;
  label: string;
}

export type Press =
  | { kind: "none" }
  | { kind: "home" }
  | { kind: "tab"; id: string }
  | { kind: "nav"; id: string }
  | { kind: "alarm" }
  | { kind: "tabPage" }
  | { kind: "split" }
  | { kind: "content"; row: number; col: number; side?: Side }
  | { kind: "contentPage"; side?: Side };

/** Seite eines geteilten Decks: links = fixierter Tab, rechts = folgt dem aktiven Tab. */
export type Side = "left" | "right";

export interface Composed {
  keys: (KeyDef | null)[]; // flach, Zeile für Zeile
  presses: Press[];
  dials: (DialDef | null)[];
  tabPages: number;
  contentPages: number;
  /** Seitenzahl der fixierten (linken) Seite im Split. */
  leftPages: number;
}

/** Geteiltes Deck: nur große Modelle (XL, + XL); kleinere haben dafür keinen Platz. */
export function splitCapable(m: DeckModel): boolean {
  return m.cols >= 8;
}

/** Aufteilung des Inhaltsbereichs: links die kleinere (oder gleich große) Hälfte. */
export function splitGeometry(m: DeckModel): { leftCols: number; rightCols: number; leftDials: number; rightDials: number } {
  const leftCols = Math.floor(m.cols / 2);
  const leftDials = Math.floor(m.dials / 2);
  return { leftCols, rightCols: m.cols - leftCols, leftDials, rightDials: m.dials - leftDials };
}

export interface SplitSide {
  layout: AdapterLayout | null;
  page: number;
}
export interface SplitState {
  on: boolean;
  pinned: string | null;
  left: SplitSide;
  right: SplitSide;
}

/** Tabs pro Kopfzeilen-Seite: Home belegt Spalte 0; bei Überlauf eine Taste „weiter“. */
export function tabSlots(cols: number, tabCount: number, reserved = 0): number {
  const all = cols - 1 - reserved;
  return tabCount > all ? Math.max(1, all - 1) : all;
}

export function composeLayout(
  model: DeckModel,
  tabs: TabInfo[],
  active: string | null,
  tabPage: number,
  content: AdapterLayout | null,
  contentPage: number,
  split?: SplitState,
  /** Navigation der App-Reiter (Admin): belegt die Kopfzeile statt der Deck-Tabs; diese erscheinen dann auf Home. Kein Split. */
  nav?: { tabs: TabInfo[]; active: string | null; alarm?: { crit: number; warn: number } },
): Composed {
  const { cols, rows } = model;
  const keys: (KeyDef | null)[] = Array(cols * rows).fill(null);
  const presses: Press[] = Array(cols * rows).fill({ kind: "none" });

  keys[0] = { icon: "⌂", label: "Home", state: active === null ? "preset" : "off" };
  presses[0] = { kind: "home" };

  const cap = !nav && splitCapable(model);
  const reserved = cap || nav?.alarm ? 1 : 0; // letzte Kopfzeilen-Taste: Split bzw. (Navigation) dauernde Alarmanzeige
  // Mit Navigation steht in der Kopfzeile die Liste der App-Reiter, sonst die der Deck-Tabs.
  const head = nav ? nav.tabs : tabs;
  const headActive = nav ? nav.active : active;
  const slots = tabSlots(cols, head.length, reserved);
  const sp = cap && split?.on ? split : undefined;
  const tabPages = Math.max(1, Math.ceil(head.length / slots));
  const tp = Math.min(Math.max(0, tabPage), tabPages - 1);
  head.slice(tp * slots, tp * slots + slots).forEach((tab, i) => {
    keys[1 + i] = sp
      ? { label: tab.label, state: "off", side: tab.id === sp.pinned ? "left" : tab.id === active ? "right" : undefined }
      : { label: tab.label, state: tab.id === headActive ? "preset" : "off" };
    presses[1 + i] = { kind: nav ? "nav" : "tab", id: tab.id };
  });
  if (nav?.alarm) {
    const { crit, warn } = nav.alarm;
    keys[cols - 1] = { label: "ALARME", sub: crit ? `${crit} krit` : warn ? `${warn} warn` : "ok", state: crit ? "error" : warn ? "cue" : "onair" };
    presses[cols - 1] = { kind: "alarm" };
  }
  if (head.length > cols - 1 - reserved && cols >= 3) {
    keys[cols - 1 - reserved] = { icon: "⇄", label: `${tp + 1}/${tabPages}` };
    presses[cols - 1 - reserved] = { kind: "tabPage" };
  }
  if (cap) {
    keys[cols - 1] = { icon: "◫", label: "Split", state: sp ? "preset" : "off" };
    presses[cols - 1] = { kind: "split" };
  }

  const contentRows = rows - 1;
  let contentPages = 1;
  let dials: (DialDef | null)[] = [];
  let leftPages = 1;
  if (sp) {
    const g = splitGeometry(model);
    dials = Array(model.dials).fill(null);
    const place = (side: Side, side_: SplitSide | null, c0: number, w: number, d0: number, nd: number) => {
      for (let r = 0; r < contentRows; r++) for (let c = 0; c < w; c++) keys[(r + 1) * cols + c0 + c] = { side };
      for (let i = 0; i < nd; i++) dials[d0 + i] = { label: "", value: "", side };
      const lay = side_?.layout;
      if (!lay) return 1;
      for (let r = 0; r < contentRows; r++) {
        for (let c = 0; c < w; c++) {
          const k = lay.keys[r]?.[c];
          if (k) {
            keys[(r + 1) * cols + c0 + c] = { ...k, side };
            presses[(r + 1) * cols + c0 + c] = { kind: "content", row: r, col: c, side };
          }
        }
      }
      const pages = Math.max(1, lay.pages ?? 1);
      if (pages > 1) {
        const idx = (rows - 1) * cols + c0 + w - 1;
        keys[idx] = { icon: "⇄", label: `${Math.min(side_!.page, pages - 1) + 1}/${pages}`, side };
        presses[idx] = { kind: "contentPage", side };
      }
      for (let i = 0; i < nd; i++) {
        const d = lay.dials?.[i];
        if (d) dials[d0 + i] = { ...d, side };
      }
      return pages;
    };
    leftPages = place("left", split!.left, 0, g.leftCols, 0, g.leftDials);
    contentPages = place("right", split!.right, g.leftCols, g.rightCols, g.leftDials, g.rightDials);
    if (!split!.left.layout) keys[cols] = { label: "Tab lang halten", dim: true, side: "left" };
  } else if (active === null) {
    // Home: nur Tabs, die in der Kopfzeile (aktuelle Seite) keinen Platz haben — sonst doppelt.
    const shown = new Set(nav ? [] : tabs.slice(tp * slots, tp * slots + slots).map((x) => x.id));
    tabs.filter((x) => !shown.has(x.id)).slice(0, cols * contentRows).forEach((tab, i) => {
      const idx = cols + i;
      keys[idx] = { label: tab.label, state: "off" };
      presses[idx] = { kind: "tab", id: tab.id };
    });
  } else if (content) {
    for (let r = 0; r < contentRows; r++) {
      for (let c = 0; c < cols; c++) {
        const k = content.keys[r]?.[c];
        if (k) {
          keys[(r + 1) * cols + c] = k;
          presses[(r + 1) * cols + c] = { kind: "content", row: r, col: c };
        }
      }
    }
    contentPages = Math.max(1, content.pages ?? 1);
    if (contentPages > 1) {
      const last = cols * rows - 1;
      keys[last] = { icon: "⇄", label: `${Math.min(contentPage, contentPages - 1) + 1}/${contentPages}` };
      presses[last] = { kind: "contentPage" };
    }
    dials = content.dials ?? [];
  } else {
    // aktiver Tab ohne Inhalt (lädt noch)
    keys[cols] = { label: "…", dim: true };
  }
  return { keys, presses, dials, tabPages, contentPages, leftPages };
}

/** Fasst Dial-Drehungen zusammen: Summe je Dial, wird periodisch abgeholt. */
export class DialCoalescer {
  #sum = new Map<number, number>();
  add(i: number, delta: number) {
    this.#sum.set(i, (this.#sum.get(i) ?? 0) + delta);
  }
  take(): [number, number][] {
    const out = [...this.#sum].filter(([, d]) => d !== 0);
    this.#sum.clear();
    return out;
  }
}
