// Filter-Editor für `-filter_complex` als Signalfluss: links Vorlagen und Filter nach Aufgaben, in der Mitte das Netz,
// rechts die Einstellungen des gewählten Bausteins, unten der entstehende Text (auch zum Einlesen). Funktionaler
// Dialog wie `process-step-config.ts::openStepConfigModal`. Übersetzen: filter-graph-logic.ts; Anschlusstypen,
// Gruppen, Vorlagen und Einlesen: filter-graph-extras-logic.ts; Pan/Zoom/Anschlüsse: geometry.ts.
import { setRule } from "../kit/validate.ts";
import { t } from "../shell/i18n.ts";
import {
  arrangeByFlow,
  HEADER_HEIGHT,
  IDENTITY_VIEWPORT,
  NODE_WIDTH,
  nodeHeight as portNodeHeight,
  type Point,
  portPosition,
  screenToWorld,
  type Viewport,
  zoomAt,
} from "./geometry.ts";
import { fetchFFmpegDetail, fetchFFmpegList } from "./ffmpeg-client.ts";
import { optionRangeBounds } from "./process-step-config-logic.ts";
import type { FFFilterEntry, FFOption } from "./process-step-config-logic.ts";
import { compileFilterGraph, type FilterGraph, type GraphEdge, type GraphNode, nodePadCounts, parseFilterIO } from "./filter-graph-logic.ts";
import {
  compatible,
  connect,
  danglingOutput,
  FILTER_GROUPS,
  filterGroup,
  type PadType,
  padType,
  parseFilterComplex,
  formatInputRef,
  inputProblems,
  type InputRef,
  parseInputRef,
  previewPlan,
  TEMPLATE_IDS,
  templateGraph,
} from "./filter-graph-extras-logic.ts";
import { apiFetch } from "../shell/connection.ts";
import { showToast } from "../kit/omp-toast.ts";
import { confirmDialog } from "../kit/omp-confirm.ts";

const SVG_NS = "http://www.w3.org/2000/svg";
function svgEl<K extends keyof SVGElementTagNameMap>(tag: K, attrs: Record<string, string | number> = {}): SVGElementTagNameMap[K] {
  const e = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, String(v));
  return e;
}
function h<K extends keyof HTMLElementTagNameMap>(tag: K, css = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (css) e.style.cssText = css;
  if (text) e.textContent = text;
  return e;
}
function button(text: string, css = "", role = ""): HTMLButtonElement {
  const b = h("button", css, text);
  b.type = "button";
  if (role) b.setAttribute("data-role", role);
  return b;
}

const DIM = "color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);";
const PAD_COLOR: Record<PadType, string> = { v: "#5b9bd5", a: "#57c785", "?": "#c8c8c8" };
const DRAG_THRESHOLD_PX = 3;

function tileHeight(node: GraphNode): number {
  const { inputs, outputs } = nodePadCounts(node);
  return Math.max(HEADER_HEIGHT + 40, portNodeHeight(inputs, outputs));
}

type DragState =
  | { kind: "pan"; startScreen: Point; startViewport: Viewport }
  | { kind: "tile"; id: string; startScreen: Point; startWorld: Point }
  | { kind: "connect"; fromNode: string; fromPort: number; fromWorld: Point; currentScreen: Point };

// Eindeutig auch über erneutes Öffnen eines gespeicherten Graphen hinweg.
let idCounter = 0;
function nextId(prefix: string): string {
  idCounter += 1;
  return `${prefix}${Date.now().toString(36)}-${idCounter}`;
}

// ffmpeg listet Kurznamen als eigene Option direkt hinter der Langform (w/width): nur eine Zeile zeigen.
function mergeAliases(defs: FFOption[], used: Record<string, string>): { opt: FFOption; aliases: string[] }[] {
  const out: { opt: FFOption; aliases: string[] }[] = [];
  const seen = new Set<string>(); // manche Filter (overlay: framesync) listen Optionen doppelt
  for (const opt of defs) {
    if (seen.has(opt.name)) continue;
    seen.add(opt.name);
    const last = out[out.length - 1];
    if (last && opt.description && last.opt.description === opt.description && last.opt.type === opt.type && last.opt.default === opt.default) {
      last.aliases.push(opt.name);
      if (used[opt.name] !== undefined) last.opt = opt;
    } else out.push({ opt, aliases: [opt.name] });
  }
  return out;
}

// Eingabefeld passend zur Option: Auswahlliste, Regler (Grenzen bekannt) oder Text.
const bounds0 = (opt: FFOption) => optionRangeBounds(opt) !== null;

function optionControl(opt: FFOption, value: string, set: (v: string) => void): HTMLElement {
  const placeholder = opt.default ? t("fg.440a36", { p0: opt.default }) : "";
  const text = (): HTMLInputElement => {
    const input = h("input", "width:100%;box-sizing:border-box;");
    input.value = value;
    input.placeholder = placeholder;
    if (bounds0(opt)) setRule(input, "number");
    input.addEventListener("input", () => set(input.value));
    return input;
  };
  if (opt.choices && opt.choices.length > 0) {
    const input = h("select", "width:100%;");
    input.appendChild(new Option(t("y.std"), ""));
    for (const c of opt.choices) input.appendChild(new Option(c.name, c.value || c.name));
    if (value && ![...input.options].some((o) => o.value === value)) input.appendChild(new Option(value, value));
    input.value = value;
    input.addEventListener("change", () => set(input.value));
    return input;
  }
  const bounds = optionRangeBounds(opt);
  if (!bounds) return text();
  const wrap = h("div", "display:flex;align-items:center;gap:6px;");
  const range = h("input", "flex:1;min-width:0;");
  range.type = "range";
  range.min = String(bounds.min);
  range.max = String(bounds.max);
  range.step = String(bounds.step);
  const num = text();
  num.style.width = "90px";
  range.value = String(value !== "" && Number.isFinite(Number(value)) ? Number(value) : Number(opt.default) || bounds.min);
  range.addEventListener("input", () => {
    num.value = range.value;
    set(range.value);
  });
  num.addEventListener("input", () => {
    if (Number.isFinite(Number(num.value))) range.value = String(Math.min(bounds.max, Math.max(bounds.min, Number(num.value))));
  });
  wrap.append(range, num);
  return wrap;
}

