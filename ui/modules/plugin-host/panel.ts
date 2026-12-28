// Bedienfeld von `omp-plugin-host` (Kapitel 139): Kette zusammenstellen, umgehen, Parameter regeln, Presets. Namen und
// Anzeigetexte kommen aus fremden Plugins und werden nur als Text eingesetzt. Aufbau nur bei geänderter Kette neu, sonst
// nur Werte, damit nichts springt. Läuft auch über http.
import { confirmDialog } from "../../kit/omp-confirm.ts";
import { showToast } from "../../kit/omp-toast.ts";
import { visibleInterval } from "../../kit/visible-interval.ts";

const D: Record<string, Record<string, string>> = {
  de: {
    ready: "Bereit", noInput: "Kein Signal am Eingang", loading: "Plugins werden geladen", error: "Fehler", unreachable: "Node nicht erreichbar",
    layout: "Kanäle", reserve: "Reserve (Samples)", used: "Plugins: {p} von {r} Samples", load: "Last", misses: "verpasst", bypassAll: "Ganze Kette umgehen",
    add: "Plugin hinzufügen", find: "Plugin suchen", pick: "Plugin wählen …", rescan: "Neu suchen", noPlugins: "Keine freigegebenen Plugins gefunden.",
    blocked: "Nicht verfügbar", chain: "Kette", empty: "Die Kette ist leer, der Ton läuft unbearbeitet durch.", bypass: "Umgehen", remove: "Entfernen",
    removeAsk: "„{n}“ aus der Kette entfernen? Seine Einstellungen gehen dabei verloren.", up: "Nach vorn", down: "Nach hinten",
    search: "Parameter suchen", perChannel: "je Kanal eine Instanz", pairs: "je Kanalpaar eine Instanz", noParams: "Dieses Plugin hat keine Parameter.",
    more: "{n} weitere — Suche eingrenzen", presets: "Presets", presetName: "Name", save: "Speichern", recall: "Abrufen", del: "Löschen", noPreset: "Noch keine Presets.",
    approvals: "Freigaben (Administrator)", approve: "Freigeben", revoke: "Entziehen", approveAsk: "„{n}“ freigeben? Der Code dieser Datei wird dann auf dem Rechner des Nodes ausgeführt. Nur Plugins aus bekannter Quelle freigeben.", importPreset: "Preset-Datei laden", factory: "Werkspreset …", imported: "Preset geladen", tooBig: "Datei größer als 6 MiB", release: "Wieder zulassen", failed: "Abgelehnt: {d}", reserveHint: "Gesamtverzögerung des Nodes. Ändern unterbricht den Ton kurz.",
  },
  en: {
    ready: "Ready", noInput: "No signal at the input", loading: "Loading plugins", error: "Error", unreachable: "Node unreachable",
    layout: "Channels", reserve: "Reserve (samples)", used: "Plugins: {p} of {r} samples", load: "Load", misses: "missed", bypassAll: "Bypass whole chain",
    add: "Add plugin", find: "Search plugins", pick: "Choose a plugin …", rescan: "Scan again", noPlugins: "No approved plugins found.",
    blocked: "Not available", chain: "Chain", empty: "The chain is empty; audio passes through unprocessed.", bypass: "Bypass", remove: "Remove",
    removeAsk: "Remove “{n}” from the chain? Its settings are lost.", up: "Earlier", down: "Later",
    search: "Search parameters", perChannel: "one instance per channel", pairs: "one instance per channel pair", noParams: "This plugin has no parameters.",
    more: "{n} more — narrow the search", presets: "Presets", presetName: "Name", save: "Save", recall: "Recall", del: "Delete", noPreset: "No presets yet.",
    approvals: "Approvals (administrator)", approve: "Approve", revoke: "Revoke", approveAsk: "Approve “{n}”? The code of this file will then run on the node’s machine. Only approve plugins from a known source.", importPreset: "Load preset file", factory: "Factory preset …", imported: "Preset loaded", tooBig: "File larger than 6 MiB", release: "Allow again", failed: "Rejected: {d}", reserveHint: "Total delay of the node. Changing it interrupts audio briefly.",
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
  :host { display: block; font-family: system-ui, sans-serif; color: var(--t, #e6e6e6); font-size: 12px;
    --bg: #1b1b1d; --bg2: #232326; --bg3: #2c2c30; --bd: #3a3a40; --mut: #8a8a92; --acc: #4a90d9; --ok: #3fae4b; --err: #e05050; --warn: #d9a02b; }
  * { box-sizing: border-box; }
  button, input, select { font: inherit; color: inherit; border-radius: 0; }
  button { cursor: pointer; background: var(--bg3); border: 1px solid var(--bd); padding: 5px 10px; }
  button:hover:not(:disabled) { border-color: var(--acc); }
  button:disabled { opacity: .4; cursor: default; }
  button.on { background: var(--warn); border-color: var(--warn); color: #111; }
  input, select { background: var(--bg); border: 1px solid var(--bd); padding: 3px 5px; min-width: 0; max-width: 100%; }
  input[type=range] { padding: 0; width: 100%; }
  .head { display: flex; flex-wrap: wrap; gap: 14px; align-items: center; margin-bottom: 6px; }
  .chip { min-width: 190px; text-align: center; padding: 4px 8px; background: var(--bg2); }
  .chip.ready { background: var(--ok); color: #fff; } .chip.error { background: var(--err); color: #fff; } .chip.loading { background: var(--warn); color: #111; }
  .num { display: inline-block; min-width: 64px; font-variant-numeric: tabular-nums; }
  .msgrow { display: flex; gap: 6px; margin-bottom: 6px; }
  .msg { flex: 1; height: 34px; line-height: 17px; overflow: auto; padding: 0 8px; background: var(--bg2); color: var(--warn); }
  .box { border: 1px solid var(--bd); background: var(--bg2); padding: 6px 8px; margin-bottom: 8px; }
  .box h4 { margin: 0 0 6px; font-size: 10px; text-transform: uppercase; letter-spacing: .05em; color: var(--mut); font-weight: 600; }
  .line { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
  .line .name { font-weight: 600; flex: 1; min-width: 120px; }
  .mut { color: var(--mut); }
  .err { color: var(--err); }
  .row { display: grid; grid-template-columns: minmax(110px, 200px) 1fr 90px; gap: 8px; align-items: center; min-height: 26px; }
  .row span { overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .params { max-height: 320px; overflow: auto; margin-top: 6px; }
  details summary { cursor: pointer; }
  .files { max-height: 260px; overflow: auto; margin-top: 6px; }
  .files .name { font-weight: 400; word-break: break-all; }
  .group { margin: 6px 0 2px; color: var(--mut); font-size: 11px; border-bottom: 1px solid var(--bd); }
`;

const SHOWN = 120;

interface Param { id: number; name: string; group: string; min: number; max: number; stepped: boolean; readonly: boolean }
interface Plugin {
  name: string; id: string; bypass: boolean; version: string; loaded: boolean; error: string; latency: number; mode: string;
  params: Param[]; values: Record<string, [number, string]>; factory: string[];
}
interface View {
  state: string; phase: string; error: string; pluginLatency: number; reserve: number; layout: string; layouts: string[]; bypass: boolean;
  loadPercent: number; misses: number; chain: Plugin[]; presets: string[];
}
interface Found { file: string; format: string; id: string; name: string; vendor: string; version: string; approved: boolean; error: string }

class OmpPluginHostPanel extends HTMLElement {
  #base = "";
  #root!: ShadowRoot;
  #timers: number[] = [];
  #view?: View;
  #chainKey = "?";
  #catalogKey = "?";
  #presetKey = "?";
  #approvalKey = "?";
  #found: Found[] = [];
  #findPlugin = "";
  #findFile = "";
  #files: { file: string; sha256: string; approved: boolean }[] = [];
  #dragging = "";
  #search: Record<number, string> = {};

  connectedCallback() {
    this.#base = `/api/v1/nodes/${this.getAttribute("node-id")}`;
    this.#root = this.shadowRoot ?? this.attachShadow({ mode: "open" });
    this.#build();
    void this.#catalog();
    void this.#approvals();
    void this.#poll();
    this.#timers.push(visibleInterval(() => void this.#poll(), 1000) as unknown as number);
    this.#timers.push(visibleInterval(() => void this.#catalog(), 5000) as unknown as number);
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
  #call = (name: string, args: unknown = {}) => this.#send("POST", `methods/${name}`, args);
  #el = <E extends HTMLElement>(id: string) => this.#root.getElementById(id) as E;

  #build() {
    this.#root.replaceChildren(
      h("style", {}, STYLE),
      h("div", { class: "head" },
        h("div", { class: "chip", id: "chip" }, "…"),
        h("label", {}, T("layout") + " ", h("select", { id: "layout", onchange: (e: Event) => void this.#patch("layout", (e.target as HTMLSelectElement).value) })),
        h("label", { title: T("reserveHint") }, T("reserve") + " ", h("input", { id: "reserve", type: "number", min: 960, max: 24000, step: 480, style: "width:80px", onchange: (e: Event) => void this.#patch("reserve", Number((e.target as HTMLInputElement).value)) })),
        h("span", { id: "used", class: "mut" }),
        h("span", { class: "mut" }, T("load") + " ", h("span", { class: "num", id: "load" }), T("misses") + " ", h("span", { class: "num", id: "misses" })),
        h("button", { id: "bypassAll", onclick: () => void this.#patch("bypass", !this.#view?.bypass) }, T("bypassAll"))),
      h("div", { class: "msgrow" }, h("div", { class: "msg", id: "msg" }),
        h("button", { id: "release", style: "display:none", onclick: () => void this.#call("release") }, T("release"))),
      h("div", { class: "box" }, h("h4", {}, T("add")),
        h("div", { class: "line" },
          h("input", { placeholder: T("find"), oninput: (e: Event) => { this.#findPlugin = (e.target as HTMLInputElement).value; this.#renderCatalog(); } }),
          h("select", { id: "catalog", style: "min-width:260px" }),
          h("button", { id: "add", onclick: () => this.#add() }, T("add")),
          h("button", { onclick: () => void this.#call("rescan").then(() => setTimeout(() => void this.#catalog(), 1500)) }, T("rescan"))),
        h("div", { class: "mut", id: "blocked" })),
      h("details", { class: "box", id: "approvals", style: "display:none" }, h("summary", {}, T("approvals")),
        h("input", { placeholder: T("find"), oninput: (e: Event) => { this.#findFile = (e.target as HTMLInputElement).value; this.#renderFiles(); } }),
        h("div", { class: "files", id: "files" })),
      h("div", { id: "chain" }),
      h("div", { class: "box" }, h("h4", {}, T("presets")),
        h("div", { class: "line" }, h("input", { id: "presetName", maxlength: 64, placeholder: T("presetName") }),
          h("button", { onclick: () => { const name = this.#el<HTMLInputElement>("presetName").value.trim(); if (name) void this.#call("savePreset", { name }); } }, T("save"))),
        h("div", { id: "presets" })),
    );
  }

  #add() {
    const value = this.#el<HTMLSelectElement>("catalog").value;
    if (!value) return;
    const [file, id] = JSON.parse(value) as [string, string];
    void this.#call("addPlugin", { file, id });
  }

  async #catalog() {
    const raw = await this.#param("catalog").catch(() => undefined);
    if (raw === undefined || raw === this.#catalogKey) return;
    this.#catalogKey = raw;
    this.#found = JSON.parse(raw || "[]") as Found[];
    this.#renderCatalog();
    // Nicht freigegebene Dateien stehen in der Freigabeliste; hier nur, was trotz Freigabe nicht lädt.
    const blocked = this.#found.filter((f) => f.error && f.approved);
    this.#el("blocked").replaceChildren(...(blocked.length ? [h("div", {}, T("blocked") + ":"), ...blocked.map((f) => h("div", {}, `${f.name}: ${f.error}`))] : []));
  }

  #renderCatalog() {
    const needle = this.#findPlugin.toLowerCase();
    const usable = this.#found.filter((f) => f.id && !f.error && `${f.name} ${f.vendor} ${f.format}`.toLowerCase().includes(needle))
      .sort((a, b) => a.name.localeCompare(b.name) || a.format.localeCompare(b.format));
    this.#el("catalog").replaceChildren(
      h("option", { value: "" }, usable.length ? `${T("pick")} (${usable.length})` : T("noPlugins")),
      ...usable.map((f) => h("option", { value: JSON.stringify([f.file, f.id]) }, `${f.name} [${f.format.toUpperCase()}] ${f.vendor} ${f.version}`)),
    );
  }

  /** Nur Administratoren bekommen die Liste; für alle anderen bleibt der Abschnitt ausgeblendet. */
  async #approvals() {
    const r = await fetch(`${this.#base}/plugin-approvals`).catch(() => undefined);
    if (!r?.ok) return;
    this.#renderApprovals(await r.json());
  }

  #renderApprovals(data: { files: { file: string; sha256: string; approved: boolean }[] }) {
    const key = JSON.stringify(data.files);
    this.#el("approvals").style.display = "";
    if (key === this.#approvalKey) return;
    this.#approvalKey = key;
    this.#files = data.files;
    this.#renderFiles();
  }

  #renderFiles() {
    const needle = this.#findFile.toLowerCase();
    // Freigegebene zuerst, sie sind wenige.
    const files = this.#files.filter((f) => f.file.toLowerCase().includes(needle)).sort((a, b) => Number(b.approved) - Number(a.approved) || a.file.localeCompare(b.file));
    this.#el("files").replaceChildren(...files.map((f) =>
      h("div", { class: "line" }, h("span", { class: "name", title: f.sha256 }, f.file),
        h("button", { class: f.approved ? "revoke" : "approve", onclick: () => void this.#setApproval(f.file, !f.approved) }, T(f.approved ? "revoke" : "approve")))));
  }

  async #setApproval(file: string, approved: boolean) {
    if (approved && !(await confirmDialog(T("approveAsk", { n: file }), { confirmLabel: T("approve") }))) return;
    const r = await fetch(`${this.#base}/plugin-approvals`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ file, approved }) });
    if (!r.ok) showToast(T("failed", { d: (await r.json().catch(() => ({}))).error ?? String(r.status) }));
    else this.#renderApprovals(await r.json());
    setTimeout(() => void this.#catalog(), 1500);
  }

  #factory(index: number, select: HTMLSelectElement) {
    const preset = Number(select.value);
    if (select.value === "") return;
    select.value = "";
    select.blur();
    void this.#call("loadFactoryPreset", { index, preset });
  }

  #importPreset(index: number) {
    const input = h("input", { type: "file" }) as HTMLInputElement;
    input.addEventListener("change", () => {
      const file = input.files?.[0];
      if (!file) return;
      if (file.size > 6 * 1024 * 1024) return void showToast(T("tooBig"));
      const reader = new FileReader();
      reader.onload = async () => {
        const data = String(reader.result).split(",", 2)[1] ?? "";
        if (await this.#call("importPreset", { index, name: file.name, data })) showToast(T("imported"), { variant: "info" });
      };
      reader.readAsDataURL(file);
    });
    input.click();
  }

  async #poll() {
    let v: View;
    try {
      const raw = await this.#param("view");
      if (raw === undefined) throw new Error();
      v = JSON.parse(raw);
    } catch {
      this.#el("chip").textContent = T("unreachable");
      this.#el("chip").className = "chip error";
      return;
    }
    this.#view = v;
    const chip = this.#el("chip");
    chip.textContent = T(v.state);
    chip.className = `chip ${v.state === "noInput" ? "" : v.state}`;
    this.#el("msg").textContent = v.error;
    this.#el("used").textContent = T("used", { p: String(v.pluginLatency), r: String(v.reserve) });
    this.#el("load").textContent = `${v.loadPercent ?? 0} %`;
    this.#el("misses").textContent = String(v.misses ?? 0);
    this.#el("bypassAll").className = v.bypass ? "on" : "";
    this.#el("release").style.display = v.phase === "held" ? "" : "none";
    const layout = this.#el<HTMLSelectElement>("layout");
    if (!layout.options.length) layout.replaceChildren(...v.layouts.map((l) => h("option", { value: l }, l)));
    if (this.#root.activeElement !== layout) layout.value = v.layout;
    const reserve = this.#el<HTMLInputElement>("reserve");
    if (this.#root.activeElement !== reserve) reserve.value = String(v.reserve);

    const key = JSON.stringify(v.chain.map((p) => [p.id, p.loaded, p.error, p.mode, p.params.length, p.factory.length]));
    if (key !== this.#chainKey) {
      this.#chainKey = key;
      this.#renderChain(v);
    }
    this.#values(v);
    const presets = JSON.stringify(v.presets);
    if (presets !== this.#presetKey) {
      this.#presetKey = presets;
      this.#el("presets").replaceChildren(...(v.presets.length
        ? v.presets.map((name) => h("div", { class: "line" }, h("span", { class: "name" }, name),
          h("button", { onclick: () => void this.#call("recallPreset", { name }) }, T("recall")),
          h("button", { onclick: () => void this.#call("deletePreset", { name }) }, T("del"))))
        : [h("div", { class: "mut" }, T("noPreset"))]));
    }
  }

  #renderChain(v: View) {
    const cards = v.chain.map((p, i) =>
      h("div", { class: "box" },
        h("div", { class: "line" },
          h("span", { class: "name" }, `${i + 1}. ${p.name} ${p.version}`),
          h("span", { class: "mut" }, [p.mode === "perChannel" || p.mode === "pairs" ? T(p.mode) : "", p.latency ? `${p.latency} smp` : ""].filter(Boolean).join(" · ")),
          h("button", { title: T("up"), disabled: i === 0, onclick: () => void this.#call("movePlugin", { index: i, to: i - 1 }) }, "↑"),
          h("button", { title: T("down"), disabled: i === v.chain.length - 1, onclick: () => void this.#call("movePlugin", { index: i, to: i + 1 }) }, "↓"),
          h("button", { id: `bypass-${i}`, onclick: () => void this.#call("setBypass", { index: i, on: !this.#view?.chain[i]?.bypass }) }, T("bypass")),
          p.loaded && p.factory.length
            ? h("select", { class: "factory", style: "max-width:220px", onchange: (e: Event) => this.#factory(i, e.target as HTMLSelectElement) },
              h("option", { value: "" }, `${T("factory")} (${p.factory.length})`), ...p.factory.map((name, n) => h("option", { value: n }, name)))
            : null,
          h("button", { disabled: !p.loaded, onclick: () => this.#importPreset(i) }, T("importPreset")),
          h("button", { onclick: () => void this.#remove(i) }, T("remove"))),
        p.error ? h("div", { class: "err" }, p.error) : null,
        p.params.length > 20 ? h("input", { placeholder: T("search"), value: this.#search[i] ?? "", oninput: (e: Event) => { this.#search[i] = (e.target as HTMLInputElement).value; this.#renderParams(i); this.#values(this.#view!); } }) : null,
        h("div", { class: "params", id: `params-${i}` })));
    this.#el("chain").replaceChildren(...(cards.length ? cards : [h("div", { class: "box mut" }, T("empty"))]));
    v.chain.forEach((_, i) => this.#renderParams(i));
  }

  #renderParams(i: number) {
    const p = this.#view?.chain[i];
    if (!p) return;
    const needle = (this.#search[i] ?? "").toLowerCase();
    const hits = p.params.filter((x) => `${x.group} ${x.name}`.toLowerCase().includes(needle));
    const rows: HTMLElement[] = [];
    let group = "";
    for (const x of hits.slice(0, SHOWN)) {
      if (x.group !== group) {
        group = x.group;
        rows.push(h("div", { class: "group" }, group));
      }
      const key = `${i}-${x.id}`;
      const send = (value: number) => void this.#call("setParam", { index: i, param: x.id, value });
      const control = x.stepped && x.max - x.min === 1
        ? h("input", { id: `p-${key}`, type: "checkbox", disabled: x.readonly, onchange: (e: Event) => send((e.target as HTMLInputElement).checked ? x.max : x.min) })
        : h("input", {
          id: `p-${key}`, type: "range", min: x.min, max: x.max, step: x.stepped ? 1 : (x.max - x.min) / 1000 || "any", disabled: x.readonly,
          oninput: () => { this.#dragging = key; },
          onchange: (e: Event) => { this.#dragging = ""; send(Number((e.target as HTMLInputElement).value)); },
        });
      rows.push(h("div", { class: "row" }, h("span", { title: x.name }, x.name), control, h("span", { class: "num", id: `t-${key}` })));
    }
    if (hits.length > SHOWN) rows.push(h("div", { class: "mut" }, T("more", { n: String(hits.length - SHOWN) })));
    if (!p.params.length && p.loaded) rows.push(h("div", { class: "mut" }, T("noParams")));
    this.#el(`params-${i}`).replaceChildren(...rows);
  }

  #values(v: View) {
    v.chain.forEach((p, i) => {
      this.#el(`bypass-${i}`)?.classList.toggle("on", p.bypass);
      for (const x of p.params) {
        const key = `${i}-${x.id}`;
        const value = p.values[String(x.id)];
        const input = this.#el<HTMLInputElement>(`p-${key}`);
        if (!value || !input) continue;
        this.#el(`t-${key}`).textContent = value[1];
        if (this.#dragging === key) continue;
        if (input.type === "checkbox") input.checked = value[0] >= x.max;
        else input.value = String(value[0]);
      }
    });
  }

  async #remove(i: number) {
    const name = this.#view?.chain[i]?.name ?? "";
    if (await confirmDialog(T("removeAsk", { n: name }), { confirmLabel: T("remove") })) await this.#call("removePlugin", { index: i });
  }
}

if (!customElements.get("omp-plugin-host-panel")) customElements.define("omp-plugin-host-panel", OmpPluginHostPanel);
