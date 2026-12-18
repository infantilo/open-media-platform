// Broker (Kap. 40.4): hält das Gerät, verwaltet Tabs der geöffneten Node-UIs,
// komponiert Kopfzeile + Inhalt des aktiven Tabs und verteilt Eingaben nur
// an den aktiven Adapter. Zustand kommt aus dem Adapter (= aus dem
// Bildschirm-UI): ein Zustand, zwei Renderer.

import { RELAYOUT_EVENT, type StreamDeckAdapter } from "./adapter.ts";
import { adapterFor } from "./adapters/index.ts";
import { AutoRasterAdapter, proxyIO } from "./autoraster.ts";
import { composeLayout, type Composed, DialCoalescer, splitCapable, splitGeometry, type TabInfo } from "./broker-logic.ts";
import { canvasRasterizer } from "./draw.ts";
import type { DeckEvent } from "./protocol.ts";
import { DeckRenderer, type Rasterizer } from "./render-logic.ts";
import type { DeckDevice } from "./transport.ts";

interface Tab {
  info: TabInfo;
  el: HTMLElement;
  nodeId: string;
  adapter: StreamDeckAdapter | null;
  page: number;
  onRelayout: () => void;
}

/** Navigation der App-Reiter für die Kopfzeile (nur Admin): `select` schaltet den Bildschirm um. */
export interface DeckNav {
  tabs: TabInfo[];
  active: string | null;
  /** Offene Alarme: eigene Dauertaste rechts in der Kopfzeile (Druck öffnet die Alarmansicht). */
  alarm?: { crit: number; warn: number };
  select(id: string): void;
}

/** Deck-Tab zu einem App-Reiter: Modul-Reiter `mod:<modul>:<tab>` melden sich als `<modul>`, Kern-Reiter mit ihrer eigenen ID. */
export function deckTabOfNav(id: string): string {
  return id.startsWith("mod:") ? id.split(":")[1] ?? id : id;
}

const REFRESH_MS = 1500;
/** Tab-Taste länger halten (im Split) = Tab links fixieren. */
const LONG_PRESS_MS = 500;

/** Merkt Split-Zustand über das Neuladen hinweg (Browser-Einstellung wie die Drehung). */
export interface SplitStore {
  load(): { on: boolean; pinned: string | null };
  save(v: { on: boolean; pinned: string | null }): void;
}
const SPLIT_KEY = "omp-streamdeck-split";
export const localSplitStore: SplitStore = {
  load() {
    try {
      const v = JSON.parse(localStorage.getItem(SPLIT_KEY) ?? "null");
      if (v && typeof v === "object") return { on: v.on === true, pinned: typeof v.pinned === "string" ? v.pinned : null };
    } catch { /* ohne localStorage nur für diese Sitzung */ }
    return { on: false, pinned: null };
  },
  save(v) {
    try {
      localStorage.setItem(SPLIT_KEY, JSON.stringify(v));
    } catch { /* ignorieren */ }
  },
};
const DIAL_FLUSH_MS = 50;

export class DeckBroker {
  #dev: DeckDevice;
  #renderer: DeckRenderer;
  #tabs = new Map<string, Tab>();
  #active: string | null = null;
  #tabPage = 0;
  #split = false;
  /** Fixierter Tab der linken Seite (nur im Split). */
  #pinned: string | null = null;
  #savedPinned: string | null = null;
  #tabDown: { id: string; at: number } | null = null;
  #store: SplitStore;
  /** Navigation der App-Reiter (Admin), s. `setNav`. */
  #nav: DeckNav | null = null;
  /** Deck-Tab, der nach einer Reiter-Wahl aktiv werden soll, sobald seine Ansicht sich anmeldet. */
  #pendingDeck: string | null = null;
  #composed: Composed | null = null;
  #dials = new DialCoalescer();
  #timers: ReturnType<typeof setInterval>[] = [];
  #unsub: () => void;
  /** Gerät wählt einen Tab: Bildschirm soll folgen (Kachel nach vorn). */
  onFocusRequest: (id: string | null) => void = () => {};
  onError: (e: unknown) => void = (e) => console.warn("[streamdeck]", e);
  /** Aktiver/fixierter Tab oder Split hat sich geändert (Kachel-Hervorhebung am Bildschirm). */
  onViewChange: () => void = () => {};

