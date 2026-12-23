// Administration → Funktionsverzeichnis (Kap. 111): Medienfunktionen Dritter finden, prüfen, importieren und aktualisieren.
import { fieldError, markInvalid, setRule } from "../kit/validate.ts";
import { confirmDialog } from "../kit/omp-confirm.ts";
import { showToast } from "../kit/omp-toast.ts";
import { apiFetch } from "./connection.ts";
import { buttonRow, checkRow, showDialog } from "./dialog-kit.ts";
import {
  actionFor,
  activeVersion,
  addedPermissions,
  capabilitiesOf,
  type Directory,
  type Entry,
  type Filter,
  filterEntries,
  isBusy,
  isKnownPermission,
  isStrong,
  pick,
  preferredVersion,
  safeHref,
  sizeText,
  sortPermissions,
  type Source,
  type Version,
} from "./function-directory-logic.ts";
import { dateLocale, getLang, t } from "./i18n.ts";

const API = "/api/v1/function-directory";
const DIM = "font-size:var(--omp-font-size-xs);color:var(--omp-text-dim);overflow-wrap:anywhere;";
const BOX = "border:1px solid var(--omp-border);padding:var(--omp-space-3);margin-bottom:var(--omp-space-2);background:var(--omp-panel, transparent);";

function el<K extends keyof HTMLElementTagNameMap>(tag: K, css = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (css) e.style.cssText = css;
  if (text) e.textContent = text;
  return e;
}

function button(label: string, onClick: () => void, primary = false): HTMLButtonElement {
  const b = el("button", "", label);
  b.type = "button";
  if (primary) b.className = "omp-btn-primary";
  b.addEventListener("click", onClick);
  return b;
}

function badge(text: string, kind: string): HTMLElement {
  const b = el("span", "white-space:nowrap;", text);
  b.className = `omp-badge omp-badge-${kind}`;
  return b;
}

function link(text: string, url: string | undefined): HTMLElement {
  const href = safeHref(url);
  if (!href) return el("span", "", text);
  const a = el("a", "color:inherit;", text);
  a.href = href;
  a.target = "_blank";
  a.rel = "noopener noreferrer";
  a.title = href;
  return a;
}

const warning = (text: string) => el("div", "color:var(--omp-error);margin:4px 0;overflow-wrap:anywhere;", text);

const permissionText = (p: string) => isKnownPermission(p) ? t(`fdir.perm.${p}`) : p;

export class FunctionDirectoryPanel {
  readonly el = el("div", "margin-bottom:var(--omp-space-4);max-width:1100px;");
  #data: Directory | null = null;
  #filter: Filter = { query: "", capability: "", show: "all" };
  #sources = el("div", "margin:var(--omp-space-3) 0;");
  #jobs = el("div");
  #capability = el("select");
  #list = el("div");
  #timer: number | undefined;
  #loadedAt = 0;
  /** Nach einem Import: der Node-Katalog hat sich geändert. */
  #onImported: () => void;

