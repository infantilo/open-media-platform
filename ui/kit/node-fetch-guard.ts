// Schutz gegen hängende Nodes (Fund 2026-12-03): Panels fragen Parameter in festem Takt ab, ohne auf die vorige Runde zu
// warten. Antwortet ein Node nicht, stauten sich Tausende Anfragen im Tab, bis er nicht mehr reagierte. Deshalb zentral
// für alle Lese-Abfragen eines Nodes (`params`, `descriptor`):
//   1. Läuft dieselbe Abfrage schon, bekommt der Aufrufer deren Antwort statt einer neuen Anfrage.
//   2. Je Node gehen höchstens `PER_NODE` Anfragen gleichzeitig raus; die übrigen Verbindungen des Browsers bleiben frei.
// Jede schreibende Anfrage an den Node beendet das Zusammenlegen (danach nie eine ältere Antwort).

export const PER_NODE = 3;

const NODE_URL = /\/api\/v1\/nodes\/([^/?#]+)\//;
const READ_URL = /\/api\/v1\/nodes\/[^/?#]+\/(params(\/|$|\?)|descriptor($|\?))/;

type Fetch = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

export function guardNodeFetch(inner: Fetch): Fetch {
  const inFlight = new Map<string, Promise<Response>>();
  const lanes = new Map<string, { busy: number; waiting: (() => void)[] }>();

  async function queued(node: string, run: () => Promise<Response>): Promise<Response> {
    let lane = lanes.get(node);
    if (!lane) lanes.set(node, lane = { busy: 0, waiting: [] });
    if (lane.busy >= PER_NODE) await new Promise<void>((go) => lane.waiting.push(go));
    else lane.busy++;
    try {
      return await run();
    } finally {
      const next = lane.waiting.shift();
      if (next) next(); // Platz direkt weitergeben
      else if (--lane.busy === 0) lanes.delete(node);
    }
  }

  return (input, init) => {
    const url = typeof input === "string" ? input : input instanceof URL ? input.href : null;
    const node = url?.match(NODE_URL)?.[1];
    if (url === null || !node) return inner(input, init);
    const method = (init?.method ?? "GET").toUpperCase();
    if (method !== "GET") {
      for (const key of inFlight.keys()) if (key.match(NODE_URL)?.[1] === node) inFlight.delete(key);
      return inner(input, init);
    }
    // Mit Abbruchsignal gehört die Anfrage allein ihrem Aufrufer.
    if (!READ_URL.test(url) || init?.signal) return inner(input, init);
    const key = `${url}\n${JSON.stringify([...new Headers(init?.headers)])}`;
    let shared = inFlight.get(key);
    if (!shared) {
      const request = queued(node, () => inner(input, init));
      inFlight.set(key, shared = request);
      const done = () => {
        if (inFlight.get(key) === request) inFlight.delete(key);
      };
      request.then(done, done);
    }
    return shared.then((res) => res.clone());
  };
}

/** Einmal je Fenster installieren. */
export function installNodeFetchGuard(): void {
  const w = globalThis as unknown as { fetch: Fetch; ompNodeFetchGuard?: boolean };
  if (w.ompNodeFetchGuard || typeof document === "undefined") return;
  w.ompNodeFetchGuard = true;
  w.fetch = guardNodeFetch(w.fetch.bind(globalThis));
}
