// <omp-billing-assign> — Events, Workflows, Prozesse, einzelne Nodes und Leerlauf einer Kostenstelle zuordnen.
import { showToast, t } from "../host.ts";
import { type CostCenter, parseAmount } from "./logic.ts";
import { call, DIM, el, fail, HOST, input, labelled, row, select, table } from "./ui.ts";

interface Subject { type: string; id: string; name: string; costCenterId: string; perHour: number }

export class BillingAssign extends HTMLElement {
  #from = input("date");
  #filter = input("search", "", "260px");
  #body = el("div");
  #subjects: Subject[] = [];
  #ccs: CostCenter[] = [];

  connectedCallback() {
    this.style.cssText = HOST;
    if (!this.contains(this.#body)) {
      this.#filter.placeholder = t("bill.assign.filter");
      this.#filter.addEventListener("input", () => this.#render());
      this.append(el("div", DIM + "margin-bottom:8px;max-width:90ch;", t("bill.assign.hint")), row(this.#filter, labelled(t("bill.assign.from"), this.#from)), this.#body);
    }
    void this.#load();
  }

  async #load() {
    try {
      this.#ccs = (await call<{ costCenters: CostCenter[] }>("GET", "/cost-centers")).costCenters;
      this.#subjects = (await call<{ subjects: Subject[] }>("GET", "/subjects")).subjects;
      this.#render();
    } catch (e) {
      fail(e);
    }
  }

  #render() {
    const q = this.#filter.value.trim().toLowerCase();
    const list = this.#subjects.filter((s) => !q || `${s.name} ${t(`bill.type.${s.type}`)}`.toLowerCase().includes(q));
    this.#body.replaceChildren(table([t("bill.col.kind"), t("bill.col.subject"), t("bill.col.costCenter"), t("bill.col.perHour")], list.map((s) => {
      const options: [string, string][] = [["", t("bill.none")], ...this.#ccs.filter((c) => c.active || c.id === s.costCenterId).map((c): [string, string] => [c.id, `${c.number} · ${c.name}`])];
      const sel = select(options, s.costCenterId);
      sel.addEventListener("change", async () => {
        try {
          await call("PUT", "/assignments", { type: s.type, id: s.id, costCenterId: sel.value, applyFrom: this.#from.value });
          s.costCenterId = sel.value;
          showToast(t("bill.assign.saved", { name: s.name }), { variant: "info" });
        } catch (e) {
          sel.value = s.costCenterId;
          fail(e);
        }
      });
      // Eigener Stundensatz nur für Verursacher mit Laufzeit.
      let rate: HTMLElement | string = "–";
      if (s.type === "event" || s.type === "workflow" || s.type === "instance") {
        const field = input("text", s.perHour ? String(s.perHour) : "", "90px");
        field.addEventListener("change", async () => {
          try {
            const perHour = parseAmount(field.value);
            await call("PUT", "/rates", { type: s.type, id: s.id, perHour });
            s.perHour = perHour;
            showToast(t("bill.assign.saved", { name: s.name }), { variant: "info" });
          } catch (e) {
            field.value = s.perHour ? String(s.perHour) : "";
            fail(e);
          }
        });
        rate = field;
      }
      return [t(`bill.type.${s.type}`), s.name, sel, rate];
    })));
  }
}
customElements.define("omp-billing-assign", BillingAssign);
