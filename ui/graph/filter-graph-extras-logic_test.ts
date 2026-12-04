import { assert, assertEquals } from "jsr:@std/assert@1";
import { compileFilterGraph, type GraphNode } from "./filter-graph-logic.ts";
import { compatible, connect, danglingOutput, filterGroup, padType, filterComplexOf, parseFilterComplex, replaceFilterInArgs, savedGraphFor, parseOptionSpec, previewPlan, TEMPLATE_IDS, templateGraph, formatInputRef, inputProblems, parseInputRef, replaceInputsInArgs } from "./filter-graph-extras-logic.ts";

const FILTERS = [
  { name: "scale", io: "V->V" }, { name: "pad", io: "V->V" }, { name: "overlay", io: "VV->V" }, { name: "split", io: "V->N" },
  { name: "loudnorm", io: "A->A" }, { name: "aformat", io: "A->A" }, { name: "amix", io: "N->A" }, { name: "drawtext", io: "V->V" },
];
const node = (filterName: string, filterIO: string): GraphNode => ({ id: filterName, kind: "filter", filterName, filterIO });

function compiled(text: string): string {
  const p = parseFilterComplex(text, FILTERS, "t");
  assert(p.ok, p.ok ? "" : p.error);
  const c = compileFilterGraph(p.graph);
  assert(c.ok, c.ok ? "" : c.error);
  return c.result.filterComplex;
}

Deno.test("Anschlusstypen und Verträglichkeit", () => {
  assertEquals(padType(node("split", "V->N"), "output", 1), "v");
  assertEquals(padType(node("amix", "N->A"), "input", 1), "a");
  assertEquals(padType(node("concat", "N->N"), "input", 0), "?");
  assertEquals(padType({ id: "i", kind: "input", label: "1:a:0" }, "output", 0), "a");
  assert(!compatible("v", "a") && compatible("?", "a"));
  assertEquals(filterGroup("loudnorm", "A->A"), "level");
  assertEquals(filterGroup("irgendwas", "|->V"), "source");
  assertEquals(filterGroup("irgendwas", "A->A"), "audio");
});

Deno.test("connect: Filter-Ausgang nur einmal, Datei-Spur mehrfach", () => {
  const nodes: GraphNode[] = [{ id: "i", kind: "input", label: "0:v" }, node("scale", "V->V"), node("overlay", "VV->V")];
  let g = connect({ nodes, edges: [] }, { id: "1", fromNode: "i", fromPort: 0, toNode: "overlay", toPort: 0 });
  g = connect(g, { id: "2", fromNode: "i", fromPort: 0, toNode: "scale", toPort: 0 });
  assertEquals(g.edges.length, 2);
  g = connect(g, { id: "3", fromNode: "scale", fromPort: 0, toNode: "overlay", toPort: 1 });
  g = connect(g, { id: "4", fromNode: "scale", fromPort: 0, toNode: "overlay", toPort: 0 });
  assertEquals(g.edges.map((e) => e.id), ["2", "4"]);
  assertEquals(danglingOutput(g)?.id, "overlay");
});

Deno.test("Vorlagen lassen sich übersetzen und wieder einlesen", () => {
  for (const id of TEMPLATE_IDS) {
    const g = templateGraph(id, "x");
    assertEquals(danglingOutput(g), null, id);
    const c = compileFilterGraph(g);
    assert(c.ok, id);
    assertEquals(compiled(c.result.filterComplex), c.result.filterComplex, id);
  }
});

Deno.test("Text einlesen: Ketten, Labels, Anführungszeichen, positionelle Werte", () => {
  assertEquals(compiled("scale=1280:720,pad=w=1280:h=720"), "[0:v]scale=1280:720[s0];[s0]pad=w=1280:h=720[s1]");
  assertEquals(compiled("[1:v]scale=200:-1[logo];[0:v][logo]overlay=x=10:y=10[out]"), "[1:v]scale=200:-1[s0];[0:v][s0]overlay=x=10:y=10[s1]");
  assertEquals(parseOptionSpec("text='a, b: c':x=1"), { text: "a, b: c", x: "1" });
  assertEquals(compiled("[0:a][1:a]amix=inputs=2"), "[0:a][1:a]amix=inputs=2[s0]");
  const p = parseFilterComplex("split=3[a][b][c]", FILTERS, "t");
  assert(p.ok);
  assertEquals(p.graph.nodes.filter((n) => n.kind === "output").map((n) => n.label), ["a", "b", "c"]);
});

