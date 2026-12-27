// Reine Logik des Neustart-Dialogs (Kap. 135).

export interface RestartPlan {
  target: "orchestrator" | "host";
  id: string;
  blocked?: string;
  mode?: "failover" | "outage";
  needsAccept: boolean;
  notes: string[];
  members?: { id: string; isLeader: boolean }[];
  roles?: { instanceId: string; label?: string; role?: string }[];
  instances?: { instanceId: string; label?: string; reason?: string }[];
  modes?: ("agent" | "reboot")[];
}

export interface RestartRun {
  hostId: string;
  mode: string;
  state: "draining" | "blocked" | "restarting" | "returning" | "done" | "failed";
  detail?: string;
  remaining?: { instanceId: string; label?: string; role?: string }[];
}

/** Muss die Unterbrechung angehakt werden? Ja, wenn der Plan es verlangt oder ein früherer Lauf an Resten stehen blieb. */
export function needsAccept(plan: RestartPlan, run?: RestartRun): boolean {
  return plan.needsAccept || (plan.target === "host" && run?.state === "blocked");
}

export function canSubmit(plan: RestartPlan, run: RestartRun | undefined, accepted: boolean, mode: string): boolean {
  if (plan.blocked) return false;
  if (plan.target === "host" && !(plan.modes ?? []).includes(mode as "agent")) return false;
  return !needsAccept(plan, run) || accepted;
}

export function runActive(run: RestartRun): boolean {
  return run.state === "draining" || run.state === "restarting" || run.state === "returning";
}
