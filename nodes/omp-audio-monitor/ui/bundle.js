// i18n (de/en): Sprache aus <html lang> (setzt die Shell, ui/shell/i18n.ts),
// Fallback Deutsch. Eigenes Mini-t(), weil Node-Bundles keine Shell-Imports nutzen.
const T = (() => {
  const D = {
    de: {
        "amon.df6a67": "— Quelle wählen —",
        "amon.1e872e": "▶ Abhören starten",
        "amon.5757a4": "Quelle wählen, dann Abhören starten (Browser verlangt eine Nutzergeste für Audio-Wiedergabe).",
        "amon.640d7c": "kein Audiostrom verfügbar",
        "amon.28bd4d": "■ Abhören stoppen",
        "amon.6a7ee7": "Abhören beendet.",
        "amon.1050d8": "Es wird gerade ein anderer Monitor abgehört.",
        "amon.1d278b": "Quelle wählen, dann Abhören starten. Der Ton läuft weiter, auch wenn diese Kachel verlassen wird."
    },
    en: {
        "amon.df6a67": "— choose source —",
        "amon.1e872e": "▶ Start monitoring",
        "amon.5757a4": "Choose a source, then start monitoring (the browser requires a user gesture for audio playback).",
        "amon.640d7c": "no audio stream available",
        "amon.28bd4d": "■ Stop monitoring",
        "amon.6a7ee7": "Monitoring ended.",
        "amon.1050d8": "Another monitor is currently being monitored.",
        "amon.1d278b": "Choose a source, then start monitoring. The sound keeps playing even if this tile is left."
    },
  };
  const lang = document.documentElement.lang === "en" ? "en" : "de";
  return (k, p) => {
    let s = (D[lang] && D[lang][k]) ?? D.de[k] ?? k;
    if (p) for (const x in p) s = s.split("{" + x + "}").join(p[x]);
    return s;
  };
})();
const LOCALE = document.documentElement.lang === "en" ? "en-GB" : "de-DE";

// Node-UI-Bundle des Audio-Monitors (2026-08-06 redesignt, Nutzerwunsch
// "es sollte wie der viewer ohne einen html player auskommen, direkt
// das audio ausgeben"): kein sichtbares `<audio controls>` mehr — rohes
// F32LE/48kHz/Stereo-PCM (`omp_mediaio::pcm_stream`, s. dortige
// Moduldoku) wird per `fetch()` + `ReadableStream` gelesen und über
// einen `AudioWorklet` nahtlos abgespielt, exakt wie `omp-viewer`s
// `<img>` unsichtbar "einfach läuft". Erste Nutzung von `AudioContext`/
// `AudioWorklet` irgendwo in `ui/` — der Worklet-Prozessor-Code lebt als
// Inline-String + `Blob`-URL direkt hier (kein eigener Server-Endpunkt
// nötig, `AudioWorklet.addModule()` akzeptiert jede erreichbare URL,
// eine `Blob`-URL reicht).
//
// Zusätzlich ein Live-Discovery-Dropdown ("Gruppenwahl", Nutzerwunsch:
// "oder eben den mxf player abhören können (Gruppenwahl)") — `main.rs`s
// neue `availableSources`/`selectSource` schalten die Quelle um, ohne
// den Flow-Editor-Graph neu zu verkabeln.

