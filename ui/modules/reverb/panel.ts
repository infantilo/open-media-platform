// Bedienfeld von `omp-audio-reverb` (docs/entwuerfe/ENTWURF-RAUMHALL.md §10): Raum wählen oder rechnen, Klang, eigene
// Impulsantworten, Presets. Regler wirken beim Loslassen, der gerechnete Raum erst mit „Anwenden“. Feste Zeilenhöhen, damit
// nichts springt. Läuft auch über http (kein `crypto.randomUUID`, keine JS-Dialoge).
import { confirmDialog } from "../../kit/omp-confirm.ts";
import { showToast } from "../../kit/omp-toast.ts";
import { visibleInterval } from "../../kit/visible-interval.ts";
import { byCategory, fileId, rt60Bands, rt60Regions } from "./logic.ts";

const D: Record<string, Record<string, string>> = {
  de: {
    ready: "Bereit", noInput: "Kein Signal am Eingang", loading: "Raum wird berechnet", error: "Fehler", unreachable: "Node nicht erreichbar",
    latency: "Bereitstellung", load: "Last", levelIn: "Eingang", levelOut: "Ausgang", bypass: "Bypass", rooms: "Räume", factory: "Werksräume", own: "Eigene Impulsantworten",
    noOwn: "Noch keine eigenen Dateien.", custom: "Eigener gerechneter Raum", sound: "Klang", mode: "Betriebsart", insert: "Insert (Original + Hall)", send: "Nur Hall (paralleler Weg)",
    layoutIn: "Eingang", layoutOut: "Ausgang", wetDb: "Hallanteil", dryDb: "Direktanteil", predelayMs: "Vorverzögerung", lowCutHz: "Tiefen abschneiden", highCutHz: "Höhen abschneiden",
    width: "Breite", irLengthS: "Höchste Halllänge", dryOff: "Bei „Nur Hall“ ohne Wirkung.", calc: "Raum rechnen", length: "Länge (m)", widthM: "Breite (m)", height: "Höhe (m)",
    distance: "Abstand Quelle (m)", rtLow: "Nachhall tief (s)", rtMid: "Nachhall mittel (s)", rtHigh: "Nachhall hoch (s)", early: "Frühe Reflexionen", late: "Später Hall",
    seed: "Variante", apply: "Anwenden", upload: "Datei hochladen", category: "Kategorie", noCategory: "Ohne Kategorie", allCategories: "Alle Kategorien", edit: "Bearbeiten", editing: "Angaben ändern: {n}", cancel: "Abbrechen", saved: "Gespeichert: {n}", file: "WAV-Datei", license: "Lizenz", licensePick: "Lizenz wählen …", ownRec: "eigene Messung",
    bought: "gekauft, nur eigener Betrieb", unknown: "unbekannt", author: "Urheber", origin: "Quelle (Adresse)", needLicense: "Bitte Datei und Lizenz wählen.",
    needAuthor: "Bei CC BY bitte Urheber und Quelle angeben.", uploaded: "Hochgeladen: {n}", uploadFail: "Hochladen fehlgeschlagen: {d}", noStore: "Der Ordner {d} liegt in keinem Dateispeicher der Plattform, Dateien bitte direkt dorthin kopieren.",
    replace: "Ersetzen", replaceAsk: "Die Datei „{n}“ gibt es schon. Ersetzen?", remove: "Löschen", removeAsk: "Datei „{n}“ löschen?", presets: "Presets", presetName: "Name", save: "Speichern", recall: "Abrufen", noPreset: "Noch keine Presets.",
    failed: "Abgelehnt: {d}", fade: "Überblenden (s)", hint: "Insert: hinter einem Mischer-Bus. Paralleler Weg: Quelle zusätzlich direkt hier anschließen und „Nur Hall“ wählen. Über einen Aux-Bus kommt die Vorhaltezeit des Mischers als Vorverzögerung dazu.",
    envelope: "Abklingen", seconds: "{n} s, {p} Wege",
    booth: "Sprecherkabine", studio: "Studio", meeting: "Konferenzraum", theatre: "Theater", concerthall: "Konzertsaal", church: "Kirche", plate: "Platte", hall: "Halle",
  },
  en: {
    ready: "Ready", noInput: "No signal at the input", loading: "Computing the room", error: "Error", unreachable: "Node unreachable",
    latency: "Ready after", load: "Load", levelIn: "Input", levelOut: "Output", bypass: "Bypass", rooms: "Rooms", factory: "Built-in rooms", own: "Own impulse responses",
    noOwn: "No own files yet.", custom: "Own computed room", sound: "Sound", mode: "Mode", insert: "Insert (original + reverb)", send: "Reverb only (parallel path)",
    layoutIn: "Input", layoutOut: "Output", wetDb: "Reverb level", dryDb: "Direct level", predelayMs: "Pre-delay", lowCutHz: "Low cut", highCutHz: "High cut",
    width: "Width", irLengthS: "Longest reverb", dryOff: "No effect with “reverb only”.", calc: "Compute a room", length: "Length (m)", widthM: "Width (m)", height: "Height (m)",
    distance: "Source distance (m)", rtLow: "Reverb time low (s)", rtMid: "Reverb time mid (s)", rtHigh: "Reverb time high (s)", early: "Early reflections", late: "Late reverb",
    seed: "Variant", apply: "Apply", upload: "Upload a file", category: "Category", noCategory: "No category", allCategories: "All categories", edit: "Edit", editing: "Change details: {n}", cancel: "Cancel", saved: "Saved: {n}", file: "WAV file", license: "License", licensePick: "Choose a license …", ownRec: "own measurement",
    bought: "bought, own operation only", unknown: "unknown", author: "Author", origin: "Source (address)", needLicense: "Choose a file and a license.",
    needAuthor: "CC BY needs author and source.", uploaded: "Uploaded: {n}", uploadFail: "Upload failed: {d}", noStore: "The folder {d} is in no file store of the platform; copy files there directly.",
    replace: "Replace", replaceAsk: "The file “{n}” exists already. Replace it?", remove: "Delete", removeAsk: "Delete the file “{n}”?", presets: "Presets", presetName: "Name", save: "Save", recall: "Recall", noPreset: "No presets yet.",
    failed: "Rejected: {d}", fade: "Cross-fade (s)", hint: "Insert: behind a mixer bus. Parallel path: connect the source here as well and choose “reverb only”. Through an aux bus the mixer's holding time is added as pre-delay.",
    envelope: "Decay", seconds: "{n} s, {p} paths",
    booth: "Voice booth", studio: "Studio", meeting: "Meeting room", theatre: "Theatre", concerthall: "Concert hall", church: "Church", plate: "Plate", hall: "Hall",
  },
};
const lang = document.documentElement.lang === "en" ? "en" : "de";
const T = (k: string, p?: Record<string, string>): string => {
  let s = D[lang][k] ?? D.de[k] ?? k;
  for (const x in p ?? {}) s = s.split("{" + x + "}").join(p![x]);
  return s;
};

