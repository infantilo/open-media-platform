// Adapter-Hülle für die Statusansichten (Alarme, Health): Layout aus status-logic.ts, Taste → Aktion der Ansicht.
import { type StreamDeckAdapter, type LayoutContext, RELAYOUT_EVENT } from "../adapter.ts";
import type { StatusAction, StatusLayout } from "./status-logic.ts";

export function statusAdapter(build: (ctx: LayoutContext) => StatusLayout, run: (a: StatusAction) => void | Promise<void>): StreamDeckAdapter {
  let last: StatusLayout | null = null;
  return {
    getLayout(ctx) {
      last = build(ctx);
      return last.layout;
    },
    onKey(row, col, down) {
      if (!down) return;
      const a = last?.actions[row]?.[col];
      if (a) void Promise.resolve(run(a)).catch((e) => console.warn("[streamdeck]", e));
    },
  };
}

/** Sagt dem Broker, dass sich die Belegung geändert hat (nach neuen Daten der Ansicht). */
export function relayout(el: Element) {
  el.dispatchEvent(new Event(RELAYOUT_EVENT));
}
