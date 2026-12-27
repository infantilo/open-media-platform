// <omp-around> — Rückblick (Kap. 134): alles rund um ein Sendeereignis, eine Störung oder einen Zeitpunkt auf einer Seite.
// Geöffnet über window-Ereignis „omp-open-around“ (AroundRequest), damit auch Modul-Bundles sie aufrufen können.
import { t } from "./i18n.ts";
import { apiFetch } from "./connection.ts";
import type { Resolvers } from "./audit-logic.ts";
import { categoryOf, changesBefore, describeItem, problemsAt, type TLItem } from "./timeline-logic.ts";
import { type AroundRequest, group, isMachine, offset, windowFor } from "./around-logic.ts";

interface Response_ {
  items: TLItem[];
  history: TLItem[];
  logSince?: string;
  truncated: boolean;
}

const DIM = "color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);";
const CARD = "background:var(--omp-surface-raised);border:1px solid var(--omp-border);border-radius:0;padding:10px 12px;margin-bottom:10px;";
const COLOR = { error: "var(--omp-error)", warn: "#e0a020", info: "var(--omp-text)" };

function el<K extends keyof HTMLElementTagNameMap>(tag: K, css = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (css) e.style.cssText = css;
  if (text) e.textContent = text;
  return e;
}

function button(label: string, run: () => void): HTMLButtonElement {
  const b = el("button", "", label);
  b.type = "button";
  b.className = "omp-btn";
  b.addEventListener("click", run);
  return b;
}

const clock = (ms: number) => new Date(ms).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit", second: "2-digit" });
const stamp = (ms: number) => `${new Date(ms).toLocaleDateString()} ${clock(ms)}`;
const localInput = (ms: number) => new Date(ms - new Date(ms).getTimezoneOffset() * 60_000).toISOString().slice(0, 19);

