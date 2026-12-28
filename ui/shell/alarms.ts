// Gemeinsame Alarm-Logik für <omp-alarm-view> und <omp-alert-bar>
// (Footer). Aus alarm-view.ts ausgelagert (Nutzerauftrag 2026-09-21);
// Erläuterungen zur Quellenwahl/SSE-Strategie stehen dort.
import { t, t as tt } from "./i18n.ts";
import { apiFetch } from "./connection.ts";

export interface HostInfo {
  id: string;
  label: string;
  metrics?: { receivedAt: string; goodbye?: boolean };
}

// Nutzerauftrag 2026-09-21: ein Host, der offline geht, ohne dass er
// absichtlich beendet wurde, ist extrem kritisch. "Absichtlich" = der
// Host-Agent hat per SIGTERM/SIGINT eine Goodbye-Telemetrie gesendet
// (host-agent/internal/telemetry.Sample.Goodbye). Schwelle bewusst
// identisch zu hosts-view.ts (HOST_ONLINE_THRESHOLD_MS, dort dupliziert).
const HOST_ONLINE_THRESHOLD_MS = 15000;

export interface LauncherInstance {
  id: string;
  type: string;
  label: string;
  crashed?: boolean;
  crashMessage?: string;
  restartCount?: number;
}

export interface PlacementAdvice {
  hostId: string;
  hostLabel: string;
  reason: string;
  cpuPercent: number;
  memPercent: number;
  // netPercent fehlt (statt 0), wenn dieser Host keine NIC-Auslastung mit
  // bekannter Link-Kapazität meldet (orchestrator/internal/placement.
  // Advice.NetPercent-Doku, Nutzerauftrag 2026-09-02) — kein stiller
  // 0-Wert, der wie "gemessen und leer" aussähe.
  netPercent?: number;
  instanceIds: string[];
  suggestedHostId?: string;
  suggestedHostLabel?: string;
  detectedAt: string;
  /** Vorwarnung aus dem Trend (Kapitel 54): noch unter der Schwelle, läuft aber darauf zu. */
  predicted?: boolean;
  minutesToLimit?: number;
}

export interface Workflow {
  id: string;
  name: string;
  status: string;
  error?: string;
  updatedAt?: string;
  /** Latenzausgleich (Kapitel 129): ein Mischer-Eingang kommt für die gemeinsame Latenz zu spät. */
  syncWarnings?: string[];
}

export type Severity = "critical" | "warning";

/** Offener Alarm des Hauptkontrollraums (`GET /api/v1/mcr/alarms/history?state=open`). */
export interface McrAlarm {
  id: string;
  eventId: string;
  eventName?: string;
  lineName: string;
  kind: string;
  severity: string;
  text: string;
  startedAt: string;
  ackedBy?: string;
  ackedAt?: string;
}

export interface Alarm {
  // Nachtrag 243: `key` identifiziert das Alarm-OBJEKT stabil (Quelle +
  // ID), `fingerprint` den konkreten ZUSTAND/das Ereignis. Eine
  // Quittierung/Maskierung gilt nur, solange beide übereinstimmen — ein
  // Wiederauftreten, Statuswechsel oder eine Eskalation ändert den
  // Fingerprint und macht den Alarm automatisch wieder laut, ohne dass
  // jemand die Lücke dazwischen beobachten müsste.
  key: string;
  fingerprint: string;
  severity: Severity;
  source: string; // Kurzes Kategorie-Label, z. B. "Instanz", "Host", "Workflow"
  title: string;
  detail: string;
}

export const SEVERITY_COLOR: Record<Severity, string> = {
  critical: "var(--omp-error)",
  warning: "var(--omp-cue)",
};

export const SEVERITY_LABEL: Record<Severity, string> = {
  critical: t("alarms.c6fbd0"),
  warning: t("alarms.d00803"),
};


/** Ereignisse, nach denen die Alarmliste neu geladen wird; Node-Alarme (`omp.alert.<id>`, u. a. MCR-Signalalarme) gehören dazu. */
export function isAlarmRefreshEvent(type: string): boolean {
  return REFRESH_EVENT_TYPES.has(type) || type.startsWith("omp.alert.");
}

