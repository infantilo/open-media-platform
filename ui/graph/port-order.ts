// Reihenfolge der Ports einer Kachel von oben nach unten: erst Video, dann
// Audio, dann Daten, unbekannte Formate zuletzt. Innerhalb eines Formats nach
// Label mit Zahlenvergleich ("Sender 2" vor "Sender 10").

const FORMAT_RANK: Record<string, number> = {
  "urn:x-nmos:format:video": 0,
  "urn:x-nmos:format:audio": 1,
  "urn:x-nmos:format:data": 2,
};

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: "base" });

export function sortPorts<T extends { format: string; label: string }>(ports: T[]): T[] {
  return [...ports].sort((a, b) =>
    (FORMAT_RANK[a.format] ?? 3) - (FORMAT_RANK[b.format] ?? 3) || collator.compare(a.label, b.label)
  );
}
