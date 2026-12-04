// Admin-Reiter „Medienflüsse“ (Kapitel 115.12): je Verbindung Weg und Zustand, Filter, Verlauf, Sprung zum Signalweg.
import { dateLocale, t, tLoose } from "./i18n.ts";
import { apiFetch } from "./connection.ts";
import { levelColor } from "./support-logic.ts";
import { timelineUrl, type TLItem } from "./timeline-logic.ts";
import { filterFlows, FLOW_STATES, flowLevel, type FlowView, type MediaFlow } from "./netflows-logic.ts";

const REFRESH_MS = 5000;
const DIM = "color:var(--omp-text-dim);";

function el(tag: string, css = "", text = ""): HTMLElement {
  const e = document.createElement(tag);
  if (css) e.style.cssText = css;
  if (text) e.textContent = text;
  return e;
}

class NetFlowsView extends HTMLElement {
  #timer: number | undefined;
  #view: FlowView | null = null;
  #path = "";
  #state = "";
  #text = "";
  #open = "";
  #history: TLItem[] = [];
  #summary!: HTMLElement;
  #body!: HTMLElement;

  connectedCallback() {
    this.style.cssText = "display:block;width:100%;height:100%;overflow-y:auto;box-sizing:border-box;padding:var(--omp-space-3);font-family:var(--omp-font);font-size:var(--omp-font-size-sm);color:var(--omp-text);";
    const bar = el("div", "display:flex;gap:10px;flex-wrap:wrap;align-items:center;margin-bottom:var(--omp-space-3);");
    const select = (label: string, values: [string, string][], on: (v: string) => void) => {
      const s = document.createElement("select");
      s.setAttribute("aria-label", label);
      for (const [v, text] of values) s.append(new Option(text, v));
      s.addEventListener("change", () => {
        on(s.value);
        this.#render();
      });
      return s;
    };
    const search = document.createElement("input");
    search.type = "search";
    search.placeholder = t("nf.search");
    search.addEventListener("input", () => {
      this.#text = search.value;
      this.#render();
    });
    this.#summary = el("span", DIM);
    bar.append(
      select(t("nf.path"), [["", t("nf.allPaths")], ["mxl", "MXL"], ["rtp", "RTP"], ["srt", "SRT"], ["rist", "RIST"], ["other", t("nf.other")]], (v) => (this.#path = v)),
      select(t("nf.state"), [["", t("nf.allStates")], ...FLOW_STATES.map((s): [string, string] => [s, tLoose(`nf.s.${s}`)])], (v) => (this.#state = v)),
      search,
      this.#summary,
    );
    this.#body = el("div");
    this.replaceChildren(el("div", "font-size:18px;font-weight:700;margin-bottom:8px;", t("nf.title")), bar, this.#body);
    void this.#refresh();
    this.#timer = window.setInterval(() => {
      if (!document.hidden && this.getClientRects().length) void this.#refresh();
    }, REFRESH_MS);
  }

  disconnectedCallback() {
    window.clearInterval(this.#timer);
  }

  async #refresh() {
    try {
      const res = await apiFetch("/api/v1/net/flows");
      this.#view = res.ok ? ((await res.json()) as FlowView) : null;
    } catch {
      this.#view = null;
    }
    this.#render();
  }

  async #toggle(f: MediaFlow) {
    this.#open = this.#open === f.id ? "" : f.id;
    this.#history = [];
    this.#render();
    if (!this.#open) return;
    const res = await apiFetch(timelineUrl(Date.now() - 24 * 3_600_000, Date.now() + 60_000, false)).catch(() => null);
    if (!res?.ok || this.#open !== f.id) return;
    const items = ((await res.json()) as { items: TLItem[] }).items ?? [];
    this.#history = items.filter((i) => i.kind === "net.flow" && i.subject === f.toNodeId && i.data?.label === `${f.to} · ${f.toPort}`).slice(0, 20);
    this.#render();
  }

  #render() {
    const v = this.#view;
    if (!v) {
      this.#summary.textContent = "";
      this.#body.replaceChildren(el("div", DIM, t("nf.unavailable")));
      return;
    }
    this.#summary.textContent = t("nf.summary", { bad: v.counts.bad, degraded: v.counts.degraded, ok: v.counts.ok, unmeasured: v.counts.unmeasured });
    const table = el("table", "width:100%;border-collapse:collapse;table-layout:fixed;");
    const head = el("tr", `text-align:left;${DIM}`);
    for (const [key, width] of [["nf.state", "14%"], ["nf.from", "22%"], ["nf.to", "22%"], ["nf.path", "8%"], ["nf.hosts", "14%"], ["nf.since", "20%"]]) {
      head.append(el("th", `padding:4px 8px;width:${width};`, tLoose(key)));
    }
    table.append(head);
    const cell = (text: string, title = text) => {
      const c = el("td", "padding:4px 8px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;", text);
      c.title = title;
      return c;
    };
    for (const f of filterFlows(v.flows, this.#path, this.#state, this.#text)) {
      const row = el("tr", "border-top:1px solid var(--omp-border);cursor:pointer;");
      row.setAttribute("data-flow", f.id);
      const level = flowLevel(f.state);
      const reader = f.reader ? t("nf.reader", { ms: f.reader.reserveMs, late: f.reader.late, dropped: f.reader.dropped }) : "";
      const state = cell(tLoose(`nf.s.${f.state}`), [f.message, reader].filter(Boolean).join("\n"));
      state.prepend(el("span", `display:inline-block;width:9px;height:9px;border-radius:50%;margin-right:6px;background:${level ? levelColor(level) : "#6e7681"};`));
      const from = f.redundancy ? t("nf.network", { state: tLoose(`red.state.${f.redundancy}`) }) : `${f.from} · ${f.fromPort}`;
      row.append(state, cell(from), cell(`${f.to} · ${f.toPort}`), cell(f.path.toUpperCase()), cell(f.redundancy ? f.toHost || "–" : `${f.fromHost || "–"} → ${f.toHost || "–"}`), cell(new Date(f.since).toLocaleString(dateLocale())));
      row.addEventListener("click", () => void this.#toggle(f));
      table.append(row);
      if (this.#open === f.id) {
        const detail = el("tr");
        const td = el("td", "padding:4px 8px 10px 24px;background:var(--omp-surface);") as HTMLTableCellElement;
        td.colSpan = 6;
        if (f.message) td.append(el("div", "", f.message));
        if (reader) td.append(el("div", "", reader));
        td.append(el("div", DIM, t("nf.history")));
        if (!this.#history.length) td.append(el("div", DIM, t("nf.noHistory")));
        for (const h of this.#history) {
          td.append(el("div", "", `${new Date(h.at).toLocaleString(dateLocale())}  ${tLoose(`nf.s.${String(h.data?.previous)}`)} → ${tLoose(`nf.s.${String(h.data?.state)}`)}`));
        }
        const btn = el("button", "margin-top:6px;cursor:pointer;", t("nf.signalPath"));
        btn.addEventListener("click", () => this.dispatchEvent(new CustomEvent("omp-open-tab", { bubbles: true, detail: { tab: "signal-path", select: f.redundancy ? { fromNodeId: f.toNodeId, essence: f.toPort } : { toReceiver: f.id } } })));
        td.append(btn);
        detail.append(td);
        table.append(detail);
      }
    }
    this.#body.replaceChildren(v.flows.length ? table : el("div", DIM, t("nf.empty")));
  }
}

if (!customElements.get("omp-netflows-view")) customElements.define("omp-netflows-view", NetFlowsView);
