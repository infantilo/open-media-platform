// Sitzung (Kap. 40.4): Tab-Register der Konsole (unabhängig vom Gerät) +
// optionaler Broker, sobald ein Gerät verbunden ist. Das Gerät hält die
// Shell, ein Tab (ENTWURF §2). Wiederverbinden über navigator.hid.

import { DeckBroker, type DeckNav } from "./broker.ts";
import { connectKnown, type DeckDevice } from "./transport.ts";

interface Reg {
  label: string;
  el: HTMLElement;
  nodeId: string;
}

class DeckSession {
  #reg = new Map<string, Reg>();
  #broker: DeckBroker | null = null;
  #nav: DeckNav | null = null;
  #dev: DeckDevice | null = null;
  #hotplug = false;
  #listeners = new Set<() => void>();
  #errListeners = new Set<(e: unknown) => void>();
  #viewListeners = new Set<() => void>();
  /** Die Konsole hängt hier ein: Gerät hat Tab gewählt → Kachel nach vorn. */
  focusRequest: (id: string | null) => void = () => {};

  get broker() {
    return this.#broker;
  }
  get device() {
    return this.#dev;
  }
  onChange(cb: () => void) {
    this.#listeners.add(cb);
    return () => this.#listeners.delete(cb);
  }
  /** Fehler des Brokers/der Adapter (z. B. 403 beim Schalten) für die Anzeige. */
  onError(cb: (e: unknown) => void) {
    this.#errListeners.add(cb);
    return () => this.#errListeners.delete(cb);
  }
  /** Aktiver/fixierter Tab oder Split geändert (für die Hervorhebung der Kacheln). */
  onView(cb: () => void) {
    this.#viewListeners.add(cb);
    return () => this.#viewListeners.delete(cb);
  }
  #emit() {
    for (const l of this.#listeners) l();
  }

  /** App-Reiter für die Kopfzeile des Decks (nur Admin; null = aus). */
  setNav(nav: DeckNav | null) {
    if (nav && !nav.alarm && this.#nav?.alarm) nav = { ...nav, alarm: this.#nav.alarm };
    this.#nav = nav;
    this.#broker?.setNav(nav);
  }
  /** Offene Alarme für die Dauertaste in der Kopfzeile. */
  setAlarmCount(crit: number, warn: number) {
    if (!this.#nav || (this.#nav.alarm?.crit === crit && this.#nav.alarm?.warn === warn)) return;
    this.#nav = { ...this.#nav, alarm: { crit, warn } };
    this.#broker?.setNav(this.#nav);
  }
  /** Der Bildschirm hat einen App-Reiter gewählt: Kopfzeile hebt ihn hervor, das Deck folgt mit dem zugehörigen Tab. */
  navChanged(active: string) {
    if (!this.#nav) return;
    this.#nav = { ...this.#nav, active };
    this.#broker?.setNav(this.#nav);
    this.#broker?.followNav(active);
  }

  registerTab(id: string, label: string, el: HTMLElement, nodeId: string) {
    const short = label.replace(/^omp-/, ""); // Tasten sind klein
    this.#reg.set(id, { label: short, el, nodeId });
    this.#broker?.attach(id, short, el, nodeId);
  }
  unregisterTab(id: string) {
    this.#reg.delete(id);
    this.#broker?.detach(id);
  }
  /** Bildschirm hat eine Kachel nach vorn geholt → Gerät folgt. */
  focusFromScreen(id: string) {
    if (this.#broker?.active !== undefined && this.#reg.has(id)) this.#broker?.focus(id);
  }

  setDevice(dev: DeckDevice | null) {
    this.#broker?.stop();
    this.#broker = null;
    this.#dev = dev;
    for (const l of this.#viewListeners) l();
    if (dev) {
      const b = new DeckBroker(dev);
      b.onFocusRequest = (id) => this.focusRequest(id);
      b.onViewChange = () => {
        for (const l of this.#viewListeners) l();
      };
      b.onError = (e) => {
        console.warn("[streamdeck]", e);
        for (const l of this.#errListeners) l(e);
      };
      for (const [id, r] of this.#reg) b.attach(id, r.label, r.el, r.nodeId);
      if (this.#nav) b.setNav(this.#nav);
      this.#broker = b;
      this.#installHotplug();
    }
    this.#emit();
  }

  /** Broker beenden und Gerät schließen → Gerät zeigt wieder sein Logo (Logout, Seite schließen). */
  async releaseDevice() {
    const dev = this.#dev;
    if (!dev) return;
    this.setDevice(null);
    await dev.close();
  }

  #installHotplug() {
    if (this.#hotplug) return;
    const hid = (navigator as unknown as { hid?: EventTarget }).hid;
    if (!hid) return;
    this.#hotplug = true;
    // Seite wird geschlossen/neu geladen: Logo statt stehengebliebener Tasten.
    globalThis.addEventListener("pagehide", () => void this.releaseDevice());
    hid.addEventListener("disconnect", () => {
      if (this.#dev) this.setDevice(null);
    });
    hid.addEventListener("connect", async () => {
      if (this.#dev) return;
      const r = await connectKnown();
      if (r?.ok) this.setDevice(r.device);
    });
  }
}

export const deckSession = new DeckSession();
