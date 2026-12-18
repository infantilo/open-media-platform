import { choosable, currentChoice, profileText, secretValue, type SlotRow } from "./slots-logic.ts";

const row = (over: Partial<SlotRow> = {}): SlotRow => ({
  type: "intercom", kind: "service", providers: [
    { kind: "service", name: "b", running: true, profiles: { deck: 1, basis: 1 } },
    { kind: "service", name: "a", running: false },
    { kind: "module", name: "m", running: true, builtin: true },
  ], binding: { provider: "b", source: "derived" }, ...over,
});

Deno.test("choosable: laufende Dienste und eingebaute Module (nur wenn ein Dienst zur Wahl steht)", () => {
  if (choosable(row()).map((p) => p.name).join() !== "m,b") throw new Error("falsche Auswahl");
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

Deno.test("parseField: je Feldtyp", async () => {
  const { parseField, fieldErrors } = await import("./slots-logic.ts");
  if (parseField({ key: "n", type: "integer" }, "60") !== 60) throw new Error("integer");
  if (parseField({ key: "n", type: "integer" }, " ") !== undefined) throw new Error("leer");
  if (parseField({ key: "b", type: "boolean" }, true) !== true) throw new Error("bool");
  if (parseField({ key: "s", type: "string" }, "a") !== "a") throw new Error("string");
  if (fieldErrors({ fields: { n: "x" } }).n !== "x" || Object.keys(fieldErrors(null)).length !== 0) throw new Error("fieldErrors");
});

Deno.test("secretValue: löschen = null, leer = behalten, sonst der Text", () => {
  if (secretValue("abc", true) !== null) throw new Error("löschen");
  if (secretValue("  ", false) !== undefined) throw new Error("leer behält");
  if (secretValue(" tok ", false) !== "tok") throw new Error("Text");
});
