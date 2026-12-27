// Reine Logik des Hall-Bedienfelds.

/** Acht Oktavbänder (63 Hz … 8 kHz) aus den drei Reglern tief/mittel/hoch. */
export function rt60Bands(low: number, mid: number, high: number): number[] {
  const mix = (a: number, b: number, t: number) => Math.round((a + (b - a) * t) * 1000) / 1000;
  return [low, low, mix(low, mid, 0.5), mid, mid, mix(mid, high, 0.5), high, high];
}

/** Umkehrung: je Bereich das Mittel zweier Bänder. */
export function rt60Regions(bands: number[]): [number, number, number] {
  const mean = (a: number, b: number) => (bands[a] + bands[b]) / 2;
  return [mean(0, 1), mean(3, 4), mean(6, 7)];
}

/** Datei-ID aus einem Dateinamen: nur `[a-z0-9_-]`, höchstens 64 Zeichen. */
export function fileId(name: string): string {
  const id = name.replace(/\.wav$/i, "").toLowerCase()
    .replaceAll("ä", "ae").replaceAll("ö", "oe").replaceAll("ü", "ue").replaceAll("ß", "ss")
    .replace(/[^a-z0-9_-]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 64);
  return id || "ir";
}

/** Eigene Dateien nach Kategorie gruppiert: Kategorien alphabetisch, ohne Kategorie ("") zuletzt. */
export function byCategory<T extends { category?: string | null }>(items: T[]): [string, T[]][] {
  const groups = new Map<string, T[]>();
  for (const i of items) {
    const c = (i.category ?? "").trim();
    groups.set(c, [...(groups.get(c) ?? []), i]);
  }
  return [...groups].sort(([a], [b]) => (a === "" ? 1 : b === "" ? -1 : a.localeCompare(b)));
}
