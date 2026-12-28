// Adapter-Auflösung (Kap. 40.4–40.6): eigener `streamDeck`-Adapter des Elements
// → shell-seitige Fabrik nach Elementname (Video-Mixer: Bundle bietet `deckApi`;
// Audio-Mixer: reine Proxy-API; X/Y-Panel: Kern-API Quellen/Senken/Graph; Dienste wie das Intercom bringen ihren Adapter
// selbst mit: Eigenschaft `streamDeck` ihres Elements) → keiner (Broker nimmt dann das Auto-Raster).

import { adapterOf, type StreamDeckAdapter } from "../adapter.ts";
import { proxyIO } from "../autoraster.ts";
import { audioMixerAdapter } from "./audio-mixer.ts";
import { deviceHubAdapter } from "./device-hub.ts";
import { lowlatMixerAdapter } from "./lowlat-mixer.ts";
import { mcrAdapter, mcrIO } from "./mcr.ts";
import { ografAdapter } from "./ograf.ts";
import { coreIO, xyPanelAdapter } from "./xy-panel.ts";
import { videoMixerAdapter, type VideoMixerApi } from "./video-mixer.ts";

type Factory = (el: Element, nodeId: string) => StreamDeckAdapter | null;

const FACTORIES: Record<string, Factory | undefined> = {
  "omp-video-mixer-me-panel": (el) => {
    const api = (el as unknown as { deckApi?: VideoMixerApi }).deckApi;
    return api ? videoMixerAdapter(api) : null;
  },
  "omp-xy-panel": (_el, nodeId) => xyPanelAdapter(coreIO(nodeId)),
  "omp-ograf-panel": (_el, nodeId) => ografAdapter(proxyIO(nodeId)),
  "omp-device-hub-panel": (_el, nodeId) => deviceHubAdapter(proxyIO(nodeId)),
  "omp-audio-mixer-panel": (_el, nodeId) => audioMixerAdapter(proxyIO(nodeId)),
  // Externes Tonpult (Kap. 143): gleiche Kanal-Methoden wie der Audiomischer; EQ-/Dynamikwerte gibt es dort nicht.
  "omp-console-link-panel": (_el, nodeId) => audioMixerAdapter(proxyIO(nodeId)),
  "omp-mcr-view": () => mcrAdapter(mcrIO()),
  "omp-lowlat-mixer-panel": (_el, nodeId) => lowlatMixerAdapter(proxyIO(nodeId)),
};

export function adapterFor(el: Element, nodeId: string): StreamDeckAdapter | null {
  // Isoliertes iframe (Brücke): der Elementname steht im Attribut, nicht im iframe-Tag.
  const tag = el.getAttribute?.("data-omp-tag") || el.localName;
  return adapterOf(el) ?? FACTORIES[tag]?.(el, nodeId) ?? null;
}
