package uiorigin

// HostJS ist die kleine Hülle im iframe: lädt das Bundle des Nodes (über den Proxy dieses Ursprungs), hängt sein Element ein und meldet die Höhe an die Shell.
// Das Bundle sieht weder Token noch Shell; Meldungen an die Shell enthalten nur Höhe oder Fehlertext.
const HostJS = `// Berührungsschutz (wie ui/shell/touch-guard.ts): kein Kontextmenü bei langem Drücken auf Tasten/Reglern, keine Markierung/Lupe dort; auch in Shadow-DOM.
(() => {
  const C = 'button,[role="button"],[role="switch"],[role="tab"],summary,input[type="range"],input[type="checkbox"],input[type="radio"],canvas,svg,.tog,[draggable="true"]';
  const CSS = C + "{-webkit-touch-callout:none;-webkit-user-select:none;user-select:none;-webkit-tap-highlight-color:transparent}";
  const st = document.createElement("style"); st.textContent = CSS; document.head.append(st);
  const orig = Element.prototype.attachShadow;
  Element.prototype.attachShadow = function (init) { const r = orig.call(this, init); try { const s = new CSSStyleSheet(); s.replaceSync(CSS); r.adoptedStyleSheets = [...r.adoptedStyleSheets, s]; } catch (e) { /* ältere Browser */ } return r; };
  const TI = ["text", "search", "email", "url", "tel", "password", "number"];
  document.addEventListener("contextmenu", (e) => {
    if (!(e.pointerType === "touch" || e.pointerType === "pen" || matchMedia("(pointer: coarse)").matches)) return;
    for (const n of e.composedPath()) {
      if (!(n instanceof Element)) continue;
      if (n instanceof HTMLTextAreaElement || (n instanceof HTMLInputElement && TI.includes(n.type))) return;
      if (n.matches(C)) { e.preventDefault(); return; }
    }
  }, true);
})();
const node = location.pathname.split("/").pop();
const base = "/api/v1/nodes/" + node;
const post = (m) => parent.postMessage(Object.assign({ omp: "ui", node }, m), "*");
// Rückblick (Kap. 134): die Ansicht gehört der Shell; aus dem iframe gehen nur Zeitraum und Titel.
addEventListener("omp-open-around", (e) => post({ type: "around", detail: e.detail }));
// Freie Höhe in der Shell (window.innerHeight ist hier nur die iframe-Höhe, die dem Inhalt folgt).
let avail = 0;
// Anpassen an das Fenster der Konsole (Kachel): Bilder werden schmaler, bis sie ganz hineinpassen, Bedienpulte verkleinert.
const fit = (m) => {
  const el = document.getElementById("mount");
  el.style.zoom = ""; el.style.width = ""; el.style.margin = "";
  if (!m.on || !avail) return;
  const w = el.clientWidth / Math.max(el.scrollWidth, 1);
  const h = m.byHeight ? avail / Math.max(el.scrollHeight, 1) : 1;
  if (m.picture) {
    if (h < 0.99) { el.style.width = Math.max(m.floor, h) * 100 + "%"; el.style.margin = "0 auto"; }
  } else if (Math.min(w, h) < 0.99) el.style.zoom = Math.max(m.floor, Math.min(w, h)).toFixed(2);
};
addEventListener("message", (e) => {
  const m = e.data;
  if (e.source !== parent || !m || m.omp !== "ui") return;
  if (m.type === "fit") return fit(m);
  if (m.type !== "avail" || typeof m.height !== "number") return;
  avail = m.height;
  document.documentElement.style.setProperty("--omp-avail-height", m.height + "px");
  dispatchEvent(new Event("resize"));
});
(async () => {
  try {
    const res = await fetch(base + "/ui/manifest.json");
    if (!res.ok) throw new Error("manifest " + res.status);
    const manifest = await res.json();
    if (!manifest.tag) throw new Error("kein Element im Manifest");
    try { await import("/kit.js"); } catch (e) { /* ohne Kit-Elemente lehnen Bundles Bestätigungen ab */ }
    await import(base + "/ui/bundle.js");
    const el = document.createElement(manifest.tag);
    el.setAttribute("node-id", node);
    document.getElementById("mount").append(el);
    const send = () => post({ type: "size", height: Math.ceil(document.documentElement.getBoundingClientRect().height) });
    new ResizeObserver(send).observe(document.body);
    send();
    // Stream-Deck-Brücke: die Shell kann das Element im iframe nicht anfassen. Sie fragt hier Tastenbelegung/Zustand ab und gibt Eingaben weiter.
    // Es gehen nur Daten (Belegung, Zustand, Tasten) hin und her, kein Token.
    const postDeck = (m) => parent.postMessage(Object.assign({ omp: "deck", node }, m), "*");
    const sd = () => (el.streamDeck && typeof el.streamDeck.getLayout === "function" && typeof el.streamDeck.onKey === "function" ? el.streamDeck : null);
    const plain = (v) => (v === undefined ? undefined : JSON.parse(JSON.stringify(v)));
    const deckState = () => { try { return el.deckApi && typeof el.deckApi.state === "function" ? plain(el.deckApi.state()) : undefined; } catch (e) { return undefined; } };
    addEventListener("message", async (e) => {
      const m = e.data;
      if (e.source !== parent || !m || m.omp !== "deck") return;
      const reply = (r) => { if (m.id) postDeck(Object.assign({ id: m.id }, r)); };
      try {
        if (m.type === "call") reply({ ok: true, value: plain(await el.deckApi.call(m.method, m.body)) });
        else if (m.type === "layout") reply({ ok: true, value: plain(sd().getLayout(m.ctx)) });
        else if (m.type === "refresh") { if (sd() && sd().refresh) await sd().refresh(); reply({ ok: true }); }
        else if (m.type === "key") sd() && sd().onKey(m.row, m.col, !!m.down);
        else if (m.type === "dial") sd() && sd().onDial && sd().onDial(m.index, m.delta);
        else if (m.type === "dialPress") sd() && sd().onDialPress && sd().onDialPress(m.index, !!m.down);
      } catch (err) { reply({ ok: false, error: String(err && err.message || err) }); }
    });
    let lastState = "";
    const pushState = (force) => {
      const st = deckState();
      const j = JSON.stringify(st === undefined ? null : st);
      if (!force && j === lastState) return;
      lastState = j;
      postDeck({ type: "relayout", state: st });
    };
    el.addEventListener("omp-streamdeck-relayout", () => pushState(true));
    setInterval(() => pushState(false), 1000);
    post({ type: "ready", tag: manifest.tag, streamDeck: !!sd() });
    pushState(true);
  } catch (e) {
    document.body.textContent = "UI nicht verfügbar: " + e.message;
    post({ type: "error", message: String(e && e.message || e) });
  }
})();
`
