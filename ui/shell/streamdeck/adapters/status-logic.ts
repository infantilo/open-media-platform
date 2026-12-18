// Stream-Deck-Belegung für die Statusansichten Alarme und Health (reine Logik, ohne DOM). Beide Ansichten zeigen ihre Einträge als
// Tasten (Farbe = Schwere); links oben stehen Zusammenfassung und eine Sammelaktion, danach die Einträge, bei Bedarf seitenweise.

import type { AdapterLayout, LayoutContext } from "../adapter.ts";
import type { KeyDef } from "../render-logic.ts";
import type { AlarmState } from "../../alarms.ts";

export type StatusAction =
  | { t: "ack"; key: string; fingerprint: string }
  | { t: "ackAll" }
  | { t: "reset"; nodeId: string }
  | { t: "resetAll" }
  | { t: "open"; tab: string; adminTab?: string };

export interface StatusLayout {
  layout: AdapterLayout;
  /** Aktion je Taste [zeile][spalte]; fehlt = keine. */
  actions: (StatusAction | null)[][];
}

const short = (s: string, n = 14) => (s.length > n ? `${s.slice(0, n - 1)}…` : s);

/** Kopf (feste Tasten links oben) + Einträge auf das Raster legen; letzte Taste frei, wenn es mehrere Seiten gibt. */
function place(head: { key: KeyDef; act: StatusAction | null }[], items: { key: KeyDef; act: StatusAction | null }[], ctx: LayoutContext): StatusLayout {
  const cells = ctx.cols * ctx.rows;
  const slots = Math.max(0, cells - head.length);
  const pages = items.length > slots && cells > 1 ? Math.max(1, Math.ceil(items.length / (slots - 1))) : 1;
  const per = pages > 1 ? slots - 1 : slots;
  const page = Math.min(Math.max(0, ctx.page), pages - 1);
  const shown = items.slice(page * per, page * per + per);
  const keys: (KeyDef | null)[][] = Array.from({ length: ctx.rows }, () => Array(ctx.cols).fill(null));
  const actions: (StatusAction | null)[][] = Array.from({ length: ctx.rows }, () => Array(ctx.cols).fill(null));
  [...head, ...shown].forEach((e, i) => {
    const r = Math.floor(i / ctx.cols);
    const c = i % ctx.cols;
    if (r >= ctx.rows) return;
    keys[r][c] = e.key;
    actions[r][c] = e.act;
  });
  return { layout: { keys, pages }, actions };
}

/** Alarme: Taste 1 = Zusammenfassung, Taste 2 = alle quittieren, dann die offenen Alarme (Druck = quittieren), danach quittierte (gedimmt). */
export function layoutAlarms(alarms: AlarmState[], ctx: LayoutContext): StatusLayout {
  const open = alarms.filter((a) => !a.ack).sort((a, b) => (a.severity === b.severity ? 0 : a.severity === "critical" ? -1 : 1));
  const done = alarms.filter((a) => a.ack);
  const crit = open.some((a) => a.severity === "critical");
  const head = [
    {
      key: { label: "ALARME", sub: open.length ? `${open.length} offen` : "keine", state: open.length ? (crit ? "error" : "cue") : "off", dim: open.length === 0 } as KeyDef,
      act: null,
    },
    { key: { label: "ALLE", sub: "quittieren", state: "off", dim: open.length === 0 } as KeyDef, act: open.length ? ({ t: "ackAll" } as StatusAction) : null },
  ];
  const items = [
    ...open.map((a) => ({
      key: { label: short(a.title), sub: short(a.source, 10), state: a.severity === "critical" ? "error" : "cue" } as KeyDef,
      act: { t: "ack", key: a.key, fingerprint: a.fingerprint } as StatusAction,
    })),
    ...done.map((a) => ({ key: { label: short(a.title), sub: a.ack?.mode === "mask" ? "maskiert" : "quittiert", state: "off", dim: true } as KeyDef, act: null })),
  ];
  return place(head, items, ctx);
}

export interface HealthRow {
  nodeId: string;
  label: string;
  overallStatus: string;
}

const statusKind = (s: string): { state: KeyDef["state"]; dim: boolean } =>
  s === "Unhealthy" ? { state: "error", dim: false } : s === "PartiallyHealthy" ? { state: "cue", dim: false } : s === "Healthy" ? { state: "onair", dim: false } : { state: "off", dim: true };

/** Health: Taste 1 = Zusammenfassung, Taste 2 = alle Zähler zurücksetzen, dann ein Knoten je Taste (Druck = Zähler zurücksetzen), kranke zuerst. */
export function layoutHealth(nodes: HealthRow[], ctx: LayoutContext): StatusLayout {
  const rank = (s: string) => (s === "Unhealthy" ? 0 : s === "PartiallyHealthy" ? 1 : s === "Healthy" ? 3 : 2);
  const sorted = [...nodes].sort((a, b) => rank(a.overallStatus) - rank(b.overallStatus) || a.label.localeCompare(b.label));
  const bad = sorted.filter((n) => n.overallStatus === "Unhealthy").length;
  const part = sorted.filter((n) => n.overallStatus === "PartiallyHealthy").length;
  const head = [
    {
      key: { label: "HEALTH", sub: bad ? `${bad} gestört` : part ? `${part} teils` : nodes.length ? "alle ok" : "keine", state: bad ? "error" : part ? "cue" : nodes.length ? "onair" : "off", dim: nodes.length === 0 } as KeyDef,
      act: null,
    },
    { key: { label: "ZÄHLER", sub: "alle zurück", state: "off", dim: nodes.length === 0 } as KeyDef, act: nodes.length ? ({ t: "resetAll" } as StatusAction) : null },
  ];
  const items = sorted.map((n) => {
    const k = statusKind(n.overallStatus);
    return { key: { label: short(n.label), sub: n.overallStatus || "?", state: k.state, dim: k.dim } as KeyDef, act: { t: "reset", nodeId: n.nodeId } as StatusAction };
  });
  return place(head, items, ctx);
}

