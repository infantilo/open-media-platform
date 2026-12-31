// Unterseite „Prozesse“ des Arbeitsplatzes: oben die Prozesse, die die Person selbst starten darf (Startknopf je Karte), darunter
// ihre offenen Aufgaben aus den Prozessen (Klick öffnet den Dialog: Funktion wählen bzw. Freigeben/Ablehnen). Auf dem Dashboard
// steht dafür nur eine Kachel wie bei den Modulen.
import { startWithCostCenter } from "./cost-center-dialog.ts";
import { visibleInterval } from "../kit/visible-interval.ts";
import { showToast } from "../kit/omp-toast.ts";
import { t } from "./i18n.ts";
import { whoami } from "./auth.ts";
import { apiFetch } from "./connection.ts";
import { getMyProcesses, getMyTasks, type MyProcess } from "./features-api.ts";
import { type ProcessTask, watchExecutionTasks, workOnTask } from "./process-task-dialog.ts";
import type { Task } from "./task-logic.ts";

function el<K extends keyof HTMLElementTagNameMap>(tag: K, css = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (css) e.style.cssText = css;
  if (text) e.textContent = text;
  return e;
}

export class ProcessDesk extends HTMLElement {
  #user = "";
  #processes: MyProcess[] = [];
  #tasks: Task[] = [];
  #loaded = false;
  #timer: number | undefined;
  #busy = false; // während eines Dialogs nicht neu zeichnen

  connectedCallback() {
    this.style.cssText = "display:block;box-sizing:border-box;width:100%;height:100%;overflow-y:auto;padding:20px 24px;";
    this.dataset.role = "process-desk";
    void whoami().then((w) => {
      this.#user = w.username ?? "";
      void this.#load().then(() => {
        const ref = this.getAttribute("focus-ref");
        if (ref) void this.#open(ref);
      });
    });
    this.#timer = visibleInterval(() => void this.#load(), 5000);
  }

  disconnectedCallback() {
    if (this.#timer !== undefined) clearInterval(this.#timer);
  }

  async #load() {
    if (this.#busy) return;
    const [procs, tasks] = await Promise.all([getMyProcesses(), getMyTasks()]);
    this.#processes = procs;
    this.#tasks = (tasks?.tasks ?? []).filter((x) => x.module === "process");
    this.#loaded = true;
    this.#paint();
  }

  #heading(text: string, hint = ""): HTMLElement {
    const h = el("div", "margin:0 0 8px;");
    h.append(el("div", "font-size:16px;font-weight:600;", text));
    if (hint) h.append(el("div", "font-size:12px;color:var(--omp-text-dim);", hint));
    return h;
  }

  #paint() {
    const wrap = el("div", "max-width:1000px;margin:0 auto;display:flex;flex-direction:column;gap:28px;");
    // Prozesse zum Starten
    const start = el("section");
    start.dataset.role = "processes";
    start.append(this.#heading(t("op.proc.startTitle"), t("op.proc.startHint")));
    if (this.#loaded && this.#processes.length === 0) {
      start.append(el("div", "color:var(--omp-text-dim);padding:8px 0;", t("op.proc.none")));
    } else {
      const grid = el("div", "display:flex;flex-wrap:wrap;gap:12px;");
      for (const p of this.#processes) {
        const card = el("div", "min-width:220px;max-width:320px;padding:12px 14px;display:flex;flex-direction:column;gap:6px;");
        card.className = "omp-card";
        card.dataset.process = p.id;
        card.append(el("div", "font-weight:600;font-size:14px;", p.name));
        if (p.description) card.append(el("div", "font-size:12px;color:var(--omp-text-dim);", p.description));
        const go = el("button", "align-self:flex-start;margin-top:4px;", "▶ " + t("op.proc.start"));
        go.className = "omp-btn-primary";
        go.dataset.role = "process-start";
        go.addEventListener("click", () => void this.#start(p, go));
        card.append(go);
        grid.append(card);
      }
      start.append(grid);
    }
    // Aufgaben
    const tasks = el("section");
    tasks.dataset.role = "process-tasks";
    tasks.append(this.#heading(t("op.proc.tasksTitle"), t("op.proc.tasksHint")));
    if (this.#loaded && this.#tasks.length === 0) {
      tasks.append(el("div", "color:var(--omp-text-dim);padding:8px 0;", "✓  " + t("op.home.noTasks")));
    } else {
      const tb = el("table", "width:100%;border-collapse:collapse;font-size:13px;");
      const head = el("tr", "text-align:left;color:var(--omp-text-dim);font-size:11px;text-transform:uppercase;letter-spacing:.05em;");
      for (const k of ["op.task.col.title", "op.task.col.who", "op.task.col.due"] as const) head.append(el("th", "padding:4px 8px;font-weight:500;", t(k)));
      tb.append(head);
      for (const task of this.#tasks) {
        const tr = el("tr", "border-top:1px solid var(--omp-border);cursor:pointer;");
        tr.dataset.role = "task";
        tr.dataset.task = task.id;
        tr.addEventListener("click", () => void this.#open(task.id));
        tr.addEventListener("mouseenter", () => (tr.style.background = "var(--omp-surface-raised)"));
        tr.addEventListener("mouseleave", () => (tr.style.background = ""));
        const name = el("td", "padding:6px 8px;");
        name.append(el("div", "font-weight:600;", task.title));
        if (task.detail) name.append(el("div", "font-size:11px;color:var(--omp-text-dim);", task.detail));
        const who = el("td", "padding:6px 8px;" + (task.mine ? "font-weight:600;" : "color:var(--omp-text-dim);"), task.mine ? t("op.task.mine") : t("op.proc.claimable"));
        const due = el("td", "padding:6px 8px;color:var(--omp-text-dim);", task.dueAt ? new Date(task.dueAt).toLocaleString() : "—");
        tr.append(name, who, due);
        tb.append(tr);
      }
      tasks.append(tb);
    }
    wrap.append(start, tasks);
    this.replaceChildren(wrap);
  }

  async #start(p: MyProcess, btn: HTMLButtonElement) {
    const choice = await startWithCostCenter(p.name, null, t("kst.start"));
    if (!choice) return;
    btn.disabled = true;
    try {
      const res = await apiFetch(`/api/v1/me/processes/${p.id}/start`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(choice) });
      if (!res.ok) {
        showToast(t("op.proc.failed", { p0: await res.text() }), { variant: "error" });
        return;
      }
      showToast(t("op.proc.started", { p0: p.name }), { variant: "info" });
      const id = ((await res.json()) as { id: string }).id;
      this.#busy = true;
      // neue Aufgaben des Laufs sofort als Dialog zeigen
      await watchExecutionTasks(id, this.#user);
    } finally {
      this.#busy = false;
      btn.disabled = false;
      void this.#load();
    }
  }

  async #open(taskId: string) {
    const res = await apiFetch(`/api/v1/human-tasks/${taskId}`);
    if (!res.ok) {
      showToast(t("op.proc.failed", { p0: await res.text() }), { variant: "error" });
      return;
    }
    this.#busy = true;
    try {
      await workOnTask((await res.json()) as ProcessTask, this.#user);
    } finally {
      this.#busy = false;
      void this.#load();
    }
  }
}

if (!customElements.get("omp-process-desk")) customElements.define("omp-process-desk", ProcessDesk);
