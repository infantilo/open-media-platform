// Analyse-Arbeitsplatz für den 2nd Level (Administration → Wartung): eine Kette, Messreihen untereinander auf einer
// gemeinsamen Zeitachse, Ereignisse als Marken. Je Diagramm eine Reihe und eine Achse; CSV je Reihe als Tabellenform.
import { visibleInterval } from "../kit/visible-interval.ts";
import { confirmDialog } from "../kit/omp-confirm.ts";
import { showToast } from "../kit/omp-toast.ts";
import { apiFetch } from "./connection.ts";
import { freezeNow } from "./freeze.ts";
import { getLang, t } from "./i18n.ts";
import {
  type AnalysisQuery,
  type Band,
  type Graph,
  type Link,
  lineTestChoices,
  links,
  defaultSelection,
  deviation,
  formatHash,
  type Frame,
  type FrameColumn,
  frameTable,
  MAX_CHARTS,
  niceMax,
  parseHash,
  type Point,
  RANGES,
  segments,
  type SeriesInfo,
  seriesKey,
  sortSeries,
  upstream,
  valueAt,
} from "./analysis-logic.ts";
import { timelineUrl, type TLItem } from "./timeline-logic.ts";

interface Node {
  id: string;
  label: string;
}
interface Why {
  severity: string;
  headline: string;
  cause: string;
  hints?: string[];
  chain?: { nodeId: string; label: string; in?: string }[];
}
interface Data extends SeriesInfo {
  step: number;
  points: Point[];
  gaps: [number, number][];
  band: Band[];
}
interface Chart {
  data: Data;
  canvas: HTMLCanvasElement;
  value: HTMLElement;
}

const DIM = "color:var(--omp-text-dim);";
const HEIGHT = 84;
const LINE = "#3987e5";

function el<K extends keyof HTMLElementTagNameMap>(tag: K, css = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (css) e.style.cssText = css;
  if (text) e.textContent = text;
  return e;
}
const clock = (s: number) => new Date(s * 1000).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit", second: "2-digit" });
const num = (v: number) => v.toLocaleString(undefined, { maximumFractionDigits: v < 10 ? 2 : 0 });

export class AnalysisPanel {
  readonly el = el("div");
  #nodes: Node[] = [];
  #q: AnalysisQuery = parseHash(location.hash) ?? { node: "", range: "15m" };
  #selected: string[] | null = null;
  #available: SeriesInfo[] = [];
  #charts: Chart[] = [];
  #events: TLItem[] = [];
  #from = 0;
  #to = 0;
  #cursor: number | null = null;
  #drag: number | null = null;
  #timer: number | undefined;
  #run = 0;

  #head = el("div");
  #summary = el("div", "margin:var(--omp-space-2) 0;");
  #odd = el("div", "margin-bottom:var(--omp-space-2);");
  #chips = el("details", "margin-bottom:var(--omp-space-2);");
  #readout = el("div", "min-height:1.5em;" + DIM);
  #plots = el("div");
  #frames = el("div", "margin-top:var(--omp-space-2);");
  #probes = el("div", "margin-bottom:var(--omp-space-2);");
  #chain: { nodeId: string; label: string }[] = [];
  #lineTest = el("details", "margin-top:var(--omp-space-2);");
  #flowNames = new Map<string, string>();