// Prüft die Kette mit ffmpeg auf dem Server (Testsignale statt Dateien). "" = in Ordnung. Ohne das Recht dafür oder
// ohne Antwort blockiert die Prüfung das Übernehmen nicht (`explicit` meldet das dann trotzdem).
async function checkWithFFmpeg(filterComplex: string, outputs: string[], explicit = false): Promise<string> {
  try {
    const r = await apiFetch("/api/v1/jobs/filtercheck", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ filterComplex, outputs }),
    });
    if (!r.ok) return explicit ? (r.status === 403 ? t("fge.forbidden") : t("fge.in.noCheck")) : "";
    const data = await r.json() as { ok: boolean; error?: string };
    return data.ok ? "" : data.error || t("fge.in.noCheck");
  } catch {
    return explicit ? t("fge.in.noCheck") : "";
  }
}

export function openFilterGraphEditor(
  host: HTMLElement,
  initialGraph: FilterGraph | null,
  initialPositions: Record<string, Point> | null,
  onApply: (graph: FilterGraph, positions: Record<string, Point>, filterComplex: string, outputLabels: string[]) => void,
  // Eingabedateien des Schritts als Vorschlag fürs Probebild (Index = Eingabenummer).
  files: string[] = [],
  // Vorhandener Filtertext ohne gespeichertes Netz: wird eingelesen, sobald die Filterliste da ist.
  initialText = "",
  // Eingabedateien bearbeitbar machen: `fileField` baut das Feld (mit Variablen-Knopf), `onFiles` erhält die Liste beim
  // Übernehmen. Ohne `onFiles` bleibt die Liste Sache des Aufrufers.
  inputs: {
    fileField?: (value: string) => { el: HTMLElement; input: HTMLInputElement };
    onFiles?: (files: string[]) => void;
  } = {},
) {
  const fileList = files.length > 0 ? [...files] : [""];
  while (fileList.length > 1 && !fileList[fileList.length - 1].trim()) fileList.pop();
  let nodes: GraphNode[] = initialGraph ? initialGraph.nodes.map((n) => ({ ...n, options: { ...n.options } })) : [];
  let edges: GraphEdge[] = initialGraph ? initialGraph.edges.map((e) => ({ ...e })) : [];
  const positions: Record<string, Point> = initialPositions ? { ...initialPositions } : {};
  const optionDefs = new Map<string, FFOption[] | null>(); // Filtername -> AVOptions (null = wird geladen)
  let allFilters: FFFilterEntry[] = [];
  let viewport: Viewport = { ...IDENTITY_VIEWPORT };
  let drag: DragState | null = null;
  let selected: string | null = null;
  let changed = false;

  const overlay = h("div");
  overlay.className = "omp-modal-overlay";
  overlay.style.cssText = "z-index:2200;";
  const panel = h("div", "width:96vw;max-width:1700px;height:92vh;display:flex;flex-direction:column;padding:0;overflow:hidden;");
  panel.className = "omp-modal";
  panel.setAttribute("data-role", "filter-graph-editor");

  const toolbar = h("div", "display:flex;align-items:center;gap:8px;padding:8px;border-bottom:1px solid var(--omp-border);flex-shrink:0;");
  const previewBtn = button(t("fge.preview"), "", "filter-graph-preview");
  const arrangeBtn = button(t("fg.3ce2cc"), "", "filter-graph-arrange");
  const cancelBtn = button(t("fg.4b9727"), "", "filter-graph-cancel");
  const applyBtn = button(t("fg.bf8310"), "", "filter-graph-apply");
  const checkBtn = button(t("fge.in.check"), "", "filter-graph-check");
  applyBtn.className = "omp-btn-primary";
  const legend = h("span", DIM + "display:flex;gap:10px;margin-right:12px;");
  for (const [type, label] of [["v", t("fge.video")], ["a", t("fge.audio")]] as const) {
    const item = h("span", "display:flex;align-items:center;gap:4px;");
    item.append(h("span", `width:10px;height:10px;border-radius:50%;background:${PAD_COLOR[type]};`), h("span", "", label));
    legend.appendChild(item);
  }
  toolbar.append(h("div", "font-weight:600;flex:1;", t("fg.10c6b6")), legend, checkBtn, previewBtn, arrangeBtn, cancelBtn, applyBtn);

  const body = h("div", "flex:1;display:flex;min-height:0;");
  const palette = h("div", "width:250px;flex-shrink:0;border-right:1px solid var(--omp-border);padding:8px;overflow-y:auto;box-sizing:border-box;");
  const canvasWrap = h("div", "flex:1;position:relative;overflow:hidden;background:#1e1e1e;min-width:0;");
  const inspector = h("div", "width:300px;flex-shrink:0;border-left:1px solid var(--omp-border);padding:10px;overflow-y:auto;box-sizing:border-box;");
  inspector.setAttribute("data-role", "filter-inspector");
  body.append(palette, canvasWrap, inspector);

  const svg = svgEl("svg");
  svg.setAttribute("data-role", "filter-graph-canvas");
  svg.style.cssText = "position:absolute;inset:0;width:100%;height:100%;touch-action:none;outline:none;";
  svg.setAttribute("tabindex", "0");
  const viewportGroup = svgEl("g");
  svg.appendChild(viewportGroup);
  const emptyHint = h("div", DIM + "position:absolute;inset:0;display:flex;align-items:center;justify-content:center;pointer-events:none;text-align:center;padding:20px;", t("fge.emptyCanvas"));
  // Liegt über der unteren Hälfte der Fläche: Öffnen und Bilder verschieben nichts.
  const previewPanel = h("div", "position:absolute;left:0;right:0;bottom:0;max-height:75%;overflow:auto;display:none;background:var(--omp-surface);border-top:1px solid var(--omp-border);padding:10px;box-sizing:border-box;");
  previewPanel.setAttribute("data-role", "filter-preview");
  canvasWrap.append(svg, emptyHint, previewPanel);

  // Textleiste unten: feste Höhe, damit beim Tippen nichts springt.
  const bottom = h("div", "display:flex;gap:8px;align-items:stretch;padding:8px;border-top:1px solid var(--omp-border);flex-shrink:0;height:84px;box-sizing:border-box;");
  const textArea = h("textarea", "flex:1;resize:none;font:var(--omp-font-size-xs) ui-monospace,monospace;");
  textArea.setAttribute("data-role", "filter-graph-text");
  textArea.spellcheck = false;
  setRule(textArea, "ffmpeg");
  textArea.placeholder = "[0:v]scale=1280:-2[out]";
  const side = h("div", "width:300px;flex-shrink:0;display:flex;flex-direction:column;gap:4px;");
  const status = h("div", DIM + "flex:1;overflow:auto;");
  status.setAttribute("data-role", "filter-graph-status");
  const importBtn = button(t("fge.import"), "", "filter-graph-import");
  importBtn.disabled = true;
  side.append(status, importBtn);
  bottom.append(textArea, side);

  panel.append(toolbar, body, bottom);
  overlay.appendChild(panel);

  // ---- Zustand ----------------------------------------------------------

  function inputError(): string {
    // Ohne `onFiles` kennt der Editor die Dateiliste nur als Vorschlag und prüft nur die Schreibweise.
    const problems = inputProblems({ nodes, edges }, fileList).filter((p) => inputs.onFiles || p.code === "badRef");
    const p = problems[0];
    if (!p) return "";
    return t(`fge.in.${p.code}` as Parameters<typeof t>[0], { p0: p.label, p1: p.file });
  }

  function syncText() {
    const result = compileFilterGraph({ nodes, edges });
    const dangling = danglingOutput({ nodes, edges });
    const error = !result.ok ? result.error : dangling ? t("fge.dangling", { p0: dangling.filterName ?? "" }) : inputError();
    textArea.value = result.ok ? result.result.filterComplex : "";
    importBtn.disabled = true;
    status.textContent = nodes.length === 0 ? t("fge.importHint") : error || t("fge.ok");
    status.style.color = error && nodes.length > 0 ? "var(--omp-error)" : "var(--omp-text-dim)";
    emptyHint.style.display = nodes.length === 0 ? "flex" : "none";
  }
  function update() {
    changed = true;
    previewPanel.style.display = "none";
    render();
    syncText();
  }
  textArea.addEventListener("input", () => {
    importBtn.disabled = textArea.value.trim() === "";
    status.textContent = t("fge.importHint");
    status.style.color = "var(--omp-text-dim)";
  });
  importBtn.addEventListener("click", () => {
    const parsed = parseFilterComplex(textArea.value, allFilters, nextId("p"));
    if (!parsed.ok) {
      status.textContent = parsed.error;
      status.style.color = "var(--omp-error)";
      return;
    }
    void replaceGraph(parsed.graph);
  });

  async function replaceGraph(graph: FilterGraph) {
    if (nodes.length > 0 && !(await confirmDialog(t("fge.replace")))) return;
    nodes = graph.nodes;
    edges = graph.edges;
    selected = null;
    for (const key of Object.keys(positions)) delete positions[key];
    arrange();
    update();
    renderInspector();
  }

  // ---- Palette ----------------------------------------------------------

  const heading = (text: string) => h("div", "font-weight:600;font-size:var(--omp-font-size-sm);margin:10px 0 4px;", text);
  const templates = h("div", "display:flex;flex-direction:column;gap:3px;");
  for (const id of TEMPLATE_IDS) {
    const b = button(t(`fge.tpl.${id}` as Parameters<typeof t>[0]), "text-align:left;", `filter-template-${id}`);
    b.title = t(`fge.tpl.${id}.help` as Parameters<typeof t>[0]);
    b.addEventListener("click", () => void replaceGraph(templateGraph(id, nextId("t"))));
    templates.appendChild(b);
  }
  const ends = h("div", "display:grid;grid-template-columns:1fr 1fr;gap:3px;");
  const addEnd = (label: string, make: () => GraphNode, role: string) => {
    const b = button(label, "", role);
    b.addEventListener("click", () => addNode(make()));
    ends.appendChild(b);
  };
  addEnd(t("fge.addVideo"), () => ({ id: nextId("in"), kind: "input", label: "0:v" }), "filter-add-video");
  addEnd(t("fge.addAudio"), () => ({ id: nextId("in"), kind: "input", label: "0:a" }), "filter-add-audio");
  addEnd(t("y.addOut"), () => ({ id: nextId("out"), kind: "output", label: t("fg.75f7d9", { p0: nodes.filter((x) => x.kind === "output").length + 1 }) }), "filter-add-output");
  const search = h("input", "width:100%;box-sizing:border-box;margin-bottom:4px;");
  search.placeholder = t("fg.04f5e1");
  search.setAttribute("data-role", "filter-search");
  const list = h("div", "");
  const filterItem = (f: FFFilterEntry) => {
    const item = h("div", "padding:3px 4px;cursor:pointer;border-radius:0;");
    item.setAttribute("data-filter", f.name);
    item.title = `${f.name} (${f.io})\n${f.description}`;
    const dots = h("span", "float:right;display:flex;gap:2px;margin-top:3px;");
    for (const letter of f.io.split("->")[0] + ">" + f.io.split("->")[1]) {
      if (letter === ">") dots.appendChild(h("span", "width:6px;"));
      else if (letter === "V" || letter === "A" || letter === "N") {
        dots.appendChild(h("span", `width:7px;height:7px;border-radius:50%;background:${PAD_COLOR[letter === "V" ? "v" : letter === "A" ? "a" : "?"]};`));
      }
    }
    item.append(dots, h("div", "font-size:var(--omp-font-size-sm);", f.name), h("div", DIM + "white-space:nowrap;overflow:hidden;text-overflow:ellipsis;", f.description));
    item.addEventListener("mouseenter", () => (item.style.background = "var(--omp-surface-raised)"));
    item.addEventListener("mouseleave", () => (item.style.background = ""));
    item.addEventListener("click", () => addFilterNode(f));
    return item;
  };
  const renderFilterList = () => {
    list.replaceChildren();
    const q = search.value.trim().toLowerCase();
    if (allFilters.length === 0) {
      list.appendChild(h("div", DIM, t("psx.loadFilters")));
      return;
    }
    if (q) {
      // Treffer im Namen zuerst, dann in der Beschreibung.
      const rank = (f: FFFilterEntry) => f.name === q ? 0 : f.name.startsWith(q) ? 1 : f.name.includes(q) ? 2 : 3;
      const hits = allFilters.filter((f) => f.name.toLowerCase().includes(q) || f.description.toLowerCase().includes(q)).sort((a, b) => rank(a) - rank(b));
      for (const f of hits.slice(0, 60)) list.appendChild(filterItem(f));
      if (hits.length === 0) list.appendChild(h("div", DIM, t("fg.f3a961")));
      return;
    }
    for (const group of FILTER_GROUPS) {
      const members = allFilters.filter((f) => filterGroup(f.name, f.io) === group);
      if (members.length === 0) continue;
      const details = h("details", "");
      details.setAttribute("data-group", group);
      details.appendChild(h("summary", "cursor:pointer;padding:3px 0;font-size:var(--omp-font-size-sm);", `${t(`fge.group.${group}` as Parameters<typeof t>[0])} (${members.length})`));
      details.addEventListener("toggle", () => {
        if (details.open && details.childElementCount === 1) for (const f of members) details.appendChild(filterItem(f));
      });
      list.appendChild(details);
    }
  };
  search.addEventListener("input", renderFilterList);
  const fileRows = h("div", "display:flex;flex-direction:column;gap:3px;");
  fileRows.setAttribute("data-role", "filter-files");
  function renderFiles() {
    fileRows.replaceChildren();
    fileList.forEach((value, i) => {
      const row = h("div", "display:flex;gap:4px;align-items:center;");
      const make = inputs.fileField ?? ((v: string) => {
        const input = h("input", "width:100%;box-sizing:border-box;");
        input.value = v;
        return { el: input, input };
      });
      const field = make(value);
      field.el.style.flex = "1";
      field.el.style.minWidth = "0";
      field.input.style.minWidth = "0";
      field.input.setAttribute("data-role", `filter-file-${i}`);
      field.input.placeholder = t("fge.in.filePlaceholder");
      const take = () => {
        fileList[i] = field.input.value;
        changed = true;
        syncText();
      };
      field.input.addEventListener("input", take);
      field.input.addEventListener("change", take);
      row.append(h("span", DIM + "width:14px;flex-shrink:0;", String(i)), field.el);
      // Nur die letzte Datei lässt sich entfernen: sonst verschöben sich die Nummern im Netz.
      if (i > 0 && i === fileList.length - 1) {
        const rm = button("✕", "flex-shrink:0;", "filter-file-remove");
        rm.addEventListener("click", () => {
          fileList.pop();
          changed = true;
          renderFiles();
          renderInspector();
          syncText();
        });
        row.appendChild(rm);
      }
      fileRows.appendChild(row);
    });
    const add = button(t("psx.addInput"), "", "filter-file-add");
    add.addEventListener("click", () => {
      fileList.push("");
      changed = true;
      renderFiles();
      renderInspector();
      syncText();
    });
    fileRows.appendChild(add);
  }
  if (inputs.onFiles) {
    renderFiles();
    palette.append(heading(t("fge.in.files")), fileRows);
  }
  palette.append(heading(t("fge.templates")), templates, heading(t("fg.642d30")), ends, heading(t("fge.filters")), search, list);
  renderFilterList();
  void fetchFFmpegList<FFFilterEntry>("filters").then((filters) => {
    allFilters = filters;
    renderFilterList();
    if (initialText && nodes.length === 0) {
      const parsed = parseFilterComplex(initialText, allFilters, nextId("p"));
      if (parsed.ok) {
        nodes = parsed.graph.nodes;
        edges = parsed.graph.edges;
        arrange();
        render();
        syncText();
      } else {
        textArea.value = initialText;
        importBtn.disabled = false;
        status.textContent = parsed.error;
        status.style.color = "var(--omp-error)";
      }
    }
    renderInspector();
  });

  // Neue Bausteine in die sichtbare Mitte, leicht versetzt.
  function addNode(node: GraphNode) {
    const rect = svg.getBoundingClientRect();
    const mid = screenToWorld({ x: rect.width / 2 - NODE_WIDTH / 2, y: rect.height / 3 }, viewport);
    const step = nodes.length % 6;
    positions[node.id] = { x: mid.x + step * 24, y: mid.y + step * 24 };
    nodes.push(node);
    selected = node.id;
    update();
    renderInspector();
  }

  function addFilterNode(f: FFFilterEntry) {
    const node: GraphNode = { id: nextId("f"), kind: "filter", filterName: f.name, filterIO: f.io, options: {} };
    const shape = parseFilterIO(f.io);
    if (shape.inputs.dynamic) node.inputCount = 2;
    if (shape.outputs.dynamic) node.outputCount = 2;
    addNode(node);
  }

  function removeNode(id: string) {
    nodes = nodes.filter((n) => n.id !== id);
    edges = edges.filter((e) => e.fromNode !== id && e.toNode !== id);
    delete positions[id];
    if (selected === id) selected = null;
    update();
    renderInspector();
  }

  // ---- Einstellungen rechts ---------------------------------------------

  function renderInspector() {
    inspector.replaceChildren();
    const node = nodes.find((n) => n.id === selected);
    if (!node) {
      inspector.appendChild(h("div", DIM, t("fge.noSelection")));
      return;
    }
    const remove = button(t("fge.remove"), "margin-top:12px;", "filter-node-remove");
    remove.addEventListener("click", () => removeNode(node.id));
    if (node.kind !== "filter") {
      inspector.appendChild(h("div", "font-weight:600;", node.kind === "input" ? t("fg.4bf36f") : t("fg.2b73e4")));
      const label = h("input", "width:100%;box-sizing:border-box;margin-top:6px;");
      label.setAttribute("data-role", "filter-end-label");
      label.value = node.label ?? "";
      label.placeholder = node.kind === "input" ? "0:v" : t("fg.c45971");
      label.addEventListener("input", () => {
        node.label = label.value;
        update();
      });
      const picker = h("div", "display:flex;flex-direction:column;gap:4px;margin-top:8px;");
      if (node.kind === "input") {
        const ref: InputRef = parseInputRef(node.label ?? "") ?? { file: 0, type: "v", track: null };
        const file = h("select", "width:100%;");
        file.setAttribute("data-role", "filter-input-file");
        const count = Math.max(fileList.length, ref.file + 1);
        for (let i = 0; i < count; i++) file.appendChild(new Option(`${i}: ${fileList[i]?.trim() || t("fge.in.unset")}`, String(i)));
        file.value = String(ref.file);
        const type = h("select", "width:100%;");
        type.setAttribute("data-role", "filter-input-type");
        type.append(new Option(t("fge.video"), "v"), new Option(t("fge.audio"), "a"));
        type.value = ref.type === "a" ? "a" : "v";
        const track = h("input", "width:100%;box-sizing:border-box;");
        track.setAttribute("data-role", "filter-input-track");
        track.type = "number";
        track.min = "0";
        track.max = "31";
        track.placeholder = t("fge.in.firstTrack");
        track.value = ref.track === null ? "" : String(ref.track);
        const apply = () => {
          const n = track.value === "" ? null : Math.max(0, Math.floor(Number(track.value)));
          node.label = formatInputRef({ file: Number(file.value), type: type.value as InputRef["type"], track: n });
          label.value = node.label;
          // Leitungen, deren Medientyp nicht mehr passt, lösen.
          edges = edges.filter((e) => {
            const to = nodes.find((x) => x.id === e.toNode);
            return e.fromNode !== node.id || !to || compatible(padType(node, "output", 0), padType(to, "input", e.toPort));
          });
          update();
        };
        for (const [text, control] of [[t("fge.in.file"), file], [t("fge.in.type"), type], [t("fge.in.track"), track]] as const) {
          control.addEventListener("change", apply);
          const l = h("label", "display:flex;flex-direction:column;gap:2px;");
          l.append(h("span", DIM, text), control);
          picker.appendChild(l);
        }
      }
      inspector.append(picker, label, h("div", DIM + "margin-top:4px;", node.kind === "input" ? t("fge.inputHelp") : t("fge.outputHelp")), remove);
      return;
    }
    const entry = allFilters.find((f) => f.name === node.filterName);
    inspector.append(h("div", "font-weight:600;font-size:var(--omp-font-size);", node.filterName ?? ""), h("div", DIM, entry?.description ?? ""));
    const shape = parseFilterIO(node.filterIO ?? "");
    for (const [dynamic, key, label] of [[shape.inputs.dynamic, "inputCount", t("fg.8999d7")], [shape.outputs.dynamic, "outputCount", t("fg.a2c1ed")]] as const) {
      if (!dynamic) continue;
      const row = h("label", "display:flex;align-items:center;gap:6px;margin-top:8px;");
      const n = h("input", "width:60px;");
      n.type = "number";
      n.min = "1";
      n.max = "32";
      n.value = String(node[key] ?? 2);
      n.addEventListener("input", () => {
        node[key] = Math.min(32, Math.max(1, Number(n.value) || 1));
        const { inputs, outputs } = nodePadCounts(node);
        edges = edges.filter((e) => !(e.toNode === node.id && e.toPort >= inputs) && !(e.fromNode === node.id && e.fromPort >= outputs));
        update();
      });
      row.append(h("span", "", label), n);
      inspector.appendChild(row);
    }
    const defs = optionDefs.get(node.filterName!);
    if (defs === undefined) {
      const name = node.filterName!;
      optionDefs.set(name, null);
      void fetchFFmpegDetail("filter", name).then((detail) => {
        optionDefs.set(name, detail?.options ?? []);
        renderInspector();
      });
    }
    if (!defs) {
      inspector.append(h("div", DIM + "margin-top:8px;", t("psx.loadOptions")), remove);
      return;
    }
    const options = node.options ?? {};
    const positional = Object.keys(options).filter((k) => k.startsWith("#"));
    const rows = h("div", "");
    const merged = mergeAliases(defs, options);
    const addRow = (key: string, title: string, description: string, control: HTMLElement) => {
      const row = h("div", "margin-top:8px;");
      row.setAttribute("data-option", key);
      row.setAttribute("data-search", `${title} ${description}`.toLowerCase());
      const name = h("div", "font-size:var(--omp-font-size-sm);font-weight:600;", title);
      row.append(name, control);
      if (description) row.appendChild(h("div", DIM, description));
      rows.appendChild(row);
    };
    const set = (key: string) => (value: string) => {
      node.options = { ...node.options, [key]: value };
      if (value === "") delete node.options[key];
      update();
    };
    // Werte ohne Namen (aus eingelesenem Text) zuerst, als Textfeld.
    for (const key of positional) {
      addRow(key, t("fge.positional", { p0: Number(key.slice(1)) + 1 }), "", optionControl({ name: key, type: "string", flags: "" }, options[key], set(key)));
    }
    // Gesetzte Optionen oben.
    merged.sort((a, b) => Number(options[b.opt.name] !== undefined) - Number(options[a.opt.name] !== undefined));
    for (const { opt, aliases } of merged) {
      const others = aliases.filter((a) => a !== opt.name);
      addRow(opt.name, others.length ? `${opt.name} (${others.join(", ")})` : opt.name, opt.description ?? "", optionControl(opt, options[opt.name] ?? "", set(opt.name)));
    }
    if (merged.length > 8) {
      const find = h("input", "width:100%;box-sizing:border-box;margin-top:8px;");
      find.placeholder = t("fge.findOption");
      find.addEventListener("input", () => {
        const q = find.value.trim().toLowerCase();
        for (const row of rows.children) (row as HTMLElement).style.display = (row.getAttribute("data-search") ?? "").includes(q) ? "" : "none";
      });
      inspector.appendChild(find);
    }
    if (merged.length === 0) rows.appendChild(h("div", DIM + "margin-top:8px;", t("fg.cbc4b0")));
    inspector.append(rows, remove);
  }

  // ---- Netz zeichnen ----------------------------------------------------

  function portWorld(nodeId: string, sideName: "input" | "output", index: number): Point | null {
    const node = nodes.find((n) => n.id === nodeId);
    const pos = positions[nodeId];
    if (!node || !pos) return null;
    const { inputs, outputs } = nodePadCounts(node);
    const count = sideName === "input" ? inputs : outputs;
    if (index >= count) return null;
    return portPosition(pos.x, pos.y, tileHeight(node), index, count, sideName);
  }

  // Typ einer Verbindung: vom Ursprung, ersatzweise vom Ziel.
  function sourceType(nodeId: string, port: number): PadType {
    const node = nodes.find((n) => n.id === nodeId);
    return node ? padType(node, "output", port) : "?";
  }

  const curve = (a: Point, b: Point) => {
    const bend = Math.max(40, Math.abs(b.x - a.x) / 2);
    return `M${a.x},${a.y} C${a.x + bend},${a.y} ${b.x - bend},${b.y} ${b.x},${b.y}`;
  };

  function renderNode(node: GraphNode): SVGGElement {
    const pos = positions[node.id] ?? { x: 40, y: 40 };
    positions[node.id] = pos;
    const height = tileHeight(node);
    const g = svgEl("g", { "data-role": "filter-graph-node", "data-node-id": node.id, "data-filter": node.filterName ?? node.kind, transform: `translate(${pos.x},${pos.y})` });
    g.style.cursor = "move";
    const headerColor = node.kind === "input" ? "#4a7d4a" : node.kind === "output" ? "#7d4a4a" : "#3a5a7d";
    g.append(
      svgEl("rect", { width: NODE_WIDTH, height, rx: 0, fill: "#2a2a2a", stroke: node.id === selected ? "#e0c05b" : "#555", "stroke-width": node.id === selected ? 2 : 1 }),
      svgEl("rect", { width: NODE_WIDTH, height: HEADER_HEIGHT, rx: 0, fill: headerColor }),
    );
    const text = (x: number, y: number, content: string, fill = "#fff", size = 12) => {
      const el = svgEl("text", { x, y, fill, "font-size": size });
      el.style.pointerEvents = "none";
      el.style.userSelect = "none";
      el.textContent = content;
      g.appendChild(el);
    };
    const clip = (s: string) => s.length > 24 ? s.slice(0, 23) + "…" : s;
    text(8, HEADER_HEIGHT / 2 + 4, node.kind === "filter" ? node.filterName ?? "" : node.kind === "input" ? t("fg.4bf36f") : t("fg.2b73e4"));
    const lines = node.kind === "filter" ? Object.entries(node.options ?? {}).map(([k, v]) => k.startsWith("#") ? v : `${k}=${v}`) : [node.label ?? ""];
    lines.slice(0, 2).forEach((line, i) => text(10, HEADER_HEIGHT + 16 + i * 14, clip(i === 1 && lines.length > 2 ? `${line} …` : line), "#bbb", 11));
    g.addEventListener("pointerdown", (ev) => onTilePointerDown(ev, node.id));

    const { inputs, outputs } = nodePadCounts(node);
    for (const [sideName, count] of [["input", inputs], ["output", outputs]] as const) {
      for (let i = 0; i < count; i++) {
        const p = portPosition(0, 0, height, i, count, sideName);
        const type = padType(node, sideName, i);
        const c = svgEl("circle", { cx: p.x, cy: p.y, r: 7, fill: PAD_COLOR[type], stroke: "#111", "data-role": "filter-port", "data-node-id": node.id, "data-side": sideName, "data-index": i, "data-type": type });
        c.style.cursor = sideName === "output" ? "crosshair" : "default";
        if (drag?.kind === "connect" && sideName === "input" && !compatible(sourceType(drag.fromNode, drag.fromPort), type)) c.setAttribute("opacity", "0.2");
        if (sideName === "output") c.addEventListener("pointerdown", (ev) => onOutputPortPointerDown(ev, node.id, i));
        g.appendChild(c);
      }
    }
    return g;
  }

  function renderEdge(edge: GraphEdge): SVGGElement | null {
    const from = portWorld(edge.fromNode, "output", edge.fromPort);
    const to = portWorld(edge.toNode, "input", edge.toPort);
    if (!from || !to) return null;
    const d = curve(from, to);
    const group = svgEl("g", { "data-role": "filter-edge" });
    const visible = svgEl("path", { d, fill: "none", stroke: PAD_COLOR[sourceType(edge.fromNode, edge.fromPort)], "stroke-width": 2.5 });
    const hit = svgEl("path", { d, fill: "none", stroke: "#fff", "stroke-width": 12, "stroke-opacity": 0.01 });
    hit.style.cursor = "pointer";
    const tip = svgEl("title");
    tip.textContent = t("fge.removeEdge");
    hit.appendChild(tip);
    hit.addEventListener("mouseenter", () => visible.setAttribute("stroke-dasharray", "6,4"));
    hit.addEventListener("mouseleave", () => visible.removeAttribute("stroke-dasharray"));
    hit.addEventListener("pointerdown", (ev) => ev.stopPropagation());
    hit.addEventListener("click", () => {
      edges = edges.filter((e) => e.id !== edge.id);
      update();
    });
    group.append(visible, hit);
    return group;
  }

  function render() {
    viewportGroup.replaceChildren();
    viewportGroup.setAttribute("transform", `translate(${viewport.x},${viewport.y}) scale(${viewport.scale})`);
    for (const e of edges) {
      const el = renderEdge(e);
      if (el) viewportGroup.appendChild(el);
    }
    for (const n of nodes) viewportGroup.appendChild(renderNode(n));
    if (drag?.kind === "connect") {
      const line = svgEl("path", { d: curve(drag.fromWorld, screenToWorld(drag.currentScreen, viewport)), fill: "none", stroke: PAD_COLOR[sourceType(drag.fromNode, drag.fromPort)], "stroke-width": 2, "stroke-dasharray": "4,3" });
      line.style.pointerEvents = "none";
      viewportGroup.appendChild(line);
    }
  }

  // ---- Pan/Zoom/Ziehen --------------------------------------------------

  function screenPoint(ev: MouseEvent): Point {
    const rect = svg.getBoundingClientRect();
    return { x: ev.clientX - rect.left, y: ev.clientY - rect.top };
  }

  svg.addEventListener("pointerdown", (ev) => {
    if (drag) return;
    svg.setPointerCapture(ev.pointerId);
    if (selected !== null) {
      selected = null;
      render();
      renderInspector();
    }
    drag = { kind: "pan", startScreen: screenPoint(ev), startViewport: { ...viewport } };
  });
  svg.addEventListener("pointermove", (ev) => {
    if (!drag) return;
    const current = screenPoint(ev);
    if (drag.kind === "pan") {
      viewport = { x: drag.startViewport.x + (current.x - drag.startScreen.x), y: drag.startViewport.y + (current.y - drag.startScreen.y), scale: drag.startViewport.scale };
    } else if (drag.kind === "connect") {
      drag = { ...drag, currentScreen: current };
    } else {
      const dx = current.x - drag.startScreen.x;
      const dy = current.y - drag.startScreen.y;
      if (Math.hypot(dx, dy) < DRAG_THRESHOLD_PX) return;
      positions[drag.id] = { x: drag.startWorld.x + dx / viewport.scale, y: drag.startWorld.y + dy / viewport.scale };
    }
    render();
  });
  svg.addEventListener("pointerup", (ev) => {
    const was = drag;
    drag = null;
    if (was?.kind === "connect") finishConnect(ev, was);
  });
  svg.addEventListener("pointercancel", () => (drag = null));
  svg.addEventListener("wheel", (ev) => {
    ev.preventDefault();
    viewport = zoomAt(viewport, screenPoint(ev), ev.deltaY < 0 ? 1.1 : 1 / 1.1);
    render();
  }, { passive: false });
  svg.addEventListener("keydown", (ev) => {
    if ((ev.key === "Delete" || ev.key === "Backspace") && selected) removeNode(selected);
  });

  function onTilePointerDown(ev: PointerEvent, id: string) {
    ev.stopPropagation();
    ev.preventDefault();
    svg.focus();
    svg.setPointerCapture(ev.pointerId);
    drag = { kind: "tile", id, startScreen: screenPoint(ev), startWorld: positions[id] ?? { x: 0, y: 0 } };
    if (selected !== id) {
      selected = id;
      render();
      renderInspector();
    }
  }

  function onOutputPortPointerDown(ev: PointerEvent, nodeId: string, index: number) {
    ev.stopPropagation();
    svg.setPointerCapture(ev.pointerId);
    drag = { kind: "connect", fromNode: nodeId, fromPort: index, fromWorld: portWorld(nodeId, "output", index) ?? { x: 0, y: 0 }, currentScreen: screenPoint(ev) };
    render();
  }

  function finishConnect(ev: PointerEvent, from: Extract<DragState, { kind: "connect" }>) {
    const port = document.elementFromPoint(ev.clientX, ev.clientY)?.closest('[data-role="filter-port"][data-side="input"]');
    const toNode = port?.getAttribute("data-node-id");
    if (!port || !toNode || toNode === from.fromNode) {
      render();
      return;
    }
    if (!compatible(sourceType(from.fromNode, from.fromPort), port.getAttribute("data-type") as PadType)) {
      showToast(t("fge.mismatch"), { variant: "error" });
      render();
      return;
    }
    edges = connect({ nodes, edges }, { id: nextId("e"), fromNode: from.fromNode, fromPort: from.fromPort, toNode, toPort: Number(port.getAttribute("data-index")) }).edges;
    update();
  }

  // ---- Anordnen und Knöpfe ----------------------------------------------

  function arrange() {
    const placed = arrangeByFlow(
      nodes.map((n) => ({ id: n.id, width: NODE_WIDTH, height: tileHeight(n) })),
      edges.map((e) => ({ from: e.fromNode, to: e.toNode })),
    );
    Object.assign(positions, placed);
    // Eingänge direkt vor ihren ersten Abnehmer ziehen: sonst läuft ihre Leitung hinter anderen Bausteinen durch.
    const step = Math.min(...edges.map((e) => placed[e.toNode].x - placed[e.fromNode].x).filter((d) => d > 0), NODE_WIDTH + 80);
    for (const node of nodes.filter((n) => n.kind === "input")) {
      const targets = edges.filter((e) => e.fromNode === node.id).map((e) => positions[e.toNode]);
      if (targets.length === 0) continue;
      const x = Math.min(...targets.map((p) => p.x)) - step;
      if (x <= positions[node.id].x) continue;
      let y = positions[node.id].y;
      const blocks = (other: GraphNode) =>
        other.id !== node.id && Math.abs(positions[other.id].x - x) < NODE_WIDTH && y < positions[other.id].y + tileHeight(other) + 20 && positions[other.id].y < y + tileHeight(node) + 20;
      for (let hit = nodes.find(blocks); hit; hit = nodes.find(blocks)) y = positions[hit.id].y + tileHeight(hit) + 24;
      positions[node.id] = { x, y };
    }
    fit();
  }
  // Ganzes Netz mittig zeigen, höchstens in Originalgröße.
  function fit() {
    const rect = svg.getBoundingClientRect();
    if (nodes.length === 0 || rect.width === 0) return;
    const boxes = nodes.map((n) => ({ ...(positions[n.id] ?? { x: 40, y: 40 }), h: tileHeight(n) }));
    const minX = Math.min(...boxes.map((b) => b.x)), minY = Math.min(...boxes.map((b) => b.y));
    const width = Math.max(...boxes.map((b) => b.x + NODE_WIDTH)) - minX;
    const height = Math.max(...boxes.map((b) => b.y + b.h)) - minY;
    const scale = Math.min(1, (rect.width - 40) / width, (rect.height - 40) / height);
    viewport = { scale, x: (rect.width - width * scale) / 2 - minX * scale, y: (rect.height - height * scale) / 2 - minY * scale };
  }

  // ---- Probebild --------------------------------------------------------

  const fileValues = new Map<number, string>();
  const PATHS_KEY = "omp-filter-preview-files";
  const remembered = (): string[] => {
    try {
      return JSON.parse(localStorage.getItem(PATHS_KEY) ?? "[]") as string[];
    } catch {
      return [];
    }
  };
  function openPreview() {
    const compiled = compileFilterGraph({ nodes, edges });
    const dangling = danglingOutput({ nodes, edges });
    if (!compiled.ok || dangling) {
      showToast(!compiled.ok ? compiled.error : t("fge.dangling", { p0: dangling!.filterName ?? "" }), { variant: "error" });
      return;
    }
    const plan = previewPlan({ nodes, edges }, compiled.result.outputLabels);
    if (!plan) {
      showToast(t("fge.noVideo"), { variant: "error" });
      return;
    }
    previewPanel.replaceChildren();
    previewPanel.style.display = "block";
    const row = h("div", "display:flex;flex-wrap:wrap;gap:8px;align-items:flex-end;");
    const labelled = (text: string, control: HTMLElement, css = "") => {
      const l = h("label", "display:flex;flex-direction:column;gap:2px;" + css);
      l.append(h("span", DIM, text), control);
      row.appendChild(l);
    };
    const inputs = plan.inputIndexes.map((index) => {
      const field = h("input", "width:100%;box-sizing:border-box;");
      field.setAttribute("data-role", `filter-preview-file-${index}`);
      field.placeholder = "/pfad/zur/datei.mp4";
      setRule(field, "path");
      const given = files[index] ?? "";
      field.value = fileValues.get(index) ?? (given.startsWith("/") && !given.includes("${") ? given : remembered()[index] ?? "");
      field.addEventListener("input", () => fileValues.set(index, field.value));
      labelled(t("fge.file", { p0: index }), field, "flex:1;min-width:240px;");
      return field;
    });
    const at = h("input", "width:80px;");
    at.type = "number";
    at.min = "0";
    at.step = "0.5";
    at.value = "1";
    labelled(t("fge.second"), at);
    const show = h("select", "");
    plan.video.forEach((label, i) => show.appendChild(new Option(nodes.filter((n) => n.kind === "output")[compiled.result.outputLabels.indexOf(label)]?.label || String(i + 1), label)));
    if (plan.video.length > 1) labelled(t("fg.2b73e4"), show);
    const run = button(t("fge.run"), "", "filter-preview-run");
    run.className = "omp-btn-primary";
    const close = button(t("fge.close"), "", "filter-preview-close");
    close.addEventListener("click", () => (previewPanel.style.display = "none"));
    row.append(run, close);
    const images = h("div", "display:flex;gap:12px;flex-wrap:wrap;margin-top:8px;");
    const message = h("pre", "white-space:pre-wrap;margin:8px 0 0;font-size:var(--omp-font-size-xs);");
    message.setAttribute("data-role", "filter-preview-message");
    run.addEventListener("click", () => {
      const paths = inputs.map((f) => f.value.trim());
      localStorage.setItem(PATHS_KEY, JSON.stringify(paths));
      run.disabled = true;
      images.replaceChildren();
      message.style.color = "";
      message.textContent = t("fge.running");
      const fail = (text: string) => {
        message.style.color = "var(--omp-error)";
        message.textContent = text;
      };
      void apiFetch("/api/v1/jobs/frame", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ inputs: paths, filterComplex: compiled.result.filterComplex, outputs: plan.video, audioOutputs: plan.audio, show: show.value || plan.video[0], at: Number(at.value) || 0 }),
      }).then(async (r) => {
        const text = await r.text();
        if (!r.ok) {
          if (r.status === 403) return fail(t("fge.forbidden"));
          try {
            return fail((JSON.parse(text) as { error: string }).error);
          } catch {
            return fail(text);
          }
        }
        const data = JSON.parse(text) as { before: string; after: string };
        message.textContent = "";
        for (const [label, png] of [[t("fge.before"), data.before], [t("fge.after"), data.after]]) {
          const figure = h("figure", "margin:0;flex:1;min-width:240px;max-width:640px;");
          const img = h("img", "width:100%;background:repeating-conic-gradient(#333 0 25%,#222 0 50%) 0 0/16px 16px;");
          img.src = `data:image/png;base64,${png}`;
          img.alt = label;
          figure.append(h("figcaption", DIM, label), img);
          images.appendChild(figure);
        }
      }).catch((err) => fail(String(err))).finally(() => (run.disabled = false));
    });
    previewPanel.append(row, message, images);
  }
  previewBtn.addEventListener("click", openPreview);

  arrangeBtn.addEventListener("click", () => {
    arrange();
    render();
  });
  cancelBtn.addEventListener("click", () => {
    void (async () => {
      if (changed && !(await confirmDialog(t("fge.discard")))) return;
      overlay.remove();
    })();
  });
  applyBtn.addEventListener("click", () => {
    const graph: FilterGraph = { nodes, edges };
    const result = compileFilterGraph(graph);
    const dangling = danglingOutput(graph);
    const bad = inputError();
    if (!result.ok || dangling || bad) {
      showToast(!result.ok ? result.error : dangling ? t("fge.dangling", { p0: dangling.filterName ?? "" }) : bad, { variant: "error" });
      return;
    }
    const finish = () => {
      inputs.onFiles?.(fileList.map((f) => f.trim()));
      onApply(graph, positions, result.result.filterComplex, result.result.outputLabels);
      overlay.remove();
    };
    if (!result.result.filterComplex) return finish();
    applyBtn.disabled = true;
    void checkWithFFmpeg(result.result.filterComplex, result.result.outputLabels).then(async (error) => {
      applyBtn.disabled = false;
      if (error && !(await confirmDialog(t("fge.in.applyAnyway", { p0: error })))) return;
      finish();
    });
  });
  checkBtn.addEventListener("click", () => {
    const result = compileFilterGraph({ nodes, edges });
    const dangling = danglingOutput({ nodes, edges });
    const local = !result.ok ? result.error : dangling ? t("fge.dangling", { p0: dangling.filterName ?? "" }) : inputError();
    if (local || !result.ok) {
      showToast(local, { variant: "error" });
      return;
    }
    checkBtn.disabled = true;
    void checkWithFFmpeg(result.result.filterComplex, result.result.outputLabels, true).then((error) => {
      checkBtn.disabled = false;
      status.textContent = error || t("fge.in.checked");
      status.style.color = error ? "var(--omp-error)" : "var(--omp-text-dim)";
    });
  });

  host.appendChild(overlay);
  if (!initialPositions || Object.keys(initialPositions).length === 0) arrange();
  else fit();
  render();
  syncText();
  renderInspector();
}