Deno.test("Text einlesen: Fehler werden benannt", () => {
  for (const text of ["", "gibtsnicht=1", "[fehlt]scale=1:1", "[0:v]scale[a];[0:v]scale[a]"]) {
    assertEquals(parseFilterComplex(text, FILTERS, "t").ok, false, text);
  }
});

Deno.test("previewPlan: Eingaben und Bild-/Ton-Ausgänge", () => {
  const plan = (id: Parameters<typeof templateGraph>[0]) => {
    const g = templateGraph(id, "p");
    const c = compileFilterGraph(g);
    assert(c.ok);
    return previewPlan(g, c.result.outputLabels);
  };
  assertEquals(plan("logo")?.inputIndexes, [0, 1]);
  assertEquals(plan("ladder")?.video.length, 3);
  assertEquals(plan("loudness"), null);
});

Deno.test("gespeichertes Netz gilt nur zum passenden Text", () => {
  const graph = templateGraph("logo", "s");
  const c = compileFilterGraph(graph);
  assert(c.ok);
  const saved = JSON.parse(JSON.stringify({ graph, positions: { a: { x: 1, y: 2 } } }));
  assertEquals(savedGraphFor(saved, c.result.filterComplex)?.positions, { a: { x: 1, y: 2 } });
  assertEquals(savedGraphFor(saved, c.result.filterComplex + "x"), null);
  assertEquals(savedGraphFor(undefined, "a"), null);
  assertEquals(savedGraphFor({ graph: {} }, "a"), null);
});

Deno.test("replaceFilterInArgs: Zuordnungen folgen den neuen Ausgängen", () => {
  const args = ["-y", "-i", "a", "-filter_complex", "[0:v]split=2[x][y]", "-map", "[x]", "-c:v:0", "h264", "-map", "[y]", "-map", "0:a?", "o"];
  assertEquals(filterComplexOf(args), "[0:v]split=2[x][y]");
  assertEquals(replaceFilterInArgs(args, "F", ["s0"]), ["-y", "-i", "a", "-filter_complex", "F", "-map", "[s0]", "-c:v:0", "h264", "-map", "0:a?", "o"]);
  assertEquals(replaceFilterInArgs(args, "F", ["s0", "s1", "s2"]).slice(5, 13), ["-map", "[s0]", "-c:v:0", "h264", "-map", "[s1]", "-map", "[s2]"]);
  assertEquals(replaceFilterInArgs(["-i", "a", "o"], "F", ["s0"]), ["-i", "a", "-filter_complex", "F", "-map", "[s0]", "o"]);
  // ohne -map (ffmpeg wählt selbst) bleibt es dabei
  assertEquals(replaceFilterInArgs(["-i", "a", "-filter_complex", "hflip", "o"], "F", ["s0"]), ["-i", "a", "-filter_complex", "F", "o"]);
});

Deno.test("Datei-Spuren: lesen, schreiben und fehlende Dateien melden", () => {
  assertEquals(formatInputRef(parseInputRef("1:a:2")!), "1:a:2");
  assertEquals(formatInputRef(parseInputRef("2")!), "2");
  assertEquals(parseInputRef("datei"), null);
  const graph = { nodes: ["0:v", "1:v", "2:a", "x"].map((label, i) => ({ id: String(i), kind: "input" as const, label })), edges: [] };
  assertEquals(inputProblems(graph, ["a.mxf", ""]).map((p) => p.code), ["emptyFile", "noFile", "badRef"]);
});

Deno.test("Eingaben in Argumente einsetzen: ersetzen, anfügen, entfernen", () => {
  assertEquals(replaceInputsInArgs(["-y", "-ss", "1", "-i", "a", "-c", "copy", "o"], ["x", "${input.logo}"]), ["-y", "-ss", "1", "-i", "x", "-i", "${input.logo}", "-c", "copy", "o"]);
  assertEquals(replaceInputsInArgs(["-i", "a", "-i", "b", "o"], ["a"]), ["-i", "a", "o"]);
});
