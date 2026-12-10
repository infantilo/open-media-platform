// Laufende und wartende ffmpeg-Prozesse (Kapitel 52) als Baustein der Ansichten „Instanzen“ (mode=list: alle aktiven Jobs mit
// Abbrechen) und „Hosts“ (mode=hosts: laufende Jobs je Rechner). Ohne Recht „Jobs ansehen“ (403) bleibt der Baustein
// unsichtbar. Einstellungen (Ziele, Sperren, Sendeschutz) liegen unter Administration → ffmpeg-Jobs.
import { visibleInterval } from "../kit/visible-interval.ts";
import { t, tLoose } from "./i18n.ts";
import { apiFetch } from "./connection.ts";
import { confirmDialog } from "../kit/omp-confirm.ts";
import { showToast } from "../kit/omp-toast.ts";
import { activeJobs, byHost, type FfHost, type FfJob, KNOWN_CALLERS, progressText, since } from "./ffmpeg-jobs-logic.ts";

const POLL_MS = 3000;
const TD = "padding:2px 8px;border-top:1px solid var(--omp-border);vertical-align:top;";

export class FfmpegJobsPanel extends HTMLElement {
  mode: "list" | "hosts" = "list";
  #timer: number | undefined;
  #jobs: FfJob[] = [];
  #hosts: FfHost[] = [];
  #key = "";

  connectedCallback() {
    void this.#poll();
    this.#timer = visibleInterval(() => void this.#poll(), POLL_MS);
  }
  disconnectedCallback() {
    window.clearInterval(this.#timer);
  }

  async #poll() {
    try {
      const [jr, hr] = await Promise.all([apiFetch("/api/v1/jobs"), apiFetch("/api/v1/jobs/hosts")]);
      if (!jr.ok) {
        this.hidden = true; // kein Recht (403) oder Modul aus (404): Baustein weglassen
        return;
      }
      this.#jobs = ((await jr.json()) as { jobs: FfJob[] }).jobs ?? [];
      if (hr.ok) this.#hosts = ((await hr.json()) as { hosts: FfHost[] }).hosts ?? [];
      this.hidden = false;
      this.#render();
    } catch {
      // Verbindung weg: letzten Stand stehen lassen
    }
  }

  #hostLabel(id?: string): string {
    if (!id) return "–";
    if (id === "local") return t("fj.local");
    return this.#hosts.find((h) => h.ID === id)?.Label || id;
  }
  #caller(c: string): string {
    return (KNOWN_CALLERS as readonly string[]).includes(c) ? tLoose(`fj.caller.${c}`) : c;
  }

  #render() {
    const now = Date.now();
    const key = JSON.stringify([this.mode, this.#jobs.map((j) => [j.id, j.state, j.host, j.progress, j.paused, j.wait]), this.#hosts.map((h) => h.Label), Math.floor(now / 1000)]);
    if (key === this.#key) return;
    this.#key = key;
    const box = document.createElement("div");
    const title = document.createElement("div");
    title.className = "omp-h1";
    title.style.margin = "var(--omp-space-4) 0 var(--omp-space-2)";
    box.append(title);
    if (this.mode === "hosts") {
      const groups = byHost(this.#jobs, this.#hosts);
      title.textContent = t("fj.titleHosts");
      if (groups.length === 0) box.append(this.#empty());
      for (const g of groups) {
        const row = document.createElement("div");
        row.style.cssText = "margin:2px 0;";
        const name = document.createElement("strong");
        name.textContent = `${g.host === "local" ? t("fj.local") : g.label} (${g.jobs.length})`;
        row.append(name, document.createTextNode(": " + g.jobs.map((j) => `${this.#caller(j.spec.caller)}${j.spec.label ? " – " + j.spec.label : ""} (${since(j, now)})`).join(" · ")));
        box.append(row);
      }
    } else {
      const list = activeJobs(this.#jobs);
      title.textContent = t("fj.title", { p0: list.length });
      if (list.length === 0) box.append(this.#empty());
      else {
        const tbl = document.createElement("table");
        tbl.style.cssText = "border-collapse:collapse;width:100%;";
        tbl.setAttribute("data-role", "ffmpeg-jobs");
        const head = document.createElement("tr");
        head.style.cssText = "color:var(--omp-text-dim);text-align:left;";
        for (const k of ["caller", "label", "host", "state", "since", "progress", ""]) {
          const th = document.createElement("th");
          th.style.padding = "2px 8px";
          th.textContent = k ? tLoose(`fj.col.${k}`) : "";
          head.append(th);
        }
        tbl.append(head);
        for (const j of list) {
          const tr = document.createElement("tr");
          const state = j.state === "running" ? (j.paused ? t("fj.paused") : t("fj.running")) : t("fj.queued");
          const cells = [this.#caller(j.spec.caller), j.spec.label ?? "", this.#hostLabel(j.host), state, since(j, now), j.state === "queued" ? (j.wait ?? "") : progressText(j.progress, t("fj.frame"))];
          for (const c of cells) {
            const td = document.createElement("td");
            td.style.cssText = TD;
            td.textContent = c;
            tr.append(td);
          }
          const td = document.createElement("td");
          td.style.cssText = TD;
          const stop = document.createElement("button");
          stop.textContent = t("fj.cancel");
          stop.setAttribute("data-role", "ffmpeg-job-cancel");
          stop.addEventListener("click", () => void this.#cancel(j));
          td.append(stop);
          tr.append(td);
          tbl.append(tr);
        }
        box.append(tbl);
      }
    }
    const hint = document.createElement("div");
    hint.style.cssText = "color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);margin-top:4px;";
    hint.textContent = t("fj.settingsHint");
    box.append(hint);
    this.replaceChildren(box);
  }

  #empty(): HTMLElement {
    const d = document.createElement("div");
    d.className = "omp-empty";
    d.textContent = t("fj.none");
    return d;
  }

  async #cancel(j: FfJob) {
    const ok = await confirmDialog(t("fj.cancelMsg", { p0: `${this.#caller(j.spec.caller)} ${j.spec.label ?? ""}`.trim() }), { confirmLabel: t("fj.cancel") });
    if (!ok) return;
    const r = await apiFetch(`/api/v1/jobs/${encodeURIComponent(j.id)}`, { method: "DELETE" });
    if (!r.ok) showToast(r.status === 403 ? t("fj.noRight") : t("fj.cancelFailed", { p0: String(r.status) }));
    void this.#poll();
  }
}

if (!customElements.get("omp-ffmpeg-jobs-panel")) customElements.define("omp-ffmpeg-jobs-panel", FfmpegJobsPanel);
