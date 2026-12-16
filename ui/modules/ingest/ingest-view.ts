// Tab „Aufnahmen“ (Kapitel 42): Zeitleiste geplanter Aufnahmen je Host, Kapazität **je Ressourcenart** über den Planungshorizont,
// Engpässe mit Ursache und Gegenmaßnahme (vorhergesagt ≠ tatsächlich fehlgeschlagen), Aufträge, Zeitpläne.
import { visibleInterval } from "../../kit/visible-interval.ts";
import { apiFetch, confirmDialog, dateLocale, directory, features, showToast, t as tt, whoami } from "../host.ts";
import { type Directory, type FeatureSet, groupName, hasFeature, isMine } from "../../kit/features.ts";
import { openScheduleForm } from "./schedule-form.ts";
import { planSummary } from "./audio-plan-logic.ts";
import {
  actionKey, canAbort, canCancel, clampZoom, type DragMode, dragModes, dragResult, fmtCountdown, fmtDuration, fmtInZone, fmtUtc, groupLanes, type HostView, isRunning, isTerminal, type Job, jobCountdown, layoutBars, RESOURCE_UNITS, resourceLevel, stateColor, ticks, zoomScroll,
  usageSeries, type Verdict,
} from "./ingest-logic.ts";

function el<K extends keyof HTMLElementTagNameMap>(tag: K, css = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (css) e.style.cssText = css;
  if (text) e.textContent = text;
  return e;
}

export async function api<T = Record<string, any>>(method: string, path: string, body?: unknown): Promise<{ ok: boolean; status: number; data: T }> {
  try {
    const res = await apiFetch(`/api/v1/ingest${path}`, { method, headers: body === undefined ? undefined : { "Content-Type": "application/json" }, body: body === undefined ? undefined : JSON.stringify(body) });
    let data = {} as T;
    try {
      data = await res.json();
    } catch { /* leer */ }
    return { ok: res.ok, status: res.status, data };
  } catch (e) {
    return { ok: false, status: 0, data: { error: String(e) } as unknown as T };
  }
}

export const errText = (d: Record<string, any>): string => (d.problems as string[] | undefined)?.join("\n") || String(d.error ?? "");

interface Capacity {
  from: string;
  to: string;
  hosts: HostView[];
  resources: string[];
  jobs: Job[];
  problems: { job: Job; verdicts: Verdict[] }[];
  config: { leadTimeS: number; maxStartDeviationS: number };
}

type Profiles = Record<string, { label: string }>;
const WINDOWS: [string, number][] = [["12h", 12], ["24h", 24], ["48h", 48], ["7d", 168]];

class IngestView extends HTMLElement {
  #cap: Capacity | null = null;
  #schedules: any[] = [];
  #profiles: Profiles = {};
  #isAdmin = false;
  // Funktionsrechte und Identität (Kapitel 44) — bestimmen, welche Knöpfe angeboten werden; durchgesetzt wird auf dem Server.
  #me = "";
  #feats: FeatureSet | null = null;
  #dir: Directory | null = null;
  #windowH = 24;
  // Zoom der Zeitleiste und Scrollposition überleben das regelmäßige Neuzeichnen.
  #zoom = 1;
  #scrollLeft = 0;
  #stateFilter = "";
  #timer = 0;
  #cdTimer = 0;
  #pendingRender = false;
  #dragging = false;
  #focusHooked = false;
  #loaded = false;
  #root = el("div");

