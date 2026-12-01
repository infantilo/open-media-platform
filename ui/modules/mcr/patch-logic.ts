// Reine Logik des Patch-Editors (Kap. 113.4): Quellen, Ton-Matrix und Versatz einer Leitung, wie sie in `normalize`
// stehen (`sources`, `audioMatrix`, `videoSource`). Alle Funktionen liefern einen neuen Stand; kein DOM.

export interface PatchSource { id: string; name: string; kind?: string; transport?: Record<string, unknown>; baseOffsetMs?: number }
export interface Channel { label: string; symbol?: string }
export interface Port { id: string; name: string; channels: (Channel | string)[]; offsetMs?: number; delayMs?: number }
export interface Route { out: string; ch: number; in: string; inCh: number; gainDb?: number }
export interface Patch { sources: PatchSource[]; inputs: Port[]; outputs: Port[]; routes: Route[]; videoSource: string }

export const MAX_SOURCES = 8;
export const MAX_OUTPUTS = 32;
export const MAX_CHANNELS = 16; // im Editor; der Node kann mehr (dann JSON-Eingabe)

const numbered = (n: number) => Array.from({ length: n }, (_, i) => String(i + 1));

/** Liest den Stand aus `normalize`; ohne Matrix: Hauptquelle mit `houseChannels` Kanälen, ein Ausgang „PGM“ 1:1 (Stereo). */
export function fromNormalize(nz: Record<string, unknown>, houseChannels = 2): Patch {
  const m = nz.audioMatrix as { inputs?: Port[]; outputs?: Port[]; routes?: Route[] } | undefined;
  const sources = structuredClone((nz.sources as PatchSource[] | undefined) ?? []);
  const videoSource = (nz.videoSource as string | undefined) ?? "";
  if (m?.inputs?.length && m.outputs?.length) {
    return { sources, videoSource, ...structuredClone({ inputs: m.inputs, outputs: m.outputs, routes: m.routes ?? [] }) };
  }
  const n = Math.max(1, Math.min(MAX_CHANNELS, houseChannels));
  const out = Math.min(2, n);
  let p: Patch = {
    sources: [], videoSource, inputs: [{ id: "main", name: "Programm", channels: numbered(n) }],
    outputs: [{ id: "out1", name: "PGM", channels: numbered(out) }], routes: Array.from({ length: out }, (_, i) => ({ out: "out1", ch: i + 1, in: "main", inCh: i + 1 })),
  };
  for (const s of sources) p = addSourceInput(p, s);
  return p;
}

const inputIdOf = (sourceId: string) => `src-${sourceId}`;

function addSourceInput(p: Patch, s: PatchSource): Patch {
  const have = p.inputs.some((i, n) => n > 0 && i.name === s.name);
  return { ...p, sources: [...p.sources, s], inputs: have ? p.inputs : [...p.inputs, { id: inputIdOf(s.id), name: s.name, channels: numbered(2) }] };
}

/** Fortlaufende Kennung, die noch frei ist. */
function freeId(prefix: string, used: string[]): string {
  let n = 1;
  while (used.includes(`${prefix}${n}`)) n++;
  return `${prefix}${n}`;
}

export function addSource(p: Patch, name: string): Patch | null {
  const n = name.trim();
  if (!n || p.sources.length >= MAX_SOURCES || p.inputs.some((i) => i.name === n)) return null;
  return addSourceInput(p, { id: freeId("q", p.sources.map((s) => s.id)), name: n });
}

export function removeSource(p: Patch, id: string): Patch {
  const s = p.sources.find((x) => x.id === id);
  if (!s) return p;
  const gone = new Set(p.inputs.filter((i, n) => n > 0 && i.name === s.name).map((i) => i.id));
  return {
    ...p, sources: p.sources.filter((x) => x.id !== id), inputs: p.inputs.filter((i) => !gone.has(i.id)),
    routes: p.routes.filter((r) => !gone.has(r.in)), videoSource: p.videoSource === id ? "" : p.videoSource,
  };
}

export function updateSource(p: Patch, id: string, change: Partial<PatchSource>): Patch | null {
  const old = p.sources.find((x) => x.id === id);
  if (!old) return p;
  const name = change.name?.trim();
  if (name !== undefined && (!name || p.inputs.some((i) => i.name === name && name !== old.name))) return null;
  return {
    ...p,
    sources: p.sources.map((s) => (s.id === id ? { ...s, ...change, ...(name ? { name } : {}) } : s)),
    inputs: name ? p.inputs.map((i, n) => (n > 0 && i.name === old.name ? { ...i, name } : i)) : p.inputs,
  };
}

