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