  constructor(dev: DeckDevice, raster: Rasterizer = canvasRasterizer, store: SplitStore = localSplitStore) {
    this.#dev = dev;
    this.#store = store;
    if (splitCapable(dev.model)) {
      const v = store.load();
      this.#split = v.on;
      this.#savedPinned = v.pinned;
    }
    this.#renderer = new DeckRenderer(dev, raster, { onError: (e) => this.onError(e) });
    this.#unsub = dev.onEvent((e) => this.#onEvent(e));
    this.#timers.push(globalThis.setInterval(() => this.#flushDials(), DIAL_FLUSH_MS));
    this.#timers.push(globalThis.setInterval(() => void this.#refresh(), REFRESH_MS));
    void dev.setBrightness(70).catch((e) => this.onError(e));
    this.relayout();
  }

  get active(): string | null {
    return this.#active;
  }
  get composed(): Composed | null {
    return this.#composed;
  }
  get model() {
    return this.#dev.model;
  }
  get split(): boolean {
    return this.#split;
  }
  get pinned(): string | null {
    return this.#pinned;
  }

  /** App-Reiter in die Kopfzeile (null = aus). Split ist dann aus. */
  setNav(nav: DeckNav | null) {
    this.#nav = nav;
    // Seite beibehalten (Reiterwechsel darf nicht auf Seite 1 springen); composeLayout begrenzt sie auf die vorhandenen Seiten.
    this.relayout();
  }

  /** Der Bildschirm hat einen App-Reiter gewählt (oder das Gerät): Deck folgt mit dem zugehörigen Tab, sonst Home. */
  followNav(id: string) {
    const deck = deckTabOfNav(id);
    if (this.#tabs.has(deck)) {
      this.#pendingDeck = null;
      this.focus(deck);
    } else {
      // Die Ansicht meldet sich erst nach dem Umschalten an; bis dahin Home.
      this.#pendingDeck = deck;
      this.focus(null);
    }
  }

