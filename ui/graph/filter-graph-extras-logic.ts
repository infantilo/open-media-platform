// Reine Logik des Filter-Editors: Anschlusstypen, Aufgaben-Gruppen, Vorlagen und das Einlesen eines vorhandenen
// `-filter_complex`-Textes. DOM-frei, per `deno test` geprüft. Das Erzeugen des Textes liegt in filter-graph-logic.ts.
import { compileFilterGraph, type FilterGraph, type GraphEdge, type GraphNode, nodePadCounts, parseFilterIO } from "./filter-graph-logic.ts";
import { t } from "../shell/i18n.ts";

// ---- Anschlusstypen ------------------------------------------------------------------------------

export type PadType = "v" | "a" | "?";

export function padType(node: GraphNode, side: "input" | "output", index: number): PadType {
  if (node.kind === "output") return "?";
  if (node.kind === "input") {
    const m = /:(v|a)(:|$)/.exec(node.label ?? "");
    return m ? (m[1] as PadType) : "?";
  }
  const [left = "", right = ""] = (node.filterIO ?? "").split("->");
  const own = side === "input" ? left : right;
  const other = side === "input" ? right : left;
  // Dynamische Seite ("N"): der Typ der anderen Seite gilt (split V->N, amix N->A); sonst offen (concat N->N).
  const letter = own.includes("N") ? (/^(V+|A+)$/.test(other) ? other[0] : "") : own[index] ?? "";
  return letter === "V" ? "v" : letter === "A" ? "a" : "?";
}

export function compatible(a: PadType, b: PadType): boolean {
  return a === "?" || b === "?" || a === b;
}

// Neue Verbindung: ein Eingang hat genau eine Quelle, ein Filter-Ausgang genau ein Ziel (ffmpeg verlangt split für
// mehrere); eine Datei-Spur (Eingang-Knoten) darf mehrfach verwendet werden.
export function connect(graph: FilterGraph, edge: GraphEdge): FilterGraph {
  const from = graph.nodes.find((n) => n.id === edge.fromNode);
  const edges = graph.edges.filter((e) =>
    !(e.toNode === edge.toNode && e.toPort === edge.toPort) &&
    !(from?.kind === "filter" && e.fromNode === edge.fromNode && e.fromPort === edge.fromPort)
  );
  return { nodes: graph.nodes, edges: [...edges, edge] };
}

// Erster Filter-Ausgang ohne Ziel (ffmpeg bricht dann ab), sonst null.
export function danglingOutput(graph: FilterGraph): GraphNode | null {
  for (const n of graph.nodes) {
    if (n.kind !== "filter") continue;
    for (let o = 0; o < nodePadCounts(n).outputs; o++) {
      if (!graph.edges.some((e) => e.fromNode === n.id && e.fromPort === o)) return n;
    }
  }
  return null;
}

// ---- Gruppen nach Aufgaben -----------------------------------------------------------------------

export const FILTER_GROUPS = ["size", "combine", "color", "time", "clean", "level", "mix", "source", "video", "audio"] as const;
export type FilterGroup = typeof FILTER_GROUPS[number];

const BY_NAME: Record<string, string> = {
  size: "scale zscale crop pad transpose rotate hflip vflip setsar setdar perspective zoompan format aformat",
  combine: "overlay drawtext drawbox subtitles ass xstack hstack vstack blend split asplit concat xfade acrossfade fade afade alphamerge colorkey chromakey",
  color: "eq colorbalance colorlevels curves hue lut3d lutyuv lutrgb colorspace colormatrix tonemap colorchannelmixer grayworld",
  time: "fps setpts asetpts trim atrim framerate minterpolate atempo reverse areverse loop aloop tpad apad adelay select aselect",
  clean: "yadif bwdif idet fieldmatch decimate hqdn3d nlmeans deflicker unsharp deblock deshake afftdn anlmdn highpass lowpass adeclick adeclip silenceremove",
  level: "loudnorm volume acompressor alimiter dynaudnorm ebur128 astats volumedetect agate speechnorm equalizer bass treble",
  mix: "amix amerge pan channelsplit channelmap join aresample surround",
};
const GROUP_OF = new Map(Object.entries(BY_NAME).flatMap(([g, names]) => names.split(" ").map((n) => [n, g as FilterGroup] as const)));

