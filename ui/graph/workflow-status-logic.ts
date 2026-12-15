// Darstellung des Workflow-Zustands auf der Workflow-Kachel im Flow-Editor (rein, ohne DOM, testbar).
// Zustände: orchestrator/internal/workflows/types.go (stopped, starting, started, stopping, failed, paused, pausing);
// "gestört" = läuft (started), aber Rollen ohne laufende Instanz (missingRoles).

export type WorkflowLevel = "running" | "busy" | "disturbed" | "failed" | "paused" | "stopped";

export interface WorkflowLook {
  level: WorkflowLevel;
  /** Rahmen-, Punkt- und Textfarbe. */
  color: string;
  /** Hintergrund der Kopfzeile (dunkel, in der Farbe getönt). */
  headerFill: string;
  /** Hintergrund der Kachel (dunkel, in der Farbe getönt). */
  bodyFill: string;
  strokeWidth: number;
  /** Leuchten um die Kachel (nur Zustände, die Aufmerksamkeit brauchen oder Sendung bedeuten). */
  glow: boolean;
  /** Punkt in der Statusmarke blinkt (Übergangs- und Fehlerzustände). */
  blink: boolean;
  /** Schlüssel für die Statusmarke (i18n `wf.state.<labelKey>`). */
  labelKey: string;
}

const LOOKS: Record<WorkflowLevel, Omit<WorkflowLook, "level">> = {
  running: { color: "#4caf50", headerFill: "#1f4a2e", bodyFill: "#152b25", strokeWidth: 3, glow: true, blink: false, labelKey: "running" },
  busy: { color: "#e0a020", headerFill: "#4a3d1c", bodyFill: "#27261f", strokeWidth: 3, glow: false, blink: true, labelKey: "busy" },
  disturbed: { color: "#ff9800", headerFill: "#5a3a12", bodyFill: "#2e2418", strokeWidth: 3.5, glow: true, blink: true, labelKey: "disturbed" },
  failed: { color: "#f44336", headerFill: "#5a1f1f", bodyFill: "#2e1a1d", strokeWidth: 3.5, glow: true, blink: true, labelKey: "failed" },
  paused: { color: "#5b9bd5", headerFill: "#223a5a", bodyFill: "#17263d", strokeWidth: 1.5, glow: false, blink: false, labelKey: "paused" },
  stopped: { color: "#8a8f98", headerFill: "#2c3036", bodyFill: "#1d2026", strokeWidth: 1.5, glow: false, blink: false, labelKey: "stopped" },
};

export function workflowLevel(status: string, missingRoles: readonly string[] = []): WorkflowLevel {
  if (status === "failed") return "failed";
  if (status === "starting" || status === "stopping" || status === "pausing") return "busy";
  if (status === "started") return missingRoles.length > 0 ? "disturbed" : "running";
  if (status === "paused") return "paused";
  return missingRoles.length > 0 && status !== "stopped" ? "disturbed" : "stopped";
}

export function workflowLook(status: string, missingRoles: readonly string[] = []): WorkflowLook {
  const level = workflowLevel(status, missingRoles);
  return { level, ...LOOKS[level] };
}
