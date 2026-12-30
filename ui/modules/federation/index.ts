// Einstieg des Moduls „Föderation“: eigenständiges ESM-Bundle `ui/dist/modules/federation.js`.
import { addMessages, apiFetch, confirmDialog, dateLocale, features, showToast, t } from "../host.ts";
import { hasFeature } from "../../kit/features.ts";
import { copyText } from "../../kit/insecure-context.ts";
import { messages } from "./messages.ts";
import { type Partner, partnerState, spokenFingerprint } from "./logic.ts";

addMessages("de", messages.de);
addMessages("en", messages.en);

type Obj = Record<string, any>;
type Child = Node | string | null | false | undefined;

function h(tag: string, attrs: Obj = {}, ...kids: Child[]): HTMLElement {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (k === "value") (el as HTMLInputElement).value = String(v);
    else if (v !== false && v !== undefined) el.setAttribute(k, v === true ? "" : String(v));
  }
  el.append(...kids.filter((c): c is Node | string => !!c));
  return el;
}

const STYLE = `
omp-federation-view { display:block; height:100%; overflow:auto; color:var(--omp-text); font-size:var(--omp-font-size-sm); }
.fed { max-width:1100px; margin:0 auto; padding:18px 20px 40px; display:grid; gap:18px; }
.fed h2 { margin:0; font-size:var(--omp-font-size-md); }
.fed-box, .fed-dlg { border:1px solid var(--omp-border); background:var(--omp-surface); padding:14px 16px; display:grid; gap:10px; }
.fed-row { display:flex; flex-wrap:wrap; gap:10px; align-items:center; }
.fed-row > .grow { flex:1; min-width:0; }
.fed label { display:grid; gap:3px; font-size:var(--omp-font-size-sm); color:var(--omp-text-dim); }
.fed label.fed-check, .fed-dlg label.fed-check { display:flex; gap:7px; align-items:center; color:var(--omp-text); }
.fed input, .fed select, .fed textarea, .fed-dlg input, .fed-dlg select, .fed-dlg textarea { background:#0b1220; color:var(--omp-text); border:1px solid var(--omp-border); border-radius:0; padding:6px 8px; font:inherit; }
.fed button, .fed-dlg button { background:transparent; color:var(--omp-text); border:1px solid var(--omp-border); border-radius:0; padding:6px 12px; font:inherit; cursor:pointer; }
.fed button.primary, .fed-dlg button.primary { border-color:var(--omp-accent-cyan); }
.fed button:disabled { opacity:.45; cursor:default; }
.fed-hint { color:var(--omp-text-dim); font-size:var(--omp-font-size-sm); }
.fed-warn { border:1px solid var(--omp-cue); padding:6px 10px; }
.fed-fp { font-family:monospace; font-size:var(--omp-font-size-sm); overflow-wrap:anywhere; }
.fed-state { border:1px solid var(--omp-border); padding:1px 8px; font-size:var(--omp-font-size-sm); }
.fed-state[data-s="active"] { border-color:var(--omp-preset); }
.fed-state[data-s="stale"], .fed-state[data-s="mine"] { border-color:var(--omp-cue); }
.fed-onair { border-color:var(--omp-onair, #e5484d); margin-left:6px; }
.fed-partner { border-top:1px solid var(--omp-border); padding-top:10px; display:grid; gap:8px; }
.fed table { width:100%; border-collapse:collapse; font-size:var(--omp-font-size-sm); }
.fed td, .fed th { border-bottom:1px solid var(--omp-border); padding:5px 8px; text-align:left; }
.fed-dlg { color:var(--omp-text); width:min(560px,92vw); font-size:var(--omp-font-size-sm); }
.fed-dlg::backdrop { background:rgb(0 0 0 / .65); }
.fed-dlg label { display:grid; gap:3px; }
`;

async function api(method: string, path: string, body?: unknown): Promise<{ ok: boolean; data: any }> {
  try {
    const res = await apiFetch(`/api/v1/federation${path}`, { method, headers: body === undefined ? {} : { "Content-Type": "application/json" }, body: body === undefined ? undefined : JSON.stringify(body) });
    const data = res.status === 204 ? {} : await res.json().catch(() => ({}));
    return { ok: res.ok, data };
  } catch (e) {
    return { ok: false, data: { error: String(e) } };
  }
}
const fail = (r: { data: any }) => showToast(String(r.data?.error ?? "Fehler"), { variant: "error", durationMs: 8000 });

