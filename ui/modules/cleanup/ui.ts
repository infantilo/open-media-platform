// Gemeinsame Bausteine der Aufräum-Oberflächen.
import { getLang, t } from "../host.ts";
import { CARD, DIM, el, TD, TH } from "../files/files-ui.ts";

export * from "../files/files-ui.ts";

export const HOST = "display:block;padding:var(--omp-space-3);box-sizing:border-box;color:var(--omp-text);font-family:var(--omp-font);font-size:var(--omp-font-size-sm);";
export const fmtTime = (iso?: string | number): string => (iso ? new Date(iso).toLocaleString(getLang() === "de" ? "de-DE" : "en-GB") : t("clean.never"));

export function card(title: string, hint = ""): HTMLDivElement {
  const c = el("div", CARD);
  c.append(el("h3", "margin:0 0 6px;font-size:var(--omp-font-size-md);", title));
  if (hint) c.append(el("div", DIM + "margin-bottom:8px;max-width:80ch;", hint));
  return c;
}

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

/** Belegungsbalken (eckig), used/total in Bytes. */
export function bar(used: number, total: number): HTMLElement {
  const pct = total > 0 ? Math.min(100, Math.max(0, (used / total) * 100)) : 0;
  const color = pct >= 95 ? "var(--omp-danger,#d44)" : pct >= 85 ? "var(--omp-warn,#db3)" : "var(--omp-accent,#58a)";
  const o = el("div", "height:8px;background:var(--omp-bg);border:1px solid var(--omp-border);min-width:160px;");
  o.append(el("div", `height:100%;width:${pct.toFixed(1)}%;background:${color};`));
  o.title = `${pct.toFixed(0)} %`;
  return o;
}
