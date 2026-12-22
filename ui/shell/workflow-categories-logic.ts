// Pflege der Workflow-Kategorien (rein, testbar): aus den Zeilen des Dialogs die neue Liste und die Umbenennungen.

export interface CategoryRow {
  /** Bisheriger Wert; "" = neu hinzugefügt. */
  value: string;
  /** Neuer Wert; "" = löschen. */
  next: string;
}

export interface CategoryPlan {
  categories: string[];
  /** alt → neu ("" = gelöscht). */
  renames: Record<string, string>;
}

/** Zwei Zeilen mit demselben neuen Namen werden zusammengeführt. */
export function planCategoryChange(rows: readonly CategoryRow[]): CategoryPlan {
  const categories: string[] = [];
  const renames: Record<string, string> = {};
  for (const row of rows) {
    const next = row.next.trim();
    if (next && !categories.includes(next)) categories.push(next);
    if (row.value && row.value !== next) renames[row.value] = next;
  }
  return { categories, renames };
}

/** Gepflegte Liste plus die an Workflows vorkommenden Werte, die noch nicht darin stehen. */
export function allCategories(list: readonly string[], used: readonly (string | undefined)[]): string[] {
  const extra = [...new Set(used.filter((c): c is string => !!c && !list.includes(c)))].sort((a, b) => a.localeCompare(b));
  return [...list, ...extra];
}