// Läuft im AudioWorkletGlobalScope (eigener Thread, kein DOM-Zugriff).
// Sammelt vom Haupt-Thread per `port.postMessage` transferierte
// Float32Array-Paare (bereits pro Kanal entflochten, s. `deinterleave`
// unten) in einer einfachen FIFO-Warteschlange und liefert bei jedem
// `process()`-Aufruf (128 Samples/Block, WebAudio-Konstante) so viele
// Samples wie verfügbar.
//
// Jitter-Puffer mit Hysterese (live gefundener Bug: die ursprüngliche
// Fassung fing sofort mit dem allerersten eingetroffenen Chunk an zu
// spielen und griff bei leerer Warteschlange direkt auf Stille zurück —
// ohne jedes Polster erzeugt JEDE auch nur leicht verspätete
// `fetch()`-Chunk-Anlieferung (normaler HTTP/TCP-Jitter über den
// Orchestrator-Stream-Proxy, kein Fehlerfall) eine hörbare Lücke mitten
// in der Wiedergabe — "interrupted audio"). Erst ab `PREBUFFER_FRAMES`
// (~150ms) angestauten Frames wird überhaupt zu spielen begonnen;
// läuft die Warteschlange danach leer (Underrun), wird NICHT weiter
// framezeise Stille eingestreut, sondern zurück in den Puffer-Modus
// gewechselt, bis sich erneut ein Polster angesammelt hat — vermeidet
// wiederkehrende Mini-Aussetzer, die ein reiner "spiel sofort, was da
// ist"-Ansatz bei leicht schwankender Netzwerk-Taktung produziert.
const WORKLET_SOURCE = `
class PcmPlayerProcessor extends AudioWorkletProcessor {
  constructor() {
    super();
    this._queue = []; // Array<[Float32Array left, Float32Array right]>
    this._queuedFrames = 0;
    this._buffering = true;
    this.port.onmessage = (ev) => {
      const [left, right] = ev.data;
      this._queue.push([left, right]);
      this._queuedFrames += left.length;
      // Backpressure: bei mehr als ~1s angestauten Frames (Client
      // liest schneller nach, als die Soundkarte konsumiert, z. B.
      // nach einem Tab-Wechsel) älteste Chunks verwerfen statt
      // unbegrenzt wachsender Latenz — Live-Abhören soll aktuell
      // bleiben, kein Puffer-Aufbau wie bei einem VOD-Player.
      while (this._queuedFrames > sampleRate * 1) {
        const dropped = this._queue.shift();
        this._queuedFrames -= dropped[0].length;
      }
    };
  }

  process(inputs, outputs) {
    const output = outputs[0];
    const left = output[0];
    const right = output[1] || output[0];

    const PREBUFFER_FRAMES = sampleRate * 0.15;
    if (this._buffering) {
      if (this._queuedFrames < PREBUFFER_FRAMES) return true;
      this._buffering = false;
    }

    let filled = 0;
    while (filled < left.length && this._queue.length > 0) {
      const [qLeft, qRight] = this._queue[0];
      const take = Math.min(left.length - filled, qLeft.length);
      left.set(qLeft.subarray(0, take), filled);
      right.set(qRight.subarray(0, take), filled);
      filled += take;
      this._queuedFrames -= take;
      if (take === qLeft.length) {
        this._queue.shift();
      } else {
        this._queue[0] = [qLeft.subarray(take), qRight.subarray(take)];
      }
    }
    // Rest (Warteschlange nach obiger Schleife leer) bleibt Stille
    // (Float32Array-Default 0) — passiert nur noch innerhalb EINES
    // 128-Sample-Blocks (< 3ms), nicht mehr als wiederkehrendes Muster,
    // weil ein vollständiger Underrun sofort zurück in den Puffer-Modus
    // schaltet.
    if (this._queue.length === 0) {
      this._buffering = true;
    }
    return true;
  }
}
registerProcessor("pcm-player-processor", PcmPlayerProcessor);
`;

const SAMPLE_RATE = 48000;
const CHANNELS = 2;
const BYTES_PER_FRAME = CHANNELS * 4; // F32LE

function deinterleave(float32) {
  const frames = float32.length / CHANNELS;
  const left = new Float32Array(frames);
  const right = new Float32Array(frames);
  for (let i = 0; i < frames; i++) {
    left[i] = float32[i * CHANNELS];
    right[i] = float32[i * CHANNELS + 1];
  }
  return [left, right];
}

