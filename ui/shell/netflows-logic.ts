// Ansicht „Medienflüsse“ (UMSETZUNG.md Kapitel 115.12/115.13): Filter und Zusammenfassung aus GET /api/v1/net/flows.
import type { PtpHost } from "./ptp-logic.ts";

export type FlowState = "ok" | "degraded" | "bad" | "unmeasured";
export const FLOW_STATES: FlowState[] = ["bad", "degraded", "ok", "unmeasured"];

export interface MediaFlow {
  id: string;
  from: string;
  fromPort: string;
  to: string;
  toPort: string;
  toNodeId: string;
  fromHost: string;
  toHost: string;
  path: string;
  state: FlowState;
  message: string;
  redundancy?: string;
  /** Meldung des MXL-Lesers: Reserve, Zuwachs seit der vorigen Erhebung. */
  reader?: { reserveMs: number; late: number; dropped: number };
  since: string;
}
export interface FlowView {
  flows: MediaFlow[];
  counts: Record<FlowState, number>;
  unprotected: number;
}

export function filterFlows(flows: MediaFlow[], path: string, state: string, text = ""): MediaFlow[] {
  const needle = text.trim().toLowerCase();
  return flows.filter((f) =>
    (!path || f.path === path) && (!state || f.state === state) &&
    (!needle || [f.from, f.to, f.fromPort, f.toPort, f.fromHost, f.toHost].some((s) => s.toLowerCase().includes(needle)))
  );
}

export function flowLevel(state: FlowState): "ok" | "warn" | "err" | null {
  return state === "ok" ? "ok" : state === "degraded" ? "warn" : state === "bad" ? "err" : null;
}

/** PTP-Hosts mit mindestens einem Node, schlechteste zuerst. */
export function ptpProblemsFirst(hosts: PtpHost[]): PtpHost[] {
  const rank = { Unlocked: 0, Disagree: 1, Locked: 2, NoPtp: 3 } as const;
  return hosts.filter((h) => h.state !== "NoPtp").sort((a, b) => rank[a.state] - rank[b.state] || a.host.localeCompare(b.host));
}
