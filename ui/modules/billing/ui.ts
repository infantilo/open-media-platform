// Gemeinsame Bausteine der Abrechnungs-Oberflächen.
import { apiFetch, getLang, showToast, t } from "../host.ts";
import { el, INPUT, TD, TH } from "../files/files-ui.ts";

export * from "../files/files-ui.ts";

export const HOST = "display:block;padding:var(--omp-space-3);box-sizing:border-box;color:var(--omp-text);font-family:var(--omp-font);font-size:var(--omp-font-size-sm);";
export const H = "margin:0 0 6px;font-size:var(--omp-font-size-md);";

export const num = (v: number, digits = 2): string => v.toLocaleString(getLang() === "de" ? "de-DE" : "en-GB", { minimumFractionDigits: digits, maximumFractionDigits: digits });

export async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const r = await apiFetch(`/api/v1/billing${path}`, { method, headers: body ? { "Content-Type": "application/json" } : undefined, body: body ? JSON.stringify(body) : undefined });
  if (!r.ok) {
    const d = await r.json().catch(() => ({}));
    throw new Error((d as { error?: string }).error ?? `HTTP ${r.status}`);
  }
  return (r.status === 204 ? undefined : await r.json()) as T;
}

export const fail = (e: unknown) => showToast(t("bill.error", { msg: (e as Error).message }), { variant: "error" });

export function input(type: string, value = "", width = ""): HTMLInputElement {
  const i = el("input", INPUT + (width ? `width:${width};` : ""));
  i.type = type;
  i.value = value;
  return i;
}

export function select(options: [string, string][], value = ""): HTMLSelectElement {
  const s = el("select", INPUT);
  for (const [v, label] of options) {
    const o = el("option", "", label);
    o.value = v;
    s.append(o);
  }
  s.value = value;
  return s;
}

export function labelled(label: string, control: HTMLElement): HTMLElement {
  const l = el("label", "display:flex;flex-direction:column;gap:2px;");
  l.append(el("span", "color:var(--omp-text-dim);", label), control);
  return l;
}

export const row = (...children: HTMLElement[]): HTMLElement => {
  const r = el("div", "display:flex;gap:10px;flex-wrap:wrap;align-items:flex-end;margin-bottom:10px;");
  r.append(...children);
  return r;
};

/** Tabelle mit Kopfzeile; Zellen sind Text oder Elemente. */
export function table(head: string[], rows: (string | Node)[][]): HTMLElement {
  const wrap = el("div", "overflow:auto;");
  const tb = el("table", "border-collapse:collapse;width:100%;");
  const hr = el("tr");
  for (const h of head) hr.append(el("th", TH, h));
  tb.append(hr);
  for (const r of rows) {
    const tr = el("tr");
    for (const c of r) {
      const td = el("td", TD);
      td.append(c);
      tr.append(td);
    }
    tb.append(tr);
  }
  wrap.append(tb);
  return wrap;
}