export function filterGroup(name: string, io: string): FilterGroup {
  const known = GROUP_OF.get(name);
  if (known) return known;
  const shape = parseFilterIO(io);
  if (shape.inputs.count === 0) return "source";
  return io.split("->")[0].includes("A") ? "audio" : "video";
}

// ---- Vorlagen ------------------------------------------------------------------------------------

export const TEMPLATE_IDS = ["fit", "logo", "pip", "loudness", "ladder"] as const;
export type TemplateId = typeof TEMPLATE_IDS[number];

class Builder {
  nodes: GraphNode[] = [];
  edges: GraphEdge[] = [];
  constructor(private prefix: string) {}
  add(node: Omit<GraphNode, "id">): string {
    const id = `${this.prefix}n${this.nodes.length}`;
    this.nodes.push({ id, ...node });
    return id;
  }
  input(label: string) {
    return this.add({ kind: "input", label });
  }
  filter(filterName: string, filterIO: string, options: Record<string, string> = {}, extra: Partial<GraphNode> = {}) {
    return this.add({ kind: "filter", filterName, filterIO, options, ...extra });
  }
  output(label: string) {
    return this.add({ kind: "output", label });
  }
  link(fromNode: string, toNode: string, toPort = 0, fromPort = 0) {
    this.edges.push({ id: `${this.prefix}e${this.edges.length}`, fromNode, fromPort, toNode, toPort });
  }
}

export function templateGraph(id: TemplateId, prefix: string): FilterGraph {
  const b = new Builder(prefix);
  const out = (n: number) => b.output(t("fg.75f7d9", { p0: n }));
  if (id === "fit") {
    const scale = b.filter("scale", "V->V", { w: "1920", h: "1080", force_original_aspect_ratio: "decrease" });
    const pad = b.filter("pad", "V->V", { w: "1920", h: "1080", x: "(ow-iw)/2", y: "(oh-ih)/2" });
    b.link(b.input("0:v"), scale);
    b.link(scale, pad);
    b.link(pad, out(1));
  } else if (id === "logo" || id === "pip") {
    const scale = b.filter("scale", "V->V", id === "logo" ? { w: "240", h: "-2" } : { w: "640", h: "-2" });
    const over = b.filter("overlay", "VV->V", id === "logo" ? { x: "W-w-40", y: "40" } : { x: "W-w-40", y: "H-h-40" });
    b.link(b.input("0:v"), over, 0);
    b.link(b.input("1:v"), scale);
    b.link(scale, over, 1);
    b.link(over, out(1));
  } else if (id === "loudness") {
    const loud = b.filter("loudnorm", "A->A", { I: "-23", TP: "-1", LRA: "7" });
    // loudnorm rechnet intern mit 192 kHz. aformat statt aresample: ffmpeg 5.1 findet sonst kein Kanallayout.
    const res = b.filter("aformat", "A->A", { sample_rates: "48000" });
    b.link(b.input("0:a"), loud);
    b.link(loud, res);
    b.link(res, out(1));
  } else {
    const split = b.filter("split", "V->N", { "#0": "3" }, { outputCount: 3 });
    b.link(b.input("0:v"), split);
    ["1080", "720", "360"].forEach((height, i) => {
      const scale = b.filter("scale", "V->V", { w: "-2", h: height });
      b.link(split, scale, 0, i);
      b.link(scale, out(i + 1));
    });
  }
  return { nodes: b.nodes, edges: b.edges };
}

// ---- Text einlesen -------------------------------------------------------------------------------

// Zerlegt an einem Trenner, der weder in '…' noch hinter \ noch in […] steht.
function splitTop(s: string, sep: string): string[] {
  const parts: string[] = [];
  let cur = "", quote = false, bracket = 0;
  for (let i = 0; i < s.length; i++) {
    const c = s[i];
    if (c === "\\") {
      cur += c + (s[i + 1] ?? "");
      i++;
      continue;
    }
    if (c === "'") quote = !quote;
    else if (!quote && c === "[") bracket++;
    else if (!quote && c === "]") bracket--;
    if (c === sep && !quote && bracket === 0) {
      parts.push(cur);
      cur = "";
    } else cur += c;
  }
  parts.push(cur);
  return parts;
}

