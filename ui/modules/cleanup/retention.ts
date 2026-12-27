// <omp-cleanup-retention> — Aufbewahrungsfristen der Datenbank und Logdateien: Bestand, Fälliges, Frist ändern, jetzt aufräumen.
import { apiFetch, confirmDialog, showToast, t } from "../host.ts";
import { fmtBytes } from "./logic.ts";
import { btn, card, DIM, el, fmtTime, HOST, INPUT, jsonOrThrow, post, table } from "./ui.ts";

interface Setting { key: string; label: string; description: string; unit: string; min: number; max: number; value: string; default: string; changed: boolean }
interface Policy { id: string; settingKey: string; unit: string; value: number; lastRun?: string; lastDeleted: number; lastError?: string; tables: { table: string; rows: number; expired: number; bytes: number }[] }
interface LogFile { name: string; bytes: number; archives: number; archiveBytes: number; modified: string }

export class CleanupRetention extends HTMLElement {
  #body = el("div");

  connectedCallback() {
    this.style.cssText = HOST;
    if (!this.contains(this.#body)) this.append(this.#body);
    void this.#load();
  }

  async #load() {
    try {
      const [r, l] = await Promise.all([
        apiFetch("/api/v1/cleanup/retention").then((x) => jsonOrThrow<{ policies: Policy[]; settings: Record<string, Setting> }>(x)),
        apiFetch("/api/v1/cleanup/logs").then((x) => jsonOrThrow<{ dir: string; files: LogFile[]; settings: Record<string, Setting> }>(x)),
      ]);
      this.#body.replaceChildren(this.#database(r.policies, r.settings), this.#logs(l.dir, l.files, l.settings));
    } catch (e) {
      this.#body.replaceChildren(el("div", "color:var(--omp-danger,#d44);", t("clean.err.load", { p0: (e as Error).message })));
    }
  }

  /** Eingabefeld für einen Wert; leer = Standard. */
  #input(s: Setting, inputs: Map<string, { s: Setting; i: HTMLInputElement }>): HTMLElement {
    const i = el("input", INPUT + "width:90px;") as HTMLInputElement;
    i.type = "number"; i.min = String(s.min); i.max = String(s.max); i.step = "1"; i.value = s.value; i.placeholder = s.default;
    i.setAttribute("data-role", `setting-${s.key}`);
    inputs.set(s.key, { s, i });
    const w = el("div", "display:flex;gap:6px;align-items:center;white-space:nowrap;");
    w.append(i, el("span", DIM, t(`clean.unit.${s.unit}`)));
    return w;
  }

  async #save(inputs: Map<string, { s: Setting; i: HTMLInputElement }>) {
    const changed = [...inputs.values()].filter(({ s, i }) => i.value !== s.value);
    if (!changed.length) return showToast(t("clean.ret.nothingChanged"));
    for (const { s, i } of changed) {
      const res = await apiFetch(`/api/v1/cleanup/settings/${s.key}`, { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ value: i.value }) });
      if (!res.ok) return showToast(`${s.key}: ${((await res.json().catch(() => ({}))) as { error?: string }).error ?? res.status}`);
    }
    showToast(t("clean.saved"));
    await this.#load();
  }

  async #run(id: string, label: string) {
    if (!await confirmDialog(t("clean.ret.confirm", { p0: label }), { confirmLabel: t("clean.ret.runNow") })) return;
    try {
      const r = await jsonOrThrow<{ deleted: Record<string, number> }>(await post("/api/v1/cleanup/retention/run", { id }));
      showToast(t("clean.ret.done", { p0: Object.values(r.deleted).reduce((a, b) => a + b, 0) }));
    } catch (e) { showToast((e as Error).message); }
    await this.#load();
  }

  #database(policies: Policy[], settings: Record<string, Setting>): HTMLElement {
    const c = card(t("clean.ret.title"), t("clean.ret.hint"));
    const inputs = new Map<string, { s: Setting; i: HTMLInputElement }>();
    c.append(table([t("clean.col.area"), t("clean.col.keep"), t("clean.col.rows"), t("clean.col.expired"), t("clean.col.size"), t("clean.col.lastRun"), ""], policies.map((p) => {
      const s = settings[p.settingKey];
      const name = el("div");
      name.append(el("div", "font-weight:600;", t(`clean.pol.${p.id}`)), el("div", DIM + "max-width:52ch;", s ? t(`clean.set.${s.key}`) : ""));
      const sum = (k: "rows" | "expired" | "bytes") => p.tables.reduce((a, x) => a + x[k], 0);
      const last = el("div");
      last.append(el("div", "", p.lastRun ? fmtTime(p.lastRun) : "–"));
      if (p.lastRun) last.append(el("div", DIM, t("clean.ret.deleted", { p0: p.lastDeleted })));
      if (p.lastError) last.append(el("div", "color:var(--omp-danger,#d44);", p.lastError));
      const run = btn(t("clean.ret.runNow"), () => void this.#run(p.id, t(`clean.pol.${p.id}`)), { disabled: p.value <= 0 || sum("expired") === 0, role: `run-${p.id}` });
      return [name, s ? this.#input(s, inputs) : "–", String(sum("rows")), p.value <= 0 ? t("clean.ret.keepForever") : String(sum("expired")), fmtBytes(sum("bytes")), last, run];
    })));
    const actions = el("div", "display:flex;gap:8px;margin-top:10px;");
    actions.append(btn(t("clean.save"), () => void this.#save(inputs), { role: "retention-save" }), btn(t("clean.ret.runAll"), () => void this.#run("", t("clean.ret.all")), { role: "run-all" }));
    c.append(actions);
    return c;
  }

  #logs(dir: string, files: LogFile[], settings: Record<string, Setting>): HTMLElement {
    const c = card(t("clean.log.title"), t("clean.log.hint", { p0: dir }));
    const inputs = new Map<string, { s: Setting; i: HTMLInputElement }>();
    const grid = el("div", "display:grid;grid-template-columns:max-content max-content;gap:6px 16px;align-items:center;margin-bottom:10px;");
    for (const k of ["OMP_LOG_FILE_MAX_MB", "OMP_LOG_FILE_KEEP", "OMP_BACKUP_KEEP"]) {
      const s = settings[k];
      if (s) grid.append(el("label", "", t(`clean.label.${k}`)), this.#input(s, inputs));
    }
    const actions = el("div", "display:flex;gap:8px;margin-bottom:10px;");
    actions.append(btn(t("clean.save"), () => void this.#save(inputs), { role: "logs-save" }), btn(t("clean.log.rotate"), async () => {
      if (!await confirmDialog(t("clean.log.confirm"), { confirmLabel: t("clean.log.rotate") })) return;
      try { await jsonOrThrow(await post("/api/v1/cleanup/logs/rotate", {})); showToast(t("clean.log.done")); } catch (e) { showToast((e as Error).message); }
      await this.#load();
    }, { role: "logs-rotate" }));
    c.append(grid, actions, table([t("clean.col.file"), t("clean.col.size"), t("clean.col.archives"), t("clean.col.changed")],
      files.map((f) => [f.name, fmtBytes(f.bytes), f.archives ? `${f.archives} (${fmtBytes(f.archiveBytes)})` : "–", fmtTime(f.modified)])));
    return c;
  }
}
customElements.define("omp-cleanup-retention", CleanupRetention);