  constructor(onImported: () => void) {
    this.#onImported = onImported;
    const title = el("div", "", t("fdir.title"));
    title.className = "omp-h1";
    const search = el("input", "min-width:260px;");
    search.type = "search";
    search.className = "omp-search-input";
    search.placeholder = t("fdir.search");
    search.setAttribute("aria-label", t("fdir.search"));
    search.addEventListener("input", () => {
      this.#filter.query = search.value;
      this.#renderList();
    });
    this.#capability.setAttribute("aria-label", t("fdir.allCapabilities"));
    this.#capability.addEventListener("change", () => {
      this.#filter.capability = this.#capability.value;
      this.#renderList();
    });
    const show = el("select");
    show.setAttribute("aria-label", t("fdir.show.all"));
    for (const id of ["all", "installed", "updates"] as const) show.append(new Option(t(`fdir.show.${id}`), id));
    show.addEventListener("change", () => {
      this.#filter.show = show.value as Filter["show"];
      this.#renderList();
    });
    const bar = el("div", "display:flex;gap:var(--omp-space-2);flex-wrap:wrap;margin-bottom:var(--omp-space-3);");
    bar.append(search, this.#capability, show);
    this.el.append(title, el("div", DIM + "margin-top:4px;max-width:80ch;", t("fdir.intro")), this.#sources, this.#jobs, bar, this.#list);
  }

  /** Läuft bei jedem Neuaufbau der Administration; lädt höchstens alle 10 s nach. */
  start() {
    if (Date.now() - this.#loadedAt > 10_000) void this.load();
  }

  async load() {
    window.clearTimeout(this.#timer);
    this.#loadedAt = Date.now();
    try {
      const res = await apiFetch(API);
      if (!res.ok) throw new Error(await res.text());
      const wasBusy = this.#data !== null && isBusy(this.#data.jobs);
      this.#data = await res.json() as Directory;
      this.#render();
      const busy = isBusy(this.#data.jobs);
      if (wasBusy && !busy) this.#onImported();
      if (busy) this.#timer = window.setTimeout(() => void this.load(), 2000);
    } catch (e) {
      if (!this.#data) this.#list.replaceChildren(warning(String((e as Error).message ?? e)));
      else if (isBusy(this.#data.jobs)) this.#timer = window.setTimeout(() => void this.load(), 5000);
    }
  }

  async #send(path: string, method: string, body?: unknown): Promise<boolean> {
    let error = "";
    try {
      const res = await apiFetch(API + path, { method, headers: { "Content-Type": "application/json" }, body: body === undefined ? undefined : JSON.stringify(body) });
      if (res.ok) return true;
      error = await res.text();
    } catch (e) {
      error = String((e as Error).message ?? e);
    }
    showToast(t("fdir.failed", { p0: error.trim() }), { variant: "error" });
    return false;
  }

  #render() {
    this.#renderSources();
    this.#renderJobs();
    const caps = capabilitiesOf(this.#data?.entries ?? []);
    this.#capability.replaceChildren(new Option(t("fdir.allCapabilities"), ""), ...caps.map((c) => new Option(c, c)));
    if (!caps.includes(this.#filter.capability)) this.#filter.capability = "";
    this.#capability.value = this.#filter.capability;
    this.#renderList();
  }

  #renderSources() {
    const head = el("div", "display:flex;gap:var(--omp-space-2);align-items:center;flex-wrap:wrap;margin-bottom:var(--omp-space-2);");
    head.append(
      el("span", "font-weight:600;flex:1;", t("fdir.sources")),
      button(t("fdir.addUrl"), () => void this.#addUrl()),
      button(t("fdir.addFile"), () => void this.#addFile()),
    );
    const rows = (this.#data?.sources ?? []).map((s) => this.#sourceRow(s));
    this.#sources.replaceChildren(head, ...(rows.length ? rows : [el("div", BOX + "color:var(--omp-text-dim);", t("fdir.noSources"))]));
  }

  #sourceRow(s: Source): HTMLElement {
    const row = el("div", BOX + "display:flex;gap:var(--omp-space-2);align-items:center;flex-wrap:wrap;");
    const text = el("div", "flex:1;min-width:240px;");
    const when = s.fetchedAt ? t("fdir.fetched", { p0: new Date(s.fetchedAt).toLocaleString(dateLocale()) }) : t("fdir.neverFetched");
    text.append(el("div", "overflow-wrap:anywhere;", s.name), el("div", DIM, [s.location !== s.name ? s.location : "", t("fdir.count", { p0: s.functions }), when, s.internal ? t("fdir.internalShort") : "", s.fixed ? t("fdir.fixed") : ""].filter(Boolean).join(" · ")));
    if (s.error) text.append(warning(s.error));
    if (s.problems.length) {
      const d = el("details", DIM);
      d.append(el("summary", "cursor:pointer;", t("fdir.problems", { p0: s.problems.length })), ...s.problems.map((p) => el("div", "", `${p.where}: ${p.error}`)));
      text.append(d);
    }
    row.append(text);
    if (s.kind !== "file") {
      const refresh = button(t("fdir.refresh"), async () => {
        refresh.disabled = true;
        await this.#send(`/sources/${encodeURIComponent(s.id)}/refresh`, "POST");
        await this.load();
      });
      row.append(refresh);
    }
    if (!s.fixed) {
      row.append(button(t("fdir.remove"), async () => {
        if (!(await confirmDialog(t("fdir.removeConfirm", { p0: s.name }), { confirmLabel: t("fdir.remove") }))) return;
        if (await this.#send(`/sources/${encodeURIComponent(s.id)}`, "DELETE")) await this.load();
      }));
    }
    return row;
  }

  async #addUrl() {
    const input = await showDialog<{ location: string; internal: boolean }>(t("fdir.addUrl"), (body, done) => {
      const field = el("input", "width:100%;box-sizing:border-box;margin:var(--omp-space-2) 0;");
      field.type = "text";
      field.placeholder = "https://…/index.json";
      setRule(field, "url:http,https");
      field.setAttribute("aria-label", t("fdir.address"));
      const internal = checkRow(t("fdir.internal"), false, false);
      const ok = () => {
        const error = fieldError(field);
        if (error) return markInvalid(field, error);
        if (field.value.trim()) done({ location: field.value.trim(), internal: internal.box.checked });
      };
      field.addEventListener("keydown", (ev) => ev.key === "Enter" && ok());
      body.append(el("div", DIM, t("fdir.addUrlHint")), field, internal.row, buttonRow(t("fdir.add"), ok, () => done(null)));
    });
    if (input && await this.#send("/sources", "POST", input)) await this.load();
  }

  async #addFile() {
    const input = await showDialog<{ file: File; internal: boolean }>(t("fdir.addFile"), (body, done) => {
      const field = el("input", "margin:var(--omp-space-2) 0;");
      field.type = "file";
      field.accept = ".json,application/json";
      const internal = checkRow(t("fdir.internal"), false, false);
      body.append(el("div", DIM, t("fdir.addFileHint")), field, internal.row, buttonRow(t("fdir.add"), () => field.files?.[0] && done({ file: field.files[0], internal: internal.box.checked }), () => done(null)));
    });
    if (!input) return;
    let document: unknown;
    try {
      document = JSON.parse(await input.file.text());
    } catch {
      showToast(t("fdir.notJson"), { variant: "error" });
      return;
    }
    if (await this.#send("/sources", "POST", { name: input.file.name, document, internal: input.internal })) await this.load();
  }

  #renderJobs() {
    const jobs = (this.#data?.jobs ?? []).slice(0, 3).map((j) => {
      const line = el("div", BOX + "overflow-wrap:anywhere;", `${j.name} ${j.version}: ${t(`fdir.job.${j.state}`)}`);
      line.setAttribute("role", "status");
      if (j.error) line.append(warning(j.error));
      if (j.note === "old-version-in-use") line.append(el("div", DIM, t("fdir.note.oldInUse")));
      if (j.note === "hosts-failed") line.append(warning(t("fdir.note.hostsFailed")));
      return line;
    });
    this.#jobs.replaceChildren(...jobs);
  }

  #renderList() {
    if (!this.#data) return;
    const found = filterEntries(this.#data.entries, this.#filter);
    if (found.length === 0) {
      this.#list.replaceChildren(...(this.#data.entries.length ? [el("div", "color:var(--omp-text-dim);", t("fdir.noMatch"))] : []));
      return;
    }
    this.#list.replaceChildren(...found.map((e) => this.#card(e)));
  }

  #sourceName(e: Entry): string {
    return this.#data?.sources.find((s) => s.id === e.sourceId)?.name ?? "";
  }

  #card(e: Entry): HTMLElement {
    const lang = getLang(), v = preferredVersion(e), active = activeVersion(e), action = actionFor(e);
    const card = el("div", BOX + "display:flex;gap:var(--omp-space-3);align-items:flex-start;");
    card.dataset.function = e.id;
    const text = el("div", "flex:1;min-width:0;");
    const head = el("div", "display:flex;gap:var(--omp-space-2);align-items:center;flex-wrap:wrap;");
    head.append(el("span", "font-weight:600;overflow-wrap:anywhere;", e.name), badge(t("fdir.unreviewed"), "imported"));
    if (active) head.append(badge(t("fdir.installed", { p0: active.version }), "info"));
    if (e.update) head.append(badge(t("fdir.updateTo", { p0: e.update }), "cue"));
    const by = el("div", DIM);
    by.append(link(e.author.name, e.author.url), " · ", link(e.project.name, e.project.url), ` · ${t("origin.license")}: ${e.licenses.function} · ${t("origin.version")}: ${v.version}`,
      v.image.sizeBytes ? ` · ${sizeText(v.image.sizeBytes)}` : "");
    text.append(head, el("div", "margin:4px 0;overflow-wrap:anywhere;", pick(e.summary, lang)), by);
    const strong = sortPermissions(v.permissions).filter(isStrong);
    if (strong.length) text.append(el("div", DIM, `${t("fdir.asksFor")}: ${strong.map((p) => permissionText(p).split(":")[0]).join(", ")}`));
    if (active?.withdrawn) text.append(warning(t("fdir.installedWithdrawn", { p0: pick(active.withdrawn, lang) })));
    if (active?.changed) text.append(warning(t("fdir.installedChanged")));
    if (e.duplicate) text.append(warning(t("fdir.duplicate", { p0: this.#sourceName(e) })));
    const open = button(t(`fdir.action.${action}`), () => void this.#open(e));
    open.dataset.role = "fdir-open";
    card.append(text, open);
    return card;
  }

  /** Einzelheiten und Bestätigung in einem Dialog: importiert wird genau das Gezeigte. */
  async #open(e: Entry) {
    const chosen = await showDialog<Version>(e.name, (body, done) => {
      const select = el("select");
      select.setAttribute("aria-label", t("origin.version"));
      for (const v of e.versions) select.append(new Option(v.version + (v.withdrawn ? ` (${t("fdir.withdrawnShort")})` : ""), v.version));
      const content = el("div", "max-height:62vh;overflow:auto;padding-right:var(--omp-space-2);"), foot = el("div");
      const show = (v: Version) => {
        select.value = v.version;
        content.replaceChildren(...this.#details(e, v));
        content.scrollTop = 0;
        if (v.blocked) foot.replaceChildren(el("div", "margin-top:var(--omp-space-3);font-weight:600;", t(`fdir.blocked.${v.blocked}`, { p0: this.#data?.arch ?? "" })));
        else foot.replaceChildren(buttonRow(t(activeVersion(e) ? "fdir.confirmReplace" : "fdir.confirmImport"), () => done(v), () => done(null)));
      };
      select.addEventListener("change", () => show(e.versions.find((v) => v.version === select.value)!));
      const row = el("label", "display:flex;gap:8px;align-items:center;margin-bottom:var(--omp-space-2);", t("origin.version"));
      row.append(select);
      body.append(row, content, foot);
      show(preferredVersion(e));
    }, true);
    if (!chosen) return;
    if (await this.#send("/imports", "POST", { sourceId: e.sourceId, id: e.id, version: chosen.version, fingerprint: chosen.fingerprint, permissions: chosen.permissions })) {
      showToast(t("fdir.started", { p0: e.name }));
    }
    await this.load();
  }

  #details(e: Entry, v: Version): HTMLElement[] {
    const lang = getLang(), out: HTMLElement[] = [], added = addedPermissions(e, v);
    const para = (text: string) => el("div", "white-space:pre-wrap;overflow-wrap:anywhere;margin-bottom:var(--omp-space-2);", text);
    out.push(para(pick(e.description, lang) || pick(e.summary, lang)));
    if (v.withdrawn) out.push(warning(`${t("fdir.withdrawnShort")}: ${pick(v.withdrawn, lang)}`));
    if (v.needsNewer) out.push(warning(t("fdir.needsNewer", { p0: v.omp.minVersion })));
    if (v.changes) out.push(para(`${t("fdir.changes")}: ${pick(v.changes, lang)}`));

    const perms = el("div", "border:1px solid var(--omp-border);padding:var(--omp-space-2);margin-bottom:var(--omp-space-2);");
    perms.append(el("div", "font-weight:600;margin-bottom:4px;", t("fdir.permsTitle")));
    for (const p of sortPermissions(v.permissions)) {
      const strong = isStrong(p) || !isKnownPermission(p);
      const line = el("div", `padding:2px 0;${strong ? "" : "color:var(--omp-text-dim);"}`, `${strong ? "▲" : "·"} ${permissionText(p)}`);
      if (added.includes(p)) line.append(" ", badge(t("fdir.newPermission"), "error"));
      perms.append(line);
    }
    perms.append(el("div", DIM + "margin-top:4px;", t("fdir.permsAlways")));
    out.push(perms, el("div", "margin-bottom:var(--omp-space-2);", t("fdir.noWarranty")));

    const grid = el("div", "display:grid;grid-template-columns:max-content 1fr;gap:2px 12px;" + DIM);
    const row = (label: string, value: string | HTMLElement) => {
      if (!value) return;
      const cell = el("span", "white-space:pre-wrap;overflow-wrap:anywhere;color:var(--omp-text);");
      cell.append(value);
      grid.append(el("span", "", label), cell);
    };
    row(t("fdir.author"), link(e.author.name, e.author.url));
    row(t("fdir.project"), link(e.project.name, e.project.url));
    if (e.project.sourceRepo) row(t("fdir.sourceCode"), link(e.project.sourceRepo, e.project.sourceRepo));
    const lic = el("span");
    lic.append(link(e.licenses.function, e.licenses.licenseUrl), e.licenses.image !== e.licenses.function ? ` (Image: ${e.licenses.image})` : "", e.licenses.confirmedByAuthor ? "" : ` — ${t("fdir.licenseUnconfirmed")}`);
    row(t("origin.license"), lic);
    row("", pick(e.licenses.notes, lang));
    row("Image", v.imageRef);
    row(t("fdir.size"), [sizeText(v.image.sizeBytes), v.image.arch.join(", ")].filter(Boolean).join(" · "));
    row(t("fdir.hardware"), [v.requirements?.cpu, v.requirements?.memoryMB ? `${v.requirements.memoryMB} MB RAM` : "", pick(v.run.expectedResources, lang), pick(v.requirements?.notes, lang)].filter(Boolean).join(" · "));
    row(t("fdir.ports"), (v.ports ?? []).map((p) => `${p.port === "{{port}}" || p.port === "{{extraPort}}" ? t("fdir.portAuto") : p.port}/${p.protocol}: ${pick(p.purpose, lang)}`).join("\n"));
    row(t("fdir.tested"), v.omp.testedWith ? `OMP ${v.omp.testedWith}${v.omp.tested ? ` (${v.omp.tested})` : ""}` : "");
    row(t("fdir.source"), this.#sourceName(e));
    out.push(grid);

    const env = Object.entries(v.run.env ?? {});
    const tech = el("details", DIM + "margin-top:var(--omp-space-2);");
    tech.append(el("summary", "cursor:pointer;", t("fdir.technical")),
      el("pre", "white-space:pre-wrap;overflow-wrap:anywhere;margin:4px 0;", [...(v.run.command?.length ? [v.run.command.join(" ")] : []), ...env.map(([k, x]) => `${k}=${x}`)].join("\n")));
    out.push(tech);
    return out;
  }
}
