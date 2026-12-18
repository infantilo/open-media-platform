// Vorschau der Grafikspur im Monitor: jede aktive Grafik wird mit der Laufzeit der Vorlagen (`ograf-editor/runtime.js`, dieselbe
// Datei, die in den Vorlagen der Sendung steckt) gezeichnet und per `seekTo` (OGraf `setActionsSchedule` + `goToTime`) auf den
// Zeitpunkt der Zeitleiste gestellt. Vorlagen mit eigenem Code (ohne Szene) werden als Webkomponente geladen (`renderCode`); gelingt das nicht, erscheint eine Markierung.
// deno-lint-ignore-file no-explicit-any
import { renderCode, renderScene } from "../ograf-editor/runtime.js";
import { type Gfx, gfxAt, scheduleFor, sceneOutMs, timeMs } from "./gfx-logic.ts";
import { loadScene, templateFileUrl, templateInfo } from "./gfx-source.ts";

interface Live {
  g: Gfx;
  host: HTMLElement;
  handle: any;
  outMs: number;
  sig: string;
}

export class GfxOverlay {
  readonly el = document.createElement("div");
  #live = new Map<string, Live>();
  #busy = false;
  #next: { gs: Gfx[]; frame: number; fps: number } | null = null;
  /** Zusatz der Markierung für Grafiken des Renderdienstes (übersetzt von der Ansicht gesetzt). */
  rendererNote = "Renderer";

  constructor() {
    this.el.style.cssText = "position:absolute;inset:0;pointer-events:none;overflow:hidden;";
    this.el.setAttribute("data-role", "nc-gfx-overlay");
  }

  clear() {
    for (const l of this.#live.values()) {
      l.handle?.destroy();
      l.host.remove();
    }
    this.#live.clear();
  }

  /** Stellt die Grafiken auf Bild `frame`. Überholte Aufrufe werden zusammengefasst (nur der letzte zählt). */
  show(gs: Gfx[], frame: number, fps: number): void {
    this.#next = { gs, frame, fps };
    if (!this.#busy) void this.#run();
  }

  async #run() {
    this.#busy = true;
    try {
      while (this.#next) {
        const { gs, frame, fps } = this.#next;
        this.#next = null;
        await this.#apply(gs, frame, fps);
      }
    } finally {
      this.#busy = false;
    }
  }

  async #apply(gs: Gfx[], frame: number, fps: number) {
    const active = gfxAt(gs, frame).filter((g) => g.ref); // Platzhalter ohne Vorlage zeichnen nichts
    const ids = new Set(active.map((g) => g.id));
    for (const [id, l] of this.#live) {
      if (!ids.has(id)) {
        l.handle?.destroy();
        l.host.remove();
        this.#live.delete(id);
      }
    }
    for (const g of active) {
      let l = this.#live.get(g.id);
      const sig = JSON.stringify([g.ref, g.data, g.steps, g.len, g.out]);
      if (l && l.sig !== sig) {
        l.handle?.destroy();
        l.host.remove();
        this.#live.delete(g.id);
        l = undefined;
      }
      if (!l) {
        const host = document.createElement("div");
        host.style.cssText = "position:absolute;inset:0;";
        this.el.append(host);
        let info = await templateInfo(g.ref);
        // Grafiken des Renderdienstes zeigt der Monitor nicht (keine Standbilder hier): Vorschau im Grafikfenster
        const external = info?.provider === "renderer";
        const scene = external ? null : await loadScene(g.ref);
        let handle: any = null;
        let outMs = 0;
        if (external) {
          info = null;
        } else if (scene) {
          const width = () => this.el.clientWidth || scene.width;
          handle = renderScene(host, scene, g.data ?? {}, { scale: () => width() / scene.width });
          await handle.ready;
          outMs = sceneOutMs(scene);
        } else if (info?.main) {
          // Vorlage mit eigenem Code: als Webkomponente laden, Animationen auf die Zeit stellen (Echtzeit-Vorlagen näherungsweise)
          outMs = 1000;
          const width = () => this.el.clientWidth || 1920;
          handle = renderCode(host, g.data ?? {}, { moduleUrl: new URL(templateFileUrl(g.ref, info.main!, info.version), location.href).href, nonRealTime: !!info.nonRealTime, scale: () => width() / 1920 });
          try {
            await handle.ready;
          } catch {
            handle.destroy();
            handle = null;
          }
        }
        if (!handle) {
          const mark = document.createElement("div");
          mark.textContent = `▣ ${g.label ?? g.ref}${external ? ` · ${this.rendererNote}` : ""}`;
          mark.style.cssText = "position:absolute;left:6%;bottom:8%;padding:2px 8px;background:rgba(0,0,0,.6);color:#fff;font-size:12px;";
          host.append(mark);
        }
        l = { g, host, handle, outMs, sig };
        this.#live.set(g.id, l);
      }
      if (l.handle) await l.handle.seekTo(scheduleFor(g, fps, l.outMs), timeMs(g, frame, fps), g.data ?? {});
    }
  }
}
