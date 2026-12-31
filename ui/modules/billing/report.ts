// <omp-billing-report> — Verbrauch und Kosten eines Zeitraums je Kostenstelle.
import { apiFetch, confirmDialog, showToast, t } from "../host.ts";
import { type CostCenter, groupByCostCenter, type Line, month } from "./logic.ts";
import { btn, call, CARD, DIM, el, fail, H, HOST, input, labelled, num, row, table, TD, TH } from "./ui.ts";

interface Report { from: string; to: string; tariffs: Record<string, number | string | boolean> & { currency: string }; costCenters: CostCenter[]; lines: Line[]; total: number; closed?: string[] }
interface Closing { month: string; closedBy: string; closedAt: string; total: number }

const volume = (l: Line): string =>
  [l.transferGB ? `${num(l.transferGB)} GB` : "", l.gbMonths ? `${num(l.gbMonths, 3)} ${t("bill.unit.gbMonths")}` : "", l.mediaHours ? `${num(l.mediaHours)} ${t("bill.unit.mediaHours")}` : ""].filter(Boolean).join(", ") || "–";

export class BillingReport extends HTMLElement {
  #from = input("date");
  #to = input("date");
  #body = el("div");
  #closings = el("div");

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
        preset(0, t("bill.thisMonth")), preset(1, t("bill.lastMonth")), btn(t("bill.csv"), () => void this.#csv())), this.#body, this.#closings);
    }
    void this.#load();
    void this.#loadClosings();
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

  // Monatsabschluss: hält den Bericht fest; nur der letzte lässt sich mit Begründung wieder öffnen.
  async #loadClosings() {
    try {
      const { closings } = await call<{ closings: Closing[] }>("GET", "/closings");
      const c = el("div", CARD);
      c.append(el("h3", H, t("bill.close.title")), el("div", DIM + "margin-bottom:8px;max-width:90ch;", t("bill.close.hint")));
      const before = new Date();
      before.setDate(0);
      const last = closings.at(-1)?.month;
      const next = last ? new Date(Date.UTC(Number(last.slice(0, 4)), Number(last.slice(5, 7)), 1)).toISOString().slice(0, 7) : before.toISOString().slice(0, 7);
      const month = input("month", next, "180px");
      const reason = input("text", "", "260px");
      const done = async (fn: () => Promise<unknown>) => {
        try {
          await fn();
          await this.#loadClosings();
          await this.#load();
        } catch (e) {
          fail(e);
        }
      };
      c.append(row(labelled(t("bill.close.month"), month), btn(t("bill.close.do"), async () => {
        if (!(await confirmDialog(t("bill.close.confirm", { month: month.value }), { confirmLabel: t("bill.close.do") }))) return;
        await done(() => call("POST", "/closings", { month: month.value }));
      })));
      if (closings.length) {
        c.append(table([t("bill.close.month"), t("bill.col.amount"), t("bill.close.by"), ""], closings.toReversed().map((x, i) => [
          x.month, num(x.total), `${x.closedBy} · ${new Date(x.closedAt).toLocaleDateString()}`,
          i === 0 ? row(labelled(t("bill.close.reason"), reason), btn(t("bill.close.reopen"), () => {
            if (!reason.value.trim()) return void showToast(t("bill.close.reasonMissing"), { variant: "error" });
            void done(() => call("DELETE", `/closings/${x.month}?reason=${encodeURIComponent(reason.value.trim())}`));
          }, { danger: true })) : "",
        ])));
      }
      this.#closings.replaceChildren(c);
    } catch (e) {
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
    if (!Object.entries(r.tariffs).some(([k, v]) => k.startsWith("per") && v)) out.push(el("div", DIM + "margin-bottom:8px;", t("bill.noTariffs")));
    out.push(el("div", "font-size:22px;margin-bottom:10px;font-variant-numeric:tabular-nums;", t("bill.total", { amount: `${num(r.total)} ${cur}` })));
    const unassigned = r.lines.filter((l) => !l.costCenterId).reduce((a, l) => a + l.amount, 0);
    if (unassigned) out.push(el("div", DIM + "margin-bottom:8px;", t("bill.unassignedSum", { amount: `${num(unassigned)} ${cur}` })));
    if (r.closed?.length) out.push(el("div", DIM + "margin-bottom:8px;", t("bill.close.used", { months: r.closed.join(", ") })));
    if (!r.lines.length) out.push(el("div", DIM, t("bill.empty")));
    for (const g of groupByCostCenter(r.lines, r.costCenters)) {
      const c = el("div", CARD);
      c.append(el("h3", H, g.costCenter ? `${g.costCenter.number} · ${g.costCenter.name}` : t("bill.unassigned")));
      const tb = el("table", "border-collapse:collapse;width:100%;font-variant-numeric:tabular-nums;");
      const head = el("tr");
      ["subject", "kind", "hours", "coreHours", "kwh", "kwhEst", "runs", "volume", "share", "amount"].forEach((k, i) => head.append(el("th", TH + (i > 1 ? "text-align:right;" : ""), t(`bill.col.${k}`))));
      tb.append(head);
      for (const l of g.lines) {
        const tr = el("tr");
        const q = (v: number, d = 2) => (v ? num(v, d) : "–");
        [l.name || l.id || "Orchestrator", t(`bill.type.${l.type}`), q(l.hours), q(l.coreHours), q(l.kWh, 3), q(l.kWhEstimated, 3), l.runs ? String(l.runs) : "–", volume(l), l.share ? `${num(l.share)} ${cur}` : "–", `${num(l.amount)} ${cur}`]
          .forEach((v, i) => tr.append(el("td", TD + (i > 1 ? "text-align:right;" : ""), v)));
        // Woraus sich der Betrag zusammensetzt.
        (tr.lastElementChild as HTMLElement).title = Object.entries(l.parts ?? {}).map(([k, v]) => `${t(`bill.part.${k}`)}: ${num(v)} ${cur}`).join("\n");
        tb.append(tr);
      }
      const sum = el("tr");
      const label = el("td", TD + "font-weight:600;", t("bill.subtotal"));
      label.colSpan = 9;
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
