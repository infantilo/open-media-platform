// <omp-cleanup-media> — Aufräumregeln für Mediendateien: Liste, Editor, Vorschau mit Auswahl, Läufe.
import { apiFetch, confirmDialog, showToast, t } from "../host.ts";
import { fmtBytes, newRule, type Rule, type RuleSpec, sameRule, splitList } from "./logic.ts";
import { btn, card, DIM, el, fmtMs, fmtTime, HOST, hostLabel, INPUT, jsonOrThrow, pill, post, roleLabel, type Root, table } from "./ui.ts";

interface Meta { roots: Root[]; fileTypes: string[]; assetTypes: string[]; assetStatuses: string[]; usageSinceMs?: number; trashDays: number }
interface Candidate { rootId: string; rootName: string; rel: string; size: number; type: string; sinceMs?: number; mtimeMs: number; lastPlayedMs?: number; assetStatus?: string; assetId?: string; status: string; why?: string }
interface Preview { items: Candidate[]; scanned: number; matched: number; deleteCount: number; deleteBytes: number; protected: number; truncated?: boolean; notes?: string[] }
interface Run { id: number; ruleName: string; actor: string; at: string; deleted: number; kept: number; bytes: number; error?: string }

const key = (c: { rootId: string; rel: string }) => `${c.rootId}\n${c.rel}`;

export class CleanupMedia extends HTMLElement {
  #meta: Meta | null = null;
  #rules: Rule[] = [];
  #runs: Run[] = [];
  #draft: Rule = newRule();
  #preview: Preview | null = null;
  #previewFor = "";
  #unchecked = new Set<string>();
  #busy = false;
  #body = el("div");

