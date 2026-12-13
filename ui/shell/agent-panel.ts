// KI-Zugang (UMSETZUNG.md Kapitel 119): Knopf „KI“ in der Kopfzeile und Dialog mit wartenden Anträgen (Freigabe durch einen
// Menschen), Vorschlägen, eigenen Zugängen und — für die Administration — Not-Aus und Einstellungen. Alle Texte aus der Anlage
// und von der KI werden als Text gesetzt, nie als HTML.
import { visibleInterval } from "../kit/visible-interval.ts";
import { confirmDialog } from "../kit/omp-confirm.ts";
import { showToast } from "../kit/omp-toast.ts";
import { apiFetch } from "./connection.ts";
import { checkRow, showDialog } from "./dialog-kit.ts";
import { type I18nKey, t } from "./i18n.ts";
import {
  type AgentAccess,
  type AgentAction,
  type AgentProposal,
  clientConfig,
  clock,
  describeAction,
  expiringSoon,
  playlistRows,
  secondsLeft,
  visibleText,
  waitingCount,
} from "./agent-logic.ts";

const POLL_MS = 5000;
const DIM = "color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);";
const CARD = "border:1px solid var(--omp-border);border-radius:8px;padding:10px 12px;margin-bottom:8px;background:var(--omp-surface-raised);";

/** Öffnet einen Workflow-Vorschlag im vorhandenen Import-Ablauf; liefert die ID des gespeicherten Workflows oder null. */
export type ImportWorkflow = (doc: unknown, title: string) => Promise<string | null>;

interface Settings {
  killSwitch: boolean;
  hideLabels: boolean;
  releasedText: string[];
  selfApproveConfig: boolean;
  selfApproveOnAir: boolean;
  notifyLeadHours: number;
  ratePerSecond: number;
  burst: number;
  concurrent: number;
  configActions: string[];
}

interface Own {
  accesses: AgentAccess[];
  killSwitch: boolean;
  notifyLeadHours: number;
  stage3Available: boolean;
}

function el<K extends keyof HTMLElementTagNameMap>(tag: K, css = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (css) e.style.cssText = css;
  if (text) e.textContent = text;
  return e;
}

function button(label: string, onClick: () => unknown, cls = "omp-btn"): HTMLButtonElement {
  const b = el("button", "", label);
  b.type = "button";
  b.className = cls;
  b.addEventListener("click", () => void onClick());
  return b;
}

async function getJSON<T>(url: string): Promise<T | null> {
  try {
    const res = await apiFetch(url);
    return res.ok ? (await res.json()) as T : null;
  } catch {
    return null;
  }
}

/** Sendet eine Änderung; meldet Fehler als Hinweis und liefert die Antwort nur bei Erfolg. */
async function send(method: string, url: string, body?: unknown): Promise<Response | null> {
  try {
    const res = await apiFetch(url, { method, headers: { "Content-Type": "application/json" }, body: body === undefined ? undefined : JSON.stringify(body) });
    if (res.ok) return res;
    showToast(t("agent.failed", { p0: (await res.text()).trim() || String(res.status) }));
  } catch (err) {
    showToast(t("agent.failed", { p0: String(err) }));
  }
  return null;
}

const when = (iso?: string) => (iso ? new Date(iso).toLocaleString() : "—");

export class AgentMenu {
  readonly button: HTMLButtonElement;
  #import: ImportWorkflow;
  #body: HTMLElement | null = null;
  #close: (() => void) | null = null;
  #token = "";
  #warned = false;
  #rendering = 0;
  /** Ungespeicherte Einstellungen: solange wird nicht neu gezeichnet. */
  #dirty = false;

  constructor(importWorkflow: ImportWorkflow) {
    this.#import = importWorkflow;
    this.button = el("button", "white-space:nowrap;padding:2px 8px;border:1px solid var(--omp-border);border-radius:var(--omp-radius);background:var(--omp-surface-raised);color:var(--omp-text);cursor:pointer;font-size:var(--omp-font-size-xs);min-width:64px;font-variant-numeric:tabular-nums;", t("agent.button"));
    this.button.type = "button";
    this.button.title = t("agent.button.title");
    this.button.setAttribute("data-role", "agent-button");
    this.button.addEventListener("click", () => this.open());
  }

