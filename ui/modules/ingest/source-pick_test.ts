import { assertEquals } from "jsr:@std/assert@1";
import { buildSourceTree, filterTree } from "../../kit/source-selector-logic.ts";
import { pickOptions } from "./source-pick.ts";

const texts = { offline: "offline", allStreams: "alle Ströme" };
const v = { id: "v", label: "video", format: "urn:x-nmos:format:video" };
const a = { id: "a", label: "audio", format: "urn:x-nmos:format:audio" };
const sources = [
  { instanceId: "i1", nodeId: "n1", nodeLabel: "Kamera 1", online: true, senders: [v, a] },
  { instanceId: "i2", nodeId: "n2", nodeLabel: "Mischer", online: false, senders: [v, a, { ...a, label: "n-1" }] },
];
const catalog = [{ id: "s", label: "x", nodeId: "n2", workflowId: "w1", workflowName: "Regieplatz 1" }];

Deno.test("Aufnahme-Quellen: Schlüssel wie bisher, je Sender erst ab drei Sendern", () => {
  assertEquals(pickOptions(sources, catalog, texts, true).map((o) => o.key), ["i1|", "i2|", "i2|video", "i2|audio", "i2|n-1"]);
  assertEquals(pickOptions(sources, catalog, texts, false).map((o) => o.key), ["i1|", "i2|"]);
  assertEquals(pickOptions(sources, catalog, texts, true)[4].label, "Mischer · n-1");
});

Deno.test("Aufnahme-Quellen: nach Workflow gruppiert und über Workflow-Namen durchsuchbar", () => {
  const tree = buildSourceTree(pickOptions(sources, catalog, texts, true).map((o) => o.entry));
  assertEquals(tree.map((s) => s.id), ["sec:other", "sec:unassigned"]);
  assertEquals(filterTree(tree, "regieplatz").map((s) => s.id), ["sec:other"]);
});
