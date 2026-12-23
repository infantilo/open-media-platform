import { assertEquals } from "jsr:@std/assert@1";
import { arrangeRank, folderNames, folderSummary, visibleInFolder } from "./folder-logic.ts";

const wf = (id: string, status: string, folder?: string, missingRoles?: string[]) => ({ id, name: id, status, folder, missingRoles });

const all = [wf("a", "stopped"), wf("b", "started", "Studio"), wf("c", "stopped", "Studio"), wf("d", "started", "Test", ["x"])];

Deno.test("folderNames: sortiert, ohne Doppelte", () => {
  assertEquals(folderNames(all), ["Studio", "Test"]);
});

Deno.test("folderSummary: Störung schlägt Lauf und ist in den Zahlen sichtbar", () => {
  const s = folderSummary([...all.slice(1)]);
  assertEquals(s.status, "started");
  assertEquals(s.missingRoles, ["d"]);
  assertEquals(s.counts, { total: 3, running: 2, disturbed: 1, levels: ["disturbed", "running", "stopped"], names: ["d", "b", "c"], states: ["disturbed", "running", "stopped"] });
  assertEquals(folderSummary([wf("e", "failed", "X"), wf("f", "started", "X")]).status, "failed");
  assertEquals(folderSummary([wf("g", "stopped", "X")]).status, "stopped");
});

Deno.test("visibleInFolder: Root zeigt ordnerlose und Ordner, laufende nur auf Wunsch", () => {
  const root = visibleInFolder(all, null, false);
  assertEquals(root.workflows.map((w) => w.id), ["a"]);
  assertEquals(root.folders.map((f) => [f.name, f.members.length]), [["Studio", 2], ["Test", 1]]);
  assertEquals(visibleInFolder(all, null, true).workflows.map((w) => w.id), ["a", "b", "d"]);
  const open = visibleInFolder(all, "Studio", true);
  assertEquals(open.workflows.map((w) => w.id), ["b", "c"]);
  assertEquals(open.folders, []);
});

Deno.test("arrangeRank: Ordner, gestört, laufend, gestoppt", () => {
  const ranks = [arrangeRank(all[0], true), arrangeRank(all[3], false), arrangeRank(all[1], false), arrangeRank(all[0], false)];
  assertEquals(ranks, [0, 1, 2, 4]);
});

Deno.test("visibleInFolder: wahlweise nach einem anderen Schlüssel (Kategorie)", () => {
  const byName = (w: { id: string }) => (w.id > "b" ? "spät" : undefined);
  const root = visibleInFolder(all, null, false, byName);
  assertEquals(root.workflows.map((w) => w.id), ["a", "b"]);
  assertEquals(root.folders.map((f) => [f.name, f.members.length]), [["spät", 2]]);
  assertEquals(folderNames(all, byName), ["spät"]);
});
