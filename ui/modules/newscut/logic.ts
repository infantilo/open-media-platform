// Reine Schnittlogik (Kapitel 116): ganzzahlige Frames, Bereiche [in, out). DOM-frei, per `deno test` geprüft.

export type Track = "v" | "a1" | "a2";
export const TRACKS: Track[] = ["v", "a1", "a2"];

export interface Clip {
  id: string;
  track: Track;
  ref: string;
  in: number;
  out: number;
  at: number;
  gainDb?: number;
  fadeIn?: number;
  fadeOut?: number;
  link?: string;
}

export const clipLen = (c: Clip): number => c.out - c.in;
export const clipEnd = (c: Clip): number => c.at + clipLen(c);
export const timelineLength = (clips: Clip[]): number => clips.reduce((n, c) => Math.max(n, clipEnd(c)), 0);

export type NewId = () => string;

function fitFades(c: Clip): Clip {
  const len = clipLen(c);
  const fadeIn = Math.min(c.fadeIn ?? 0, len);
  const fadeOut = Math.min(c.fadeOut ?? 0, len - fadeIn);
  return { ...c, fadeIn: fadeIn || undefined, fadeOut: fadeOut || undefined };
}

// Trennt jeden Clip der genannten Spuren an Position `pos`. Die Teile hinter der Trennstelle bekommen eine neue
// Verbindung je alter Verbindung, damit Bild und Ton paarweise zusammenbleiben.
export function splitAt(clips: Clip[], pos: number, tracks: Track[], id: NewId): Clip[] {
  const links = new Map<string, string>();
  return clips.flatMap((c) => {
    if (!tracks.includes(c.track) || pos <= c.at || pos >= clipEnd(c)) return [c];
    const cut = c.in + (pos - c.at);
    let link = c.link;
    if (link) {
      if (!links.has(link)) links.set(link, id());
      link = links.get(link);
    }
    return [fitFades({ ...c, out: cut, fadeOut: undefined }), fitFades({ ...c, id: id(), in: cut, at: pos, fadeIn: undefined, link })];
  });
}

export interface Selection {
  ref: string;
  in: number;
  out: number;
}

function newClips(sel: Selection, tracks: Track[], at: number, id: NewId): Clip[] {
  const link = tracks.length > 1 ? id() : undefined;
  return tracks.map((track) => ({ id: id(), track, ref: sel.ref, in: sel.in, out: sel.out, at, link }));
}

// Einfügen: alles ab `at` rückt auf Bild und O-Ton nach hinten. Spur A2 (Voice-over/Atmo) bleibt liegen.
export function insert(clips: Clip[], sel: Selection, tracks: Track[], at: number, id: NewId): Clip[] {
  const ripple: Track[] = tracks.includes("a2") ? ["a2"] : ["v", "a1"];
  const len = sel.out - sel.in;
  const split = splitAt(clips, at, ripple, id);
  return [...split.map((c) => ripple.includes(c.track) && c.at >= at ? { ...c, at: c.at + len } : c), ...newClips(sel, tracks, at, id)];
}

// Überschreiben (z. B. B-Bilder über laufenden O-Ton): nur die genannten Spuren, nichts rückt.
export function overwrite(clips: Clip[], sel: Selection, tracks: Track[], at: number, id: NewId): Clip[] {
  const end = at + (sel.out - sel.in);
  const split = splitAt(splitAt(clips, at, tracks, id), end, tracks, id);
  return [...split.filter((c) => !tracks.includes(c.track) || clipEnd(c) <= at || c.at >= end), ...newClips(sel, tracks, at, id)];
}

const partners = (clips: Clip[], c: Clip): Set<string> => new Set(clips.filter((x) => x.id === c.id || (c.link && x.link === c.link)).map((x) => x.id));

// Entfernen samt verbundenem Ton/Bild. `ripple` schließt die Lücke auf Bild und O-Ton, sofern dort nichts anderes liegt.
export function remove(clips: Clip[], clipId: string, ripple: boolean): Clip[] {
  const c = clips.find((x) => x.id === clipId);
  if (!c) return clips;
  const gone = partners(clips, c);
  const rest = clips.filter((x) => !gone.has(x.id));
  if (!ripple || c.track === "a2") return rest;
  const end = clipEnd(c);
  const main = rest.filter((x) => x.track !== "a2");
  if (main.some((x) => x.at < end && clipEnd(x) > c.at)) return rest;
  return rest.map((x) => x.track !== "a2" && x.at >= end ? { ...x, at: x.at - clipLen(c) } : x);
}

export function overlaps(clips: Clip[]): boolean {
  return TRACKS.some((t) => {
    const own = clips.filter((c) => c.track === t).sort((a, b) => a.at - b.at);
    return own.some((c, i) => i > 0 && c.at < clipEnd(own[i - 1]));
  });
}

export interface ClipPatch {
  in?: number;
  out?: number;
  at?: number;
  gainDb?: number;
  fadeIn?: number;
  fadeOut?: number;
}

