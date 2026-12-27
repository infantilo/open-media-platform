import { assert, assertEquals } from "jsr:@std/assert@1";
import { fmtBytes, newRule, sameRule, splitList } from "./logic.ts";
import { messages } from "./messages.ts";

Deno.test("splitList und fmtBytes", () => {
  assertEquals(splitList(" a, ,b "), ["a", "b"]);
  assertEquals(fmtBytes(0), "0 B");
  assertEquals(fmtBytes(1536), "1.5 KB");
});

Deno.test("sameRule ignoriert leere Werte und Reihenfolge", () => {
  const a = newRule();
  const b = { ...newRule(), spec: { ...newRule().spec, folder: "", include: [] } };
  assert(sameRule(a, b));
  assert(!sameRule(a, { ...a, name: "x" }));
});

Deno.test("Texte in beiden Sprachen", () => {
  assertEquals(Object.keys(messages.de).sort(), Object.keys(messages.en).sort());
});
