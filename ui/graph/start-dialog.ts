// Startdialog des Node-Katalogs: Name (optional), Zielhost, I/O-Port und die Einstellungen des Node-Typs, bevor die Instanz startet.
// Ersetzt die Eingabefelder in der Katalogkarte und die reine Sicherheitsabfrage. Der Dialog führt den Start selbst aus (`submit`) und
// bleibt bei einem Fehler offen, mit der Meldung des Orchestrators, damit nichts neu eingegeben werden muss.

import { costCenterSelect } from "../kit/cost-center-select.ts";
import { setRule } from "../kit/validate.ts";
import { apiFetch } from "../shell/connection.ts";
import { classify, type ErrorCode, helpBlock, loadErrorCodes } from "../shell/errorcodes.ts";
import { t } from "../shell/i18n.ts";
import { groupOptions, hintFor, inputKind, type OptionDef } from "../shell/settings-logic.ts";
import { createCardWizard } from "./capture-card-wizard.ts";
import { buildStartBody, emptyMeaning, findPairs, type OptionPair, presetFor, RATES, RESOLUTIONS, type StartBody, type StartForm, valuesForPreset } from "./start-dialog-logic.ts";

export interface StartDialogEntry {
  type: string;
  label: string;
  version?: string;
  description?: string;
  expectedResources?: string;
}

export interface StartDialogHost {
  id: string;
  label: string;
  online: boolean;
  /** Tooltip (Zeit der letzten Telemetrie o. ä.). */
  title?: string;
}

export interface StartDialogOptions {
  entry: StartDialogEntry;
  hosts: StartDialogHost[];
  /** Capture-Karte: Anschlüsse der erkannten Karten wählen (Assistent). */
  captureCard: boolean;
  /** Zusatzzeile unter dem Host (z. B. Profil-Ampel); wird bei jeder Host-Wahl neu befüllt. */
  fillProfile?: (target: HTMLElement, hostId: string) => void;
  /** Führt den Start aus; Rückgabe = Fehlermeldung (Dialog bleibt offen) oder null (Dialog schließt). */
  submit: (body: StartBody) => Promise<string | null>;
}

function el<K extends keyof HTMLElementTagNameMap>(tag: K, css = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (css) e.style.cssText = css;
  if (text) e.textContent = text;
  return e;
}

const DIM = "color:var(--omp-text-dim);";
const INPUT = "box-sizing:border-box;width:100%;padding:5px 8px;font:inherit;color:inherit;background:var(--omp-surface-raised,#2f3339);border:1px solid var(--omp-border,#3a3f45);border-radius:0;";

function labelled(label: string, control: HTMLElement, hint = ""): HTMLElement {
  const w = el("label", "display:flex;flex-direction:column;gap:3px;margin-bottom:10px;");
  w.append(el("span", "font-size:11px;letter-spacing:.05em;text-transform:uppercase;" + DIM, label), control);
  if (hint) w.append(el("span", "font-size:11px;" + DIM, hint));
  return w;
}

/** Namen der getrennten MXL-Domains (ohne Standarddomain); leer bei Fehler oder wenn es keine gibt. */
async function loadDomains(): Promise<string[]> {
  try {
    const res = await apiFetch("/api/v1/admin/mxl/domains");
    if (!res.ok) return [];
    const body = (await res.json()) as { domains?: { name: string; default?: boolean }[] };
    return (body.domains ?? []).filter((d) => !d.default).map((d) => d.name);
  } catch {
    return [];
  }
}

async function loadOptions(type: string): Promise<OptionDef[]> {
  try {
    const res = await apiFetch("/api/v1/admin/settings/nodes");
    if (!res.ok) return [];
    const body = (await res.json()) as { types?: { type: string; options?: OptionDef[] }[] };
    return body.types?.find((x) => x.type === type)?.options ?? [];
  } catch {
    return [];
  }
}

