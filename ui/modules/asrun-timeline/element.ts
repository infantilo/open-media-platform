// <omp-asrun-timeline> — Timeline eines As-Run (Fernsehen und Radio). Selbstständig (eigenes Mini-t()), damit auch Node-Bundles es
// laden können. Eigenschaft `bars`; die Auswahl bietet den Rückblick (Kap. 134) über das window-Ereignis „omp-open-around“.
import { type Bar, days, lanes, onDay, ticks, TRACKS } from "./logic.ts";

const DE = document.documentElement.lang !== "en";
const LOCALE = DE ? "de-AT" : "en-GB";
const TEXT = DE
  ? { events: "Sendungen", children: "Einschübe", warnings: "Warnungen", triggers: "Hinweise", operator: "Bedienung", zoomIn: "Vergrößern", zoomOut: "Verkleinern", all: "Ganzer Tag", day: "Tag", end: "Zum Ende", around: "Rückblick", empty: "Noch keine Einträge.", planned: "geplant", pick: "Eintrag anklicken für Einzelheiten und Rückblick." }
  : { events: "Programme", children: "Inserts", warnings: "Warnings", triggers: "Notes", operator: "Operation", zoomIn: "Zoom in", zoomOut: "Zoom out", all: "Whole day", day: "Day", end: "Go to end", around: "Look back", empty: "No entries yet.", planned: "planned", pick: "Click an entry for details and look back." };

const CSS = `
:host{display:block;font-size:12px}
.bar{display:flex;gap:6px;margin-bottom:6px}
select,button{font:inherit;color:inherit;background:var(--omp-surface-raised,#2f3339);border:1px solid var(--omp-border,#444);border-radius:0;padding:3px 10px;cursor:pointer}
.row.head{border-top-width:2px;height:22px}
.names div.head{color:var(--omp-text,#eee);font-weight:600;border-top-width:2px}
.wrap{display:flex;border:1px solid var(--omp-border,#444)}
.names{flex:0 0 96px;border-right:1px solid var(--omp-border,#444)}
.names div{box-sizing:border-box;padding:3px 6px;border-top:1px solid var(--omp-border,#444);overflow:hidden;color:var(--omp-text-dim,#999)}
.names div:first-child{border-top:0;height:20px}
.scroll{flex:1;min-width:0;overflow-x:auto;scrollbar-color:var(--omp-border,#555) transparent}
.canvas{position:relative}
.axis{height:20px;position:relative;color:var(--omp-text-dim,#999)}
.axis span{position:absolute;top:2px;padding-left:4px;border-left:1px solid var(--omp-border,#444);white-space:nowrap}
.row{position:relative;border-top:1px solid var(--omp-border,#444);box-sizing:border-box}
.it{position:absolute;height:20px;padding:0 4px;text-align:left;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;border-width:0 0 0 3px;line-height:20px;background:#3a4049}
.it.ok{border-color:#43a047}.it.warn{border-color:#f9a825}.it.bad{border-color:var(--omp-error,#e53935)}.it.neutral{border-color:#1e88e5}
.it.point{padding:0;width:7px;border-width:0;background:#1e88e5}.it.point.warn{background:#f9a825}.it.point.bad{background:var(--omp-error,#e53935)}.it.point.ok{background:#43a047}
.it.sel{outline:2px solid var(--omp-text,#eee)}
.plan{position:absolute;height:3px;background:var(--omp-text-dim,#999);opacity:.7}
.info{border:1px solid var(--omp-border,#444);border-top:0;padding:6px 10px;display:flex;gap:12px;align-items:center;justify-content:space-between;min-height:34px}
.dim{color:var(--omp-text-dim,#999)}
`;

const key = (b: Bar) => `${b.groupIndex ?? 0}|${b.track}|${b.start}|${b.label}`;
const ROW = 24;
const clock = (ms: number) => new Date(ms).toLocaleTimeString(LOCALE);

