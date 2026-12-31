// <omp-billing-assign> — Events, Workflows, Prozesse, einzelne Nodes und Leerlauf einer Kostenstelle zuordnen.
import { showToast, t } from "../host.ts";
import { type CostCenter, parseAmount } from "./logic.ts";
import { btn, call, CARD, DIM, el, fail, H, HOST, input, labelled, row, select, table } from "./ui.ts";

interface Subject { type: string; id: string; name: string; costCenterId: string; perHour: number }

export class BillingAssign extends HTMLElement {
  #from = input("date");
  #filter = input("search", "", "260px");
  #kind = select([]);
  #rebook = el("div");
  #body = el("div");
  #subjects: Subject[] = [];
  #ccs: CostCenter[] = [];

  connectedCallback() {
    this.style.cssText = HOST;
    if (!this.contains(this.#body)) {
      this.#filter.placeholder = t("bill.assign.filter");
      this.#filter.addEventListener("input", () => this.#render());
      this.#kind.addEventListener("change", () => this.#render());
      this.append(el("div", DIM + "margin-bottom:8px;max-width:90ch;", t("bill.assign.hint")), row(this.#filter, labelled(t("bill.col.kind"), this.#kind), labelled(t("bill.assign.from"), this.#from)), this.#body, this.#rebook);
    }
    void this.#load();
  }

  async #load() {
    try {
      this.#ccs = (await call<{ costCenters: CostCenter[] }>("GET", "/cost-centers")).costCenters;
      this.#subjects = (await call<{ subjects: Subject[] }>("GET", "/subjects")).subjects;
      const kinds = [...new Set(this.#subjects.map((s) => s.type))];
      const current = this.#kind.value;
      this.#kind.replaceChildren(...select([["", t("bill.assign.allKinds")], ...kinds.map((k): [string, string] => [k, t(`bill.type.${k}`)])]).children);
      this.#kind.value = current;
      this.#render();
      this.#renderRebook();
    } catch (e) {
      fail(e);
    }
  }

  // Umbuchen: Erfasstes eines Verursachers auf eine andere Nummer, auch fest beim Start Gebuchtes.
  #renderRebook() {
    const c = el("div", CARD);
    const subject = select(this.#subjects.map((s, i): [string, string] => [String(i), `${t(`bill.type.${s.type}`)} · ${s.name}`]));
    const ccs: [string, string][] = [["", t("bill.unassigned")], ...this.#ccs.map((x): [string, string] => [x.id, `${x.number} · ${x.name}`])];
    const from = input("date");
    const to = input("date");
    const old = select(ccs);
    const now = select(ccs);
    c.append(el("h3", H, t("bill.rebook.title")), el("div", DIM + "margin-bottom:8px;max-width:90ch;", t("bill.rebook.hint")),
      row(labelled(t("bill.col.subject"), subject), labelled(t("bill.from"), from), labelled(t("bill.to"), to), labelled(t("bill.rebook.old"), old), labelled(t("bill.rebook.new"), now),
        btn(t("bill.rebook.do"), async () => {
          const s = this.#subjects[Number(subject.value)];
          try {
            const r = await call<{ rows: number }>("POST", "/rebook", { type: s.type, id: s.id, from: from.value, to: to.value, fromCostCenterId: old.value, toCostCenterId: now.value });
            showToast(t("bill.rebook.done", { n: r.rows }), { variant: "info" });
          } catch (e) {
            fail(e);
          }
        })));
    this.#rebook.replaceChildren(c);
  }

  #render() {
    const q = this.#filter.value.trim().toLowerCase();
    const list = this.#subjects.filter((s) => (!this.#kind.value || s.type === this.#kind.value) && (!q || `${s.name} ${t(`bill.type.${s.type}`)}`.toLowerCase().includes(q)));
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
      if (["event", "workflow", "instance", "ingest", "storage"].includes(s.type)) {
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