/** Dialog; `onOk` gibt false zurück, wenn er offen bleiben soll. */
function dialog(title: string, body: Node[], onOk?: () => Promise<boolean>): void {
  const d = h("dialog", { class: "fed-dlg" }) as HTMLDialogElement;
  const close = h("button", { type: "button" }, t(onOk ? "fed.cancel" : "fed.close"));
  close.addEventListener("click", () => d.close());
  const ok = onOk ? h("button", { type: "button", class: "primary" }, t("fed.ok")) as HTMLButtonElement : null;
  ok?.addEventListener("click", async () => {
    ok.disabled = true;
    if (await onOk!()) d.close();
    else ok.disabled = false;
  });
  d.append(h("h2", {}, title), ...body, h("div", { class: "fed-row" }, h("span", { class: "grow" }), close, ok));
  d.addEventListener("close", () => d.remove());
  document.body.append(d);
  d.showModal();
}

const field = (label: string, el: HTMLElement) => h("label", {}, label, el);
const localTime = (iso?: string): string => {
  if (!iso) return "";
  const d = new Date(iso);
  return new Date(d.getTime() - d.getTimezoneOffset() * 60_000).toISOString().slice(0, 16);
};

class FederationView extends HTMLElement {
  #timer = 0;
  #admin = false;
  #may = { book: false, approve: false };
  #data: { identity?: Obj; partners: Partner[]; listening: boolean; fingerprint?: string; error?: string; offers: Obj[]; bookings: Obj[]; material: { items: Obj[]; outbox: Obj[]; inbox: boolean } } = { partners: [], listening: false, offers: [], bookings: [], material: { items: [], outbox: [], inbox: false } };
  #sig = "";

  connectedCallback() {
    if (!document.getElementById("fed-style")) document.head.append(h("style", { id: "fed-style" }, STYLE));
    this.#sig = "";
    void features().then((f) => {
      this.#admin = hasFeature(f, "federation.admin");
      this.#may = { book: hasFeature(f, "federation.book"), approve: hasFeature(f, "federation.approve") };
      this.#sig = "";
      void this.#load();
    });
    this.#timer = window.setInterval(() => void this.#load(), 5000);
  }

  disconnectedCallback() {
    clearInterval(this.#timer);
  }

  async #load() {
    const [identity, partners, offers, bookings, material] = await Promise.all([api("GET", "/identity"), api("GET", "/partners"), api("GET", "/offers"), api("GET", "/bookings"), api("GET", "/material")]);
    if (!identity.ok || !partners.ok || !offers.ok || !bookings.ok || !material.ok) return;
    this.#data = { identity: identity.data, ...partners.data, offers: offers.data, bookings: bookings.data, material: material.data };
    // Nur bei Änderungen neu zeichnen; wer gerade tippt, wird nicht unterbrochen.
    const now = Date.now();
    const sig = JSON.stringify([this.#data.identity, this.#data.offers, this.#data.bookings, this.#data.material, this.#data.listening, this.#data.partners.map((p) => ({ ...p, lastContact: null, syncedAt: null, s: partnerState(p, now) }))]);
    if (sig === this.#sig || this.contains(document.activeElement) && /^(INPUT|SELECT|TEXTAREA)$/.test(document.activeElement!.tagName)) return;
    this.#sig = sig;
    this.#paint();
  }

  #button(label: string, run: () => void | Promise<void>, primary = false, disabled = false) {
    const b = h("button", { type: "button", class: primary ? "primary" : undefined, disabled: disabled || !this.#admin }, label);
    b.addEventListener("click", () => void run());
    return b;
  }

  /** Knopf für Handlungen, deren Recht schon geprüft ist. */
  #allowed(label: string, run: () => void | Promise<void>) {
    const b = h("button", { type: "button" }, label);
    b.addEventListener("click", () => void run());
    return b;
  }

  #bookings() {
    const when = (v: string) => new Date(v).toLocaleString(dateLocale(), { dateStyle: "short", timeStyle: "short" });
    return h("section", { class: "fed-box" }, h("h2", {}, t("fed.bookings")), h("div", { class: "fed-hint" }, t("fed.bookings.hint")),
      this.#data.bookings.length ? h("table", {}, ...this.#data.bookings.map((b) => {
        const open = !["ended", "cancelled", "rejected"].includes(b.state);
        const actions: Child[] = [];
        if (b.direction === "in" && open && this.#may.approve) {
          if (b.state === "requested") actions.push(this.#allowed(t("fed.approve"), () => void this.#act("POST", `/bookings/${b.partnerId}/${b.id}/decide`, { accepted: true })), " ");
          actions.push(this.#allowed(t("fed.reject"), () => this.#reject(b)));
        }
        if (b.direction === "out" && open && this.#may.book) {
          actions.push(this.#allowed(t("fed.return"), () => void this.#return(b)), " ");
          actions.push(this.#allowed(t("fed.cancelBooking"), async () => {
            if (await confirmDialog(t("fed.cancel.q"), { confirmLabel: t("fed.cancelBooking"), cancelLabel: t("fed.close") })) await this.#act("DELETE", `/bookings/${b.partnerId}/${b.id}`);
          }));
        }
        return h("tr", {}, h("td", {}, b.partner), h("td", {}, t(`fed.dir.${b.direction}`)), h("td", {}, b.offers.join(", ")), h("td", {}, `${when(b.from)} – ${when(b.to)}`),
          h("td", {}, b.purpose ?? ""), h("td", {}, h("span", { class: "fed-state" }, t(`fed.bs.${b.state}`)), b.tally === "on" ? h("span", { class: "fed-state fed-onair" }, t("fed.tally.on")) : b.tally === "unknown" ? h("span", { class: "fed-hint" }, ` ${t("fed.tally.unknown")}`) : null, b.reason ? ` ${b.reason}` : "", b.linkError ? h("div", { class: "fed-hint" }, b.linkError) : null,
            open && (b.return || b.returnState) ? h("div", { class: "fed-hint" }, `${t("fed.return")}: ${t(`fed.return.state.${b.returnState || "waiting"}`)}${b.returnError ? ` – ${b.returnError}` : ""}`) : null), h("td", {}, ...actions));
      })) : h("div", { class: "fed-hint" }, t("fed.bookings.none")));
  }

