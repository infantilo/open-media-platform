import { assertEquals } from "jsr:@std/assert";
import { type PtpHost, ptpCell } from "./ptp-logic.ts";

const h = (hostId: string, domain: number | null, state: PtpHost["state"]): PtpHost => ({ hostId, host: hostId, domain, state, gmids: [], nodes: 1 });

Deno.test("schlechtester Zustand je Host; ohne PTP-Node keine Aussage", () => {
  const list = [h("", 0, "Locked"), h("", 5, "Unlocked"), h("b", 0, "Disagree"), h("c", null, "NoPtp")];
  assertEquals([ptpCell("", list).state, ptpCell("", list).tone, ptpCell("", list).lines.length], ["Unlocked", "bad", 2]);
  assertEquals(ptpCell("b", list).tone, "warn");
  assertEquals([ptpCell("c", list).state, ptpCell("x", list).tone], ["NoPtp", "idle"]);
});

Deno.test("PTP-Dienst wird mitgegeben, auch ohne Antwort", () => {
  const silent = { ...h("a", null, "NoPtp"), service: { domain: 0, error: "no-answer" as const, synced: false } };
  assertEquals(ptpCell("a", [silent]).service?.error, "no-answer");
  assertEquals(ptpCell("b", [silent]).service, undefined);
});
