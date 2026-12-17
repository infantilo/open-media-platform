// Stream-Deck-Brücke zu Node-Oberflächen im iframe (eigener Ursprung, Kap. 71/119).
// Die Shell kann das Element im iframe nicht anfassen; die Hülle im iframe (orchestrator/internal/uiorigin/hostjs.go)
// beantwortet Anfragen {omp:"deck"} und meldet Zustandsänderungen. Hier entsteht daraus am iframe-Element dieselbe
// Schnittstelle wie bei einem eingebetteten Element: `deckApi` (Video-Mixer) und `streamDeck` (Dienste mit eigenem Adapter).
// Es laufen nur Daten (Belegung, Zustand, Tasten), kein Token.

import { type AdapterLayout, type LayoutContext, RELAYOUT_EVENT, type StreamDeckAdapter } from "./adapter.ts";

export interface BridgeHost {
  /** Nachricht an das iframe. */
  post(m: Record<string, unknown>): void;
  /** Meldet dem Broker: Belegung hat sich geändert. */
  relayout(): void;
}

export interface BridgeTarget {
  deckApi?: { state(): unknown; call(method: string, body?: Record<string, unknown>): Promise<unknown> };
  streamDeck?: StreamDeckAdapter;
}

const TIMEOUT_MS = 5000;

/** Erzeugt Brücke; `receive` mit jeder Nachricht des iframes füttern. */
export function createDeckBridge(host: BridgeHost, streamDeck: boolean): { target: BridgeTarget; receive(m: Record<string, unknown>): void } {
  let seq = 0;
  const pending = new Map<number, { resolve: (m: Record<string, unknown>) => void; timer: ReturnType<typeof setTimeout> }>();
  const request = (m: Record<string, unknown>) =>
    new Promise<Record<string, unknown>>((resolve, reject) => {
      const id = ++seq;
      const timer = setTimeout(() => {
        pending.delete(id);
        reject(new Error("deck bridge timeout"));
      }, TIMEOUT_MS);
      pending.set(id, { resolve, timer });
      host.post({ ...m, id });
    });

  let state: unknown = null;
  const target: BridgeTarget = {
    deckApi: {
      state: () => state,
      call: async (method, body) => {
        const r = await request({ type: "call", method, body });
        if (r.ok !== true) throw new Error(String(r.error ?? "call failed"));
        return r.value;
      },
    },
  };

  if (streamDeck) {
    let layout: AdapterLayout | null = null;
    let lastCtx = "";
    let ctx: LayoutContext | null = null;
    let inflight = false;
    const fetchLayout = async () => {
      if (!ctx || inflight) return;
      inflight = true;
      try {
        const r = await request({ type: "layout", ctx });
        if (r.ok === true && r.value) {
          const j = JSON.stringify(r.value);
          if (j !== JSON.stringify(layout)) {
            layout = r.value as AdapterLayout;
            host.relayout();
          }
        }
      } catch { /* nächster Takt versucht es erneut */ } finally {
        inflight = false;
      }
    };
    target.streamDeck = {
      getLayout(c) {
        const j = JSON.stringify(c);
        ctx = c;
        if (j !== lastCtx) {
          lastCtx = j;
          void fetchLayout();
        }
        return layout ?? { keys: [[{ label: "…", dim: true }]] };
      },
      onKey(row, col, down) {
        host.post({ type: "key", row, col, down });
        setTimeout(() => void fetchLayout(), 150);
      },
      onDial(index, delta) {
        host.post({ type: "dial", index, delta });
        setTimeout(() => void fetchLayout(), 150);
      },
      onDialPress(index, down) {
        host.post({ type: "dialPress", index, down });
        setTimeout(() => void fetchLayout(), 150);
      },
      async refresh() {
        try {
          await request({ type: "refresh" });
        } catch { /* ignorieren */ }
        await fetchLayout();
      },
    };
  }

  return {
    target,
    receive(m) {
      if (typeof m.id === "number" && pending.has(m.id)) {
        const p = pending.get(m.id)!;
        pending.delete(m.id);
        clearTimeout(p.timer);
        p.resolve(m);
      } else if (m.type === "relayout") {
        state = m.state ?? null;
        host.relayout();
      }
    },
  };
}

/** Hängt die Brücke an ein iframe-Element (Nachrichten nur vom eigenen Fenster und Ursprung). */
export function attachDeckBridge(frame: HTMLIFrameElement, origin: string, streamDeck: boolean, tag: string): void {
  const b = createDeckBridge(
    {
      post: (m) => frame.contentWindow?.postMessage({ omp: "deck", ...m }, origin),
      relayout: () => frame.dispatchEvent(new Event(RELAYOUT_EVENT, { bubbles: true })),
    },
    streamDeck,
  );
  Object.assign(frame, b.target);
  frame.setAttribute("data-omp-tag", tag);
  const onMessage = (ev: MessageEvent) => {
    if (!frame.isConnected) {
      removeEventListener("message", onMessage);
      return;
    }
    if (ev.source !== frame.contentWindow || ev.origin !== origin) return;
    const m = ev.data as Record<string, unknown> | null;
    if (m && m.omp === "deck") b.receive(m);
  };
  addEventListener("message", onMessage);
}