  connectedCallback() {
    this.style.cssText = HOST;
    if (!this.contains(this.#body)) this.append(this.#body);
    // Ein erneutes Einhängen (Reiterwechsel) behält den Entwurf.
    if (this.#meta) this.#render();
    else void this.#load();
  }

  async #load() {
    try {
      const get = <T>(u: string) => apiFetch(u).then((r) => jsonOrThrow<T>(r));
      [this.#meta, this.#rules, this.#runs] = await Promise.all([get<Meta>("/api/v1/files/cleanup/meta"), get<Rule[]>("/api/v1/files/cleanup/rules"), get<Run[]>("/api/v1/files/cleanup/runs")]);
      this.#render();
    } catch (e) {
      this.#body.replaceChildren(el("div", "color:var(--omp-danger,#d44);", t("clean.err.load", { p0: (e as Error).message })));
    }
  }

  get #saved(): Rule | undefined { return this.#rules.find((r) => r.id === this.#draft.id); }
  get #dirty(): boolean { return !this.#saved || !sameRule(this.#saved, this.#draft); }

  async #select(r: Rule) {
    if (this.#dirty && this.#draft.name && !await confirmDialog(t("clean.med.discard"), { confirmLabel: t("clean.med.discardBtn") })) return;
    this.#draft = structuredClone(r);
    this.#preview = null;
    this.#render();
  }

  #render() {
    const layout = el("div", "display:grid;grid-template-columns:260px minmax(0,1fr);gap:12px;align-items:start;");
    layout.append(this.#list(), this.#editor());
    this.#body.replaceChildren(layout, ...(this.#preview ? [this.#previewCard(this.#preview)] : []), this.#history());
  }

  #list(): HTMLElement {
    const c = card(t("clean.med.rules"));
    c.append(btn(t("clean.med.new"), () => void this.#select(newRule()), { role: "rule-new" }));
    if (!this.#rules.length) c.append(el("div", DIM + "margin-top:8px;", t("clean.med.none")));
    for (const r of this.#rules) {
      const row = el("div", `cursor:pointer;padding:6px 8px;margin-top:6px;border:1px solid ${r.id === this.#draft.id ? "var(--omp-accent,#58a)" : "var(--omp-border)"};`);
      row.setAttribute("data-role", "rule-row");
      const sched = r.schedule === "manual" ? t("clean.med.sched.manual") : !r.enabled ? t("clean.med.off") : r.schedule === "daily" ? t("clean.med.dailyAt", { p0: r.at ?? "" }) : t("clean.med.everyH", { p0: r.everyHours ?? 0 });
      row.append(el("div", "font-weight:600;overflow-wrap:anywhere;", r.name), el("div", DIM, sched));
      if (r.lastAutoRun) row.append(el("div", DIM, t("clean.med.lastAuto", { p0: fmtTime(r.lastAutoRun) })));
      row.addEventListener("click", () => void this.#select(r));
      c.append(row);
    }
    return c;
  }

  // ---- Editor -----------------------------------------------------------------------------------------------------

  #field(label: string, input: HTMLElement, hint = ""): HTMLElement {
    const w = el("label", "display:flex;flex-direction:column;gap:3px;min-width:0;");
    w.append(el("span", "font-weight:600;", label), input);
    if (hint) w.append(el("span", DIM, hint));
    return w;
  }

  #text(value: string, on: (v: string) => void, role: string, type = "text"): HTMLInputElement {
    const i = el("input", INPUT) as HTMLInputElement;
    i.type = type; i.value = value; i.setAttribute("data-role", role);
    i.addEventListener("input", () => { on(i.value); this.#changed(); });
    return i;
  }

  #num(k: keyof RuleSpec, role = k as string): HTMLInputElement {
    const s = this.#draft.spec as unknown as Record<string, number | undefined>;
    const i = this.#text(s[k] ? String(s[k]) : "", (v) => { s[k] = v === "" ? undefined : Number(v); }, role, "number");
    i.min = "0"; i.step = "any";
    return i;
  }

  #globs(k: "include" | "exclude" | "extensions", placeholder: string): HTMLInputElement {
    const i = this.#text((this.#draft.spec[k] ?? []).join(", "), (v) => { this.#draft.spec[k] = splitList(v); }, k);
    i.placeholder = placeholder;
    return i;
  }

  #choice(value: string, options: [string, string][], on: (v: string) => void, role: string, rerender = false): HTMLSelectElement {
    const s = el("select", INPUT) as HTMLSelectElement;
    s.setAttribute("data-role", role);
    for (const [v, label] of options) { const o = el("option", "", label) as HTMLOptionElement; o.value = v; s.append(o); }
    s.value = value;
    s.addEventListener("change", () => { on(s.value); if (rerender) this.#render(); else this.#changed(); });
    return s;
  }

  #check(label: string, checked: boolean, on: (v: boolean) => void, role = ""): HTMLElement {
    const w = el("label", "display:inline-flex;gap:5px;align-items:center;margin-right:14px;white-space:nowrap;");
    const i = el("input") as HTMLInputElement;
    i.type = "checkbox"; i.checked = checked;
    if (role) i.setAttribute("data-role", role);
    i.addEventListener("change", () => { on(i.checked); this.#changed(); });
    w.append(i, document.createTextNode(label));
    return w;
  }

  #checks(k: "hosts" | "roots" | "types" | "assetTypes" | "assetStatuses", options: [string, string][]): HTMLElement {
    const w = el("div", "display:flex;flex-wrap:wrap;row-gap:4px;");
    for (const [v, label] of options) {
      w.append(this.#check(label, (this.#draft.spec[k] ?? []).includes(v), (on) => {
        const set = new Set(this.#draft.spec[k] ?? []);
        if (on) set.add(v); else set.delete(v);
        this.#draft.spec[k] = [...set];
      }, `${k}-${v || "local"}`));
    }
    return w;
  }

  #section(title: string, ...children: HTMLElement[]): HTMLElement {
    const s = el("fieldset", "border:1px solid var(--omp-border);padding:10px 12px;margin:0 0 10px;min-width:0;");
    s.append(el("legend", "padding:0 6px;font-weight:600;", title));
    const g = el("div", "display:grid;grid-template-columns:repeat(auto-fill,minmax(230px,1fr));gap:10px 16px;align-items:start;");
    g.append(...children);
    s.append(g);
    return s;
  }

  #wide(e: HTMLElement): HTMLElement { e.style.gridColumn = "1 / -1"; return e; }

  #editor(): HTMLElement {
    const m = this.#meta!;
    const d = this.#draft, s = d.spec;
    const c = card(d.id ? t("clean.med.edit") : t("clean.med.create"), t("clean.med.hint"));

    const hosts = [...new Set(m.roots.flatMap((r) => (r.shared && r.hosts?.length ? r.hosts : [r.hostId])))];
    const roots = m.roots.filter((r) => !r.readOnly);
    c.append(this.#section(t("clean.med.sec.name"), this.#wide(this.#field(t("clean.med.name"), this.#text(d.name, (v) => { d.name = v; }, "name")))));
    c.append(this.#section(t("clean.med.sec.where"),
      this.#wide(this.#field(t("clean.med.hosts"), this.#checks("hosts", hosts.map((h) => [h, hostLabel(h)])))),
      this.#wide(this.#field(t("clean.med.roots"), this.#checks("roots", roots.map((r) => [r.id, `${r.name} (${roleLabel(r.role)}, ${hostLabel(r.hostId)})`])), t("clean.med.roots.hint"))),
      this.#field(t("clean.med.folder"), this.#text(s.folder ?? "", (v) => { s.folder = v; }, "folder"), t("clean.med.folder.hint")),
      this.#check(t("clean.med.recursive"), s.recursive, (v) => { s.recursive = v; }, "recursive")));
    c.append(this.#section(t("clean.med.sec.what"),
      this.#wide(this.#field(t("clean.med.types"), this.#checks("types", m.fileTypes.map((x) => [x, t(`clean.type.${x}`)])), t("clean.med.types.hint"))),
      this.#field(t("clean.med.ext"), this.#globs("extensions", "mxf, part")),
      this.#field(t("clean.med.include"), this.#globs("include", "news_*, *.tmp")),
      this.#field(t("clean.med.exclude"), this.#globs("exclude", "jingle*, archiv/*")),
      this.#field(t("clean.med.minSize"), this.#num("minSizeMb")),
      this.#field(t("clean.med.maxSize"), this.#num("maxSizeMb"))));

    const playDays = s.playMode === "notSince" || s.playMode === "playedNotSince";
    c.append(this.#section(t("clean.med.sec.age"),
      this.#field(t("clean.med.onDisk"), this.#num("onDiskDays"), t("clean.med.onDisk.hint")),
      this.#field(t("clean.med.modified"), this.#num("modifiedDays"), t("clean.med.modified.hint")),
      this.#field(t("clean.med.play"), this.#choice(s.playMode, ["any", "never", "notSince", "playedNotSince"].map((v) => [v, t(`clean.play.${v}`)]), (v) => { s.playMode = v; }, "playMode", true),
        m.usageSinceMs ? t("clean.med.play.since", { p0: fmtMs(m.usageSinceMs) }) : t("clean.med.play.none")),
      ...(playDays ? [this.#field(t("clean.med.playDays"), this.#num("playDays"))] : [])));

    const withAsset = s.assets !== "none";
    c.append(this.#section(t("clean.med.sec.protect"),
      this.#field(t("clean.med.assets"), this.#choice(s.assets, ["copy", "none", "linked", "any"].map((v) => [v, t(`clean.assets.${v}`)]), (v) => {
        s.assets = v;
        if (v === "none") { s.assetTypes = []; s.assetStatuses = []; }
      }, "assets", true), t(`clean.assets.${s.assets}.hint`)),
      this.#field(t("clean.med.keep"), this.#num("keepNewest"), t("clean.med.keep.hint")),
      ...(withAsset && m.assetTypes.length ? [this.#wide(this.#field(t("clean.med.assetTypes"), this.#checks("assetTypes", m.assetTypes.map((x) => [x, x]))))] : []),
      ...(withAsset && m.assetStatuses.length ? [this.#wide(this.#field(t("clean.med.assetStatuses"), this.#checks("assetStatuses", m.assetStatuses.map((x) => [x, x]))))] : []),
      this.#wide(el("div", DIM, t("clean.med.locks")))));

    c.append(this.#section(t("clean.med.sec.scope"),
      this.#field(t("clean.med.freePct"), this.#num("freeBelowPct"), t("clean.med.free.hint")),
      this.#field(t("clean.med.freeGb"), this.#num("freeBelowGb")),
      this.#field(t("clean.med.order"), this.#choice(s.order, ["oldest", "leastPlayed", "largest"].map((v) => [v, t(`clean.order.${v}`)]), (v) => { s.order = v; }, "order")),
      this.#field(t("clean.med.maxFiles"), this.#num("maxFiles"), t("clean.med.maxFiles.hint")),
      this.#field(t("clean.med.maxGb"), this.#num("maxGb")),
      this.#wide(this.#check(t("clean.med.permanent", { p0: m.trashDays }), !!s.permanent, (v) => { s.permanent = v; }, "permanent"))));

    c.append(this.#section(t("clean.med.sec.schedule"),
      this.#field(t("clean.med.schedule"), this.#choice(d.schedule, ["manual", "daily", "hourly"].map((v) => [v, t(`clean.med.sched.${v}`)]), (v) => {
        d.schedule = v;
        if (v === "daily" && !d.at) d.at = "03:00";
        if (v === "hourly" && !d.everyHours) d.everyHours = 24;
      }, "schedule", true)),
      ...(d.schedule === "daily" ? [this.#field(t("clean.med.at"), this.#text(d.at ?? "", (v) => { d.at = v; }, "at", "time"))] : []),
      ...(d.schedule === "hourly" ? [this.#field(t("clean.med.every"), this.#text(String(d.everyHours ?? ""), (v) => { d.everyHours = Number(v); }, "everyHours", "number"))] : []),
      ...(d.schedule !== "manual" ? [this.#check(t("clean.med.enabled"), d.enabled, (v) => { d.enabled = v; }, "enabled"), this.#wide(el("div", DIM, t("clean.med.auto.hint")))] : [])));

    const actions = el("div", "display:flex;gap:8px;align-items:center;flex-wrap:wrap;");
    actions.append(
      btn(t("clean.save"), () => void this.#save(), { role: "rule-save", disabled: this.#busy }),
      btn(this.#busy ? t("clean.med.working") : t("clean.med.preview"), () => void this.#runPreview(), { role: "rule-preview", disabled: this.#busy }));
    if (d.id) actions.append(btn(t("clean.med.delete"), () => void this.#remove(), { danger: true, role: "rule-delete", disabled: this.#busy }));
    const state = el("span", DIM, this.#dirty ? t("clean.med.unsaved") : "");
    state.setAttribute("data-role", "rule-dirty");
    actions.append(state);
    c.append(actions);
    return c;
  }

  /** Nach einer Eingabe: Hinweis „ungespeichert“ und Löschknopf nachführen, ohne neu zu zeichnen (Fokus bleibt). */
  #changed() {
    const dirty = this.querySelector("[data-role=rule-dirty]");
    if (dirty) dirty.textContent = this.#dirty ? t("clean.med.unsaved") : "";
    this.#updateRunButton();
  }

  async #save(): Promise<boolean> {
    const d = this.#draft;
    try {
      const res = await apiFetch(d.id ? `/api/v1/files/cleanup/rules/${d.id}` : "/api/v1/files/cleanup/rules", { method: d.id ? "PUT" : "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(d) });
      this.#draft = await jsonOrThrow<Rule>(res);
      this.#rules = await jsonOrThrow<Rule[]>(await apiFetch("/api/v1/files/cleanup/rules"));
      const saved = this.#saved;
      if (saved) this.#draft = structuredClone(saved);
      showToast(t("clean.saved"));
      this.#render();
      return true;
    } catch (e) { showToast((e as Error).message); return false; }
  }

  async #remove() {
    if (!await confirmDialog(t("clean.med.deleteConfirm", { p0: this.#draft.name }), { confirmLabel: t("clean.med.delete") })) return;
    const res = await apiFetch(`/api/v1/files/cleanup/rules/${this.#draft.id}`, { method: "DELETE" });
    if (!res.ok) return showToast(String(res.status));
    this.#draft = newRule();
    this.#preview = null;
    await this.#load();
  }

  // ---- Vorschau und Lauf --------------------------------------------------------------------------------------------

  async #runPreview() {
    this.#busy = true;
    this.#preview = null;
    this.#render();
    const spec = structuredClone(this.#draft.spec);
    try {
      this.#preview = await jsonOrThrow<Preview>(await post("/api/v1/files/cleanup/preview", spec));
      this.#previewFor = JSON.stringify(spec);
      this.#unchecked.clear();
    } catch (e) { showToast((e as Error).message); }
    this.#busy = false;
    this.#render();
    this.querySelector("[data-role=preview]")?.scrollIntoView({ block: "nearest" });
  }

  get #chosen(): Candidate[] { return (this.#preview?.items ?? []).filter((c) => c.status === "ok" && !this.#unchecked.has(key(c))); }

  #updateRunButton() {
    const b = this.querySelector<HTMLButtonElement>("[data-role=rule-run]");
    if (!b) return;
    const chosen = this.#chosen;
    const stale = this.#previewFor !== JSON.stringify(this.#draft.spec);
    b.textContent = t("clean.med.run", { p0: chosen.length, p1: fmtBytes(chosen.reduce((a, c) => a + c.size, 0)) });
    b.disabled = this.#busy || chosen.length === 0 || this.#dirty || stale;
    const why = this.querySelector("[data-role=run-why]");
    if (why) why.textContent = stale ? t("clean.med.stale") : this.#dirty ? t("clean.med.saveFirst") : "";
  }

  async #execute() {
    const chosen = this.#chosen;
    const text = t(this.#draft.spec.permanent ? "clean.med.confirmPermanent" : "clean.med.confirm", { p0: chosen.length, p1: fmtBytes(chosen.reduce((a, c) => a + c.size, 0)) });
    if (!await confirmDialog(text, { confirmLabel: t("clean.med.delete") })) return;
    this.#busy = true;
    this.#updateRunButton();
    try {
      const r = await jsonOrThrow<Preview>(await post(`/api/v1/files/cleanup/rules/${this.#draft.id}/run`, { items: chosen.map((c) => ({ rootId: c.rootId, rel: c.rel })) }));
      showToast(t("clean.med.done", { p0: r.deleteCount, p1: fmtBytes(r.deleteBytes) }));
      this.#preview = null;
    } catch (e) { showToast((e as Error).message); }
    this.#busy = false;
    await this.#load();
  }

  #previewCard(p: Preview): HTMLElement {
    const c = card(t("clean.med.preview"));
    c.setAttribute("data-role", "preview");
    c.append(el("div", "margin-bottom:6px;", t("clean.med.summary", { p0: p.scanned, p1: p.matched, p2: p.deleteCount, p3: fmtBytes(p.deleteBytes), p4: p.protected })));
    for (const n of p.notes ?? []) c.append(el("div", "color:var(--omp-warn,#db3);", n));
    if (p.truncated) c.append(el("div", "color:var(--omp-warn,#db3);", t("clean.med.truncated")));
    const run = btn("", () => void this.#execute(), { danger: true, role: "rule-run" });
    const why = el("span", DIM);
    why.setAttribute("data-role", "run-why");
    const actions = el("div", "display:flex;gap:8px;align-items:center;margin:8px 0;flex-wrap:wrap;");
    actions.append(
      btn(t("clean.med.all"), () => { this.#unchecked.clear(); this.#render(); }),
      btn(t("clean.med.nothing"), () => { for (const x of p.items) this.#unchecked.add(key(x)); this.#render(); }),
      run, why);
    c.append(actions);
    const rows = p.items.slice(0, 1000).map((x) => {
      const cb = el("input") as HTMLInputElement;
      cb.type = "checkbox"; cb.disabled = x.status !== "ok"; cb.checked = x.status === "ok" && !this.#unchecked.has(key(x));
      cb.addEventListener("change", () => { if (cb.checked) this.#unchecked.delete(key(x)); else this.#unchecked.add(key(x)); this.#updateRunButton(); });
      const state = el("div");
      state.append(x.status === "ok" ? pill(t("clean.med.state.ok"), "var(--omp-danger,#d44)") : pill(t("clean.med.state.kept"), "var(--omp-ok,#3a3)"));
      if (x.why) state.append(el("div", DIM + "max-width:36ch;", x.why));
      return [cb, `${x.rootName} / ${x.rel}`, t(`clean.type.${x.type}`), fmtBytes(x.size), x.sinceMs ? fmtMs(x.sinceMs) : "–", x.lastPlayedMs ? fmtMs(x.lastPlayedMs) : t("clean.never"), x.assetStatus ?? "–", state];
    });
    const list = el("div", "max-height:420px;overflow:auto;border:1px solid var(--omp-border);");
    list.append(table(["", t("clean.col.file"), t("clean.col.type"), t("clean.col.size"), t("clean.col.since"), t("clean.col.played"), t("clean.col.asset"), ""], rows));
    c.append(list);
    if (p.items.length > 1000) c.append(el("div", DIM, t("clean.med.shownOnly", { p0: p.items.length })));
    queueMicrotask(() => this.#updateRunButton());
    return c;
  }

  #history(): HTMLElement {
    const c = card(t("clean.med.history"));
    c.append(this.#runs.length ? table([t("clean.col.time"), t("clean.col.rule"), t("clean.col.by"), t("clean.col.deleted"), t("clean.col.kept"), t("clean.col.size"), t("clean.col.error")],
      this.#runs.map((r) => [fmtTime(r.at), r.ruleName, r.actor, String(r.deleted), String(r.kept), fmtBytes(r.bytes), r.error ?? ""])) : el("div", DIM, t("clean.med.noRuns")));
    return c;
  }
}
customElements.define("omp-cleanup-media", CleanupMedia);
