import { assertEquals } from "jsr:@std/assert";
import { contractLevel } from "./node-contract-logic.ts";

Deno.test("contractLevel: ohne Angabe und bei fremder Hauptversion Basis", () => {
  assertEquals(contractLevel({}), "basic");
  assertEquals(contractLevel({ contractVersion: "2.0", capabilities: ["params", "readiness", "state"] }), "basic");
  assertEquals(contractLevel({ contractVersion: "1.0", capabilities: ["params", "readiness"] }), "controlled");
  assertEquals(contractLevel({ contractVersion: "1.3", capabilities: ["params", "readiness", "state", "neu"] }), "stateful");
});