class AroundView extends HTMLElement {
  #req: AroundRequest = { start: Date.now() };
  #earlier = 0;
  #later = 0;
  #data: Response_ | null = null;
  #error = "";
  #seq = 0;
  #names = new Map<string, string>();
  #filter = { onlyProblems: false, operate: true, logs: true, asrun: true, text: "" };
  #body = el("div");
  #list = el("div");
  #onKey = (ev: KeyboardEvent) => {
    if (ev.key === "Escape") this.remove();
  };

  connectedCallback() {
    this.style.cssText = "position:fixed;inset:0;z-index:2500;overflow:auto;background:var(--omp-bg,#0f1420);padding:16px 20px;";
    this.setAttribute("role", "dialog");
    this.setAttribute("aria-label", t("ar.title"));
    this.replaceChildren(this.#body);
    window.addEventListener("keydown", this.#onKey);
  }

  disconnectedCallback() {
    window.removeEventListener("keydown", this.#onKey);
  }

  open(req: AroundRequest) {
    this.#req = req;
    this.#earlier = this.#later = 0;
    void this.#load();
  }

  async #load() {
    const seq = ++this.#seq;
    const w = windowFor(this.#req, this.#earlier, this.#later);
    this.#data = null;
    this.#error = "";
    this.#render();
    try {
      const q = new URLSearchParams({ from: new Date(w.from).toISOString(), to: new Date(w.to).toISOString() });
      const [res] = await Promise.all([apiFetch(`/api/v1/timeline/around?${q}`), this.#loadNames()]);
      if (seq !== this.#seq) return;
      if (res.status === 403) this.#error = t("ar.denied");
      else if (!res.ok) this.#error = t("ar.failed", { error: `HTTP ${res.status}` });
      else {
        this.#data = (await res.json()) as Response_;
        // Nodes, die es nicht mehr gibt: ihr Name steht noch in den aufgezeichneten Ereignissen.
        for (const i of [...this.#data.history, ...this.#data.items]) {
          const label = i.data?.label;
          if (i.source === "event" && i.subject && typeof label === "string" && !this.#names.has(i.subject)) this.#names.set(i.subject, label);
        }
      }
    } catch (e) {
      if (seq !== this.#seq) return;
      this.#error = t("ar.failed", { error: String((e as Error).message ?? e) });
    }
    this.#render();
  }

  // Anzeigenamen; fehlt ein Recht, bleiben die Kurz-IDs stehen.
  async #loadNames() {
    for (const path of ["/api/v1/nodes", "/api/v1/workflows", "/api/v1/processes"]) {
      const res = await apiFetch(path).catch(() => null);
      if (!res?.ok) continue;
      const list = await res.json().catch(() => []);
      if (!Array.isArray(list)) continue;
      for (const x of list as { id?: string; instanceId?: string; label?: string; name?: string }[]) {
        const name = x.label || x.name;
        if (!name) continue;
        if (x.id) this.#names.set(x.id, name);
        if (x.instanceId) this.#names.set(x.instanceId, name);
      }
    }
  }

  #text = (i: TLItem): { icon: string; text: string } => {
    const name = (id: string) => this.#names.get(id);
    const r: Resolvers = { node: name, workflow: name, process: name, instance: name, group: name };
    const tr = (k: string) => (t(k as never) === k ? undefined : t(k as never));
    const d = describeItem(i, r, tr, (k, p) => t(k as never, p));
    const text = d.text ?? (d.key ? t(d.key as never, d.params) : i.kind);
    const who = i.source === "log" ? name(i.subject ?? "") : undefined;
    return { icon: d.icon, text: who ? `${who}: ${text}` : text };
  };

  #render() {
    const w = windowFor(this.#req, this.#earlier, this.#later);
    const head = el("div", "display:flex;gap:8px;align-items:center;flex-wrap:wrap;margin-bottom:10px;");
    const title = el("div", "flex:1;min-width:260px;");
    const h = el("div", "", `${t("ar.title")}: ${this.#req.title || t("ar.around", { time: clock(this.#req.start) })}`);
    h.className = "omp-h1";
    title.append(h, el("div", DIM, t("ar.window", { from: stamp(w.from), to: stamp(w.to) })));
    const at = el("input");
    at.type = "datetime-local";
    at.step = "1";
    at.value = localInput(this.#req.start);
    at.setAttribute("aria-label", t("ar.at"));
    at.dataset.role = "around-at";
    const save = button(t("ar.save"), () => this.#save());
    save.disabled = !this.#data;
    head.append(
      title,
      button(t("ar.earlier"), () => (this.#earlier++, void this.#load())),
      button(t("ar.later"), () => (this.#later++, void this.#load())),
      at,
      button(t("ar.go"), () => {
        const ms = new Date(at.value).getTime();
        if (!Number.isNaN(ms)) this.open({ start: ms });
      }),
      save,
      button(t("ar.close"), () => this.remove()),
    );
    this.#body.style.cssText = "max-width:1100px;margin:0 auto;";
    this.#body.replaceChildren(head);
    if (this.#error) this.#body.append(el("div", "color:var(--omp-error);", this.#error));
    else if (!this.#data) this.#body.append(el("div", DIM, t("ar.loading")));
    else {
      if (this.#data.truncated) this.#body.append(el("div", "color:#e0a020;margin-bottom:8px;", t("ar.truncated")));
      const logSince = this.#data.logSince ? Date.parse(this.#data.logSince) : 0;
      if (logSince > w.from) this.#body.append(el("div", "color:#e0a020;margin-bottom:8px;", t("ar.logsMissing", { time: stamp(logSince) })));
      this.#body.append(this.#summary(), this.#filters(), this.#list);
      this.#renderList();
    }
  }

  #row(i: TLItem, extra = "", time = clock(Date.parse(i.at))): HTMLElement {
    const d = this.#text(i);
    const row = el("details", `border-left:3px solid ${i.severity === "info" ? "transparent" : COLOR[i.severity]};padding:3px 8px;${extra}`);
    row.dataset.role = "around-row";
    const s = el("summary", "display:flex;gap:8px;align-items:baseline;cursor:pointer;list-style:none;");
    s.append(
      el("span", DIM + "min-width:62px;", time),
      el("span", DIM + "min-width:58px;text-align:right;", offset(Date.parse(i.at), this.#req.start)),
      el("span", `min-width:16px;color:${COLOR[i.severity]};`, d.icon),
      el("span", "flex:1;word-break:break-word;", d.text),
    );
    if (i.actor && i.kind !== "marker") s.append(el("span", DIM, isMachine(i.actor) ? this.#names.get(i.actor) ?? t("ar.automatic") : i.actor));
    row.append(s);
    row.addEventListener("toggle", () => {
      if (row.open && row.childElementCount === 1) row.append(el("pre", DIM + "white-space:pre-wrap;margin:4px 0 4px 136px;", JSON.stringify(i.data ?? {}, null, 1)));
    });
    return row;
  }

  #summary(): HTMLElement {
    const data = this.#data!;
    const start = this.#req.start;
    const card = el("div", CARD);
    card.dataset.role = "around-summary";
    card.append(el("strong", "", t("ar.summary")));
    const section = (label: string, rows: HTMLElement[]) => {
      card.append(el("div", "font-weight:600;margin-top:8px;", label));
      if (!rows.length) card.append(el("div", DIM, t("ar.nothing")));
      else card.append(...rows);
    };
    const incidents = data.items.filter((i) => i.source === "incident");
    if (incidents.length) section(t("ar.incidents"), incidents.map((i) => this.#row(i)));
    const broken = problemsAt([...data.history, ...data.items], start);
    section(t("ar.broken"), broken.map((p) => this.#row(p.item, "", clock(p.since))));
    const bad = group(data.items.filter((i) => i.severity !== "info" && i.source !== "incident"), (i) => this.#text(i).text);
    section(
      t("ar.problems"),
      bad.slice(0, 20).map((g) => {
        const row = this.#row(g.item);
        if (g.count > 1) row.querySelector("summary")!.append(el("span", DIM, `× ${g.count}`));
        return row;
      }),
    );
    const changes = changesBefore(data.items.filter((i) => categoryOf(i) === "change" && !isMachine(i.actor) && !String(i.data?.path ?? "").startsWith("/api/v1/auth/")), start, start - windowFor(this.#req, this.#earlier).from);
    section(t("ar.changes"), changes.slice(0, 8).map((i) => this.#row(i)));
    return card;
  }

  #filters(): HTMLElement {
    const bar = el("div", "display:flex;gap:12px;align-items:center;flex-wrap:wrap;margin-bottom:6px;");
    bar.append(el("strong", "", t("ar.flow")));
    const box = (key: "onlyProblems" | "operate" | "logs" | "asrun", label: string) => {
      const lab = el("label", "display:inline-flex;gap:4px;align-items:center;cursor:pointer;font-size:var(--omp-font-size-sm);");
      const cb = el("input");
      cb.type = "checkbox";
      cb.checked = this.#filter[key];
      cb.addEventListener("change", () => {
        this.#filter[key] = cb.checked;
        this.#renderList();
      });
      lab.append(cb, document.createTextNode(label));
      bar.append(lab);
    };
    box("onlyProblems", t("ar.onlyProblems"));
    box("operate", t("ar.operate"));
    box("logs", t("ar.logs"));
    box("asrun", t("ar.asrunToggle"));
    const search = el("input", "min-width:200px;");
    search.type = "search";
    search.placeholder = t("ar.search");
    search.value = this.#filter.text;
    search.addEventListener("input", () => {
      this.#filter.text = search.value;
      this.#renderList();
    });
    bar.append(search, button(t("ar.jump"), () => this.#list.querySelector('[data-role="around-mark"]')?.scrollIntoView({ block: "center" })));
    return bar;
  }

  #visible(): TLItem[] {
    const f = this.#filter;
    const q = f.text.trim().toLowerCase();
    return this.#data!.items.filter((i) =>
      (!f.onlyProblems || i.severity !== "info") && (f.operate || i.source !== "audit") && (f.logs || i.source !== "log") &&
      (f.asrun || i.source !== "asrun") && (!q || `${this.#text(i).text} ${i.actor ?? ""} ${JSON.stringify(i.data ?? {})}`.toLowerCase().includes(q))
    );
  }

  #renderList() {
    const list = this.#list;
    list.style.cssText = "border:1px solid var(--omp-border);border-radius:0;";
    list.replaceChildren();
    const { start, end } = this.#req;
    const marks: { at: number; label: string }[] = [{ at: start, label: end === undefined ? t("ar.moment") : t("ar.start") }];
    if (end !== undefined) marks.push({ at: end, label: t("ar.end") });
    const mark = (m: { at: number; label: string }) => {
      const line = el("div", "padding:3px 8px;border-top:2px solid var(--omp-accent,#19d3f3);color:var(--omp-accent,#19d3f3);font-weight:600;", `${m.label} — ${clock(m.at)}`);
      line.dataset.role = "around-mark";
      return line;
    };
    const items = this.#visible();
    if (!items.length) list.append(el("div", "padding:10px;" + DIM, t("ar.empty")));
    for (const i of items) {
      const at = Date.parse(i.at);
      while (marks.length && at >= marks[0].at) list.append(mark(marks.shift()!));
      const during = end !== undefined && at >= start && at < end;
      list.append(this.#row(i, during ? "background:var(--omp-surface-raised);" : ""));
    }
    for (const m of marks) list.append(mark(m));
  }

  #save() {
    const w = windowFor(this.#req, this.#earlier, this.#later);
    const lines = [`${this.#req.title || t("ar.title")}`, t("ar.window", { from: stamp(w.from), to: stamp(w.to) }), ""];
    for (const i of this.#data!.items) {
      lines.push(`${stamp(Date.parse(i.at))}  ${offset(Date.parse(i.at), this.#req.start).padStart(8)}  ${i.severity.padEnd(5)}  ${this.#text(i).text}${i.actor ? `  [${i.actor}]` : ""}`);
    }
    const a = el("a");
    a.href = URL.createObjectURL(new Blob([lines.join("\n") + "\n"], { type: "text/plain" }));
    a.download = `omp-rueckblick-${localInput(this.#req.start).replace(/:/g, "-")}.txt`;
    a.click();
    URL.revokeObjectURL(a.href);
  }
}

customElements.define("omp-around", AroundView);

window.addEventListener("omp-open-around", (ev) => {
  let view = document.querySelector<AroundView>("omp-around");
  if (!view) {
    view = new AroundView();
    document.body.append(view);
  }
  view.open((ev as CustomEvent<AroundRequest>).detail);
});
