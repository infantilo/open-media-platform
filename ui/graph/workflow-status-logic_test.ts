import { assertEquals } from "jsr:@std/assert";
import { workflowLevel, workflowLook } from "./workflow-status-logic.ts";

Deno.test("Workflow-Zustand → Darstellungsstufe", () => {
  assertEquals(workflowLevel("started"), "running");
  assertEquals(workflowLevel("started", ["Mixer"]), "disturbed");
  assertEquals(workflowLevel("failed"), "failed");
  assertEquals(workflowLevel("failed", ["Mixer"]), "failed");
  for (const s of ["starting", "stopping", "pausing"]) assertEquals(workflowLevel(s), "busy");
  assertEquals(workflowLevel("paused"), "paused");
  assertEquals(workflowLevel("stopped"), "stopped");
  assertEquals(workflowLevel("stopped", ["Mixer"]), "stopped");
  assertEquals(workflowLevel("etwas-neues"), "stopped");
});

Deno.test("laufend und fehlerhaft sind deutlich stärker gezeichnet als gestoppt", () => {
  const stopped = workflowLook("stopped");
  for (const look of [workflowLook("started"), workflowLook("failed"), workflowLook("started", ["x"])]) {
    if (look.strokeWidth <= stopped.strokeWidth || !look.glow) throw new Error(`${look.level} nicht hervorgehoben`);
  }
  assertEquals(workflowLook("failed").blink, true);
  assertEquals(workflowLook("started").blink, false);
});
