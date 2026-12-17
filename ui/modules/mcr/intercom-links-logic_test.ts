import { assertEquals } from "jsr:@std/assert";
import { cleanLinks, linkProblem, newLinkId } from "./intercom-links-logic.ts";

Deno.test("Verknüpfungen: nur passende Felder, leere Teilnehmer fallen weg", () => {
  const out = cleanLinks({
    leadMinutes: 0,
    links: [{
      id: "k1",
      channel: { type: "event", name: " Produktion ", channelId: 3, lineId: "x" },
      members: [{ type: "user", name: "  " }, { type: "role", role: "lead" }, { type: "party" }, { type: "party", partyId: 4, mode: "talk" }],
    }],
  });
  assertEquals(out, { links: [{ id: "k1", channel: { type: "event", name: "Produktion" }, members: [{ type: "role", role: "lead", mode: "both" }, { type: "party", partyId: 4, mode: "talk" }] }] });
});

Deno.test("Verknüpfungen: Probleme und freie ID", () => {
  assertEquals(linkProblem({ links: [{ id: "a", channel: { type: "existing" }, members: [] }] }), "mcr.ic.err.channel");
  assertEquals(linkProblem({ links: [{ id: "a", channel: { type: "line", lineId: "l" }, members: [] }] }), "");
  assertEquals(newLinkId(["k1", "k2"]), "k3");
});

Deno.test("refOf: dezimal wird Zahl, sonst Text, leer nichts", async () => {
  const { refOf } = await import("./intercom-links-logic.ts");
  if (refOf("12") !== 12 || refOf("p-1") !== "p-1" || refOf("007") !== "007" || refOf("") !== undefined) throw new Error("refOf");
});
