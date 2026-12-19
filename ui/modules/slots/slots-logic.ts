// Reine Logik der Administration „Plätze und Anbieter“ (testbar ohne DOM).

export interface SlotProv { kind: string; name: string; running: boolean; builtin?: boolean; profiles?: Record<string, number> }
export interface SettingField { key: string; type: "integer" | "number" | "boolean" | "string"; label?: Record<string, string>; minimum?: number; maximum?: number; enum?: string[]; default?: unknown; format?: string; secret?: boolean }
export interface SlotRow {
  type: string; settings?: SettingField[]; kind: string; label?: Record<string, string>; providers: SlotProv[];
  binding: { provider: string; source: string; inline?: boolean }; warnings?: string[];
}

/** Anbieter eines Dienst-Platzes, die man wählen kann: laufende Dienste, dazu die eingebauten Module, sobald es einen Dienst zur Wahl gibt. */
export function choosable(row: SlotRow): SlotProv[] {
  if (row.kind !== "service") return [];
  const svc = row.providers.filter((p) => p.kind === "service" && p.running);
  return svc.length === 0 ? [] : [...row.providers.filter((p) => p.kind === "module" && p.running), ...svc];
}

/** Wahl der Auswahlliste: gespeicherte Wahl, sonst leer (= automatisch). */
export function currentChoice(row: SlotRow): string {
  return row.binding.source === "configured" ? row.binding.provider : "";
}

/** Profile als Text „basis@1, deck@1“ (stabil sortiert). */
export function profileText(p: SlotProv): string {
  return Object.entries(p.profiles ?? {}).sort(([a], [b]) => a.localeCompare(b)).map(([n, v]) => `${n}@${v}`).join(", ");
}

/** Wert eines Formularfeldes (Text) → Wert nach Feldtyp; `undefined` = leer lassen (Vorgabe gilt). */
export function parseField(f: SettingField, raw: string | boolean): unknown {
  if (f.type === "boolean") return raw === true;
  const s = String(raw).trim();
  if (s === "") return undefined;
  if (f.type === "integer" || f.type === "number") return Number(s);
  return s;
}

/** Geheimnis-Feld (nur schreiben): Löschen → `null`, eingetippt → der Text, leer → `undefined` (das gespeicherte bleibt). */
export function secretValue(typed: string, clear: boolean): string | null | undefined {
  if (clear) return null;
  const s = typed.trim();
  return s === "" ? undefined : s;
}

/** Fehler je Feld aus der Antwort der Plattform (`fields`), sonst leer. */
export function fieldErrors(body: unknown): Record<string, string> {
  const f = (body as { fields?: Record<string, string> } | null)?.fields;
  return f && typeof f === "object" ? f : {};
}