  connectedCallback() {
    if (!this.#focusHooked) {
      this.#focusHooked = true;
      this.addEventListener("focusout", () => {
        if (this.#pendingRender) setTimeout(() => this.#pendingRender && void this.#refresh(), 0);
      });
    }
    // eigener Scrollbereich: nur die Ansicht scrollt, die Alarmleiste darunter bleibt stehen
    this.style.cssText = "display:block;box-sizing:border-box;width:100%;height:100%;overflow-y:auto;padding:12px 16px;";
    if (!this.#loaded) {
      this.#loaded = true;
      void this.#init();
    } else {
      this.#start();
    }
  }

  disconnectedCallback() {
    clearInterval(this.#timer);
    clearInterval(this.#cdTimer);
  }

  async #init() {
    const w = await whoami();
    this.#isAdmin = !!w.isAdmin;
    this.#me = w.username ?? "";
    [this.#feats, this.#dir] = await Promise.all([features(), directory()]);
    const c = await api("GET", "/config");
    if (c.ok) this.#profiles = (c.data.profiles ?? {}) as Profiles;
    this.replaceChildren(this.#root);
    this.#start();
    // Aufgabenliste des Arbeitsplatzes: `focus-ref` öffnet den Auftrag direkt (Kapitel 44).
    const ref = this.getAttribute("focus-ref");
    if (ref) void this.#jobDialog(ref);
  }

  // ---- Rechte (Kapitel 44) -------------------------------------------------------------------------------------------

  #can(feature: string): boolean {
    return hasFeature(this.#feats, feature);
  }

  /** Verantwortlich = persönlich oder über eine eigene Gruppe; „Fremde Aufnahmen bearbeiten“ hebt das auf. */
  #mayAct(owner?: string, ownerGroup?: string): boolean {
    return this.#can("ingest.manage_all") || isMine(this.#feats, this.#me, owner, ownerGroup);
  }

  #ownerLabel(owner?: string, ownerGroup?: string): string {
    return [owner ?? "", ownerGroup ? `${tt("ing.group")} ${groupName(this.#dir, ownerGroup)}` : ""].filter(Boolean).join(" · ");
  }

  #start() {
    clearInterval(this.#timer);
    void this.#refresh();
    this.#timer = visibleInterval(() => void this.#refresh(), 5000) as unknown as number;
    clearInterval(this.#cdTimer);
    this.#cdTimer = visibleInterval(() => this.#tickCountdowns(), 1000) as unknown as number;
  }

  /** Zähler bis Start/Ende; wird sekündlich aufgefrischt (#tickCountdowns). */
  #paintCountdown(td: HTMLElement) {
    const c = jobCountdown(td.dataset.state ?? "", td.dataset.start ?? "", td.dataset.end ?? "", Date.now());
    td.textContent = c ? `${tt(c.kind === "start" ? "ing.cd.start" : "ing.cd.end")} ${fmtCountdown(c.ms)}` : "—";
    td.style.color = c?.kind === "end" ? "var(--omp-accent, inherit)" : "";
  }

  #tickCountdowns() {
    this.#root.querySelectorAll<HTMLElement>("[data-countdown]").forEach((td) => this.#paintCountdown(td));
  }

  async #refresh() {
    if (this.#dragging) return;
    const now = new Date();
    const from = new Date(now.getTime() - 3600000);
    from.setMinutes(0, 0, 0);
    const to = new Date(from.getTime() + (this.#windowH + 1) * 3600000);
    const [cap, sch] = await Promise.all([api<Capacity>("GET", `/capacity?from=${from.toISOString()}&to=${to.toISOString()}`), api<{ schedules: any[] }>("GET", "/schedules")]);
    if (cap.ok) this.#cap = { ...cap.data, jobs: cap.data.jobs ?? [], problems: cap.data.problems ?? [], hosts: (cap.data.hosts ?? []).map((h) => ({ ...h, usage: h.usage ?? [], warnings: h.warnings ?? [] })) };
    if (sch.ok) this.#schedules = sch.data.schedules ?? [];
    // Neuzeichnen schließt ein geöffnetes Dropdown / nimmt dem Eingabefeld den Fokus → währenddessen zurückstellen
    const a = document.activeElement;
    if (a && this.#root.contains(a) && (a.tagName === "SELECT" || a.tagName === "INPUT")) {
      this.#pendingRender = true;
      return;
    }
    this.#pendingRender = false;
    this.#render();
  }

  #render() {
    const root = this.#root;
    root.replaceChildren();
    root.dataset.role = "ingest-root";
    const bar = el("div", "display:flex;flex-wrap:wrap;gap:8px;align-items:center;margin-bottom:10px;");
    bar.append(el("h2", "margin:0 12px 0 0;font-size:16px;", tt("ing.title")));
    if (this.#can("ingest.schedule.create")) {
      const add = el("button", "padding:3px 12px;", "＋ " + tt("ing.new.schedule"));
      add.className = "omp-btn-primary";
      add.dataset.role = "new-schedule";
      add.addEventListener("click", () => void this.#form(null, false));
      bar.append(add);
    }
    if (this.#can("ingest.adhoc.create")) {
      const adhoc = el("button", "padding:3px 12px;", "＋ " + tt("ing.new.adhoc"));
      adhoc.dataset.role = "new-adhoc";
      adhoc.addEventListener("click", () => void this.#form(null, true));
      bar.append(adhoc);
    }
    const win = el("select") as HTMLSelectElement;
    for (const [l, h] of WINDOWS) {
      const o = el("option", "", l);
      o.value = String(h);
      win.append(o);
    }
    win.value = String(this.#windowH);
    win.title = tt("ing.window");
    win.addEventListener("change", () => {
      this.#windowH = Number(win.value);
      void this.#refresh();
    });
    bar.append(win);
    root.append(bar);
    if (!this.#cap) {
      root.append(el("div", "color:var(--omp-text-dim);", tt("ing.loading")));
      return;
    }
    const timeline = this.#timeline();
    root.append(this.#problems(), timeline, this.#capacity(), this.#jobsTable(), this.#schedulesTable());
    this.#restoreScroll(timeline);
  }

  // ---- Engpässe / Probleme -----------------------------------------------------------------------------------------

  #problems(): HTMLElement {
    const cap = this.#cap!;
    const box = el("div", "margin-bottom:12px;display:flex;flex-direction:column;gap:6px;");
    box.dataset.role = "problems";
    const failed = cap.jobs.filter((j) => j.state === "failed");
    const late = cap.jobs.filter((j) => j.state === "waiting_for_resources");
    for (const p of cap.problems) {
      const b = el("div", "border:1px solid var(--omp-error);border-left-width:4px;border-radius:6px;padding:8px 12px;background:rgba(239,83,80,.06);");
      b.dataset.role = "problem";
      const head = el("div", "display:flex;gap:8px;align-items:baseline;flex-wrap:wrap;");
      head.append(el("span", "font-size:10px;font-weight:700;letter-spacing:.06em;color:var(--omp-error);", tt("ing.predicted")), el("b", "", p.job.name),
        el("span", "color:var(--omp-text-dim);font-size:12px;", `${fmtInZone(p.job.plannedStart, p.job.tz, dateLocale())} · ${fmtDuration(Math.round((Date.parse(p.job.plannedEnd) - Date.parse(p.job.plannedStart)) / 1000))}`));
      b.append(head);
      for (const v of p.verdicts.filter((x) => x.blocking)) b.append(this.#verdict(v));
      if (p.job.earliestStart) b.append(el("div", "font-size:12px;margin-top:4px;", tt("ing.earliest", { p0: fmtInZone(p.job.earliestStart, p.job.tz, dateLocale()) })));
      box.append(b);
    }
    for (const j of late) {
      const b = el("div", "border:1px solid var(--omp-cue);border-left-width:4px;border-radius:6px;padding:8px 12px;");
      b.append(el("span", "font-size:10px;font-weight:700;letter-spacing:.06em;color:var(--omp-cue);margin-right:8px;", tt("ing.actual")), el("b", "", j.name), el("span", "margin-left:8px;", j.error ?? tt("ing.waiting")));
      box.append(b);
    }
    for (const j of failed.slice(0, 5)) {
      const b = el("div", "border:1px solid var(--omp-error);border-left-width:4px;border-radius:6px;padding:8px 12px;");
      b.dataset.role = "failed";
      b.append(el("span", "font-size:10px;font-weight:700;letter-spacing:.06em;color:var(--omp-error);margin-right:8px;", tt("ing.failed")), el("b", "", j.name),
        el("span", "margin-left:8px;color:var(--omp-text-dim);", `${tt("ing.stage." + (j.failedStage || "unknown"))}: ${j.error ?? ""}`));
      if (j.assetId) b.append(el("span", "margin-left:8px;font-size:12px;color:var(--omp-preset);", tt("ing.kept")));
      b.addEventListener("click", () => void this.#jobDialog(j.id));
      b.style.cursor = "pointer";
      box.append(b);
    }
    if (!box.children.length) box.append(el("div", "color:var(--omp-preset);font-size:12px;", "✔ " + tt("ing.noproblems")));
    return box;
  }

  #verdict(v: Verdict): HTMLElement {
    const d = el("div", "font-size:12px;margin:3px 0 0 0;");
    d.append(el("b", "", tt("ing.v." + v.kind) + ": "), document.createTextNode(v.message));
    if (v.jobs?.length) d.append(el("span", "color:var(--omp-text-dim);", ` (${tt("ing.jobs.n", { p0: v.jobs.length })})`));
    const ak = actionKey(v);
    const act = v.action || (ak ? tt(ak) : "");
    if (act) d.append(el("div", "color:var(--omp-text-dim);margin-left:12px;", "→ " + act));
    if (v.preemptable?.length) d.append(el("div", "color:var(--omp-cue);margin-left:12px;", tt("ing.preemptable", { p0: v.preemptable.length })));
    return d;
  }

  // ---- Zeitleiste ---------------------------------------------------------------------------------------------------

  #timeline(): HTMLElement {
    const cap = this.#cap!;
    const from = Date.parse(cap.from);
    const to = Date.parse(cap.to);
    const sec = el("div", "margin-bottom:14px;");
    sec.dataset.role = "timeline";
    const hours = (to - from) / 3600000;
    this.#zoom = clampZoom(this.#zoom, hours);
    const zoom = this.#zoom;
    const head = el("div", "display:flex;align-items:center;gap:6px;margin-bottom:2px;");
    head.append(el("div", "font-weight:600;margin-right:8px;", tt("ing.timeline")));
    const zoomBtn = (role: string, text: string, title: string, disabled: boolean, run: () => void) => {
      const b = el("button", "padding:0 8px;min-width:28px;", text);
      b.dataset.role = role;
      b.title = title;
      b.disabled = disabled;
      b.addEventListener("click", run);
      return b;
    };
    head.append(
      zoomBtn("zoom-out", "−", tt("ing.zoom.out"), zoom <= 1, () => this.#setZoom(zoom / 2)),
      el("span", "font-size:11px;min-width:34px;text-align:center;font-variant-numeric:tabular-nums;", `×${Math.round(zoom)}`),
      zoomBtn("zoom-in", "+", tt("ing.zoom.in"), zoom >= hours, () => this.#setZoom(zoom * 2)),
      zoomBtn("zoom-now", tt("ing.zoom.now"), tt("ing.zoom.now.title"), zoom <= 1, () => this.#scrollToNow()),
    );
    sec.append(head);
    sec.append(el("div", "font-size:11px;color:var(--omp-text-dim);margin-bottom:6px;", tt("ing.timeline.hint")));
    const legend = el("div", "display:flex;flex-wrap:wrap;gap:4px 12px;font-size:11px;margin:0 0 6px 150px;");
    for (const st of ["scheduled", "recording", "starting", "blocked", "failed", "completed", "cancelled"]) {
      const li = el("span", "display:inline-flex;align-items:center;gap:4px;color:var(--omp-text-dim);");
      li.append(el("span", `display:inline-block;width:10px;height:10px;border-radius:2px;background:${stateColor(st)};`), document.createTextNode(tt("ing.state." + st)));
      legend.append(li);
    }
    sec.append(legend);
    // Scrollbereich: beim Zoomen wird die Zeitachse breiter, die Namensspalte bleibt links stehen.
    const scroll = el("div", "overflow-x:auto;overflow-y:hidden;scrollbar-color:var(--omp-border) transparent;");
    scroll.dataset.role = "timeline-scroll";
    const inner = el("div", `width:calc(150px + (100% - 150px) * ${zoom});`);
    const nameCss = "width:150px;flex:none;position:sticky;left:0;z-index:2;background:var(--omp-bg);";
    const axisRow = el("div", "display:flex;");
    const axis = el("div", "position:relative;flex:1;height:18px;border-bottom:1px solid var(--omp-border);");
    for (const t of ticks(from, to, zoom)) {
      const x = ((t.t - from) / (to - from)) * 100;
      const date = new Date(t.t);
      const hh = String(date.getHours()).padStart(2, "0");
      axis.append(el("span", `position:absolute;left:${x}%;transform:translateX(${x < 3 ? 0 : -50}%);white-space:nowrap;font-size:10px;color:${t.major ? "var(--omp-text)" : "var(--omp-text-dim)"};`,
        t.label === "day" || t.major ? date.toLocaleDateString(dateLocale(), { weekday: "short", day: "numeric", month: "numeric" }) : t.label === "minute" ? `${hh}:${String(date.getMinutes()).padStart(2, "0")}` : hh));
    }
    axisRow.append(el("div", nameCss), axis);
    inner.append(axisRow);
    scroll.append(inner);
    sec.append(scroll);
    scroll.addEventListener("scroll", () => (this.#scrollLeft = scroll.scrollLeft));
    // Strg/⌘ + Mausrad (auch die Zwei-Finger-Geste am Touchpad) zoomt um den Zeitpunkt unter dem Zeiger.
    scroll.addEventListener("wheel", (ev) => {
      if (!ev.ctrlKey && !ev.metaKey) return;
      ev.preventDefault();
      if (!this.#dragging && ev.deltaY) this.#setZoom(zoom * (ev.deltaY < 0 ? 2 : 0.5), ev.clientX - scroll.getBoundingClientRect().left - 150);
    }, { passive: false });
    const lanes = groupLanes(cap.jobs);
    const keys = [...cap.hosts.map((h) => h.id), "__none", "__blocked"].filter((k, i, a) => a.indexOf(k) === i);
    for (const k of keys) {
      const jobs = lanes.get(k) ?? [];
      if (!jobs.length && k.startsWith("__")) continue;
      const label = k === "__blocked" ? tt("ing.lane.blocked") : k === "__none" ? tt("ing.lane.none") : cap.hosts.find((h) => h.id === k)?.label ?? k;
      const { bars, lanes: n } = layoutBars(jobs, from, to);
      const row = el("div", "display:flex;align-items:stretch;border-bottom:1px dashed var(--omp-border);");
      row.append(el("div", `${nameCss}box-sizing:border-box;font-size:12px;padding:4px 6px 0 0;${k === "__blocked" ? "color:var(--omp-error);" : ""}`, label));
      const track = el("div", `position:relative;flex:1;height:${n * 24 + 6}px;background:${k === "__blocked" ? "repeating-linear-gradient(45deg,rgba(239,83,80,.07) 0 8px,transparent 8px 16px)" : "transparent"};`);
      for (const t of ticks(from, to, zoom)) track.append(el("div", `position:absolute;top:0;bottom:0;left:${((t.t - from) / (to - from)) * 100}%;border-left:1px solid ${t.major ? "var(--omp-border)" : "rgba(255,255,255,.04)"};`));
      for (const b of bars) track.append(this.#bar(b.job, b.left, b.width, b.lane, b.clippedLeft, b.clippedRight, from, to, track));
      const now = Date.now();
      if (now >= from && now <= to) track.append(el("div", `position:absolute;top:0;bottom:0;left:${((now - from) / (to - from)) * 100}%;border-left:2px solid var(--omp-onair);pointer-events:none;`));
      row.append(track);
      inner.append(row);
    }
    if (!cap.jobs.length) sec.append(el("div", "color:var(--omp-text-dim);padding:10px 0;", tt("ing.none")));
    return sec;
  }

  /** Zoomt um den Punkt `x` (Pixel im sichtbaren Spurbereich; ohne Angabe die Mitte). */
  #setZoom(zoom: number, x?: number) {
    const sec = this.#root.querySelector<HTMLElement>('[data-role="timeline"]');
    const scroll = sec?.querySelector<HTMLElement>('[data-role="timeline-scroll"]');
    if (!sec || !scroll || !this.#cap) return;
    const next = clampZoom(zoom, (Date.parse(this.#cap.to) - Date.parse(this.#cap.from)) / 3600000);
    if (next === this.#zoom) return;
    const view = scroll.clientWidth - 150;
    this.#scrollLeft = zoomScroll(scroll.scrollLeft, Math.max(0, x ?? view / 2), view, this.#zoom, next);
    this.#zoom = next;
    const fresh = this.#timeline();
    sec.replaceWith(fresh);
    this.#restoreScroll(fresh);
  }

  #restoreScroll(sec: HTMLElement) {
    const scroll = sec.querySelector<HTMLElement>('[data-role="timeline-scroll"]');
    if (scroll) scroll.scrollLeft = this.#scrollLeft;
  }

  /** Stellt „jetzt“ in die Mitte des sichtbaren Bereichs. */
  #scrollToNow() {
    const scroll = this.#root.querySelector<HTMLElement>('[data-role="timeline-scroll"]');
    if (!scroll || !this.#cap) return;
    const from = Date.parse(this.#cap.from);
    const at = (Date.now() - from) / (Date.parse(this.#cap.to) - from);
    const view = scroll.clientWidth - 150;
    scroll.scrollLeft = at * view * this.#zoom - view / 2;
  }

  /** Ein Balken der Zeitleiste mit Griffen (Ziehen), Zeitangabe und — bei laufender Aufnahme — „Jetzt beenden“. */
  #bar(job: Job, left: number, width: number, lane: number, clipL: boolean, clipR: boolean, from: number, to: number, track: HTMLElement): HTMLElement {
    const editable = dragModes(job.state).length > 0 && this.#can("ingest.job.control") && this.#mayAct(job.owner, job.ownerGroup);
    const modes = editable ? dragModes(job.state) : [];
    const d = el("div", `position:absolute;top:${3 + lane * 24}px;height:20px;left:${left}%;width:${width}%;background:${stateColor(job.state)};opacity:${isTerminal(job.state) ? 0.45 : 0.9};` +
      `border-radius:${clipL ? 0 : 3}px ${clipR ? 0 : 3}px ${clipR ? 0 : 3}px ${clipL ? 0 : 3}px;font-size:11px;line-height:20px;overflow:hidden;white-space:nowrap;color:#fff;cursor:${modes.includes("move") ? "grab" : "pointer"};` +
      `box-sizing:border-box;user-select:none;touch-action:none;${job.state === "blocked" ? "outline:1px dashed #fff;" : ""}`);
    d.dataset.job = job.id;
    d.dataset.state = job.state;
    const label = el("span", "padding:0 8px;pointer-events:none;");
    label.textContent = job.name;
    d.append(label);
    const tip = () => `${job.name}\n${fmtInZone(job.plannedStart, job.tz, dateLocale())} – ${fmtInZone(job.plannedEnd, job.tz, dateLocale(), false)} (${job.tz})\n${tt("ing.state." + job.state)}`;
    d.title = tip();
    let moved = false;
    d.addEventListener("click", () => {
      if (!moved) void this.#jobDialog(job.id);
      moved = false;
    });
    if (modes.includes("start")) d.append(this.#handle("left", d, job, "start", from, to, track, () => (moved = true)));
    if (modes.includes("end")) d.append(this.#handle("right", d, job, "end", from, to, track, () => (moved = true)));
    if (modes.includes("move")) d.addEventListener("pointerdown", (ev) => { if (ev.target === d || ev.target === label) this.#drag(ev, d, job, "move", from, to, track, () => (moved = true)); });
    if (canAbort(job.state) && editable) {
      const stop = el("span", "position:absolute;right:8px;top:0;padding:0 5px;cursor:pointer;background:rgba(0,0,0,.35);border-radius:3px;", "■");
      stop.dataset.role = "stop-now";
      stop.title = tt("ing.stopnow");
      stop.addEventListener("pointerdown", (e) => e.stopPropagation());
      stop.addEventListener("click", (e) => {
        e.stopPropagation();
        void this.#cancel(job);
      });
      d.append(stop);
    }
    return d;
  }

  #handle(side: "left" | "right", bar: HTMLElement, job: Job, mode: DragMode, from: number, to: number, track: HTMLElement, onMove: () => void): HTMLElement {
    const h = el("div", `position:absolute;top:0;bottom:0;${side}:0;width:7px;cursor:ew-resize;background:rgba(255,255,255,.25);`);
    h.dataset.handle = mode;
    h.addEventListener("pointerdown", (ev) => this.#drag(ev, bar, job, mode, from, to, track, onMove));
    return h;
  }

  #drag(ev: PointerEvent, bar: HTMLElement, job: Job, mode: DragMode, from: number, to: number, track: HTMLElement, onMove: () => void) {
    if (ev.button !== 0) return;
    ev.preventDefault();
    ev.stopPropagation();
    const msPerPx = (to - from) / track.getBoundingClientRect().width;
    const x0 = ev.clientX;
    const pct = (t: number) => ((t - from) / (to - from)) * 100;
    let cur = dragResult(job, mode, 0, Date.now());
    let dragging = false;
    this.#dragging = true;
    // Mauszeiger während des Ziehens (auch außerhalb des Balkens): Hand für den ganzen Balken, Pfeil links-rechts für einen Rand.
    const prevCursor = document.body.style.cursor;
    document.body.style.cursor = mode === "move" ? "grabbing" : "ew-resize";
    const move = (e: PointerEvent) => {
      if (!dragging && Math.abs(e.clientX - x0) < 4) return;
      dragging = true;
      onMove();
      cur = dragResult(job, mode, (e.clientX - x0) * msPerPx, Date.now());
      const l = Math.max(0, pct(cur.start));
      const r = Math.min(100, pct(cur.end));
      bar.style.left = `${l}%`;
      bar.style.width = `${Math.max(0.15, r - l)}%`;
      bar.title = `${fmtInZone(new Date(cur.start).toISOString(), job.tz, dateLocale())} – ${fmtInZone(new Date(cur.end).toISOString(), job.tz, dateLocale(), false)}`;
    };
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      window.removeEventListener("pointercancel", up);
      document.body.style.cursor = prevCursor;
      this.#dragging = false;
      if (!dragging) return;
      void this.#applyDrag(job, mode, cur);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
    window.addEventListener("pointercancel", up);
  }

  async #applyDrag(job: Job, mode: DragMode, r: { start: number; end: number }) {
    const unchanged = r.start === Date.parse(job.plannedStart) && r.end === Date.parse(job.plannedEnd);
    if (!unchanged) {
      const fmt = (s: string | number) => fmtInZone(new Date(s).toISOString(), job.tz, dateLocale());
      const msg = tt("ing.drag.confirm", {
        p0: job.name, p1: tt(mode === "move" ? "ing.drag.move" : mode === "start" ? "ing.drag.start" : "ing.drag.end"),
        p2: `${fmt(job.plannedStart)} – ${fmtInZone(job.plannedEnd, job.tz, dateLocale(), false)}`,
        p3: `${fmt(r.start)} – ${fmtInZone(new Date(r.end).toISOString(), job.tz, dateLocale(), false)}`, p4: fmtDuration((r.end - r.start) / 1000),
      });
      if (await confirmDialog(msg, { confirmLabel: tt("ing.drag.ok") })) {
        const res = await api<{ decision?: { admit: boolean; verdicts?: Verdict[] } }>("POST", `/jobs/${job.id}/reschedule`, {
          start: new Date(r.start).toISOString(), durationS: Math.round((r.end - r.start) / 1000), expectedRevision: job.revision,
        });
        if (!res.ok) showToast(errText(res.data) || tt("ing.err"));
        else if (res.data.decision && !res.data.decision.admit) showToast(tt("ing.drag.blocked", { p0: res.data.decision.verdicts?.[0]?.message ?? "" }));
      }
    }
    void this.#refresh();
  }

  // ---- Kapazität je Ressourcenart -------------------------------------------------------------------------------------

  #capacity(): HTMLElement {
    const cap = this.#cap!;
    const from = Date.parse(cap.from);
    const to = Date.parse(cap.to);
    const sec = el("div", "margin-bottom:14px;");
    sec.dataset.role = "capacity";
    sec.append(el("div", "font-weight:600;margin-bottom:2px;", tt("ing.capacity")), el("div", "font-size:11px;color:var(--omp-text-dim);margin-bottom:6px;", tt("ing.capacity.hint")));
    for (const h of cap.hosts) {
      const box = el("div", "border:1px solid var(--omp-border);border-radius:6px;padding:6px 10px;margin-bottom:8px;");
      const head = el("div", "display:flex;gap:10px;align-items:center;margin-bottom:4px;");
      head.append(el("b", "", h.label), el("span", `font-size:11px;color:${h.online ? "var(--omp-preset)" : "var(--omp-error)"};`, h.online ? tt("ing.host.online") : tt("ing.host.offline")));
      box.append(head);
      for (const res of cap.resources) {
        const hard = h.hard[res];
        if (!hard) continue;
        const { points, peak } = usageSeries(h, res, from, to);
        const level = resourceLevel(h, res, peak);
        const row = el("div", "display:flex;align-items:center;gap:8px;font-size:12px;");
        row.dataset.resource = res;
        row.dataset.level = level;
        row.append(el("div", "width:140px;flex:none;", tt("ing.res." + res)));
        const W = 600;
        const H = 18;
        const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
        svg.setAttribute("viewBox", `0 0 ${W} ${H}`);
        svg.setAttribute("preserveAspectRatio", "none");
        svg.style.cssText = "flex:1;height:18px;background:var(--omp-surface);border-radius:2px;";
        const col = level === "hard" ? "#ef5350" : level === "soft" ? "#fb8c00" : "#2f8cff";
        for (const p of points) {
          if (p.use <= 0) continue;
          const r = document.createElementNS("http://www.w3.org/2000/svg", "rect");
          const h2 = Math.min(1, p.use / hard) * H;
          r.setAttribute("x", String((p.x0 / 100) * W));
          r.setAttribute("width", String(Math.max(0.5, ((p.x1 - p.x0) / 100) * W)));
          r.setAttribute("y", String(H - h2));
          r.setAttribute("height", String(h2));
          r.setAttribute("fill", col);
          r.setAttribute("opacity", "0.8");
          svg.append(r);
        }
        if (h.softFraction > 0) {
          const l = document.createElementNS("http://www.w3.org/2000/svg", "line");
          l.setAttribute("x1", "0");
          l.setAttribute("x2", String(W));
          l.setAttribute("y1", String(H - h.softFraction * H));
          l.setAttribute("y2", String(H - h.softFraction * H));
          l.setAttribute("stroke", "#fb8c00");
          l.setAttribute("stroke-dasharray", "4 3");
          l.setAttribute("stroke-width", "0.8");
          svg.append(l);
        }
        row.append(svg);
        const unit = RESOURCE_UNITS[res] ?? "";
        row.append(el("div", `width:150px;flex:none;text-align:right;font-family:var(--omp-font-mono);color:${level === "ok" ? "var(--omp-text-dim)" : col};`, `${tt("ing.peak")} ${Math.round(peak * 10) / 10} / ${Math.round(hard * 10) / 10} ${unit}`.trim()));
        box.append(row);
      }
      for (const w of h.warnings.slice(0, 3)) box.append(el("div", "font-size:11px;color:var(--omp-cue);margin-top:2px;", `▲ ${tt("ing.predicted")}: ${w.message}`));
      sec.append(box);
    }
    return sec;
  }

  // ---- Aufträge ------------------------------------------------------------------------------------------------------

  #jobsTable(): HTMLElement {
    const sec = el("div", "margin-bottom:14px;");
    sec.dataset.role = "jobs";
    const head = el("div", "display:flex;gap:8px;align-items:center;margin-bottom:4px;");
    head.append(el("div", "font-weight:600;", tt("ing.jobs")));
    const f = el("select") as HTMLSelectElement;
    for (const [v, k] of [["", "ing.f.all"], ["mine", "ing.f.mine"], ["active", "ing.f.active"], ["upcoming", "ing.f.upcoming"], ["problem", "ing.f.problem"], ["done", "ing.f.done"]]) {
      const o = el("option", "", tt(k));
      o.value = v;
      f.append(o);
    }
    f.value = this.#stateFilter;
    f.addEventListener("change", () => {
      this.#stateFilter = f.value;
      this.#render();
    });
    head.append(f);
    sec.append(head);
    const match = (j: Job): boolean => {
      switch (this.#stateFilter) {
        case "mine":
          return isMine(this.#feats, this.#me, j.owner, j.ownerGroup);
        case "active":
          return isRunning(j.state);
        case "upcoming":
          return j.state === "scheduled" || j.state === "waiting_for_resources";
        case "problem":
          return j.state === "blocked" || j.state === "failed" || j.state === "waiting_for_resources";
        case "done":
          return j.state === "completed" || j.state === "cancelled";
        default:
          return true;
      }
    };
    const jobs = this.#cap!.jobs.filter(match);
    const tb = el("table", "width:100%;border-collapse:collapse;font-size:12px;");
    const hr = el("tr", "text-align:left;color:var(--omp-text-dim);font-size:10px;text-transform:uppercase;letter-spacing:.05em;");
    for (const k of ["ing.col.name", "ing.col.when", "ing.col.countdown", "ing.col.dur", "ing.col.source", "ing.col.owner", "ing.col.state", "ing.col.host", "ing.col.dev", ""]) hr.append(el("th", "padding:3px 6px;font-weight:500;", k ? tt(k) : ""));
    tb.append(hr);
    for (const j of jobs.slice(0, 200)) {
      const tr = el("tr", "border-top:1px solid var(--omp-border);cursor:pointer;");
      tr.dataset.job = j.id;
      tr.addEventListener("click", () => void this.#jobDialog(j.id));
      const dur = Math.round((Date.parse(j.plannedEnd) - Date.parse(j.plannedStart)) / 1000);
      const dot = el("span", `display:inline-block;width:8px;height:8px;border-radius:50%;background:${stateColor(j.state)};margin-right:6px;`);
      const st = el("td", "padding:4px 6px;white-space:nowrap;");
      st.append(dot, document.createTextNode(tt("ing.state." + j.state)));
      // Beginn: Lokalzeit des Browsers, darunter die UTC-Zeit des Servers
      const whenCell = el("td", "padding:4px 6px;white-space:nowrap;");
      whenCell.append(el("div", "", new Date(j.plannedStart).toLocaleString(dateLocale(), { dateStyle: "short", timeStyle: "short" })), el("div", "font-size:10px;color:var(--omp-text-dim);", fmtUtc(j.plannedStart)));
      const cdCell = el("td", "padding:4px 6px;white-space:nowrap;font-variant-numeric:tabular-nums;");
      cdCell.dataset.countdown = "1";
      cdCell.dataset.state = j.state;
      cdCell.dataset.start = j.plannedStart;
      cdCell.dataset.end = j.plannedEnd;
      this.#paintCountdown(cdCell);
      const cells: (string | HTMLElement)[] = [
        j.name + (j.shifted ? " ⏱" : "") + (j.ambiguous ? " ⏱" : ""),
        whenCell,
        cdCell,
        fmtDuration(dur),
        j.source.label || j.source.instanceId || "—",
        this.#ownerLabel(j.owner, j.ownerGroup) || "—",
        st,
        j.hostId || "—",
        j.startDeviationMs !== undefined ? `${(j.startDeviationMs / 1000).toFixed(1)} s` : "—",
      ];
      cells.forEach((c, i) => {
        if (c instanceof HTMLElement) tr.append(c);
        else {
          const td = el("td", "padding:4px 6px;", c);
          if (i === 0 && (j.shifted || j.ambiguous)) td.title = tt(j.shifted ? "ing.dst.shifted" : "ing.dst.ambiguous");
          tr.append(td);
        }
      });
      const act = el("td", "padding:4px 6px;text-align:right;white-space:nowrap;");
      if ((canCancel(j.state) || canAbort(j.state)) && this.#can("ingest.job.control") && this.#mayAct(j.owner, j.ownerGroup)) {
        const b = el("button", "padding:1px 8px;", canAbort(j.state) ? tt("ing.abort") : tt("ing.cancel"));
        b.dataset.role = "job-cancel";
        b.addEventListener("click", (e) => {
          e.stopPropagation();
          void this.#cancel(j);
        });
        act.append(b);
      }
      tr.append(act);
      tb.append(tr);
    }
    sec.append(tb);
    if (!jobs.length) sec.append(el("div", "color:var(--omp-text-dim);padding:8px 0;", tt("ing.none")));
    return sec;
  }

  async #cancel(j: Job) {
    const abort = canAbort(j.state);
    if (!(await confirmDialog(tt(abort ? "ing.abort.confirm" : "ing.cancel.confirm", { p0: j.name }), { confirmLabel: tt(abort ? "ing.abort" : "ing.cancel") }))) return;
    const r = await api("POST", `/jobs/${j.id}/cancel`, { abort });
    showToast(r.ok ? tt("ing.cancelled") : errText(r.data) || tt("ing.err"));
    void this.#refresh();
  }

  // ---- Zeitpläne -----------------------------------------------------------------------------------------------------

  #schedulesTable(): HTMLElement {
    const sec = el("div");
    sec.dataset.role = "schedules";
    sec.append(el("div", "font-weight:600;margin-bottom:4px;", tt("ing.schedules")));
    if (!this.#schedules.length) {
      sec.append(el("div", "color:var(--omp-text-dim);", tt("ing.schedules.none")));
      return sec;
    }
    const tb = el("table", "width:100%;border-collapse:collapse;font-size:12px;");
    const hr = el("tr", "text-align:left;color:var(--omp-text-dim);font-size:10px;text-transform:uppercase;");
    for (const k of ["ing.col.name", "ing.col.rule", "ing.col.source", "ing.col.profile", "ing.col.prio", "ing.col.owner", ""]) hr.append(el("th", "padding:3px 6px;font-weight:500;", k ? tt(k) : ""));
    tb.append(hr);
    for (const s of this.#schedules) {
      const tr = el("tr", "border-top:1px solid var(--omp-border);");
      tr.dataset.schedule = s.id;
      const rec = s.spec.recurrence?.freq ? tt("ing.freq." + s.spec.recurrence.freq) : tt("ing.freq.once");
      const rule = `${s.spec.startLocal.replace("T", " ")} ${s.spec.tz} · ${fmtDuration(s.spec.durationS)} · ${rec}`;
      for (const c of [s.name, rule, s.source.label || s.source.instanceId, this.#profiles[s.profileId]?.label ?? s.profileId, String(s.priority), this.#ownerLabel(s.owner, s.ownerGroup) || "—"]) tr.append(el("td", "padding:4px 6px;", c));
      const act = el("td", "padding:4px 6px;text-align:right;white-space:nowrap;");
      if (!this.#can("ingest.schedule.edit") || !this.#mayAct(s.owner, s.ownerGroup)) {
        tr.append(act);
        tb.append(tr);
        continue;
      }
      const edit = el("button", "padding:1px 8px;margin-right:4px;", tt("ing.edit"));
      edit.dataset.role = "schedule-edit";
      edit.addEventListener("click", () => void this.#form(s, false));
      const del = el("button", "padding:1px 8px;", tt("ing.delete"));
      del.addEventListener("click", async () => {
        if (!(await confirmDialog(tt("ing.delete.confirm", { p0: s.name }), { confirmLabel: tt("ing.delete") }))) return;
        const r = await api("DELETE", `/schedules/${s.id}`);
        showToast(r.ok ? tt("ing.deleted") : errText(r.data) || tt("ing.err"));
        void this.#refresh();
      });
      act.append(edit, del);
      tr.append(act);
      tb.append(tr);
    }
    sec.append(tb);
    return sec;
  }

  async #form(existing: any | null, adhoc: boolean) {
    const [src, cfg] = await Promise.all([api<{ sources: any[] }>("GET", "/sources"), api("GET", "/config")]);
    openScheduleForm({
      sources: src.data.sources ?? [],
      profiles: cfg.data.profiles ?? {},
      hosts: (this.#cap?.hosts ?? []).map((h) => ({ id: h.id, label: h.label })),
      existing,
      adhoc,
      profileExt: Object.fromEntries(Object.entries((cfg.data.profiles ?? {}) as Record<string, { ext?: string }>).map(([id, p]) => [id, p.ext ?? ".mxf"])),
      call: api,
      done: () => void this.#refresh(),
      canAssign: this.#can("ingest.assign") || this.#can("ingest.manage_all"),
      directory: this.#dir,
    });
  }

  async #jobDialog(id: string) {
    const r = await api<{ job: Job; events: any[] }>("GET", `/jobs/${id}`);
    if (!r.ok) return;
    const j = r.data.job;
    const overlay = el("div");
    overlay.className = "omp-modal-overlay";
    overlay.style.zIndex = "3000";
    const m = el("div", "max-width:720px;max-height:86vh;overflow:auto;");
    m.className = "omp-modal";
    m.dataset.role = "job-dialog";
    const h1 = el("div", "margin-bottom:6px;", j.name);
    h1.className = "omp-h1";
    m.append(h1);
    const kv = el("div", "display:grid;grid-template-columns:max-content 1fr;gap:2px 12px;font-size:12px;margin-bottom:8px;");
    const row = (k: string, v: string) => kv.append(el("span", "color:var(--omp-text-dim);", k), el("span", "", v));
    row(tt("ing.col.state"), tt("ing.state." + j.state));
    row(tt("ing.col.when"), `${fmtInZone(j.plannedStart, j.tz, dateLocale())} – ${fmtInZone(j.plannedEnd, j.tz, dateLocale(), false)} (${j.tz})`);
    const loc = (iso: string, withDate: boolean) => new Date(iso).toLocaleString(dateLocale(), withDate ? { dateStyle: "short", timeStyle: "short" } : { timeStyle: "short" });
    row(tt("ing.when.local"), `${loc(j.plannedStart, true)} – ${loc(j.plannedEnd, false)}`);
    row(tt("ing.when.utc"), `${fmtUtc(j.plannedStart)} – ${fmtUtc(j.plannedEnd, false)}`);
    row(tt("ing.col.source"), j.source.label || j.source.instanceId || "—");
    row(tt("ing.col.host"), j.hostId || "—");
    row(tt("ing.col.owner"), this.#ownerLabel(j.owner, j.ownerGroup) || "—");
    const ap = planSummary((j as { audio?: { inputs?: unknown[]; channels?: unknown[] } }).audio);
    if (ap) row(tt("ing.ap.title"), tt("ing.ap.summary", { n: ap.channels, s: ap.sources }));
    row(tt("ing.attempt"), `${j.attempt} / ${j.maxAttempts}`);
    if (j.filePath) row(tt("ing.file"), j.filePath);
    if (j.assetId) row(tt("ing.asset"), j.assetId);
    if (j.error) row(tt("ing.error"), `${tt("ing.stage." + (j.failedStage || "unknown"))}: ${j.error}`);
    m.append(kv);
    for (const v of j.verdicts ?? []) if (v.blocking || v.kind === "soft_capacity_warning" || v.kind === "uncertain_estimate") m.append(this.#verdict(v));
    m.append(el("div", "font-weight:600;margin:8px 0 2px;", tt("ing.history")));
    for (const e of r.data.events) {
      const line = el("div", "font-size:12px;display:flex;gap:10px;");
      m.append(line);
      line.append(
        el("span", "color:var(--omp-text-dim);min-width:140px;", new Date(e.at).toLocaleString(dateLocale())),
        el("b", "min-width:150px;", e.toState && e.toState !== e.fromState ? `${e.fromState ? tt("ing.state." + e.fromState) : "·"} → ${tt("ing.state." + e.toState)}` : ""),
        el("span", "", e.message),
      );
    }
    const row2 = el("div", "display:flex;gap:8px;justify-content:flex-end;margin-top:12px;");
    const close = el("button", "", tt("ing.close"));
    close.addEventListener("click", () => overlay.remove());
    if ((j.state === "blocked" || j.state === "scheduled") && this.#can("ingest.job.control") && this.#mayAct(j.owner, j.ownerGroup)) {
      const re = el("button", "", tt("ing.readmit"));
      re.addEventListener("click", async () => {
        const x = await api<{ decision: { admit: boolean } }>("POST", `/jobs/${j.id}/readmit`);
        showToast(x.ok ? (x.data.decision.admit ? tt("ing.admitted") : tt("ing.stillblocked")) : errText(x.data) || tt("ing.err"));
        overlay.remove();
        void this.#refresh();
      });
      row2.append(re);
    }
    if (j.assetId) {
      const open = el("button", "", tt("ing.open.asset"));
      open.addEventListener("click", () => {
        overlay.remove();
        const tab = [...document.querySelectorAll("button")].find((b) => /^(Eingang|Intake)/.test(b.textContent?.trim() ?? ""));
        // Engineering: Tab „Eingang“; Arbeitsplatz ohne Tab-Leiste: Kachel „Eingang“ mit der Datei öffnen
        if (tab) tab.click();
        else if (j.assetId) location.href = `/?tile=${encodeURIComponent("review:intake")}&ref=${encodeURIComponent(j.assetId)}`;
      });
      row2.append(open);
    }
    row2.append(close);
    m.append(row2);
    overlay.addEventListener("keydown", (e) => e.key === "Escape" && overlay.remove());
    overlay.addEventListener("click", (e) => e.target === overlay && overlay.remove());
    overlay.append(m);
    document.body.append(overlay);
  }
}

if (!customElements.get("omp-ingest-view")) customElements.define("omp-ingest-view", IngestView);
