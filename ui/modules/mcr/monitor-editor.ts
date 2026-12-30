// Editor der Überwachung (106.13d/e): Profil, Abweichungen und Reaktionsregeln. Gilt für Event (mit Regeln) und Leitung (nur Profil).
import { t } from "../host.ts";
import { field, h, input, note, select } from "./mcr-dom.ts";
import { CHECK_KINDS as CHECKS_ALL } from "./wall-logic.ts";
import { parseParam, paramText } from "./chain-logic.ts";
import { effectiveHold, isCustomized, PROFILES, SIMPLE_CHECKS, type SimpleCheck, withHold } from "./monitor-logic.ts";

export interface Reaction {
  id: string; name?: string; enabled?: boolean;
  trigger: { kinds?: string[]; minSeverity?: string; lines?: string[] };
  actions: string[]; gpio?: { target: string; pin: number }; panels?: number[];
  holdSeconds?: number; select?: string; fallback?: { mode?: string; lineId?: string };
}
export interface MonCfg { profile?: string; activation?: string; overrides?: Record<string, unknown>; reactions?: Reaction[]; runbook?: Record<string, string[]> }

export const ACTIONS = ["border", "pip", "notice", "panel", "gpio"] as const;

/** Die geladene Einstellung ohne die Felder, die die Maske selbst neu setzt. */
export function withoutEdited(cfg: MonCfg, withReactions: boolean): MonCfg {
  const out: MonCfg = { ...cfg };
  delete out.profile;
  delete out.overrides;
  if (withReactions) {
    delete out.activation;
    delete out.reactions;
  }
  return out;
}

