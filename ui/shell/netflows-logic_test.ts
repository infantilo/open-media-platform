import { assertEquals } from "jsr:@std/assert";
import { filterFlows, flowLevel, type MediaFlow, ptpProblemsFirst } from "./netflows-logic.ts";
import type { PtpHost } from "./ptp-logic.ts";

const f = (id: string, path: string, state: MediaFlow["state"], to: string): MediaFlow => ({ id, path, state, to, from: "Q", fromPort: "", toPort: "", toNodeId: "", fromHost: "", toHost: "", message: "", since: "" });

Deno.test("Filter nach Weg, Zustand und Text", () => {
  const all = [f("1", "mxl", "ok", "Mischer"), f("2", "rtp", "bad", "Gateway")];
  assertEquals(filterFlows(all, "", "").length, 2);
  assertEquals(filterFlows(all, "rtp", "").map((x) => x.id), ["2"]);
  assertEquals(filterFlows(all, "", "ok", "misch").map((x) => x.id), ["1"]);
});

Deno.test("keine Messung ist nie gesund; PTP-Probleme zuerst", () => {
  assertEquals(flowLevel("unmeasured"), null);
  const h = (host: string, state: PtpHost["state"]): PtpHost => ({ hostId: host, host, state, domain: 0, gmids: [], nodes: 1 });
  assertEquals(ptpProblemsFirst([h("a", "Locked"), h("b", "NoPtp"), h("c", "Unlocked")]).map((x) => x.host), ["c", "a"]);
});
