// Startseite für Administratoren: auf einen Blick, was im System los ist. Nur Anzeige aus vorhandenen Schnittstellen; jede
// Karte lädt unabhängig und führt per Knopf zur zuständigen Ansicht (Ereignis `omp-open-tab`). Die Karten bleiben stehen,
// nur ihr Inhalt wird ersetzt (keine Layout-Sprünge); Höhe fest, Überlauf scrollt innerhalb der Karte.
import { dateLocale, t, tLoose } from "./i18n.ts";
import { apiFetch, connectionMonitor } from "./connection.ts";
import { fetchAlarms, isAlarmRefreshEvent, type AlarmState } from "./alarms.ts";
import { describeItem, timelineUrl, type TLItem } from "./timeline-logic.ts";
import type { Resolvers } from "./audit-logic.ts";
import { levelColor, type SelftestReport, splitChecks } from "./support-logic.ts";
import { type FlowView, ptpProblemsFirst } from "./netflows-logic.ts";
import type { PtpHost } from "./ptp-logic.ts";
import { deckSession } from "./streamdeck/session.ts";
import { layoutOverview, type OverviewData } from "./streamdeck/adapters/status-logic.ts";
import { relayout, statusAdapter } from "./streamdeck/adapters/status-adapter.ts";
import { gib, hostOnline, incidents, latestBackup, type Level, overallLevel, storageLevel } from "./overview-logic.ts";

const REFRESH_MS = 20_000;
const SLOW_EVERY = 3; // Selbsttest und Sicherungen nur jede dritte Runde
const HOUR = 3_600_000;
const DIM = "color:var(--omp-text-dim);";

interface Host {
  id: string;
  label: string;
  metrics?: { receivedAt: string; goodbye?: boolean; cpuPercent: number; memUsedBytes: number; memTotalBytes: number };
  maintenance?: unknown;
}
interface Wf { id: string; name: string; status: string; error?: string; missingRoles?: string[] }
interface Inst { id: string; label: string; crashed?: boolean; restartCount?: number }
interface GraphNode { id: string; label: string; instanceId?: string; health?: string }
interface Root { name: string; free: number; total: number; reachable: boolean }
interface McrEvent { name: string; state: string; plannedStart?: string }

function el(tag: string, css = "", text = ""): HTMLElement {
  const e = document.createElement(tag);
  if (css) e.style.cssText = css;
  if (text) e.textContent = text;
  return e;
}

// null = nicht abrufbar (Fehler, fehlendes Modul oder Recht); die Karte sagt das, statt „alles gut“ vorzutäuschen.
async function get<T>(url: string): Promise<T | null> {
  try {
    const res = await apiFetch(url);
    return res.ok ? ((await res.json()) as T) : null;
  } catch {
    return null;
  }
}

function dot(level: Level): HTMLElement {
  return el("span", `display:inline-block;width:9px;height:9px;border-radius:50%;flex:0 0 auto;background:${levelColor(level)};`);
}

function line(level: Level | null, main: string, side = "", title = ""): HTMLElement {
  const row = el("div", "display:flex;gap:8px;align-items:center;min-height:22px;");
  row.append(level ? dot(level) : el("span", "width:9px;flex:0 0 auto;"));
  const m = el("span", "flex:1 1 auto;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;", main);
  m.title = title || main;
  row.append(m);
  if (side) row.append(el("span", "flex:0 0 auto;" + DIM, side));
  return row;
}

const clock = (iso: string) => new Date(iso).toLocaleTimeString(dateLocale(), { hour: "2-digit", minute: "2-digit" });

class OverviewView extends HTMLElement {
  #timer: number | undefined;
  #debounce: number | undefined;
  #round = 0;
  #busy = false;
  #selftest: SelftestReport | null = null;
  #backups: string[] | null = null;
  #head!: HTMLElement;
  #cards = new Map<string, HTMLElement>();

  #deck: OverviewData = { alarms: null, hosts: null, workflows: null, instances: null, nodesBad: null, storage: [], flows: null, selftest: null, mcrLive: null };

  /** Stream Deck: Bereichskacheln und einzelne Probleme; Druck öffnet die zuständige Ansicht. */
  streamDeck = statusAdapter((ctx) => layoutOverview(this.#deck, ctx), (a) => {
    if (a.t === "open") this.#open(a.tab, a.adminTab);
  });

