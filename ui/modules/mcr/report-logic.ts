// Abschlussbericht je Event: reine Darstellung als HTML (für Dialog und gespeicherte Datei). Alle Werte werden maskiert.
import { checkLabel } from "./wall-logic.ts";

export interface Report {
  name: string; state: string; owner?: string; plannedStart?: string; plannedEnd?: string;
  testStart?: string; liveStart?: string; end?: string; testSeconds: number; liveSeconds: number;
  lines: { name: string; kind: string }[];
  alarms: { line: string; kind: string; count: number; seconds: number; unacked: number; stillOpen: number }[];
  alarmList: { lineName: string; kind: string; startedAt: string; durationSec: number; ackedBy?: string; endedAt?: string }[];
  history: { occurredAt: string; actor: string; action: string; details?: Record<string, unknown> }[];
  truncated?: boolean; createdAt: string;
}

type T = (key: string, p?: Record<string, string | number>) => string;

export const esc = (v: unknown): string => String(v ?? "").replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);

export function duration(seconds: number): string {
  const s = Math.max(0, Math.round(seconds));
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60);
  return h ? `${h} h ${m} min` : m ? `${m} min ${s % 60} s` : `${s} s`;
}

const ACTIONS = ["event.create", "event.update", "event.transition", "event.delete", "event.members", "line.avsync", "line.measure", "alarm.ack", "alarmpip.lock"];

export function actionText(h: Report["history"][number], t: T): string {
  const name = ACTIONS.includes(h.action) ? t(`mcr.rep.a.${h.action}`) : h.action;
  const d = h.details ?? {};
  if (h.action === "event.transition") return `${name}: ${t(`mcr.state.${d.from}`)} → ${t(`mcr.state.${d.to}`)}`;
  if (h.action === "alarm.ack") return `${name}: ${checkLabel(String(d.kind ?? ""), t)}`;
  return name;
}

export function reportHtml(r: Report, t: T, locale: string): string {
  const at = (v?: string) => (v ? new Date(v).toLocaleString(locale, { dateStyle: "medium", timeStyle: "medium" }) : "–");
  const table = (head: string[], rows: string[][], empty: string) =>
    rows.length
      ? `<table><thead><tr>${head.map((x) => `<th>${esc(x)}</th>`).join("")}</tr></thead><tbody>${rows.map((row) => `<tr>${row.map((x) => `<td>${esc(x)}</td>`).join("")}</tr>`).join("")}</tbody></table>`
      : `<p>${esc(empty)}</p>`;
  const facts: [string, string][] = [
    [t("mcr.rep.state"), t(`mcr.state.${r.state}`)],
    [t("mcr.owner"), r.owner || "–"],
    [t("mcr.rep.planned"), r.plannedStart || r.plannedEnd ? `${at(r.plannedStart)} – ${at(r.plannedEnd)}` : "–"],
    [t("mcr.rep.testStart"), at(r.testStart)],
    [t("mcr.rep.liveStart"), at(r.liveStart)],
    [t("mcr.rep.end"), at(r.end)],
    [t("mcr.rep.testTime"), duration(r.testSeconds)],
    [t("mcr.rep.liveTime"), duration(r.liveSeconds)],
  ];
  return [
    `<h1>${esc(t("mcr.rep.title", { name: r.name }))}</h1>`,
    `<p>${esc(t("mcr.rep.created", { time: at(r.createdAt) }))}${r.truncated ? ` ${esc(t("mcr.rep.truncated"))}` : ""}</p>`,
    `<table>${facts.map(([k, v]) => `<tr><th>${esc(k)}</th><td>${esc(v)}</td></tr>`).join("")}</table>`,
    `<h2>${esc(t("mcr.rep.lines"))}</h2>`,
    table([t("mcr.alarms.c.line"), t("mcr.alarms.c.kind")], r.lines.map((l) => [l.name, l.kind.toUpperCase()]), "–"),
    `<h2>${esc(t("mcr.rep.alarmSum"))}</h2>`,
    table([t("mcr.alarms.c.line"), t("mcr.alarms.c.kind"), t("mcr.rep.count"), t("mcr.alarms.c.duration"), t("mcr.rep.unacked"), t("mcr.alarms.open")],
      r.alarms.map((a) => [a.line, checkLabel(a.kind, t), String(a.count), duration(a.seconds), String(a.unacked), String(a.stillOpen)]), t("mcr.rep.noAlarms")),
    `<h2>${esc(t("mcr.rep.alarmList"))}</h2>`,
    table([t("mcr.alarms.c.start"), t("mcr.alarms.c.line"), t("mcr.alarms.c.kind"), t("mcr.alarms.c.duration"), t("mcr.alarms.c.ack")],
      r.alarmList.map((a) => [at(a.startedAt), a.lineName, checkLabel(a.kind, t), duration(a.durationSec), a.ackedBy ?? ""]), t("mcr.rep.noAlarms")),
    `<h2>${esc(t("mcr.rep.history"))}</h2>`,
    table([t("mcr.alarms.c.start"), t("mcr.rep.actor"), t("mcr.rep.action")], r.history.map((h) => [at(h.occurredAt), h.actor, actionText(h, t)]), "–"),
    `<p><small>${esc(t("mcr.rep.note"))}</small></p>`,
  ].join("");
}

/** Eigenständige, druckbare Datei. */
export function reportFile(body: string, title: string, lang: string): string {
  return `<!doctype html><html lang="${esc(lang)}"><meta charset="utf-8"><title>${esc(title)}</title><style>body{font:14px system-ui,sans-serif;margin:24px;color:#111}table{border-collapse:collapse;margin:0 0 12px}th,td{border:1px solid #bbb;padding:3px 8px;text-align:left;vertical-align:top}</style>${body}</html>`;
}
