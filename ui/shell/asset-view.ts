// <omp-asset-view> — Kapitel 21 Phase 6 Teil 3: UI für die Asset/
// Content-Domäne (Assets/Lifecycle/Metadaten/Versionen/Representations).
// Konsumiert ausschließlich die in Kapitel 21 Phase 5 Teil 3 gebaute
// HTTP-API (/api/v1/assets, /api/v1/asset-versions, /api/v1/
// representations) plus GET /api/v1/asset-lifecycle (erlaubte
// Übergänge direkt aus dem Backend-Zustandsgraphen — die UI bietet nur
// an, was asset.LifecycleTransitions/VersionTransitions auch erlauben,
// ohne den Graphen hier zu duplizieren).
//
// Master-Detail wie process-view.ts, aber mit einem Unterschied im
// Render-Modell: Filterleiste und Modals sind persistent, der 15s-Poll
// rendert nur Liste und Detailbereich neu — sonst verlöre ein Nutzer
// mitten im Tippen (Suche, Metadaten-Formular) Fokus und Eingaben.
import { tableEditor } from "./meta-table.ts";
import { costCenterSelect, loadCostCenters } from "../kit/cost-center-select.ts";
import { setRule } from "../kit/validate.ts";
import { visibleInterval } from "../kit/visible-interval.ts";
import { t as tt } from "./i18n.ts";
import { apiFetch } from "./connection.ts";
import { showToast } from "../kit/omp-toast.ts";
import { confirmDialog } from "../kit/omp-confirm.ts";
import {
  type Asset,
  ASSET_TYPE_SUGGESTIONS,
  type AssetFilter,
  type AssetMetadata,
  type AssetVersion,
  coerceMetadata,
  FILE_FILTERS,
  filterAssets,
  type LifecycleGraph,
  absInRoot,
  type FileRoot,
  findRootForPath,
  groupTamsRecordings,
  hasTamsPlay,
  parseOffsetNs,
  tamsExcerpt,
  type TamsRecording,
  type TamsTake,
  localWritableRoot,
  METADATA_CATEGORIES,
  type MetadataRows,
  type MetaFieldDef,
  metadataToRows,
  parseOptionalNumber,
  type Representation,
  REPRESENTATION_TYPE_SUGGESTIONS,
  representationSummary,
  rowsToMetadata,
  statusLabel,
  STORAGE_PROVIDER_SUGGESTIONS,
  type TamsPlay,
  tamsPlayArgs,
} from "./asset-view-logic.ts";

const POLL_INTERVAL_MS = 15000;

// Collection/AssetRelationship/AssetLink — Wire-Formate identisch zu
// internal/asset.Collection/AssetRelationship bzw. internal/
// assetlinks.Link (Kapitel 21 B12/B10 UI-Anbindung, Nachtrag 284).
// Lokale Deklaration statt eines Imports aus asset-view-logic.ts —
// diese drei brauchen (anders als Asset/AssetVersion/Representation)
// keine geteilte Filter-/Formular-Logik, gleiches Muster wie
// process-view.ts' AssetLink-Deklaration.
interface Collection {
  id: string;
  title: string;
  description?: string;
  createdBy: string;
  createdAt: string;
  updatedAt: string;
}

interface AssetRelationship {
  id: string;
  fromAssetId: string;
  toAssetId: string;
  type: string;
  createdBy: string;
  createdAt: string;
}

interface AssetLink {
  id: string;
  processExecutionId: string;
  assetVersionId: string;
  role: string;
  createdAt: string;
}

const FILE_STATE_LABEL: Record<string, () => string> = {
  present: () => tt("files.state.present"),
  missing: () => tt("files.state.missing"),
  unreachable: () => tt("files.state.unreachable"),
  unknown: () => tt("files.state.unknown"),
  unchecked: () => tt("files.state.unchecked"),
};

const FILE_FILTER_LABEL: Record<string, () => string> = {
  problem: () => tt("files.filter.problem"),
  ok: () => tt("files.filter.ok"),
  missing: () => tt("files.filter.missing"),
  partial: () => tt("files.filter.partial"),
  unreachable: () => tt("files.filter.unreachable"),
  unchecked: () => tt("files.filter.unchecked"),
  none: () => tt("files.filter.none"),
};

const RELATIONSHIP_TYPE_SUGGESTIONS = ["derived_from", "version_of", "part_of", "references"];

const STATUS_BADGE: Record<string, string> = {
  ingesting: "omp-badge-cue",
  registered: "omp-badge-cue",
  processing: "omp-badge-cue",
  ready: "omp-badge-info",
  in_review: "omp-badge-info",
  approved: "omp-badge-running",
  published: "omp-badge-running",
  archived: "",
  expired: "omp-badge-error",
  deleted: "omp-badge-error",
};

const VERSION_BADGE: Record<string, string> = {
  draft: "omp-badge-cue",
  published: "omp-badge-running",
  archived: "",
};

const VERSION_ACTION_LABEL: Record<string, { label: string; path: string }> = {
  published: { label: tt("asset.e9e284"), path: "publish" },
  archived: { label: tt("asset.f19dbc"), path: "archive" },
};

function escapeHtml(s: string): string {
  const div = document.createElement("div");
  div.textContent = s;
  return div.innerHTML;
}

function fmtTime(iso: string | undefined): string {
  if (!iso) return "–";
  return new Date(iso).toLocaleString();
}

function badge(text: string, cls: string): string {
  return `<span class="omp-badge ${cls}">${escapeHtml(text)}</span>`;
}

function fmtValue(v: unknown): string {
  if (typeof v === "string") return v;
  // Tabellenfeld (z. B. Musikliste): eine Zeile je Eintrag.
  if (Array.isArray(v) && v.length > 0 && v.every((r) => r && typeof r === "object" && !Array.isArray(r))) {
    return v.map((r) => Object.entries(r as Record<string, unknown>).map(([k, x]) => `${k}: ${x}`).join(" · ")).join("\n");
  }
  return JSON.stringify(v);
}

// Einmalig je Dokument angelegte <datalist>-Vorschläge für die freien
// Typ-Felder (Backend: TEXT ohne Enum) — ids sind dokumentweit.
function ensureDatalist(id: string, values: string[]) {
  if (document.getElementById(id)) return;
  const dl = document.createElement("datalist");
  dl.id = id;
  for (const v of values) {
    const opt = document.createElement("option");
    opt.value = v;
    dl.appendChild(opt);
  }
  document.body.appendChild(dl);
}

class AssetView extends HTMLElement {
  #assets: Asset[] = [];
  #lifecycle: LifecycleGraph = { asset: {}, version: {} };
  #selectedId: string | null = null;
  #versions: AssetVersion[] = [];
  #selectedVersionId: string | null = null;
  #reps: Representation[] = [];
  #relationships: AssetRelationship[] = [];
  #versionLinks: AssetLink[] = [];
  #filter: AssetFilter = { query: "", type: "", status: "", showDeleted: false, fileState: "" };
  // Dateizustand je Asset (Kapitel 86, GET /api/v1/files/asset-states) und je Representation des gewählten Assets.
  #fileStates = new Map<string, string>();
  #repHealth = new Map<string, { state: string; detail?: string; checkedAt?: string }>();
  #fileSelect!: HTMLSelectElement;
  // Volltextsuche (B11, Kapitel 21 Teil B, Nachtrag 284) — null = keine
  // Suche aktiv (Liste zeigt #assets client-gefiltert wie bisher,
  // unverändertes Verhalten). Nicht-null = Ergebnis von GET /api/v1/
  // assets/search, bereits nach Relevanz sortiert; #filter.query wird
  // dann NICHT mehr zusätzlich client-seitig angewendet (s. #renderList),
  // Typ/Status/"Gelöschte anzeigen" bleiben on top wirksam.
  #searchResults: Asset[] | null = null;
  #searchDebounce: number | undefined;

  // Collections (Kapitel 21 B12 UI-Anbindung, Nachtrag 284) — geteilte
  // Ansicht mit Assets statt eines eigenen Tabs: #viewMode schaltet
  // Liste UND Detailbereich um, #listEl/#detailEl bleiben dieselben
  // Container (kein zweiter #build()-Zweig nötig).
  #viewMode: "assets" | "collections" = "assets";
  #collections: Collection[] = [];
  #selectedCollectionId: string | null = null;
  #collectionMembers: Asset[] = [];
  #showCollectionForm = false;
  #editingCollection: Collection | null = null;

  #listEl!: HTMLElement;
  #detailEl!: HTMLElement;
  #countEl!: HTMLElement;
  #typeSelect!: HTMLSelectElement;
  #statusSelect!: HTMLSelectElement;
  #purgeBtn!: HTMLButtonElement;
  #filterBarEl!: HTMLElement;
  #assetsModeBtn!: HTMLButtonElement;
  #collectionsModeBtn!: HTMLButtonElement;
  #newBtn!: HTMLButtonElement;
  #tamsBtn!: HTMLButtonElement;
  #modal: HTMLElement | null = null;
  #pollHandle: number | undefined;
  #built = false;

