// Funktionswahl je Event (Dienstvertrag Plätze, orchestrator/internal/modules/mcr/chain.go `ForEvent`): nur gesetzte Funktionen
// überstimmen die globale Einstellung `mcr.slots`.

export type SlotKey = "normalizer" | "converter" | "avdelay" | "splitter" | "matrix";
export const SLOT_KEYS: SlotKey[] = ["normalizer", "converter", "avdelay", "splitter", "matrix"];

/** Welche Arten ein Node dieser Funktion trägt (der Server verlangt für Converter/A/V-Delay mindestens eine). */
const KINDS: Record<SlotKey, { video?: boolean; audio?: boolean }> = {
  normalizer: { video: true, audio: true },
  converter: { video: true, audio: true },
  avdelay: { video: true, audio: true },
  splitter: { audio: true },
  matrix: { audio: true },
};

export type EventSlots = Partial<Record<SlotKey, { nodeType: string; video?: boolean; audio?: boolean }>>;

/** Auswahl (Funktion → Node-Typ, leer = global) → Körper für `slots`; leer = `{}` (löscht die Wahl des Events). */
export function buildEventSlots(choice: Partial<Record<SlotKey, string>>): EventSlots {
  const out: EventSlots = {};
  for (const k of SLOT_KEYS) {
    const t = (choice[k] ?? "").trim();
    if (t) out[k] = { nodeType: t, ...KINDS[k] };
  }
  return out;
}

/** Gespeicherte Wahl → Auswahl je Funktion. */
export function choiceOf(slots: EventSlots | null | undefined): Partial<Record<SlotKey, string>> {
  const out: Partial<Record<SlotKey, string>> = {};
  for (const k of SLOT_KEYS) if (slots?.[k]?.nodeType) out[k] = slots[k]!.nodeType;
  return out;
}