  constructor() {
    this.el.append(this.#head, this.#summary, this.#probes, this.#odd, this.#chips, this.#readout, this.#plots, this.#frames, this.#lineTest);
    this.#lineTest.addEventListener("toggle", () => this.#lineTest.open && void this.#renderLineTest());
  }

  setContext(ctx: { nodes: Node[] }) {
    this.#nodes = ctx.nodes;
  }

  /** Öffnet die Analyse für einen Node (Sprung aus Störungsfall oder „Warum?“). */
  open(node: string) {
    this.#q = { node, range: this.#q.range };
    this.#selected = null;
  }

  start() {
    this.#lineTest.replaceChildren(el("summary", "cursor:pointer;", t("ana.line")));
    this.#lineTest.open = false;
    this.#renderHead();
    void this.#load();
    if (this.#timer !== undefined) clearInterval(this.#timer);
    this.#timer = visibleInterval(() => {
      if (!this.el.isConnected) {
        clearInterval(this.#timer);
        this.#timer = undefined;
      } else if (!this.#q.zoom && this.#cursor === null) void this.#load();
    }, 10_000);
  }

  #change(q: Partial<AnalysisQuery>) {
    if (q.node !== undefined) this.#frames.replaceChildren();
    this.#q = { ...this.#q, ...q };
    history.replaceState(null, "", formatHash(this.#q));
    this.#renderHead();
    void this.#load();
  }

  #renderHead() {
    const row = el("div", "display:flex;gap:var(--omp-space-1);flex-wrap:wrap;align-items:center;");
    const select = el("select");
    select.append(new Option(t("ana.pick"), ""), ...[...this.#nodes].sort((a, b) => a.label.localeCompare(b.label)).map((n) => new Option(n.label, n.id)));
    select.value = this.#q.node;
    select.addEventListener("change", () => {
      this.#selected = null;
      this.#change({ node: select.value, zoom: undefined });
    });
    row.append(select);
    const button = (label: string, run: () => void, active = false) => {
      const b = el("button", active ? "border-color:var(--omp-accent-cyan,#19d3f3);" : "", label);
      b.type = "button";
      b.addEventListener("click", run);
      row.append(b);
    };
    for (const r of RANGES) button(r.id, () => this.#change({ range: r.id, zoom: undefined }), !this.#q.zoom && this.#q.range === r.id);
    if (this.#q.zoom) button(t("ana.unzoom"), () => this.#change({ zoom: undefined }), true);
    button(t("ana.marker"), () => void this.#marker());
    button(t("ana.freeze"), () => void this.#freeze());
    button(t("ana.frames"), () => void this.#loadFrames());
    this.#head.replaceChildren(row);
  }

  async #marker() {
    const res = await apiFetch("/api/v1/timeline/marker", { method: "POST", body: JSON.stringify({ note: "" }) }).catch(() => null);
    showToast(t(res?.ok ? "ana.markerSet" : "ana.failed"), { variant: res?.ok ? "info" : "error" });
    if (res?.ok) void this.#load();
  }

  async #freeze() {
    const meta = await freezeNow(15, "", this.#chain.map((c) => c.nodeId));
    showToast(t(meta ? "ana.frozen" : "ana.failed"), { variant: meta ? "info" : "error" });
  }

  async #json<T>(url: string): Promise<T | null> {
    const res = await apiFetch(url).catch(() => null);
    return res?.ok ? await res.json() as T : null;
  }

  async #load() {
    const run = ++this.#run;
    const node = this.#q.node;
    if (!node) {
      this.#summary.replaceChildren(el("div", DIM, t("ana.hint")));
      this.#chips.replaceChildren();
      this.#plots.replaceChildren();
      this.#charts = [];
      return;
    }
    const now = Math.floor(Date.now() / 1000);
    const [from, to] = this.#q.zoom ?? [now - RANGES.find((r) => r.id === this.#q.range)!.s, now];
    const [why, graph, list, timeline] = await Promise.all([
      this.#json<Why>(`/api/v1/nodes/${encodeURIComponent(node)}/why?lang=${getLang()}`),
      this.#json<Graph>("/api/v1/graph"),
      this.#json<SeriesInfo[]>("/api/v1/diag/series"),
      this.#json<{ items: TLItem[] }>(timelineUrl(from * 1000, to * 1000, true)),
    ]);
    // Gezeigt wird immer der ganze Weg von den Quellen her, auch wenn nichts auffällig ist.
    const chain = graph ? upstream(graph, node) : [node];
    this.#available = sortSeries(list ?? [], chain);
    const selected = this.#selected ?? defaultSelection(this.#available);
    // Geladen wird die ganze Kette (für „gleichzeitig auffällig“), gezeichnet nur die Auswahl.
    const all = await Promise.all(
      this.#available.slice(0, 60).map((s) => this.#json<Data>(`/api/v1/diag/series?subject=${encodeURIComponent(s.subject)}&metric=${s.metric}&from=${from}&to=${to}`)),
    );
    if (run !== this.#run) return; // inzwischen wurde etwas anderes gewählt
    const loaded = all.filter((d): d is Data => d !== null);
    const data = loaded.filter((d) => selected.includes(seriesKey(d))).slice(0, MAX_CHARTS);
    this.#renderOdd(loaded);
    this.#from = from;
    this.#to = to;
    // Störungen, Änderungen und Marken; Log-Zeilen würden die Achse zudecken.
    this.#events = (timeline?.items ?? []).filter((i) => i.source !== "log");
    this.#chain = chain.map((id) => ({ nodeId: id, label: graph?.nodes.find((n) => n.id === id)?.label ?? id }));
    this.#renderSummary(why, this.#chain);
    void this.#renderProbes(graph ? links(graph, chain) : []);
    this.#renderChips(selected);
    this.#renderCharts(data);
  }

  #renderSummary(why: Why | null, path: { nodeId: string; label: string }[]) {
    this.#summary.replaceChildren();
    if (!why) return;
    this.#summary.append(el("div", "font-weight:600;", why.headline), el("div", "", why.cause));
    const chain = el("div", "display:flex;flex-wrap:wrap;gap:var(--omp-space-1);align-items:center;margin-top:var(--omp-space-1);");
    for (const [i, station] of path.entries()) {
      const c: { label: string; in?: string } = why.chain?.find((x) => x.nodeId === station.nodeId) ?? station;
      if (c.in) {
        const bad = !["flowing", "idle", "unmeasured"].includes(c.in);
        chain.append(el("span", bad ? "color:var(--omp-error);" : DIM, `→ ${t(`ana.state.${c.in}` as never)} →`));
      } else if (i > 0) chain.append(el("span", DIM, "→"));
      chain.append(el("span", "border:1px solid var(--omp-border);padding:2px 8px;", c.label));
    }
    this.#summary.append(chain);
    for (const h of why.hints ?? []) this.#summary.append(el("div", "margin-top:2px;" + DIM, `${t("ana.hintLabel")}: ${h}`));
  }

  // „Was war anders?“ — die fünf Reihen der Kette mit der größten Abweichung; das ist Gleichzeitigkeit, keine Ursache.
  #renderOdd(data: Data[]) {
    this.#odd.replaceChildren();
    if (!data.some((d) => d.band.length)) {
      this.#odd.append(el("div", DIM, t("ana.noBaseline")));
      return;
    }
    const odd = data.map((d) => ({ d, score: deviation(d.points, d.band) })).filter((x) => x.score > 0).sort((a, b) => b.score - a.score).slice(0, 5);
    if (!odd.length) {
      this.#odd.append(el("div", DIM, t("ana.usual")));
      return;
    }
    this.#odd.append(el("div", "font-weight:600;", t("ana.odd")));
    for (const { d } of odd) this.#odd.append(el("div", "", `${t(`ana.metric.${d.metric}` as never)} · ${d.label}`));
  }

  // Messpunkte: ein befristeter Scope an einer Leitung der Kette.
  async #renderProbes(list: Link[]) {
    const running = await this.#json<{ instanceId: string; senderId: string; sourceLabel: string; expiresAt: string }[]>("/api/v1/diag/probes") ?? [];
    this.#probes.replaceChildren();
    const row = (text: string, label: string, run: () => void) => {
      const line = el("div", "display:flex;gap:var(--omp-space-2);align-items:center;margin-bottom:2px;");
      const b = el("button", "", label);
      b.type = "button";
      b.addEventListener("click", run);
      line.append(el("span", "", text), b);
      this.#probes.append(line);
    };
    for (const p of running) {
      const until = new Date(p.expiresAt).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
      row(t("ana.probe.running", { source: p.sourceLabel, until }), t("ana.probe.end"), () => void this.#endProbe(p.instanceId));
    }
    for (const l of list) {
      if (!running.some((p) => p.senderId === l.senderId)) row(`${l.from} → ${l.to}`, t("ana.probe.here"), () => void this.#probe(l));
    }
  }

  async #probe(l: Link) {
    // Ein Messnode liest mit: eine ungelesene Leitung wird dadurch wieder voll beliefert, der Befund ändert sich.
    const idle = l.state === "idle" || l.state === "throttled";
    if (idle && !await confirmDialog(t("ana.probe.warnIdle"), { confirmLabel: t("ana.probe.here") })) return;
    const res = await apiFetch("/api/v1/diag/probes", { method: "POST", body: JSON.stringify({ senderId: l.senderId }) }).catch(() => null);
    if (!res?.ok) showToast(t(res?.status === 409 ? "ana.probe.refused" : "ana.failed"), { variant: "error" });
    else showToast(t("ana.probe.started"), { variant: "info" });
    await this.#load();
  }

  async #endProbe(instanceId: string) {
    const res = await apiFetch(`/api/v1/diag/probes/${encodeURIComponent(instanceId)}`, { method: "DELETE" }).catch(() => null);
    if (!res?.ok) showToast(t("ana.failed"), { variant: "error" });
    await this.#load();
  }

  // Leitungsprobe vor der Sendung: Prüfsignal in freie Eingänge, Messung am Ende, danach wird alles abgebaut.
  async #renderLineTest() {
    const graph = await this.#json<Graph>("/api/v1/graph");
    const summary = this.#lineTest.firstElementChild!;
    this.#lineTest.replaceChildren(summary, el("div", DIM + "margin:var(--omp-space-1) 0;", t("ana.line.hint")));
    const { entries, exits } = graph ? lineTestChoices(graph) : { entries: [], exits: [] };
    if (!entries.length) {
      this.#lineTest.append(el("div", DIM, t("ana.line.none")));
      return;
    }
    const pick = (label: string, list: { id: string; label: string }[]) => {
      const select = el("select");
      select.append(...list.map((n) => new Option(n.label, n.id)));
      const wrap = el("label", "margin-right:var(--omp-space-2);", `${label} `);
      wrap.append(select);
      return { wrap, select };
    };
    const entry = pick(t("ana.line.entry"), entries);
    const exit = pick(t("ana.line.exit"), exits);
    const out = el("div", "margin-top:var(--omp-space-1);");
    const run = el("button", "", t("ana.line.run"));
    run.type = "button";
    run.addEventListener("click", async () => {
      if (!await confirmDialog(t("ana.line.confirm"), { confirmLabel: t("ana.line.run") })) return;
      run.disabled = true;
      out.textContent = t("ana.line.running");
      const res = await apiFetch("/api/v1/diag/linetest", { method: "POST", body: JSON.stringify({ entry: entry.select.value, exit: exit.select.value }) })
        .catch(() => null);
      run.disabled = false;
      if (!res?.ok) {
        out.textContent = `${t("ana.failed")}: ${res ? await res.text() : "?"}`;
        return;
      }
      const r = await res.json() as { arrived: boolean; state: string; avOffsetMs?: number; latencyMs?: number; samples?: number };
      out.replaceChildren(el("div", `font-weight:600;color:var(${r.arrived ? "--omp-success,#3fa45b" : "--omp-error"});`, t(r.arrived ? "ana.line.arrived" : "ana.line.lost", { state: r.state })));
      if (r.latencyMs !== undefined) out.append(el("div", "", t("ana.line.latency", { ms: num(r.latencyMs) })));
      if (r.avOffsetMs !== undefined) out.append(el("div", "", t("ana.line.offset", { ms: num(r.avOffsetMs), n: r.samples ?? 0 })));
    });
    this.#lineTest.append(entry.wrap, exit.wrap, run, out);
  }

  // Flugschreiber je Bild: einmaliger Abzug auf Knopfdruck, keine laufende Anzeige.
  async #loadFrames() {
    if (!this.#chain.length) return;
    this.#frames.replaceChildren(el("div", DIM, t("ana.frames.loading")));
    const graph = await this.#json<Graph & { nodes: { outputs: { flowId?: string; label: string }[] }[] }>("/api/v1/graph");
    for (const s of this.#available) {
      const flow = s.subject.split("/")[2];
      if (flow && s.subject.includes("/out/")) this.#flowNames.set(flow, s.label);
    }
    const columns: FrameColumn[] = [];
    for (const c of this.#chain) {
      const res = await this.#json<{ ports: { dir: "in" | "out"; flow: string; frames: Frame[] }[] }>(`/api/v1/nodes/${encodeURIComponent(c.nodeId)}/diag/frames`);
      // Nur Bilder (Länge 1): Tonblöcke zählen in Samples und passen nicht in dieselben Zeilen.
      const ports = (res?.ports ?? []).filter((p) => p.frames.length && p.frames[0][2] === 1);
      ports.sort((a, b) => a.dir.localeCompare(b.dir));
      for (const p of ports) {
        const name = ports.filter((x) => x.dir === p.dir).length > 1 ? ` ${p.flow.slice(0, 4)}` : "";
        columns.push({ label: `${graph?.nodes.find((n) => n.id === c.nodeId)?.label ?? c.label} ${t(p.dir === "in" ? "ana.frames.in" : "ana.frames.out")}${name}`, frames: p.frames });
      }
    }
    this.#renderFrames(columns);
  }

  #renderFrames(columns: FrameColumn[]) {
    this.#frames.replaceChildren(el("div", "font-weight:600;", t("ana.frames")));
    if (!columns.length) {
      this.#frames.append(el("div", DIM, t("ana.frames.none")));
      return;
    }
    const { rows, bad } = frameTable(columns);
    this.#frames.append(el("div", DIM, bad ? t("ana.frames.bad", { n: bad }) : t("ana.frames.ok")));
    const table = el("table", "border-collapse:collapse;font-variant-numeric:tabular-nums;");
    const tr = (cells: (string | [string, string])[], head = false) => {
      const row = el("tr");
      for (const c of cells) {
        const [text, css] = typeof c === "string" ? [c, ""] : c;
        row.append(el(head ? "th" : "td", `padding:1px 8px;text-align:right;border-bottom:1px solid var(--omp-border);${css}`, text));
      }
      table.append(row);
    };
    tr([t("ana.frames.index"), ...columns.map((c) => c.label)], true);
    for (const r of rows) {
      tr([String(r.index), ...r.cells.map((c): string | [string, string] => {
        if (c === null) return "";
        if (c === "missing") return [t("ana.frames.missing"), "color:var(--omp-error);"];
        if (c.outcome === 2) return [t("ana.frames.rejected"), "color:var(--omp-error);"];
        if (c.outcome === 1) return [t("ana.frames.skipped"), DIM];
        return `+${num(c.ms)} ms`;
      })]);
    }
    const scroll = el("div", "max-height:420px;overflow:auto;");
    scroll.append(table);
    this.#frames.append(scroll);
  }

  #renderChips(selected: string[]) {
    const open = this.#chips.open;
    this.#chips.replaceChildren(el("summary", "cursor:pointer;" + DIM, t("ana.pickSeries", { shown: Math.min(selected.length, MAX_CHARTS), total: this.#available.length })));
    this.#chips.open = open;
    for (const s of this.#available) {
      const key = seriesKey(s);
      const label = el("label", "display:inline-block;margin:2px var(--omp-space-2) 2px 0;");
      const box = el("input");
      box.type = "checkbox";
      box.checked = selected.includes(key);
      box.disabled = !box.checked && selected.length >= MAX_CHARTS;
      box.addEventListener("change", () => {
        this.#selected = box.checked ? [...selected, key] : selected.filter((k) => k !== key);
        void this.#load();
      });
      label.append(box, ` ${t(`ana.metric.${s.metric}` as never)} · ${s.label}`);
      this.#chips.append(label);
    }
  }

  async #csv(d: Data) {
    const res = await apiFetch(`/api/v1/diag/series?subject=${encodeURIComponent(d.subject)}&metric=${d.metric}&from=${this.#from}&to=${this.#to}&format=csv`)
      .catch(() => null);
    if (!res?.ok) return showToast(t("ana.failed"), { variant: "error" });
    const a = el("a");
    a.href = URL.createObjectURL(await res.blob());
    a.download = `omp-${d.metric}.csv`;
    a.click();
    URL.revokeObjectURL(a.href);
  }

