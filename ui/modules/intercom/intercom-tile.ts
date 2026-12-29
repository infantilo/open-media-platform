// Kachel „Intercom“ der Operator-Konsole (Kapitel 47): öffnet die eigene Sprechstelle. Das Panel selbst liefert der
// Intercom-Node (eigener Port, HTTPS wegen des Mikrofons) und wird hier eingebettet.

import { commentaryHref } from "./intercom-logic.ts";
import { fillRemaining } from "../../kit/fill-remaining.ts";
import { guardedFrame } from "../../kit/guarded-frame.ts";
import { visibleInterval } from "../../kit/visible-interval.ts";
import { apiFetch, dateLocale, t as tt } from "../host.ts";

interface PanelEntry {
  party_id: number;
  name: string;
  kind: string;
  url: string;
}

function el<K extends keyof HTMLElementTagNameMap>(tag: K, css = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (css) e.style.cssText = css;
  if (text) e.textContent = text;
  return e;
}

class IntercomTile extends HTMLElement {
  #panels: PanelEntry[] = [];
  #commentary: { name: string; url: string }[] = [];
  #expired: { name: string; expired: string }[] = [];
  #current = 0;
  #error = "";
  #loaded = false;
  #timer: number | undefined;
  #seen = "";

  connectedCallback() {
    this.style.cssText = "display:block;";
    if (!this.#loaded) {
      this.#loaded = true;
      void this.#load();
    }
    // Ein Platz oder eine Sprechstelle kann erst nach dem Öffnen der Kachel entstehen (Workflow startet noch).
    this.#timer = visibleInterval(() => void this.#load(), 4000);
    this.#render();
  }

  disconnectedCallback() {
    clearInterval(this.#timer);
  }

  async #load() {
    try {
      const r = await apiFetch("/api/v1/ext/intercom/panels");
      if (!r.ok) throw new Error(((await r.json().catch(() => ({}))) as { error?: string }).error ?? String(r.status));
      const body = (await r.json()) as { panels: PanelEntry[]; error?: string; commentary?: { name: string; url: string }[]; expired_commentary?: { name: string; expired: string }[] };
      this.#panels = body.panels ?? [];
      this.#commentary = body.commentary ?? [];
      this.#expired = body.expired_commentary ?? [];
      this.#error = body.error ?? "";
    } catch (e) {
      this.#error = tt("icom.tile.loadFailed", { p0: (e as Error).message });
    }
    // Nur bei Änderungen neu aufbauen: sonst lüde der eingebettete Platz alle paar Sekunden neu.
    const seen = JSON.stringify([this.#panels, this.#commentary, this.#expired, this.#error]);
    if (seen === this.#seen) return;
    this.#seen = seen;
    this.#render();
  }

  #render() {
    this.replaceChildren();
    if (this.#error) this.append(el("div", "color:var(--omp-error);margin-bottom:8px;", this.#error));
    // Sagt, warum die Kommentatorseite fehlt, auch wenn eine normale Sprechstelle darunter erscheint.
    const fmt = new Intl.DateTimeFormat(dateLocale(), { dateStyle: "short", timeStyle: "short" });
    for (const x of this.#expired) {
      const note = el("div", "margin:0 0 8px;padding:10px 12px;border:1px solid var(--omp-error);color:var(--omp-error);font-weight:600;", tt("icom.tile.expired", { p0: x.name, p1: fmt.format(new Date(x.expired)) }));
      note.setAttribute("role", "alert");
      this.append(note);
    }
    const seats = this.#commentary.map((c, i) => ({ party_id: -1 - i, kind: "seat", name: `${tt("icom.tile.seat")}: ${c.name}`, url: commentaryHref(`https://${location.host}`, c.url) }));
    const entries: PanelEntry[] = window.isSecureContext ? [...seats, ...this.#panels] : this.#panels;
    if (!window.isSecureContext) {
      for (const c of seats) {
        const a = el("a", "display:inline-block;margin:0 0 8px;padding:10px 16px;font-weight:700;text-decoration:none;color:#fff;background:#1565c0;", `${tt("icom.tile.commentary")}: ${c.name}`);
        a.href = c.url;
        a.target = "_blank";
        a.rel = "noopener";
        this.append(a);
      }
    }
    if (!this.#loaded || (entries.length === 0 && !this.#error)) {
      if (this.#loaded) this.append(el("div", "color:var(--omp-text-dim);padding:12px 0;", tt("icom.tile.none")));
      return;
    }
    if (entries.length === 0) return;
    const p = entries[Math.min(this.#current, entries.length - 1)];
    const bar = el("div", "display:flex;gap:12px;align-items:center;margin-bottom:8px;flex-wrap:wrap;");
    if (entries.length > 1) {
      const sel = el("select", "padding:3px 6px;");
      entries.forEach((x, i) => {
        const o = el("option", "", x.name);
        o.value = String(i);
        sel.append(o);
      });
      sel.value = String(this.#current);
      sel.addEventListener("change", () => {
        this.#current = Number(sel.value);
        this.#render();
      });
      bar.append(el("span", "font-size:12px;color:var(--omp-text-dim);", tt("icom.tile.pick")), sel);
    } else {
      bar.append(el("strong", "", p.name));
    }
    const open = el("a", "font-size:12px;", tt("icom.tile.newTab"));
    open.href = p.url;
    open.target = "_blank";
    open.rel = "noopener";
    bar.append(open, el("span", "font-size:11px;color:var(--omp-text-dim);", tt("icom.tile.certHint")));
    this.append(bar);
    const frame = guardedFrame(p.url, {
      title: p.name,
      allow: "microphone; autoplay; fullscreen",
      css: "box-sizing:border-box;width:100%;max-width:" + (p.party_id < 0 ? "1600px" : "980px") + ";display:block;height:60vh;border:1px solid var(--omp-border);border-radius:0;background:var(--omp-bg);",
    });
    this.append(frame);
    fillRemaining(frame.querySelector("iframe")!);
  }
}

if (!customElements.get("omp-intercom-tile")) customElements.define("omp-intercom-tile", IntercomTile);
