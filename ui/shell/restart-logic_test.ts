import { assertEquals } from "jsr:@std/assert@1";
import { canSubmit, needsAccept, type RestartPlan } from "./restart-logic.ts";

const host: RestartPlan = { target: "host", id: "h", needsAccept: false, notes: [], modes: ["agent"] };

Deno.test("Host: nur erlaubte Art, Reste aus früherem Lauf verlangen Bestätigung", () => {
  assertEquals(canSubmit(host, undefined, false, "agent"), true);
  assertEquals(canSubmit(host, undefined, true, "reboot"), false);
  const blocked = { hostId: "h", mode: "agent", state: "blocked" as const };
  assertEquals(needsAccept(host, blocked), true);
  assertEquals(canSubmit(host, blocked, false, "agent"), false);
  assertEquals(canSubmit(host, blocked, true, "agent"), true);
});

Deno.test("Orchestrator mit Unterbrechung nur mit Haken, gesperrt nie", () => {
  const single: RestartPlan = { target: "orchestrator", id: "a", needsAccept: true, notes: [] };
  assertEquals(canSubmit(single, undefined, false, ""), false);
  assertEquals(canSubmit(single, undefined, true, ""), true);
  assertEquals(canSubmit({ ...single, blocked: "noSupervisor" }, undefined, true, ""), false);
});
