// Reine Logik der Administration „Plätze und Anbieter“ (testbar ohne DOM).

export interface SlotProv { kind: string; name: string; running: boolean; builtin?: boolean; profiles?: Record<string, number> }
export interface SlotRow {
  type: string; kind: string; label?: Record<string, string>; providers: SlotProv[];
  binding: { provider: string; source: string; inline?: boolean }; warnings?: string[];
}

/** Anbieter eines Dienst-Platzes, die man wählen kann: nur laufende Dienste (das Gateway lehnt andere ab). */
export function choosable(row: SlotRow): SlotProv[] {
  return row.kind === "service" ? row.providers.filter((p) => p.kind === "service" && p.running) : [];
}

/** Wahl der Auswahlliste: gespeicherte Wahl, sonst leer (= automatisch). */
export function currentChoice(row: SlotRow): string {
  return row.binding.source === "configured" ? row.binding.provider : "";
}

/** Profile als Text „basis@1, deck@1“ (stabil sortiert). */
export function profileText(p: SlotProv): string {
  return Object.entries(p.profiles ?? {}).sort(([a], [b]) => a.localeCompare(b)).map(([n, v]) => `${n}@${v}`).join(", ");
}