export class AsRunTimeline extends HTMLElement {
  #bars: Bar[] = [];
  #key = "";
  /** Pixel je ms; 0 = alles auf die Breite, −1 = Vorgabe (die letzte Stunde füllt die Breite). */
  #zoom = -1;
  #scroll = 0;
  /** Gewählter Tag; 0 = der neueste. */
  #day = 0;
  /** Am rechten Rand: neuen Einträgen folgen. */
  #follow = true;
  #selected = "";
  #root = this.attachShadow({ mode: "open" });

  set bars(value: Bar[]) {
    const key = JSON.stringify(value);
    if (key === this.#key) return;
    this.#key = key;
    this.#bars = [...value].sort((a, b) => a.start - b.start);
    this.#render();
  }

  connectedCallback() {
    this.#render();
  }

  #width(): number {
    return Math.max(300, (this.clientWidth || 900) - 100);
  }

  #render() {
    if (!this.isConnected) return;
    const make = <K extends keyof HTMLElementTagNameMap>(tag: K, cls = "", text = "") => {
      const e = document.createElement(tag);
      if (cls) e.className = cls;
      if (text) e.textContent = text;
      return e;
    };
    const style = make("style");
    style.textContent = CSS;
    const all = days(this.#bars);
    const day = all.includes(this.#day) ? this.#day : all[all.length - 1];
    const bars = day === undefined ? [] : onDay(this.#bars, day).slice(-4000);
    if (bars.length === 0) return this.#root.replaceChildren(style, make("div", "dim", TEXT.empty));
    const from = bars[0].plannedStart !== undefined ? Math.min(bars[0].start, bars[0].plannedStart) : bars[0].start;
    const to = Math.max(from + 10_000, ...bars.map((b) => Math.max(b.end ?? b.start, b.plannedEnd ?? 0)));
    const fit = this.#width() / (to - from);
    const most = Math.max(fit, 400_000 / (to - from));
    const px = Math.min(most, this.#zoom < 0 ? Math.max(fit, this.#width() / 3_600_000) : this.#zoom || fit);
    const width = Math.max(this.#width(), Math.ceil((to - from) * px) + 8);
    const x = (ms: number) => (ms - from) * px;

    const tools = make("div", "bar");
    const tool = (label: string, run: () => void) => {
      const b = make("button", "", label);
      b.onclick = run;
      tools.append(b);
    };
    const zoom = (factor: number) => {
      // Die Mitte des Ausschnitts bleibt stehen.
      const view = this.#width();
      const middle = (this.#scroll + view / 2) / px;
      this.#zoom = Math.max(fit, Math.min(most, 0.5, px * factor));
      this.#scroll = Math.max(0, middle * this.#zoom - view / 2);
      this.#follow = false;
      this.#render();
    };
    const pick = make("select");
    pick.setAttribute("aria-label", TEXT.day);
    for (const d of [...all].reverse()) {
      const o = make("option", "", new Date(d).toLocaleDateString(LOCALE, { weekday: "short", day: "2-digit", month: "2-digit", year: "numeric" }));
      o.value = String(d);
      pick.append(o);
    }
    pick.value = String(day);
    pick.onchange = () => {
      const chosen = Number(pick.value);
      this.#day = chosen === all[all.length - 1] ? 0 : chosen;
      this.#zoom = -1;
      this.#follow = true;
      this.#selected = "";
      this.#render();
    };
    tools.append(pick);
    tool(`− ${TEXT.zoomOut}`, () => zoom(0.5));
    tool(`+ ${TEXT.zoomIn}`, () => zoom(2));
    tool(TEXT.all, () => { this.#zoom = 0; this.#scroll = 0; this.#follow = true; this.#render(); });
    tool(TEXT.end, () => { this.#follow = true; this.#render(); });

    const names = make("div", "names");
    names.append(make("div"));
    const canvas = make("div", "canvas");
    canvas.style.width = `${width}px`;
    const axis = make("div", "axis");
    const offset = -new Date(from).getTimezoneOffset() * 60_000;
    for (const t of ticks(from, to, px, offset)) {
      const s = make("span", "", clock(t));
      s.style.left = `${x(t)}px`;
      axis.append(s);
    }
    canvas.append(axis);
    const info = make("div", "info");
    const select = (bar: Bar, element: HTMLElement) => {
      this.#selected = key(bar);
      this.#root.querySelector(".it.sel")?.classList.remove("sel");
      element.classList.add("sel");
      const when = bar.end !== undefined ? `${clock(bar.start)} – ${clock(bar.end)}` : clock(bar.start);
      const planned = bar.plannedStart !== undefined ? `${TEXT.planned} ${clock(bar.plannedStart)}` : "";
      const text = make("div");
      text.append(make("div", "", [bar.group, bar.label, when].filter(Boolean).join(" · ")), make("div", "dim", [planned, ...bar.detail].filter(Boolean).join(" · ")));
      const look = make("button", "", TEXT.around);
      look.dataset.role = "as-run-around";
      look.onclick = () => window.dispatchEvent(new CustomEvent("omp-open-around", { detail: { start: bar.start, end: bar.end, title: bar.label } }));
      info.replaceChildren(text, look);
    };
    info.append(make("div", "dim", TEXT.pick));
    let again: (() => void) | undefined;
    // Eine Gruppe je Channel (ohne Parallelansicht nur eine, ohne Kopfzeile); alle teilen sich die Zeitachse.
    const groups = [...new Set(bars.map((b) => b.groupIndex ?? 0))].sort((a, b) => a - b);
    for (const [group, track] of groups.flatMap((g) => TRACKS.map((t) => [g, t] as const))) {
      const inGroup = bars.filter((b) => (b.groupIndex ?? 0) === group);
      const own = inGroup.filter((b) => b.track === track);
      if (groups.length > 1 && track === TRACKS[0]) {
        const head = make("div", "head", inGroup[0].group ?? "");
        head.style.height = "22px";
        names.append(head);
        canvas.append(make("div", "row head"));
      }
      if (own.length === 0) continue;
      const { lane, count } = lanes(own);
      const height = count * ROW + 2;
      const name = make("div", "", TEXT[track]);
      name.style.height = `${height}px`;
      names.append(name);
      const row = make("div", "row");
      row.style.height = `${height}px`;
      own.forEach((b, i) => {
        const point = b.end === undefined;
        const it = make("button", `it ${b.tone}${point ? " point" : ""}`, point ? "" : b.label);
        it.style.left = `${x(b.start)}px`;
        it.style.top = `${lane[i] * ROW + 2}px`;
        if (!point) it.style.width = `${Math.max(7, x(b.end!) - x(b.start) - 1)}px`;
        it.title = `${clock(b.start)} ${b.label}`;
        it.setAttribute("aria-label", it.title);
        it.onclick = () => select(b, it);
        row.append(it);
        if (b.plannedStart !== undefined && b.plannedEnd !== undefined) {
          const plan = make("div", "plan");
          plan.style.cssText = `left:${x(b.plannedStart)}px;width:${Math.max(2, x(b.plannedEnd) - x(b.plannedStart) - 1)}px;top:${lane[i] * ROW + 22}px`;
          row.append(plan);
        }
        if (this.#selected === key(b)) again = () => select(b, it);
      });
      canvas.append(row);
    }
    const scroll = make("div", "scroll");
    scroll.append(canvas);
    const wrap = make("div", "wrap");
    wrap.append(names, scroll);
    this.#root.replaceChildren(style, tools, wrap, info);
    again?.();
    scroll.scrollLeft = this.#follow ? scroll.scrollWidth : this.#scroll;
    scroll.onscroll = () => {
      this.#scroll = scroll.scrollLeft;
      this.#follow = scroll.scrollLeft + scroll.clientWidth >= scroll.scrollWidth - 4;
    };
  }
}

if (!customElements.get("omp-asrun-timeline")) customElements.define("omp-asrun-timeline", AsRunTimeline);
