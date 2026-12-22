// Gruppen innerhalb eines Workflows (rein, testbar): die Definition speichert sie als flache Liste mit Rollennamen; für
// Anzeige und Änderungen wird daraus der Gruppenbaum aus groups.ts, mit den Rollennamen als Mitgliedern.

import type { GroupTree } from "./groups.ts";

export interface RoleGroup {
  id: string;
  name: string;
  parent?: string;
  roles?: string[];
}

export function toTree(groups: readonly RoleGroup[]): GroupTree {
  const tree: GroupTree = { groups: {} };
  for (const g of groups) {
    tree.groups[g.id] = { id: g.id, label: g.name, parentId: g.parent || null, nodeIds: [...(g.roles ?? [])], groupIds: [] };
  }
  for (const g of groups) if (g.parent) tree.groups[g.parent]?.groupIds.push(g.id);
  return tree;
}

export function fromTree(tree: GroupTree): RoleGroup[] {
  return Object.values(tree.groups).map((g) => ({
    id: g.id,
    name: g.label,
    ...(g.parentId ? { parent: g.parentId } : {}),
    ...(g.nodeIds.length > 0 ? { roles: [...g.nodeIds] } : {}),
  }));
}

/** Umbenennen (`next`) oder Entfernen (`null`) einer Rolle. */
export function renameRoleInGroups(groups: readonly RoleGroup[], old: string, next: string | null): RoleGroup[] {
  return groups.map((g) => ({ ...g, roles: (g.roles ?? []).flatMap((r) => (r !== old ? [r] : next === null ? [] : [next])) }));
}

/** Nimmt unbekannte Rollen heraus und löst leer gewordene Gruppen auf (wie der Server beim Speichern). */
export function pruneGroups(groups: readonly RoleGroup[], roles: ReadonlySet<string>): RoleGroup[] {
  let kept: RoleGroup[] = groups.map((g) => ({ ...g, roles: (g.roles ?? []).filter((r) => roles.has(r)) }));
  for (;;) {
    const parents = new Set(kept.map((g) => g.parent));
    const next = kept.filter((g) => (g.roles?.length ?? 0) > 0 || parents.has(g.id));
    if (next.length === kept.length) return next;
    kept = next;
  }
}

/**
 * Welche Kachel steht in der Ebene `scope` für die Rolle: sie selbst (""), die Untergruppe, in der sie steckt (deren ID),
 * oder keine (null = Rolle liegt außerhalb der geöffneten Gruppe).
 */
export function tileForRole(tree: GroupTree, scope: string | null, role: string): string | null {
  let group = Object.values(tree.groups).find((g) => g.nodeIds.includes(role));
  if ((group?.id ?? null) === scope) return "";
  while (group) {
    if (group.parentId === scope) return group.id;
    group = group.parentId ? tree.groups[group.parentId] : undefined;
  }
  return null;
}
