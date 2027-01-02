/**
 * PIP-Wand: Hintergrundbild mit drei durchsichtigen Fenstern (clip-path, even-odd), Rahmen + Beschriftung je Fenster.
 * Jedes Fenster ist ein Element mit data-ograf-zone="pip1".."pip3". Die Pose kommt als Bruchteile "x,y,b,h" per update
 * (vom Layout-Kopplungstyp „follow“ des Grafik-Nodes aus dem PIP-Slot des Mischers); die Seite fährt in `moveMs` linear (ohne Mischerfahrt) oder rechnet die Fahrt des Mischers mit gleicher Kurve nach
 * (der Mischer fährt linear) — so bleiben Rahmen und Bild beim Klick-Vergrößern deckungsgleich.
 * Kein oGraf-Standard: nur die Zonen sind eine Erweiterung dieses Projekts.
 */
const N = 3;
const STYLE_TEXT = `
:host { position: fixed; inset: 0; display: block; pointer-events: none; opacity: 0; transition: opacity 400ms ease; }
:host(.in) { opacity: 1; }
.bg { position: absolute; inset: 0; width: 100%; height: 100%; display: block; }
.stop2 { stop-color: var(--bgc, #0b1530); }
.box { position: absolute; box-sizing: border-box; border-radius: var(--rad, 0px); outline: var(--bw, 6px) solid var(--accent, #e10600); }
/* Einblenden sofort (deckungsgleich mit dem PIP), nur Ausblenden weich */
.box.off { opacity: 0; transition: opacity 300ms ease; }
.box.dim { opacity: 0; transition: opacity 300ms ease; }
.cap { position: absolute; left: 0; bottom: calc(100% + var(--bw, 6px)); display: flex; align-items: center; padding: 0 0.8em 0 0; background: linear-gradient(90deg, var(--accent, #e10600) 0 0.5em, rgba(8,12,24,0.92) 0.5em);
  padding-left: 1em; font: 700 30px/1 system-ui, sans-serif; letter-spacing: 0.03em; color: var(--cap, #fff); white-space: nowrap; max-width: 100%; overflow: hidden; text-overflow: ellipsis; box-sizing: border-box; }
`;
const DEFAULT = { pip1Box: "0,0.6486,0.3336,0.3333", pip2Box: "0.3422,0.3819,0.3336,0.3333", pip3Box: "0.6617,0.6292,0.3336,0.3333" };
const parseBox = (s) => {
  const v = String(s || "").split(",").map(Number);
  return v.length === 4 && v.every(Number.isFinite) ? v : null;
};
export default class PipWall extends HTMLElement {
  constructor() {
    super();
    const root = this.attachShadow({ mode: "open" });
    const style = document.createElement("style");
    style.textContent = STYLE_TEXT;
    // Hintergrund als SVG: Verlauf + optionales Bild, durch eine Maske mit den (auch überlappenden) Fenstern ausgeschnitten.
    const NS = "http://www.w3.org/2000/svg";
    this._bg = document.createElementNS(NS, "svg");
    this._bg.setAttribute("class", "bg");
    this._bg.innerHTML = `<defs>
      <linearGradient id="g" x1="0" y1="0" x2="0.6" y2="1"><stop offset="0" stop-color="#1d3b78"/><stop class="stop2" offset="0.7"/></linearGradient>
      <mask id="m" maskUnits="userSpaceOnUse" x="0" y="0" width="100%" height="100%"><rect x="0" y="0" width="100%" height="100%" fill="#fff"/><g id="holes" fill="#000"></g></mask>
    </defs>
    <g mask="url(#m)"><rect width="100%" height="100%" fill="url(#g)"/><image id="img" width="100%" height="100%" preserveAspectRatio="xMidYMid slice"/></g>`;
    this._holes = this._bg.querySelector("#holes");
    this._img = this._bg.querySelector("#img");
    for (let i = 0; i < N; i++) { const r = document.createElementNS(NS, "path"); this._holes.append(r); }
    root.append(style, this._bg);
    this._moveMs = 500;
    this._cover = true; // Option focusCover
    this._rad = 0;
    this._mode = "all"; // Eckenform: all = alle Ecken, diagonal = rechts oben und links unten
    this._boxes = [];
    for (let i = 0; i < N; i++) {
      const el = document.createElement("div");
      el.className = "box";
      el.setAttribute("data-ograf-zone", `pip${i + 1}`);
      const cap = document.createElement("div");
      cap.className = "cap";
      el.append(cap);
      root.append(el);
      const b = parseBox(DEFAULT[`pip${i + 1}Box`]);
      cap.textContent = ["LIVE · Washington", "LIVE · London", "LIVE · Berlin"][i];
      this._boxes.push({ el, cap, cur: b.slice(), from: b.slice(), to: b.slice(), t0: 0, on: true, dim: false });
    }
    this._raf = 0;
  }
  _apply(d) {
    if (d.backgroundImage !== undefined) { if (d.backgroundImage) this._img.setAttribute("href", String(d.backgroundImage)); else this._img.removeAttribute("href"); }
    if (d.backgroundColor) this.style.setProperty("--bgc", d.backgroundColor);
    if (d.accentColor) this.style.setProperty("--accent", d.accentColor);
    if (d.captionColor) this.style.setProperty("--cap", d.captionColor);
    if (typeof d.borderWidth === "number") this.style.setProperty("--bw", `${d.borderWidth / 1920 * 100}vw`);
    if (typeof d.cornerRadius === "number") this._rad = Math.max(0, d.cornerRadius) / 1920;
    if (d.cornerMode === "all" || d.cornerMode === "diagonal") this._mode = d.cornerMode;
    if (typeof d.cornerRadius === "number" || d.cornerMode !== undefined) {
      // CSS-Reihenfolge: links oben, rechts oben, rechts unten, links unten
      const r = `${this._rad * 100}vw`;
      this.style.setProperty("--rad", this._mode === "diagonal" ? `0 ${r} 0 ${r}` : r);
    }
    if (typeof d.focusCover === "boolean") this._cover = d.focusCover;
    if (typeof d.leadMs === "number") this._leadMs = d.leadMs;
    if (typeof d.returnLeadMs === "number") this._returnLeadMs = d.returnLeadMs;
    if (typeof d.moveMs === "number") this._moveMs = Math.max(0, d.moveMs);
    const now0 = performance.now();
    this._boxes.forEach((b, i) => {
      const k = `pip${i + 1}`;
      if (d[`text${i + 1}`] !== undefined) b.cap.textContent = d[`text${i + 1}`];
      let turnedOn = false;
      if (d[`${k}On`] !== undefined) { turnedOn = !b.on && !!d[`${k}On`]; b.on = !!d[`${k}On`]; b.el.classList.toggle("off", !b.on); }
      // „Anderes Fenster ist vergrößert“: Ausblenden entscheidet _tick je Bild (nur wenn das Fenster ganz verdeckt ist).
      if (d[`${k}Dim`] !== undefined) b.dimWant = !!d[`${k}Dim`];
      // Fahrt des Mischers (von, nach, Start Unix-ms, Dauer): gleiche Ease-in/out-Kurve und gleiche Uhr wie der Mischer.
      if (d[`${k}Anim`] !== undefined) {
        const a = String(d[`${k}Anim`]).split(",").map(Number);
        b.anim = a.length === 10 && a.every(Number.isFinite) ? { from: a.slice(0, 4), to: a.slice(4, 8), t0: a[8], ms: a[9] } : null;
      }
      const nb = parseBox(d[`${k}Box`]);
      // Frisch eingeschaltet ohne Fahrt: nicht von der alten Pose aus gleiten, sondern direkt an die Sollpose.
      if (turnedOn && !b.anim && nb) { b.cur = nb.slice(); b.from = nb.slice(); b.to = nb.slice(); b.t0 = 0; }
      else if (b.anim) { b.to = nb || b.to; }
      // Soll mit dem tatsächlich gezeigten Stand vergleichen (nach abgeschlossener Fahrt ist das `cur`): so holt die Seite eine
      // verpasste Fahrt beim nächsten (wiederholten) Update von selbst nach, statt auf der alten Pose stehenzubleiben.
      else if (nb && nb.some((v, j) => Math.abs(v - (now0 - b.t0 < this._moveMs ? b.to : b.cur)[j]) > 1e-6)) {
        b.from = b.cur.slice();
        b.to = nb;
        b.t0 = performance.now();
      }
    });
    this._tick(); // sofort positionieren: kein Bild an der alten Pose
  }
  _start() { if (!this._raf) this._raf = requestAnimationFrame((t) => this._tick(t)); }
  _tick() {
    this._raf = 0;
    const now = performance.now();
    let moving = false;
    for (const b of this._boxes) {
      if (b.anim) {
        // Schrumpfende Fahrt (Zurückfahren): das Video liegt dort gegenüber dem Fenster weiter vorn als beim Vergrößern
        // (Messung 2026-12-15) — zusätzlicher Vorlauf, sonst scheint am Rand das Programmbild durch.
        const area = (r) => r[2] * r[3];
        const lead = (this._leadMs || 0) + (area(b.anim.to) < area(b.anim.from) ? this._returnLeadMs || 0 : 0);
        const u = b.anim.ms <= 0 ? 1 : Math.max(0, Math.min(1, (Date.now() + lead - b.anim.t0) / b.anim.ms));
        const e = u * u * (3 - 2 * u);
        b.cur = b.anim.from.map((f, j) => f + (b.anim.to[j] - f) * e);
        b.moving = u < 1;
        if (u < 1) moving = true; else { b.cur = b.anim.to.slice(); b.from = b.cur.slice(); b.to = b.cur.slice(); }
      } else {
      const t = this._moveMs <= 0 ? 1 : Math.min(1, (now - b.t0) / this._moveMs);
      b.cur = b.from.map((f, j) => f + (b.to[j] - f) * t);
      b.moving = t < 1;
      if (t < 1) moving = true;
      }
      const [x, y, w, h] = b.cur;
      Object.assign(b.el.style, { left: `${x * 100}%`, top: `${y * 100}%`, width: `${w * 100}%`, height: `${h * 100}%` });
      // Beschriftung als Reiter über dem Rahmen (innen läge sie unter dem PIP-Video des Mischers): so hoch wie der Platz erlaubt.
      const Hpx = this._bg.clientHeight || 1080;
      const room = y * Hpx - parseFloat(getComputedStyle(this).getPropertyValue("--bw") || "0") * 0 - 6;
      const th = Math.min(46 * (Hpx / 1080), room);
      b.cap.style.height = `${Math.max(0, th)}px`;
      b.cap.style.fontSize = `${Math.max(0, th * 0.62)}px`;
      b.cap.style.visibility = th < 12 ? "hidden" : "visible";
    }
    // Ein Fenster verschwindet nur, wenn es ganz vom vergrößerten verdeckt ist; ist es teilweise verdeckt, bleibt es stehen und
    // sein Rahmen wird nur dort ausgespart, wo das vergrößerte Fenster darüber liegt.
    let focused = this._boxes.some((b) => b.dimWant) ? this._boxes.find((b) => !b.dimWant && b.on) : null;
    if (focused) this._lastFocus = focused;
    // Fokus gerade losgelassen: das Video fährt noch zurück und liegt dabei weiter über den anderen Fenstern — ihre
    // Beschriftung bleibt bis zum Ende der Fahrt ausgespart (nicht schon am Anfang darüber).
    const releasing = !focused && this._cover && this._lastFocus && this._lastFocus.moving ? this._lastFocus : null;
    if (releasing) focused = releasing;
    else if (!focused) this._lastFocus = null;
    for (const b of this._boxes) {
      let dim = false;
      let clip = "none";
      if ((b.dimWant || releasing) && focused && b !== focused) {
        const [x, y, w, h] = b.cur, [fx, fy, fw, fh] = focused.cur, e = 1e-3;
        dim = x >= fx - e && y >= fy - e && x + w <= fx + fw + e && y + h <= fy + fh + e;
        const ox = Math.max(x, fx), oy = Math.max(y, fy), ox2 = Math.min(x + w, fx + fw), oy2 = Math.min(y + h, fy + fh);
        if (this._cover) {
          // Das vergrößerte Video liegt im Mischer über allem: Rahmen UND Beschriftung (steht über dem Rahmen) der anderen
          // Fenster werden dort ausgespart, wo das vergrößerte Fenster liegt (Z-Reihenfolge nachgebildet).
          const px = (v, o, s) => `${((v - o) / s) * 100}%`;
          if (w > 0 && h > 0) {
            clip = `polygon(evenodd, -10000% -10000%, 10000% -10000%, 10000% 10000%, -10000% 10000%, -10000% -10000%, ` +
              `${px(fx, x, w)} ${px(fy, y, h)}, ${px(fx + fw, x, w)} ${px(fy, y, h)}, ${px(fx + fw, x, w)} ${px(fy + fh, y, h)}, ${px(fx, x, w)} ${px(fy + fh, y, h)}, ${px(fx, x, w)} ${px(fy, y, h)})`;
          }
        } else if (!dim && ox2 > ox && oy2 > oy && w > 0 && h > 0) {
          const px = (v, o, s) => `${((v - o) / s) * 100}%`;
          clip = `polygon(evenodd, -100% -100%, 200% -100%, 200% 200%, -100% 200%, -100% -100%, ` +
            `${px(ox, x, w)} ${px(oy, y, h)}, ${px(ox2, x, w)} ${px(oy, y, h)}, ${px(ox2, x, w)} ${px(oy2, y, h)}, ${px(ox, x, w)} ${px(oy2, y, h)}, ${px(ox, x, w)} ${px(oy, y, h)})`;
        }
      }
      if (b.dim !== dim) { b.dim = dim; b.el.classList.toggle("dim", dim); }
      if (b.clip !== clip) { b.clip = clip; b.el.style.clipPath = clip; }
    }
    // Fenster ausschneiden: ein schwarzes Rechteck je sichtbarem Fenster in der Maske (Überlappung bleibt ein Loch).
    this._boxes.forEach((b, i) => {
      const r = this._holes.children[i];
      const [x, y, w, h] = b.cur;
      const W = this._bg.clientWidth || 1920, H = this._bg.clientHeight || 1080;
      const show = b.on && !b.dim && w > 0 && h > 0;
      if (!show) { r.setAttribute("d", ""); return; }
      // Fenster als Pfad mit Eckenradius je Ecke (links oben, rechts oben, rechts unten, links unten)
      const px = x * W, py = y * H, pw = w * W, ph = h * H;
      const k = Math.min(this._rad * W, pw / 2, ph / 2);
      const [tl, tr, br, bl] = this._mode === "diagonal" ? [0, k, 0, k] : [k, k, k, k];
      r.setAttribute("d",
        `M${px + tl} ${py} H${px + pw - tr} ${tr ? `A${tr} ${tr} 0 0 1 ${px + pw} ${py + tr}` : ""} V${py + ph - br} ${br ? `A${br} ${br} 0 0 1 ${px + pw - br} ${py + ph}` : ""} ` +
        `H${px + bl} ${bl ? `A${bl} ${bl} 0 0 1 ${px} ${py + ph - bl}` : ""} V${py + tl} ${tl ? `A${tl} ${tl} 0 0 1 ${px + tl} ${py}` : ""} Z`);
    });
    if (moving) this._start();
  }
  async load(p) { this._apply(p?.data || {}); return { statusCode: 200 }; }
  async dispose() { cancelAnimationFrame(this._raf); this.shadowRoot.innerHTML = ""; return { statusCode: 200 }; }
  async playAction() { this.classList.add("in"); this._start(); return { statusCode: 200, currentStep: 0 }; }
  async stopAction() { this.classList.remove("in"); await new Promise((r) => setTimeout(r, 420)); return { statusCode: 200 }; }
  async updateAction(p) { this._apply(p?.data || {}); return { statusCode: 200 }; }
  async customAction() { return { statusCode: 200 }; }
}
