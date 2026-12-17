// Transport (Kap. 40.2): `DeckDevice` spricht über die schmale Schnittstelle
// `HidLike` — echtes WebHID-`HIDDevice` und der Simulator erfüllen sie beide.

import { type DeckModel, flippedModel, keyCount, modelForPid, VENDOR_ID } from "./models.ts";
import {
  brightnessFeature,
  type DeckEvent,
  InputDecoder,
  keyImageReports,
  showLogoFeature,
  stripImageReports,
} from "./protocol.ts";

/** Teilmenge von `HIDDevice`, die wir brauchen. */
export interface HidLike {
  productId: number;
  vendorId: number;
  productName?: string;
  opened: boolean;
  open(): Promise<void>;
  close(): Promise<void>;
  sendReport(id: number, data: Uint8Array): Promise<void>;
  sendFeatureReport(id: number, data: Uint8Array): Promise<void>;
  addEventListener(type: "inputreport", cb: (e: { data: DataView }) => void): void;
  removeEventListener(type: "inputreport", cb: (e: { data: DataView }) => void): void;
}

/** Merkt sich, ob das Gerät um 180° gedreht steht (Browser-Einstellung, gilt für alle Verbindungen). */
const FLIP_KEY = "omp-streamdeck-flip";
export function getFlipPref(): boolean {
  try {
    return localStorage.getItem(FLIP_KEY) === "1";
  } catch {
    return false;
  }
}
export function setFlipPref(v: boolean): void {
  try {
    localStorage.setItem(FLIP_KEY, v ? "1" : "0");
  } catch { /* ohne localStorage nur für diese Sitzung */ }
}

/** Ereignis eines um 180° gedrehten Geräts auf die logische Lage abbilden (Taste, Dial, Touch-Streifen). */
export function flipEvent(model: DeckModel, e: DeckEvent): DeckEvent {
  switch (e.kind) {
    case "key":
      return { ...e, index: keyCount(model) - 1 - e.index };
    case "dialTurn":
    case "dialPress":
      return { ...e, index: model.dials - 1 - e.index };
    case "touch":
      return model.strip ? { ...e, x: model.strip.w - 1 - e.x, y: model.strip.h - 1 - e.y } : e;
    case "flick":
      return model.strip
        ? { ...e, x: model.strip.w - 1 - e.x, y: model.strip.h - 1 - e.y, x2: model.strip.w - 1 - e.x2, y2: model.strip.h - 1 - e.y2 }
        : e;
    default:
      return e;
  }
}

export type OpenError = "unsupported-model" | "open-failed";

export class DeckDevice {
  readonly model: DeckModel;
  /** Gerät steht um 180° gedreht: Tasten-/Dial-Reihenfolge und Bilder sind gespiegelt. */
  readonly flipped: boolean;
  #base: DeckModel;
  #hid: HidLike;
  #decoder: InputDecoder;
  #listeners = new Set<(e: DeckEvent) => void>();
  #onReport = (e: { data: DataView }) => {
    const d = new Uint8Array(e.data.buffer, e.data.byteOffset, e.data.byteLength);
    for (const ev of this.#decoder.decode(d)) {
      const out = this.flipped ? flipEvent(this.#base, ev) : ev;
      for (const l of this.#listeners) l(out);
    }
  };

  private constructor(hid: HidLike, model: DeckModel, flipped: boolean) {
    this.#hid = hid;
    this.#base = model;
    this.flipped = flipped;
    this.model = flipped ? flippedModel(model) : model;
    this.#decoder = new InputDecoder(model);
  }

  /** Öffnet ein Gerät; wirft `Error(OpenError)` mit lesbarem Code in `message`. */
  static async open(hid: HidLike, flipped = getFlipPref()): Promise<DeckDevice> {
    const model = hid.vendorId === VENDOR_ID ? modelForPid(hid.productId) : undefined;
    if (!model) throw new Error("unsupported-model" satisfies OpenError);
    try {
      if (!hid.opened) await hid.open();
    } catch {
      throw new Error("open-failed" satisfies OpenError);
    }
    const dev = new DeckDevice(hid, model, flipped);
    hid.addEventListener("inputreport", dev.#onReport);
    return dev;
  }

  /** Anzeigename des Geräts (Produktname des HID-Geräts, sonst das Modell). */
  get label(): string {
    return this.#hid.productName || this.model.name;
  }

  onEvent(cb: (e: DeckEvent) => void): () => void {
    this.#listeners.add(cb);
    return () => this.#listeners.delete(cb);
  }

  async setKeyImage(key: number, jpeg: Uint8Array): Promise<void> {
    const k = this.flipped ? keyCount(this.#base) - 1 - key : key;
    for (const r of keyImageReports(k, jpeg)) await this.#hid.sendReport(0x02, r);
  }

  async setStripImage(x: number, y: number, w: number, h: number, jpeg: Uint8Array): Promise<void> {
    if (!this.model.strip) return;
    const s = this.#base.strip;
    if (this.flipped && s) {
      x = s.w - x - w;
      y = s.h - y - h;
    }
    for (const r of stripImageReports(x, y, w, h, jpeg)) await this.#hid.sendReport(0x02, r);
  }

  async setBrightness(pct: number): Promise<void> {
    await this.#hid.sendFeatureReport(0x03, brightnessFeature(pct));
  }

  /** Zeigt das Logo und schließt (Hersteller-Empfehlung statt „Reset“). */
  async close(): Promise<void> {
    this.#hid.removeEventListener("inputreport", this.#onReport);
    this.#listeners.clear();
    try {
      await this.#hid.sendFeatureReport(0x03, showLogoFeature());
      await this.#hid.close();
    } catch { /* Gerät evtl. schon getrennt */ }
  }
}

// ── Verbindung (Browser) ────────────────────────────────────────────────────

export type ConnectResult =
  | { ok: true; device: DeckDevice }
  | { ok: false; reason: "no-webhid" | "insecure-context" | "denied" | OpenError };

type NavHid = {
  requestDevice(o: { filters: { vendorId: number }[] }): Promise<HidLike[]>;
  getDevices(): Promise<HidLike[]>;
};

export async function connectWithPrompt(): Promise<ConnectResult> {
  const hid = (navigator as unknown as { hid?: NavHid }).hid;
  if (!hid) return { ok: false, reason: globalThis.isSecureContext ? "no-webhid" : "insecure-context" };
  let devs: HidLike[];
  try {
    devs = await hid.requestDevice({ filters: [{ vendorId: VENDOR_ID }] });
  } catch {
    return { ok: false, reason: "denied" };
  }
  if (!devs.length) return { ok: false, reason: "denied" };
  return openResult(devs[0]);
}

/** Bereits freigegebenes Gerät ohne Dialog öffnen (Wiederverbinden). */
export async function connectKnown(): Promise<ConnectResult | null> {
  const hid = (navigator as unknown as { hid?: NavHid }).hid;
  if (!hid) return null;
  const known = (await hid.getDevices().catch(() => [])).find((d) => d.vendorId === VENDOR_ID && modelForPid(d.productId));
  return known ? openResult(known) : null;
}

async function openResult(h: HidLike): Promise<ConnectResult> {
  try {
    return { ok: true, device: await DeckDevice.open(h) };
  } catch (e) {
    return { ok: false, reason: (e as Error).message as OpenError };
  }
}