function unescapeValue(v: string): string {
  let out = "", quote = false;
  for (let i = 0; i < v.length; i++) {
    const c = v[i];
    if (c === "'") quote = !quote;
    else if (c === "\\" && !quote) out += v[++i] ?? "";
    else out += c;
  }
  return out;
}

export function parseOptionSpec(spec: string): Record<string, string> {
  const out: Record<string, string> = {};
  let positional = 0;
  for (const part of splitTop(spec, ":")) {
    const m = /^\s*([A-Za-z0-9_]+)=([\s\S]*)$/.exec(part);
    if (m) out[m[1]] = unescapeValue(m[2]);
    else if (part !== "") out[`#${positional++}`] = unescapeValue(part);
  }
  return out;
}

export type ParseResult = { ok: true; graph: FilterGraph } | { ok: false; error: string };

export function parseFilterComplex(text: string, filters: { name: string; io: string }[], prefix: string): ParseResult {
  const io = new Map(filters.map((f) => [f.name, f.io]));
  const b = new Builder(prefix);
  const produced = new Map<string, [string, number]>(); // Label -> [Knoten, Ausgang]
  const wanted: { label: string; node: string; port: number }[] = [];
  const open: { node: string; port: number; type: PadType; label?: string }[] = [];
  const used = new Set<string>();
  for (const chain of splitTop(text.trim(), ";").filter((c) => c.trim())) {
    let previous: { node: string; next: number; count: number } | null = null;
    for (const segment of splitTop(chain, ",")) {
      let rest = segment.trim();
      const inLabels: string[] = [];
      let m: RegExpExecArray | null;
      while ((m = /^\[([^\]]*)\]\s*/.exec(rest))) {
        inLabels.push(m[1]);
        rest = rest.slice(m[0].length);
      }
      const outLabels: string[] = [];
      while ((m = /\s*\[([^\]]*)\]$/.exec(rest))) {
        outLabels.unshift(m[1]);
        rest = rest.slice(0, rest.length - m[0].length);
      }
      const eq = rest.indexOf("=");
      const name = (eq < 0 ? rest : rest.slice(0, eq)).trim();
      const filterIO = io.get(name);
      if (filterIO === undefined) return { ok: false, error: t("psx.fgUnknown", { p0: name || segment.trim() }) };
      const options = eq < 0 ? {} : parseOptionSpec(rest.slice(eq + 1));
      const shape = parseFilterIO(filterIO);
      const node: Partial<GraphNode> = {};
      const carried: number = previous ? previous.count - previous.next : 0;
      if (shape.inputs.dynamic) node.inputCount = Math.max(1, inLabels.length + carried, Number(options.inputs ?? options.n ?? 0) || 0);
      if (shape.outputs.dynamic) node.outputCount = Math.max(1, outLabels.length, Number(options.outputs ?? options["#0"] ?? 0) || 2);
      const id = b.filter(name, filterIO, options, node);
      const self = b.nodes[b.nodes.length - 1];
      const { inputs, outputs } = nodePadCounts(self);
      for (let port = 0; port < inputs; port++) {
        if (port < inLabels.length) wanted.push({ label: inLabels[port], node: id, port });
        else if (previous && previous.next < previous.count) b.link(previous.node, id, port, previous.next++);
        else {
          // Ohne Label und ohne Vorgänger nimmt ffmpeg die nächste passende Spur der ersten Datei.
          const type = padType(self, "input", port);
          const label = `0:${type === "a" ? "a" : "v"}`;
          wanted.push({ label, node: id, port });
        }
      }
      let next = 0;
      for (; next < Math.min(outLabels.length, outputs); next++) {
        if (produced.has(outLabels[next])) return { ok: false, error: t("psx.fgDuplicate", { p0: outLabels[next] }) };
        produced.set(outLabels[next], [id, next]);
      }
      previous = { node: id, next, count: outputs };
    }
    if (previous) {
      const self = b.nodes.find((n) => n.id === previous!.node)!;
      for (let port: number = previous.next; port < previous.count; port++) open.push({ node: previous.node, port, type: padType(self, "output", port) });
    }
  }
  if (b.nodes.length === 0) return { ok: false, error: t("psx.fgEmpty") };
  const inputs = new Map<string, string>();
  for (const w of wanted) {
    const from = produced.get(w.label);
    if (from) {
      used.add(w.label);
      b.link(from[0], w.node, w.port, from[1]);
      continue;
    }
    if (!/^\d+(:|$)/.test(w.label)) return { ok: false, error: t("psx.fgMissingLabel", { p0: w.label }) };
    if (!inputs.has(w.label)) inputs.set(w.label, b.input(w.label));
    b.link(inputs.get(w.label)!, w.node, w.port);
  }
  const ends = [
    ...[...produced].filter(([label]) => !used.has(label)).map(([label, [node, port]]) => ({ node, port, label })),
    ...open,
  ];
  ends.forEach((e, i) => b.link(e.node, b.output(e.label ?? t("fg.75f7d9", { p0: i + 1 })), 0, e.port));
  return { ok: true, graph: { nodes: b.nodes, edges: b.edges } };
}

