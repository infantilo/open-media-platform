import { assertEquals } from "jsr:@std/assert@1";
import { operationLine } from "./workflow-operation-logic.ts";

const tr = (k: string, p?: Record<string, string>) => k + (p ? JSON.stringify(p) : "");

Deno.test("operationLine: laufend mit Schritt, gelungen ohne Zeile, Ursache nicht doppelt", () => {
  const steps = [{ name: "Zustand sichern", at: "" }];
  assertEquals(operationLine(undefined, "", tr), null);
  assertEquals(operationLine({ kind: "stop", state: "done", steps }, "", tr), null);
  assertEquals(operationLine({ kind: "stop", state: "running", steps }, "", tr)?.failed, false);
  assertEquals(operationLine({ kind: "start", state: "failed", steps, error: "x" }, "x", tr)?.text.endsWith("}"), true);
  assertEquals(operationLine({ kind: "start", state: "interrupted", steps, error: "y" }, "", tr)?.text.endsWith(" y"), true);
});