  connectedCallback() {
    deckSession.registerTab("overview", "Übersicht", this, "overview");
    this.style.cssText =
      "display:block;width:100%;height:100%;overflow-y:auto;box-sizing:border-box;padding:var(--omp-space-3);" +
      "font-family:var(--omp-font);font-size:var(--omp-font-size-sm);color:var(--omp-text);";
    this.#build();
    void this.#refresh();
    this.#timer = window.setInterval(() => {
      if (!document.hidden) void this.#refresh();
    }, REFRESH_MS);
    connectionMonitor.addEventListener("sse-message", this.#onSse);
  }

  disconnectedCallback() {
    deckSession.unregisterTab("overview");
    window.clearInterval(this.#timer);
    window.clearTimeout(this.#debounce);
    connectionMonitor.removeEventListener("sse-message", this.#onSse);
  }

  #onSse = (ev: Event) => {
    let type = "";
    try {
      type = (JSON.parse((ev as CustomEvent<string>).detail) as { type: string }).type;
    } catch {
      return;
    }
    if (!isAlarmRefreshEvent(type)) return;
    window.clearTimeout(this.#debounce);
    this.#debounce = window.setTimeout(() => void this.#refresh(), 1500);
  };

  #open(tab: string, adminTab?: string) {
    this.dispatchEvent(new CustomEvent("omp-open-tab", { bubbles: true, detail: { tab, adminTab } }));
  }

  #build() {
    this.#head = el("div", "display:flex;gap:14px;align-items:center;min-height:56px;margin-bottom:var(--omp-space-3);");
    this.#head.append(el("div", DIM, t("tl.loading")));
    const grid = el("div", "display:grid;grid-template-columns:repeat(auto-fill,minmax(340px,1fr));gap:var(--omp-space-3);");
    const card = (id: string, title: string, tab: string, adminTab?: string) => {
      const box = el("section", "display:flex;flex-direction:column;height:240px;box-sizing:border-box;padding:12px;border:1px solid var(--omp-border);border-radius:0;background:var(--omp-surface);");
      box.setAttribute("data-card", id);
      const head = el("div", "display:flex;justify-content:space-between;align-items:center;margin-bottom:8px;gap:8px;");
      head.append(el("strong", "", title));
      const btn = el("button", "font-size:var(--omp-font-size-xs);cursor:pointer;", t("ov.open"));
      btn.addEventListener("click", () => this.#open(tab, adminTab));
      head.append(btn);
      const body = el("div", "flex:1 1 auto;min-height:0;overflow-y:auto;");
      box.append(head, body);
      grid.append(box);
      this.#cards.set(id, body);
    };
    card("now", t("ov.now"), "alarms");
    card("incidents", t("ov.incidents"), "admin", "timeline");
    card("storage", t("ov.storage"), "admin", "support");
    card("hosts", t("ov.hosts"), "hosts");
    card("productions", t("ov.productions"), "workflows");
    card("media", t("ov.media"), "health");
    card("mcr", t("ov.mcr"), "mod:mcr");
    card("flows", t("nf.title"), "netflows");
    card("system", t("ov.system"), "admin", "support");
    this.replaceChildren(this.#head, grid);
  }

  #fill(id: string, rows: HTMLElement[]) {
    const body = this.#cards.get(id)!;
    const scroll = body.scrollTop;
    body.replaceChildren(...rows);
    body.scrollTop = scroll;
  }

  async #refresh() {
    if (this.#busy) return;
    this.#busy = true;
    try {
      const now = Date.now();
      const slow = this.#round++ % SLOW_EVERY === 0;
      if (slow) {
        // Selbsttest kann einige Sekunden dauern: nicht auf ihn warten, er zeichnet beim nächsten Durchlauf bzw. nach.
        void get<SelftestReport>("/api/v1/admin/selftest").then((r) => {
          this.#selftest = r;
          this.#renderSelftest();
        });
        this.#backups = await get<string[]>("/api/v1/admin/backups");
      }
      void Promise.all([get<FlowView>("/api/v1/net/flows"), get<{ hosts: PtpHost[] }>("/api/v1/net/ptp")]).then(([f, p]) => this.#renderFlows(f, p?.hosts ?? []));
      const [alarms, tl, hosts, local, wfs, insts, graph, roots, mcr, upcoming] = await Promise.all([
        fetchAlarms().catch(() => null),
        // 24 h für „noch offen“, angezeigt wird die letzte Stunde; Log-Fluten verdrängen sonst nichts, was offen ist.
        get<{ items: TLItem[]; truncated: boolean }>(timelineUrl(now - HOUR, now + 60_000, false)),
        get<Host[]>("/api/v1/hosts"),
        get<Host>("/api/v1/hosts/local"),
        get<Wf[]>("/api/v1/workflows"),
        get<Inst[]>("/api/v1/instances"),
        get<{ nodes: GraphNode[] }>("/api/v1/graph"),
        get<Root[]>("/api/v1/files/roots"),
        get<{ events: McrEvent[] }>("/api/v1/mcr/events"),
        get<{ workflowName?: string; name?: string; at: string }[]>("/api/v1/me/upcoming"),
      ]);
      this.#alarms = alarms;
      const d = this.#deck;
      d.alarms = alarms;
      d.hosts = hosts || local ? [...(local ? [local] : []), ...(hosts ?? [])].map((h) => ({ label: h.label, online: !!h.metrics && hostOnline(h.metrics.receivedAt, now) })) : null;
      d.workflows = wfs ? wfs.map((w) => ({ name: w.name, status: w.status, disturbed: !!w.missingRoles?.length })) : null;
      d.instances = insts ? insts.map((i) => ({ label: i.label, crashed: i.crashed })) : null;
      d.nodesBad = graph ? graph.nodes.filter((n) => n.health && n.health !== "ok").map((n) => ({ label: n.label, health: n.health ?? "" })) : null;
      d.mcrLive = mcr ? mcr.events.filter((e) => e.state === "live").length : null;
      this.#deckStorage();
      this.#renderHead();
      this.#renderNow();
      this.#renderIncidents(tl, now, wfs ?? [], graph?.nodes ?? []);
      this.#roots = roots;
      this.#renderStorage();
      this.#renderHosts(local ? [local, ...(hosts ?? [])] : hosts, now);
      this.#renderProductions(wfs, upcoming ?? []);
      this.#renderMedia(insts, graph?.nodes ?? null);
      this.#renderMcr(mcr?.events ?? null);
      this.#renderSelftest();
      relayout(this);
    } finally {
      this.#busy = false;
    }
  }

  #deckStorage() {
    const st = (this.#roots ?? []).map((r) => ({ name: r.name, level: (r.reachable ? storageLevel(r.free, r.total) : "err") as Level }));
    for (const c of this.#selftest?.checks ?? []) if (c.id === "shm" || c.id.startsWith("disk:")) st.push({ name: c.title, level: c.level });
    this.#deck.storage = st;
    this.#deck.selftest = this.#selftest?.level ?? null;
  }

  #alarms: AlarmState[] | null = null;
  #roots: Root[] | null = null;

  #active(): AlarmState[] {
    return (this.#alarms ?? []).filter((a) => !a.ack);
  }

  #renderHead() {
    const active = this.#active();
    const crit = active.filter((a) => a.severity === "critical").length;
    const warn = active.length - crit;
    const known = this.#alarms !== null;
    const level: Level = known ? overallLevel(crit, warn, this.#selftest?.level) : "err";
    const light = el("span", `width:40px;height:40px;border-radius:50%;flex:0 0 auto;background:${levelColor(level)};`);
    const text = el("div");
    const title = !known ? t("ov.unknown") : crit ? t("ov.head.err", { n: crit }) : level === "ok" ? t("ov.head.ok") : t("ov.head.warn");
    const hints = this.#selftest ? this.#selftest.errors + this.#selftest.warnings : 0;
    text.append(
      el("div", "font-size:20px;font-weight:700;", title),
      el("div", DIM, t("ov.head.sub", { warn, hints, time: new Date().toLocaleTimeString(dateLocale()) })),
    );
    this.#head.replaceChildren(light, text);
  }

  #renderNow() {
    if (this.#alarms === null) return this.#fill("now", [el("div", DIM, t("ov.unavailable"))]);
    const active = this.#active();
    if (!active.length) return this.#fill("now", [line("ok", t("ov.noAlarms"))]);
    this.#fill("now", active.map((a) => line(a.severity === "critical" ? "err" : "warn", `${a.title}: ${a.detail}`, a.source)));
  }

  #renderIncidents(tl: { items: TLItem[]; truncated: boolean } | null, now: number, wfs: Wf[], nodes: GraphNode[]) {
    if (!tl) return this.#fill("incidents", [el("div", DIM, t("ov.unavailable"))]);
    const r: Resolvers = {
      node: (id) => nodes.find((n) => n.id === id)?.label,
      workflow: (id) => wfs.find((w) => w.id === id)?.name,
      process: () => undefined,
      instance: (id) => nodes.find((n) => n.instanceId === id || n.id === id)?.label,
      group: () => undefined,
    };
    const rows = incidents(tl.items ?? [], now - HOUR, now).map((i) => {
      const d = describeItem(i.item, r, (k) => tLoose(k), (k, p) => tLoose(k, p));
      let text = d.text ?? (d.key ? tLoose(d.key, d.params) : i.item.kind);
      if (i.log) text = t("ov.logErrors", { n: i.count, code: i.code || "—", text: text.replace(/^\[OMP-\d{4}\]\s*/, "") });
      else if (i.count > 1) text = `${i.count}× ${text}`;
      if (i.open) text = `${t("ov.stillOpen")} ${text}`;
      return line(i.severity === "error" ? "err" : "warn", text, clock(i.item.at));
    });
    if (tl.truncated) rows.push(el("div", DIM, t("ov.truncated")));
    this.#fill("incidents", rows.length ? rows : [line("ok", t("ov.noIncidents"))]);
  }

  #renderStorage() {
    const rows: HTMLElement[] = [];
    for (const r of this.#roots ?? []) {
      if (!r.reachable) {
        rows.push(line("err", r.name, t("ov.unreachable")));
        continue;
      }
      const level = storageLevel(r.free, r.total);
      rows.push(line(level, r.name, t("ov.freeOf", { free: gib(r.free), total: gib(r.total) })));
      const bar = el("div", "height:5px;margin:0 0 6px 17px;border-radius:0;background:var(--omp-border);overflow:hidden;");
      bar.append(el("div", `height:100%;width:${r.total ? Math.round((1 - r.free / r.total) * 100) : 0}%;background:${levelColor(level)};`));
      rows.push(bar);
    }
    // System-Platte und Medien-Austauschspeicher kommen aus dem Selbsttest.
    for (const c of this.#selftest?.checks ?? []) {
      if (c.id === "shm" || c.id.startsWith("disk:")) rows.push(line(c.level, c.title, c.detail ?? "", `${c.title}: ${c.detail ?? ""}`));
    }
    this.#fill("storage", rows.length ? rows : [el("div", DIM, t("ov.unavailable"))]);
  }

  #renderHosts(hosts: Host[] | null, now: number) {
    if (!hosts) return this.#fill("hosts", [el("div", DIM, t("ov.unavailable"))]);
    this.#fill("hosts", hosts.map((h) => {
      const m = h.metrics;
      if (!m || !hostOnline(m.receivedAt, now)) return line(m && !m.goodbye ? "err" : "warn", h.label, t("ov.offline"));
      const mem = m.memTotalBytes ? Math.round((m.memUsedBytes / m.memTotalBytes) * 100) : 0;
      return line(m.cpuPercent > 90 || mem > 90 ? "warn" : "ok", h.label, `CPU ${Math.round(m.cpuPercent)} % · RAM ${mem} %`);
    }));
  }

  #renderProductions(wfs: Wf[] | null, upcoming: { workflowName?: string; name?: string; at: string }[]) {
    if (!wfs) return this.#fill("productions", [el("div", DIM, t("ov.unavailable"))]);
    const live = wfs.filter((w) => w.status !== "stopped");
    const rows = [el("div", DIM, t("ov.wfCount", { active: live.length, total: wfs.length }))];
    for (const w of live.sort((a, b) => Number(b.status === "failed") - Number(a.status === "failed"))) {
      if (w.missingRoles?.length) {
        rows.push(line("err", w.name, t("wf.disturbed"), t("wf.disturbedTip", { p0: w.missingRoles.join(", ") })));
        continue;
      }
      const level: Level = w.status === "failed" ? "err" : w.status === "started" || w.status === "running" ? "ok" : "warn";
      rows.push(line(level, w.name, tLoose(`ov.wf.${w.status}`) === `ov.wf.${w.status}` ? w.status : tLoose(`ov.wf.${w.status}`), w.error));
    }
    for (const u of upcoming.slice(0, 3)) {
      rows.push(line(null, t("ov.next", { name: u.workflowName ?? u.name ?? "" }), new Date(u.at).toLocaleString(dateLocale())));
    }
    this.#fill("productions", rows);
  }

  #renderMedia(insts: Inst[] | null, nodes: GraphNode[] | null) {
    if (!insts) return this.#fill("media", [el("div", DIM, t("ov.unavailable"))]);
    const crashed = insts.filter((i) => i.crashed);
    const bad = (nodes ?? []).filter((n) => n.health && n.health !== "ok");
    const rows = [
      line(crashed.length ? "err" : "ok", t("ov.instances"), t("ov.instCount", { running: insts.length - crashed.length, crashed: crashed.length })),
      line(nodes === null || bad.length ? "warn" : "ok", t("ov.nodes"), nodes === null ? t("ov.unavailable") : t("ov.nodeCount", { n: nodes.length, bad: bad.length })),
    ];
    for (const i of crashed) rows.push(line("err", i.label, t("ov.crashed")));
    for (const n of bad) rows.push(line("warn", n.label, n.health ?? ""));
    for (const i of insts.filter((x) => !x.crashed && x.restartCount)) rows.push(line("warn", i.label, t("ov.restarts", { n: i.restartCount })));
    this.#fill("media", rows);
  }

  #renderMcr(events: McrEvent[] | null) {
    if (!events) return this.#fill("mcr", [el("div", DIM, t("ov.unavailable"))]);
    const order = ["live", "testing", "teardown", "planned"];
    const open = events.filter((e) => order.includes(e.state))
      .sort((a, b) => order.indexOf(a.state) - order.indexOf(b.state) || (a.plannedStart ?? "").localeCompare(b.plannedStart ?? ""));
    this.#fill("mcr", open.length
      ? open.map((e) => line(e.state === "live" ? "ok" : null, e.name, `${tLoose(`ov.mcr.${e.state}`)}${e.state === "planned" && e.plannedStart ? ` ${new Date(e.plannedStart).toLocaleString(dateLocale(), { dateStyle: "short", timeStyle: "short" })}` : ""}`))
      : [el("div", DIM, t("ov.noEvents"))]);
  }

  #renderFlows(view: FlowView | null, ptp: PtpHost[]) {
    this.#deck.flows = view ? { bad: view.counts.bad, degraded: view.counts.degraded } : null;
    relayout(this);
    if (!view) return this.#fill("flows", [el("div", DIM, t("ov.unavailable"))]);
    const c = view.counts;
    const rows = [
      line(c.bad ? "err" : c.degraded ? "warn" : c.ok ? "ok" : null, t("nf.summary", { bad: c.bad, degraded: c.degraded, ok: c.ok, unmeasured: c.unmeasured })),
    ];
    if (view.unprotected) rows.push(line("warn", t("nf.unprotected", { n: view.unprotected })));
    for (const f of view.flows.filter((x) => x.state === "bad" || x.state === "degraded").slice(0, 5)) {
      rows.push(line(f.state === "bad" ? "err" : "warn", `${f.to} · ${f.toPort}`, f.path.toUpperCase(), f.message));
    }
    for (const h of ptpProblemsFirst(ptp)) {
      rows.push(line(h.state === "Locked" ? "ok" : h.state === "Disagree" ? "warn" : "err", `PTP ${h.host}`, tLoose(`ptp.state.${h.state}`)));
    }
    this.#fill("flows", rows);
  }

  // Auch nach verspätetem Selbsttest: Kopf, Speicher und Systemkarte neu.
  #renderSelftest() {
    if (!this.isConnected) return;
    this.#deckStorage();
    relayout(this);
    this.#renderHead();
    this.#renderStorage();
    const rows: HTMLElement[] = [];
    if (this.#backups) {
      const at = latestBackup(this.#backups);
      rows.push(at === null
        ? line("warn", t("ov.backup"), t("ov.backupNone"))
        : line(Date.now() - at > 48 * HOUR ? "warn" : "ok", t("ov.backup"), new Date(at).toLocaleString(dateLocale())));
    }
    if (!this.#selftest) rows.push(el("div", DIM, t("tl.loading")));
    else {
      rows.push(line(this.#selftest.level, t("ov.selftest"), this.#selftest.summary, this.#selftest.summary));
      for (const c of splitChecks(this.#selftest).problems) rows.push(line(c.level, c.title, "", `${c.title} ${c.detail ?? ""} ${c.fix ?? ""}`));
    }
    this.#fill("system", rows);
  }
}

if (!customElements.get("omp-overview-view")) customElements.define("omp-overview-view", OverviewView);
