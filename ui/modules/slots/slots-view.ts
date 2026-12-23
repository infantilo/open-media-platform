// <omp-slots-view> — Administration „Plätze und Anbieter“: zeigt je Platz Anbieter, Profile und den wirksamen Anbieter; bei
// Dienst-Plätzen wird der Anbieter gewählt und mit „Wahl speichern“ ausdrücklich gespeichert (kein Speichern je Klick).
import { setRule } from "../../kit/validate.ts";
import { apiFetch, showToast, t } from "../host.ts";
import { choosable, currentChoice, fieldErrors, parseField, profileText, secretValue, type SettingField, type SlotRow } from "./slots-logic.ts";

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

// value: eigener Wert (Geheimnisse); after: nach dem Speichern mit der Antwort der Plattform.
interface FormInput { f: SettingField; get: () => string | boolean; err: HTMLElement; value?: () => unknown; after?: (body: unknown) => void }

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
      save.setAttribute("data-omp-submit", "");
      save.addEventListener("click", () => void this.#save(r.type, sel.value));
      act.append(sel, save);
    } else {
      act.append(el("span", "", r.binding.inline ? t("slotsv.inline") : r.binding.provider || t("slotsv.none")));
    }
    for (const w of r.warnings ?? []) act.append(el("div", "color:var(--omp-warn,#db3);font-size:var(--omp-font-size-sm);", w));
    tr.append(name, prov, prof, act);
    if (!r.settings?.length) return tr;
    // Standardformular aus dem Einstellungs-Kern des Platzes; Werte werden erst mit „Einstellungen speichern“ übernommen.
    const wrap = el("tbody");
    const row2 = el("tr");
    const cell = el("td", TD + "background:var(--omp-surface-raised);");
    cell.colSpan = 4;
    cell.append(el("div", "font-weight:600;margin-bottom:6px;", `${t("slotsv.settings")} — ${r.label?.[lang] ?? r.type}`));
    void this.#settingsForm(r, lang, cell);
    row2.append(cell);
    wrap.append(tr, row2);
    return wrap;
  }

  async #settingsForm(r: SlotRow, lang: string, cell: HTMLElement) {
    let values: Record<string, unknown> = {};
    let secretsSet: Record<string, boolean> = {};
    try {
      const res = await apiFetch(`/api/v1/slots/${encodeURIComponent(r.type)}/settings`);
      if (res.ok) {
        const b = (await res.json()) as { values: Record<string, unknown>; secretsSet?: Record<string, boolean> };
        values = b.values;
        secretsSet = b.secretsSet ?? {};
      }
    } catch { /* Formular bleibt mit Vorgaben */ }
    const inputs = new Map<string, FormInput>();
    for (const f of r.settings ?? []) {
      const line = el("label", "display:flex;align-items:center;gap:8px;margin-bottom:6px;");
      line.append(el("span", "min-width:260px;", f.label?.[lang] ?? f.label?.de ?? f.key));
      let get: () => string | boolean;
      let value: (() => unknown) | undefined;
      let after: ((body: unknown) => void) | undefined;
      if (f.secret) {
        // Nur schreiben: der gespeicherte Wert kommt nie zurück; angezeigt wird, ob er gesetzt ist.
        const i = el("input", INPUT + "width:320px;");
        i.type = "password";
        i.autocomplete = "new-password";
        const clear = el("input");
        clear.type = "checkbox";
        const clearLabel = el("label", DIM + "display:flex;align-items:center;gap:4px;");
        clearLabel.append(clear, document.createTextNode(t("slotsv.secret.clear")));
        const show = (set: boolean) => {
          i.value = "";
          clear.checked = false;
          i.placeholder = set ? t("slotsv.secret.set") : t("slotsv.secret.unset");
          clearLabel.style.display = set ? "flex" : "none";
        };
        show(secretsSet[f.key] === true);
        get = () => i.value;
        value = () => secretValue(i.value, clear.checked);
        after = (body) => show((body as { secretsSet?: Record<string, boolean> }).secretsSet?.[f.key] === true);
        line.append(i, clearLabel);
      } else if (f.type === "boolean") {
        const c = el("input");
        c.type = "checkbox";
        c.checked = values[f.key] === true;
        get = () => c.checked;
        line.append(c);
      } else if (f.enum?.length) {
        const sel = el("select", INPUT);
        for (const o of f.enum) sel.append(new Option(o, o));
        sel.value = String(values[f.key] ?? f.enum[0]);
        get = () => sel.value;
        line.append(sel);
      } else {
        const i = el("input", INPUT + (f.type === "string" ? "width:320px;" : "width:140px;"));
        i.type = f.format === "uri" ? "url" : f.type === "string" ? "text" : "number";
        if (f.minimum !== undefined) i.min = String(f.minimum);
        if (f.maximum !== undefined) i.max = String(f.maximum);
        if (f.type === "integer") setRule(i, "int");
        i.value = values[f.key] === undefined ? "" : String(values[f.key]);
        get = () => i.value;
        line.append(i);
      }
      const err = el("span", "color:var(--omp-danger,#d44);font-size:var(--omp-font-size-sm);");
      line.append(err);
      inputs.set(f.key, { f, get, err, value, after });
      cell.append(line);
    }
    const save = el("button", INPUT + "cursor:pointer;", t("slotsv.settings.save"));
    save.setAttribute("data-omp-submit", "");
    save.addEventListener("click", () => void this.#saveSettings(r.type, inputs));
    cell.append(save);
  }

  async #saveSettings(type: string, inputs: Map<string, FormInput>) {
    const values: Record<string, unknown> = {};
    for (const [k, x] of inputs) {
      x.err.textContent = "";
      const v = x.value ? x.value() : parseField(x.f, x.get());
      if (v !== undefined) values[k] = v;
    }
    try {
      const res = await apiFetch(`/api/v1/slots/${encodeURIComponent(type)}/settings`, {
        method: "PUT", headers: { "content-type": "application/json" }, body: JSON.stringify({ values }),
      });
      const body = await res.json().catch(() => ({}));
      if (!res.ok) {
        for (const [k, msg] of Object.entries(fieldErrors(body))) {
          const x = inputs.get(k);
          if (x) x.err.textContent = msg;
        }
        throw new Error((body as { error?: string }).error ?? String(res.status));
      }
      for (const x of inputs.values()) x.after?.(body);
      showToast(t((body as { applied?: boolean }).applied ? "slotsv.settings.savedApplied" : "slotsv.settings.saved"));
    } catch (e) {
      showToast(t("slotsv.settings.error", { msg: (e as Error).message }));
    }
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
