// ST 2022-7 je Weg (UMSETZUNG.md Kapitel 115.5): aus den redundancy.*-Parametern eines Nodes die Anzeige bilden.

export type Essence = "video" | "audio" | "anc";
export const ESSENCES: Essence[] = ["video", "audio", "anc"];
export const FIELDS = ["state", "diffDelayUs", "ssrcMismatch", "legA.up", "legA.packets", "legA.lost", "legB.up", "legB.packets", "legB.lost"];

export interface LegView {
  up: boolean | null;
  lost: number | null;
  /** Pakete je Sekunde seit der vorigen Abfrage; null = noch nicht bestimmbar. */
  rate: number | null;
  packets: number | null;
}
export interface EssenceView {
  essence: Essence;
  state: string;
  tone: "ok" | "warn" | "bad" | "idle";
  delayMs: string;
  ssrcMismatch: boolean;
  legs: [LegView, LegView];
}

/** Essenzen, für die der Node einen zweiten Weg eingerichtet hat. */
export function redundantEssences(paramNames: string[]): Essence[] {
  return ESSENCES.filter((e) => paramNames.includes(`redundancy.${e}.legA.up`));
}

export function stateTone(state: string): EssenceView["tone"] {
  if (state === "Protected") return "ok";
  if (state === "Degraded" || state === "SingleA" || state === "SingleB") return "warn";
  if (state === "Down") return "bad";
  return "idle";
}

const num = (v: unknown): number | null => (typeof v === "number" ? v : null);

export function essenceView(essence: Essence, values: Record<string, unknown>, previous?: EssenceView, seconds = 0): EssenceView {
  const v = (f: string) => values[`redundancy.${essence}.${f}`];
  const leg = (i: 0 | 1): LegView => {
    const name = i === 0 ? "legA" : "legB";
    const packets = num(v(`${name}.packets`));
    const before = previous?.legs[i].packets ?? null;
    const rate = packets !== null && before !== null && seconds > 0 && packets >= before ? Math.round((packets - before) / seconds) : null;
    const up = v(`${name}.up`);
    return { up: typeof up === "boolean" ? up : null, lost: num(v(`${name}.lost`)), rate, packets };
  };
  const state = String(v("state") ?? "Unknown");
  const delay = num(v("diffDelayUs"));
  return {
    essence,
    state,
    tone: stateTone(state),
    delayMs: delay === null ? "–" : (delay / 1000).toFixed(1),
    ssrcMismatch: v("ssrcMismatch") === true,
    legs: [leg(0), leg(1)],
  };
}