  /** Split ein/aus (nur große Decks). Ein: aktiver Tab wird links fixiert. */
  setSplit(on: boolean) {
    if (!splitCapable(this.#dev.model)) on = false;
    this.#split = on;
    if (on) {
      if (this.#pinned === null || !this.#tabs.has(this.#pinned)) this.#pinned = this.#active;
    } else this.#pinned = null;
    this.#persist();
    this.relayout();
  }

  /** Tab links fixieren (null = nichts fixiert). */
  pin(id: string | null) {
    if (!this.#split) return;
    if (id !== null) {
      const t = this.#tabs.get(id);
      if (!t) return;
      t.adapter ??= this.#resolveAdapter(t);
    }
    this.#pinned = id;
    this.#persist();
    this.relayout();
  }

  #persist() {
    this.#store.save({ on: this.#split, pinned: this.#pinned ?? this.#savedPinned });
  }

  attach(id: string, label: string, el: HTMLElement, nodeId: string) {
    this.detach(id);
    const tab: Tab = { info: { id, label }, el, nodeId, adapter: null, page: 0, onRelayout: () => this.relayout() };
    el.addEventListener(RELAYOUT_EVENT, tab.onRelayout);
    this.#tabs.set(id, tab);
    if (this.#pendingDeck === id) {
      this.#pendingDeck = null;
      this.#active = id;
      tab.adapter = this.#resolveAdapter(tab);
    }
    if (this.#split && this.#pinned === null && this.#savedPinned === id) {
      this.#pinned = id;
      tab.adapter = this.#resolveAdapter(tab);
    }
    this.relayout();
  }

  detach(id: string) {
    const t = this.#tabs.get(id);
    if (!t) return;
    t.el.removeEventListener(RELAYOUT_EVENT, t.onRelayout);
    t.adapter?.dispose?.();
    this.#tabs.delete(id);
    if (this.#active === id) this.#active = null;
    if (this.#pinned === id) this.#pinned = null;
    this.relayout();
  }

  /** Tab aktivieren (null = Home). `fromDevice`: Bildschirm soll folgen. */
  focus(id: string | null, fromDevice = false) {
    if (id !== null && !this.#tabs.has(id)) return;
    // Im Split: den fixierten Tab am Gerät rechts zu wählen tauscht die Seiten (derselbe Tab nie doppelt).
    // Holt der Bildschirm die fixierte Kachel nach vorn, bleibt alles stehen (links ist fixiert, rechts folgt nicht).
    if (this.#split && id !== null && id === this.#pinned && this.#active !== id) {
      if (!fromDevice) return;
      this.#pinned = this.#active;
      this.#persist();
    }
    this.#active = id;
    if (id !== null) {
      const t = this.#tabs.get(id)!;
      t.adapter ??= this.#resolveAdapter(t);
    }
    if (fromDevice) this.onFocusRequest(id);
    this.relayout();
  }

  #resolveAdapter(t: Tab): StreamDeckAdapter {
    const own = adapterFor(t.el, t.nodeId);
    if (own) {
      const w = own as StreamDeckAdapter & { onChange?: () => void; onError?: (e: unknown) => void };
      if ("onChange" in w) w.onChange = () => this.relayout();
      if ("onError" in w) w.onError = (e) => this.onError(e);
      // Erste Werte sofort holen (ohne auf den Refresh-Takt zu warten).
      void Promise.resolve(own.refresh?.()).catch((e) => this.onError(e));
      return own;
    }
    const a = new AutoRasterAdapter(proxyIO(t.nodeId));
    a.onChange = () => this.relayout();
    a.onError = (e) => this.onError(e);
    return a;
  }

  relayout() {
    const m = this.#dev.model;
    const tabs = [...this.#tabs.values()].map((t) => t.info);
    const act = this.#active ? this.#tabs.get(this.#active) : undefined;
    const sp = this.#split && splitCapable(m) && !this.#nav;
    const g = splitGeometry(m);
    const pin = sp && this.#pinned ? this.#tabs.get(this.#pinned) : undefined;
    const content = act?.adapter && !(sp && act.info.id === this.#pinned)
      ? act.adapter.getLayout(sp
        ? { cols: g.rightCols, rows: m.rows - 1, dials: g.rightDials, page: act.page }
        : { cols: m.cols, rows: m.rows - 1, dials: m.dials, page: act.page })
      : null;
    const left = pin?.adapter
      ? pin.adapter.getLayout({ cols: g.leftCols, rows: m.rows - 1, dials: g.leftDials, page: pin.page })
      : null;
    this.#composed = composeLayout(
      m, tabs, this.#active, this.#tabPage, content, act?.page ?? 0,
      sp ? { on: true, pinned: this.#pinned, left: { layout: left, page: pin?.page ?? 0 }, right: { layout: content, page: act?.page ?? 0 } } : undefined,
      this.#nav ? { tabs: this.#nav.tabs, active: this.#nav.active, alarm: this.#nav.alarm } : undefined,
    );
    const c = this.#composed;
    if (act) act.page = Math.min(act.page, c.contentPages - 1);
    if (pin) pin.page = Math.min(pin.page, c.leftPages - 1);
    this.#renderer.set(c.keys, c.dials);
    this.onViewChange();
  }

  /** Sendet ausstehende Bilder sofort (Tests/Schließen). */
  flushNow() {
    return this.#renderer.flushNow();
  }

  #onEvent(e: DeckEvent) {
    const c = this.#composed;
    const act = this.#active ? this.#tabs.get(this.#active) : undefined;
    const pin = this.#split && !this.#nav && this.#pinned ? this.#tabs.get(this.#pinned) : undefined;
    const sideTab = (side?: "left" | "right") => (side === "left" ? pin : act);
    if (e.kind === "key") {
      const p = c?.presses[e.index];
      if (!p) return;
      if (p.kind === "content") {
        sideTab(p.side)?.adapter?.onKey(p.row, p.col, e.down);
        return;
      }
      if (p.kind === "alarm") {
        if (e.down) {
          this.#nav?.select("alarms");
          this.followNav("alarms");
        }
        return;
      }
      if (p.kind === "nav") {
        if (e.down) {
          this.#nav?.select(p.id);
          this.followNav(p.id);
        }
        return;
      }
      if (this.#split && !this.#nav && p.kind === "tab") {
        // Im Split: kurz = rechts (folgt), lang halten = links fixieren.
        if (e.down) this.#tabDown = { id: p.id, at: Date.now() };
        else if (this.#tabDown?.id === p.id) {
          const long = Date.now() - this.#tabDown.at >= LONG_PRESS_MS;
          this.#tabDown = null;
          if (long) this.pin(p.id);
          else this.focus(p.id, true);
        }
        return;
      }
      if (!e.down) return;
      if (p.kind === "home") this.focus(null, true);
      else if (p.kind === "tab") this.focus(p.id, true);
      else if (p.kind === "split") this.setSplit(!this.#split);
      else if (p.kind === "tabPage") {
        this.#tabPage = (this.#tabPage + 1) % (c?.tabPages ?? 1);
        this.relayout();
      } else if (p.kind === "contentPage") {
        const t = sideTab(p.side);
        const n = p.side === "left" ? c?.leftPages ?? 1 : c?.contentPages ?? 1;
        if (t) {
          t.page = (t.page + 1) % n;
          this.relayout();
        }
      }
    } else if (e.kind === "dialTurn") {
      this.#dials.add(e.index, e.delta);
    } else if (e.kind === "dialPress") {
      const [t, i] = this.#dialTarget(e.index);
      t?.adapter?.onDialPress?.(i, e.down);
    } else if (e.kind === "flick" && act && (c?.contentPages ?? 1) > 1) {
      const n = c!.contentPages;
      act.page = (act.page + (e.x2 < e.x ? 1 : n - 1)) % n;
      this.relayout();
    }
  }

  /** Dial → (Tab, Index im Tab): im Split gehören die ersten Dials dem fixierten Tab. */
  #dialTarget(index: number): [Tab | undefined, number] {
    const act = this.#active ? this.#tabs.get(this.#active) : undefined;
    if (!this.#split || this.#nav || !splitCapable(this.#dev.model)) return [act, index];
    const nl = splitGeometry(this.#dev.model).leftDials;
    if (index < nl) return [this.#pinned ? this.#tabs.get(this.#pinned) : undefined, index];
    return [act && act.info.id !== this.#pinned ? act : undefined, index - nl];
  }

  #flushDials() {
    for (const [i, d] of this.#dials.take()) {
      const [t, j] = this.#dialTarget(i);
      t?.adapter?.onDial?.(j, d);
    }
  }

  #refreshing = false;

  async #refresh() {
    // Nicht stapeln: hängt eine Anfrage (Verbindungslimit des Browsers, langsamer Node), kommt der nächste Takt nicht obendrauf.
    if (this.#refreshing) return;
    const act = this.#active ? this.#tabs.get(this.#active) : undefined;
    this.#refreshing = true;
    try {
      // Höchstens 8 s warten, damit eine hängende Anfrage den Takt nicht dauerhaft blockiert.
      await Promise.race([
        Promise.resolve(act?.adapter?.refresh?.()),
        Promise.resolve(this.#split && !this.#nav && this.#pinned && this.#pinned !== this.#active ? this.#tabs.get(this.#pinned)?.adapter?.refresh?.() : undefined),
        new Promise<void>((res) => setTimeout(res, 8000)),
      ]);
    } catch (e) {
      this.onError(e);
    } finally {
      this.#refreshing = false;
    }
  }

  /** Beendet den Broker; das Gerät schließt der Aufrufer. */
  stop() {
    for (const t of this.#timers) clearInterval(t);
    this.#unsub();
    for (const id of [...this.#tabs.keys()]) {
      const t = this.#tabs.get(id)!;
      t.el.removeEventListener(RELAYOUT_EVENT, t.onRelayout);
      t.adapter?.dispose?.();
    }
    this.#tabs.clear();
  }
}
