// Alarme unabhängig vom geöffneten Reiter: Zähler neu/offen, Hinweise der Reaktionsregeln und (je Arbeitsplatz) ein Signalton.
import { apiFetch, t } from "../host.ts";
import { fail } from "./mcr-dom.ts";
import { alarmCounts, checkLabel, newAlarms, newNotices, type WallEvent } from "./wall-logic.ts";

const SOUND_KEY = "omp-mcr-sound";
const NOTICE_MS = 10000;
/** So viele Hinweise nennt eine Sammelmeldung mit Namen. */
const NOTICE_NAMES = 3;

export class AlarmWatch {
  #seenNotices = new Set<string>();
  #seenAlarms = new Set<string>();
  #first = true;
  #audio: AudioContext | null = null;
  #onCounts: (c: { fresh: number; open: number }) => void;

  constructor(onCounts: (c: { fresh: number; open: number }) => void) {
    this.#onCounts = onCounts;
  }

  get sound(): boolean {
    try {
      return localStorage.getItem(SOUND_KEY) === "1";
    } catch {
      return false;
    }
  }

  set sound(on: boolean) {
    try {
      localStorage.setItem(SOUND_KEY, on ? "1" : "0");
    } catch { /* ohne Speicher gilt die Wahl nicht über das Neuladen hinaus */ }
    if (on) this.#beep(); // Rückmeldung; der Klick erlaubt dem Browser zugleich die Tonausgabe
  }

  /** Abruf ohne Bilder; die Wand reicht ihre eigenen Antworten über `ingest` herein. */
  async poll() {
    try {
      const res = await apiFetch("/api/v1/mcr/monitor");
      if (res.ok) this.ingest(((await res.json()) as { events?: WallEvent[] }).events ?? []);
    } catch { /* die Ansicht meldet den Ausfall selbst */ }
  }

  ingest(events: WallEvent[]) {
    const notices = newNotices(events, this.#seenNotices);
    for (const n of notices) this.#seenNotices.add(n.alarm.id);
    const alarms = newAlarms(events, this.#seenAlarms);
    for (const a of alarms) this.#seenAlarms.add(a.id);
    // Beim ersten Abruf nur merken: der Stand von vorher ist keine Neuigkeit.
    if (!this.#first) {
      const names = notices.map(({ event, alarm }) => t("mcr.wall.noticeTitle", { event: event.name, line: alarm.lineName, kind: checkLabel(alarm.kind, t) }));
      if (names.length === 1) fail(names[0], NOTICE_MS);
      else if (names.length > 1) fail(t("mcr.notice.many", { n: names.length, list: names.slice(0, NOTICE_NAMES).join("\n") }), NOTICE_MS);
      if (alarms.length && this.sound) this.#beep();
    }
    this.#first = false;
    this.#onCounts(alarmCounts(events));
  }

  #beep() {
    try {
      this.#audio ??= new AudioContext();
      const ctx = this.#audio;
      void ctx.resume();
      for (const at of [0, 0.25]) {
        const osc = ctx.createOscillator(), gain = ctx.createGain();
        osc.frequency.value = 880;
        gain.gain.value = 0.2;
        osc.connect(gain).connect(ctx.destination);
        osc.start(ctx.currentTime + at);
        osc.stop(ctx.currentTime + at + 0.15);
      }
    } catch { /* ohne Tonausgabe bleibt die sichtbare Meldung */ }
  }
}