export function monitorEditor(initial: MonCfg | null | undefined, opts: { withReactions: boolean; lines?: { id: string; name: string }[] }): { el: HTMLElement; read: () => MonCfg | null } {
  const cfg: MonCfg = JSON.parse(JSON.stringify(initial ?? {}));
  const prof0 = cfg.profile ?? "";
  const profile = select([...PROFILES.map((p) => ({ value: p, label: t(`mcr.mon.prof.${p || "default"}`) })), ...((PROFILES as readonly string[]).includes(prof0) ? [] : [{ value: prof0, label: prof0 }])], prof0);
  const activation = select([{ value: "", label: t("mcr.mon.actAlways") }, { value: "onAir", label: t("mcr.mon.actOnAir") }], cfg.activation === "onAir" ? "onAir" : "");
  let simple: Record<string, unknown> = {};
  const rest: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(cfg.overrides ?? {})) (k.endsWith(".holdSeconds") && SIMPLE_CHECKS.includes(k.split(".")[0] as SimpleCheck) ? simple : rest)[k] = v;
  const ov = input(Object.entries(rest).map(([k, v]) => `${k}=${paramText(v)}`).join(", "), { placeholder: "black.threshold=20, freeze.enabled=false" });
  const badge = h("span", { class: "mcr-chip", "data-custom": "true" }, t("mcr.mon.customized"));
  const holds = h("div", { class: "mcr-form-grid" });
  const drawHolds = () => {
    const off = profile.value === "off";
    badge.style.visibility = isCustomized(profile.value, { ...simple, ...rest }) ? "visible" : "hidden";
    holds.replaceChildren(...SIMPLE_CHECKS.map((c) => {
      const v = effectiveHold(profile.value, simple, c);
      const inp = input(v ?? "", { type: "number", min: "0", max: "3600", step: "0.5" });
      inp.disabled = off;
      inp.addEventListener("change", () => {
        if (inp.value !== "") simple = withHold(profile.value, simple, c, Number(inp.value));
        drawHolds();
      });
      return field(t(`mcr.mon.hold.${c}`), inp);
    }));
  };
  profile.addEventListener("change", () => { simple = {}; drawHolds(); });
  drawHolds();
  let rules: Reaction[] = cfg.reactions ?? [];
  const box = h("div", { class: "mcr-chain-body" });
  const drawRules = () => {
    box.replaceChildren(...rules.map((r, i) => {
      const name = input(r.name ?? r.id, { placeholder: t("mcr.mon.ruleName") });
      name.addEventListener("input", () => (r.name = name.value));
      // Auswahl mit den Namen der Wand; unbekannte, schon eingetragene Werte bleiben wählbar.
      const chipRow = (options: { value: string; label: string }[], current: string[], set: (v: string[]) => void) => {
        const all = [...options, ...current.filter((v) => !options.some((o) => o.value === v)).map((v) => ({ value: v, label: v }))];
        return h("div", { class: "mcr-quick" }, ...all.map((o) => {
          const b = h("button", { type: "button", class: "mcr-chip", "aria-pressed": String(current.includes(o.value)) }, o.label);
          b.addEventListener("click", () => {
            set(current.includes(o.value) ? current.filter((x) => x !== o.value) : [...current, o.value]);
            drawRules();
          });
          return b;
        }));
      };
      const kindOptions = [{ value: "signal", label: t("mcr.mon.kindSignal") }, ...CHECKS_ALL.map((c) => ({ value: `signal-${c}`, label: t(`mcr.check.${c}`) }))];
      const kinds = chipRow(kindOptions, r.trigger.kinds ?? [], (v) => (r.trigger.kinds = v.length ? v : undefined));
      const sev = select([{ value: "", label: t("mcr.mon.anySev") }, ...["info", "warning", "error", "critical"].map((x) => ({ value: x, label: t(`mcr.mon.sev.${x}`) }))], r.trigger.minSeverity ?? "");
      sev.addEventListener("change", () => (r.trigger.minSeverity = sev.value || undefined));
      // Leitungen stehen in der Regel mit Name oder Kennung; beides zählt als gewählt.
      const lineOptions = (opts.lines ?? []).map((l) => ({ value: (r.trigger.lines ?? []).includes(l.name) ? l.name : l.id, label: l.name }));
      const lines = chipRow(lineOptions, r.trigger.lines ?? [], (v) => (r.trigger.lines = v.length ? v : undefined));
      const names = (vals: string[] | undefined, options: { value: string; label: string }[], none: string) => (vals?.length ? vals.map((v) => options.find((o) => o.value === v)?.label ?? v).join(", ") : none);
      const sentence = h("div", { class: "mcr-hint" }, t("mcr.mon.sentence", { kinds: names(r.trigger.kinds, kindOptions, t("mcr.mon.anyKind")), lines: names(r.trigger.lines, lineOptions, t("mcr.mon.anyLine")), actions: r.actions.map((a) => t(`mcr.mon.act.${a}`)).join(", ") || t("mcr.mon.noAction") }));
      const acts = h("div", { class: "mcr-quick" }, ...ACTIONS.map((a) => {
        const b = h("button", { type: "button", class: "mcr-chip", "aria-pressed": String(r.actions.includes(a)) }, t(`mcr.mon.act.${a}`));
        b.addEventListener("click", () => {
          r.actions = r.actions.includes(a) ? r.actions.filter((x) => x !== a) : [...r.actions, a];
          drawRules();
        });
        return b;
      }));
      const hold = input(r.holdSeconds ?? 0, { type: "number", min: "0", max: "3600" });
      hold.addEventListener("input", () => (r.holdSeconds = Number(hold.value) || 0));
      const sel = select([{ value: "highest", label: t("mcr.mon.selHighest") }, { value: "latest", label: t("mcr.mon.selLatest") }], r.select ?? "highest");
      sel.addEventListener("change", () => (r.select = sel.value));
      const fbm = select([{ value: "empty", label: t("mcr.mon.fbEmpty") }, { value: "last", label: t("mcr.mon.fbLast") }, { value: "fixed", label: t("mcr.mon.fbFixed") }], r.fallback?.mode ?? "empty");
      const fbl = select([{ value: "", label: "–" }, ...(opts.lines ?? []).map((l) => ({ value: l.id, label: l.name }))], r.fallback?.lineId ?? "");
      const syncFb = () => {
        r.fallback = { mode: fbm.value, lineId: fbl.value || undefined };
        fbl.style.display = fbm.value === "fixed" ? "" : "none";
      };
      fbm.addEventListener("change", syncFb);
      fbl.addEventListener("change", syncFb);
      syncFb();
      const gt = input(r.gpio?.target ?? "", { placeholder: t("mcr.mon.gpioTarget") });
      const gp = input(r.gpio?.pin ?? "", { type: "number", min: "1", max: "64", placeholder: "Pin" });
      const syncG = () => (r.gpio = gt.value.trim() ? { target: gt.value.trim(), pin: Number(gp.value) || 0 } : undefined);
      gt.addEventListener("input", syncG);
      gp.addEventListener("input", syncG);
      const pn = input((r.panels ?? []).join(", "), { placeholder: t("mcr.mon.panelsPh") });
      pn.addEventListener("input", () => {
        const l = pn.value.split(",").map((x) => Number(x.trim())).filter((x) => Number.isInteger(x) && x > 0);
        r.panels = l.length ? l : undefined;
      });
      const panelRow = r.actions.includes("panel") ? h("div", { class: "mcr-form-grid" }, field(t("mcr.mon.panels"), pn, t("mcr.mon.panelsHint"))) : null;
      const del = h("button", { type: "button", class: "mcr-btn mcr-btn-sm mcr-btn-quiet", "aria-label": t("mcr.chain.remove") }, "✕");
      del.addEventListener("click", () => {
        rules.splice(i, 1);
        drawRules();
      });
      const gpioRow = r.actions.includes("gpio") ? h("div", { class: "mcr-form-grid" }, field(t("mcr.mon.gpioTarget"), gt), field("Pin", gp)) : null;
      const pipRow = r.actions.includes("pip") ? h("div", { class: "mcr-form-grid" }, field(t("mcr.mon.select"), sel), field(t("mcr.mon.fallback"), h("div", { class: "mcr-quick" }, fbm, fbl))) : null;
      return h("div", { class: "mcr-chain-stage" }, h("div", { class: "mcr-chain-head" }, name, del),
        h("div", { class: "mcr-form-grid" }, field(t("mcr.mon.kinds"), kinds), field(t("mcr.mon.minSev"), sev)), field(t("mcr.mon.lines"), lines), field(t("mcr.mon.actions"), acts), sentence,
        h("div", { class: "mcr-form-grid" }, field(t("mcr.mon.hold"), hold)), pipRow, panelRow, gpioRow);
    }));
    const add = h("button", { type: "button", class: "mcr-btn mcr-btn-sm" }, `+ ${t("mcr.mon.addRule")}`);
    add.addEventListener("click", () => {
      let n = 1;
      while (rules.some((r) => r.id === `regel-${n}`)) n++;
      rules.push({ id: `regel-${n}`, trigger: { kinds: ["signal"] }, actions: ["pip"], select: "highest", fallback: { mode: "empty" } });
      drawRules();
    });
    box.append(h("div", { class: "mcr-quick" }, add));
  };
  drawRules();
  const adv = h("details", { class: "mcr-adv" }, h("summary", {}, t("mcr.mon.advanced")), field(t("mcr.mon.overrides"), ov, t("mcr.mon.overridesHint")));
  const el = h("div", { class: "mcr-form" }, ...(opts.withReactions ? [field(t("mcr.mon.activation"), activation, t("mcr.mon.activationHint"))] : []),
    h("div", { class: "mcr-quick" }, field(t("mcr.mon.profile"), profile, t("mcr.mon.profileHint")), badge), note(t("mcr.mon.holdHint")), holds, adv,
    ...(opts.withReactions ? [h("h4", {}, t("mcr.mon.rules")), note(t("mcr.mon.rulesHint")), box] : []));
  return {
    el,
    read: () => {
      // Vom geladenen Objekt ausgehen: was diese Maske nicht zeigt (z. B. `runbook`), bleibt beim Speichern erhalten.
      const out: MonCfg = withoutEdited(cfg, opts.withReactions);
      if (profile.value.trim()) out.profile = profile.value.trim();
      const o: Record<string, unknown> = { ...simple };
      for (const part of ov.value.split(",")) {
        const [k, ...v] = part.split("=");
        if (k.trim() && v.length) o[k.trim()] = parseParam(v.join("="));
      }
      if (Object.keys(o).length) out.overrides = o;
      if (opts.withReactions && activation.value) out.activation = activation.value;
      if (opts.withReactions && rules.length) out.reactions = rules.map((r) => ({ ...r, name: r.name === r.id ? undefined : r.name }));
      return Object.keys(out).length ? out : null;
    },
  };
}