// ── Übersicht (Admin-Startseite) ─────────────────────────────────────────────────────────────────────────────────────────
export type Lvl = "ok" | "warn" | "err";
export interface OverviewData {
  alarms: { severity: string; title: string; source: string; ack?: unknown }[] | null;
  hosts: { label: string; online: boolean }[] | null;
  workflows: { name: string; status: string; disturbed?: boolean }[] | null;
  instances: { label: string; crashed?: boolean }[] | null;
  nodesBad: { label: string; health: string }[] | null;
  storage: { name: string; level: Lvl }[];
  flows: { bad: number; degraded: number } | null;
  selftest: Lvl | null;
  mcrLive: number | null;
}

const KS: Record<Lvl, KeyDef["state"]> = { ok: "onair", warn: "cue", err: "error" };
const worse = (a: Lvl, b: Lvl): Lvl => (a === "err" || b === "err" ? "err" : a === "warn" || b === "warn" ? "warn" : "ok");

/** Kacheln je Bereich (Farbe = schlechtester Zustand, Druck öffnet die Ansicht), danach die einzelnen Probleme. */
export function layoutOverview(d: OverviewData, ctx: LayoutContext): StatusLayout {
  const open = (d.alarms ?? []).filter((a) => !a.ack);
  const crit = open.filter((a) => a.severity === "critical").length;
  const offline = (d.hosts ?? []).filter((h) => !h.online);
  const wfBad = (d.workflows ?? []).filter((w) => w.status === "failed" || w.disturbed);
  const crashed = (d.instances ?? []).filter((i) => i.crashed);
  const stBad = d.storage.filter((x) => x.level !== "ok");
  const tile = (label: string, sub: string, level: Lvl | null, tab: string, adminTab?: string) => ({
    key: { label, sub, state: level ? KS[level] : "off", dim: level === null } as KeyDef,
    act: { t: "open", tab, adminTab } as StatusAction,
  });
  const alarmLvl: Lvl = crit ? "err" : open.length ? "warn" : "ok";
  const hostLvl: Lvl = offline.length ? "err" : "ok";
  const wfLvl: Lvl = wfBad.length ? "err" : "ok";
  const mediaLvl: Lvl = crashed.length ? "err" : (d.nodesBad ?? []).length ? "warn" : "ok";
  const stLvl = stBad.reduce<Lvl>((a, x) => worse(a, x.level), "ok");
  const flowLvl: Lvl = d.flows?.bad ? "err" : d.flows?.degraded ? "warn" : "ok";
  const sys: Lvl | null = d.selftest;
  const all = [alarmLvl, hostLvl, wfLvl, mediaLvl, stLvl, flowLvl, sys ?? "ok"].reduce<Lvl>(worse, "ok");
  const head = [
    { key: { label: all === "ok" ? "ALLES OK" : all === "err" ? "STÖRUNG" : "HINWEIS", sub: d.alarms === null ? "unbekannt" : `${open.length} Alarme`, state: KS[all] } as KeyDef, act: { t: "open", tab: "alarms" } as StatusAction },
  ];
  const tiles = [
    tile("ALARME", open.length ? `${crit} krit · ${open.length - crit} warn` : "keine", d.alarms === null ? null : alarmLvl, "alarms"),
    tile("HOSTS", d.hosts === null ? "?" : offline.length ? `${offline.length} offline` : `${d.hosts.length} ok`, d.hosts === null ? null : hostLvl, "hosts"),
    tile("PRODUKTION", d.workflows === null ? "?" : wfBad.length ? `${wfBad.length} gestört` : `${d.workflows.filter((w) => w.status !== "stopped").length} aktiv`, d.workflows === null ? null : wfLvl, "workflows"),
    tile("MEDIEN", d.instances === null ? "?" : crashed.length ? `${crashed.length} abgestürzt` : (d.nodesBad ?? []).length ? `${d.nodesBad!.length} auffällig` : "ok", d.instances === null ? null : mediaLvl, "health"),
    tile("SPEICHER", stBad.length ? `${stBad.length} knapp` : "ok", d.storage.length ? stLvl : null, "admin", "support"),
    tile("NETZ", d.flows === null ? "?" : d.flows.bad ? `${d.flows.bad} gestört` : d.flows.degraded ? `${d.flows.degraded} schwach` : "ok", d.flows === null ? null : flowLvl, "netflows"),
    tile("SYSTEM", sys ? (sys === "ok" ? "ok" : "Hinweise") : "?", sys, "admin", "support"),
    tile("MCR", d.mcrLive === null ? "?" : d.mcrLive ? `${d.mcrLive} live` : "ruhig", d.mcrLive === null ? null : "ok", "mod:mcr"),
  ];
  const problems = [
    ...open.map((a) => tile(short(a.title), short(a.source, 10), a.severity === "critical" ? "err" : "warn", "alarms")),
    ...offline.map((h) => tile(short(h.label), "offline", "err", "hosts")),
    ...wfBad.map((w) => tile(short(w.name), "gestört", "err", "workflows")),
    ...crashed.map((i) => tile(short(i.label), "abgestürzt", "err", "instances")),
    ...(d.nodesBad ?? []).map((n) => tile(short(n.label), short(n.health, 10), "warn", "health")),
    ...stBad.map((x) => tile(short(x.name), "knapp", x.level, "admin", "support")),
  ];
  return place(head, [...tiles, ...problems], ctx);
}
