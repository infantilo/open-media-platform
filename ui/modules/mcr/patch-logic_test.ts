import { addOutput, addSource, fromNormalize, isRouted, removeSource, setChannels, setOffset, straight, swap, toggle, toNormalize, updateSource, videoWaitFrames } from "./patch-logic.ts";

function eq(a: unknown, b: unknown) {
  if (JSON.stringify(a) !== JSON.stringify(b)) throw new Error(`${JSON.stringify(a)} != ${JSON.stringify(b)}`);
}

Deno.test("Vorgabe: Programm 1:1, weitere Quelle bekommt gleichnamigen Eingang, Entfernen räumt auf", () => {
  let p = fromNormalize({}, 8);
  eq([p.inputs[0].channels.length, p.outputs[0].name, p.routes.length], [8, "PGM", 2]);
  p = addSource(p, "Kommentar")!;
  eq([p.sources[0].id, p.inputs[1].name, addSource(p, "Kommentar"), addSource(p, " ")], ["q1", "Kommentar", null, null]);
  p = toggle(addOutput(p, "Komm", 1)!, "out2", 1, p.inputs[1].id, 2);
  if (!isRouted(p, "out2", 1, p.inputs[1].id, 2)) throw new Error("Kreuzpunkt fehlt");
  p = updateSource(p, "q1", { name: "Reporter" })!;
  eq([p.inputs[1].name, updateSource(p, "q1", { name: "Programm" })], ["Reporter", null]);
  p = removeSource({ ...p, videoSource: "q1" }, "q1");
  eq([p.inputs.length, p.routes.length, p.videoSource], [1, 2, ""]);
});

Deno.test("Auskreuzen, 1:1, Kanalzahl kürzen, Versatz und Bildverzögerung", () => {
  let p = fromNormalize({}, 4);
  p = swap(p, "out1");
  eq(p.routes.map((r) => [r.ch, r.inCh]), [[2, 1], [1, 2]]);
  p = straight(p, "out1", "main");
  eq(p.routes.map((r) => [r.ch, r.inCh]), [[1, 1], [2, 2]]);
  p = setChannels(p, "inputs", "main", 1);
  eq(p.routes.length, 1);
  eq(videoWaitFrames(p, 40), 0);
  p = setOffset(p, "out1", -50);
  eq([videoWaitFrames(p, 40), p.outputs[0].offsetMs], [2, -50]);
  eq("offsetMs" in setOffset(p, "out1", 0).outputs[0], false);
});

Deno.test("Schreiben und Lesen verlieren nichts, Tonteiler wird ersetzt", () => {
  let p = addSource(fromNormalize({}, 2), "B")!;
  p = { ...updateSource(p, "q1", { baseOffsetMs: 20, kind: "srt", transport: { uri: "srt://x" } })!, videoSource: "q1" };
  const nz = toNormalize(p, { mode: "auto", audioSplit: { mode: "pairs" } });
  eq(["audioSplit" in nz, nz.mode, nz.videoSource], [false, "auto", "q1"]);
  eq(fromNormalize(nz, 2), p);
});
