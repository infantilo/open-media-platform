import { assertEquals } from "jsr:@std/assert@1";
import { sortPorts } from "./port-order.ts";

Deno.test("sortPorts: Video, Audio, Daten; Nummern numerisch", () => {
  const p = (kind: string, label: string) => ({ format: `urn:x-nmos:format:${kind}`, label });
  const sorted = sortPorts([p("data", "D 1"), p("audio", "A 10"), p("video", "V 2"), p("audio", "A 2"), p("video", "V 1")]);
  assertEquals(sorted.map((x) => x.label), ["V 1", "V 2", "A 2", "A 10", "D 1"]);
});