  connectedCallback() {
    this.style.cssText =
      "display:block;background:var(--omp-bg);font-family:var(--omp-font);" +
      "font-size:var(--omp-font-size-sm);color:var(--omp-text);padding:var(--omp-space-3);" +
      "box-sizing:border-box;width:100%;height:100%;overflow:hidden;";
    if (!this.#built) this.#build();
    void this.#loadLifecycle().then(() => this.#refresh());
    this.#pollHandle = visibleInterval(() => void this.#refresh(), POLL_INTERVAL_MS);
  }

  disconnectedCallback() {
    if (this.#pollHandle !== undefined) window.clearInterval(this.#pollHandle);
  }

  // ---- Laden -----------------------------------------------------------------------------------

  async #loadLifecycle() {
    try {
      const res = await apiFetch("/api/v1/asset-lifecycle");
      if (res.ok) this.#lifecycle = await res.json();
    } catch {
      // ohne Graph werden schlicht keine Übergangs-Buttons angeboten
    }
  }

  /** Zeigt „Gelöschte aufräumen (n)“, sobald gelöschte Assets existieren. */
  #syncPurgeButton() {
    if (!this.#purgeBtn) return;
    const n = this.#assets.filter((a) => a.status === "deleted").length;
    this.#purgeBtn.style.display = n > 0 ? "" : "none";
    this.#purgeBtn.textContent = tt("asset.purge", { p0: n });
    this.#purgeBtn.title = tt("asset.purge.title");
  }

  async #purgeDeleted() {
    const n = this.#assets.filter((a) => a.status === "deleted").length;
    if (n === 0) return;
    if (!(await confirmDialog(tt("asset.purge.confirm", { p0: n }), { confirmLabel: tt("asset.purge.ok") }))) return;
    const res = await apiFetch("/api/v1/assets/purge-deleted", { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" });
    if (res.ok) {
      const r = (await res.json()) as { purged: number };
      showToast(tt("asset.purge.done", { p0: r.purged }), { variant: "info" });
      if (this.#selectedId && this.#assets.some((a) => a.id === this.#selectedId && a.status === "deleted")) this.#selectedId = "";
    } else {
      showToast(tt("misc.failedWith", { p0: tt("asset.purge.what"), p1: (await res.text()).trim() || res.status }), { variant: "error" });
    }
    await this.#refresh();
  }

  async #refresh() {
    try {
      const res = await apiFetch("/api/v1/assets");
      if (res.ok) this.#assets = (await res.json()) ?? [];
    } catch {
      // Orchestrator kurzzeitig nicht erreichbar — nächster Poll holt es auf.
    }
    try {
      const res = await apiFetch("/api/v1/collections");
      if (res.ok) this.#collections = (await res.json()) ?? [];
    } catch {
      // s.o.
    }
    try {
      const res = await apiFetch("/api/v1/files/asset-states");
      if (res.ok) {
        const body = (await res.json()) as { assets?: { assetId: string; state: string }[] };
        this.#fileStates = new Map((body.assets ?? []).map((s) => [s.assetId, s.state]));
      }
    } catch {
      // Dateien-Modul aus oder nicht erreichbar: der Dateifilter zeigt dann „nie geprüft“.
    }
    this.#syncPurgeButton();
    if (this.#selectedId) await this.#loadDetail(this.#selectedId);
    if (this.#selectedCollectionId) await this.#loadCollectionMembers(this.#selectedCollectionId);
    this.#renderList();
    this.#renderDetail();
  }

  // B11 — echte Postgres-Volltextsuche statt reinem Client-Substring
  // (asset-view-logic.ts filterAssets bleibt als Vorfilter/Typ-Status-
  // Filter bestehen, s. #renderList). Verwirft ein verspätet
  // eintreffendes Ergebnis, falls der Suchtext sich zwischenzeitlich
  // schon wieder geändert hat (kein Aufblitzen veralteter Treffer).
  async #runSearch(q: string) {
    try {
      const res = await apiFetch(`/api/v1/assets/search?q=${encodeURIComponent(q)}`);
      if (!res.ok) return;
      const results: Asset[] = (await res.json()) ?? [];
      if (this.#filter.query.trim() !== q) return;
      this.#searchResults = results;
      this.#renderList();
    } catch {
      // Orchestrator kurzzeitig nicht erreichbar — der Client-Substring-
      // Vorfilter bleibt sichtbar, nächste Eingabe versucht es erneut.
    }
  }

  async #loadDetail(assetId: string) {
    try {
      const res = await apiFetch(`/api/v1/assets/${assetId}/versions`);
      this.#versions = res.ok ? (await res.json()) ?? [] : [];
    } catch {
      return;
    }
    try {
      const res = await apiFetch(`/api/v1/assets/${assetId}/relationships`);
      this.#relationships = res.ok ? (await res.json()) ?? [] : [];
    } catch {
      // s.o.
    }
    // Ausgewählte Version halten, sonst aktuelle (veröffentlichte),
    // sonst neueste — damit Representations sofort sichtbar sind.
    if (!this.#versions.some((v) => v.id === this.#selectedVersionId)) {
      const asset = this.#assets.find((a) => a.id === assetId);
      const newest = [...this.#versions].sort((a, b) => b.versionNumber - a.versionNumber)[0];
      this.#selectedVersionId = asset?.currentVersionId ?? newest?.id ?? null;
    }
    try {
      const res = await apiFetch(`/api/v1/files/assets/${assetId}`);
      if (res.ok) {
        const body = (await res.json()) as { representations?: { representationId: string; state: string; detail?: string; checkedAt?: string }[] };
        this.#repHealth = new Map((body.representations ?? []).map((r) => [r.representationId, { state: r.state, detail: r.detail, checkedAt: r.checkedAt }]));
      }
    } catch {
      // Dateien-Modul aus: keine Zustandsanzeige.
    }
    if (this.#selectedVersionId) {
      try {
        const res = await apiFetch(`/api/v1/asset-versions/${this.#selectedVersionId}/representations`);
        this.#reps = res.ok ? (await res.json()) ?? [] : [];
      } catch {
        // s.o.
      }
      try {
        const res = await apiFetch(`/api/v1/asset-versions/${this.#selectedVersionId}/links`);
        this.#versionLinks = res.ok ? (await res.json()) ?? [] : [];
      } catch {
        // s.o.
      }
    } else {
      this.#reps = [];
      this.#versionLinks = [];
    }
  }

  async #loadCollections() {
    try {
      const res = await apiFetch("/api/v1/collections");
      if (res.ok) this.#collections = (await res.json()) ?? [];
      this.#renderList();
    } catch {
      // s.o.
    }
  }

  // Mitglieder als volle Asset-Objekte statt nur IDs (Backend liefert
  // bewusst nur IDs, s. handleListCollectionMembers-Doku) — #assets ist
  // bereits vollständig geladen (kein Filter server-seitig), ein Lookup
  // reicht, kein zweiter Roundtrip pro Mitglied nötig.
  async #loadCollectionMembers(collectionId: string) {
    try {
      const res = await apiFetch(`/api/v1/collections/${collectionId}/members`);
      const ids: string[] = res.ok ? ((await res.json()) ?? []) : [];
      this.#collectionMembers = ids.map((id) => this.#assets.find((a) => a.id === id)).filter((a): a is Asset => !!a);
    } catch {
      // s.o.
    }
  }

  async #select(id: string) {
    this.#selectedId = id;
    this.#selectedVersionId = null;
    this.#versions = [];
    this.#reps = [];
    this.#relationships = [];
    this.#versionLinks = [];
    this.#renderList();
    this.#renderDetail();
    // Volle Aktualisierung statt nur Detail: die Liste liefert auch die
    // rowVersion für CAS — sonst arbeitete ein Klick bis zum nächsten
    // Poll mit einem evtl. veralteten Stand.
    await this.#refresh();
  }

  async #selectVersion(id: string) {
    this.#selectedVersionId = id;
    if (this.#selectedId) await this.#loadDetail(this.#selectedId);
    this.#renderDetail();
  }

  // Fehlertext einer API-Antwort nutzerlesbar machen — 409 heißt hier
  // fast immer "jemand anderes war schneller" (CAS über rowVersion) oder
  // "Übergang/Änderung nicht erlaubt" (Zustandsgraph/B3).
  // Liefert true bei einem CAS-Konflikt (Aufrufer mit offenem Formular
  // schließt es dann: dessen rowVersion ist veraltet, ein erneutes
  // Speichern daraus scheiterte endlos bzw. dürfte fremde Änderungen
  // nicht überschreiben — der Nutzer öffnet es mit frischen Daten neu).
  async #reportError(what: string, res: Response): Promise<boolean> {
    const text = (await res.text()).trim();
    const conflict = res.status === 409 && text.includes("concurrent modification");
    if (conflict) {
      showToast(tt("asset.a7f595", { p0: what }), {
        variant: "error",
      });
    } else if (res.status === 409 && text.includes("not a draft")) {
      showToast(tt("asset.a1f55a", { p0: what }), {
        variant: "error",
      });
    } else if (res.status === 403) {
      showToast(tt("asset.22aa79", { p0: what }), { variant: "error" });
    } else {
      showToast(tt("misc.failedWith", { p0: what, p1: text || res.status }), { variant: "error" });
    }
    await this.#refresh();
    return conflict;
  }

  // ---- Mutationen ------------------------------------------------------------------------------