// deno-lint-ignore no-explicit-any
function h(tag: string, attrs?: Record<string, any> | null, ...kids: any[]): HTMLElement {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs ?? {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k === "class") el.className = v;
    else if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
    else if (k === "value") (el as HTMLInputElement).value = v;
    else el.setAttribute(k, v === true ? "" : String(v));
  }
  for (const kid of kids.flat()) {
    if (kid === null || kid === undefined || kid === false) continue;
    el.append(kid instanceof Node ? kid : document.createTextNode(String(kid)));
  }
  return el;
}

const STYLE = `
  :host { display: block; position: relative; font-family: system-ui, sans-serif; color: var(--t, #e6e6e6); font-size: 12px;
    --bg: #1b1b1d; --bg2: #232326; --bg3: #2c2c30; --bd: #3a3a40; --mut: #8a8a92; --acc: #4a90d9; --ok: #3fae4b; --err: #e05050; --warn: #d9a02b; }
  * { box-sizing: border-box; }
  button, input, select { font: inherit; color: inherit; border-radius: 0; }
  button { cursor: pointer; background: var(--bg3); border: 1px solid var(--bd); padding: 5px 10px; }
  button:hover:not(:disabled) { border-color: var(--acc); }
  button.on { background: var(--warn); border-color: var(--warn); color: #111; }
  button.sel { background: var(--acc); border-color: var(--acc); color: #fff; }
  input, select { background: var(--bg); border: 1px solid var(--bd); padding: 3px 5px; }
  input[type=range] { padding: 0; width: 100%; }
  input:not(.num), select { min-width: 0; max-width: 100%; }
  input[type=file] { width: 100%; }
  input.num { width: 70px; }
  .head { display: flex; flex-wrap: wrap; gap: 14px; align-items: center; margin-bottom: 6px; }
  .chip { min-width: 190px; text-align: center; padding: 4px 8px; background: var(--bg2); }
  .chip.ready { background: var(--ok); color: #fff; } .chip.error { background: var(--err); color: #fff; } .chip.loading { background: var(--warn); color: #111; }
  .val { display: inline-block; min-width: 74px; font-variant-numeric: tabular-nums; }
  .msg { height: 20px; line-height: 20px; margin-bottom: 6px; padding: 0 8px; background: var(--bg2); color: var(--warn); overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .cols { display: grid; grid-template-columns: repeat(auto-fit, minmax(270px, 1fr)); gap: 8px; align-items: start; }
  .box { border: 1px solid var(--bd); background: var(--bg2); padding: 6px 8px; }
  .box h4 { margin: 0 0 6px; font-size: 10px; text-transform: uppercase; letter-spacing: .05em; color: var(--mut); font-weight: 600; }
  .row { display: grid; grid-template-columns: 130px 1fr 74px; gap: 8px; align-items: center; min-height: 26px; }
  .row.two { grid-template-columns: 130px 1fr; }
  .list { display: flex; flex-wrap: wrap; gap: 4px; margin-bottom: 8px; }
  .mut { color: var(--mut); }
  .note { min-height: 16px; color: var(--mut); font-size: 11px; margin: 4px 0; }
  canvas { width: 100%; height: 60px; background: var(--bg); border: 1px solid var(--bd); display: block; }
  .cat { margin: 6px 0 2px; color: var(--mut); font-size: 11px; border-bottom: 1px solid var(--bd); }
  #catFilter { width: 100%; margin: 2px 0; }
  .btns { display: flex; gap: 6px; margin-top: 4px; }
  .item { display: flex; gap: 6px; align-items: center; justify-content: space-between; min-height: 28px; }
`;