  #renderCharts(data: Data[]) {
    this.#charts = data.map((d) => {
      const canvas = el("canvas", `display:block;width:100%;height:${HEIGHT}px;cursor:crosshair;`);
      const at = (ev: MouseEvent) => this.#from + (ev.offsetX / canvas.clientWidth) * (this.#to - this.#from);
      canvas.addEventListener("mousemove", (ev) => {
        this.#cursor = at(ev);
        this.#draw();
      });
      canvas.addEventListener("mouseleave", () => {
        this.#cursor = this.#drag = null;
        this.#draw();
      });
      canvas.addEventListener("mousedown", (ev) => this.#drag = at(ev));
      canvas.addEventListener("mouseup", (ev) => {
        const a = this.#drag, b = at(ev);
        this.#drag = null;
        // Erst ab 30 s gilt es als Ausschnitt, ein Klick zoomt nicht.
        if (a !== null && Math.abs(b - a) >= 30) this.#change({ zoom: [Math.round(Math.min(a, b)), Math.round(Math.max(a, b))] });
      });
      return { data: d, canvas, value: el("span", "font-variant-numeric:tabular-nums;") };
    });
    this.#plots.replaceChildren(...this.#charts.map((c) => {
      const box = el("div", "margin-bottom:var(--omp-space-2);border-bottom:1px solid var(--omp-border);");
      const head = el("div", "display:flex;gap:var(--omp-space-2);align-items:baseline;");
      const csv = el("button", "margin-left:auto;", "CSV");
      csv.type = "button";
      csv.addEventListener("click", () => void this.#csv(c.data));
      const unit = c.data.unit ? ` [${c.data.unit}]` : "";
      head.append(el("span", "", `${t(`ana.metric.${c.data.metric}` as never)}${unit}`), el("span", DIM, c.data.label), c.value, csv);
      box.append(head, c.canvas);
      return box;
    }));
    if (!data.length) this.#plots.replaceChildren(el("div", DIM, t("ana.noSeries")));
    this.#draw();
  }

  #draw() {
    const span = this.#to - this.#from || 1;
    const styles = getComputedStyle(this.el);
    const grid = styles.getPropertyValue("--omp-border") || "#2c2c2a";
    const dim = styles.getPropertyValue("--omp-text-dim") || "#898781";
    const bad = styles.getPropertyValue("--omp-error") || "#d03b3b";
    for (const { data, canvas, value } of this.#charts) {
      const w = canvas.clientWidth;
      if (!w) continue;
      const ratio = window.devicePixelRatio || 1;
      canvas.width = w * ratio;
      canvas.height = HEIGHT * ratio;
      const g = canvas.getContext("2d")!;
      g.scale(ratio, ratio);
      // Pegel sind negativ: feste Skala −90 … 0 dBFS.
      // Phase (Korrelation) reicht von −1 (gegenphasig) bis +1.
      const min = data.unit === "dBFS" ? -90 : data.unit === "r" ? -1 : 0;
      const max = data.unit === "dBFS" ? 0 : data.unit === "r" ? 1 : niceMax(Math.max(0, ...data.points.map((p) => p[3]), ...data.band.map((b) => b.high)), data.unit);
      const x = (s: number) => ((s - this.#from) / span) * w;
      const y = (v: number) => HEIGHT - 2 - ((v - min) / (max - min)) * (HEIGHT - 16);
      // Normalbereich der gleichen Tageszeit als ruhige Fläche hinter der Kurve.
      g.fillStyle = grid;
      g.globalAlpha = 0.5;
      for (const b of data.band) {
        const left = Math.max(0, x(b.hour));
        const right = Math.min(w, x(b.hour + 3600));
        if (right > left) g.fillRect(left, y(b.high), right - left, Math.max(1, y(b.low) - y(b.high)));
      }
      g.globalAlpha = 1;
      g.strokeStyle = grid;
      g.lineWidth = 1;
      for (const v of [min, max]) {
        g.beginPath();
        g.moveTo(0, Math.round(y(v)) + 0.5);
        g.lineTo(w, Math.round(y(v)) + 0.5);
        g.stroke();
      }
      g.fillStyle = dim;
      g.font = "11px sans-serif";
      g.fillText(num(max), 2, y(max) - 2);
      for (const e of this.#events) {
        const px = x(Date.parse(e.at) / 1000);
        g.fillStyle = e.severity === "error" ? bad : dim;
        g.fillRect(px, 0, 1, 7);
        if (e.severity === "error" || e.kind === "marker") {
          g.globalAlpha = 0.35;
          g.fillRect(px, 7, 1, HEIGHT - 7);
          g.globalAlpha = 1;
        }
      }
      g.strokeStyle = g.fillStyle = LINE;
      g.lineWidth = 2;
      g.lineJoin = "round";
      for (const part of segments(data.points, data.gaps)) {
        g.beginPath();
        part.forEach((p, i) => i ? g.lineTo(x(p[0]), y(p[1])) : g.moveTo(x(p[0]), y(p[1])));
        g.stroke();
        if (part.length === 1) g.fillRect(x(part[0][0]) - 1, y(part[0][1]) - 1, 3, 3);
      }
      const hit = this.#cursor === null ? data.points.at(-1) ?? null : valueAt(data.points, this.#cursor, data.step);
      value.textContent = hit ? num(hit[1]) + (hit[2] !== hit[3] ? ` (${num(hit[2])}–${num(hit[3])})` : "") : "–";
      if (this.#cursor !== null) {
        g.fillStyle = dim;
        g.fillRect(x(this.#cursor), 0, 1, HEIGHT);
        if (this.#drag !== null) {
          g.globalAlpha = 0.2;
          g.fillRect(x(this.#drag), 0, x(this.#cursor) - x(this.#drag), HEIGHT);
          g.globalAlpha = 1;
        }
      }
    }
    if (this.#cursor === null) {
      this.#readout.textContent = `${clock(this.#from)} – ${clock(this.#to)}`;
      return;
    }
    const near = this.#events.filter((e) => Math.abs(Date.parse(e.at) / 1000 - this.#cursor!) <= span / 150);
    this.#readout.textContent = [clock(this.#cursor), ...near.slice(0, 3).map((e) => this.#eventText(e))].join(" · ");
  }

  #eventText(e: TLItem): string {
    const label = this.#nodes.find((n) => n.id === e.subject)?.label;
    return [e.kind, label, e.actor].filter(Boolean).join(" ");
  }
}