// ---- Probebild -----------------------------------------------------------------------------------

export interface PreviewPlan {
  inputIndexes: number[]; // 0 … höchste benutzte Eingabedatei
  video: string[]; // Labels der Bild-Ausgänge
  audio: string[];
}

// Was für ein Probebild gebraucht wird; null = die Kette erzeugt kein Bild.
export function previewPlan(graph: FilterGraph, outputLabels: string[]): PreviewPlan | null {
  const used = graph.nodes.filter((n) => n.kind === "input").map((n) => Number((n.label ?? "").split(":")[0])).filter((n) => Number.isInteger(n) && n >= 0 && n < 8);
  const outputs = graph.nodes.filter((n) => n.kind === "output");
  const video: string[] = [], audio: string[] = [];
  outputs.forEach((out, i) => {
    // Typ vom Ursprung; offene Filter (concat) gelten als Bild, außer die Datei-Spur sagt Ton.
    const edge = graph.edges.find((e) => e.toNode === out.id);
    const from = graph.nodes.find((n) => n.id === edge?.fromNode);
    (from && padType(from, "output", edge!.fromPort) === "a" ? audio : video).push(outputLabels[i]);
  });
  if (video.length === 0) return null;
  return { inputIndexes: Array.from({ length: Math.max(0, ...used) + 1 }, (_, i) => i), video, audio };
}

// ---- Netz mit dem Schritt speichern --------------------------------------------------------------

// Steht als `filterGraph` in der Konfiguration des Schritts. Maßgeblich bleiben die Argumente: das Netz gilt nur, wenn
// es genau deren Filtertext erzeugt (sonst wurde der Text von Hand geändert und wird neu eingelesen).
export interface SavedFilterGraph {
  graph: FilterGraph;
  positions: Record<string, { x: number; y: number }>;
}

export function savedGraphFor(saved: unknown, filterComplex: string): SavedFilterGraph | null {
  const s = saved as SavedFilterGraph | null | undefined;
  if (!filterComplex || !Array.isArray(s?.graph?.nodes) || !Array.isArray(s.graph.edges)) return null;
  const compiled = compileFilterGraph(s.graph);
  return compiled.ok && compiled.result.filterComplex === filterComplex ? { graph: s.graph, positions: s.positions ?? {} } : null;
}

export function filterComplexOf(args: string[]): string {
  const i = args.indexOf("-filter_complex");
  return i < 0 ? "" : args[i + 1] ?? "";
}

