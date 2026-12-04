// PTP je Host (UMSETZUNG.md Kapitel 115.10): Anzeige aus GET /api/v1/net/ptp.

export interface PtpHost {
  hostId: string;
  host: string;
  domain: number | null;
  state: "Locked" | "Unlocked" | "Disagree" | "NoPtp";
  gmids: string[];
  nodes: number;
  /** PTP-Dienst des Betriebssystems, nur wenn die Abfrage im Host-Agent eingeschaltet ist. */
  service?: { domain: number; error?: "no-pmc" | "no-answer"; synced: boolean; gmid?: string; portStates?: string[]; offsetNs?: number };
}

export interface PtpCell {
  /** Schlechtester Zustand aller Domains des Hosts. */
  state: PtpHost["state"];
  tone: "ok" | "warn" | "bad" | "idle";
  /** Eine Zeile je Domain für den Tooltip. */
  lines: { domain: number; state: PtpHost["state"]; gmids: string; nodes: number }[];
  /** Stand des PTP-Dienstes; fehlt, wenn die Abfrage aus ist. */
  service?: NonNullable<PtpHost["service"]>;
}

const RANK = { NoPtp: 0, Locked: 1, Disagree: 2, Unlocked: 3 } as const;
const TONE = { NoPtp: "idle", Locked: "ok", Disagree: "warn", Unlocked: "bad" } as const;

export function ptpCell(hostId: string, hosts: PtpHost[]): PtpCell {
  const own = hosts.filter((h) => h.hostId === hostId && h.domain !== null);
  const state = own.reduce<PtpHost["state"]>((worst, h) => (RANK[h.state] > RANK[worst] ? h.state : worst), "NoPtp");
  const service = hosts.find((h) => h.hostId === hostId && h.service)?.service;
  return { state, tone: TONE[state], ...(service ? { service } : {}), lines: own.map((h) => ({ domain: h.domain as number, state: h.state, gmids: h.gmids.join(", ") || "–", nodes: h.nodes })) };
}