/** Öffnet den Dialog. Löst mit true auf, wenn gestartet wurde, mit false bei Abbruch. */
export function openStartDialog(opts: StartDialogOptions): Promise<boolean> {
  return new Promise((resolve) => {
    const form: StartForm = { name: "", hostId: "", ioCardType: "", ioPorts: [], options: {} };
    let hostSelectChanged: () => void = () => {};
    const wizard = opts.captureCard ? createCardWizard((card, ports) => {
      form.ioCardType = card;
      form.ioPorts = ports;
      refreshOk();
    }, (elements) => {
      form.options.OMP_CARD_ELEMENTS = elements;
      refreshOk();
    }) : null;

    const root = el("div", "position:fixed;inset:0;z-index:3000;display:flex;align-items:center;justify-content:center;font-family:var(--omp-font,system-ui,sans-serif);font-size:var(--omp-font-size-sm,12px);");
    root.setAttribute("data-role", "start-dialog");
    const backdrop = el("div", "position:absolute;inset:0;background:rgba(0,0,0,.5);");
    const dlg = el("div", "position:relative;display:flex;flex-direction:column;max-height:88vh;width:min(94vw,520px);background:var(--omp-surface,#24272b);color:var(--omp-text,#e8eaed);border:1px solid var(--omp-border,#3a3f45);border-radius:0;box-shadow:0 4px 16px rgba(0,0,0,.4);");
    dlg.setAttribute("role", "dialog");
    dlg.setAttribute("aria-modal", "true");

    const title = opts.entry.version ? `${opts.entry.label} (${opts.entry.version})` : opts.entry.label;
    const head = el("div", "padding:14px 16px 8px;");
    head.append(el("div", "font-size:15px;font-weight:600;", t("flow.sd.title", { p0: title })));
    if (opts.entry.description) head.append(el("div", "margin-top:4px;" + DIM, opts.entry.description));
    if (opts.entry.expectedResources) head.append(el("div", "font-style:italic;" + DIM, `~ ${opts.entry.expectedResources}`));

    const body = el("div", "padding:8px 16px;overflow:auto;");

    const nameInput = el("input", INPUT);
    nameInput.type = "text";
    nameInput.autocomplete = "off";
    nameInput.placeholder = t("flow.sd.namePh");
    nameInput.addEventListener("input", () => (form.name = nameInput.value));
    body.append(labelled(t("flow.sd.name"), nameInput, t("flow.sd.nameHint")));
    const ccBox = el("div", "");
    body.append(ccBox);
    void costCenterSelect(apiFetch, t("kst.asAssigned")).then((s) => {
      if (!s) return;
      s.style.cssText = INPUT;
      s.addEventListener("change", () => (form.costCenterId = s.value || undefined));
      ccBox.append(labelled(t("kst.label"), s));
    });

    if (opts.hosts.length > 0) {
      const sel = el("select", INPUT);
      const local = el("option", "", t("flow.sd.local"));
      local.value = "";
      sel.append(local);
      for (const h of opts.hosts) {
        const o = el("option", h.online ? "" : "color:#e05252;", h.online ? `● ${h.label}` : t("flow.390d13", { p0: h.label }));
        o.value = h.id;
        if (h.title) o.title = h.title;
        sel.append(o);
      }
      const profile = el("div", "font-size:11px;margin-top:2px;");
      sel.addEventListener("change", () => {
        form.hostId = sel.value;
        hostSelectChanged();
        wizard?.setHost(form.hostId);
        profile.textContent = "";
        opts.fillProfile?.(profile, form.hostId);
      });
      body.append(labelled(t("flow.ada9a7"), sel), profile);
      opts.fillProfile?.(profile, "");
    } else if (opts.fillProfile) {
      const profile = el("div", "font-size:11px;margin:-6px 0 10px;");
      body.append(profile);
      opts.fillProfile(profile, "");
    }

    // „Passt das?“ aus Erfahrungswerten: warnt, sperrt nie.
    const fit = el("div", "font-size:11px;margin:2px 0 10px;min-height:1.4em;");
    body.append(fit);
    const showFit = async () => {
      const host = form.hostId;
      const res = await apiFetch(`/api/v1/diag/fit?type=${encodeURIComponent(opts.entry.type)}&host=${encodeURIComponent(host)}`).catch(() => null);
      if (!res?.ok || host !== form.hostId) return;
      const f = await res.json() as { verdict: "ok" | "tight" | "over" | "unknown"; confidence: string; needCpu: number; hostCpu: number; days: number };
      if (f.verdict === "unknown") {
        fit.textContent = t("flow.sd.fit.unknown");
        return;
      }
      fit.style.color = f.verdict === "over" ? "var(--omp-error,#e05252)" : f.verdict === "tight" ? "var(--omp-warning,#e8a33d)" : "var(--omp-text-dim)";
      fit.textContent = t(`flow.sd.fit.${f.verdict}`, { need: Math.round(f.needCpu), host: Math.round(f.hostCpu), days: f.days });
    };
    void showFit();
    body.querySelector("select")?.addEventListener("change", () => void showFit());

    // Getrennte MXL-Domains (Kap. 103): nur anbieten, wenn es welche gibt und die Instanz lokal läuft.
    const domainBox = el("div", "");
    body.append(domainBox);
    const isBridge = opts.entry.type === "omp-mxl-bridge";
    const renderDomain = (names: string[]) => {
      domainBox.replaceChildren();
      if (names.length === 0 || form.hostId) {
        form.domain = "";
        form.targetDomain = "";
        refreshOk();
        return;
      }
      const sel = el("select", INPUT);
      for (const n of ["", ...names]) {
        const o = el("option", "", n === "" ? t("flow.sd.domainDefault") : n);
        o.value = n;
        sel.append(o);
      }
      sel.value = form.domain ?? "";
      sel.addEventListener("change", () => {
        form.domain = sel.value;
        refreshOk();
      });
      domainBox.append(labelled(isBridge ? t("flow.sd.bridgeIn") : t("flow.sd.domain"), sel, t("flow.sd.domainHint")));
      if (isBridge) {
        // Domain-Brücke: Zieldomain wählen (Pflicht, muss von der eigenen abweichen).
        const target = el("select", INPUT);
        for (const n of ["", "default", ...names]) {
          const o = el("option", "", n === "" ? t("flow.sd.bridgePick") : n === "default" ? t("flow.sd.domainDefault") : n);
          o.value = n;
          target.append(o);
        }
        target.value = form.targetDomain ?? "";
        target.addEventListener("change", () => {
          form.targetDomain = target.value;
          refreshOk();
        });
        domainBox.append(labelled(t("flow.sd.bridgeOut"), target, t("flow.sd.bridgeHint")));
      }
      refreshOk();
    };
    let domainNames: string[] = [];
    void loadDomains().then((n) => {
      domainNames = n;
      renderDomain(domainNames);
    });
    hostSelectChanged = () => renderDomain(domainNames);

    if (wizard) body.append(wizard.element);

    // Einstellungen des Node-Typs (Schema aus node-options.json) — werden nachgeladen, der Dialog ist sofort bedienbar.
    const settings = el("div", "margin-top:4px;");
    body.append(settings);
    void loadOptions(opts.entry.type).then((defs) => {
      settings.replaceChildren();
      if (defs.length === 0) return;
      const box = el("details", "border-top:1px solid var(--omp-border,#3a3f45);padding-top:8px;");
      box.open = true;
      box.append(el("summary", "cursor:pointer;font-weight:600;margin-bottom:6px;", t("flow.sd.settings", { p0: defs.length })));
      box.append(el("div", "margin-bottom:8px;" + DIM, t("flow.sd.settingsHint")));
      // Auflösung und Bildrate als Auswahl: Breite/Höhe bzw. Zähler/Nenner stehen sonst als vier Zahlenfelder nebeneinander (Nutzerfund 2026-10-27).
      const pairs = findPairs(defs.map((d) => d.key));
      const pairOfFirst = new Map(pairs.map((p) => [p.first, p]));
      const pairSecond = new Set(pairs.map((p) => p.second));
      const defByKey = new Map(defs.map((d) => [d.key, d]));
      const pairRow = (pair: OptionPair): HTMLElement => {
        const d1 = defByKey.get(pair.first)!, d2 = defByKey.get(pair.second)!;
        const sel = el("select", INPUT);
        const std = el("option", "", t("flow.sd.presetDefault"));
        std.value = "";
        sel.append(std);
        (pair.kind === "resolution" ? RESOLUTIONS : RATES).forEach((r, i) => {
          const o = el("option", "", pair.kind === "resolution" ? r.label : t("flow.sd.fps", { p0: r.label }));
          o.value = String(i);
          sel.append(o);
        });
        const custom = el("option", "", t("flow.sd.presetCustom"));
        custom.value = "custom";
        sel.append(custom);
        const mk = (label: string, def: OptionDef): HTMLElement => {
          const i = el("input", INPUT);
          i.type = "number";
          if (def.min !== undefined) i.min = String(def.min);
          if (def.max !== undefined) i.max = String(def.max);
          i.addEventListener("input", () => {
            form.options[def.key] = i.value;
            sel.value = presetFor(pair.kind, form.options[pair.first] ?? "", form.options[pair.second] ?? "");
          });
          return labelled(label, i);
        };
        const l1 = pair.kind === "resolution" ? t("flow.sd.width") : t("flow.sd.rateNum");
        const l2 = pair.kind === "resolution" ? t("flow.sd.height") : t("flow.sd.rateDen");
        const f1 = mk(l1, d1), f2 = mk(l2, d2);
        const own = el("div", "display:none;gap:10px;");
        own.append(f1, f2);
        const apply = () => {
          const v = valuesForPreset(pair.kind, sel.value);
          if (v) {
            form.options[pair.first] = v[0];
            form.options[pair.second] = v[1];
            (f1.querySelector("input") as HTMLInputElement).value = v[0];
            (f2.querySelector("input") as HTMLInputElement).value = v[1];
          }
          own.style.display = sel.value === "custom" ? "flex" : "none";
        };
        sel.addEventListener("change", apply);
        const row = labelled(pair.kind === "resolution" ? t("flow.sd.resolution") : t("flow.sd.rate"), sel, pair.kind === "resolution" ? t("flow.sd.resolutionHint") : t("flow.sd.rateHint"));
        row.dataset.optionKey = pair.first;
        row.append(own);
        return row;
      };
      for (const [group, list] of groupOptions(defs)) {
        box.append(el("div", "margin:8px 0 4px;font-weight:600;" + DIM, group));
        for (const o of list) {
          if (pairSecond.has(o.key)) continue;
          // Hersteller und Elementnamen setzt der Assistent aus der gewählten Karte.
          if (opts.captureCard && (o.key === "OMP_CARD_VENDOR" || o.key === "OMP_CARD_ELEMENTS")) continue;
          const pair = pairOfFirst.get(o.key);
          if (pair) {
            box.append(pairRow(pair));
            continue;
          }
          let control: HTMLInputElement | HTMLSelectElement;
          const meaning = emptyMeaning(o);
          if (inputKind(o) === "select") {
            const s = el("select", INPUT);
            const std = el("option", "", meaning.text ? t("flow.sd.emptyIs", { p0: meaning.text }) : t("flow.sd.emptyDefault"));
            std.value = "";
            s.append(std);
            for (const c of o.choices ?? []) {
              const op = el("option", "", c.label ?? c.value);
              op.value = c.value;
              s.append(op);
            }
            control = s;
          } else {
            const i = el("input", INPUT);
            i.type = inputKind(o) === "number" ? "number" : "text";
            if (o.min !== undefined) i.min = String(o.min);
            if (o.max !== undefined) i.max = String(o.max);
            const rule = { host: "host", port: "port", url: "url", path: "path", int: "int", string: "", enum: "", float: "" }[o.type];
            if (rule) setRule(i, rule);
            i.autocomplete = "off";
            i.placeholder = meaning.text ? t("flow.sd.emptyIs", { p0: meaning.text }) : o.placeholder || t("flow.sd.emptyDefault");
            control = i;
          }
          control.addEventListener("input", () => (form.options[o.key] = control.value));
          control.addEventListener("change", () => (form.options[o.key] = control.value));
          const row = labelled(o.label, control, [o.description, hintFor(o)].filter(Boolean).join(" · "));
          row.dataset.optionKey = o.key;
          box.append(row);
        }
      }
      settings.append(box);
    });

    const error = el("div", "padding:0 16px;color:var(--omp-error,#e55);white-space:pre-wrap;");
    error.setAttribute("role", "alert");
    // Fehlercode zur Meldung (Ursache und Lösungsschritte), sobald der Katalog da ist.
    const errorHelp = el("div", "padding:0 16px 6px;");
    let codes: ErrorCode[] = [];
    void loadErrorCodes().then((c) => (codes = c));
    const actions = el("div", "display:flex;justify-content:flex-end;gap:8px;padding:12px 16px;border-top:1px solid var(--omp-border,#3a3f45);");
    const btnCss = "cursor:pointer;font:inherit;padding:6px 14px;border-radius:0;border:1px solid var(--omp-border,#3a3f45);background:var(--omp-surface-raised,#2f3339);color:inherit;";
    let busy = false;
    const cancel = el("button", btnCss, t("kit.cancel"));
    cancel.type = "button";
    const ok = el("button", btnCss + "background:var(--omp-info,#4285f4);border-color:var(--omp-info,#4285f4);color:#fff;", t("flow.confirmStartLabel"));
    ok.type = "button";
    actions.append(cancel, ok);
    // Capture-Karte: ohne gewählten Anschluss gibt es nichts zu starten.
    function refreshOk() {
      // SDK-Karten anderer Hersteller laufen über ein Plugin des Betreibers: ohne dessen Elementnamen kann die Instanz nicht starten.
      const needsElements = form.ioCardType === "matrox" && (form.options.OMP_CARD_ELEMENTS ?? "").split(",").filter((x) => x.trim()).length !== 4;
      // Domain-Brücke: ohne Zieldomain (oder mit der eigenen Domain als Ziel) gibt es nichts zu überbrücken.
      const ownDomain = form.domain && form.domain !== "" ? form.domain : "default";
      const bridgeBad = opts.entry.type === "omp-mxl-bridge" && (!form.targetDomain || form.targetDomain === ownDomain);
      ok.disabled = busy || bridgeBad || (opts.captureCard && (form.ioPorts.length === 0 || needsElements));
    }
    refreshOk();
    dlg.append(head, body, error, errorHelp, actions);
    root.append(backdrop, dlg);

    const close = (started: boolean) => {
      document.removeEventListener("keydown", onKey, true);
      root.remove();
      resolve(started);
    };
    const start = async () => {
      if (busy) return;
      busy = true;
      refreshOk();
      error.textContent = "";
      errorHelp.replaceChildren();
      const msg = await opts.submit(buildStartBody(opts.entry.type, opts.entry.version, form));
      busy = false;
      refreshOk();
      if (msg) {
        error.textContent = msg;
        const code = classify(codes, msg);
        if (code) errorHelp.append(el("div", `font-weight:600;color:var(--omp-text,#e8eaed);`, `${code.code} — ${code.title}`), helpBlock(code));
      } else close(true);
    };
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === "Escape") {
        ev.stopPropagation();
        close(false);
      } else if (ev.key === "Enter" && (ev.target as HTMLElement).tagName === "INPUT" && !(ev.target as HTMLInputElement).closest("details")) {
        void start();
      }
    };
    document.addEventListener("keydown", onKey, true);
    backdrop.addEventListener("click", () => close(false));
    cancel.addEventListener("click", () => close(false));
    ok.addEventListener("click", () => void start());
    document.body.append(root);
    nameInput.focus();
  });
}