  async #createAsset(type: string, title: string, description: string): Promise<boolean> {
    const res = await apiFetch("/api/v1/assets", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ type, title, description }),
    });
    if (!res.ok) {
      await this.#reportError(tt("asset.6212ff"), res);
      return false;
    }
    const created = (await res.json()) as Asset;
    showToast(tt("asset.f4379f", { p0: created.title }), { variant: "info" });
    await this.#refresh();
    await this.#select(created.id);
    return true;
  }

  async #changeStatus(asset: Asset, to: string) {
    if (to === "deleted") {
      const ok = await confirmDialog(
        tt("asset.f5ce47", { p0: asset.title }),
        { confirmLabel: tt("asset.1010b0") },
      );
      if (!ok) return;
    }
    const res = await apiFetch(`/api/v1/assets/${asset.id}/status`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ expectedRowVersion: asset.rowVersion, status: to }),
    });
    if (!res.ok) {
      await this.#reportError(tt("asset.a0ba57"), res);
      return;
    }
    showToast(tt("asset.d9a5d0", { p0: statusLabel(to) }), { variant: "info" });
    await this.#refresh();
  }

  async #saveMetadata(asset: Asset, metadata: AssetMetadata): Promise<boolean> {
    const res = await apiFetch(`/api/v1/assets/${asset.id}/metadata`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ expectedRowVersion: asset.rowVersion, metadata }),
    });
    if (!res.ok) {
      if (res.status === 400) {
        const problems = await this.#validationProblems(res);
        if (problems) {
          showToast(`${tt("asset.d6ea46")}: ${problems}`, { variant: "error" });
          return false;
        }
      }
      return await this.#reportError(tt("asset.d6ea46"), res);
    }
    showToast(tt("asset.5156b5"), { variant: "info" });
    await this.#refresh();
    return true;
  }

  // Antwort 400 der Feld-Registry: {"error", "problems": [...]} — als lesbarer Text, sonst null.
  async #validationProblems(res: Response): Promise<string | null> {
    try {
      const j = (await res.clone().json()) as { problems?: string[] };
      return j.problems?.length ? j.problems.join("; ") : null;
    } catch {
      return null;
    }
  }

  async #loadFields(assetType: string): Promise<MetaFieldDef[]> {
    const res = await apiFetch(`/api/v1/asset-fields?assetType=${encodeURIComponent(assetType)}`);
    if (!res.ok) return [];
    return ((await res.json()) as { fields: MetaFieldDef[] }).fields ?? [];
  }

  // EBUCore (EBU Tech 3293): Export als Datei, Import mit Vorschau.
  async #exportEBUCore(asset: Asset) {
    const res = await apiFetch(`/api/v1/assets/${asset.id}/ebucore`);
    if (!res.ok) {
      showToast(tt("asset.ebu.exportFailed", { p0: res.status }), { variant: "error" });
      return;
    }
    const url = URL.createObjectURL(await res.blob());
    const a = document.createElement("a");
    a.href = url;
    a.download = `${asset.id}.ebucore.xml`;
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  #importEBUCore(asset: Asset) {
    const input = document.createElement("input");
    input.type = "file";
    input.accept = ".xml,application/xml,text/xml";
    input.addEventListener("change", async () => {
      const file = input.files?.[0];
      if (!file) return;
      const body = await file.text();
      const post = (q: string) =>
        apiFetch(`/api/v1/assets/${asset.id}/ebucore?${q}`, { method: "POST", headers: { "Content-Type": "application/xml" }, body });
      const dry = await post("dryRun=1");
      if (!dry.ok) {
        const problems = await this.#validationProblems(dry);
        showToast(tt("asset.ebu.importFailed", { p0: problems ?? (await dry.text()).trim() }), { variant: "error" });
        return;
      }
      const r = (await dry.json()) as { imported: { metadata: AssetMetadata; skipped?: string[] } };
      const n = Object.values(r.imported.metadata).reduce((sum, blk) => sum + Object.keys(blk ?? {}).length, 0);
      if (!(await confirmDialog(tt("asset.ebu.importConfirm", { p0: n, p1: file.name }), { confirmLabel: tt("asset.ebu.importOk") }))) return;
      const res = await post(`expectedRowVersion=${asset.rowVersion}`);
      if (!res.ok) {
        await this.#reportError(tt("asset.ebu.importFailed", { p0: "" }), res);
        return;
      }
      showToast(tt("asset.ebu.imported", { p0: n }), { variant: "info" });
      await this.#refresh();
    });
    input.click();
  }

  // Feldverwaltung (Kapitel 78.1): registrierte und mitgelieferte Felder, neue Felder anlegen, eigene löschen.
  async #openFieldManager() {
    const res = await apiFetch("/api/v1/asset-fields");
    if (!res.ok) {
      showToast(tt("asset.fields.loadFailed", { p0: res.status }), { variant: "error" });
      return;
    }
    const info = (await res.json()) as { fields: MetaFieldDef[]; categories: string[]; dataTypes: string[]; ebucoreTargets: string[] };
    this.#openModal(tt("asset.fields.title"), (modal, close) => {
      const hint = document.createElement("div");
      hint.style.cssText = "color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);margin-bottom:var(--omp-space-2);";
      hint.textContent = tt("asset.fields.hint");
      modal.appendChild(hint);

      const table = document.createElement("table");
      table.style.cssText = "border-collapse:collapse;width:100%;";
      table.setAttribute("data-role", "field-table");
      const cell = (txt: string, dim = false) => {
        const td = document.createElement("td");
        td.style.cssText = `padding:2px 8px 2px 0;vertical-align:top;${dim ? "color:var(--omp-text-dim);" : ""}`;
        td.textContent = txt;
        return td;
      };
      for (const f of info.fields) {
        const tr = document.createElement("tr");
        tr.setAttribute("data-field-id", f.id);
        const flags = [f.required ? tt("asset.fields.required") : "", f.multiple ? tt("asset.fields.multiple") : "", f.builtin ? tt("asset.fields.builtin") : ""]
          .filter(Boolean).join(", ");
        tr.append(
          cell(`${f.category}.${f.key}`, true),
          cell(f.label),
          cell(f.dataType + (f.enumValues?.length ? ` (${f.enumValues.join("/")})` : "")),
          cell(f.assetType || tt("asset.fields.allTypes"), true),
          cell(f.ebucoreTarget ? `EBUCore: ${f.ebucoreTarget}` : "", true),
          cell(flags, true),
        );
        const td = document.createElement("td");
        if (!f.builtin) {
          const rm = document.createElement("button");
          rm.textContent = "✕";
          rm.title = tt("asset.fields.delete");
          rm.setAttribute("data-role", "field-delete");
          rm.addEventListener("click", async () => {
            if (!(await confirmDialog(tt("asset.fields.deleteConfirm", { p0: f.label }), { confirmLabel: tt("asset.fields.delete") }))) return;
            const r = await apiFetch(`/api/v1/asset-fields/${encodeURIComponent(f.id)}`, { method: "DELETE" });
            if (!r.ok) {
              showToast(tt("misc.failedWith", { p0: tt("asset.fields.delete"), p1: (await r.text()).trim() || r.status }), { variant: "error" });
              return;
            }
            close();
            await this.#openFieldManager();
          });
          td.appendChild(rm);
        }
        tr.appendChild(td);
        table.appendChild(tr);
      }
      modal.appendChild(table);

      const title = document.createElement("div");
      title.style.cssText = "font-weight:600;margin-top:var(--omp-space-3);";
      title.textContent = tt("asset.fields.new");
      modal.appendChild(title);

      const select = (name: string, values: string[], labels?: Record<string, string>) => {
        const sel = document.createElement("select");
        sel.name = name;
        for (const v of values) {
          const o = document.createElement("option");
          o.value = v;
          o.textContent = labels?.[v] ?? v;
          sel.appendChild(o);
        }
        return sel;
      };
      const category = select("category", info.categories.filter((c) => c !== "system"));
      category.value = "custom";
      const key = this.#input("key", { placeholder: "kostenstelle" });
      const label = this.#input("label", { placeholder: tt("asset.fields.labelPh") });
      const dataType = select("dataType", info.dataTypes);
      const enumValues = this.#input("enumValues", { placeholder: tt("asset.fields.enumPh") });
      const assetType = this.#input("assetType", { placeholder: tt("asset.fields.allTypes"), list: "omp-asset-type-suggestions" });
      ensureDatalist("omp-asset-type-suggestions", ASSET_TYPE_SUGGESTIONS);
      const target = select("ebucoreTarget", ["", ...info.ebucoreTargets], { "": tt("asset.fields.noTarget") });
      const required = document.createElement("input");
      required.type = "checkbox";
      const multiple = document.createElement("input");
      multiple.type = "checkbox";
      modal.append(
        this.#field(tt("asset.fields.category"), category),
        this.#field(tt("asset.fields.key"), key, tt("asset.fields.keyHint")),
        this.#field(tt("asset.fields.label"), label),
        this.#field(tt("asset.fields.dataType"), dataType),
        this.#field(tt("asset.fields.enumValues"), enumValues),
        this.#field(tt("asset.fields.assetType"), assetType),
        this.#field(tt("asset.fields.ebucore"), target, tt("asset.fields.ebucoreHint")),
        this.#field(tt("asset.fields.required"), required),
        this.#field(tt("asset.fields.multiple"), multiple),
      );
      this.#actions(modal, close, tt("asset.fields.create"), (btn) => {
        const def = {
          category: category.value,
          key: key.value.trim(),
          label: label.value.trim(),
          dataType: dataType.value,
          assetType: assetType.value.trim(),
          ebucoreTarget: target.value,
          required: required.checked,
          multiple: multiple.checked,
          enumValues: enumValues.value.split(",").map((x) => x.trim()).filter(Boolean),
        };
        void this.#guard(btn, async () => {
          const r = await apiFetch("/api/v1/asset-fields", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(def) });
          if (!r.ok) {
            showToast(tt("misc.failedWith", { p0: tt("asset.fields.create"), p1: (await r.text()).trim() || r.status }), { variant: "error" });
            return false;
          }
          showToast(tt("asset.fields.created", { p0: def.label }), { variant: "info" });
          setTimeout(() => void this.#openFieldManager(), 0);
          return true;
        }, close);
      });
    }, "820px");
  }

  async #createVersion(assetId: string, parentVersionId: string, changeReason: string): Promise<boolean> {
    const res = await apiFetch(`/api/v1/assets/${assetId}/versions`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ parentVersionId, changeReason }),
    });
    if (!res.ok) {
      await this.#reportError(tt("asset.78e208"), res);
      return false;
    }
    const v = (await res.json()) as AssetVersion;
    this.#selectedVersionId = v.id;
    showToast(tt("asset.c3b3be", { p0: v.versionNumber }), { variant: "info" });
    await this.#refresh();
    return true;
  }

  async #versionAction(v: AssetVersion, to: string) {
    const action = VERSION_ACTION_LABEL[to];
    if (!action) return;
    if (to === "published") {
      const ok = await confirmDialog(
        tt("asset.aa9c03", { p0: v.versionNumber }),
        { confirmLabel: tt("asset.e9e284") },
      );
      if (!ok) return;
    }
    const res = await apiFetch(`/api/v1/asset-versions/${v.id}/${action.path}`, { method: "POST" });
    if (!res.ok) {
      await this.#reportError(action.label, res);
      return;
    }
    showToast(tt("asset.969e32", { p0: v.versionNumber, p1: action.label }), { variant: "info" });
    await this.#refresh();
  }

  async #createRepresentation(versionId: string, rep: Partial<Representation>): Promise<boolean> {
    const res = await apiFetch(`/api/v1/asset-versions/${versionId}/representations`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(rep),
    });
    if (!res.ok) {
      await this.#reportError(tt("asset.d6bd6d"), res);
      return false;
    }
    showToast(tt("asset.82ffcd"), { variant: "info" });
    await this.#refresh();
    return true;
  }

  async #deleteRepresentation(rep: Representation) {
    const ok = await confirmDialog(tt("asset.bcaf91", { p0: rep.type, p1: rep.storage.uri }), {
      confirmLabel: tt("asset.513d30"),
    });
    if (!ok) return;
    const res = await apiFetch(`/api/v1/representations/${rep.id}`, { method: "DELETE" });
    if (!res.ok) {
      await this.#reportError(tt("asset.635d5f"), res);
      return;
    }
    await this.#refresh();
  }

  // ---- Collections (B12) ------------------------------------------------------------------------

  async #selectCollection(id: string) {
    this.#selectedCollectionId = id;
    this.#collectionMembers = [];
    this.#renderList();
    this.#renderDetail();
    await this.#loadCollectionMembers(id);
    this.#renderDetail();
  }

  async #createCollection(title: string, description: string): Promise<boolean> {
    const res = await apiFetch("/api/v1/collections", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ title, description }),
    });
    if (!res.ok) {
      showToast(tt("asset.a2d14c", { p0: await res.text() }), { variant: "error" });
      return false;
    }
    const created = (await res.json()) as Collection;
    await this.#loadCollections();
    this.#selectedCollectionId = created.id;
    this.#renderList();
    this.#renderDetail();
    showToast(tt("asset.8e4d30", { p0: created.title }), { variant: "info" });
    return true;
  }

  async #updateCollection(collection: Collection, title: string, description: string): Promise<boolean> {
    const res = await apiFetch(`/api/v1/collections/${collection.id}`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ title, description }),
    });
    if (!res.ok) {
      showToast(tt("asset.616d9c", { p0: await res.text() }), { variant: "error" });
      return false;
    }
    await this.#loadCollections();
    this.#renderList();
    this.#renderDetail();
    showToast(tt("asset.314d13"), { variant: "info" });
    return true;
  }

  async #deleteCollection(collection: Collection) {
    const ok = await confirmDialog(tt("asset.295f4a", { p0: collection.title }), {
      confirmLabel: tt("asset.1010b0"),
    });
    if (!ok) return;
    const res = await apiFetch(`/api/v1/collections/${collection.id}`, { method: "DELETE" });
    if (!res.ok) {
      showToast(tt("asset.05f6da", { p0: await res.text() }), { variant: "error" });
      return;
    }
    if (this.#selectedCollectionId === collection.id) this.#selectedCollectionId = null;
    await this.#loadCollections();
    this.#renderList();
    this.#renderDetail();
  }

  async #addCollectionMember(collectionId: string, assetId: string) {
    const res = await apiFetch(`/api/v1/collections/${collectionId}/members`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ assetId }),
    });
    if (!res.ok) {
      showToast(tt("asset.3f05b9", { p0: await res.text() }), { variant: "error" });
      return;
    }
    await this.#loadCollectionMembers(collectionId);
    this.#renderDetail();
  }

  async #removeCollectionMember(collectionId: string, assetId: string) {
    const res = await apiFetch(`/api/v1/collections/${collectionId}/members/${assetId}`, { method: "DELETE" });
    if (!res.ok) {
      showToast(tt("asset.64bd21", { p0: await res.text() }), { variant: "error" });
      return;
    }
    await this.#loadCollectionMembers(collectionId);
    this.#renderDetail();
  }

  // ---- Beziehungen (B12) ------------------------------------------------------------------------

  async #createRelationship(fromAssetId: string, toAssetId: string, type: string): Promise<boolean> {
    const res = await apiFetch("/api/v1/asset-relationships", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ fromAssetId, toAssetId, type }),
    });
    if (!res.ok) {
      showToast(tt("asset.094e46", { p0: await res.text() }), { variant: "error" });
      return false;
    }
    showToast(tt("asset.9c121d"), { variant: "info" });
    await this.#refresh();
    return true;
  }

  async #deleteRelationship(rel: AssetRelationship) {
    const ok = await confirmDialog(tt("asset.fd5d3f"), { confirmLabel: tt("asset.513d30") });
    if (!ok) return;
    const res = await apiFetch(`/api/v1/asset-relationships/${rel.id}`, { method: "DELETE" });
    if (!res.ok) {
      showToast(tt("asset.64bd21", { p0: await res.text() }), { variant: "error" });
      return;
    }
    await this.#refresh();
  }

  // ---- Asset-Links / verknüpfte Prozessläufe (B10) -----------------------------------------------
  // Anlegen passiert bewusst NICHT hier — process-view.ts' Execution-
  // Detail ist der natürliche Ort dafür (dort ist die Execution bereits
  // ausgewählt, hier müsste man sie erst suchen), s. dortige
  // #renderAssetLinksSection-Doku. Diese Ansicht zeigt nur, entfernt
  // aber auch (harmlos, DELETE ist idempotent/eigenständig).
  async #deleteAssetLink(link: AssetLink) {
    const res = await apiFetch(`/api/v1/asset-links/${link.id}`, { method: "DELETE" });
    if (!res.ok) {
      showToast(tt("asset.64bd21", { p0: await res.text() }), { variant: "error" });
      return;
    }
    await this.#refresh();
  }

  // ---- Grundgerüst (einmalig) ------------------------------------------------------------------

  #build() {
    this.#built = true;
    const layout = document.createElement("div");
    layout.style.cssText = "display:grid;grid-template-columns:300px 1fr;gap:var(--omp-space-3);height:100%;";

    const left = document.createElement("div");
    left.style.cssText = "display:flex;flex-direction:column;gap:var(--omp-space-2);min-height:0;";

    left.appendChild(this.#buildModeToggle());

    const heading = document.createElement("div");
    heading.style.cssText = "display:flex;justify-content:space-between;align-items:center;";
    this.#countEl = document.createElement("span");
    this.#countEl.className = "omp-h1";
    this.#newBtn = document.createElement("button");
    this.#newBtn.className = "omp-btn-primary";
    this.#newBtn.textContent = tt("asset.8df699");
    this.#newBtn.setAttribute("data-role", "asset-new");
    this.#newBtn.addEventListener("click", () => {
      if (this.#viewMode === "assets") this.#openCreateModal();
      else this.#openCollectionModal(null);
    });
    this.#tamsBtn = document.createElement("button");
    this.#tamsBtn.textContent = tt("tams.browse");
    this.#tamsBtn.setAttribute("data-role", "asset-tams-browse");
    this.#tamsBtn.addEventListener("click", () => void this.#openTamsBrowseModal());
    heading.append(this.#countEl, this.#newBtn);
    left.appendChild(heading);
    left.appendChild(this.#tamsBtn);
    this.#filterBarEl = this.#buildFilterBar();
    left.appendChild(this.#filterBarEl);

    this.#listEl = document.createElement("div");
    this.#listEl.style.cssText = "display:flex;flex-direction:column;gap:var(--omp-space-2);min-height:0;overflow-y:auto;";
    left.appendChild(this.#listEl);

    this.#detailEl = document.createElement("div");
    this.#detailEl.style.cssText = "display:flex;flex-direction:column;gap:var(--omp-space-3);min-height:0;overflow-y:auto;";

    layout.append(left, this.#detailEl);
    this.appendChild(layout);
    this.#applyViewModeStyles();
  }

  // Umschalter Assets/Collections — zwei persistente Buttons (kein
  // Rebuild bei jedem Klick, gleiches Rechtfertigungs-Muster wie
  // #listEl/#detailEl: nur Textfelder brauchen Fokus-Stabilität, Buttons
  // nicht, aber eine feste Referenz hält den Code hier einfacher als ein
  // vollständiger Sub-Tab-Bar-Rebuild wie in admin-view.ts).
  #buildModeToggle(): HTMLElement {
    const wrap = document.createElement("div");
    wrap.style.cssText = "display:flex;border:1px solid var(--omp-border);border-radius:0;overflow:hidden;";
    this.#assetsModeBtn = document.createElement("button");
    this.#assetsModeBtn.type = "button";
    this.#assetsModeBtn.textContent = tt("asset.9aedea");
    this.#collectionsModeBtn = document.createElement("button");
    this.#collectionsModeBtn.type = "button";
    this.#collectionsModeBtn.textContent = tt("asset.a9fc91");
    this.#assetsModeBtn.addEventListener("click", () => this.#setViewMode("assets"));
    this.#collectionsModeBtn.addEventListener("click", () => this.#setViewMode("collections"));
    wrap.append(this.#assetsModeBtn, this.#collectionsModeBtn);
    // #applyViewModeStyles() NICHT hier aufrufen — sie liest #filterBarEl/
    // #newBtn, die erst später in #build() zugewiesen werden (echter
    // Bug live gefunden: "Cannot read properties of undefined" beim
    // ersten Öffnen des Assets-Tabs). #build() ruft sie stattdessen
    // einmal ganz am Ende auf, wenn alle Felder gesetzt sind.
    return wrap;
  }

  #applyViewModeStyles() {
    const base = "flex:1;border:none;padding:6px 8px;font-family:var(--omp-font);font-size:var(--omp-font-size-sm);cursor:pointer;";
    const active = "background:var(--omp-surface-raised);color:var(--omp-text);font-weight:600;";
    const inactive = "background:transparent;color:var(--omp-text-dim);";
    this.#assetsModeBtn.style.cssText = base + (this.#viewMode === "assets" ? active : inactive);
    this.#collectionsModeBtn.style.cssText = base + (this.#viewMode === "collections" ? active : inactive);
    this.#filterBarEl.style.display = this.#viewMode === "assets" ? "" : "none";
    this.#newBtn.textContent = this.#viewMode === "assets" ? tt("asset.8df699") : tt("asset.e603cf");
    this.#tamsBtn.style.display = this.#viewMode === "assets" ? "" : "none";
  }

  #setViewMode(mode: "assets" | "collections") {
    if (this.#viewMode === mode) return;
    this.#viewMode = mode;
    this.#selectedId = null;
    this.#selectedCollectionId = null;
    this.#applyViewModeStyles();
    if (mode === "collections" && this.#collections.length === 0) void this.#loadCollections();
    this.#renderList();
    this.#renderDetail();
  }

  #buildFilterBar(): HTMLElement {
    const bar = document.createElement("div");
    bar.style.cssText = "display:flex;flex-direction:column;gap:4px;";

    const searchWrap = document.createElement("span");
    searchWrap.className = "omp-search-wrap";
    searchWrap.style.cssText = "display:block;";
    const search = document.createElement("input");
    search.className = "omp-search-input";
    search.type = "search";
    search.placeholder = tt("asset.436362");
    search.style.cssText = "width:100%;box-sizing:border-box;";
    search.addEventListener("input", () => {
      this.#filter.query = search.value;
      // Sofortiges Feedback aus dem bereits geladenen #assets (client-
      // seitiger Substring-Vorfilter, wie bisher), dann — nach kurzer
      // Verzögerung gegen einen Request pro Tastendruck — die echte
      // Volltextsuche (B11), die deren Ergebnis ersetzt (Relevanz-
      // Ranking + Metadaten-Treffer, die die reine Substring-Suche nie
      // finden konnte).
      this.#searchResults = null;
      this.#renderList();
      if (this.#searchDebounce !== undefined) window.clearTimeout(this.#searchDebounce);
      const q = search.value.trim();
      if (!q) return;
      this.#searchDebounce = window.setTimeout(() => void this.#runSearch(q), 250);
    });
    searchWrap.appendChild(search);
    bar.appendChild(searchWrap);

    const row = document.createElement("div");
    row.style.cssText = "display:flex;gap:4px;";
    this.#typeSelect = document.createElement("select");
    this.#typeSelect.style.cssText = "flex:1;min-width:0;";
    this.#typeSelect.addEventListener("change", () => {
      this.#filter.type = this.#typeSelect.value;
      this.#renderList();
    });
    this.#statusSelect = document.createElement("select");
    this.#statusSelect.style.cssText = "flex:1;min-width:0;";
    this.#statusSelect.addEventListener("change", () => {
      this.#filter.status = this.#statusSelect.value;
      this.#renderList();
    });
    row.append(this.#typeSelect, this.#statusSelect);
    bar.appendChild(row);
    // Dateifilter (Kapitel 86): Assets, deren Dateien fehlen, teilweise fehlen oder nicht erreichbar sind.
    this.#fileSelect = document.createElement("select");
    this.#fileSelect.setAttribute("data-role", "asset-file-filter");
    this.#fileSelect.style.cssText = "width:100%;";
    for (const [value, label] of [["", tt("files.filter.all")], ...FILE_FILTERS.map((f) => [f, FILE_FILTER_LABEL[f]()])]) {
      const opt = document.createElement("option");
      opt.value = value;
      opt.textContent = label;
      this.#fileSelect.appendChild(opt);
    }
    this.#fileSelect.addEventListener("change", () => {
      this.#filter.fileState = this.#fileSelect.value;
      this.#renderList();
    });
    bar.appendChild(this.#fileSelect);

    const delLabel = document.createElement("label");
    delLabel.style.cssText = "display:flex;align-items:center;gap:4px;color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);";
    const delCb = document.createElement("input");
    delCb.type = "checkbox";
    delCb.addEventListener("change", () => {
      this.#filter.showDeleted = delCb.checked;
      this.#renderList();
    });
    delLabel.append(delCb, document.createTextNode(tt("asset.7cf160")));
    bar.appendChild(delLabel);
    // Aufräumen: als gelöscht markierte Assets endgültig entfernen (nur Administratoren, nur wenn welche da sind)
    this.#purgeBtn = document.createElement("button");
    this.#purgeBtn.setAttribute("data-role", "asset-purge");
    this.#purgeBtn.style.cssText = "display:none;cursor:pointer;font-size:var(--omp-font-size-xs);padding:2px 8px;";
    this.#purgeBtn.addEventListener("click", () => void this.#purgeDeleted());
    bar.appendChild(this.#purgeBtn);
    return bar;
  }

  // Optionen der Typ-/Status-Auswahl aus den geladenen Daten bzw. dem
  // Zustandsgraphen ableiten — ein gewählter Wert bleibt erhalten, auch
  // wenn er gerade in keinem Asset mehr vorkommt.
  #syncFilterOptions() {
    const fill = (sel: HTMLSelectElement, allLabel: string, values: [string, string][]) => {
      const current = sel.value;
      sel.replaceChildren();
      const all = document.createElement("option");
      all.value = "";
      all.textContent = allLabel;
      sel.appendChild(all);
      for (const [value, label] of values) {
        const opt = document.createElement("option");
        opt.value = value;
        opt.textContent = label;
        sel.appendChild(opt);
      }
      sel.value = values.some(([v]) => v === current) ? current : "";
    };
    const types = new Set(this.#assets.map((a) => a.type));
    if (this.#filter.type) types.add(this.#filter.type);
    fill(this.#typeSelect, tt("asset.189c03"), [...types].sort().map((t) => [t, t]));

    const statuses = new Set<string>(Object.keys(this.#lifecycle.asset));
    for (const tos of Object.values(this.#lifecycle.asset)) for (const s of tos) statuses.add(s);
    for (const a of this.#assets) statuses.add(a.status);
    const order = ["ingesting", "registered", "processing", "ready", "in_review", "approved", "published", "archived", "expired", "deleted"];
    const sorted = [...statuses].sort((a, b) => (order.indexOf(a) + 1 || 99) - (order.indexOf(b) + 1 || 99));
    fill(this.#statusSelect, tt("asset.bcec0a"), sorted.map((s) => [s, statusLabel(s)]));
  }

  // ---- Liste -----------------------------------------------------------------------------------

  #renderList() {
    if (this.#viewMode === "collections") {
      this.#renderCollectionList();
      return;
    }
    this.#syncFilterOptions();
    // #searchResults != null: die echte Volltextsuche (B11) hat bereits
    // nach Relevanz gefiltert/sortiert — #filter.query hier NICHT noch
    // einmal per Substring anwenden (Ranking-Reihenfolge bliebe erhalten,
    // Typ/Status/showDeleted bleiben als zusätzliche UND-Kriterien aktiv).
    const source = this.#searchResults ?? this.#assets;
    const visible = filterAssets(source, this.#searchResults ? { ...this.#filter, query: "" } : this.#filter, this.#fileStates);
    this.#countEl.textContent = visible.length === this.#assets.length
      ? tt("asset.81c00b", { p0: this.#assets.length })
      : tt("asset.030c2c", { p0: visible.length, p1: this.#assets.length });
    this.#listEl.replaceChildren();

    if (this.#assets.length === 0) {
      const empty = document.createElement("div");
      empty.className = "omp-empty";
      empty.textContent = tt("asset.d82a29");
      this.#listEl.appendChild(empty);
      return;
    }
    if (visible.length === 0) {
      const empty = document.createElement("div");
      empty.className = "omp-empty";
      empty.textContent = tt("asset.134dba");
      this.#listEl.appendChild(empty);
      return;
    }

    for (const a of visible) {
      const card = document.createElement("div");
      card.className = "omp-card-compact";
      card.setAttribute("data-asset-id", a.id);
      card.style.cssText = "cursor:pointer;" + (a.id === this.#selectedId ? "border-color:var(--omp-info);" : "");
      card.innerHTML = `
        <div style="display:flex;justify-content:space-between;gap:6px;align-items:baseline;">
          <span style="font-weight:600;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">${escapeHtml(a.title)}</span>
          <span>${this.#fileStates.get(a.id) === "missing" || this.#fileStates.get(a.id) === "partial" ? `<span data-role="asset-file-warn" title="${escapeHtml(tt("files.warn.missing"))}" style="color:var(--omp-danger,#d44);">⚠</span> ` : ""}${badge(statusLabel(a.status), STATUS_BADGE[a.status] ?? "")}</span>
        </div>
        <div style="color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);">${escapeHtml(a.type)} · ${fmtTime(a.updatedAt)}</div>
      `;
      card.addEventListener("click", () => void this.#select(a.id));
      this.#listEl.appendChild(card);
    }
  }

  #renderCollectionList() {
    this.#countEl.textContent = tt("asset.4f17fd", { p0: this.#collections.length });
    this.#listEl.replaceChildren();

    if (this.#collections.length === 0) {
      const empty = document.createElement("div");
      empty.className = "omp-empty";
      empty.textContent = tt("asset.3c636c");
      this.#listEl.appendChild(empty);
      return;
    }

    for (const c of this.#collections) {
      const card = document.createElement("div");
      card.className = "omp-card-compact";
      card.style.cssText = "cursor:pointer;" + (c.id === this.#selectedCollectionId ? "border-color:var(--omp-info);" : "");
      card.innerHTML = `
        <div style="font-weight:600;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">${escapeHtml(c.title)}</div>
        ${c.description ? `<div style="color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);margin-top:2px;">${escapeHtml(c.description)}</div>` : ""}
      `;
      card.addEventListener("click", () => void this.#selectCollection(c.id));
      this.#listEl.appendChild(card);
    }
  }

  // ---- Detail ----------------------------------------------------------------------------------

  #renderDetail() {
    if (this.#viewMode === "collections") {
      this.#renderCollectionDetail();
      return;
    }
    this.#detailEl.replaceChildren();
    const asset = this.#assets.find((a) => a.id === this.#selectedId);
    if (!asset) {
      const empty = document.createElement("div");
      empty.className = "omp-empty";
      empty.textContent = tt("asset.fc1c89");
      this.#detailEl.appendChild(empty);
      return;
    }
    this.#detailEl.append(
      this.#renderHeader(asset),
      this.#costCenterCard("asset", asset.id),
      this.#renderMetadata(asset),
      this.#renderVersions(asset),
      this.#renderRepresentations(),
      this.#renderVersionLinks(),
      this.#renderRelationships(asset),
    );
  }

  // Kostenstelle der Abrechnung: nur die Administration sieht und ändert sie; ohne Modul bleibt die Karte leer.
  #costCenterCard(type: "asset" | "collection", id: string): HTMLElement {
    const card = document.createElement("div");
    void (async () => {
      const res = await apiFetch(`/api/v1/billing/assignments?type=${type}&id=${encodeURIComponent(id)}`);
      if (!res.ok) return;
      const a = (await res.json()) as { costCenterId: string; inherited: string };
      const all = await loadCostCenters(apiFetch);
      const inherited = all.find((c) => c.id === a.inherited);
      const sel = await costCenterSelect(apiFetch, inherited ? tt("kst.inherited", { p0: `${inherited.number} · ${inherited.name}` }) : tt("kst.none"), a.costCenterId);
      if (!sel) return;
      sel.addEventListener("change", async () => {
        const r = await apiFetch("/api/v1/billing/assignments", { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ type, id, costCenterId: sel.value }) });
        if (r.ok) showToast(tt("kst.saved"), { variant: "info" });
        else showToast(await r.text(), { variant: "error" });
      });
      card.className = "omp-card";
      const label = document.createElement("label");
      label.style.cssText = "display:flex;gap:8px;align-items:center;flex-wrap:wrap;";
      label.append(tt("kst.label"), sel);
      card.append(label);
    })();
    return card;
  }

  #renderCollectionDetail() {
    this.#detailEl.replaceChildren();
    const collection = this.#collections.find((c) => c.id === this.#selectedCollectionId);
    if (!collection) {
      const empty = document.createElement("div");
      empty.className = "omp-empty";
      empty.textContent = tt("asset.c90ab1");
      this.#detailEl.appendChild(empty);
      return;
    }

    const header = document.createElement("div");
    header.className = "omp-card";
    header.innerHTML = `
      <div style="display:flex;justify-content:space-between;align-items:baseline;gap:8px;">
        <div class="omp-h1">${escapeHtml(collection.title)}</div>
      </div>
      <div style="color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);margin-top:4px;">
        ${tt("asset.ce0116", { p0: escapeHtml(collection.createdBy), p1: fmtTime(collection.createdAt) })}
      </div>
      ${collection.description ? `<div style="margin-top:var(--omp-space-2);">${escapeHtml(collection.description)}</div>` : ""}
    `;
    const actionsRow = document.createElement("div");
    actionsRow.style.cssText = "display:flex;gap:8px;margin-top:var(--omp-space-2);";
    const editBtn = document.createElement("button");
    editBtn.textContent = tt("asset.5ad05d");
    editBtn.addEventListener("click", () => this.#openCollectionModal(collection));
    const delBtn = document.createElement("button");
    delBtn.textContent = tt("asset.1010b0");
    delBtn.className = "omp-btn-danger";
    delBtn.addEventListener("click", () => void this.#deleteCollection(collection));
    actionsRow.append(editBtn, delBtn);
    header.appendChild(actionsRow);
    this.#detailEl.append(header, this.#costCenterCard("collection", collection.id));

    const membersCard = document.createElement("div");
    membersCard.className = "omp-card";
    const head = document.createElement("div");
    head.style.cssText = "display:flex;justify-content:space-between;align-items:center;margin-bottom:var(--omp-space-2);";
    head.innerHTML = `<span style="font-weight:600;">${tt("asset.6a7843", { p0: this.#collectionMembers.length })}</span>`;
    const addBtn = document.createElement("button");
    addBtn.textContent = tt("asset.a88ee3");
    addBtn.addEventListener("click", () => this.#openAddMemberModal(collection));
    head.appendChild(addBtn);
    membersCard.appendChild(head);

    if (this.#collectionMembers.length === 0) {
      const empty = document.createElement("div");
      empty.className = "omp-empty";
      empty.textContent = tt("asset.046622");
      membersCard.appendChild(empty);
    } else {
      for (const a of this.#collectionMembers) {
        const row = document.createElement("div");
        row.style.cssText = "display:flex;justify-content:space-between;align-items:center;padding:4px;border-bottom:1px solid var(--omp-border);gap:8px;";
        const left = document.createElement("span");
        left.innerHTML = `${escapeHtml(a.title)} <span style="color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);">(${escapeHtml(a.type)})</span>`;
        const removeBtn = document.createElement("button");
        removeBtn.textContent = tt("asset.513d30");
        removeBtn.addEventListener("click", () => void this.#removeCollectionMember(collection.id, a.id));
        row.append(left, removeBtn);
        membersCard.appendChild(row);
      }
    }
    this.#detailEl.appendChild(membersCard);
  }

  // Beziehungen (B12) — beide Richtungen (fromAssetId/toAssetId können
  // dieses Asset sein, s. handleListAssetRelationships-Doku), Pfeil zeigt
  // die tatsächliche Richtung statt sie zu verschleiern.
  #renderRelationships(asset: Asset): HTMLElement {
    const card = document.createElement("div");
    card.className = "omp-card";
    const head = document.createElement("div");
    head.style.cssText = "display:flex;justify-content:space-between;align-items:center;margin-bottom:var(--omp-space-2);";
    head.innerHTML = `<span style="font-weight:600;">${tt("asset.074891", { p0: this.#relationships.length })}</span>`;
    const addBtn = document.createElement("button");
    addBtn.textContent = tt("y.addRel");
    addBtn.addEventListener("click", () => this.#openCreateRelationshipModal(asset));
    head.appendChild(addBtn);
    card.appendChild(head);

    if (this.#relationships.length === 0) {
      const empty = document.createElement("div");
      empty.className = "omp-empty";
      empty.textContent = tt("asset.d19df7");
      card.appendChild(empty);
      return card;
    }

    for (const rel of this.#relationships) {
      const outgoing = rel.fromAssetId === asset.id;
      const otherId = outgoing ? rel.toAssetId : rel.fromAssetId;
      const other = this.#assets.find((a) => a.id === otherId);
      const row = document.createElement("div");
      row.style.cssText = "display:flex;justify-content:space-between;align-items:center;padding:4px;border-bottom:1px solid var(--omp-border);gap:8px;";
      const left = document.createElement("span");
      left.innerHTML = `${outgoing ? "→" : "←"} <span style="color:var(--omp-text-dim);">${escapeHtml(rel.type)}</span> ${escapeHtml(other?.title ?? otherId)}`;
      const delBtn = document.createElement("button");
      delBtn.textContent = tt("asset.513d30");
      delBtn.addEventListener("click", () => void this.#deleteRelationship(rel));
      row.append(left, delBtn);
      card.appendChild(row);
    }
    return card;
  }

  // Verknüpfte Prozessläufe (B10) — read-only bis auf "Entfernen":
  // Anlegen passiert in process-view.ts' Execution-Detail (s. dortige
  // Doku), hier nur Sichtbarkeit + Aufräumen.
  #renderVersionLinks(): HTMLElement {
    const card = document.createElement("div");
    card.className = "omp-card";
    const version = this.#versions.find((v) => v.id === this.#selectedVersionId);
    card.innerHTML = `<div style="font-weight:600;margin-bottom:var(--omp-space-2);">${tt("asset.565da9", { p0: version ? tt("asset.311f64", { p0: version.versionNumber }) : "", p1: this.#versionLinks.length })}</div>`;
    if (!version) {
      const empty = document.createElement("div");
      empty.className = "omp-empty";
      empty.textContent = tt("asset.a6915d");
      card.appendChild(empty);
      return card;
    }
    if (this.#versionLinks.length === 0) {
      const empty = document.createElement("div");
      empty.className = "omp-empty";
      empty.textContent = tt("asset.8599a1");
      card.appendChild(empty);
      return card;
    }
    for (const link of this.#versionLinks) {
      const row = document.createElement("div");
      row.style.cssText = "display:flex;justify-content:space-between;align-items:center;padding:4px;border-bottom:1px solid var(--omp-border);gap:8px;";
      const left = document.createElement("span");
      left.innerHTML = `${badge(link.role, link.role === "input" ? "omp-badge-info" : "omp-badge-running")} <span style="font-family:ui-monospace,monospace;font-size:var(--omp-font-size-xs);" title="${escapeHtml(link.processExecutionId)}">${escapeHtml(link.processExecutionId.slice(0, 8))}…</span>`;
      const delBtn = document.createElement("button");
      delBtn.textContent = tt("asset.513d30");
      delBtn.addEventListener("click", () => void this.#deleteAssetLink(link));
      row.append(left, delBtn);
      card.appendChild(row);
    }
    return card;
  }

  #renderHeader(asset: Asset): HTMLElement {
    const card = document.createElement("div");
    card.className = "omp-card";
    const current = this.#versions.find((v) => v.id === asset.currentVersionId);
    card.innerHTML = `
      <div style="display:flex;justify-content:space-between;align-items:baseline;gap:8px;">
        <div class="omp-h1">${escapeHtml(asset.title)}</div>
        ${badge(statusLabel(asset.status), STATUS_BADGE[asset.status] ?? "")}
      </div>
      <div style="color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);margin-top:4px;">
        ${tt("asset.9f8ebb", { p0: escapeHtml(asset.type), p1: current ? `v${current.versionNumber}` : "–", p2: escapeHtml(asset.createdBy), p3: fmtTime(asset.createdAt), p4: escapeHtml(asset.updatedBy || asset.createdBy), p5: fmtTime(asset.updatedAt) })}
      </div>
      ${asset.description ? `<div style="margin-top:var(--omp-space-2);">${escapeHtml(asset.description)}</div>` : ""}
    `;

    const targets = this.#lifecycle.asset[asset.status] ?? [];
    const row = document.createElement("div");
    row.style.cssText = "display:flex;flex-wrap:wrap;align-items:center;gap:4px;margin-top:var(--omp-space-2);";
    const lbl = document.createElement("span");
    lbl.style.cssText = "color:var(--omp-text-dim);margin-right:4px;";
    lbl.textContent = targets.length ? tt("asset.d3fbe7") : tt("asset.6e8ae6");
    row.appendChild(lbl);
    // "Gelöscht" bewusst ans Ende und als Gefahr markiert.
    for (const to of [...targets].sort((a, b) => Number(a === "deleted") - Number(b === "deleted"))) {
      const btn = document.createElement("button");
      btn.textContent = `→ ${statusLabel(to)}`;
      btn.setAttribute("data-status-target", to);
      if (to === "deleted") btn.className = "omp-btn-danger";
      btn.addEventListener("click", () => void this.#changeStatus(asset, to));
      row.appendChild(btn);
    }
    card.appendChild(row);
    return card;
  }

  #renderMetadata(asset: Asset): HTMLElement {
    const card = document.createElement("div");
    card.className = "omp-card";
    const head = document.createElement("div");
    head.style.cssText = "display:flex;justify-content:space-between;align-items:center;margin-bottom:var(--omp-space-2);";
    head.innerHTML = `<span style="font-weight:600;">${tt("asset.154818")}</span>`;
    const editBtn = document.createElement("button");
    editBtn.textContent = tt("asset.5ad05d");
    editBtn.setAttribute("data-role", "metadata-edit");
    editBtn.addEventListener("click", () => void this.#openMetadataModal(asset));
    const tools = document.createElement("span");
    tools.style.cssText = "display:flex;gap:4px;";
    const mk = (role: string, text: string, title: string, fn: () => void) => {
      const b = document.createElement("button");
      b.textContent = text;
      b.title = title;
      b.setAttribute("data-role", role);
      b.addEventListener("click", fn);
      return b;
    };
    tools.append(
      mk("ebucore-export", tt("asset.ebu.export"), tt("asset.ebu.exportHint"), () => void this.#exportEBUCore(asset)),
      mk("ebucore-import", tt("asset.ebu.import"), tt("asset.ebu.importHint"), () => this.#importEBUCore(asset)),
      mk("fields-manage", tt("asset.fields.manage"), tt("asset.fields.hint"), () => void this.#openFieldManager()),
      editBtn,
    );
    head.appendChild(tools);
    card.appendChild(head);

    let any = false;
    for (const { key, label } of METADATA_CATEGORIES) {
      const entries = Object.entries(asset.metadata?.[key] ?? {});
      if (entries.length === 0) continue;
      any = true;
      const sec = document.createElement("div");
      sec.style.cssText = "margin-bottom:var(--omp-space-2);";
      sec.innerHTML = `
        <div style="color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);text-transform:uppercase;letter-spacing:0.04em;">${label}</div>
        <table style="border-collapse:collapse;width:100%;">
          ${
        entries.map(([k, v]) => `
            <tr><td style="padding:2px 8px 2px 0;width:30%;color:var(--omp-text-dim);vertical-align:top;">${escapeHtml(k)}</td>
            <td style="padding:2px 0;word-break:break-word;white-space:pre-line;">${escapeHtml(fmtValue(v))}</td></tr>`).join("")
      }
        </table>`;
      card.appendChild(sec);
    }
    if (!any) {
      const empty = document.createElement("div");
      empty.className = "omp-empty";
      empty.textContent = tt("asset.efacd0");
      card.appendChild(empty);
    }
    return card;
  }

  #renderVersions(asset: Asset): HTMLElement {
    const card = document.createElement("div");
    card.className = "omp-card";
    const head = document.createElement("div");
    head.style.cssText = "display:flex;justify-content:space-between;align-items:center;margin-bottom:var(--omp-space-2);";
    head.innerHTML = `<span style="font-weight:600;">${tt("asset.54741f", { p0: this.#versions.length })}</span>`;
    const newBtn = document.createElement("button");
    newBtn.textContent = tt("asset.d3bb06");
    newBtn.setAttribute("data-role", "version-new");
    newBtn.addEventListener("click", () => this.#openVersionModal(asset));
    head.appendChild(newBtn);
    card.appendChild(head);

    if (this.#versions.length === 0) {
      const empty = document.createElement("div");
      empty.className = "omp-empty";
      empty.textContent = tt("asset.0ac367");
      card.appendChild(empty);
      return card;
    }

    const byId = new Map(this.#versions.map((v) => [v.id, v]));
    const table = document.createElement("table");
    table.style.cssText = "border-collapse:collapse;width:100%;";
    table.innerHTML = `<thead><tr style="color:var(--omp-text-dim);text-align:left;">
      <th style="padding:2px 8px;">#</th><th style="padding:2px 8px;">${tt("asset.ec53a8")}</th><th style="padding:2px 8px;">${tt("asset.9bc05d")}</th>
      <th style="padding:2px 8px;">${tt("asset.14ad87")}</th><th style="padding:2px 8px;">${tt("asset.2c51ef")}</th><th style="padding:2px 8px;"></th></tr></thead>`;
    const tbody = document.createElement("tbody");
    for (const v of [...this.#versions].sort((a, b) => b.versionNumber - a.versionNumber)) {
      const tr = document.createElement("tr");
      tr.setAttribute("data-version-id", v.id);
      const selected = v.id === this.#selectedVersionId;
      tr.style.cssText = "cursor:pointer;" + (selected ? "background:var(--omp-surface-raised);" : "");
      const parent = v.parentVersionId ? byId.get(v.parentVersionId) : undefined;
      tr.innerHTML = `
        <td style="padding:2px 8px;font-weight:${selected ? 600 : 400};">v${v.versionNumber}${v.id === asset.currentVersionId ? " ★" : ""}</td>
        <td style="padding:2px 8px;">${badge(v.status === "draft" ? tt("asset.ad67a7") : v.status === "published" ? tt("asset.1806d2") : "archiviert", VERSION_BADGE[v.status] ?? "")}</td>
        <td style="padding:2px 8px;color:var(--omp-text-dim);">${parent ? `v${parent.versionNumber}` : "–"}</td>
        <td style="padding:2px 8px;">${escapeHtml(v.changeReason ?? "")}</td>
        <td style="padding:2px 8px;color:var(--omp-text-dim);">${escapeHtml(v.createdBy)}, ${fmtTime(v.createdAt)}</td>`;
      tr.addEventListener("click", () => void this.#selectVersion(v.id));
      const actions = document.createElement("td");
      actions.style.cssText = "padding:2px 8px;display:flex;gap:4px;justify-content:flex-end;";
      for (const to of this.#lifecycle.version[v.status] ?? []) {
        const act = VERSION_ACTION_LABEL[to];
        if (!act) continue;
        const btn = document.createElement("button");
        btn.textContent = act.label;
        if (to === "published") btn.className = "omp-btn-primary";
        btn.setAttribute("data-version-action", to);
        btn.addEventListener("click", (ev) => {
          ev.stopPropagation();
          void this.#versionAction(v, to);
        });
        actions.appendChild(btn);
      }
      tr.appendChild(actions);
      tbody.appendChild(tr);
    }
    table.appendChild(tbody);
    card.appendChild(table);
    const hint = document.createElement("div");
    hint.style.cssText = "color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);margin-top:4px;";
    hint.textContent = tt("asset.49fb73");
    card.appendChild(hint);
    return card;
  }

  #repStateHtml(repId: string): string {
    const h = this.#repHealth.get(repId);
    if (!h) return "";
    const known = ["present", "missing", "unreachable", "unknown"].includes(h.state) ? h.state : "unchecked";
    const cls = known === "present" ? "omp-badge-running" : known === "unchecked" || known === "unknown" ? "omp-badge-cue" : "omp-badge-error";
    return `<span title="${escapeHtml(h.detail ?? "")}">${badge(FILE_STATE_LABEL[known](), cls)}</span>`;
  }

  async #checkFiles(assetId: string) {
    const res = await apiFetch("/api/v1/files/check", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ assetId }) });
    if (res.ok) showToast(tt("files.checked"));
    await this.#refresh();
  }

  #renderRepresentations(): HTMLElement {
    const card = document.createElement("div");
    card.className = "omp-card";
    const version = this.#versions.find((v) => v.id === this.#selectedVersionId);
    const head = document.createElement("div");
    head.style.cssText = "display:flex;justify-content:space-between;align-items:center;margin-bottom:var(--omp-space-2);";
    head.innerHTML = `<span style="font-weight:600;">${tt("asset.199987", { p0: version ? tt("asset.311f64", { p0: version.versionNumber }) : "", p1: this.#reps.length })}</span>`;
    card.appendChild(head);
    if (this.#selectedId && this.#repHealth.size > 0) {
      const chk = document.createElement("button");
      chk.textContent = tt("files.check");
      chk.setAttribute("data-role", "rep-check-files");
      const aid = this.#selectedId;
      chk.addEventListener("click", () => void this.#checkFiles(aid));
      head.appendChild(chk);
    }

    if (!version) {
      const empty = document.createElement("div");
      empty.className = "omp-empty";
      empty.textContent = tt("asset.6a2235");
      card.appendChild(empty);
      return card;
    }

    const editable = version.status === "draft";
    if (editable) {
      const addBtn = document.createElement("button");
      addBtn.textContent = tt("y.addRep");
      addBtn.setAttribute("data-role", "rep-new");
      addBtn.addEventListener("click", () => this.#openRepresentationModal(version));
      head.appendChild(addBtn);
    } else {
      const note = document.createElement("div");
      note.style.cssText = "color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);margin-bottom:var(--omp-space-2);";
      note.setAttribute("data-role", "rep-immutable-note");
      note.textContent = tt("asset.a59590", { p0: version.versionNumber, p1: version.status === "published" ? tt("asset.1806d2") : "archiviert" });
      card.appendChild(note);
    }

    if (this.#reps.length === 0) {
      const empty = document.createElement("div");
      empty.className = "omp-empty";
      empty.textContent = tt("asset.7f6a70");
      card.appendChild(empty);
      return card;
    }

    const table = document.createElement("table");
    table.style.cssText = "border-collapse:collapse;width:100%;";
    table.innerHTML = `<thead><tr style="color:var(--omp-text-dim);text-align:left;">
      <th style="padding:2px 8px;">${tt("asset.c2ea84")}</th><th style="padding:2px 8px;">${tt("asset.601a93")}</th>
      <th style="padding:2px 8px;">${tt("asset.5f06f4")}</th><th style="padding:2px 8px;">${escapeHtml(tt("files.col.state"))}</th><th style="padding:2px 8px;"></th></tr></thead>`;
    const tbody = document.createElement("tbody");
    for (const r of this.#reps) {
      const tr = document.createElement("tr");
      tr.setAttribute("data-rep-id", r.id);
      tr.innerHTML = `
        <td style="padding:2px 8px;font-weight:600;">${escapeHtml(r.type)}</td>
        <td style="padding:2px 8px;word-break:break-all;"><span style="color:var(--omp-text-dim);">${escapeHtml(r.storage.provider)}:</span> ${escapeHtml(r.storage.uri)}</td>
        <td style="padding:2px 8px;">${escapeHtml(representationSummary(r))}${r.checksum ? `<div style="color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);word-break:break-all;">${escapeHtml(r.checksum)}</div>` : ""}</td>
        <td style="padding:2px 8px;" data-role="rep-file-state">${this.#repStateHtml(r.id)}</td>`;
      const td = document.createElement("td");
      td.style.cssText = "padding:2px 8px;text-align:right;";
      if (editable) {
        const del = document.createElement("button");
        del.textContent = tt("asset.513d30");
        del.setAttribute("data-role", "rep-delete");
        del.addEventListener("click", () => void this.#deleteRepresentation(r));
        td.appendChild(del);
      }
      tr.appendChild(td);
      tbody.appendChild(tr);
    }
    table.appendChild(tbody);
    card.appendChild(table);
    // TAMS-Verweis (Kapitel 105.6): kein Datei-Asset, sondern Flow + Zeitbereich — abspielen über einen TAMS-Leser
    const tp = tamsPlayArgs(this.#reps);
    if (tp) {
      const play = document.createElement("button");
      play.textContent = tt("tams.play");
      play.setAttribute("data-role", "rep-tams-play");
      play.addEventListener("click", () => void this.#openTamsPlayModal(tp));
      head.appendChild(play);
    }
    return card;
  }

  /** Online-Nodes, die `tams.play` anbieten (der Descriptor verrät es; der Katalogtyp steht nicht in der Node-Liste). */
  async #tamsReaders(): Promise<{ id: string; label: string; instanceId: string }[]> {
    try {
      const res = await apiFetch("/api/v1/nodes");
      if (!res.ok) return [];
      const nodes = (await res.json()) as { id: string; label: string; online: boolean; instance_id?: string }[];
      const found = await Promise.all(
        nodes.filter((n) => n.online).map(async (n) => {
          try {
            const d = await apiFetch(`/api/v1/nodes/${n.id}/descriptor`);
            return d.ok && hasTamsPlay(await d.json()) ? { id: n.id, label: n.label, instanceId: n.instance_id ?? "" } : null;
          } catch {
            return null;
          }
        }),
      );
      return found.filter((x): x is { id: string; label: string; instanceId: string } => x !== null);
    } catch {
      return [];
    }
  }

  /** Host-Agent-ID der Instanz ("" = Rechner des Orchestrators; auch wenn die Instanz unbekannt ist). */
  async #hostOfInstance(instanceId: string): Promise<string> {
    if (!instanceId) return "";
    try {
      const res = await apiFetch("/api/v1/instances");
      if (!res.ok) return "";
      const list = (await res.json()) as { id: string; hostId?: string }[];
      return list.find((i) => i.id === instanceId)?.hostId ?? "";
    } catch {
      return "";
    }
  }

  /** Quell- und Zielort der Übertragung bestimmen; bei Misserfolg der i18n-Schlüssel der Erklärung. */
  async #planExportTransfer(hostId: string, path: string): Promise<{ src: FileRoot; rel: string; dst: FileRoot } | "tams.noSourceRoot" | "tams.noLocalRoot"> {
    let roots: FileRoot[] = [];
    try {
      const res = await apiFetch("/api/v1/files/roots");
      if (res.ok) roots = (await res.json()) as FileRoot[];
    } catch { /* leer: Erklärung unten */ }
    const src = findRootForPath(roots, hostId, path);
    if (!src) return "tams.noSourceRoot";
    const dst = localWritableRoot(roots);
    if (!dst) return "tams.noLocalRoot";
    return { src: src.root, rel: src.rel, dst };
  }

  /** Datei kopieren (Datei-Übertragung, geprüft und atomar), danach als Asset registrieren. */
  async #transferAndRegister(plan: { src: FileRoot; rel: string; dst: FileRoot }, out: HTMLElement): Promise<boolean> {
    const res = await apiFetch("/api/v1/files/transfer", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ mode: "copy", srcRoot: plan.src.id, paths: [plan.rel], dstRoot: plan.dst.id, dstDir: "tams-export", conflict: "rename", confirm: true }),
    });
    const body = (await res.json().catch(() => null)) as { transfer?: { id: string }; plan?: { items?: { dstRel?: string }[] }; error?: string } | null;
    if (!res.ok || !body?.transfer) {
      showToast(tt("misc.failedWith", { p0: tt("tams.transfer"), p1: body?.error ?? res.status }), { variant: "error" });
      return false;
    }
    const id = body.transfer.id;
    out.textContent = tt("tams.transferring");
    for (let i = 0; i < 1800; i++) {
      await new Promise((r) => setTimeout(r, 1000));
      const list = (await (await apiFetch("/api/v1/files/transfers")).json().catch(() => [])) as { id: string; status: string; error?: string; items?: { dstRel?: string; status?: string }[] }[];
      const t = list.find((x) => x.id === id);
      if (!t) continue;
      if (t.status === "done") {
        const dstRel = t.items?.find((x) => x.dstRel)?.dstRel ?? body.plan?.items?.[0]?.dstRel;
        if (!dstRel) {
          showToast(tt("misc.failedWith", { p0: tt("tams.transfer"), p1: "dstRel" }), { variant: "error" });
          return false;
        }
        return await this.#registerExportAsset(absInRoot(plan.dst, dstRel));
      }
      if (t.status === "failed" || t.status === "cancelled" || t.status === "interrupted") {
        out.textContent = tt("tams.transferFailed", { p0: t.error ?? t.status });
        return false;
      }
    }
    out.textContent = tt("tams.exportTimeout");
    return false;
  }

  /** Export-Datei als eigenes Asset anlegen (Datei-Darstellung, veröffentlicht). Der Pfad gilt auf dem Rechner des Orchestrators:
   *  läuft der Wiedergabe-Node auf einem anderen Host, ist die Darstellung dort nicht erreichbar (die Dateiprüfung zeigt es). */
  async #registerExportAsset(path: string): Promise<boolean> {
    const src = this.#assets.find((a) => a.id === this.#selectedId);
    const json = { "Content-Type": "application/json" };
    const created = await apiFetch("/api/v1/assets", {
      method: "POST",
      headers: json,
      body: JSON.stringify({ type: "video", title: tt("tams.exportTitle", { p0: src?.title ?? "TAMS" }), description: "" }),
    });
    if (!created.ok) {
      await this.#reportError(tt("asset.6212ff"), created);
      return false;
    }
    const asset = (await created.json()) as Asset;
    const ver = await apiFetch(`/api/v1/assets/${asset.id}/versions`, { method: "POST", headers: json, body: JSON.stringify({ parentVersionId: "", changeReason: "TAMS-Export" }) });
    if (!ver.ok) {
      await this.#reportError(tt("asset.78e208"), ver);
      return false;
    }
    const version = (await ver.json()) as AssetVersion;
    const container = path.includes(".") ? path.slice(path.lastIndexOf(".") + 1).toLowerCase() : undefined;
    const rep = await apiFetch(`/api/v1/asset-versions/${version.id}/representations`, {
      method: "POST",
      headers: json,
      body: JSON.stringify({ type: "exported", storage: { provider: "filesystem", uri: path }, container }),
    });
    if (!rep.ok) {
      await this.#reportError(tt("asset.d6bd6d"), rep);
      return false;
    }
    await apiFetch(`/api/v1/asset-versions/${version.id}/publish`, { method: "POST" });
    showToast(tt("asset.f4379f", { p0: asset.title }), { variant: "info" });
    await this.#refresh();
    await this.#select(asset.id);
    return true;
  }

  async #openTamsBrowseModal() {
    const readers = await this.#tamsReaders();
    this.#openModal(tt("tams.browseTitle"), (modal, close) => {
      if (readers.length === 0) {
        const none = document.createElement("div");
        none.textContent = tt("tams.noReader");
        modal.append(none);
        return;
      }
      const reader = document.createElement("select");
      for (const r of readers) reader.add(new Option(r.label, r.id));
      const search = this.#input("search", { placeholder: tt("tams.search") });
      const list = document.createElement("select");
      list.size = 8;
      list.style.cssText = "width:100%;";
      list.setAttribute("data-role", "tams-recordings");
      const from = this.#input("from", { value: "0" });
      const to = this.#input("to");
      const title = this.#input("title", { placeholder: tt("tams.assetTitle") });
      const keywords = this.#input("keywords");
      let takes: TamsTake[] = [];
      let shown: TamsTake[] = [];
      const length = (t: TamsTake) => Number((t.endNs - t.startNs) / 1_000_000n) / 1000;
      // TAI liegt 37 s vor UTC.
      const clock = (t: TamsTake) => new Date(Number(t.startNs / 1_000_000n) - 37_000).toLocaleString();
      const draw = () => {
        const q = search.value.trim().toLowerCase();
        shown = takes.filter((t) => `${t.label} ${clock(t)}`.toLowerCase().includes(q));
        list.replaceChildren(...shown.map((t, i) => {
          const kind = t.video && t.audio ? "tams.videoAudio" : t.video ? "tams.videoOnly" : "tams.audioOnly";
          return new Option(`${clock(t)} · ${t.label || (t.video ?? t.audio)!.id.slice(0, 8)} · ${tt("tams.len", { p0: `${length(t).toFixed(1)} s` })} · ${tt(kind)}`, String(i));
        }));
        if (shown.length === 0) list.add(new Option(tt("tams.empty"), ""));
      };
      const load = async () => {
        const id = reader.value;
        const res = await apiFetch(`/api/v1/nodes/${id}/methods/tams.refreshRecordings`, { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" });
        if (!res.ok) {
          await this.#reportError(tt("tams.browseTitle"), res);
          return;
        }
        const value = await apiFetch(`/api/v1/nodes/${id}/params/tams.recordings`);
        takes = value.ok ? groupTamsRecordings(((await value.json()) as { value: TamsRecording[] }).value ?? []) : [];
        draw();
      };
      reader.addEventListener("change", () => void load());
      search.addEventListener("input", draw);
      list.addEventListener("change", () => {
        const t = shown[Number(list.value)];
        if (!t || !list.value) return;
        from.value = "0";
        to.value = length(t).toFixed(3);
        if (!title.value.trim()) title.value = t.label;
      });
      const hint = document.createElement("div");
      hint.style.cssText = "color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);margin-top:2px;";
      hint.textContent = tt("tams.offsetHint");
      modal.append(
        this.#field(tt("tams.reader"), reader),
        this.#field(tt("tams.search"), search),
        list,
        this.#field(tt("tams.from"), from),
        this.#field(tt("tams.to"), to),
        hint,
        this.#field(tt("tams.assetTitle"), title),
        this.#field(tt("tams.keywords"), keywords),
      );
      this.#actions(modal, close, tt("tams.take"), (btn) => {
        const t = list.value ? shown[Number(list.value)] : undefined;
        if (!t || !title.value.trim()) {
          showToast(tt("tams.pickRecording"), { variant: "error" });
          return;
        }
        const a = parseOffsetNs(from.value);
        const b = parseOffsetNs(to.value);
        const reps = a === null || b === null ? null : tamsExcerpt(t, a, b);
        if (!reps) {
          showToast(tt("tams.badRange"), { variant: "error" });
          return;
        }
        void this.#guard(btn, () => this.#createTamsAsset(title.value.trim(), keywords.value.trim(), t.video ? "video" : "audio", reps), close);
      });
      void load();
    }, "640px");
  }

  /** Ausschnitt als Asset: eine Version mit TAMS-Verweisen, keine Datei. */
  async #createTamsAsset(title: string, keywords: string, type: string, reps: { type: string; uri: string }[]): Promise<boolean> {
    const send = (url: string, method: string, body: unknown) => apiFetch(url, { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
    const created = await send("/api/v1/assets", "POST", { type, title, description: "" });
    if (!created.ok) {
      await this.#reportError(tt("asset.6212ff"), created);
      return false;
    }
    const asset = (await created.json()) as Asset;
    if (keywords) {
      const meta = await send(`/api/v1/assets/${asset.id}/metadata`, "PUT", { expectedRowVersion: asset.rowVersion, metadata: { descriptive: { subject: keywords } } });
      if (!meta.ok) await this.#reportError(tt("tams.keywords"), meta);
    }
    const ver = await send(`/api/v1/assets/${asset.id}/versions`, "POST", { parentVersionId: "", changeReason: "TAMS" });
    if (!ver.ok) {
      await this.#reportError(tt("asset.78e208"), ver);
      return false;
    }
    const version = (await ver.json()) as AssetVersion;
    for (const r of reps) {
      const rep = await send(`/api/v1/asset-versions/${version.id}/representations`, "POST", { type: r.type, storage: { provider: "tams", uri: r.uri } });
      if (!rep.ok) {
        await this.#reportError(tt("asset.d6bd6d"), rep);
        return false;
      }
    }
    await apiFetch(`/api/v1/asset-versions/${version.id}/publish`, { method: "POST" });
    showToast(tt("asset.f4379f", { p0: asset.title }), { variant: "info" });
    await this.#refresh();
    await this.#select(asset.id);
    return true;
  }

  async #openTamsPlayModal(tp: TamsPlay) {
    const readers = await this.#tamsReaders();
    this.#openModal(tt("tams.title"), (modal, close) => {
      const info = document.createElement("div");
      info.style.cssText = "color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);margin-bottom:var(--omp-space-2);word-break:break-all;";
      info.textContent = tt("tams.range", { p0: tp.start, p1: tp.end });
      modal.appendChild(info);
      if (readers.length === 0) {
        const empty = document.createElement("div");
        empty.className = "omp-empty";
        empty.textContent = tt("tams.noReader");
        modal.appendChild(empty);
        return;
      }
      const sel = document.createElement("select");
      for (const r of readers) {
        const o = document.createElement("option");
        o.value = r.id;
        o.textContent = r.label;
        sel.appendChild(o);
      }
      const btn = document.createElement("button");
      btn.textContent = tt("tams.play");
      btn.setAttribute("data-role", "tams-play-go");
      btn.addEventListener("click", () => {
        void this.#guard(btn, async () => {
          const res = await apiFetch(`/api/v1/nodes/${sel.value}/methods/tams.play`, {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(tp),
          });
          if (res.ok) {
            showToast(tt("tams.started"), { variant: "info" });
            return true;
          }
          showToast(tt("misc.failedWith", { p0: "tams.play", p1: (await res.text()).trim() || res.status }), { variant: "error" });
          return false;
        }, close);
      });
      modal.append(this.#field(tt("tams.reader"), sel), btn);

      // Export als Datei (Stream-Copy auf Segmentgrenzen oder exakt neu kodiert); das Ergebnis liegt auf dem Rechner des Wiedergabe-Nodes
      const hr = document.createElement("hr");
      hr.style.cssText = "margin:var(--omp-space-3) 0;border:0;border-top:1px solid var(--omp-border, #444);";
      const name = this.#input("name", { placeholder: tt("tams.exportName"), value: "clip.mp4" });
      const exact = document.createElement("input");
      exact.type = "checkbox";
      const exactLabel = document.createElement("label");
      exactLabel.style.cssText = "display:flex;gap:6px;align-items:center;margin:var(--omp-space-2) 0;";
      exactLabel.append(exact, document.createTextNode(tt("tams.exportExact")));
      const exp = document.createElement("button");
      exp.textContent = tt("tams.export");
      exp.setAttribute("data-role", "tams-export-go");
      const result = document.createElement("div");
      result.style.cssText = "margin-top:var(--omp-space-2);font-size:var(--omp-font-size-xs);word-break:break-all;";
      exp.addEventListener("click", () => {
        void this.#guard(exp, async () => {
          const node = sel.value;
          const res = await apiFetch(`/api/v1/nodes/${node}/methods/tams.export`, {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ ...tp, name: name.value.trim(), exact: exact.checked }),
          });
          if (!res.ok) {
            showToast(tt("misc.failedWith", { p0: "tams.export", p1: (await res.text()).trim() || res.status }), { variant: "error" });
            return false;
          }
          result.textContent = tt("tams.exportRunning");
          for (let i = 0; i < 600; i++) {
            await new Promise((r) => setTimeout(r, 1000));
            const st = await (await apiFetch(`/api/v1/nodes/${node}/params/tams.exportStatus`)).json().catch(() => null);
            if (st?.value === "done" || st?.value === "error") {
              const last = await (await apiFetch(`/api/v1/nodes/${node}/params/tams.lastExport`)).json().catch(() => null);
              const text = String(last?.value ?? "");
              if (st.value === "error") {
                result.textContent = tt("tams.exportFailed", { p0: text });
                return false;
              }
              let info: { path?: string; gaps?: number } = {};
              try {
                info = JSON.parse(text);
              } catch { /* Anzeige bleibt leer */ }
              result.textContent = tt("tams.exportDone", { p0: info.path ?? "", p1: info.gaps ?? 0 });
              if (info.path) {
                const path = info.path;
                const reader = readers.find((r) => r.id === node);
                const reg = document.createElement("button");
                reg.setAttribute("data-role", "tams-export-register");
                reg.style.marginLeft = "var(--omp-space-2)";
                const hostId = await this.#hostOfInstance(reader?.instanceId ?? "");
                if (hostId === "") {
                  reg.textContent = tt("tams.registerAsset");
                  reg.addEventListener("click", () => {
                    void this.#guard(reg, () => this.#registerExportAsset(path), close);
                  });
                  result.append(document.createElement("br"), reg);
                } else {
                  // Anderer Host: Datei zuerst zum Orchestrator übertragen (Datei-Übertragung), dann registrieren
                  const plan = await this.#planExportTransfer(hostId, path);
                  const hint = document.createElement("div");
                  hint.style.cssText = "margin-top:var(--omp-space-1);color:var(--omp-text-dim);";
                  if (typeof plan === "string") {
                    hint.textContent = tt(plan, { p0: hostId });
                  } else {
                    reg.textContent = tt("tams.transferAndRegister", { p0: plan.src.name, p1: plan.dst.name });
                    reg.addEventListener("click", () => {
                      void this.#guard(reg, () => this.#transferAndRegister(plan, result), close);
                    });
                    hint.textContent = tt("tams.otherHost", { p0: hostId });
                    result.append(document.createElement("br"), reg);
                  }
                  result.append(hint);
                }
              }
              return false; // Dialog offen lassen: der Pfad soll lesbar bleiben
            }
          }
          result.textContent = tt("tams.exportTimeout");
          return false;
        }, close);
      });
      modal.append(hr, this.#field(tt("tams.exportName"), name), exactLabel, exp, result);
    }, "520px");
  }

  // ---- Modals (persistent, vom Poll-Rerender unberührt) ----------------------------------------

  #openModal(title: string, build: (modal: HTMLElement, close: () => void) => void, maxWidth = "520px") {
    this.#closeModal();
    const overlay = document.createElement("div");
    overlay.className = "omp-modal-overlay";
    const modal = document.createElement("div");
    modal.className = "omp-modal";
    modal.style.maxWidth = maxWidth;
    modal.style.maxHeight = "85vh";
    modal.style.overflowY = "auto";
    const h = document.createElement("div");
    h.className = "omp-h1";
    h.textContent = title;
    modal.appendChild(h);
    const close = () => this.#closeModal();
    build(modal, close);
    overlay.appendChild(modal);
    overlay.addEventListener("click", (ev) => {
      if (ev.target === overlay) close();
    });
    overlay.addEventListener("keydown", (ev) => {
      if (ev.key === "Escape") close();
    });
    this.#modal = overlay;
    this.appendChild(overlay);
  }

  #closeModal() {
    this.#modal?.remove();
    this.#modal = null;
  }

  #field(labelText: string, input: HTMLElement, hint?: string): HTMLElement {
    const wrap = document.createElement("label");
    wrap.style.cssText = "display:flex;flex-direction:column;gap:2px;margin-top:var(--omp-space-2);";
    const l = document.createElement("span");
    l.style.cssText = "color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);";
    l.textContent = labelText;
    wrap.append(l, input);
    if (hint) {
      const h = document.createElement("span");
      h.style.cssText = "color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);";
      h.textContent = hint;
      wrap.appendChild(h);
    }
    return wrap;
  }

  #input(name: string, opts: { placeholder?: string; list?: string; value?: string } = {}): HTMLInputElement {
    const i = document.createElement("input");
    i.name = name;
    i.style.cssText = "width:100%;box-sizing:border-box;";
    if (opts.placeholder) i.placeholder = opts.placeholder;
    if (opts.list) i.setAttribute("list", opts.list);
    if (opts.value) i.value = opts.value;
    return i;
  }

  #actions(modal: HTMLElement, close: () => void, saveLabel: string, onSave: (btn: HTMLButtonElement) => void) {
    const actions = document.createElement("div");
    actions.style.cssText = "display:flex;justify-content:flex-end;gap:8px;margin-top:var(--omp-space-3);";
    const cancel = document.createElement("button");
    cancel.textContent = tt("asset.4b9727");
    cancel.addEventListener("click", close);
    const save = document.createElement("button");
    save.className = "omp-btn-primary";
    save.textContent = saveLabel;
    save.setAttribute("data-role", "modal-save");
    save.addEventListener("click", () => onSave(save));
    actions.append(cancel, save);
    modal.appendChild(actions);
  }

  // Doppelklick-Schutz: Button während des Requests sperren, bei
  // Misserfolg wieder freigeben (Modal bleibt mit Eingaben offen).
  async #guard(btn: HTMLButtonElement, fn: () => Promise<boolean>, close: () => void) {
    btn.disabled = true;
    try {
      if (await fn()) close();
    } finally {
      btn.disabled = false;
    }
  }

  #openCreateModal() {
    ensureDatalist("omp-asset-type-suggestions", ASSET_TYPE_SUGGESTIONS);
    this.#openModal(tt("asset.e2fe67"), (modal, close) => {
      const type = this.#input("type", { placeholder: tt("asset.c9d8af"), list: "omp-asset-type-suggestions" });
      const title = this.#input("title", { placeholder: tt("asset.18a802") });
      const desc = document.createElement("textarea");
      desc.name = "description";
      desc.rows = 3;
      desc.style.cssText = "width:100%;box-sizing:border-box;resize:vertical;font-family:inherit;";
      modal.append(
        this.#field(tt("asset.45befe"), title),
        this.#field(tt("asset.c8e212"), type, tt("asset.344254")),
        this.#field(tt("asset.35bedb"), desc),
      );
      this.#actions(modal, close, tt("asset.6212ff"), (btn) => {
        if (!title.value.trim() || !type.value.trim()) {
          showToast(tt("asset.00b84d"), { variant: "error" });
          return;
        }
        void this.#guard(btn, () => this.#createAsset(type.value.trim(), title.value.trim(), desc.value.trim()), close);
      });
      queueMicrotask(() => title.focus());
    });
  }

  // collection == null: anlegen; sonst: bestehende Collection bearbeiten
  // (Titel/Beschreibung — Mitgliederliste läuft über die Members-
  // Endpunkte, s. #openAddMemberModal).
  #openCollectionModal(collection: Collection | null) {
    this.#openModal(collection ? tt("asset.b49ee1") : tt("asset.9ee309"), (modal, close) => {
      const title = this.#input("title", { placeholder: tt("asset.18a802"), value: collection?.title });
      const desc = document.createElement("textarea");
      desc.name = "description";
      desc.rows = 3;
      desc.value = collection?.description ?? "";
      desc.style.cssText = "width:100%;box-sizing:border-box;resize:vertical;font-family:inherit;";
      modal.append(this.#field(tt("asset.45befe"), title), this.#field(tt("asset.35bedb"), desc));
      this.#actions(modal, close, collection ? tt("asset.b97d23") : tt("asset.6212ff"), (btn) => {
        if (!title.value.trim()) {
          showToast(tt("asset.6699b7"), { variant: "error" });
          return;
        }
        void this.#guard(
          btn,
          () =>
            collection
              ? this.#updateCollection(collection, title.value.trim(), desc.value.trim())
              : this.#createCollection(title.value.trim(), desc.value.trim()),
          close,
        );
      });
      queueMicrotask(() => title.focus());
    });
  }

  #openAddMemberModal(collection: Collection) {
    this.#openModal(tt("asset.c68bfe", { p0: collection.title }), (modal, close) => {
      const memberIds = new Set(this.#collectionMembers.map((a) => a.id));
      const select = document.createElement("select");
      select.style.cssText = "width:100%;";
      const candidates = this.#assets.filter((a) => !memberIds.has(a.id));
      if (candidates.length === 0) {
        const opt = document.createElement("option");
        opt.value = "";
        opt.textContent = tt("asset.0ce4cb");
        select.appendChild(opt);
      } else {
        for (const a of candidates) {
          const opt = document.createElement("option");
          opt.value = a.id;
          opt.textContent = `${a.title} (${a.type})`;
          select.appendChild(opt);
        }
      }
      modal.append(this.#field(tt("asset.26e905"), select));
      this.#actions(modal, close, tt("asset.5f4110"), (btn) => {
        if (!select.value) {
          showToast(tt("asset.20f3e9"), { variant: "error" });
          return;
        }
        void this.#guard(
          btn,
          async () => {
            await this.#addCollectionMember(collection.id, select.value);
            return true;
          },
          close,
        );
      });
    });
  }

  #openCreateRelationshipModal(asset: Asset) {
    ensureDatalist("omp-relationship-type-suggestions", RELATIONSHIP_TYPE_SUGGESTIONS);
    this.#openModal(tt("asset.7963f5", { p0: asset.title }), (modal, close) => {
      const direction = document.createElement("select");
      direction.style.cssText = "width:100%;";
      const outOpt = document.createElement("option");
      outOpt.value = "out";
      outOpt.textContent = `${asset.title} → …`;
      const inOpt = document.createElement("option");
      inOpt.value = "in";
      inOpt.textContent = `… → ${asset.title}`;
      direction.append(outOpt, inOpt);

      const targetSelect = document.createElement("select");
      targetSelect.style.cssText = "width:100%;";
      for (const a of this.#assets.filter((a) => a.id !== asset.id)) {
        const opt = document.createElement("option");
        opt.value = a.id;
        opt.textContent = `${a.title} (${a.type})`;
        targetSelect.appendChild(opt);
      }

      const type = this.#input("type", { placeholder: "z. B. derived_from", list: "omp-relationship-type-suggestions" });

      modal.append(
        this.#field(tt("asset.398542"), direction),
        this.#field(tt("asset.323d87"), targetSelect),
        this.#field(tt("asset.aa0d98"), type, tt("asset.344254")),
      );
      this.#actions(modal, close, tt("asset.6212ff"), (btn) => {
        if (!targetSelect.value || !type.value.trim()) {
          showToast(tt("asset.205050"), { variant: "error" });
          return;
        }
        const fromId = direction.value === "out" ? asset.id : targetSelect.value;
        const toId = direction.value === "out" ? targetSelect.value : asset.id;
        void this.#guard(btn, () => this.#createRelationship(fromId, toId, type.value.trim()), close);
      });
    });
  }

  #openVersionModal(asset: Asset) {
    this.#openModal(tt("asset.7114fa"), (modal, close) => {
      const parent = document.createElement("select");
      parent.name = "parent";
      parent.style.cssText = "width:100%;";
      const none = document.createElement("option");
      none.value = "";
      none.textContent = tt("asset.d4746f");
      parent.appendChild(none);
      const sorted = [...this.#versions].sort((a, b) => b.versionNumber - a.versionNumber);
      for (const v of sorted) {
        const opt = document.createElement("option");
        opt.value = v.id;
        opt.textContent = `v${v.versionNumber}${v.id === asset.currentVersionId ? " (aktuell)" : ""}`;
        parent.appendChild(opt);
      }
      parent.value = asset.currentVersionId ?? sorted[0]?.id ?? "";
      const reason = this.#input("changeReason", { placeholder: tt("asset.b9f0e4") });
      modal.append(
        this.#field(tt("asset.060e7f"), parent),
        this.#field(tt("asset.14ad87"), reason, tt("asset.c7688e")),
      );
      this.#actions(modal, close, tt("asset.6212ff"), (btn) => {
        void this.#guard(btn, () => this.#createVersion(asset.id, parent.value, reason.value.trim()), close);
      });
      queueMicrotask(() => reason.focus());
    });
  }

  #openRepresentationModal(version: AssetVersion) {
    ensureDatalist("omp-rep-type-suggestions", REPRESENTATION_TYPE_SUGGESTIONS);
    ensureDatalist("omp-storage-provider-suggestions", STORAGE_PROVIDER_SUGGESTIONS);
    this.#openModal(tt("asset.ea7ae7", { p0: version.versionNumber }), (modal, close) => {
      const type = this.#input("type", { placeholder: tt("asset.6008d4"), list: "omp-rep-type-suggestions" });
      const provider = this.#input("provider", { list: "omp-storage-provider-suggestions", value: "filesystem" });
      const uri = this.#input("uri", { placeholder: tt("asset.6fc755") });
      modal.append(this.#field(tt("asset.c8e212"), type), this.#field(tt("asset.1b3b2a"), provider), this.#field(tt("asset.6a54d0"), uri));

      const tech = document.createElement("details");
      tech.style.cssText = "margin-top:var(--omp-space-3);";
      const summary = document.createElement("summary");
      summary.style.cssText = "cursor:pointer;color:var(--omp-text-dim);";
      summary.textContent = tt("asset.ceab9e");
      tech.appendChild(summary);
      const grid = document.createElement("div");
      grid.style.cssText = "display:grid;grid-template-columns:1fr 1fr 1fr;gap:0 8px;";
      const text: Record<string, HTMLInputElement> = {};
      for (const [k, label, ph] of [["format", tt("asset.520d0d"), "mxf"], ["codec", tt("asset.8ca990"), "prores"], ["container", tt("asset.0e7278"), "mov"]]) {
        text[k] = this.#input(k, { placeholder: ph });
        grid.appendChild(this.#field(label, text[k]));
      }
      const numeric: [keyof Representation, string, boolean, string][] = [
        ["width", tt("asset.f04780"), true, "1920"],
        ["height", tt("asset.4572e8"), true, "1080"],
        ["frameRate", tt("asset.f5a3b3"), false, "25"],
        ["sampleRate", tt("asset.ea2e71"), true, "48000"],
        ["channels", tt("asset.45cef4"), true, "2"],
        ["bitrate", tt("asset.39f415"), true, "8000000"],
        ["sizeBytes", tt("asset.3d5734"), true, ""],
      ];
      const num: Record<string, HTMLInputElement> = {};
      for (const [k, label, , ph] of numeric) {
        num[k] = this.#input(k, { placeholder: ph });
        num[k].inputMode = "decimal";
        setRule(num[k], k === "frameRate" ? "rate" : "int:0");
        grid.appendChild(this.#field(label, num[k]));
      }
      const checksum = this.#input("checksum", { placeholder: "sha256:…" });
      tech.append(grid, this.#field(tt("asset.efd646"), checksum));
      modal.appendChild(tech);

      this.#actions(modal, close, tt("asset.6212ff"), (btn) => {
        if (!type.value.trim() || !provider.value.trim() || !uri.value.trim()) {
          showToast(tt("asset.4d3ebb"), { variant: "error" });
          return;
        }
        const rep: Record<string, unknown> = {
          type: type.value.trim(),
          storage: { provider: provider.value.trim(), uri: uri.value.trim() },
          checksum: checksum.value.trim() || undefined,
        };
        for (const k of Object.keys(text)) rep[k] = text[k].value.trim() || undefined;
        for (const [k, label, integer] of numeric) {
          const parsed = parseOptionalNumber(num[k].value, { integer });
          if (!parsed.ok) {
            tech.open = true;
            num[k].focus();
            showToast(tt("asset.1159be", { p0: label, p1: integer ? "ganze " : "" }), { variant: "error" });
            return;
          }
          rep[k] = parsed.value;
        }
        void this.#guard(btn, () => this.#createRepresentation(version.id, rep as Partial<Representation>), close);
      });
      queueMicrotask(() => type.focus());
    }, "640px");
  }

  // Schlüssel/Wert-Editor je Kategorie statt eines rohen JSON-Felds —
  // Zielgruppe laut Aufgabenstellung auch Nicht-Techniker. Werte, die
  // im Original kein String waren, bleiben als JSON bearbeitbar (s.
  // asset-view-logic.ts MetadataRow.json).
  async #openMetadataModal(asset: Asset) {
    const rows: MetadataRows = metadataToRows(asset.metadata);
    // Registrierte Felder (Kapitel 78.1): Vorschläge für den Schlüssel und Datentyp-Umwandlung beim Speichern.
    const defs = await this.#loadFields(asset.type);
    const defOf = (cat: string, k: string) => defs.find((d) => d.category === cat && d.key === k);
    this.#openModal(tt("asset.b1d04a", { p0: asset.title }), (modal, close) => {
      const body = document.createElement("div");
      modal.appendChild(body);

      const renderCategory = (cat: keyof AssetMetadata, label: string, sec: HTMLElement) => {
        sec.replaceChildren();
        const head = document.createElement("div");
        head.style.cssText = "display:flex;justify-content:space-between;align-items:center;margin-top:var(--omp-space-3);";
        head.innerHTML = `<span style="font-weight:600;">${label}</span>`;
        const add = document.createElement("button");
        add.textContent = tt("y.addField");
        add.setAttribute("data-add-field", cat);
        add.addEventListener("click", () => {
          rows[cat].push({ key: "", value: "", json: false });
          renderCategory(cat, label, sec);
          (sec.querySelectorAll("input[data-meta-key]")[rows[cat].length - 1] as HTMLInputElement | undefined)?.focus();
        });
        head.appendChild(add);
        sec.appendChild(head);
        rows[cat].forEach((row, idx) => {
          const line = document.createElement("div");
          line.style.cssText = "display:grid;grid-template-columns:1fr 2fr auto;gap:4px;margin-top:4px;";
          const k = document.createElement("input");
          k.placeholder = tt("asset.6d686f");
          k.value = row.key;
          k.setAttribute("data-meta-key", cat);
          k.setAttribute("list", `omp-meta-keys-${cat}`);
          const reg = defOf(cat, row.key);
          if (reg) k.title = `${reg.label} (${reg.dataType}${reg.required ? ", " + tt("asset.fields.required") : ""})`;
          k.addEventListener("change", () => {
            // Tabellenfelder haben statt der Wertzeile eine eigene Eingabe.
            if (defOf(cat, k.value)?.dataType === "table" || line.querySelector('[data-role="meta-table"]')) renderCategory(cat, label, sec);
          });
          k.addEventListener("input", () => {
            row.key = k.value;
            const r = defOf(cat, k.value);
            k.title = r ? `${r.label} (${r.dataType}${r.required ? ", " + tt("asset.fields.required") : ""})` : "";
          });
          const v = document.createElement("input");
          v.placeholder = row.json ? tt("asset.48bce5") : tt("asset.5a597b");
          v.value = row.value;
          v.setAttribute("data-meta-value", cat);
          if (row.json) setRule(v, "json");
          if (row.json) {
            v.style.fontFamily = "ui-monospace,monospace";
            v.title = tt("asset.fc9b0f");
          }
          v.addEventListener("input", () => (row.value = v.value));
          const rm = document.createElement("button");
          rm.textContent = "✕";
          rm.title = tt("asset.53f0ae");
          rm.addEventListener("click", () => {
            rows[cat].splice(idx, 1);
            renderCategory(cat, label, sec);
          });
          let value: HTMLElement = v;
          if (reg?.dataType === "table") {
            row.json = true;
            value = tableEditor(reg.enumValues ?? [], row.value, { add: tt("asset.tableAddRow"), remove: tt("asset.tableRemoveRow") }, (text) => (row.value = text));
            value.setAttribute("data-meta-value", cat);
          }
          line.append(k, value, rm);
          sec.appendChild(line);
        });
      };
      for (const { key, label } of METADATA_CATEGORIES) {
        const dl = document.createElement("datalist");
        dl.id = `omp-meta-keys-${key}`;
        for (const d of defs.filter((x) => x.category === key)) {
          const o = document.createElement("option");
          o.value = d.key;
          o.label = d.label;
          dl.appendChild(o);
        }
        body.appendChild(dl);
        const sec = document.createElement("div");
        body.appendChild(sec);
        renderCategory(key, label, sec);
      }

      this.#actions(modal, close, tt("asset.b97d23"), (btn) => {
        const result = rowsToMetadata(rows);
        if (!result.ok) {
          showToast(result.error, { variant: "error" });
          return;
        }
        // Mit der zum Öffnen-Zeitpunkt gelesenen rowVersion speichern —
        // hat jemand anderes inzwischen geändert, lehnt das Backend (CAS)
        // mit 409 ab, statt fremde Änderungen still zu überschreiben.
        void this.#guard(btn, () => this.#saveMetadata(asset, coerceMetadata(result.metadata, defs)), close);
      });
    }, "680px");
  }
}

customElements.define("omp-asset-view", AssetView);
