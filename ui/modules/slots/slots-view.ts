// <omp-slots-view> — Administration „Plätze und Anbieter“: zeigt je Platz Anbieter, Profile und den wirksamen Anbieter; bei
// Dienst-Plätzen wird der Anbieter gewählt und mit „Wahl speichern“ ausdrücklich gespeichert (kein Speichern je Klick).
import { apiFetch, showToast, t } from "../host.ts";
import { choosable, currentChoice, profileText, type SlotRow } from "./slots-logic.ts";

const TH = "text-align:left;padding:6px 8px;font-weight:600;border-bottom:1px solid var(--omp-border);white-space:nowrap;";
const TD = "padding:6px 8px;border-bottom:1px solid var(--omp-border);vertical-align:top;";
const DIM = "color:var(--omp-text-dim);font-size:var(--omp-font-size-sm);";
const INPUT = "background:var(--omp-bg);color:var(--omp-text);border:1px solid var(--omp-border);border-radius:0;padding:4px 6px;font:inherit;";

function el<K extends keyof HTMLElementTagNameMap>(tag: K, style = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (style) e.style.cssText = style;
  if (text) e.textContent = text;
  return e;
}

class SlotsView extends HTMLElement {
  #root = el("div", "padding:16px;color:var(--omp-text);font-family:var(--omp-font);");

  connectedCallback() {
    if (!this.#root.isConnected) this.append(this.#root);
    void this.#load();
  }

  async #load() {
    let rows: SlotRow[] = [];
    try {
      const res = await apiFetch("/api/v1/slots");
      if (!res.ok) throw new Error(String(res.status));
      rows = ((await res.json()) as { slots: SlotRow[] }).slots;
    } catch {
      this.#root.replaceChildren(el("p", "", t("slotsv.loadError")));
      return;
    }
    this.#render(rows);
  }

  #render(rows: SlotRow[]) {
    const lang = document.documentElement.lang === "en" ? "en" : "de";
    const h = el("h2", "font-size:var(--omp-font-size-lg);margin:0 0 8px;", t("slotsv.title"));
    const intro = el("p", DIM + "max-width:80ch;", t("slotsv.intro"));
    const table = el("table", "border-collapse:collapse;width:100%;");
    const head = el("tr");
    for (const k of ["slot", "providers", "profiles", "active"]) head.append(el("th", TH, t(`slotsv.col.${k}` as "slotsv.col.slot")));
    table.append(head);
    for (const r of rows) table.append(this.#row(r, lang));
    this.#root.replaceChildren(h, intro, table, el("p", DIM, t("slotsv.nodeHint")));
  }

  #row(r: SlotRow, lang: string): HTMLElement {
    const tr = el("tr");
    const name = el("td", TD);
    name.append(el("div", "font-weight:600;", r.label?.[lang] ?? r.label?.de ?? r.type), el("div", DIM, `${r.type} · ${t(`slotsv.kind.${r.kind}` as "slotsv.kind.service")}`));
    const prov = el("td", TD);
    const prof = el("td", TD);
    if (r.providers.length === 0) prov.append(el("span", DIM, t("slotsv.none")));
    for (const p of r.providers) {
      prov.append(el("div", "", `${p.name} — ${p.builtin ? t("slotsv.builtin") : p.running ? t("slotsv.running") : t("slotsv.stopped")}`));
      prof.append(el("div", DIM, profileText(p) || "—"));
    }
    const act = el("td", TD);
    const opts = choosable(r);
    if (opts.length > 0) {
      const sel = el("select", INPUT);
      sel.append(new Option(t("slotsv.auto"), ""));
      for (const p of opts) sel.append(new Option(p.name, p.name));
      sel.value = currentChoice(r);
      const save = el("button", INPUT + "margin-left:8px;cursor:pointer;", t("slotsv.save"));
      save.addEventListener("click", () => void this.#save(r.type, sel.value));
      act.append(sel, save);
    } else {
      act.append(el("span", "", r.binding.inline ? t("slotsv.inline") : r.binding.provider || t("slotsv.none")));
    }
    for (const w of r.warnings ?? []) act.append(el("div", "color:var(--omp-warn,#db3);font-size:var(--omp-font-size-sm);", w));
    tr.append(name, prov, prof, act);
    return tr;
  }

  async #save(type: string, provider: string) {
    try {
      const res = await apiFetch(`/api/v1/slots/${encodeURIComponent(type)}/binding`, {
        method: "PUT", headers: { "content-type": "application/json" }, body: JSON.stringify({ provider }),
      });
      if (!res.ok) {
        const e = (await res.json().catch(() => ({}))) as { error?: string };
        throw new Error(e.error ?? String(res.status));
      }
      showToast(t("slotsv.saved"));
      await this.#load();
    } catch (e) {
      showToast(t("slotsv.error", { msg: (e as Error).message }));
    }
  }
}

if (!customElements.get("omp-slots-view")) customElements.define("omp-slots-view", SlotsView);
