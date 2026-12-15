// Aufgaben (Human Tasks) der Prozesse bearbeiten: Übernehmen, Dialog „Funktion wählen“ bzw. Freigeben/Ablehnen und das
// Beobachten eines Laufs, damit neue Aufgaben sofort als Dialog erscheinen. Gemeinsam genutzt von der Prozess-Ansicht
// (Testlauf) und dem Dashboard der Operatoren.
import { t as tt } from "./i18n.ts";
import { apiFetch } from "./connection.ts";
import { showToast } from "../kit/omp-toast.ts";
import { type ControlTarget, createControlsForm, createFunctionPicker } from "../graph/process-step-config.ts";

export interface ProcessTask {
  id: string;
  processExecutionId: string;
  title: string;
  description?: string;
  assignee?: string;
  status: string;
  rowVersion: number;
  chooseFunction?: boolean;
  controls?: ControlTarget[];
}

/** Entscheidung absenden; liefert true bei Erfolg. `choice` nur bei „Funktion wählen“. */
export type CompleteFn = (task: ProcessTask, status: string, decision: string, comment: string, choice?: unknown) => Promise<boolean>;

/** Standard: POST /human-tasks/{id}/complete mit Rückmeldung als Hinweis. */
export const completeViaApi: CompleteFn = async (task, status, decision, comment, choice) => {
  const res = await apiFetch(`/api/v1/human-tasks/${task.id}/complete`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ expectedRowVersion: task.rowVersion, status, decision, comment, ...(choice ? { choice } : {}) }),
  });
  if (!res.ok) {
    showToast(tt("proc.fc886f", { p0: await res.text() }), { variant: "error" });
    return false;
  }
  return true;
};

/** Aufgabe für `username` übernehmen (ohne Neuzeichnen); liefert den übernommenen Stand mit gültiger rowVersion. */
export async function claimQuiet(task: ProcessTask, username: string): Promise<ProcessTask | null> {
  let cur = task;
  if (cur.assignee !== username) {
    const a = await apiFetch(`/api/v1/human-tasks/${cur.id}/assign`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ assignee: username }) });
    if (!a.ok) return null;
    cur = (await a.json()) as ProcessTask;
  }
  if (cur.status === "claimed") return cur;
  const c = await apiFetch(`/api/v1/human-tasks/${cur.id}/complete`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ expectedRowVersion: cur.rowVersion, status: "claimed", decision: "claimed", comment: "" }),
  });
  if (!c.ok) return null;
  return (await c.json()) as ProcessTask;
}

function overlayWith(modal: HTMLElement): HTMLElement {
  const overlay = document.createElement("div");
  overlay.className = "omp-modal-overlay";
  overlay.style.zIndex = "3000";
  overlay.appendChild(modal);
  document.body.appendChild(overlay);
  return overlay;
}

function header(modal: HTMLElement, task: ProcessTask) {
  const h1 = document.createElement("div");
  h1.className = "omp-h1";
  h1.textContent = task.title;
  modal.appendChild(h1);
  if (task.description) {
    const d = document.createElement("div");
    d.style.cssText = "color:var(--omp-text-dim);margin:4px 0;";
    d.textContent = task.description;
    modal.appendChild(d);
  }
}

/** „Funktion wählen“: Werte der freigegebenen Parameter (Steuerziele) bzw. freie Wahl einer Node-Funktion. */
export function chooseFunctionDialog(task: ProcessTask, complete: CompleteFn): Promise<void> {
  return new Promise((resolve) => {
    const modal = document.createElement("div");
    modal.className = "omp-modal";
    modal.setAttribute("data-role", "task-function-dialog");
    header(modal, task);
    const picker = task.controls?.length ? createControlsForm(task.controls, []) : createFunctionPicker({}, []);
    modal.appendChild(picker.el);
    const actions = document.createElement("div");
    actions.style.cssText = "display:flex;justify-content:flex-end;gap:8px;margin-top:var(--omp-space-3);";
    const overlay = overlayWith(modal);
    const cancel = document.createElement("button");
    cancel.textContent = tt("proc.4b9727");
    cancel.addEventListener("click", () => {
      overlay.remove();
      resolve();
    });
    const ok = document.createElement("button");
    ok.className = "omp-btn-primary";
    ok.textContent = tt("proc.hf.title");
    ok.addEventListener("click", () => {
      const r = picker.read();
      if (!r.ok) {
        showToast(r.error || tt("proc.hf.missing"), { variant: "error" });
        return;
      }
      overlay.remove();
      void complete(task, "approved", "approved", "", r.config).then(() => resolve());
    });
    actions.append(cancel, ok);
    modal.appendChild(actions);
  });
}