interface Settings {
  mode: string; wetDb: number; dryDb: number; predelayMs: number; lowCutHz: number; highCutHz: number; width: number;
  source: string; ir: string; "room.config": string; "layout.in": string; "layout.out": string; irLengthS: number; bypass: boolean;
}
interface Room { lengthM: number; widthM: number; heightM: number; rt60S: number[]; distanceM: number; early: number; late: number; seed: number }
interface IrEntry { id: string; source: "room" | "file"; room?: Room; name?: string; license?: string; author?: string; origin?: string; category?: string }
interface View {
  state: string; latencyMs: number; loadPercent: number; inputLevelDb: number; outputLevelDb: number; lastError: string;
  irInfo: string; presets: string; irDir: string; settings: Settings;
}

/** [Parameter, Min, Max, Schritt, Einheit] */
const SLIDERS: [keyof Settings, number, number, number, string][] = [
  ["wetDb", -90, 12, 1, "dB"], ["dryDb", -90, 6, 1, "dB"], ["predelayMs", 0, 250, 1, "ms"],
  ["lowCutHz", 20, 1000, 5, "Hz"], ["highCutHz", 1000, 20000, 100, "Hz"], ["width", 0, 150, 1, "%"], ["irLengthS", 0.1, 10, 0.1, "s"],
];

class OmpAudioReverbPanel extends HTMLElement {
  #base = "";
  #root!: ShadowRoot;
  #timers: number[] = [];
  #view?: View;
  #irs: IrEntry[] = [];
  #irKey = "";
  #presetKey = "?";
  #dragging = "";
  /** Gewählter Kategorienfilter (null = alle) und Datei, deren Angaben gerade geändert werden. */
  #filter: string | null = null;
  #editing: IrEntry | null = null;

