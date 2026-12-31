// <omp-billing-report> — Verbrauch und Kosten eines Zeitraums je Kostenstelle.
import { apiFetch, t } from "../host.ts";
import { type CostCenter, groupByCostCenter, type Line, month } from "./logic.ts";
import { btn, CARD, DIM, el, fail, H, HOST, input, labelled, num, row, call, TD, TH } from "./ui.ts";

interface Report { from: string; to: string; tariffs: { currency: string; perKWh: number; perRunHour: number; perCoreHour: number; perProcessRun: number }; costCenters: CostCenter[]; lines: Line[]; total: number }

export class BillingReport extends HTMLElement {
  #from = input("date");
  #to = input("date");
  #body = el("div");

  connectedCallback() {
    this.style.cssText = HOST;
    if (!this.#from.value) {
      const m = month(new Date(), 0);
      this.#from.value = m.from;
      this.#to.value = m.to;
      const preset = (back: number, label: string) =>
        btn(label, () => {
          const p = month(new Date(), back);
          this.#from.value = p.from;
          this.#to.value = p.to;
          void this.#load();
        });
      this.append(row(labelled(t("bill.from"), this.#from), labelled(t("bill.to"), this.#to), btn(t("bill.show"), () => void this.#load()),
        preset(0, t("bill.thisMonth")), preset(1, t("bill.lastMonth")), btn(t("bill.csv"), () => void this.#csv())), this.#body);
    }
    void this.#load();
  }

  #query = () => `from=${this.#from.value}&to=${this.#to.value}`;

  async #load() {
    this.#body.replaceChildren(el("div", DIM, t("bill.loading")));
    try {
      this.#render(await call<Report>("GET", `/report?${this.#query()}`));
    } catch (e) {
      this.#body.replaceChildren();
      fail(e);
    }
  }

  async #csv() {
    try {
      const r = await apiFetch(`/api/v1/billing/report.csv?${this.#query()}`);
      if (!r.ok) throw new Error(`HTTP ${r.status}`);
      const a = el("a");
      a.href = URL.createObjectURL(await r.blob());
      a.download = `abrechnung_${this.#from.value}_${this.#to.value}.csv`;
      a.click();
      URL.revokeObjectURL(a.href);
    } catch (e) {
      fail(e);
    }
  }

  #render(r: Report) {
    const cur = r.tariffs.currency;
    const out: HTMLElement[] = [];
    if (!r.tariffs.perKWh && !r.tariffs.perRunHour && !r.tariffs.perCoreHour && !r.tariffs.perProcessRun) out.push(el("div", DIM + "margin-bottom:8px;", t("bill.noTariffs")));
    out.push(el("div", "font-size:22px;margin-bottom:10px;font-variant-numeric:tabular-nums;", t("bill.total", { amount: `${num(r.total)} ${cur}` })));
    if (!r.lines.length) out.push(el("div", DIM, t("bill.empty")));
    for (const g of groupByCostCenter(r.lines, r.costCenters)) {
      const c = el("div", CARD);
      c.append(el("h3", H, g.costCenter ? `${g.costCenter.number} · ${g.costCenter.name}` : t("bill.unassigned")));
      const tb = el("table", "border-collapse:collapse;width:100%;font-variant-numeric:tabular-nums;");
      const head = el("tr");
      ["subject", "kind", "hours", "coreHours", "kwh", "kwhEst", "runs", "share", "amount"].forEach((k, i) => head.append(el("th", TH + (i > 1 ? "text-align:right;" : ""), t(`bill.col.${k}`))));
      tb.append(head);
      for (const l of g.lines) {
        const tr = el("tr");
        const q = (v: number, d = 2) => (v ? num(v, d) : "–");
        [l.name || l.id || "Orchestrator", t(`bill.type.${l.type}`), q(l.hours), q(l.coreHours), q(l.kWh, 3), q(l.kWhEstimated, 3), l.runs ? String(l.runs) : "–", l.share ? `${num(l.share)} ${cur}` : "–", `${num(l.amount)} ${cur}`]
          .forEach((v, i) => tr.append(el("td", TD + (i > 1 ? "text-align:right;" : ""), v)));
        tb.append(tr);
      }
      const sum = el("tr");
      const label = el("td", TD + "font-weight:600;", t("bill.subtotal"));
      label.colSpan = 8;
      sum.append(label, el("td", TD + "text-align:right;font-weight:600;", `${num(g.amount)} ${cur}`));
      tb.append(sum);
      const wrap = el("div", "overflow:auto;");
      wrap.append(tb);
      c.append(wrap);
      out.push(c);
    }
    this.#body.replaceChildren(...out);
  }
}
customElements.define("omp-billing-report", BillingReport);
