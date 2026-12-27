// <omp-incidents> — Störungsfälle oben in der Alarmansicht: ein Fall je Ursache, mit Handgriffen, Rückmeldung, Notiz und
// Übergabe an den 2nd Level (Paket zum Herunterladen, nichts wird verschickt).
import { visibleInterval } from "../kit/visible-interval.ts";
import { promptDialog } from "../kit/omp-prompt.ts";
import { showToast } from "../kit/omp-toast.ts";
import { apiFetch, connectionMonitor } from "./connection.ts";
import { getLang, t } from "./i18n.ts";
import { type Incident, splitIncidents } from "./incidents-logic.ts";

function el<K extends keyof HTMLElementTagNameMap>(tag: K, css = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (css) e.style.cssText = css;
  if (text) e.textContent = text;
  return e;
}

const DIM = "color:var(--omp-text-dim);";
const clock = (iso: string) => new Date(iso).toLocaleString(undefined, { day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit" });

class Incidents extends HTMLElement {
  #list: Incident[] = [];
  #key = "";
  #timer: number | undefined;
  #closedOpen = false;

  connectedCallback() {
    void this.#load();
    this.#timer = visibleInterval(() => void this.#load(), 30_000);
    connectionMonitor.addEventListener("sse-message", this.#onSse);
  }

  disconnectedCallback() {
    if (this.#timer !== undefined) window.clearInterval(this.#timer);
    connectionMonitor.removeEventListener("sse-message", this.#onSse);
    this.#key = "";
  }

  #onSse = (ev: Event) => {
    if (String((ev as CustomEvent<string>).detail).includes('"incident.changed"')) void this.#load();
  };

  async #load() {
    const res = await apiFetch(`/api/v1/incidents?lang=${getLang()}`).catch(() => null);
    if (!res?.ok) return;
    this.#list = (await res.json()) as Incident[];
    // Nur neu zeichnen, wenn sich sichtbar etwas geändert hat.
    const key = JSON.stringify(this.#list.map(({ lastSeenAt: _, ...rest }) => rest));
    if (key === this.#key) return;
    this.#key = key;
    this.#render();
  }

  async #act(id: number, action: string, body: Record<string, unknown>) {
    const res = await apiFetch(`/api/v1/incidents/${id}/${action}`, { method: "POST", body: JSON.stringify({ ...body, lang: getLang() }) }).catch(() => null);
    if (!res?.ok) showToast(t("inc.failed", { error: res ? `HTTP ${res.status}` : "?" }), { variant: "error" });
    else if (action === "handover") showToast(t("inc.handedOver"), { variant: "info" });
    await this.#load();
  }

  async #download(freeze: string) {
    const res = await apiFetch(`/api/v1/freezes/${encodeURIComponent(freeze)}/download`).catch(() => null);
    if (!res?.ok) {
      showToast(t("inc.downloadDenied"), { variant: "error" });
      return;
    }
    const a = el("a");
    a.href = URL.createObjectURL(await res.blob());
    a.download = `omp-handover-${freeze}.zip`;
    a.click();
    URL.revokeObjectURL(a.href);
  }

  #card(i: Incident): HTMLElement {
    const color = i.state === "closed" ? "var(--omp-border)" : i.result.severity === "error" ? "var(--omp-error)" : "var(--omp-warning,#e8a33d)";
    const card = el("div", `padding:var(--omp-space-2);margin-bottom:var(--omp-space-1);border-left:4px solid ${color};`);
    card.className = "omp-card";
    card.append(el("div", "font-weight:600;", i.result.headline), el("div", "", i.result.cause));
    const meta = [t(`inc.state.${i.state}`), t("inc.since", { at: clock(i.openedAt) })];
    if (i.occurrences > 1) meta.push(t("inc.again", { n: i.occurrences }));
    if (i.affected.length) meta.push(t("inc.affected", { list: i.affected.join(", ") }));
    card.append(el("div", DIM, meta.join(" · ")));
    if (i.state !== "closed" && i.result.steps?.length) {
      const ol = el("ol", "margin:6px 0 0;padding-left:20px;");
      for (const s of i.result.steps) ol.append(el("li", "", s.text));
      card.append(ol);
      if (i.feedback) card.append(el("div", DIM, t("inc.helpedRate", { helped: i.feedback.helped, total: i.feedback.total })));
    }
    for (const e of i.entries) {
      const text = e.kind === "note" || (e.kind === "handover" && e.data?.text) ? e.data?.text ?? "" : e.kind === "step" ? t(e.data?.helped ? "inc.helped" : "inc.notHelped") : "";
      const row = el("div", DIM, [clock(e.at), e.actor, t(`inc.entry.${e.kind}` as never), text].filter(Boolean).join(" · "));
      if (e.kind === "handover" && e.data?.freeze) {
        const b = el("button", "margin-left:8px;", t("inc.download"));
        b.type = "button";
        b.addEventListener("click", () => void this.#download(e.data!.freeze!));
        row.append(b);
      }
      card.append(row);
    }
    const buttons = el("div", "display:flex;gap:var(--omp-space-1);flex-wrap:wrap;margin-top:var(--omp-space-1);");
    const button = (label: string, run: () => void, title = "") => {
      const b = el("button", "", label);
      b.type = "button";
      b.title = title;
      b.addEventListener("click", run);
      buttons.append(b);
    };
    if (i.state !== "closed") {
      button(t("inc.helped"), () => void this.#act(i.id, "feedback", { helped: true }));
      button(t("inc.notHelped"), () => void this.#act(i.id, "feedback", { helped: false }));
    }
    if (i.root) button(t("inc.analyse"), () => window.dispatchEvent(new CustomEvent("omp-open-analysis", { detail: i.root })));
    button(t("ar.open"), () => window.dispatchEvent(new CustomEvent("omp-open-around", {
      detail: { start: Date.parse(i.openedAt), end: Math.min(Date.parse(i.closedAt || i.lastSeenAt), Date.parse(i.openedAt) + 30 * 60_000), title: i.result.headline },
    })));
    button(t("inc.note"), () => void promptDialog(t("inc.notePrompt"), { okLabel: t("inc.note") }).then((note) => note?.trim() ? this.#act(i.id, "note", { note }) : undefined));
    button(t("inc.handover"), () => void promptDialog(t("inc.handoverPrompt"), { okLabel: t("inc.handoverOk") }).then((note) => note === null ? undefined : this.#act(i.id, "handover", { note })), t("inc.handoverTitle"));
    if (i.state !== "closed") button(t("inc.close"), () => void this.#act(i.id, "close", {}));
    card.append(buttons);
    return card;
  }

  #render() {
    const { current, closed } = splitIncidents(this.#list, Date.now());
    this.replaceChildren();
    if (!current.length && !closed.length) return;
    if (current.length) {
      const h = el("div", "font-size:var(--omp-font-size-md,14px);margin-bottom:var(--omp-space-1);", t("inc.title", { n: current.length }));
      h.className = "omp-h1";
      this.append(h, ...current.map((i) => this.#card(i)));
    }
    if (closed.length) {
      const d = el("details", "margin:var(--omp-space-1) 0;");
      d.open = this.#closedOpen;
      d.addEventListener("toggle", () => this.#closedOpen = d.open);
      d.append(el("summary", "cursor:pointer;" + DIM, t("inc.closed", { n: closed.length })), ...closed.map((i) => this.#card(i)));
      this.append(d);
    }
    this.append(el("div", "border-top:1px solid var(--omp-border);margin:var(--omp-space-2) 0;"));
  }
}

customElements.define("omp-incidents", Incidents);
