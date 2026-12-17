// Lückenloser Ton einer Zeitleisten-Tonspur in der Live-Vorschau.
// Der Schnitt-Proxy besteht aus Stücken von 2 s mit genau 2,000 s Ton. Die Stücke werden dekodiert und über die Uhr des AudioContext
// nahtlos hintereinander eingeplant (Abtastwert genau). Ein <audio>-Element, das `src` wechselt (alt), unterbrach den Ton an jeder
// Stückgrenze 40–130 ms bis 0,5 s (Laden, Startverzögerung, Nachsetzen).
// Der AudioContext startet erst nach einer Nutzeraktion (Browser-Regel): `unlockAudio()` im Klick-Handler aufrufen.

/** Abweichung zwischen gespieltem und gewünschtem Zeitpunkt, ab der nachgesetzt wird (Sekunden). */
export const RESYNC_S = 0.12;
/** Frühestens alle … ms nachsetzen. */
export const RESYNC_MIN_MS = 400;
/** Zeit von „jetzt“ bis zum ersten Abtastwert nach (Nach-)Start. */
export const START_DELAY_S = 0.04;
/** So viele Stücke im Voraus laden/einplanen. */
export const AHEAD = 2;

let ctx: AudioContext | null = null;

/** Gemeinsamer AudioContext; im Klick-Handler (Nutzeraktion) aufrufen, damit er laufen darf. */
export function unlockAudio(): AudioContext | null {
  try {
    ctx ??= new AudioContext();
    if (ctx.state === "suspended") void ctx.resume().catch(() => {});
  } catch {
    return null;
  }
  return ctx;
}

export interface Plan {
  /** Startzeit auf der Uhr des AudioContext */
  when: number;
  /** Beginn im Puffer (Sekunden) */
  offset: number;
}

/**
 * Plant ein Stück ein. Anker: Quellposition `anchorPos` (s) erklingt zur Zeit `anchorCtx`. Stück `seg` beginnt bei `seg * segS`.
 * Liegt der Beginn schon in der Vergangenheit, startet das Stück sofort mitten im Puffer; ist es ganz vorbei: null.
 */
export function schedulePlan(anchorCtx: number, anchorPos: number, seg: number, segS: number, dur: number, now: number): Plan | null {
  const when = anchorCtx + (seg * segS - anchorPos);
  if (when + dur <= now) return null;
  if (when >= now) return { when, offset: 0 };
  return { when: now, offset: now - when };
}

export function needsResync(actual: number, expected: number, sinceSyncMs: number): boolean {
  return sinceSyncMs >= RESYNC_MIN_MS && Math.abs(actual - expected) > RESYNC_S;
}

export interface AudioProxy {
  key: string;
  segFrames: number;
  frames: number;
}

export class GaplessAudio {
  #gain: GainNode | null = null;
  #key = "";
  #bufs = new Map<string, AudioBuffer | null>();
  #loading = new Set<string>();
  #sched = new Map<number, AudioBufferSourceNode>();
  #anchor: { ctx: number; pos: number } | null = null;
  #synced = -1e9;
  /** Der Browser lässt noch keinen Ton zu (AudioContext angehalten). */
  onBlocked: () => void = () => {};

  constructor(private url: (key: string, seg: number) => string) {}

  #bufKey = (p: AudioProxy, seg: number) => `${p.key}/${seg}`;

  #load(p: AudioProxy, seg: number): Promise<void> {
    const k = this.#bufKey(p, seg);
    const c = ctx;
    if (!c || this.#bufs.has(k) || this.#loading.has(k) || seg < 0 || seg * p.segFrames >= p.frames) return Promise.resolve();
    this.#loading.add(k);
    return fetch(this.url(p.key, seg))
      .then((r) => (r.ok ? r.arrayBuffer() : Promise.reject(new Error(String(r.status)))))
      .then((b) => c.decodeAudioData(b))
      .then((b) => void this.#bufs.set(k, b))
      .catch(() => void this.#bufs.set(k, null)) // nicht ladbar: Stelle bleibt stumm
      .finally(() => this.#loading.delete(k));
  }

  #stopAll() {
    for (const s of this.#sched.values()) {
      try {
        s.stop();
      } catch { /* noch nicht gestartet */ }
      s.disconnect();
    }
    this.#sched.clear();
    this.#anchor = null;
  }

  /** Lädt die Stücke ab der Position und wartet darauf (höchstens `timeoutMs`), damit der erste Ton nicht fehlt. */
  async prime(p: AudioProxy, fps: number, srcFrame: number, timeoutMs = 1500): Promise<void> {
    if (!unlockAudio()) return;
    const cur = Math.floor(srcFrame / p.segFrames);
    const all = Promise.all([this.#load(p, cur), this.#load(p, cur + 1)]);
    await Promise.race([all, new Promise((r) => setTimeout(r, timeoutMs))]);
    void fps;
  }

  /** Je Bild aufrufen: hält den Ton bei `srcFrame` (Quellbild der Zeitleistenposition). */
  follow(p: AudioProxy, fps: number, srcFrame: number, volume: number, nowMs: number) {
    const c = unlockAudio();
    if (!c) return;
    if (c.state !== "running") {
      this.onBlocked();
      return;
    }
    if (p.key !== this.#key) {
      this.#stopAll();
      this.#bufs.clear();
      this.#loading.clear();
      this.#key = p.key;
    }
    if (!this.#gain) {
      this.#gain = c.createGain();
      this.#gain.connect(c.destination);
    }
    this.#gain.gain.setTargetAtTime(Math.max(0, Math.min(1, volume)), c.currentTime, 0.01);
    const segS = p.segFrames / fps;
    const pos = srcFrame / fps;
    const cur = Math.floor(pos / segS + 1e-9);
    for (let k = cur; k <= cur + AHEAD; k++) void this.#load(p, k);
    if (this.#anchor) {
      const actual = this.#anchor.pos + (c.currentTime - this.#anchor.ctx);
      if (needsResync(actual, pos, nowMs - this.#synced)) this.#stopAll();
    }
    if (!this.#anchor) {
      this.#anchor = { ctx: c.currentTime + START_DELAY_S, pos: pos + START_DELAY_S };
      this.#synced = nowMs;
    }
    const a = this.#anchor;
    for (let k = cur; k <= cur + AHEAD; k++) {
      if (this.#sched.has(k)) continue;
      const b = this.#bufs.get(this.#bufKey(p, k));
      if (!b) continue; // lädt noch (oder stumm): im nächsten Takt erneut
      const plan = schedulePlan(a.ctx, a.pos, k, segS, b.duration, c.currentTime + 0.005);
      if (!plan) continue;
      const s = c.createBufferSource();
      s.buffer = b;
      s.connect(this.#gain);
      s.onended = () => {
        s.disconnect();
        if (this.#sched.get(k) === s) this.#sched.delete(k);
      };
      s.start(plan.when, plan.offset);
      this.#sched.set(k, s);
    }
    // Speicher: Puffer weit hinter der Position verwerfen
    for (const key of this.#bufs.keys()) {
      const seg = Number(key.slice(key.lastIndexOf("/") + 1));
      if (seg < cur - 2) this.#bufs.delete(key);
    }
  }

  pause() {
    this.#stopAll();
  }

  clear() {
    this.#stopAll();
    this.#bufs.clear();
    this.#loading.clear();
    this.#key = "";
  }
}
