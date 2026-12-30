// Gemeinsamer Abhörplatz (MCR-Durchsicht F13): zeigt, wer welche Leitung abhört bzw. misst, mit „Freigeben“. Feste Zeile über
// der Wand, damit beim Belegen nichts verrutscht.
import { apiFetch, dateLocale, t } from "../host.ts";
import { fail, h } from "./mcr-dom.ts";

export interface Occupancy { action: "listen" | "meter"; eventId?: string; lineId?: string; eventName?: string; lineName?: string; by: string; since: string }

/** Belegung als Text; ohne Sichtrecht auf das Event nur Person und Zeit. */
export function occupancyText(o: Occupancy): string {
  const time = new Date(o.since).toLocaleTimeString(dateLocale(), { hour: "2-digit", minute: "2-digit" });
  return o.lineName ? t("mcr.station.busyLine", { line: o.lineName, event: o.eventName ?? "", by: o.by, time }) : t("mcr.station.hidden", { by: o.by, time });
}

export class StationBar {
  readonly el = h("div", { class: "mcr-station", role: "status" });
  #sig = "";

  async refresh() {
    try {
      const res = await apiFetch("/api/v1/mcr/station");
      if (!res.ok) return;
      this.#render(((await res.json()) as { occupancy: Occupancy[] }).occupancy ?? []);
    } catch { /* nächster Takt */ }
  }

  /** Solange die Messgeräte-Ansicht offen ist, gilt die Station als benutzt. */
  static keepalive(): () => void {
    const tick = () => void apiFetch("/api/v1/mcr/station/keepalive", { method: "POST" }).catch(() => {});
    tick();
    const id = setInterval(tick, 60_000);
    return () => clearInterval(id);
  }

  #render(list: Occupancy[]) {
    const sig = JSON.stringify(list);
    if (sig === this.#sig) return;
    this.#sig = sig;
    this.el.replaceChildren(...(["listen", "meter"] as const).map((action) => {
      const o = list.find((x) => x.action === action);
      const box = h("div", {}, h("b", {}, `${t(`mcr.station.${action}`)}:`), h("span", {}, o ? occupancyText(o) : t("mcr.station.free")));
      if (o) {
        const b = h("button", { type: "button", class: "mcr-btn mcr-btn-sm mcr-btn-quiet" }, t("mcr.station.release"));
        b.addEventListener("click", async () => {
          const res = await apiFetch(`/api/v1/mcr/station/${action}`, { method: "DELETE" });
          if (!res.ok) fail(String(((await res.json().catch(() => ({}))) as { error?: string }).error ?? t("mcr.err.generic")));
          void this.refresh();
        });
        box.append(b);
      }
      return box;
    }));
  }
}