// Setzt eine bearbeitete Kette in vorhandene Argumente ein. `-map [alt]` wird der Reihe nach durch die neuen Ausgänge
// ersetzt (überzählige entfallen, zusätzliche folgen dem letzten); Zuordnungen von Datei-Spuren bleiben.
export function replaceFilterInArgs(args: string[], filterComplex: string, outputLabels: string[]): string[] {
  const out = [...args];
  const at = out.indexOf("-filter_complex");
  const oldText = at < 0 ? "" : out[at + 1] ?? "";
  if (at >= 0) out[at + 1] = filterComplex;
  else {
    // Hinter die letzte Eingabe, sonst an den Anfang.
    const lastInput = out.lastIndexOf("-i");
    out.splice(lastInput < 0 ? 0 : lastInput + 2, 0, "-filter_complex", filterComplex);
  }
  const maps = outputLabels.map((l) => l.includes(":") ? l : `[${l}]`);
  let insertAt = out.indexOf("-filter_complex") + 2;
  let next = 0;
  for (let i = 0; i < out.length - 1; i++) {
    const label = /^\[([^\]]+)\]$/.exec(out[i + 1])?.[1];
    if (out[i] !== "-map" || !label || !oldText.includes(`[${label}]`)) continue;
    if (next < maps.length) {
      out[i + 1] = maps[next++];
      insertAt = i + 2;
      i++;
    } else {
      out.splice(i, 2);
      i--;
    }
  }
  // Ohne jede bisherige Zuordnung und ohne alte Kette: alle Ausgänge zuordnen. Hatte die alte Kette keine
  // `-map`-Argumente auf ihre Ausgänge (ffmpeg wählt selbst), bleibt das so.
  if (next > 0 || !oldText) out.splice(insertAt, 0, ...maps.slice(next).flatMap((m) => ["-map", m]));
  return out;
}

// ---- Eingabedateien ------------------------------------------------------------------------------

// Datei-Spur eines Eingang-Bausteins: "<Datei>[:v|a|s|d[:<Spur>]]", Datei ab 0 in der Reihenfolge der `-i`-Argumente.
export interface InputRef {
  file: number;
  type: "" | "v" | "a" | "s" | "d";
  track: number | null;
}

export function parseInputRef(label: string): InputRef | null {
  const m = /^\s*(\d+)(?::([vVasd])(?::(\d+))?)?\s*$/.exec(label);
  if (!m) return null;
  return { file: Number(m[1]), type: (m[2]?.toLowerCase() ?? "") as InputRef["type"], track: m[3] === undefined ? null : Number(m[3]) };
}

export function formatInputRef(r: InputRef): string {
  return `${r.file}${r.type ? ":" + r.type : ""}${r.type && r.track !== null ? ":" + r.track : ""}`;
}

export interface InputProblem {
  code: "badRef" | "noFile" | "emptyFile";
  label: string;
  file: number;
}

// Jede angesprochene Datei muss als Eingabedatei vorhanden und ausgefüllt sein.
export function inputProblems(graph: FilterGraph, files: string[]): InputProblem[] {
  const out: InputProblem[] = [];
  for (const n of graph.nodes) {
    if (n.kind !== "input") continue;
    const label = n.label?.trim() ?? "";
    const ref = parseInputRef(label);
    if (!ref) out.push({ code: "badRef", label, file: -1 });
    else if (ref.file >= files.length) out.push({ code: "noFile", label, file: ref.file });
    else if (!files[ref.file].trim()) out.push({ code: "emptyFile", label, file: ref.file });
  }
  return out;
}

// Setzt die Dateiliste in vorhandene Argumente ein: `-i`-Werte der Reihe nach ersetzen, zusätzliche hinter der letzten
// Eingabe anfügen, überzählige am Ende entfernen. Optionen vor den einzelnen `-i` bleiben stehen.
export function replaceInputsInArgs(args: string[], files: string[]): string[] {
  const out = [...args];
  let next = 0;
  let end = 0;
  for (let i = 0; i < out.length; i++) {
    if (out[i] !== "-i") continue;
    if (next < files.length) {
      out[i + 1] = files[next++];
      end = i + 2;
      i++;
    } else {
      out.splice(i, 2);
      i--;
    }
  }
  out.splice(end, 0, ...files.slice(next).flatMap((f) => ["-i", f]));
  return out;
}