export const REFRESH_EVENT_TYPES = new Set([
  "instance.crashed",
  "instance.restarted",
  "placement.advice",
  "workflow.updated",
  "host.registered",
  "alarm.ack.changed",
  "lost-events",
  "node.problem",
]);

// Nutzerauftrag 2026-09-02 ("netzwerkbandbreite ... auch relevant"):
// "reason" kommt vom Backend als "+"-verbundene Liste über- schwellener
// Dimensionen (placement.evaluateOnce) — generisch übersetzt statt fest
// verdrahteter Kombinationen, sonst müsste jede neue Kombination (jetzt:
// net, cpu+net, mem+net, cpu+mem+net) hier extra nachgezogen werden.
const REASON_TOKEN_LABEL: Record<string, string> = { cpu: "CPU", mem: "RAM", net: t("alarms.72ce72") };

function reasonLabel(reason: string): string {
  return reason
    .split("+")
    .map((token) => REASON_TOKEN_LABEL[token] ?? token)
    .join("+");
}

/** Vom Node gemeldete, anstehende Probleme (`GET /api/v1/graph`, z. B. „Format passt nicht“). */
export function nodeProblemAlarms(nodes: { id: string; label: string; problems?: { port?: string; message: string }[] }[]): Alarm[] {
  return nodes.flatMap((n) =>
    (n.problems ?? []).map((p): Alarm => ({
      key: `node:${n.id}:problem:${p.port ?? ""}`,
      fingerprint: p.message,
      severity: "critical",
      source: "Node",
      title: n.label,
      detail: p.message,
    }))
  );
}

// Schlüssel → Event für MCR-Alarme: quittiert wird dort (eine Quittierung für MCR und Alarmleiste).
const mcrAlarmEvents = new Map<string, { eventId: string; alarmId: string }>();