  /** Beginnt das regelmäßige Nachsehen nach wartenden Anträgen. */
  start() {
    void this.#poll();
    visibleInterval(() => this.#poll(), POLL_MS);
  }

  async #poll() {
    const actions = await getJSON<AgentAction[]>("/api/v1/agent-actions");
    const n = waitingCount(actions ?? [], Date.now());
    this.button.textContent = n ? `${t("agent.button")} (${n})` : t("agent.button");
    this.button.style.borderColor = n ? "var(--omp-error)" : "var(--omp-border)";
    if (!this.#warned) {
      const own = await getJSON<Own>("/api/v1/agent-access");
      if (own && expiringSoon(own.accesses, own.notifyLeadHours, Date.now()).length) {
        showToast(t("agent.expiring"), { variant: "info" });
      }
      this.#warned = own !== null;
    }
    // Offener Dialog: nur neu zeichnen, wenn sich an den Anträgen etwas ändern kann und niemand gerade tippt.
    const typing = this.#body?.contains(document.activeElement) && /^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement?.tagName ?? "");
    if (this.#body?.isConnected && !this.#token && !this.#dirty && !typing) void this.#render();
  }

  open() {
    this.#token = "";
    this.#dirty = false;
    void showDialog<boolean>(t("agent.title"), (body, done) => {
      this.#body = body;
      this.#close = () => done(true);
      body.style.cssText = "max-height:75vh;overflow:auto;";
      void this.#render();
    }, true).then(() => {
      this.#body = null;
      this.#token = "";
    });
  }

  async #render() {
    const seq = ++this.#rendering;
    const [actions, proposals, own, settings] = await Promise.all([
      getJSON<AgentAction[]>("/api/v1/agent-actions"),
      getJSON<AgentProposal[]>("/api/v1/agent-proposals"),
      getJSON<Own>("/api/v1/agent-access"),
      getJSON<Settings>("/api/v1/admin/agent-access/settings"),
    ]);
    const all = settings ? await getJSON<AgentAccess[]>("/api/v1/admin/agent-access") : null;
    const body = this.#body;
    if (!body || seq !== this.#rendering) return;
    if (!own) {
      body.replaceChildren(el("div", DIM, t("agent.unavailable")));
      return;
    }
    const scroll = body.scrollTop;
    const parts: HTMLElement[] = [];
    if (own.killSwitch) parts.push(el("div", CARD + "border-color:var(--omp-error);color:var(--omp-error);", t("agent.killed")));
    parts.push(this.#section("agent.actions", this.#actions(actions ?? [])));
    parts.push(this.#section("agent.proposals", this.#proposals(proposals ?? [])));
    parts.push(this.#section("agent.mine", this.#accesses(own)));
    if (settings) parts.push(this.#section("agent.admin", this.#admin(settings, all ?? [])));
    body.replaceChildren(...parts);
    body.scrollTop = scroll;
  }

  #section(title: I18nKey, content: HTMLElement[]): HTMLElement {
    const box = el("div", "margin-bottom:var(--omp-space-4,16px);");
    box.append(el("div", "font-weight:600;margin-bottom:6px;", t(title)), ...content);
    return box;
  }

  #actions(list: AgentAction[]): HTMLElement[] {
    const now = Date.now();
    const waiting = list.filter((a) => a.status === "wartet");
    const done = list.filter((a) => a.status !== "wartet").slice(0, 5);
    const out: HTMLElement[] = waiting.map((a) => this.#actionCard(a, now));
    if (!waiting.length) out.push(el("div", DIM, t("agent.actions.none")));
    for (const a of done) {
      out.push(el("div", DIM, `${when(a.createdAt)} · ${visibleText(a.nodeLabel)} · ${visibleText(a.name)} — ${t(`agent.status.${a.status}` as I18nKey)}${a.decidedBy ? ` (${a.decidedBy})` : ""}`));
    }
    return out;
  }

  #actionCard(a: AgentAction, now: number): HTMLElement {
    const card = el("div", CARD + (a.class === "onair" ? "border-color:var(--omp-error);" : ""));
    card.setAttribute("data-role", "agent-action");
    const d = describeAction(a);
    const head = el("div", "display:flex;justify-content:space-between;gap:8px;");
    head.append(
      el("b", a.class === "onair" ? "color:var(--omp-error);" : "", t(a.class === "onair" ? "agent.class.onair" : "agent.class.config")),
      el("span", DIM + "font-variant-numeric:tabular-nums;", t("agent.left", { p0: clock(secondsLeft(a.expiresAt, now)) })),
    );
    card.append(head);
    if (!d) {
      card.append(el("div", "color:var(--omp-error);", t("agent.unreadable")));
      return card;
    }
    const line = (label: I18nKey, value: string) => {
      const row = el("div", "display:flex;gap:8px;overflow-wrap:anywhere;");
      row.append(el("span", DIM + "flex:0 0 90px;", t(label)), el("span", "flex:1;font-family:monospace;", value));
      card.append(row);
    };
    line("agent.node", `${visibleText(a.nodeLabel)} (${d.nodeId})`);
    line(d.kind === "param" ? "agent.param" : "agent.method", d.name);
    if (d.kind === "param") {
      line("agent.before", d.before);
      line("agent.after", d.after);
    } else {
      line("agent.args", d.after);
    }
    line("agent.requester", `${a.username} · ${a.accessId}`);
    if (a.reason) {
      card.append(el("div", DIM + "margin-top:6px;", t("agent.reason")), el("div", "overflow-wrap:anywhere;font-style:italic;", visibleText(a.reason)));
    }
    const row = el("div", "display:flex;gap:8px;justify-content:flex-end;margin-top:8px;");
    const reject = button(t("agent.reject"), async () => {
      if (await send("POST", `/api/v1/agent-actions/${a.id}/reject`)) await this.#render();
    });
    const approve = button(t("agent.approve"), async () => {
      approve.disabled = true;
      const res = await send("POST", `/api/v1/agent-actions/${a.id}/approve`, { hash: a.hash });
      if (res) {
        const out = await res.json() as { status: string; httpStatus: number };
        showToast(out.status === "ausgefuehrt" ? t("agent.executed") : t("agent.failed", { p0: String(out.httpStatus) }), { variant: out.status === "ausgefuehrt" ? "info" : "error" });
      }
      await this.#render();
    }, "omp-btn-primary");
    approve.disabled = !a.canApprove;
    if (!a.canApprove) approve.title = t("agent.cannotApprove");
    row.append(reject, approve);
    card.append(row);
    return card;
  }

  #proposals(list: AgentProposal[]): HTMLElement[] {
    const open = list.filter((p) => p.status === "offen");
    if (!open.length) return [el("div", DIM, t("agent.proposals.none"))];
    return open.map((p) => {
      const card = el("div", CARD);
      card.setAttribute("data-role", "agent-proposal");
      card.append(
        el("b", "", `${t(p.kind === "workflow" ? "agent.kind.workflow" : "agent.kind.playlist")}: ${visibleText(p.name || "—")}`),
        el("div", DIM, t("agent.from", { p0: p.accessId, p1: p.username, p2: when(p.createdAt) })),
      );
      for (const i of p.issues) {
        card.append(el("div", `overflow-wrap:anywhere;${i.level === "error" ? "color:var(--omp-error);" : DIM}`, visibleText(i.message)));
      }
      const row = el("div", "display:flex;gap:8px;justify-content:flex-end;margin-top:8px;");
      row.append(
        button(t("agent.discard"), async () => {
          if (await send("POST", `/api/v1/agent-proposals/${p.id}/discard`)) await this.#render();
        }),
        button(t(p.kind === "workflow" ? "agent.openWorkflow" : "agent.openPlaylist"), () => this.#openProposal(p.id), "omp-btn-primary"),
      );
      card.append(row);
      return card;
    });
  }

  async #openProposal(id: string) {
    const p = await getJSON<AgentProposal>(`/api/v1/agent-proposals/${id}`);
    if (!p) return showToast(t("agent.failed", { p0: id }));
    if (!p.valid && !(await confirmDialog(t("agent.invalidAsk"), { confirmLabel: t("agent.openAnyway") }))) return;
    if (p.kind === "workflow") {
      this.#close?.();
      const created = await this.#import(p.content, p.name);
      if (created) await send("POST", `/api/v1/agent-proposals/${id}/accept`, { resultRef: created });
      return;
    }
    const rows = playlistRows(p.content);
    const text = `${t("agent.appendAsk", { p0: p.target ?? "" })}\n\n${rows.slice(0, 30).join("\n")}${rows.length > 30 ? "\n…" : ""}`;
    if (!(await confirmDialog(text, { confirmLabel: t("agent.openPlaylist") }))) return;
    const res = await send("POST", `/api/v1/nodes/${encodeURIComponent(p.target ?? "")}/methods/playlist.import`, { documentJson: JSON.stringify(p.content), mode: "append" });
    if (res) {
      await send("POST", `/api/v1/agent-proposals/${id}/accept`, { resultRef: p.target ?? "" });
      showToast(t("agent.appended"), { variant: "info" });
    }
    await this.#render();
  }

  #accesses(own: Own): HTMLElement[] {
    const now = Date.now();
    const out: HTMLElement[] = [];
    if (this.#token) out.push(this.#tokenCard());
    const soon = new Set(expiringSoon(own.accesses, own.notifyLeadHours, now).map((a) => a.id));
    for (const a of own.accesses.filter((x) => x.status === "active")) out.push(this.#accessCard(a, soon.has(a.id), `/api/v1/agent-access/${a.id}`));
    if (!own.accesses.some((a) => a.status === "active")) out.push(el("div", DIM, t("agent.mine.none")));
    const row = el("div", "margin-top:6px;");
    row.append(button(t("agent.create"), () => this.#create(own.stage3Available)));
    out.push(row);
    return out;
  }

  #accessCard(a: AgentAccess, soon: boolean, revokeUrl: string): HTMLElement {
    const card = el("div", CARD + (soon ? "border-color:var(--omp-warn,#d9a441);" : ""));
    card.setAttribute("data-role", "agent-access");
    const limit = [...(a.scope.workflows ?? []), ...(a.scope.nodes ?? [])].length;
    const head = el("div", "display:flex;justify-content:space-between;gap:8px;align-items:center;");
    head.append(
      el("b", "overflow-wrap:anywhere;", `${visibleText(a.note || a.id)} — ${t(`agent.stage.${a.stage}` as I18nKey)}`),
      button(t("agent.revoke"), async () => {
        if (!(await confirmDialog(t("agent.revokeAsk"), { confirmLabel: t("agent.revoke") }))) return;
        if (await send("DELETE", revokeUrl)) await this.#render();
      }),
    );
    card.append(
      head,
      el("div", DIM, `${a.id} · ${a.username} · ${a.expiresAt ? t("agent.until", { p0: when(a.expiresAt) }) : t("agent.unlimited")}${soon ? " ⚠" : ""}`),
      el("div", DIM, `${t("agent.used", { p0: a.useCount, p1: when(a.lastUsedAt) })}${a.lastUsedIp ? ` · ${a.lastUsedIp}` : ""}${a.cidr ? ` · ${a.cidr}` : ""}${limit ? ` · ${t("agent.limited", { p0: limit })}` : ""}`),
    );
    return card;
  }

  #tokenCard(): HTMLElement {
    const card = el("div", CARD + "border-color:var(--omp-accent-cyan);");
    const area = (value: string, rows: number) => {
      const a = el("textarea", "width:100%;box-sizing:border-box;font-family:monospace;font-size:12px;resize:vertical;");
      a.readOnly = true;
      a.rows = rows;
      a.value = value;
      return a;
    };
    card.append(
      el("b", "", t("agent.token.title")),
      el("div", DIM, t("agent.token.hint")),
      area(this.#token, 2),
      button(t("agent.copy"), async () => {
        await navigator.clipboard?.writeText(this.#token);
        showToast(t("agent.copied"), { variant: "info" });
      }),
      el("div", DIM + "margin-top:6px;", t("agent.token.config")),
      area(clientConfig(location.origin), 12),
      button(t("agent.token.done"), () => {
        this.#token = "";
        return this.#render();
      }),
    );
    return card;
  }

  async #create(stage3: boolean) {
    const [workflows, nodes] = await Promise.all([
      getJSON<{ id: string; name: string }[]>("/api/v1/workflows"),
      getJSON<{ id: string; label: string }[]>("/api/v1/nodes"),
    ]);
    const req = await showDialog<Record<string, unknown>>(t("agent.create"), (body, done) => {
      const field = (label: string, input: HTMLElement) => {
        const row = el("label", "display:block;margin-bottom:10px;");
        row.append(el("div", DIM, label), input);
        body.append(row);
      };
      const note = el("input", "width:100%;box-sizing:border-box;");
      note.type = "text";
      note.maxLength = 200;
      const stage = el("select", "width:100%;");
      for (const s of stage3 ? [1, 2, 3] : [1, 2]) stage.append(new Option(t(`agent.stage.${s}` as I18nKey), String(s)));
      const hours = el("select", "width:100%;");
      for (const [h, key] of [[1, "agent.d.1h"], [8, "agent.d.8h"], [24, "agent.d.1d"], [168, "agent.d.7d"], [720, "agent.d.30d"], [8760, "agent.d.1y"], [0, "agent.unlimited"]] as const) {
        hours.append(new Option(t(key as I18nKey), String(h), h === 8, h === 8));
      }
      const cidr = el("input", "width:100%;box-sizing:border-box;");
      cidr.type = "text";
      cidr.placeholder = "192.168.1.0/24";
      field(t("agent.note"), note);
      field(t("agent.stageLabel"), stage);
      if (!stage3) body.append(el("div", DIM + "margin:-6px 0 10px;", t("agent.stage3.needsOrigin")));
      field(t("agent.duration"), hours);
      field(t("agent.cidr"), cidr);
      const picks = (title: string, list: { id: string; name: string }[]) => {
        const box = el("div", "max-height:130px;overflow:auto;border:1px solid var(--omp-border);border-radius:var(--omp-radius);padding:6px;margin-bottom:10px;");
        const boxes = list.map((x) => {
          const r = checkRow(visibleText(x.name), false, false);
          box.append(r.row);
          return { id: x.id, box: r.box };
        });
        body.append(el("div", DIM, title), box);
        return () => boxes.filter((b) => b.box.checked).map((b) => b.id);
      };
      const wf = picks(t("agent.limitWorkflows"), (workflows ?? []).map((w) => ({ id: w.id, name: w.name })));
      const nd = picks(t("agent.limitNodes"), (nodes ?? []).map((n) => ({ id: n.id, name: n.label })));
      const row = el("div", "display:flex;justify-content:flex-end;gap:8px;");
      row.append(
        button(t("kit.cancel"), () => done(null)),
        button(t("agent.create"), () => done({
          note: note.value.trim(),
          stage: Number(stage.value),
          hours: Number(hours.value),
          unlimited: hours.value === "0",
          cidr: cidr.value.trim(),
          scope: { workflows: wf(), nodes: nd() },
        }), "omp-btn-primary"),
      );
      body.append(row);
    });
    if (!req) return;
    if (req.unlimited && !(await confirmDialog(t("agent.unlimitedAsk"), { confirmLabel: t("agent.create") }))) return;
    const res = await send("POST", "/api/v1/agent-access", req);
    if (res) {
      this.#token = ((await res.json()) as { token: string }).token;
      await this.#render();
    }
  }

  #admin(s: Settings, all: AgentAccess[]): HTMLElement[] {
    const out: HTMLElement[] = [];
    const put = async (patch: Partial<Settings>) => {
      if (await send("PUT", "/api/v1/admin/agent-access/settings", { ...s, ...patch })) {
        this.#dirty = false;
        showToast(t("agent.saved"), { variant: "info" });
        await this.#render();
      }
    };
    out.push(button(t(s.killSwitch ? "agent.kill.off" : "agent.kill.on"), async () => {
      if (!s.killSwitch && !(await confirmDialog(t("agent.kill.ask"), { confirmLabel: t("agent.kill.on") }))) return;
      await put({ killSwitch: !s.killSwitch });
    }, s.killSwitch ? "omp-btn-primary" : "omp-btn"));
    const form = el("div", CARD + "margin-top:8px;");
    const boxes = {
      hideLabels: checkRow(t("agent.set.hideLabels"), s.hideLabels, false),
      titles: checkRow(t("agent.set.titles"), s.releasedText.includes("titles"), false),
      logs: checkRow(t("agent.set.logs"), s.releasedText.includes("logs"), false),
      values: checkRow(t("agent.set.values"), s.releasedText.includes("values"), false),
      selfConfig: checkRow(t("agent.set.selfConfig"), s.selfApproveConfig, false),
      selfOnAir: checkRow(t("agent.set.selfOnAir"), s.selfApproveOnAir, false),
    };
    const lead = el("input", "width:90px;");
    lead.type = "number";
    lead.min = "1";
    lead.value = String(s.notifyLeadHours);
    const actions = el("textarea", "width:100%;box-sizing:border-box;font-family:monospace;font-size:12px;");
    actions.rows = 3;
    actions.value = s.configActions.join("\n");
    actions.placeholder = "omp-source/pattern";
    form.append(
      ...Object.values(boxes).map((b) => b.row),
      el("div", DIM, t("agent.set.lead")),
      lead,
      el("div", DIM + "margin-top:8px;", t("agent.set.configActions")),
      actions,
      button(t("agent.save"), () =>
        put({
          hideLabels: boxes.hideLabels.box.checked,
          releasedText: (["titles", "logs", "values"] as const).filter((k) => boxes[k].box.checked),
          selfApproveConfig: boxes.selfConfig.box.checked,
          selfApproveOnAir: boxes.selfOnAir.box.checked,
          notifyLeadHours: Number(lead.value) || 24,
          configActions: actions.value.split("\n").map((x) => x.trim()).filter(Boolean),
        }), "omp-btn-primary"),
    );
    form.addEventListener("input", () => (this.#dirty = true));
    out.push(form);
    out.push(el("div", "font-weight:600;margin:8px 0 6px;", t("agent.allAccesses")));
    const active = all.filter((a) => a.status === "active");
    out.push(...active.map((a) => this.#accessCard(a, false, `/api/v1/admin/agent-access/${a.id}`)));
    if (!active.length) out.push(el("div", DIM, t("agent.mine.none")));
    return out;
  }
}