// Ändert einen Clip. in/out/at wirken um denselben Betrag auch auf verbundene Clips; Pegel und Blenden nur auf ihn.
// Ergibt null, wenn dadurch ein ungültiger Bereich oder eine Überlappung entstünde.
export function change(clips: Clip[], clipId: string, patch: ClipPatch): Clip[] | null {
  const c = clips.find((x) => x.id === clipId);
  if (!c) return null;
  const ids = partners(clips, c);
  const dIn = (patch.in ?? c.in) - c.in, dOut = (patch.out ?? c.out) - c.out, dAt = (patch.at ?? c.at) - c.at;
  let bad = false;
  const next = clips.map((x) => {
    if (!ids.has(x.id)) return x;
    const y: Clip = { ...x, in: x.in + dIn, out: x.out + dOut, at: x.at + dAt };
    if (x.id === c.id) {
      for (const k of ["gainDb", "fadeIn", "fadeOut"] as const) {
        if (patch[k] !== undefined) y[k] = patch[k] || undefined;
      }
    }
    if (y.in < 0 || y.out <= y.in || y.at < 0 || (y.fadeIn ?? 0) < 0 || (y.fadeOut ?? 0) < 0) bad = true;
    return fitFades(y);
  });
  return bad || overlaps(next) ? null : next;
}

// Lücke schließen/öffnen ist nur eindeutig, wenn im Bereich der Gruppe auf Bild und O-Ton nichts anderes liegt
// (sonst z. B. B-Bilder über O-Ton: Nachrücken würde den Gleichlauf zerstören).
function standsAlone(clips: Clip[], group: Clip[]): boolean {
  if (group.some((c) => c.track === "a2")) return false;
  const ids = new Set(group.map((c) => c.id));
  const start = Math.min(...group.map((c) => c.at)), end = Math.max(...group.map(clipEnd));
  return !clips.some((x) => x.track !== "a2" && !ids.has(x.id) && x.at < end && clipEnd(x) > start);
}

// Kante eines Clips ziehen (`delta` Frames nach rechts positiv), verbundene Clips gehen mit. `ripple` lässt die
// Nachfolger auf Bild und O-Ton mitrücken. Der Betrag wird auf den größten gültigen Wert begrenzt.
export function trim(clips: Clip[], clipId: string, side: "in" | "out", delta: number, ripple: boolean, frames?: number): Clip[] {
  const c = clips.find((x) => x.id === clipId);
  if (!c) return clips;
  const ids = partners(clips, c);
  const group = clips.filter((x) => ids.has(x.id));
  const end = Math.max(...group.map(clipEnd));
  const follow = ripple && standsAlone(clips, group);
  for (let d = Math.round(delta); d !== 0; d -= Math.sign(d)) {
    const grow = side === "out" ? d : -d;
    let bad = false;
    const next = clips.map((x) => {
      if (!ids.has(x.id)) return follow && x.track !== "a2" && x.at >= end ? { ...x, at: x.at + grow } : x;
      const y = side === "out" ? { ...x, out: x.out + d } : { ...x, in: x.in + d, at: follow ? x.at : x.at + d };
      if (y.in < 0 || y.at < 0 || y.out <= y.in || (frames !== undefined && y.out > Math.max(frames, x.out))) bad = true;
      return fitFades(y);
    });
    if (!bad && !overlaps(next)) return next;
  }
  return clips;
}

// Clip an eine andere Stelle ziehen. `pointer` = Zeitleistenposition unter der Maus, `at` = gewünschter neuer Anfang.
// Umsortieren: Gruppe herausnehmen (Lücke schließen) und an der nächsten Schnittkante beim Zeiger einfügen.
// `free`, Spur A2 und überdeckte Clips: nur auf `at` legen; null, wenn dort schon etwas liegt.
export function move(clips: Clip[], clipId: string, at: number, pointer: number, free: boolean, id: NewId): Clip[] | null {
  const c = clips.find((x) => x.id === clipId);
  if (!c) return null;
  const ids = partners(clips, c);
  const group = clips.filter((x) => ids.has(x.id));
  if (free || !standsAlone(clips, group)) {
    return change(clips, clipId, { at: Math.max(0, Math.round(at), c.at - Math.min(...group.map((x) => x.at))) });
  }
  const start = Math.min(...group.map((x) => x.at)), len = Math.max(...group.map(clipEnd)) - start;
  const rest = clips.filter((x) => !ids.has(x.id));
  const edges = [0, ...rest.filter((x) => x.track !== "a2").flatMap((x) => [x.at, clipEnd(x)])];
  const edge = edges.reduce((a, b) => Math.abs(b - pointer) < Math.abs(a - pointer) ? b : a);
  const target = edge >= start + len ? edge - len : edge;
  if (target === start) return clips;
  const closed = rest.map((x) => x.track !== "a2" && x.at >= start + len ? { ...x, at: x.at - len } : x);
  const open = splitAt(closed, target, ["v", "a1"], id).map((x) => x.track !== "a2" && x.at >= target ? { ...x, at: x.at + len } : x);
  const next = [...open, ...group.map((x) => ({ ...x, at: target + x.at - start }))];
  return overlaps(next) ? null : next;
}

// Bild/Ton lösen (für J-/L-Schnitt).
export function unlink(clips: Clip[], clipId: string): Clip[] {
  const c = clips.find((x) => x.id === clipId);
  return c?.link ? clips.map((x) => x.link === c.link ? { ...x, link: undefined } : x) : clips;
}

export function segmentFor(frame: number, segFrames: number): { index: number; local: number } {
  return { index: Math.floor(frame / segFrames), local: frame % segFrames };
}

export function timecode(frame: number, num: number, den: number): string {
  const fps = Math.round(num / den);
  const p = (n: number) => String(n).padStart(2, "0");
  const s = Math.floor(frame / fps);
  return `${p(Math.floor(s / 3600))}:${p(Math.floor(s / 60) % 60)}:${p(s % 60)}:${p(frame % fps)}`;
}