export function buildAlarms(
  instances: LauncherInstance[],
  advice: PlacementAdvice[],
  workflows: Workflow[],
  hosts: HostInfo[] = [],
  mcr: McrAlarm[] = [],
): Alarm[] {
  const alarms: Alarm[] = [];

  // Hauptkontrollraum: offene Signalalarme (Schwarzbild, Standbild, Stille, …) je Event und Leitung. Jedes Auftreten ist ein eigener
  // Alarm (Schlüssel = Alarm-ID), so gilt eine Quittierung nie für ein späteres Wiederauftreten.
  for (const a of mcr) {
    mcrAlarmEvents.set(`mcr:${a.id}`, { eventId: a.eventId, alarmId: a.id });
    const acked: { ack?: AlarmAck } = a.ackedBy
      ? { ack: { key: `mcr:${a.id}`, fingerprint: `${a.startedAt}|${a.text}`, mode: "ack", username: a.ackedBy, createdAt: a.ackedAt ?? a.startedAt, fixed: true } }
      : {};
    alarms.push({
      ...acked,
      key: `mcr:${a.id}`,
      fingerprint: `${a.startedAt}|${a.text}`,
      severity: a.severity === "error" || a.severity === "critical" ? "critical" : "warning",
      source: "MCR",
      title: `${a.eventName || a.eventId.slice(0, 8)} / ${a.lineName}`,
      detail: `${a.kind.replace(/^signal-/, "")}: ${a.text}`,
    });
  }

  for (const inst of instances) {
    if (inst.crashed) {
      alarms.push({
        key: `instance:${inst.id}:crashed`,
        fingerprint: `${inst.crashMessage ?? ""}|${inst.restartCount ?? 0}`,
        severity: "critical",
        source: t("alarms.50c3a7"),
        title: inst.label,
        detail: inst.crashMessage || t("alarms.03a35d"),
      });
    } else if (inst.restartCount) {
      // Läuft gerade wieder, aber ist bereits mindestens einmal
      // automatisch neu gestartet worden (K7-Teil-1) — eine flatternde
      // Instanz ist ein eigener Alarm-würdiger Zustand, kein "ist ja
      // wieder online" (§7.2-Prinzip).
      alarms.push({
        key: `instance:${inst.id}:restarted`,
        fingerprint: `${inst.restartCount}`,
        severity: "warning",
        source: t("alarms.50c3a7"),
        title: inst.label,
        detail: t("alarms.a0457b", { p0: inst.restartCount }),
      });
    }
  }

  for (const a of advice) {
    const target = a.suggestedHostId
      ? t("alarms.31c1e2", { p0: a.suggestedHostLabel ?? a.suggestedHostId })
      : t("alarms.c77b3a");
    const netPart = a.netPercent !== undefined ? tt("y.netPart", { p0: a.netPercent.toFixed(0) }) : "";
    alarms.push({
      key: `placement:${a.hostId}`,
      fingerprint: `${a.predicted ? "predicted|" : ""}${a.reason}|${[...a.instanceIds].sort().join(",")}`,
      severity: "warning",
      source: t("alarms.c2ca16"),
      title: a.hostLabel,
      detail: a.predicted
        ? t("alarms.predicted", { p0: reasonLabel(a.reason), p1: a.minutesToLimit ?? 0, p2: a.cpuPercent.toFixed(0), p3: a.memPercent.toFixed(0), p4: a.instanceIds.length, p5: target })
        : t("alarms.fee224", { p0: reasonLabel(a.reason), p1: a.cpuPercent.toFixed(0), p2: a.memPercent.toFixed(0), p3: netPart, p4: a.instanceIds.length, p5: target }),
    });
  }

  for (const h of hosts) {
    const m = h.metrics;
    if (m?.goodbye) continue; // absichtlich beendet — kein Alarm
    if (m && Date.now() - Date.parse(m.receivedAt) < HOST_ONLINE_THRESHOLD_MS) continue; // online
    alarms.push(
      m
        ? {
            // Fingerprint = letztes Lebenszeichen: erst wenn der Host
            // zurückkommt UND erneut ausfällt, ändert er sich.
            key: `host:${h.id}:offline`,
            fingerprint: `critical|${m.receivedAt}`,
            severity: "critical",
            source: t("alarms.c2ca16"),
            title: h.label,
            detail: t("alarms.808471", { p0: new Date(m.receivedAt).toLocaleTimeString() }),
          }
        : {
            key: `host:${h.id}:offline`,
            fingerprint: "warning|never-seen",
            // Nie Telemetrie seit Orchestrator-Start: Zustand unbekannt
            // (z. B. Orchestrator neu gestartet, Host schon vorher weg) —
            // Warnung statt Kritisch, weil "unerwartet" hier nicht belegbar ist.
            severity: "warning",
            source: t("alarms.c2ca16"),
            title: h.label,
            detail: t("alarms.3494ff"),
          },
    );
  }

  for (const wf of workflows) {
    if (wf.status === "failed") {
      alarms.push({
        key: `workflow:${wf.id}:failed`,
        fingerprint: `${wf.error ?? ""}|${wf.updatedAt ?? ""}`,
        severity: "critical",
        source: t("alarms.24f47c"),
        title: wf.name,
        detail: wf.error || t("alarms.ffca7b"),
      });
    }
    if (wf.syncWarnings?.length) {
      alarms.push({
        key: `workflow:${wf.id}:sync`,
        // nur die betroffenen Rollen: ein schwankender ms-Wert soll eine Quittierung nicht aufheben
        fingerprint: wf.syncWarnings.map((w) => w.split(":")[0]).join("|"),
        severity: "warning",
        source: t("alarms.24f47c"),
        title: wf.name,
        detail: wf.syncWarnings.join("; "),
      });
    }
  }

  // Kritisch vor Warnung, sonst stabile Eingabereihenfolge (kein
  // zusätzliches Sortierkriterium nötig — die drei Quellen liefern
  // bereits eine für sich sinnvolle Reihenfolge).
  return alarms.sort((a, b) => (a.severity === b.severity ? 0 : a.severity === "critical" ? -1 : 1));
}


