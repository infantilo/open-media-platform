// Reine Logik für „KI-Zugang“ (agent-panel.ts, UMSETZUNG.md Kapitel 119).

export interface AgentAccess {
  id: string;
  username: string;
  stage: number;
  scope: { workflows?: string[]; nodes?: string[] };
  cidr?: string;
  note?: string;
  createdAt: string;
  expiresAt?: string;
  lastUsedAt?: string;
  lastUsedIp?: string;
  useCount: number;
  status: "active" | "expired" | "revoked";
}

export interface AgentAction {
  id: string;
  username: string;
  accessId: string;
  nodeId: string;
  nodeLabel: string;
  kind: "param" | "method";
  name: string;
  unit?: string;
  canonical: string;
  hash: string;
  class: "config" | "onair";
  reason: string;
  oldValue?: unknown;
  status: "wartet" | "ausgefuehrt" | "abgelehnt" | "fehlgeschlagen" | "abgelaufen";
  decidedBy?: string;
  createdAt: string;
  expiresAt: string;
  canApprove: boolean;
}

export interface AgentProposal {
  rationale?: string;
  id: string;
  username: string;
  accessId: string;
  kind: "workflow" | "playlist" | "process";
  name: string;
  target?: string;
  content?: unknown;
  issues: { level: "error" | "warn" | "info"; code: string; message: string }[];
  valid: boolean;
  status: "offen" | "uebernommen" | "verworfen" | "abgelaufen";
  createdAt: string;
  expiresAt: string;
}

// Steuer-, Richtungs- und unsichtbare Zeichen: sie werden sichtbar gemacht, damit die Anzeige nicht anders lesbar ist als
// das, was ausgeführt wird.
const HIDDEN = /[\u0000-\u001f\u007f-\u009f\u00ad\u061c\u180e\u200b-\u200f\u2028-\u202e\u2060-\u206f\ufeff]/g;

/** Text mit sichtbar gemachten Steuerzeichen (z. B. ⟨U+202E⟩). */
export function visibleText(s: string): string {
  return s.replace(HIDDEN, (c) => `⟨U+${c.charCodeAt(0).toString(16).toUpperCase().padStart(4, "0")}⟩`);
}

/** Wert so anzeigen, wie er gesendet wird (JSON, Steuerzeichen sichtbar). */
export function showValue(v: unknown, unit = ""): string {
  if (v === undefined) return "—";
  const s = visibleText(JSON.stringify(v) ?? "—");
  return unit && typeof v === "number" ? `${s} ${visibleText(unit)}` : s;
}

/** Was ausgeführt wird, ausschließlich aus der gespeicherten kanonischen Anfrage gelesen. */
export function describeAction(a: AgentAction): { nodeId: string; kind: string; name: string; before: string; after: string } | null {
  let c: { nodeId?: string; kind?: string; name?: string; value?: unknown; args?: Record<string, unknown> };
  try {
    c = JSON.parse(a.canonical);
  } catch {
    return null;
  }
  if (!c || typeof c.nodeId !== "string" || typeof c.name !== "string" || (c.kind !== "param" && c.kind !== "method")) return null;
  return {
    nodeId: visibleText(c.nodeId),
    kind: c.kind,
    name: visibleText(c.name),
    before: c.kind === "param" ? showValue(a.oldValue, a.unit) : "",
    after: c.kind === "param" ? showValue(c.value ?? null, a.unit) : showValue(c.args ?? {}),
  };
}

/** Restzeit in Sekunden (nie negativ). */
export function secondsLeft(expiresAt: string, now: number): number {
  return Math.max(0, Math.round((Date.parse(expiresAt) - now) / 1000));
}

export function clock(seconds: number): string {
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;
}

/** Aktive Zugänge, die innerhalb des Vorlaufs ablaufen. */
export function expiringSoon(list: AgentAccess[], leadHours: number, now: number): AgentAccess[] {
  return list.filter((a) => {
    if (a.status !== "active" || !a.expiresAt) return false;
    const left = Date.parse(a.expiresAt) - now;
    return left > 0 && left <= leadHours * 3_600_000;
  });
}

/** Beschriftung des Kopfzeilen-Knopfs: Zahl der freigebbaren Anträge. */
export function waitingCount(actions: AgentAction[], now: number): number {
  return actions.filter((a) => a.status === "wartet" && a.canApprove && secondsLeft(a.expiresAt, now) > 0).length;
}

