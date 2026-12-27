// <omp-cleanup-overview> — was belegt Platz, was ist fällig, wo wird es eng.
import { apiFetch, t } from "../host.ts";
import { fmtBytes } from "./logic.ts";
import { bar, btn, card, DIM, el, HOST, hostLabel, jsonOrThrow, pill, roleLabel, type Root, table } from "./ui.ts";

interface Overview {
  areas: { id: string; path: string; bytes: number; freeBytes: number; totalBytes: number }[];
  database?: { databaseBytes: number; tables: { name: string; bytes: number; liveTuples: number }[]; findings: { severity: string; message: string; hint: string }[] };
  policies?: { id: string; lastRun?: string; tables: { expired: number }[] }[];
}

export class CleanupOverview extends HTMLElement {
  #body = el("div");

  connectedCallback() {
    this.style.cssText = HOST;
    if (!this.contains(this.#body)) this.append(this.#body);
    void this.#load();
  }

  async #load() {
    this.#body.replaceChildren(el("div", DIM, t("clean.loading")));
    try {
      const o = await jsonOrThrow<Overview>(await apiFetch("/api/v1/cleanup/overview"));
      let roots: Root[] = [];
      try { roots = await jsonOrThrow<Root[]>(await apiFetch("/api/v1/files/roots")) ?? []; } catch { /* Dateien-Modul aus oder kein Recht */ }
      this.#render(o, roots);
    } catch (e) {
      this.#body.replaceChildren(el("div", "color:var(--omp-danger,#d44);", t("clean.err.load", { p0: (e as Error).message })));
    }
  }

  #render(o: Overview, roots: Root[]) {
    const expired = (o.policies ?? []).reduce((n, p) => n + p.tables.reduce((a, x) => a + x.expired, 0), 0);
    const tiles = el("div", "display:grid;grid-template-columns:repeat(auto-fill,minmax(200px,1fr));gap:12px;margin-bottom:12px;");
    const tile = (label: string, value: string) => {
      const c = el("div", "background:var(--omp-surface-raised);border:1px solid var(--omp-border);padding:12px;");
      c.append(el("div", DIM, label), el("div", "font-size:22px;font-variant-numeric:tabular-nums;", value));
      tiles.append(c);
    };
    if (o.database) tile(t("clean.ov.db"), fmtBytes(o.database.databaseBytes));
    tile(t("clean.ov.expired"), String(expired));
    for (const a of o.areas) tile(t(`clean.ov.area.${a.id}`), fmtBytes(a.bytes));

    const head = el("div", "display:flex;justify-content:flex-end;margin-bottom:8px;");
    head.append(btn(t("clean.reload"), () => void this.#load()));
    this.#body.replaceChildren(head, tiles);

    const findings = o.database?.findings ?? [];
    if (findings.length) {
      const c = card(t("clean.ov.findings"));
      for (const f of findings) {
        const row = el("div", "margin-bottom:6px;");
        row.append(pill(f.severity, f.severity === "error" ? "var(--omp-danger,#d44)" : "var(--omp-warn,#db3)"), el("span", "margin-left:8px;", f.message), el("div", DIM, f.hint));
        c.append(row);
      }
      this.#body.append(c);
    }

    const media = card(t("clean.ov.media"), t("clean.ov.media.hint"));
    media.append(roots.length ? table([t("clean.col.location"), t("clean.col.host"), t("clean.col.usage"), t("clean.col.free"), t("clean.col.trash")], roots.map((r) => [
      `${r.name} (${roleLabel(r.role)})`, hostLabel(r.hostId), r.total ? bar(r.total - (r.free ?? 0), r.total) : (r.error ?? "–"),
      r.total ? `${fmtBytes(r.free ?? 0)} / ${fmtBytes(r.total)}` : "–", String(r.trashItems ?? 0),
    ])) : el("div", DIM, t("clean.ov.noRoots")));
    this.#body.append(media);

    const dirs = card(t("clean.ov.platform"));
    dirs.append(table([t("clean.col.area"), t("clean.col.path"), t("clean.col.size"), t("clean.col.usage"), t("clean.col.free")], o.areas.map((a) => [
      t(`clean.ov.area.${a.id}`), a.path, fmtBytes(a.bytes), bar(a.totalBytes - a.freeBytes, a.totalBytes), `${fmtBytes(a.freeBytes)} / ${fmtBytes(a.totalBytes)}`,
    ])));
    this.#body.append(dirs);

    if (o.database) {
      const c = card(t("clean.ov.tables"));
      c.append(table([t("clean.col.table"), t("clean.col.size"), t("clean.col.rowsEst")], o.database.tables.slice(0, 8).map((x) => [x.name, fmtBytes(x.bytes), String(x.liveTuples)])));
      this.#body.append(c);
    }
  }
}
customElements.define("omp-cleanup-overview", CleanupOverview);