  async #return(b: Obj) {
    const r = await api("GET", "/returns/sources");
    if (!r.ok) return fail(r);
    const sources = r.data as Obj[];
    if (!sources.length && !b.return) return showToast(t("fed.return.nosources"), { variant: "info", durationMs: 8000 });
    const select = h("select", {}, h("option", { value: "" }, t("fed.return.none")),
      ...sources.map((s, i) => h("option", { value: String(i) }, s.label))) as HTMLSelectElement;
    const at = sources.findIndex((s) => s.workflowId === b.return?.workflowId && s.output === b.return?.output);
    select.value = at < 0 ? "" : String(at);
    dialog(t("fed.return"), [h("div", { class: "fed-hint" }, t("fed.return.hint")), field(t("fed.return.source"), select)], () => {
      const s = select.value ? sources[Number(select.value)] : { workflowId: "", output: "" };
      return this.#act("PUT", `/bookings/${b.partnerId}/${b.id}/return`, { workflowId: s.workflowId, output: s.output });
    });
  }

  #reject(b: Obj) {
    const reason = h("input", { maxlength: 300 }) as HTMLInputElement;
    dialog(t("fed.reject"), [field(t("fed.reason"), reason)], () => this.#act("POST", `/bookings/${b.partnerId}/${b.id}/decide`, { accepted: false, reason: reason.value }));
  }

  #book(p: Partner) {
    const boxes = p.offers.map((o) => ({ id: o.id, name: o.name, el: h("input", { type: "radio", name: "fed-offer" }) as HTMLInputElement }));
    boxes[0].el.checked = true;
    const soon = new Date(Date.now() + 3600_000);
    soon.setMinutes(0, 0, 0);
    const from = h("input", { type: "datetime-local", value: localTime(soon.toISOString()) }) as HTMLInputElement;
    const to = h("input", { type: "datetime-local", value: localTime(new Date(soon.getTime() + 2 * 3600_000).toISOString()) }) as HTMLInputElement;
    const purpose = h("input", { maxlength: 200 }) as HTMLInputElement;
    dialog(t("fed.book.title", { name: p.name }), [
      h("div", {}, h("div", { class: "fed-hint" }, t("fed.book.offers")), ...boxes.map((b) => h("label", { class: "fed-check" }, b.el, b.name))),
      h("div", { class: "fed-row" }, field(t("fed.offer.from"), from), field(t("fed.offer.to"), to)), field(t("fed.book.purpose"), purpose),
    ], () => {
      if (!from.value || !to.value) return Promise.resolve(false);
      return this.#act("POST", "/bookings", { partnerId: p.id, offerIds: boxes.filter((b) => b.el.checked).map((b) => b.id), from: new Date(from.value).toISOString(), to: new Date(to.value).toISOString(), purpose: purpose.value });
    });
  }

  async #act(method: string, path: string, body?: unknown) {
    const r = await api(method, path, body);
    if (!r.ok) fail(r);
    this.#sig = "";
    (document.activeElement as HTMLElement | null)?.blur();
    await this.#load();
    return r.ok;
  }

  #paint() {
    this.replaceChildren(h("div", { class: "fed" }, this.#site(), this.#partners(), this.#bookings(), this.#offers(), this.#material()));
  }

  #site() {
    const i = this.#data.identity ?? {};
    const name = h("input", { value: i.name ?? "", maxlength: 80, disabled: !this.#admin }) as HTMLInputElement;
    const clock = h("select", { disabled: !this.#admin }, ...["ptp", "ntp", "free", "unknown"].map((c) => h("option", { value: c }, t(`fed.clock.${c}`)))) as HTMLSelectElement;
    clock.value = i.clock ?? "unknown";
    return h("section", { class: "fed-box" }, h("h2", {}, t("fed.site")),
      h("div", { class: "fed-row" }, field(t("fed.site.name"), name), field(t("fed.site.clock"), clock), this.#button(t("fed.save"), () => void this.#act("PUT", "/identity", { name: name.value, clock: clock.value }))),
      this.#data.fingerprint ? h("div", {}, h("div", { class: "fed-hint" }, t("fed.fp")), h("div", { class: "fed-fp" }, spokenFingerprint(this.#data.fingerprint))) : null,
      this.#data.listening ? null : h("div", { class: "fed-warn" }, this.#data.error ?? t("fed.off")));
  }

  #partners() {
    const now = Date.now();
    const off = !this.#data.listening;
    return h("section", { class: "fed-box" },
      h("div", { class: "fed-row" }, h("h2", { class: "grow" }, t("fed.partners")), this.#button(t("fed.invite"), () => void this.#invite(), true, off), this.#button(t("fed.redeem"), () => this.#redeem(), false, off)),
      this.#data.partners.length ? null : h("div", { class: "fed-hint" }, t("fed.partners.none")),
      ...this.#data.partners.map((p) => this.#partner(p, partnerState(p, now))));
  }

  #partner(p: Partner, state: string) {
    const level = h("select", { disabled: !this.#admin, "aria-label": t("fed.level") }, ...["read", "book"].map((l) => h("option", { value: l }, t(`fed.level.${l}`)))) as HTMLSelectElement;
    level.value = p.level;
    level.addEventListener("change", () => void this.#act("PUT", `/partners/${p.id}/level`, { level: level.value }));
    const revoke = this.#button(t("fed.revoke"), async () => {
      if (await confirmDialog(t("fed.revoke.q", { name: p.name }), { confirmLabel: t("fed.revoke") })) await this.#act("DELETE", `/partners/${p.id}`);
    });
    const head = h("div", { class: "fed-row" }, h("strong", {}, p.name || "–"), h("span", { class: "fed-state", "data-s": state }, t(`fed.state.${state}`)),
      h("span", { class: "fed-hint grow" }, p.lastContact ? t("fed.lastContact", { time: new Date(p.lastContact).toLocaleString(dateLocale()) }) : t("fed.never"), p.clock ? ` · ${t("fed.site.clock")}: ${t(`fed.clock.${p.clock}`)}` : ""),
      state === "revoked" ? null : level, state === "revoked" ? null : revoke);
    if (state === "revoked") return h("div", { class: "fed-partner" }, head);
    const confirm = p.localConfirmed ? null : h("div", { class: "fed-warn" }, h("div", {}, t("fed.compare")),
      h("div", { class: "fed-hint" }, t("fed.theirFp")), h("div", { class: "fed-fp" }, spokenFingerprint(p.fingerprint)),
      h("div", { class: "fed-hint" }, t("fed.myFp")), h("div", { class: "fed-fp" }, spokenFingerprint(this.#data.fingerprint ?? "")),
      this.#button(t("fed.confirm"), () => void this.#act("POST", `/partners/${p.id}/confirm`, { fingerprint: p.fingerprint }), true));
    const verdict = p.verdict && p.verdict !== "ok" ? h("div", { class: "fed-warn" }, t(`fed.verdict.${p.verdict}`), p.verdict === "restored" ? this.#button(t("fed.accept"), () => void this.#act("POST", `/partners/${p.id}/accept-state`)) : null) : null;
    return h("div", { class: "fed-partner" }, head, confirm, verdict, p.lastError && state === "stale" ? h("div", { class: "fed-hint" }, p.lastError) : null,
      h("div", { class: "fed-hint" }, `${t("fed.theirOffers")}${p.offers.length ? "" : `: ${t("fed.theirOffers.none")}`}`),
      p.offers.length ? h("table", {}, ...p.offers.map((o) => h("tr", {}, h("td", {}, o.name), h("td", {}, o.media.map((m) => t(`fed.media.${m}`)).join(", ")), h("td", {}, o.format ?? ""),
        h("td", {}, state === "active" ? t(o.available ? "fed.available" : "fed.unavailable") : "–")))) : null,
      state === "active" && p.canBook && p.offers.length && this.#may.book ? h("div", {}, this.#allowed(t("fed.book"), () => this.#book(p))) : null);
  }

  #offers() {
    const names = new Map(this.#data.partners.map((p) => [p.id, p.name]));
    return h("section", { class: "fed-box" },
      h("div", { class: "fed-row" }, h("h2", { class: "grow" }, t("fed.offers")), this.#button(t("fed.offer.new"), () => void this.#offer(), true)),
      h("div", { class: "fed-hint" }, t("fed.offers.hint")),
      this.#data.offers.length ? h("table", {}, ...this.#data.offers.map((o) => h("tr", {}, h("td", {}, o.name), h("td", {}, `${o.workflowName ?? o.workflowId} · ${o.output}`),
        h("td", {}, t(o.available ? "fed.available" : "fed.unavailable")), h("td", {}, (o.partners ?? []).map((id: string) => names.get(id) ?? id).join(", ")),
        h("td", {}, this.#button(t("fed.offer.edit.btn"), () => void this.#offer(o)), " ", this.#button(t("fed.offer.delete"), async () => {
          if (await confirmDialog(t("fed.offer.delete.q", { name: o.name }), { confirmLabel: t("fed.offer.delete") })) await this.#act("DELETE", `/offers/${o.id}`);
        }))))) : h("div", { class: "fed-hint" }, t("fed.offers.none")));
  }

  #material() {
    const m = this.#data.material;
    const size = (n: number) => (n >= 1e9 ? `${(n / 1e9).toFixed(1)} GB` : `${(n / 1e6).toFixed(1)} MB`);
    const partners = this.#data.partners.filter((p) => !p.revokedAt && p.localConfirmed && p.remoteConfirmed);
    return h("section", { class: "fed-box" },
      h("div", { class: "fed-row" }, h("h2", { class: "grow" }, t("fed.material")),
        this.#may.approve && partners.length && m.outbox.length ? this.#allowed(t("fed.material.give"), () => this.#give(partners)) : null),
      h("div", { class: "fed-hint" }, t(m.inbox ? "fed.material.hint" : "fed.material.noinbox")),
      m.items.length ? h("table", {}, ...m.items.map((i) => {
        const actions: Child[] = [];
        if (i.direction === "out" && this.#may.approve) actions.push(this.#allowed(t("fed.material.withdraw"), () => void this.#act("DELETE", `/material/${i.partnerId}/${i.id}`)));
        if (i.direction === "in" && this.#may.book && m.inbox && i.state !== "done" && i.state !== "fetching") {
          actions.push(this.#allowed(t("fed.material.fetch"), () => void this.#act("POST", `/material/${i.partnerId}/${i.id}/fetch`)));
        }
        const part = i.state === "fetching" && i.size ? ` ${Math.floor((100 * (i.done ?? 0)) / i.size)} %` : "";
        return h("tr", {}, h("td", {}, i.partner), h("td", {}, t(`fed.material.dir.${i.direction}`)), h("td", {}, i.name), h("td", {}, size(i.size)),
          h("td", {}, h("span", { class: "fed-state" }, t(`fed.material.state.${i.state}`)), part, i.error ? h("div", { class: "fed-hint" }, i.error) : null), h("td", {}, ...actions));
      })) : h("div", { class: "fed-hint" }, t("fed.material.none")));
  }

  #give(partners: Partner[]) {
    const partner = h("select", {}, ...partners.map((p) => h("option", { value: p.id }, p.name))) as HTMLSelectElement;
    const file = h("select", {}, ...this.#data.material.outbox.map((f) => h("option", { value: f.name }, f.name))) as HTMLSelectElement;
    dialog(t("fed.material.give"), [field(t("fed.material.partner"), partner), field(t("fed.material.file"), file)],
      () => this.#act("POST", "/material", { partnerId: partner.value, name: file.value }));
  }

  async #invite() {
    const r = await api("POST", "/invites");
    if (!r.ok) return fail(r);
    const code = h("textarea", { rows: 6, readonly: true, value: r.data.code, "aria-label": t("fed.code") });
    const copy = h("button", { type: "button" }, t("fed.copy"));
    copy.addEventListener("click", () => void copyText(r.data.code).then((ok) => ok && showToast(t("fed.copied"))));
    dialog(t("fed.invite"), [h("div", { class: "fed-hint" }, t("fed.invite.hint")), code, copy, h("div", { class: "fed-hint" }, t("fed.fp")), h("div", { class: "fed-fp" }, spokenFingerprint(r.data.fingerprint))]);
  }

  #redeem() {
    const code = h("textarea", { rows: 6, "aria-label": t("fed.code") }) as HTMLTextAreaElement;
    dialog(t("fed.redeem"), [field(t("fed.code"), code)], () => this.#act("POST", "/partners", { code: code.value }));
  }

  async #offer(o?: Obj) {
    const r = await api("GET", "/outputs");
    if (!r.ok) return fail(r);
    const outputs = r.data as Obj[];
    if (!outputs.length) return showToast(t("fed.offer.nooutputs"), { variant: "info" });
    const name = h("input", { value: o?.name ?? "", maxlength: 80 }) as HTMLInputElement;
    const output = h("select", {}, ...outputs.map((x, i) => h("option", { value: String(i) }, `${x.workflowName} · ${x.label || x.output}`))) as HTMLSelectElement;
    const at = outputs.findIndex((x) => x.workflowId === o?.workflowId && x.output === o?.output);
    output.value = String(Math.max(at, 0));
    const boxes = this.#data.partners.filter((p) => !p.revokedAt).map((p) => ({ id: p.id, el: h("input", { type: "checkbox" }) as HTMLInputElement, name: p.name }));
    boxes.forEach((b) => (b.el.checked = !!o?.partners?.includes(b.id)));
    const from = h("input", { type: "datetime-local", value: localTime(o?.validFrom) }) as HTMLInputElement;
    const to = h("input", { type: "datetime-local", value: localTime(o?.validTo) }) as HTMLInputElement;
    const max = h("input", { type: "number", min: 1, max: 100, value: o?.maxBookings ?? 1 }) as HTMLInputElement;
    const rate = h("input", { type: "number", min: 0, value: o?.maxBitrateKbps ?? 0 }) as HTMLInputElement;
    const auto = h("input", { type: "checkbox" }) as HTMLInputElement;
    auto.checked = !!o?.autoApprove;
    dialog(t(o ? "fed.offer.edit" : "fed.offer.new"), [
      field(t("fed.offer.name"), name), field(t("fed.offer.output"), output),
      h("div", {}, h("div", { class: "fed-hint" }, t("fed.offer.partners")), ...boxes.map((b) => h("label", { class: "fed-check" }, b.el, b.name))),
      h("div", { class: "fed-row" }, field(t("fed.offer.from"), from), field(t("fed.offer.to"), to)),
      h("div", { class: "fed-row" }, field(t("fed.offer.max"), max), field(t("fed.offer.bitrate"), rate)),
      h("label", { class: "fed-check" }, auto, t("fed.offer.auto")),
    ], () => {
      const x = outputs[Number(output.value)];
      const iso = (v: string) => (v ? new Date(v).toISOString() : undefined);
      return this.#act(o ? "PUT" : "POST", o ? `/offers/${o.id}` : "/offers", {
        name: name.value, workflowId: x.workflowId, output: x.output, partners: boxes.filter((b) => b.el.checked).map((b) => b.id),
        validFrom: iso(from.value), validTo: iso(to.value), maxBookings: Number(max.value), maxBitrateKbps: Number(rate.value), autoApprove: auto.checked,
      });
    });
  }
}

customElements.define("omp-federation-view", FederationView);