/** Zeilen der Playlisten-Vorschau aus dem Dokument „omp-playlist“. */
export function playlistRows(content: unknown): string[] {
  const items = (content as { items?: unknown[] } | null)?.items;
  if (!Array.isArray(items)) return [];
  return items.map((raw, i) => {
    const meta = (raw as { meta?: { label?: string; duration_ms?: number; media?: { kind?: string }; asset?: { assetId?: string } } }).meta ?? {};
    const secs = Math.round((meta.duration_ms ?? 0) / 1000);
    const extra = meta.media?.kind === "hold" ? "hold" : meta.asset?.assetId ?? meta.media?.kind ?? "";
    return visibleText(`${i + 1}. ${meta.label ?? "?"} — ${clock(secs)} (${extra})`);
  });
}

/** Schritte eines Prozess-Vorschlags; bei Aufrufen nach außen mit Ziel bzw. Befehl, damit man sie vor der Übernahme sieht. */
export function processRows(definition: unknown): string[] {
  const steps = (definition as { steps?: unknown[] } | null)?.steps;
  if (!Array.isArray(steps)) return [];
  return steps.map((raw, i) => {
    const s = raw as { id?: string; type?: string; config?: { url?: string; method?: string; command?: string; args?: unknown[]; srcRoot?: string; dstRoot?: string; mode?: string } };
    const c = s.config ?? {};
    const target = c.url ? `${c.method ?? "GET"} ${c.url}` : c.command ? [c.command, ...(c.args ?? []).map(String)].join(" ") : c.srcRoot ? `${c.mode ?? ""} ${c.srcRoot} → ${c.dstRoot ?? ""}` : "";
    return visibleText(`${i + 1}. ${s.id ?? "?"} (${s.type ?? "?"})${target ? ` — ${target}` : ""}`);
  });
}

/** Konfiguration für einen MCP-Client (Token selbst steht in einer Datei mit Rechten 600). */
export function clientConfig(origin: string): string {
  return JSON.stringify(
    { mcpServers: { omp: { command: "/pfad/zu/omp-mcp", env: { OMP_MCP_URL: origin, OMP_MCP_TOKEN_FILE: "/pfad/zur/token-datei" } } } },
    null,
    2,
  );
}

/** Methoden, die eine KI nie beantragen kann (Gegenstück: deniedMethods in internal/agentaccess/actions.go; TestDeniedMethodsMatchUI hält beide gleich). */
export const DENIED_METHODS = new Set([
  "playAt", "play", "take", "cut", "auto", "fade", "next", "nextLive", "continue", "step", "splice.in", "splice.out", "splice.cancel",
  "fireCart", "cart.fire", "cart.next", "sendTrigger", "action", "setParam",
]);

export interface ActionDescriptor {
  parameters?: { name: string; type: string; unit?: string; readonly?: boolean; effect?: string }[];
  methods?: { name: string; effect?: string }[];
}

export interface ActionRow {
  key: string;
  name: string;
  kind: "param" | "method";
  type?: string;
  unit?: string;
  checked: boolean;
  /** Der Node stuft die Aktion selbst schon harmlos ein; hier nicht abwählbar. */
  locked: boolean;
}

/** Zeilen der Auswahl „gilt als Einstellung“: nur, was überhaupt beantragbar ist. */
export function actionRows(desc: ActionDescriptor, nodeType: string, selected: string[]): ActionRow[] {
  const row = (name: string, kind: ActionRow["kind"], effect: string | undefined, type?: string, unit?: string): ActionRow => {
    const key = `${nodeType}/${name}`;
    const locked = effect === "none" || effect === "config";
    return { key, name, kind, type, unit, checked: locked || selected.includes(key), locked };
  };
  return [
    ...(desc.parameters ?? []).filter((p) => !p.readonly).map((p) => row(p.name, "param", p.effect, p.type, p.unit)),
    ...(desc.methods ?? []).filter((m) => !DENIED_METHODS.has(m.name)).map((m) => row(m.name, "method", m.effect)),
  ];
}

export function toggleAction(selected: string[], key: string, on: boolean): string[] {
  const rest = selected.filter((k) => k !== key);
  return on ? [...rest, key].sort() : rest;
}

/** Zustand eines Zugangs für die Anzeige; „soon“ ab 30 Tagen vor Ablauf. */
export function serviceState(a: { expiresAt: string; revokedAt?: string }, now: number): "revoked" | "expired" | "soon" | "active" {
  if (a.revokedAt) return "revoked";
  const left = Date.parse(a.expiresAt) - now;
  if (left <= 0) return "expired";
  return left < 30 * 24 * 3600_000 ? "soon" : "active";
}
