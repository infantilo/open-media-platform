class PcmPlayerProcessor extends AudioWorkletProcessor {
  constructor() {
    super();
    this._queue = [];
    this._queuedFrames = 0;
    this._buffering = true;
    this.port.onmessage = (ev) => {
      const [left, right] = ev.data;
      this._queue.push([left, right]);
      this._queuedFrames += left.length;
      while (this._queuedFrames > sampleRate) {
        this._queuedFrames -= this._queue.shift()[0].length;
      }
    };
  }
  process(inputs, outputs) {
    const out = outputs[0];
    const left = out[0];
    const right = out[1] || out[0];
    if (this._buffering) {
      if (this._queuedFrames < sampleRate * 0.15) return true;
      this._buffering = false;
    }
    let filled = 0;
    while (filled < left.length && this._queue.length > 0) {
      const [ql, qr] = this._queue[0];
      const take = Math.min(left.length - filled, ql.length);
      left.set(ql.subarray(0, take), filled);
      right.set(qr.subarray(0, take), filled);
      filled += take;
      this._queuedFrames -= take;
      if (take === ql.length) this._queue.shift();
      else this._queue[0] = [ql.subarray(take), qr.subarray(take)];
    }
    if (this._queue.length === 0) this._buffering = true;
    return true;
  }
}
registerProcessor("pcm-player-processor", PcmPlayerProcessor);