// fetchAlarms sammelt alle Alarmquellen (gemeinsam für den Alarme-Tab und
// die globale Alarmleiste im Footer). Wirft bei Netzwerkfehler.
async function fetchRawAlarms(): Promise<Alarm[]> {
  const [instancesRes, adviceRes, workflowsRes, hostsRes, mcrRes, graphRes] = await Promise.all([
    apiFetch("/api/v1/instances"),
    apiFetch("/api/v1/placement/advice"),
    apiFetch("/api/v1/workflows"),
    apiFetch("/api/v1/hosts"),
    // ohne MCR-Modul oder ohne Recht: keine Einträge (kein Fehler für die übrigen Quellen)
    apiFetch("/api/v1/mcr/alarms/history?days=30&state=open").catch(() => null),
    apiFetch("/api/v1/graph").catch(() => null),
  ]);
  const instances = instancesRes.ok ? ((await instancesRes.json()) as LauncherInstance[]) : [];
  const advice = adviceRes.ok ? ((await adviceRes.json()) as PlacementAdvice[]) : [];
  const workflows = workflowsRes.ok ? ((await workflowsRes.json()) as Workflow[]) : [];
  const hosts = hostsRes.ok ? ((await hostsRes.json()) as HostInfo[]) : [];
  const mcr = mcrRes && mcrRes.ok ? (((await mcrRes.json()) as { alarms?: McrAlarm[] }).alarms ?? []) : [];
  const nodes = graphRes && graphRes.ok ? (((await graphRes.json()) as { nodes?: Parameters<typeof nodeProblemAlarms>[0] }).nodes ?? []) : [];
  // Node-Probleme zuerst: sie betreffen ein laufendes Signal.
  return [...nodeProblemAlarms(nodes), ...buildAlarms(instances, advice, workflows, hosts, mcr)];
}

// --- Quittieren / Maskieren (Nachtrag 243) ---

export type AckMode = "ack" | "mask";

export interface AlarmAck {
  key: string;
  fingerprint: string;
  mode: AckMode;
  comment?: string;
  username: string;
  createdAt: string;
  expiresAt?: string;
  /** Am MCR-Alarm selbst quittiert: lässt sich nicht zurücknehmen. */
  fixed?: boolean;
}

export interface AlarmState extends Alarm {
  /** Nur gesetzt, wenn die Quittierung/Maskierung AKTUELL gilt (Key und
   * Fingerprint stimmen überein, nicht abgelaufen). */
  ack?: AlarmAck;
}

/** Wendet die geteilten Ack-Einträge auf die aktuellen Alarme an. */
export function applyAcks(alarms: Alarm[], acks: AlarmAck[], now = Date.now()): AlarmState[] {
  const byKey = new Map(acks.map((a) => [a.key, a]));
  return alarms.map((alarm) => {
    const ack = byKey.get(alarm.key);
    const valid =
      ack !== undefined &&
      ack.fingerprint === alarm.fingerprint &&
      (ack.expiresAt === undefined || Date.parse(ack.expiresAt) > now);
    return valid ? { ...alarm, ack } : { ...alarm };
  });
}

export async function fetchAlarms(): Promise<AlarmState[]> {
  const [alarms, acksRes] = await Promise.all([fetchRawAlarms(), apiFetch("/api/v1/alarms/acks")]);
  // Ohne Ack-API (älterer Orchestrator) oder bei Fehler: alle Alarme laut,
  // lieber zu viel als etwas still zu verschlucken.
  const acks = acksRes.ok ? ((await acksRes.json()) as AlarmAck[]) : [];
  return applyAcks(alarms, acks);
}

export async function setAlarmAck(
  alarm: Pick<Alarm, "key" | "fingerprint">,
  mode: AckMode,
  comment: string,
  durationMinutes: number,
): Promise<boolean> {
  const mcr = mode === "ack" ? mcrAlarmEvents.get(alarm.key) : undefined;
  if (mcr) {
    const r = await apiFetch(`/api/v1/mcr/events/${mcr.eventId}/alarms/${mcr.alarmId}/ack`, { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" });
    // ein Kommentar steht nur im allgemeinen Quittierspeicher
    if (!r.ok || !comment) return r.ok;
  }
  const res = await apiFetch("/api/v1/alarms/acks", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      key: alarm.key,
      fingerprint: alarm.fingerprint,
      mode,
      comment,
      durationMinutes,
    }),
  });
  return res.ok;
}

export async function clearAlarmAck(key: string): Promise<boolean> {
  const res = await apiFetch(`/api/v1/alarms/acks?key=${encodeURIComponent(key)}`, { method: "DELETE" });
  return res.ok;
}
