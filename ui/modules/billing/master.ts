// <omp-billing-master> — Kostenstellen/Produktionsnummern, Tarife und Allgemeinkosten pflegen.
import { confirmDialog, showToast, t } from "../host.ts";
import { type CostCenter, parseAmount } from "./logic.ts";
import { btn, call, CARD, DIM, el, fail, H, HOST, input, labelled, num, row, select, table } from "./ui.ts";

interface Item { id: string; costCenterId: string; day: string; label: string; amount: number; monthly: boolean; until?: string; split?: string; basis?: number }
type Tariffs = Record<(typeof RATES)[number], number> & { currency: string; spreadIdle?: boolean };
const RATES = ["perKWh", "perRunHour", "perCoreHour", "perProcessRun", "perJobHour", "perTranscriptHour", "perGBTransfer", "perGBMonth", "wattsPerCore"] as const;
interface Version { validFrom: string; tariffs: Tariffs }

export class BillingMaster extends HTMLElement {
  connectedCallback() {
    this.style.cssText = HOST;
    void this.#load();
  }

  async #load() {
    try {
      const ccs = (await call<{ costCenters: CostCenter[] }>("GET", "/cost-centers")).costCenters;
      const tariffs = await call<Tariffs>("GET", "/tariffs");
      const versions = (await call<{ versions: Version[] }>("GET", "/tariffs/versions")).versions;
      const items = (await call<{ items: Item[] }>("GET", "/items")).items;
      this.replaceChildren(this.#centres(ccs), this.#rates(tariffs, versions), this.#items(items, ccs, tariffs.currency));
    } catch (e) {
      fail(e);
    }
  }

