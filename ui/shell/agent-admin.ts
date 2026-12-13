// KI-Zugang, Verwaltung (Administration → KI-Zugang): Not-Aus, Einstellungen, Auswahl der Aktionen eigener Nodes, die als
// Einstellung gelten, und alle aktiven Zugänge. Gespeichert wird nur über „Speichern“.
import { confirmDialog } from "../kit/omp-confirm.ts";
import { showToast } from "../kit/omp-toast.ts";
import { checkRow } from "./dialog-kit.ts";
import { t } from "./i18n.ts";
import { type ActionDescriptor, actionRows, type AgentAccess, toggleAction, visibleText } from "./agent-logic.ts";
import { accessCard, button, CARD, DIM, el, getJSON, send } from "./agent-ui.ts";

interface Settings {
  killSwitch: boolean;
  hideLabels: boolean;
  releasedText: string[];
  selfApproveConfig: boolean;
  selfApproveOnAir: boolean;
  notifyLeadHours: number;
  ratePerSecond: number;
  burst: number;
  concurrent: number;
  configActions: string[];
}

/** Ein Node-Typ mit laufender eigener Instanz — nur daher ist bekannt, welche Aktionen er hat. */
interface NodeType {
  type: string;
  nodeId: string;
}

async function runningNativeTypes(): Promise<NodeType[]> {
  const [catalog, instances, nodes] = await Promise.all([
    getJSON<{ type: string; origin?: string }[]>("/api/v1/catalog"),
    getJSON<{ id: string; type: string }[]>("/api/v1/instances"),
    getJSON<{ id: string; instance_id?: string }[]>("/api/v1/nodes"),
  ]);
  const native = new Set((catalog ?? []).filter((c) => c.origin === "native").map((c) => c.type));
  const byType = new Map<string, string>();
  for (const i of instances ?? []) {
    const node = (nodes ?? []).find((n) => n.instance_id === i.id);
    if (node && native.has(i.type) && !byType.has(i.type)) byType.set(i.type, node.id);
  }
  return [...byType].map(([type, nodeId]) => ({ type, nodeId })).sort((a, b) => a.type.localeCompare(b.type));
}

/** Auswahl statt Freitext: Node-Typ wählen, Parameter und Methoden ankreuzen. */
function actionEditor(start: string[], changed: () => void): { el: HTMLElement; value: () => string[] } {
  let selected = [...start];
  const root = el("div", CARD);
  root.setAttribute("data-role", "agent-action-editor");
  const select = el("select", "min-width:260px;");
  const filter = el("input", "flex:1;min-width:140px;");
  filter.type = "search";
  filter.placeholder = t("agent.edit.filter");
  const list = el("div", "max-height:260px;overflow:auto;border:1px solid var(--omp-border);border-radius:var(--omp-radius);padding:6px;margin:8px 0;");
  const chips = el("div", "display:flex;flex-wrap:wrap;gap:6px;");
  let types: NodeType[] = [];
  let desc: ActionDescriptor | null = null;

  const drawChips = () => {
    chips.replaceChildren(...selected.map((key) => {
      const chip = button(`${visibleText(key)} ✕`, () => set(key, false));
      chip.title = t("agent.edit.remove");
      return chip;
    }));
    if (!selected.length) chips.append(el("div", DIM, t("agent.edit.none")));
  };
  const drawList = () => {
    if (!desc) {
      list.replaceChildren(el("div", DIM, t(types.length ? "agent.edit.pick" : "agent.edit.noRunning")));
      return;
    }
    const q = filter.value.trim().toLowerCase();
    const rows = actionRows(desc, select.value, selected).filter((r) => r.name.toLowerCase().includes(q));
    list.replaceChildren(...rows.map((r) => {
      const detail = r.kind === "method" ? t("agent.method") : `${t("agent.param")} · ${r.type}${r.unit ? ` · ${r.unit}` : ""}`;
      const row = checkRow(`${visibleText(r.name)} — ${visibleText(detail)}${r.locked ? ` · ${t("agent.edit.byNode")}` : ""}`, r.checked, false);
      row.box.disabled = r.locked;
      row.box.addEventListener("change", () => set(r.key, row.box.checked));
      return row.row;
    }));
    if (!rows.length) list.append(el("div", DIM, t("agent.edit.nothing")));
  };
  function set(key: string, on: boolean) {
    selected = toggleAction(selected, key, on);
    changed();
    drawChips();
    const top = list.scrollTop;
    drawList();
    list.scrollTop = top;
  }
  select.addEventListener("change", async () => {
    const type = types.find((x) => x.type === select.value);
    desc = type ? await getJSON<ActionDescriptor>(`/api/v1/nodes/${encodeURIComponent(type.nodeId)}/descriptor`) : null;
    drawList();
  });
  filter.addEventListener("input", drawList);
  // Die Auswahl im Kästchen ist keine Einstellung: nur set() markiert Änderungen.
  for (const e of [select, filter]) e.addEventListener("input", (ev) => ev.stopPropagation());

  const controls = el("div", "display:flex;flex-wrap:wrap;gap:8px;");
  controls.append(select, filter);
  root.append(el("div", DIM, t("agent.edit.help")), controls, list, el("div", DIM + "margin-bottom:4px;", t("agent.edit.chosen")), chips);
  void runningNativeTypes().then((found) => {
    types = found;
    select.replaceChildren(new Option(t("agent.edit.type"), ""), ...found.map((x) => new Option(x.type, x.type)));
    drawList();
  });
  drawChips();
  drawList();
  return { el: root, value: () => selected };
}

