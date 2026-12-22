import { assertEquals } from "jsr:@std/assert@1";
import { createGroup, dissolveGroup, flattenMembers, topLevelItems } from "./groups.ts";
import { fromTree, pruneGroups, renameRoleInGroups, tileForRole, toTree } from "./workflow-groups-logic.ts";

const groups = [{ id: "a", name: "Außen", roles: ["mixer"] }, { id: "i", name: "Innen", parent: "a", roles: ["cam1", "cam2"] }];
const roles = ["mixer", "cam1", "cam2", "viewer"];

Deno.test("toTree/fromTree: verlustfrei, Ebenen wie im Root", () => {
  const tree = toTree(groups);
  assertEquals(fromTree(tree), groups);
  assertEquals(topLevelItems(tree, null, roles), { nodeIds: ["viewer"], groupIds: ["a"] });
  assertEquals(topLevelItems(tree, "a", roles), { nodeIds: ["mixer"], groupIds: ["i"] });
  assertEquals(flattenMembers(tree, "a").sort(), ["cam1", "cam2", "mixer"]);
});

Deno.test("Gruppe in offener Gruppe anlegen und wieder auflösen", () => {
  let tree = createGroup(toTree(groups), "n", "Neu", "i", ["cam1", "cam2"], []);
  assertEquals(topLevelItems(tree, "i", roles), { nodeIds: [], groupIds: ["n"] });
  tree = dissolveGroup(tree, "n");
  assertEquals(topLevelItems(tree, "i", roles), { nodeIds: ["cam1", "cam2"], groupIds: [] });
});

Deno.test("tileForRole: eigene Kachel, Untergruppe oder außerhalb", () => {
  const tree = toTree(groups);
  assertEquals(tileForRole(tree, null, "viewer"), "");
  assertEquals(tileForRole(tree, null, "cam1"), "a");
  assertEquals(tileForRole(tree, "a", "cam1"), "i");
  assertEquals(tileForRole(tree, "a", "mixer"), "");
  assertEquals(tileForRole(tree, "a", "viewer"), null);
  assertEquals(tileForRole(tree, "i", "mixer"), null);
});

Deno.test("renameRoleInGroups und pruneGroups", () => {
  assertEquals(renameRoleInGroups(groups, "cam1", "links")[1].roles, ["links", "cam2"]);
  assertEquals(renameRoleInGroups(groups, "mixer", null)[0].roles, []);
  assertEquals(pruneGroups(groups, new Set(["cam1"])).map((g) => [g.id, g.roles]), [["a", []], ["i", ["cam1"]]]);
  assertEquals(pruneGroups(groups, new Set(["mixer"])).map((g) => g.id), ["a"]);
  assertEquals(pruneGroups(groups, new Set()), []);
});