  // Jede Änderung lädt neu, damit die Seite den gespeicherten Stand zeigt.
  async #do(fn: () => Promise<unknown>) {
    try {
      await fn();
      await this.#load();
    } catch (e) {
      fail(e);
    }
  }

  #card(title: string, ...children: HTMLElement[]) {
    const c = el("div", CARD);
    c.append(el("h3", H, title), ...children);
    return c;
  }

  #centres(ccs: CostCenter[]) {
    const number = input("text", "", "140px");
    const name = input("text", "", "260px");
    const kind = select([["costcenter", t("bill.cc.costcenter")], ["production", t("bill.cc.production")]], "costcenter");
    const form = row(labelled(t("bill.cc.number"), number), labelled(t("bill.cc.name"), name), labelled(t("bill.cc.kind"), kind),
      btn(t("bill.add"), () => void this.#do(() => call("POST", "/cost-centers", { number: number.value, name: name.value, kind: kind.value, active: true }))));
    const list = table([t("bill.cc.number"), t("bill.cc.name"), t("bill.cc.kind"), t("bill.cc.active"), ""], ccs.map((c) => {
      const actions = row(
        btn(t(c.active ? "bill.deactivate" : "bill.activate"), () => void this.#do(() => call("PUT", `/cost-centers/${c.id}`, { number: c.number, name: c.name, kind: c.kind, active: !c.active }))),
        btn(t("bill.delete"), async () => {
          if (await confirmDialog(t("bill.cc.confirmDelete", { name: c.number }), { confirmLabel: t("bill.delete") })) void this.#do(() => call("DELETE", `/cost-centers/${c.id}`));
        }, { danger: true }),
      );
      actions.style.marginBottom = "0";
      return [c.number, c.name, t(`bill.cc.${c.kind}`), c.active ? "✓" : "–", actions];
    }));
    return this.#card(t("bill.cc.title"), form, list);
  }

  #rates(cur: Tariffs, versions: Version[]) {
    const currency = input("text", cur.currency, "80px");
    const fields = RATES.map((k) => [k, input("text", cur[k] ? String(cur[k]) : "", "110px")] as const);
    const validFrom = input("date", new Date().toISOString().slice(0, 10));
    const spreadIdle = input("checkbox");
    spreadIdle.checked = !!cur.spreadIdle;
    const save = btn(t("bill.save"), () =>
      void this.#do(async () => {
        const body: Record<string, unknown> = { currency: currency.value, spreadIdle: spreadIdle.checked, validFrom: versions.length ? validFrom.value : "" };
        for (const [k, i] of fields) body[k] = parseAmount(i.value);
        await call("PUT", "/tariffs", body);
        showToast(t("bill.tariff.saved"), { variant: "info" });
      }));
    return this.#card(t("bill.tariff.title"), el("div", DIM + "margin-bottom:8px;max-width:90ch;", t("bill.tariff.hint")),
      row(labelled(t("bill.tariff.currency"), currency), ...fields.map(([k, i]) => labelled(t(`bill.tariff.${k}`), i))),
      row(labelled(t("bill.tariff.spreadIdle"), spreadIdle), labelled(t("bill.tariff.validFrom"), validFrom), save),
      table([t("bill.tariff.validFrom"), t("bill.tariff.values"), ""], versions.map((v) => [
        v.validFrom === "2000-01-01" ? t("bill.tariff.always") : v.validFrom,
        RATES.filter((k) => v.tariffs[k]).map((k) => `${t(`bill.tariff.${k}`)}: ${num(v.tariffs[k])}`).join(" · ") || "–",
        versions.length > 1 ? btn(t("bill.delete"), async () => {
          if (await confirmDialog(t("bill.tariff.confirmDelete", { name: v.validFrom }), { confirmLabel: t("bill.delete") })) void this.#do(() => call("DELETE", `/tariffs/versions/${v.validFrom}`));
        }, { danger: true }) : "",
      ])));
  }

  // Ein laufender monatlicher Posten lässt sich beenden, ohne Abgerechnetes zu ändern.
  #itemActions(i: Item): HTMLElement {
    const remove = btn(t("bill.delete"), async () => {
      if (await confirmDialog(t("bill.item.confirmDelete", { name: i.label }), { confirmLabel: t("bill.delete") })) void this.#do(() => call("DELETE", `/items/${i.id}`));
    }, { danger: true });
    if (!i.monthly) return remove;
    const until = input("date", i.until ?? "");
    const r = row(until, btn(t("bill.item.end"), () => void this.#do(() => call("PUT", `/items/${i.id}`, { until: until.value }))), remove);
    r.style.marginBottom = "0";
    return r;
  }

  #items(items: Item[], ccs: CostCenter[], currency: string) {
    const names = new Map(ccs.map((c) => [c.id, `${c.number} · ${c.name}`]));
    const day = input("date", new Date().toISOString().slice(0, 10));
    const label = input("text", "", "260px");
    const amount = input("text", "", "110px");
    const cc = select([["", t("bill.none")], ...ccs.filter((c) => c.active).map((c): [string, string] => [c.id, names.get(c.id)!])]);
    const split = select([["", t("bill.split.none")], ["hours", t("bill.split.hours")], ["coreHours", t("bill.split.coreHours")], ["energy", t("bill.split.energy")]]);
    const basis = input("text", "", "110px");
    const monthly = input("checkbox");
    const until = input("date");
    const form = row(labelled(t("bill.item.day"), day), labelled(t("bill.item.label"), label), labelled(t("bill.item.amount"), amount), labelled(t("bill.col.costCenter"), cc), labelled(t("bill.split.label"), split), labelled(t("bill.item.basis"), basis),
      labelled(t("bill.item.monthly"), monthly), labelled(t("bill.item.until"), until),
      btn(t("bill.add"), () => void this.#do(() => call("POST", "/items", { day: day.value, label: label.value, amount: parseAmount(amount.value), costCenterId: split.value ? "" : cc.value, split: split.value, basis: split.value ? parseAmount(basis.value) : 0, monthly: monthly.checked, until: monthly.checked ? until.value : "" }))));
    const list = table([t("bill.item.day"), t("bill.item.label"), t("bill.col.costCenter"), t("bill.item.amount"), t("bill.item.monthly"), ""], items.map((i) => [
      i.day, i.label, i.split ? t(`bill.split.${i.split}`) + (i.basis ? ` (${t("bill.item.basis")}: ${num(i.basis, 0)})` : "") : names.get(i.costCenterId) ?? t("bill.unassigned"), `${num(i.amount)} ${currency}`, i.monthly ? (i.until ? `✓ (${t("bill.item.until")} ${i.until})` : "✓") : "–",
      this.#itemActions(i),
    ]));
    return this.#card(t("bill.item.title"), form, list);
  }
}
customElements.define("omp-billing-master", BillingMaster);
