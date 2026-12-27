// Dialog „Neu starten“ für Orchestrator und Hosts (Kap. 135): zeigt vor der Ausführung, was der Neustart auslöst.
import { apiFetch } from "./connection.ts";
import { t, tLoose } from "./i18n.ts";
import { showToast } from "../kit/omp-toast.ts";
import { canSubmit, needsAccept, type RestartPlan, type RestartRun } from "./restart-logic.ts";

const BOX = "background:var(--omp-surface,#24272b);color:var(--omp-text,#e8eaed);border:1px solid var(--omp-border,#3a3f45);" +
  "padding:16px;width:min(520px,92vw);max-height:85vh;overflow:auto;font-size:12px;";
const BTN = "font:inherit;cursor:pointer;padding:5px 14px;border:1px solid var(--omp-border,#3a3f45);background:var(--omp-surface-raised,#2f3339);color:inherit;";

function el<K extends keyof HTMLElementTagNameMap>(tag: K, css = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  e.style.cssText = css;
  e.textContent = text;
  return e;
}

export async function openRestartDialog(target: "orchestrator" | "host", id: string, label: string, run?: RestartRun): Promise<void> {
  const overlay = el("div", "position:fixed;inset:0;z-index:2500;display:flex;align-items:center;justify-content:center;background:rgba(0,0,0,.55);");
  const box = el("div", BOX);
  box.setAttribute("role", "dialog");
  overlay.appendChild(box);
  const close = () => {
    overlay.remove();
    document.removeEventListener("keydown", onKey);
  };
  const onKey = (ev: KeyboardEvent) => {
    if (ev.key === "Escape") close();
  };
  document.addEventListener("keydown", onKey);
  document.body.appendChild(overlay);

  let plan: RestartPlan | null = null;
  let error = "";
  let accepted = false;
  let mode = "";
  let busy = false;
  let member = id;

  const load = async () => {
    plan = null;
    error = "";
    accepted = false;
    render();
    try {
      const res = await apiFetch(`/api/v1/admin/restart/plan?target=${target}&id=${encodeURIComponent(member)}`);
      if (res.ok) {
        plan = (await res.json()) as RestartPlan;
        member = plan.id;
        mode = plan.modes?.includes("agent") ? "agent" : plan.modes?.[0] ?? "";
      } else error = (await res.text()).trim();
    } catch (e) {
      error = String(e);
    }
    render();
  };

  const submit = async () => {
    if (!plan) return;
    busy = true;
    render();
    const res = await apiFetch("/api/v1/admin/restart", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ target, id: member, mode, confirm: true, acceptOutage: accepted }),
    });
    busy = false;
    if (res.ok) {
      showToast(t(plan.mode === "failover" ? "restart.startedRollout" : "restart.started"));
      close();
      return;
    }
    const text = (await res.text()).trim();
    try {
      error = (JSON.parse(text) as { findings?: string[] }).findings?.join("; ") ?? text;
    } catch {
      error = text;
    }
    render();
  };

  const list = (title: string, items: { instanceId: string; label?: string; role?: string; reason?: string }[]) => {
    const d = el("div", "margin:8px 0;");
    d.appendChild(el("div", "font-weight:600;", title));
    for (const i of items) {
      const reason = i.reason ? ` — ${tLoose(`hosts.maintReason.${i.reason}`)}` : "";
      d.appendChild(el("div", "color:var(--omp-text-dim);", `• ${i.role || i.label || i.instanceId}${reason}`));
    }
    return d;
  };

  const render = () => {
    box.replaceChildren();
    box.appendChild(el("div", "font-weight:600;font-size:14px;margin-bottom:10px;", t(target === "host" ? "restart.titleHost" : "restart.titleOrch", { p0: label })));

    if (plan?.members && plan.members.length > 1) {
      const row = el("label", "display:block;margin-bottom:8px;", t("restart.member") + " ");
      const sel = el("select", "font:inherit;");
      for (const m of plan.members) {
        const o = el("option", "", m.isLeader ? `${m.id} (${t("restart.leader")})` : m.id);
        o.value = m.id;
        o.selected = m.id === member;
        sel.appendChild(o);
      }
      sel.addEventListener("change", () => {
        member = sel.value;
        void load();
      });
      row.appendChild(sel);
      box.appendChild(row);
    }
    if (plan?.modes && plan.modes.length > 0) {
      for (const m of plan.modes) {
        const row = el("label", "display:block;margin-bottom:4px;cursor:pointer;");
        const radio = el("input", "margin-right:6px;");
        radio.type = "radio";
        radio.name = "restart-mode";
        radio.checked = mode === m;
        radio.addEventListener("change", () => {
          mode = m;
          render();
        });
        row.append(radio, t(m === "agent" ? "restart.modeAgent" : "restart.modeReboot"));
        box.appendChild(row);
      }
    }

    if (!plan && !error) box.appendChild(el("div", "color:var(--omp-text-dim);", t("restart.checking")));
    if (plan) {
      if (plan.blocked) box.appendChild(el("div", "margin:8px 0;color:var(--omp-danger,#e53935);", tLoose(`restart.blocked.${plan.blocked}`)));
      for (const n of plan.notes) box.appendChild(el("div", "margin:6px 0;", tLoose(`restart.note.${n}`)));
      if (plan.roles?.length) box.appendChild(list(t("restart.roles"), plan.roles));
      if (plan.instances?.length) box.appendChild(list(t("restart.instances"), plan.instances));
      if (run?.state === "blocked" && run.remaining?.length) box.appendChild(list(t("restart.lastBlocked"), run.remaining));
      if (needsAccept(plan, run) && !plan.blocked) {
        const row = el("label", "display:block;margin:10px 0;color:#e0a030;cursor:pointer;");
        const cb = el("input", "margin-right:6px;");
        cb.type = "checkbox";
        cb.checked = accepted;
        cb.addEventListener("change", () => {
          accepted = cb.checked;
          render();
        });
        row.append(cb, t("restart.accept"));
        box.appendChild(row);
      }
    }
    if (error) box.appendChild(el("div", "margin:8px 0;color:var(--omp-danger,#e53935);white-space:pre-wrap;", error));

    const actions = el("div", "display:flex;justify-content:flex-end;gap:8px;margin-top:12px;");
    const cancel = el("button", BTN, t("restart.cancel"));
    cancel.type = "button";
    cancel.addEventListener("click", close);
    const go = el("button", BTN, t("restart.go"));
    go.type = "button";
    go.disabled = busy || !plan || !canSubmit(plan, run, accepted, mode);
    if (!go.disabled) go.style.cssText += "background:var(--omp-error,#e53935);border-color:var(--omp-error,#e53935);color:#fff;";
    else go.style.opacity = "0.5";
    go.addEventListener("click", () => void submit());
    actions.append(cancel, go);
    box.appendChild(actions);
  };

  await load();
}