class OmpAudioMonitorPanel extends HTMLElement {
  connectedCallback() {
    const nodeId = this.getAttribute("node-id");
    const shadow = this.attachShadow({ mode: "open" });

    const style = document.createElement("style");
    style.textContent = `
      :host { display: block; font: 11px/1.2 ui-monospace, "JetBrains Mono", "SF Mono", Menlo, Consolas, monospace; color: #d8dde2;
        background: #111; padding: 6px; user-select: none; }
      .head { display: flex; align-items: center; gap: 6px; padding: 4px 6px; margin-bottom: 6px;
        background: linear-gradient(#262626, #171717); border: 1px solid #000; border-radius: 2px; }
      .head omp-source-selector { flex: 1 1 auto; min-width: 0; }
      p { font-size: 10px; color: #7d848c; margin: 0 0 4px; min-height: 0; }
      p:empty { display: none; }
      button { font-family: inherit; font-weight: 700; font-size: 10px; line-height: 1.2; letter-spacing: .04em; text-transform: uppercase; color: #d8dde2;
        background: linear-gradient(#3a3a3a, #262626); border: 1px solid #060606; border-radius: 2px; cursor: pointer; padding: 5px 10px;
        white-space: nowrap; box-shadow: 0 1px 0 rgba(255,255,255,.12) inset, 0 1px 2px rgba(0,0,0,.5); }
      button:hover { background: linear-gradient(#444, #2d2d2d); }
      button.on { background: linear-gradient(#32b6c6, #168593); color: #001a1f; border-color: #46e6f6; }
    `;

    // Hierarchischer Picker (ui/kit/omp-source-selector.ts), Wert = Sender-ID wie zuvor.
    const select = document.createElement("omp-source-selector");
    select.emptyLabel = T("amon.df6a67");
    select.accepts = ["audio"];

    const listenBtn = document.createElement("button");
    listenBtn.textContent = T("amon.1e872e");

    const status = document.createElement("p");
    status.textContent = T("amon.5757a4");

    const head = document.createElement("div");
    head.className = "head";
    head.append(select, listenBtn);
    shadow.append(style, head, status);

    const call = (method, body) =>
      fetch(`/api/v1/nodes/${nodeId}/methods/${method}`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body || {}),
      });

    const getParam = async (name) => {
      const res = await fetch(`/api/v1/nodes/${nodeId}/params/${encodeURIComponent(name)}`);
      if (!res.ok) return undefined;
      return (await res.json()).value;
    };

    let catalogKey = "";
    let catalogAt = 0;
    const renderSources = async () => {
      const sources = (await getParam("availableSources")) || [];
      const connected = (await getParam("connectedFlowId")) || "";
      // Katalog (2 GETs) nur bei geänderter Senderliste oder alle 15 s neu laden.
      const key = JSON.stringify(sources);
      if (key !== catalogKey || Date.now() - catalogAt > 15000) {
        catalogKey = key;
        catalogAt = Date.now();
        const catalog = await customElements.get("omp-source-selector").loadCatalog(nodeId, sources);
        select.currentWorkflowId = catalog.currentWorkflowId;
        select.entries = catalog.entries;
      }
      // Unverändertes Verhalten: Aktuell verbundene Quelle nur vorbelegen, wenn
      // der Nutzer nicht gerade mitten in einer eigenen Auswahl ist (kein Wert gewählt).
      if (!select.value && connected) {
        const match = sources.find((s) => s.senderId);
        if (match) select.value = match.senderId;
      }
    };

    select.addEventListener("change", () => {
      call("selectSource", { senderId: select.value });
    });

    renderSources();
    this._sourcesInterval = setInterval(renderSources, 3000);

    let audioContext = null;
    let workletNode = null;
    let reading = false;

    const startListening = async () => {
      if (reading) return;
      reading = true;
      status.textContent = "verbinde …";

      if (!audioContext) {
        audioContext = new AudioContext({ sampleRate: SAMPLE_RATE });
        // Isolierte Oberfläche (CSP script-src 'self'): blob:-Module sind verboten, der zweite Ursprung liefert
        // dieselbe Quelle als Datei (orchestrator/internal/uiorigin/pcm-worklet.js). Sonst (klassisch): blob.
        try {
          await audioContext.audioWorklet.addModule("/pcm-worklet.js");
        } catch {
          const blob = new Blob([WORKLET_SOURCE], { type: "application/javascript" });
          await audioContext.audioWorklet.addModule(URL.createObjectURL(blob));
        }
        workletNode = new AudioWorkletNode(audioContext, "pcm-player-processor", {
          outputChannelCount: [CHANNELS],
        });
        workletNode.connect(audioContext.destination);
      }
      await audioContext.resume();

      const token = localStorage.getItem("omp-auth-token");
      const streamUrl = token
        ? `/api/v1/nodes/${nodeId}/stream/audioStreamUrl?access_token=${encodeURIComponent(token)}`
        : `/api/v1/nodes/${nodeId}/stream/audioStreamUrl`;

      let res;
      try {
        res = await fetch(streamUrl);
      } catch {
        status.textContent = T("amon.640d7c");
        reading = false;
        return;
      }
      if (!res.ok || !res.body) {
        status.textContent = T("amon.640d7c");
        reading = false;
        return;
      }
      status.textContent = "";
      listenBtn.textContent = T("amon.28bd4d");
      listenBtn.classList.add("on");

      const reader = res.body.getReader();
      // Ungerade Byte-Reste zwischen zwei Chunks (BYTES_PER_FRAME teilt
      // selten exakt jede TCP-Lesegröße) über Aufrufe hinweg
      // mitschleppen, statt sie zu verwerfen — sonst driftet L/R nach
      // wenigen Sekunden hörbar auseinander (Kanal-Vertauschung).
      let carry = new Uint8Array(0);
      this._reader = reader;
      while (reading) {
        let chunk;
        try {
          chunk = await reader.read();
        } catch {
          break;
        }
        if (chunk.done) break;
        const combined = new Uint8Array(carry.length + chunk.value.length);
        combined.set(carry, 0);
        combined.set(chunk.value, carry.length);
        const usableFrames = Math.floor(combined.length / BYTES_PER_FRAME);
        const usableBytes = usableFrames * BYTES_PER_FRAME;
        carry = combined.slice(usableBytes);
        if (usableFrames === 0) continue;
        const float32 = new Float32Array(combined.buffer, combined.byteOffset, usableFrames * CHANNELS);
        const [left, right] = deinterleave(float32);
        if (workletNode) {
          workletNode.port.postMessage([left, right], [left.buffer, right.buffer]);
        }
      }
      status.textContent = T("amon.6a7ee7");
      listenBtn.textContent = T("amon.1e872e");
      listenBtn.classList.remove("on");
      reading = false;
    };

    const stopListening = () => {
      reading = false;
      if (this._reader) {
        this._reader.cancel().catch(() => {});
      }
      listenBtn.textContent = T("amon.1e872e");
    };

    // Abhör-Controller-Default: ist noch nichts verbunden, wird beim Start der
    // Monitor-Bus eines Audiomischers gewählt (Sender "<Mischer> Monitor", s.
    // omp-audio-mixer `monitor_sender_label`). Dieser Bus spiegelt das
    // Programm, solange kein Kanal PFL/Solo hat, und schaltet bei PFL
    // automatisch auf den Solo-Kanal — der Operator hört also ohne Zutun
    // genau das, was er gerade bedient.
    const ensureSource = async () => {
      if (await getParam("connectedFlowId")) return;
      const sources = (await getParam("availableSources")) || [];
      const mixerMonitor = sources.find((s) => /\sMonitor$/.test(s.label || ""));
      if (mixerMonitor) {
        await call("selectSource", { senderId: mixerMonitor.senderId });
        select.value = mixerMonitor.senderId;
      }
    };

    // Shell-Dienst (ui/shell/listen.ts): Wiedergabe überlebt Kachel-/Tab-Wechsel.
    // Nur ohne Shell (Fallback) spielt dieses Panel selbst.
    const shellListen = window.ompListen;
    if (shellListen) {
      this._shellListen = shellListen;
      const paint = () => {
        const mine = shellListen.state.nodeId === nodeId;
        listenBtn.textContent = mine ? T("amon.28bd4d") : T("amon.1e872e");
        listenBtn.classList.toggle("on", mine);
        const other = shellListen.state.nodeId && !mine;
        status.textContent = other
          ? T("amon.1050d8")
          : mine
            ? ""
            : T("amon.1d278b");
      };
      this._onListenChange = paint;
      shellListen.addEventListener("change", paint);
      paint();
      // Voller Abhör-Controller (Poti, Schnellwahl, Kanalmodus, Kopfhörer-Ausgleich)
      // direkt im Eigenschaften-Fenster — derselbe Dienst wie der Streifen unten links.
      if (shellListen.mountControls) shadow.append(shellListen.mountControls(nodeId));
      listenBtn.addEventListener("click", () => {
        if (shellListen.state.nodeId === nodeId) shellListen.stop();
        else ensureSource().finally(() => shellListen.start(nodeId));
      });
      return;
    }

    listenBtn.addEventListener("click", () => {
      if (reading) {
        stopListening();
      } else {
        ensureSource().finally(startListening);
      }
    });
  }

  disconnectedCallback() {
    clearInterval(this._sourcesInterval);
    if (this._shellListen) {
      // Wiedergabe gehört der Shell und läuft bewusst weiter.
      this._shellListen.removeEventListener("change", this._onListenChange);
      return;
    }
    if (this._reader) this._reader.cancel().catch(() => {});
  }
}

if (!customElements.get("omp-audio-monitor-panel")) {
  customElements.define("omp-audio-monitor-panel", OmpAudioMonitorPanel);
}
