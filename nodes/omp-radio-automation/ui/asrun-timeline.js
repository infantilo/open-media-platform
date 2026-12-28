// ui/modules/asrun-timeline/logic.ts
var TRACKS = [
  "events",
  "children",
  "warnings",
  "triggers",
  "operator"
];
function radioBars(events) {
  const out = [];
  const songs = [];
  const cut = (bar, at) => {
    if (bar.end !== void 0 && bar.end > at) bar.end = Math.max(bar.start, at);
  };
  const dropped = /* @__PURE__ */ new Set();
  let openBreak;
  for (const e of events) {
    const at = e.atUnixMs;
    if (!at) continue;
    const add = (track, label, tone, end, detail = []) => {
      const bar = {
        track,
        label,
        start: at,
        end,
        tone,
        detail
      };
      out.push(bar);
      return bar;
    };
    switch (e.event) {
      case "scheduled": {
        const sent = at - (e.leadMs ?? 0);
        for (const s of songs) {
          if (s.id !== e.id) continue;
          if (s.bar.start >= sent) dropped.add(s.bar);
          else cut(s.bar, at);
        }
        const bar = add("events", e.title || e.id || `#${(e.index ?? 0) + 1}`, "ok", e.durationMs ? at + e.durationMs : void 0, e.id && e.title ? [
          e.id
        ] : []);
        songs.push({
          bar,
          id: e.id ?? ""
        });
        break;
      }
      case "stop":
        for (const s of songs) {
          if (s.bar.start >= at) dropped.add(s.bar);
          else cut(s.bar, at);
        }
        if (openBreak) openBreak.end = Math.min(openBreak.end ?? at, at);
        openBreak = void 0;
        add("operator", "Stop", "warn");
        break;
      case "break":
        openBreak = add("children", e.label ?? "", "neutral", e.endUnixMs);
        break;
      case "break-end": {
        const open = [
          ...out
        ].reverse().find((b) => b.track === "children" && b.label === e.label);
        if (open) open.end = at;
        if (open === openBreak) openBreak = void 0;
        break;
      }
      case "cart":
        add("children", e.label || `#${(e.index ?? 0) + 1}`, "neutral");
        break;
      case "skipped":
      case "break-skipped":
      case "resent":
        add("warnings", e.text ?? e.event, e.event === "resent" ? "warn" : "bad");
        break;
      case "backtiming-result":
        add("triggers", `Backtiming ${e.residualMs ?? 0} ms`, "neutral");
        break;
      default:
        add("triggers", e.text ?? e.event, "neutral");
    }
  }
  return out.filter((b) => !dropped.has(b));
}
function dayOf(ms) {
  const d = new Date(ms);
  d.setHours(0, 0, 0, 0);
  return d.getTime();
}
function dayEnd(day) {
  return dayOf(day + 36 * 36e5);
}
function days(bars) {
  return [
    ...new Set(bars.map((b) => dayOf(b.start)))
  ].sort((a, b) => a - b);
}
function onDay(bars, day) {
  const end = dayEnd(day);
  return bars.filter((b) => b.start < end && (b.end ?? b.start) >= day).map((b) => ({
    ...b,
    start: Math.max(b.start, day),
    end: b.end === void 0 ? void 0 : Math.min(b.end, end)
  }));
}
function lanes(bars, max = 4) {
  const lane = new Array(bars.length).fill(0);
  const free = [];
  const order = bars.map((_, i) => i).sort((a, b) => bars[a].start - bars[b].start);
  for (const i of order) {
    const b = bars[i];
    let n = free.findIndex((t) => t <= b.start);
    if (n < 0) n = free.length < max ? free.length : free.indexOf(Math.min(...free));
    free[n] = b.end ?? b.start;
    lane[i] = n;
  }
  return {
    lane,
    count: Math.max(1, free.length)
  };
}
var STEPS = [
  1,
  2,
  5,
  10,
  15,
  30,
  60,
  120,
  300,
  600,
  900,
  1800,
  3600,
  7200,
  14400,
  21600,
  43200,
  86400,
  172800,
  604800,
  1209600,
  2592e3,
  7776e3,
  31536e3
].map((s) => s * 1e3);
function ticks(from, to, pxPerMs, offsetMs, minPx = 90) {
  const step = STEPS.find((s) => s * pxPerMs >= minPx) ?? STEPS[STEPS.length - 1];
  const out = [];
  for (let t = Math.ceil((from + offsetMs) / step) * step - offsetMs; t <= to && out.length < 2e3; t += step) out.push(t);
  return out;
}

