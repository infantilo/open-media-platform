// Takt für reine Anzeige-Abfragen: ruht, solange der Tab unsichtbar ist (sonst fragt jeder vergessene Tab den
// Orchestrator dauerhaft ab) und holt beim Zurückkommen innerhalb einer Sekunde nach. Das Ergebnis ist eine normale
// Intervall-Kennung für clearInterval. NICHT für Steuerung (Stream Deck, MIDI) oder Ton verwenden.
export function visibleInterval(
  fn: () => unknown,
  ms: number,
  hidden: () => boolean = () => globalThis.document?.hidden === true,
): number {
  let last = Date.now();
  return setInterval(() => {
    if (hidden() || Date.now() - last < ms - 50) return;
    last = Date.now();
    fn();
  }, Math.min(ms, 1000)) as unknown as number;
}
