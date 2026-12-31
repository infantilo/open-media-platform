// Administration → Dienstzugänge: Token für externe Systeme (z. B. eine Datendrehscheibe), je Zugang Freigaben, Kanäle,
// Netze und Ablauf. Der Token erscheint genau einmal. Alle Texte aus der Anlage werden nur als Text eingesetzt.
import { confirmDialog } from "../kit/omp-confirm.ts";
import { copyText } from "../kit/insecure-context.ts";
import { showToast } from "../kit/omp-toast.ts";
import { checkRow } from "./dialog-kit.ts";
import { type I18nKey, t } from "./i18n.ts";
import { serviceState, visibleText } from "./agent-logic.ts";
import { button, CARD, DIM, el, getJSON, send, when } from "./agent-ui.ts";

export interface ServiceAccess {
  id: string;
  name: string;
  scopes: string[];
  channels: string[];
  cidrs: string[];
  createdBy: string;
  expiresAt: string;
  revokedAt?: string;
  lastUsedAt?: string;
  lastIp?: string;
}

export class ServiceAccessAdmin {
  readonly el = el("div", "max-width:720px;");
  #token: string | null = null;

  start() {
    this.#token = null;
    void this.#render();
  }

  async #render() {
    const [data, channels] = await Promise.all([
      getJSON<{ accesses: ServiceAccess[]; scopes: string[] }>("/api/v1/admin/service-access"),
      getJSON<{ id: string; name: string }[]>("/api/v1/playout/channels"),
    ]);
    if (!data) return this.el.replaceChildren(el("div", DIM, t("svc.unavailable")));
    const names = new Map((channels ?? []).map((c) => [c.id, c.name]));
    const list = data.accesses.map((a) => this.#card(a, names));
    this.el.replaceChildren(
      el("div", DIM + "margin-bottom:8px;", t("svc.intro")),
      ...(this.#token ? [this.#tokenCard(this.#token)] : []),
      ...(list.length ? list : [el("div", DIM, t("svc.none"))]),
      this.#form(data.scopes, channels ?? []),
    );
  }

  #tokenCard(token: string): HTMLElement {
    const card = el("div", CARD + "border-color:var(--omp-warn,#d9a441);");
    card.setAttribute("data-role", "service-token");
    const code = el("code", "display:block;overflow-wrap:anywhere;margin:6px 0;user-select:all;", token);
    card.append(el("b", "", t("svc.tokenOnce")), code, button(t("svc.copy"), async () => {
      if (await copyText(token)) showToast(t("svc.copied"), { variant: "info" });
    }));
    return card;
  }

  #card(a: ServiceAccess, names: Map<string, string>): HTMLElement {
    const state = serviceState(a, Date.now());
    const card = el("div", CARD + (state === "soon" ? "border-color:var(--omp-warn,#d9a441);" : "") + (state === "revoked" || state === "expired" ? "opacity:.6;" : ""));
    card.setAttribute("data-role", "service-access");
    card.append(
      el("b", "overflow-wrap:anywhere;", `${visibleText(a.name)} — ${t(`svc.state.${state}` as I18nKey)}`),
      el("div", DIM, a.scopes.join(", ")),
      el("div", DIM, a.channels.map((id) => visibleText(names.get(id) ?? id)).join(", ")),
      el("div", DIM, `${t("svc.until", { p0: when(a.expiresAt) })}${a.cidrs.length ? ` · ${a.cidrs.join(", ")}` : ""}`),
      el("div", DIM, t("svc.lastUsed", { p0: `${when(a.lastUsedAt)}${a.lastIp ? ` · ${a.lastIp}` : ""}` })),
    );
    if (state === "revoked") return card;
    const row = el("div", "display:flex;gap:8px;justify-content:flex-end;margin-top:8px;");
    row.append(
      button(t("svc.rotate"), async () => {
        if (!(await confirmDialog(t("svc.rotateAsk"), { confirmLabel: t("svc.rotate") }))) return;
        const res = await send("POST", `/api/v1/admin/service-access/${a.id}/rotate`);
        if (!res) return;
        this.#token = ((await res.json()) as { token: string }).token;
        await this.#render();
      }),
      button(t("svc.revoke"), async () => {
        if (!(await confirmDialog(t("svc.revokeAsk", { p0: visibleText(a.name) }), { confirmLabel: t("svc.revoke") }))) return;
        if (await send("DELETE", `/api/v1/admin/service-access/${a.id}`)) await this.#render();
      }),
    );
    card.append(row);
    return card;
  }

  #form(scopes: string[], channels: { id: string; name: string }[]): HTMLElement {
    const form = el("div", CARD + "margin-top:12px;");
    const field = (label: I18nKey, input: HTMLElement) => {
      const row = el("label", "display:flex;gap:8px;align-items:center;margin:0 0 8px;font-size:13px;");
      row.append(el("span", "flex:0 0 130px;", t(label)), input);
      return row;
    };
    const name = el("input", "flex:1;");
    name.placeholder = "scheduling-hub";
    name.maxLength = 40;
    const cidrs = el("input", "flex:1;");
    cidrs.placeholder = "10.0.0.0/8";
    const months = el("input", "width:80px;");
    months.type = "number";
    months.min = "1";
    months.max = "24";
    months.value = "12";
    const scopeBoxes = scopes.map((s) => ({ s, ...checkRow(`${s} — ${t(`svc.scope.${s}` as I18nKey)}`, false, false) }));
    const channelBoxes = channels.map((c) => ({ id: c.id, ...checkRow(visibleText(c.name), false, false) }));
    form.append(el("b", "display:block;margin-bottom:8px;", t("svc.new")), field("svc.name", name));
    form.append(el("div", DIM, t("svc.scopes")), ...scopeBoxes.map((x) => x.row));
    form.append(el("div", DIM + "margin-top:6px;", t("svc.channels")), ...(channelBoxes.length ? channelBoxes.map((x) => x.row) : [el("div", DIM, t("svc.noChannels"))]));
    form.append(field("svc.cidrs", cidrs), field("svc.months", months));
    form.append(button(t("svc.create"), async () => {
      const until = new Date();
      until.setMonth(until.getMonth() + Math.max(1, Math.min(24, Number(months.value) || 12)));
      // 24 Monate ab jetzt liegen an der Grenze; eine Minute Abstand, damit die Uhr des Servers sie nicht überschreitet.
      until.setMinutes(until.getMinutes() - 1);
      const res = await send("POST", "/api/v1/admin/service-access", {
        name: name.value.trim(),
        scopes: scopeBoxes.filter((x) => x.box.checked).map((x) => x.s),
        channels: channelBoxes.filter((x) => x.box.checked).map((x) => x.id),
        cidrs: cidrs.value.split(/[\s,]+/).filter(Boolean),
        expiresAt: until.toISOString(),
      });
      if (!res) return;
      this.#token = ((await res.json()) as { token: string }).token;
      await this.#render();
    }, "omp-btn omp-btn-primary"));
    return form;
  }
}
