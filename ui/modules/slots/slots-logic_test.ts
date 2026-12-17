import { choosable, currentChoice, profileText, type SlotRow } from "./slots-logic.ts";

const row = (over: Partial<SlotRow> = {}): SlotRow => ({
  type: "intercom", kind: "service", providers: [
    { kind: "service", name: "b", running: true, profiles: { deck: 1, basis: 1 } },
    { kind: "service", name: "a", running: false },
    { kind: "module", name: "m", running: true, builtin: true },
  ], binding: { provider: "b", source: "derived" }, ...over,
});

Deno.test("choosable: nur laufende Dienste eines Dienst-Platzes", () => {
  if (choosable(row()).map((p) => p.name).join() !== "b") throw new Error("falsche Auswahl");
  if (choosable(row({ kind: "node" })).length !== 0) throw new Error("Node-Plätze sind nicht wählbar");
});

Deno.test("currentChoice: nur eine gespeicherte Wahl gilt als Auswahl", () => {
  if (currentChoice(row()) !== "") throw new Error("abgeleitet ist keine Wahl");
  if (currentChoice(row({ binding: { provider: "b", source: "configured" } })) !== "b") throw new Error("gewählt");
});

Deno.test("profileText: sortiert", () => {
  if (profileText(row().providers[0]!) !== "basis@1, deck@1") throw new Error(profileText(row().providers[0]!));
  if (profileText(row().providers[1]!) !== "") throw new Error("leer");
});