/** Gewöhnliche Aufgabe: Titel, Beschreibung, Kommentar, Freigeben / Ablehnen / Änderungen. */
export function decideDialog(task: ProcessTask, complete: CompleteFn): Promise<void> {
  return new Promise((resolve) => {
    const modal = document.createElement("div");
    modal.className = "omp-modal";
    modal.setAttribute("data-role", "task-decide-dialog");
    header(modal, task);
    const area = document.createElement("textarea");
    area.rows = 2;
    area.placeholder = tt("proc.8435ef");
    area.style.cssText = "width:100%;box-sizing:border-box;margin:var(--omp-space-2) 0;";
    modal.appendChild(area);
    const actions = document.createElement("div");
    actions.style.cssText = "display:flex;justify-content:flex-end;gap:8px;";
    const overlay = overlayWith(modal);
    const done = () => {
      overlay.remove();
      resolve();
    };
    const later = document.createElement("button");
    later.textContent = tt("proc.4b9727");
    later.addEventListener("click", done);
    actions.appendChild(later);
    for (const [status, label, cls] of [["changes_requested", "proc.c4ca49", ""], ["rejected", "proc.5e17b3", "omp-btn-danger"], ["approved", "proc.bc0a4d", "omp-btn-primary"]] as const) {
      const b = document.createElement("button");
      if (cls) b.className = cls;
      b.textContent = tt(label);
      b.addEventListener("click", () => void complete(task, status, status, area.value.trim()).then(done));
      actions.appendChild(b);
    }
    modal.appendChild(actions);
  });
}

/** Aufgabe bearbeiten: bei Bedarf übernehmen, dann der passende Dialog. */
export async function workOnTask(task: ProcessTask, username: string, complete: CompleteFn = completeViaApi): Promise<void> {
  const t = task.status === "claimed" && task.assignee === username ? task : await claimQuiet(task, username);
  if (!t) {
    showToast(tt("proc.task.claimFailed"), { variant: "error" });
    return;
  }
  if (t.chooseFunction) await chooseFunctionDialog(t, complete);
  else await decideDialog(t, complete);
}

/**
 * Lauf beobachten: erscheint eine Aufgabe für `username` (oder eine nicht zugewiesene), wird sie übernommen und als Dialog
 * gezeigt. Endet, wenn der Lauf fertig ist und keine Aufgabe mehr offen ist (höchstens 10 min).
 */
export async function watchExecutionTasks(execId: string, username: string, complete: CompleteFn = completeViaApi, onTick?: () => void): Promise<void> {
  const shown = new Set<string>();
  const deadline = Date.now() + 10 * 60_000;
  while (Date.now() < deadline) {
    await new Promise((r) => setTimeout(r, 1000));
    let exec: { status?: string } | null = null;
    let tasks: ProcessTask[] = [];
    try {
      const [er, tr] = await Promise.all([apiFetch(`/api/v1/process-executions/${execId}`), apiFetch(`/api/v1/process-executions/${execId}/human-tasks`)]);
      exec = er.ok ? await er.json() : null;
      tasks = tr.ok ? ((await tr.json()) as ProcessTask[]) : [];
    } catch {
      continue;
    }
    for (const t of tasks) {
      if (shown.has(t.id) || (t.status !== "pending" && t.status !== "claimed")) continue;
      if (t.assignee && t.assignee !== username) continue; // gehört jemand anderem
      shown.add(t.id);
      await workOnTask(t, username, complete);
    }
    onTick?.();
    const open = tasks.some((t) => t.status === "pending" || t.status === "claimed");
    if (exec && ["completed", "failed", "cancelled"].includes(exec.status ?? "") && !open) return;
  }
}