export class AgentAdmin {
  readonly el = el("div", "max-width:760px;");
  #dirty = false;

  /** Beim Öffnen des Reiters; ungespeicherte Eingaben bleiben stehen. */
  start() {
    if (!this.#dirty) void this.#render();
  }

  async #render() {
    const [s, all] = await Promise.all([
      getJSON<Settings>("/api/v1/admin/agent-access/settings"),
      getJSON<AgentAccess[]>("/api/v1/admin/agent-access"),
    ]);
    if (!s) {
      this.el.replaceChildren(el("div", DIM, t("agent.unavailable")));
      return;
    }
    const put = async (patch: Partial<Settings>) => {
      if (await send("PUT", "/api/v1/admin/agent-access/settings", { ...s, ...patch })) {
        this.#dirty = false;
        showToast(t("agent.saved"), { variant: "info" });
        await this.#render();
      }
    };
    const kill = button(t(s.killSwitch ? "agent.kill.off" : "agent.kill.on"), async () => {
      if (!s.killSwitch && !(await confirmDialog(t("agent.kill.ask"), { confirmLabel: t("agent.kill.on") }))) return;
      // Not-Aus ändert nur den Schalter: ungespeicherte Einstellungen werden nicht mitgespeichert.
      await put({ killSwitch: !s.killSwitch });
    }, s.killSwitch ? "omp-btn-primary" : "omp-btn");

    const boxes = {
      hideLabels: checkRow(t("agent.set.hideLabels"), s.hideLabels, false),
      titles: checkRow(t("agent.set.titles"), s.releasedText.includes("titles"), false),
      logs: checkRow(t("agent.set.logs"), s.releasedText.includes("logs"), false),
      values: checkRow(t("agent.set.values"), s.releasedText.includes("values"), false),
      selfConfig: checkRow(t("agent.set.selfConfig"), s.selfApproveConfig, false),
      selfOnAir: checkRow(t("agent.set.selfOnAir"), s.selfApproveOnAir, false),
    };
    const lead = el("input", "width:90px;");
    lead.type = "number";
    lead.min = "1";
    lead.value = String(s.notifyLeadHours);
    const actions = actionEditor(s.configActions, () => (this.#dirty = true));
    const form = el("div", "margin-top:8px;");
    const general = el("div", CARD);
    general.append(...Object.values(boxes).map((b) => b.row), el("div", DIM, t("agent.set.lead")), lead);
    form.append(
      general,
      el("div", "font-weight:600;margin:8px 0 6px;", t("agent.set.configActions")),
      actions.el,
      button(t("agent.save"), () =>
        put({
          hideLabels: boxes.hideLabels.box.checked,
          releasedText: (["titles", "logs", "values"] as const).filter((k) => boxes[k].box.checked),
          selfApproveConfig: boxes.selfConfig.box.checked,
          selfApproveOnAir: boxes.selfOnAir.box.checked,
          notifyLeadHours: Number(lead.value) || 24,
          configActions: actions.value(),
        }), "omp-btn-primary"),
    );
    general.addEventListener("input", () => (this.#dirty = true));

    const active = (all ?? []).filter((a) => a.status === "active");
    this.el.replaceChildren(
      kill,
      form,
      el("div", "font-weight:600;margin:16px 0 6px;", t("agent.allAccesses")),
      ...active.map((a) => accessCard(a, false, `/api/v1/admin/agent-access/${a.id}`, () => this.#render())),
      ...(active.length ? [] : [el("div", DIM, t("agent.mine.none"))]),
    );
  }
}