  connectedCallback() {
    this.#base = `/api/v1/nodes/${this.getAttribute("node-id")}`;
    this.#root = this.shadowRoot ?? this.attachShadow({ mode: "open" });
    this.#build();
    void this.#loadList();
    void this.#poll();
    this.#timers.push(visibleInterval(() => void this.#poll(), 1000) as unknown as number);
    this.#timers.push(visibleInterval(() => void this.#loadList(), 5000) as unknown as number);
  }

  disconnectedCallback() {
    for (const t of this.#timers) clearInterval(t);
    this.#timers = [];
  }

  async #param(name: string): Promise<string | undefined> {
    const r = await fetch(`${this.#base}/params/${name}`);
    return r.ok ? (await r.json()).value : undefined;
  }

  async #send(method: "PATCH" | "POST", path: string, body: unknown): Promise<boolean> {
    try {
      const r = await fetch(`${this.#base}/${path}`, { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
      if (!r.ok) {
        const e = await r.json().catch(() => ({}));
        showToast(T("failed", { d: e.error ?? e.message ?? String(r.status) }));
      }
      return r.ok;
    } catch (e) {
      showToast(T("failed", { d: String(e) }));
      return false;
    } finally {
      void this.#poll();
    }
  }

  #patch = (name: string, value: unknown) => this.#send("PATCH", `params/${name}`, { value });
  #call = (name: string, args: unknown) => this.#send("POST", `methods/${name}`, args);
  #el = <E extends HTMLElement>(id: string) => this.#root.getElementById(id) as E;
  #fadeMs = () => Math.max(0, Number(this.#el<HTMLInputElement>("fade").value) || 0) * 1000;

  #build() {
    const option = (v: string, label: string) => h("option", { value: v }, label);
    const layouts = () => ["mono", "stereo", "5.1"].map((v) => option(v, v === "mono" ? "Mono" : v === "stereo" ? "Stereo" : "5.1"));
    const select = (param: string, ...options: HTMLElement[]) =>
      h("select", { id: param, onchange: (e: Event) => void this.#patch(param, (e.target as HTMLSelectElement).value) }, ...options);
    const slider = ([name, min, max, step, unit]: (typeof SLIDERS)[number]) =>
      h("div", { class: "row" }, h("span", {}, T(name)),
        h("input", {
          id: name, type: "range", min, max, step,
          oninput: (e: Event) => { this.#dragging = name; this.#el(`${name}-v`).textContent = `${(e.target as HTMLInputElement).value} ${unit}`; },
          onchange: (e: Event) => { this.#dragging = ""; void this.#patch(name, Number((e.target as HTMLInputElement).value)); },
        }),
        h("span", { class: "val", id: `${name}-v` }, ""));
    const num = (id: string, label: string, min: number, max: number, step: number) =>
      h("div", { class: "row two" }, h("span", {}, T(label)), h("input", { id, class: "num", type: "number", min, max, step }));

    this.#root.replaceChildren(
      h("style", {}, STYLE),
      h("div", { class: "head" },
        h("span", { class: "chip", id: "chip" }, "…"),
        h("span", {}, `${T("latency")} `, h("span", { class: "val", id: "latency" }, "–")),
        h("span", {}, `${T("load")} `, h("span", { class: "val", id: "load" }, "–")),
        h("span", {}, `${T("levelIn")} `, h("span", { class: "val", id: "levelIn" }, "–")),
        h("span", {}, `${T("levelOut")} `, h("span", { class: "val", id: "levelOut" }, "–")),
        h("button", { id: "bypass", onclick: () => void this.#call("setBypass", { on: !this.#view?.settings.bypass }) }, T("bypass"))),
      h("div", { class: "msg", id: "msg" }, ""),
      h("div", { class: "cols" },
        h("div", { class: "box" },
          h("h4", {}, T("rooms")),
          h("div", { class: "mut" }, T("factory")), h("div", { class: "list", id: "factory" }),
          h("div", { class: "mut" }, T("own")),
          h("select", { id: "catFilter", onchange: (e: Event) => { const v = (e.target as HTMLSelectElement).value; this.#filter = v === "*" ? null : v.slice(1); this.#renderOwn(); } }),
          h("div", { id: "own" }),
          h("div", { class: "row two" }, h("span", {}, T("fade")), h("input", { id: "fade", class: "num", type: "number", min: 0, max: 10, step: 0.5, value: "0" })),
          h("div", { class: "mut" }, T("envelope")), h("canvas", { id: "env", width: 320, height: 60 }),
          h("div", { class: "note", id: "info" }, "")),
        h("div", { class: "box" },
          h("h4", {}, T("sound")),
          h("div", { class: "row two" }, h("span", {}, T("mode")), select("mode", option("insert", T("insert")), option("send", T("send")))),
          h("div", { class: "row two" }, h("span", {}, T("layoutIn")), select("layout.in", ...layouts())),
          h("div", { class: "row two" }, h("span", {}, T("layoutOut")), select("layout.out", ...layouts())),
          ...SLIDERS.map(slider),
          h("div", { class: "note", id: "dryNote" }, ""),
          h("div", { class: "note" }, T("hint"))),
        h("div", { class: "box" },
          h("h4", {}, T("calc")),
          num("lengthM", "length", 2, 100, 0.1), num("widthM", "widthM", 2, 100, 0.1), num("heightM", "height", 2, 100, 0.1),
          num("distanceM", "distance", 0.3, 50, 0.1), num("rtLow", "rtLow", 0.05, 10, 0.05), num("rtMid", "rtMid", 0.05, 10, 0.05),
          num("rtHigh", "rtHigh", 0.05, 10, 0.05), num("early", "early", 0, 2, 0.1), num("late", "late", 0, 2, 0.1), num("seed", "seed", 0, 999999, 1),
          h("button", { onclick: () => void this.#applyRoom() }, T("apply"))),
        h("div", { class: "box" },
          h("h4", {}, T("presets")),
          h("div", { id: "presets" }),
          h("div", { class: "item" },
            h("input", { id: "presetName", placeholder: T("presetName"), maxlength: 64 }),
            h("button", { onclick: () => void this.#savePreset() }, T("save"))),
          ),
        h("div", { class: "box" },
          h("h4", { id: "upTitle" }, T("upload")),
          h("div", { class: "row two", id: "upFileRow" }, h("span", {}, T("file")), h("input", { id: "upFile", type: "file", accept: ".wav,audio/wav" })),
          h("div", { class: "row two" }, h("span", {}, T("category")), h("input", { id: "upCategory", maxlength: 60, list: "categories" })),
          h("datalist", { id: "categories" }),
          h("div", { class: "row two" }, h("span", {}, T("license")),
            h("select", { id: "upLicense" }, option("", T("licensePick")), option("own", T("ownRec")), option("CC0-1.0", "CC0 1.0"), option("CC-BY-4.0", "CC BY 4.0"), option("bought", T("bought")), option("unknown", T("unknown")))),
          h("div", { class: "row two" }, h("span", {}, T("author")), h("input", { id: "upAuthor", maxlength: 200 })),
          h("div", { class: "row two" }, h("span", {}, T("origin")), h("input", { id: "upOrigin", maxlength: 500 })),
          h("div", { class: "btns" },
            h("button", { id: "upButton", onclick: () => void (this.#editing ? this.#saveDetails() : this.#upload()) }, T("upload")),
            h("button", { id: "upCancel", onclick: () => this.#edit(null) }, T("cancel"))))),
    );
    this.#edit(null);
  }

  async #poll() {
    let view: View;
    try {
      const raw = await this.#param("view");
      if (raw === undefined) throw new Error();
      view = JSON.parse(raw);
    } catch {
      this.#el("chip").textContent = T("unreachable");
      this.#el("chip").className = "chip error";
      return;
    }
    const first = !this.#view;
    this.#view = view;
    const s = view.settings;
    const chip = this.#el("chip");
    chip.textContent = T(view.state);
    chip.className = `chip ${view.state}`;
    const level = (db: number) => (db <= -119 ? "–" : `${db.toFixed(0)} dB`);
    this.#el("latency").textContent = `${view.latencyMs.toFixed(0)} ms`;
    this.#el("load").textContent = `${view.loadPercent.toFixed(0)} %`;
    this.#el("levelIn").textContent = level(view.inputLevelDb);
    this.#el("levelOut").textContent = level(view.outputLevelDb);
    this.#el("bypass").classList.toggle("on", s.bypass);
    this.#el("msg").textContent = view.lastError;
    this.#el("msg").title = view.lastError;
    const active = this.#root.activeElement?.id;
    for (const id of ["mode", "layout.in", "layout.out"] as const) {
      if (active !== id) this.#el<HTMLSelectElement>(id).value = s[id];
    }
    for (const [name, , , , unit] of SLIDERS) {
      if (this.#dragging === name) continue;
      this.#el<HTMLInputElement>(name).value = String(s[name]);
      this.#el(`${name}-v`).textContent = `${Math.round(Number(s[name]) * 10) / 10} ${unit}`;
    }
    this.#el<HTMLInputElement>("dryDb").disabled = s.mode === "send";
    this.#el("dryNote").textContent = s.mode === "send" ? T("dryOff") : "";
    this.#envelope(view.irInfo);
    this.#presets(view.presets);
    this.#marks();
    if (first) this.#fillRoom();
  }

  async #loadList() {
    const raw = await this.#param("irList").catch(() => undefined);
    if (!raw || raw === this.#irKey) return;
    this.#irKey = raw;
    this.#irs = JSON.parse(raw);
    const pick = (ir: IrEntry, label: string) =>
      h("button", { "data-ir": ir.id, title: [ir.license, ir.author].filter(Boolean).join(" · "), onclick: () => void this.#pick(ir) }, label);
    this.#el("factory").replaceChildren(...this.#irs.filter((i) => i.source === "room").map((i) => pick(i, T(i.id))));
    this.#renderOwn();
    this.#fillRoom();
  }

  #renderOwn() {
    const files = this.#irs.filter((i) => i.source === "file");
    const groups = byCategory(files);
    const names = groups.map(([c]) => c);
    if (this.#filter !== null && !names.includes(this.#filter)) this.#filter = null;
    const label = (c: string) => c || T("noCategory");
    const select = this.#el<HTMLSelectElement>("catFilter");
    select.replaceChildren(h("option", { value: "*" }, T("allCategories")), ...names.map((c) => h("option", { value: `=${c}` }, label(c))));
    select.value = this.#filter === null ? "*" : `=${this.#filter}`;
    select.hidden = names.length < 2;
    this.#el("categories").replaceChildren(...names.filter(Boolean).map((c) => h("option", { value: c })));
    const row = (i: IrEntry) =>
      h("div", { class: "item" },
        h("button", { "data-ir": i.id, title: [i.license, i.author].filter(Boolean).join(" · "), onclick: () => void this.#pick(i) }, `${i.name || i.id}${i.license ? "" : " (" + T("unknown") + ")"}`),
        h("span", {}, h("button", { onclick: () => this.#edit(i) }, T("edit")), " ", h("button", { onclick: () => void this.#remove(i.id) }, T("remove"))));
    this.#el("own").replaceChildren(...(files.length
      ? groups.filter(([c]) => this.#filter === null || c === this.#filter).flatMap(([c, list]) => [
        ...(names.length > 1 || c ? [h("div", { class: "cat" }, label(c))] : []),
        ...list.map(row),
      ])
      : [h("div", { class: "note" }, T("noOwn"))]));
    this.#marks();
  }

  /** Formular für eine neue Datei (null) oder für die Angaben einer vorhandenen. */
  #edit(ir: IrEntry | null) {
    this.#editing = ir;
    const set = (id: string, v: string) => this.#el<HTMLInputElement>(id).value = v;
    set("upCategory", ir?.category ?? "");
    set("upLicense", ir?.license ?? "");
    set("upAuthor", ir?.author ?? "");
    set("upOrigin", ir?.origin ?? "");
    set("upFile", "");
    this.#el("upTitle").textContent = ir ? T("editing", { n: ir.name || ir.id }) : T("upload");
    this.#el("upFileRow").hidden = !!ir;
    this.#el("upButton").textContent = ir ? T("save") : T("upload");
    this.#el("upCancel").hidden = !ir;
  }

  /** Angaben aus dem Formular; null (mit Hinweis), wenn die Lizenz fehlt oder unvollständig ist. */
  #details(): { category: string; license: string; author: string; source: string } | null {
    const v = (id: string) => this.#el<HTMLInputElement>(id).value.trim();
    const d = { category: v("upCategory"), license: v("upLicense"), author: v("upAuthor"), source: v("upOrigin") };
    if (!d.license) return showToast(T("needLicense")), null;
    if (d.license.startsWith("CC-BY") && (!d.author || !d.source)) return showToast(T("needAuthor")), null;
    return d;
  }

  async #saveDetails() {
    const ir = this.#editing!;
    const d = this.#details();
    if (!d) return;
    const store = await this.#store();
    if (!store) return showToast(T("noStore", { d: this.#view?.irDir ?? "" }));
    const meta = { id: ir.id, name: ir.name || ir.id, ...d };
    const path = store.prefix ? `${store.prefix}/${ir.id}.json` : `${ir.id}.json`;
    const r = await fetch(`/api/v1/files/upload?${new URLSearchParams({ root: store.id, path, overwrite: "1" })}`, { method: "POST", body: JSON.stringify(meta, null, 2) });
    if (!r.ok) return showToast(T("uploadFail", { d: (await r.json().catch(() => ({}))).error ?? String(r.status) }));
    showToast(T("saved", { n: meta.name }));
    this.#edit(null);
    await this.#loadList();
  }

  #marks() {
    const ir = this.#view?.settings.ir;
    this.#root.querySelectorAll<HTMLElement>("[data-ir]").forEach((b) => b.classList.toggle("sel", b.dataset.ir === ir));
  }

  async #pick(ir: IrEntry) {
    if (await this.#call("loadIr", { id: ir.id, fadeMs: this.#fadeMs() })) this.#fillRoom(ir.room);
  }

  /** Eingabefelder des Raumrechners mit dem gewählten Raum vorbelegen. */
  #fillRoom(room?: Room) {
    const s = this.#view?.settings;
    if (!s) return;
    if (!room) {
      room = s.ir === "custom" ? JSON.parse(s["room.config"]) as Room : this.#irs.find((i) => i.id === s.ir)?.room;
    }
    if (!room) return;
    const [low, mid, high] = rt60Regions(room.rt60S);
    const values: Record<string, number> = { ...room as unknown as Record<string, number>, rtLow: low, rtMid: mid, rtHigh: high };
    for (const id of ["lengthM", "widthM", "heightM", "distanceM", "rtLow", "rtMid", "rtHigh", "early", "late", "seed"]) {
      this.#el<HTMLInputElement>(id).value = String(Math.round(values[id] * 100) / 100);
    }
  }

  async #applyRoom() {
    const v = (id: string) => Number(this.#el<HTMLInputElement>(id).value);
    const room: Room = {
      lengthM: v("lengthM"), widthM: v("widthM"), heightM: v("heightM"), distanceM: v("distanceM"), early: v("early"), late: v("late"),
      seed: Math.round(v("seed")), rt60S: rt60Bands(v("rtLow"), v("rtMid"), v("rtHigh")),
    };
    await this.#call("applyRoom", { room: JSON.stringify(room), fadeMs: this.#fadeMs() });
  }

  #envelope(info: string) {
    const { envelope, seconds, paths } = JSON.parse(info) as { envelope: number[]; seconds: number; paths: number };
    this.#el("info").textContent = paths ? T("seconds", { n: seconds.toFixed(1), p: String(paths) }) : "";
    const canvas = this.#el<HTMLCanvasElement>("env");
    const ctx = canvas.getContext("2d")!;
    ctx.clearRect(0, 0, canvas.width, canvas.height);
    ctx.fillStyle = "#4a90d9";
    const top = Math.max(-200, ...envelope);
    const w = canvas.width / 80;
    envelope.forEach((db, i) => {
      const height = Math.max(0, 1 - (top - db) / 60) * canvas.height;
      ctx.fillRect(i * w, canvas.height - height, w - 1, height);
    });
  }

  #presets(raw: string) {
    if (raw === this.#presetKey) return;
    this.#presetKey = raw;
    const names = JSON.parse(raw) as string[];
    this.#el("presets").replaceChildren(...(names.length
      ? names.map((name) => h("div", { class: "item" }, h("span", {}, name), h("span", {},
        h("button", { onclick: () => void this.#call("recallPreset", { name, fadeMs: this.#fadeMs(), atTai: 0 }) }, T("recall")), " ",
        h("button", { onclick: () => void this.#call("deletePreset", { name }) }, T("remove")))))
      : [h("div", { class: "note" }, T("noPreset"))]));
  }

  async #savePreset() {
    const input = this.#el<HTMLInputElement>("presetName");
    const name = input.value.trim();
    if (name && await this.#call("savePreset", { name })) input.value = "";
  }

  /** Dateispeicher, in dem der Ordner der Impulsantworten liegt. */
  async #store(): Promise<{ id: string; prefix: string } | undefined> {
    const dir = this.#view?.irDir ?? "";
    const r = await fetch("/api/v1/files/roots");
    if (!r.ok) return undefined;
    const roots = (await r.json()) as { id: string; path?: string; readOnly?: boolean; reachable?: boolean }[];
    const best = roots
      .filter((x) => !x.readOnly && x.reachable && x.path && (dir === x.path || dir.startsWith(x.path + "/")))
      .sort((a, b) => b.path!.length - a.path!.length)[0];
    return best ? { id: best.id, prefix: dir.slice(best.path!.length).replace(/^\//, "") } : undefined;
  }

  async #upload() {
    const file = this.#el<HTMLInputElement>("upFile").files?.[0];
    if (!file) return showToast(T("needLicense"));
    const details = this.#details();
    if (!details) return;
    const store = await this.#store();
    if (!store) return showToast(T("noStore", { d: this.#view?.irDir ?? "" }));
    const id = fileId(file.name);
    let overwrite = false;
    const put = async (name: string, body: Blob) => {
      const path = store.prefix ? `${store.prefix}/${name}` : name;
      const send = () => fetch(`/api/v1/files/upload?${new URLSearchParams({ root: store.id, path, ...(overwrite ? { overwrite: "1" } : {}) })}`, { method: "POST", body });
      let r = await send();
      if (r.status === 409 && await confirmDialog(T("replaceAsk", { n: name }), { confirmLabel: T("replace") })) {
        overwrite = true;
        r = await send();
      }
      if (!r.ok) throw new Error((await r.json().catch(() => ({}))).error ?? String(r.status));
    };
    try {
      await put(`${id}.wav`, file);
      const meta = { id, name: file.name.replace(/\.wav$/i, ""), ...details };
      await put(`${id}.json`, new Blob([JSON.stringify(meta, null, 2)], { type: "application/json" }));
      showToast(T("uploaded", { n: meta.name }));
      this.#edit(null);
    } catch (e) {
      showToast(T("uploadFail", { d: (e as Error).message }));
    }
    await this.#loadList();
  }

  async #remove(id: string) {
    if (!await confirmDialog(T("removeAsk", { n: id }), { confirmLabel: T("remove") })) return;
    const store = await this.#store();
    if (!store) return showToast(T("noStore", { d: this.#view?.irDir ?? "" }));
    const path = (name: string) => (store.prefix ? `${store.prefix}/${name}` : name);
    const post = (p: string) => fetch("/api/v1/files/delete", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ root: store.id, paths: [p], confirm: true }) });
    const r = await post(path(`${id}.wav`));
    if (!r.ok) showToast(T("failed", { d: (await r.json().catch(() => ({}))).error ?? String(r.status) }));
    else await post(path(`${id}.json`)).catch(() => undefined);
    await this.#loadList();
  }
}

if (!customElements.get("omp-audio-reverb-panel")) customElements.define("omp-audio-reverb-panel", OmpAudioReverbPanel);
