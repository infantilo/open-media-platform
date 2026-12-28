// Abgleich zwischen Bedienung und Node. Zwei Regeln (Plan Touch-Pult, C0):
//  1. Gesperrt wird nur das berührte Objekt (Kanal, Gruppe, Aux, Limiter) und darin nur, was hier geändert wurde.
//     Alles andere – etwa ein fremdes Mute, während man einen Fader hält – kommt sofort an.
//  2. Je Regler ist höchstens eine Anfrage unterwegs, danach geht der neueste Wert. So kann kein älterer Wert zuletzt ankommen.
const SYNC_HOLD_MS = 1500;

/** Objekt, das ein Methodenaufruf verändert (`null` = keines). */
function syncObject(method) {
  if (method === "setMasterLimiter") return "limiter";
  const m = /^(channel|group|aux)\.([^.]+)\./.exec(method);
  return m ? `${m[1]}:${m[2]}` : null;
}

class MixerSync {
  constructor(send, now = () => performance.now(), later = (fn, ms) => setTimeout(fn, ms)) {
    this.send = send;
    this.now = now;
    this.later = later;
    this.pending = new Map(); // Regler -> {method, args, resolvers}
    this.inflight = new Map(); // Regler -> Objekt
    this.holds = new Map(); // Objekt -> {until, base, fields}
    this.timer = null;
  }

  /** Ein Objekt für eine Weile als „hier in Bedienung“ merken. */
  touch(object) {
    if (!object) return;
    const h = this.holds.get(object);
    if (h) h.until = this.now() + SYNC_HOLD_MS;
    else this.holds.set(object, { until: this.now() + SYNC_HOLD_MS, base: undefined, fields: new Set() });
  }

  /** Alles sofort wieder vom Node übernehmen (z. B. nach einem Preset). */
  release() {
    this.holds.clear();
  }

  queue(method, args, key) {
    this.touch(syncObject(method));
    return new Promise((resolve) => {
      const prev = this.pending.get(key);
      this.pending.set(key, { method, args, resolvers: [...(prev ? prev.resolvers : []), resolve] });
      if (!this.timer) this.timer = this.later(() => this.flush(), 50);
    });
  }

  async flush() {
    this.timer = null;
    const ready = [...this.pending].filter(([key]) => !this.inflight.has(key));
    await Promise.all(ready.map(async ([key, item]) => {
      this.pending.delete(key);
      const object = syncObject(item.method);
      this.inflight.set(key, object);
      try {
        await this.send(item.method, item.args);
      } finally {
        this.inflight.delete(key);
        this.touch(object);
        item.resolvers.forEach((r) => r(true));
        // Während der Anfrage kam ein neuerer Wert: jetzt ist er dran.
        if (this.pending.has(key) && !this.timer) this.timer = this.later(() => this.flush(), 0);
      }
    }));
  }

  held(object) {
    const h = this.holds.get(object);
    if (!h) return null;
    const busy = [...this.inflight.values()].includes(object) || [...this.pending.values()].some((p) => syncObject(p.method) === object);
    if (!busy && this.now() >= h.until) {
      this.holds.delete(object);
      return null;
    }
    return h;
  }

  /** Stand des Nodes (`server`) mit dem hier angezeigten (`local`) zusammenführen. */
  mergeObject(object, local, server) {
    const h = local && this.held(object);
    if (!h) {
      this.last(object, server);
      return server;
    }
    const base = h.base ?? this.seen?.get(object) ?? JSON.stringify(server);
    h.base = base;
    const before = JSON.parse(base);
    const out = { ...server };
    for (const f of Object.keys(local)) {
      if (JSON.stringify(local[f]) !== JSON.stringify(before[f])) h.fields.add(f);
      if (h.fields.has(f)) out[f] = local[f];
    }
    return out;
  }

  /** Letzten ungesperrten Stand je Objekt behalten: Vergleichsbasis für „hier geändert“. */
  last(object, value) {
    (this.seen ??= new Map()).set(object, JSON.stringify(value));
  }

  merge(local, doc) {
    const list = (kind, mine, theirs) => (theirs || []).map((s) => this.mergeObject(`${kind}:${s.id}`, (mine || []).find((x) => x.id === s.id), s));
    const out = { ...doc };
    if (doc.channels) out.channels = list("channel", local?.channels, doc.channels);
    if (doc.groups) out.groups = list("group", local?.groups, doc.groups);
    if (doc.auxBuses) out.auxBuses = list("aux", local?.auxBuses, doc.auxBuses);
    if (doc.masterLimiter) out.masterLimiter = this.mergeObject("limiter", local?.masterLimiter, doc.masterLimiter);
    // Eine hier gerade geänderte Reihenfolge gilt, bis der Node sie bestätigt hat.
    if (out.channels && local?.channels && this.held("order") && local.channels.length === out.channels.length) {
      const at = new Map(local.channels.map((c, i) => [c.id, i]));
      if (out.channels.every((c) => at.has(c.id))) out.channels.sort((a, b) => at.get(a.id) - at.get(b.id));
    }
    return out;
  }
}