export function setChannels(p: Patch, side: "inputs" | "outputs", portId: string, count: number): Patch {
  const n = Math.max(1, Math.min(MAX_CHANNELS, Math.floor(count) || 1));
  const resize = (c: Port["channels"]) => (n <= c.length ? c.slice(0, n) : [...c, ...numbered(n).slice(c.length)]);
  const key = side === "inputs" ? "inCh" : "ch";
  const portKey = side === "inputs" ? "in" : "out";
  return {
    ...p, [side]: p[side].map((x) => (x.id === portId ? { ...x, channels: resize(x.channels) } : x)),
    routes: p.routes.filter((r) => r[portKey] !== portId || r[key] <= n),
  };
}

export function isRouted(p: Patch, out: string, ch: number, input: string, inCh: number): boolean {
  return p.routes.some((r) => r.out === out && r.ch === ch && r.in === input && r.inCh === inCh);
}

export function toggle(p: Patch, out: string, ch: number, input: string, inCh: number): Patch {
  return isRouted(p, out, ch, input, inCh)
    ? { ...p, routes: p.routes.filter((r) => !(r.out === out && r.ch === ch && r.in === input && r.inCh === inCh)) }
    : { ...p, routes: [...p.routes, { out, ch, in: input, inCh }] };
}

export function addOutput(p: Patch, name: string, channels = 2): Patch | null {
  const n = name.trim();
  if (!n || p.outputs.length >= MAX_OUTPUTS || p.outputs.some((o) => o.name === n)) return null;
  return { ...p, outputs: [...p.outputs, { id: freeId("out", p.outputs.map((o) => o.id)), name: n, channels: numbered(Math.max(1, Math.min(MAX_CHANNELS, channels))) }] };
}

export function removeOutput(p: Patch, id: string): Patch {
  return p.outputs.length <= 1 ? p : { ...p, outputs: p.outputs.filter((o) => o.id !== id), routes: p.routes.filter((r) => r.out !== id) };
}

export function setOffset(p: Patch, id: string, ms: number): Patch {
  return {
    ...p,
    outputs: p.outputs.map((o) => {
      if (o.id !== id) return o;
      const { offsetMs: _old, ...rest } = o;
      return Number.isFinite(ms) && ms !== 0 ? { ...rest, offsetMs: ms } : rest;
    }),
  };
}

/** Eingang 1:1 auf den Ausgang legen (Kanal 1 → 1, …); vorherige Kreuzpunkte des Ausgangs entfallen. */
export function straight(p: Patch, out: string, input: string): Patch {
  const o = p.outputs.find((x) => x.id === out), i = p.inputs.find((x) => x.id === input);
  if (!o || !i) return p;
  const n = Math.min(o.channels.length, i.channels.length);
  return { ...p, routes: [...p.routes.filter((r) => r.out !== out), ...Array.from({ length: n }, (_, k) => ({ out, ch: k + 1, in: input, inCh: k + 1 }))] };
}

/** Kanäle 1 und 2 eines Ausgangs vertauschen („auskreuzen“). */
export function swap(p: Patch, out: string): Patch {
  return { ...p, routes: p.routes.map((r) => (r.out !== out || r.ch > 2 ? r : { ...r, ch: 3 - r.ch })) };
}

/** Wie der Orchestrator (`ApplySkew`): so viele Bilder muss das Bild warten. `frameMs` z. B. 40 bei 25 Bildern/s. */
export function videoWaitFrames(p: Patch, frameMs: number): number {
  let lowest = 0;
  for (const o of p.outputs) {
    const first = p.routes.find((r) => r.out === o.id);
    const input = p.inputs.find((i) => i.id === first?.in);
    const base = p.sources.find((s) => s.name === input?.name)?.baseOffsetMs ?? 0;
    lowest = Math.min(lowest, base + (o.offsetMs ?? 0) + (o.delayMs ?? 0));
  }
  return lowest < 0 && frameMs > 0 ? Math.ceil(-lowest / frameMs - 1e-9) : 0;
}

/** Schreibt den Stand in `normalize` (ersetzt Tonteiler/Matrix-Angaben). */
export function toNormalize(p: Patch, nz: Record<string, unknown>): Record<string, unknown> {
  const out: Record<string, unknown> = { ...nz, audioMatrix: { inputs: p.inputs, outputs: p.outputs, routes: p.routes } };
  delete out.audioSplit;
  delete out.sources;
  delete out.videoSource;
  if (p.sources.length) out.sources = p.sources;
  if (p.videoSource) out.videoSource = p.videoSource;
  return out;
}