// ui/modules/asrun-timeline/element.ts
var DE = document.documentElement.lang !== "en";
var LOCALE = DE ? "de-AT" : "en-GB";
var TEXT = DE ? {
  events: "Sendungen",
  children: "Einsch\xFCbe",
  warnings: "Warnungen",
  triggers: "Hinweise",
  operator: "Bedienung",
  zoomIn: "Vergr\xF6\xDFern",
  zoomOut: "Verkleinern",
  all: "Ganzer Tag",
  day: "Tag",
  end: "Zum Ende",
  around: "R\xFCckblick",
  empty: "Noch keine Eintr\xE4ge.",
  planned: "geplant",
  pick: "Eintrag anklicken f\xFCr Einzelheiten und R\xFCckblick."
} : {
  events: "Programme",
  children: "Inserts",
  warnings: "Warnings",
  triggers: "Notes",
  operator: "Operation",
  zoomIn: "Zoom in",
  zoomOut: "Zoom out",
  all: "Whole day",
  day: "Day",
  end: "Go to end",
  around: "Look back",
  empty: "No entries yet.",
  planned: "planned",
  pick: "Click an entry for details and look back."
};
var CSS = `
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
var key = (b) => `${b.groupIndex ?? 0}|${b.track}|${b.start}|${b.label}`;
var ROW = 24;
var clock = (ms) => new Date(ms).toLocaleTimeString(LOCALE);
var AsRunTimeline = class extends HTMLElement {
  #bars = [];
  #key = "";
  /** Pixel je ms; 0 = alles auf die Breite, −1 = Vorgabe (die letzte Stunde füllt die Breite). */
  #zoom = -1;
  #scroll = 0;
  /** Gewählter Tag; 0 = der neueste. */
  #day = 0;
  /** Am rechten Rand: neuen Einträgen folgen. */
  #follow = true;
  #selected = "";
  #root = this.attachShadow({
    mode: "open"
  });
  set bars(value) {
    const key2 = JSON.stringify(value);
    if (key2 === this.#key) return;
    this.#key = key2;
    this.#bars = [
      ...value
    ].sort((a, b) => a.start - b.start);
    this.#render();
  }
  connectedCallback() {
    this.#render();
  }
  #width() {
    return Math.max(300, (this.clientWidth || 900) - 100);
  }
  #render() {
    if (!this.isConnected) return;
    const make = (tag, cls = "", text = "") => {
      const e = document.createElement(tag);
      if (cls) e.className = cls;
      if (text) e.textContent = text;
      return e;
    };
    const style = make("style");
    style.textContent = CSS;
    const all = days(this.#bars);
    const day = all.includes(this.#day) ? this.#day : all[all.length - 1];
    const bars = day === void 0 ? [] : onDay(this.#bars, day).slice(-4e3);
    if (bars.length === 0) return this.#root.replaceChildren(style, make("div", "dim", TEXT.empty));
    const from = bars[0].plannedStart !== void 0 ? Math.min(bars[0].start, bars[0].plannedStart) : bars[0].start;
    const to = Math.max(from + 1e4, ...bars.map((b) => Math.max(b.end ?? b.start, b.plannedEnd ?? 0)));
    const fit = this.#width() / (to - from);
    const most = Math.max(fit, 4e5 / (to - from));
    const px = Math.min(most, this.#zoom < 0 ? Math.max(fit, this.#width() / 36e5) : this.#zoom || fit);
    const width = Math.max(this.#width(), Math.ceil((to - from) * px) + 8);
    const x = (ms) => (ms - from) * px;
    const tools = make("div", "bar");
    const tool = (label, run) => {
      const b = make("button", "", label);
      b.onclick = run;
      tools.append(b);
    };
    const zoom = (factor) => {
      const view = this.#width();
      const middle = (this.#scroll + view / 2) / px;
      this.#zoom = Math.max(fit, Math.min(most, 0.5, px * factor));
      this.#scroll = Math.max(0, middle * this.#zoom - view / 2);
      this.#follow = false;
      this.#render();
    };
    const pick = make("select");
    pick.setAttribute("aria-label", TEXT.day);
    for (const d of [
      ...all
    ].reverse()) {
      const o = make("option", "", new Date(d).toLocaleDateString(LOCALE, {
        weekday: "short",
        day: "2-digit",
        month: "2-digit",
        year: "numeric"
      }));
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
    tool(`\u2212 ${TEXT.zoomOut}`, () => zoom(0.5));
    tool(`+ ${TEXT.zoomIn}`, () => zoom(2));
    tool(TEXT.all, () => {
      this.#zoom = 0;
      this.#scroll = 0;
      this.#follow = true;
      this.#render();
    });
    tool(TEXT.end, () => {
      this.#follow = true;
      this.#render();
    });
    const names = make("div", "names");
    names.append(make("div"));
    const canvas = make("div", "canvas");
    canvas.style.width = `${width}px`;
    const axis = make("div", "axis");
    const offset = -new Date(from).getTimezoneOffset() * 6e4;
    for (const t of ticks(from, to, px, offset)) {
      const s = make("span", "", clock(t));
      s.style.left = `${x(t)}px`;
      axis.append(s);
    }
    canvas.append(axis);
    const info = make("div", "info");
    const select = (bar, element) => {
      this.#selected = key(bar);
      this.#root.querySelector(".it.sel")?.classList.remove("sel");
      element.classList.add("sel");
      const when = bar.end !== void 0 ? `${clock(bar.start)} \u2013 ${clock(bar.end)}` : clock(bar.start);
      const planned = bar.plannedStart !== void 0 ? `${TEXT.planned} ${clock(bar.plannedStart)}` : "";
      const text = make("div");
      text.append(make("div", "", [
        bar.group,
        bar.label,
        when
      ].filter(Boolean).join(" \xB7 ")), make("div", "dim", [
        planned,
        ...bar.detail
      ].filter(Boolean).join(" \xB7 ")));
      const look = make("button", "", TEXT.around);
      look.dataset.role = "as-run-around";
      look.onclick = () => window.dispatchEvent(new CustomEvent("omp-open-around", {
        detail: {
          start: bar.start,
          end: bar.end,
          title: bar.label
        }
      }));
      info.replaceChildren(text, look);
    };
    info.append(make("div", "dim", TEXT.pick));
    let again;
    const groups = [
      ...new Set(bars.map((b) => b.groupIndex ?? 0))
    ].sort((a, b) => a - b);
    for (const [group, track] of groups.flatMap((g) => TRACKS.map((t) => [
      g,
      t
    ]))) {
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
        const point = b.end === void 0;
        const it = make("button", `it ${b.tone}${point ? " point" : ""}`, point ? "" : b.label);
        it.style.left = `${x(b.start)}px`;
        it.style.top = `${lane[i] * ROW + 2}px`;
        if (!point) it.style.width = `${Math.max(7, x(b.end) - x(b.start) - 1)}px`;
        it.title = `${clock(b.start)} ${b.label}`;
        it.setAttribute("aria-label", it.title);
        it.onclick = () => select(b, it);
        row.append(it);
        if (b.plannedStart !== void 0 && b.plannedEnd !== void 0) {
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
};
if (!customElements.get("omp-asrun-timeline")) customElements.define("omp-asrun-timeline", AsRunTimeline);
export {
  radioBars
};
