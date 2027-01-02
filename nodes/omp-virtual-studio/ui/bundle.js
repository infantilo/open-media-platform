// Bedienfeld von omp-virtual-studio: Kontrollbild (Programm / Kamera / Matte) mit Farbwahl per Klick, Freistellen, Studio-Ebenen,
// Kamerabewegung, Voreinstellungen. Regler wirken sofort; Voreinstellungen werden nur mit „Speichern“ geschrieben.
// Generische Node-Proxy-API; eigenes Mini-T() (Sprache aus <html lang>).
const T = (() => {
  const D = {
    de: {
      program: "Programm", source: "Kamera", matte: "Matte", backdrop: "Hintergrund",
      screens: "Monitorflächen", screen: "Fläche {n} (Eingang „Monitor {n}“)", "screen.color": "Erkennen", "off": "Aus", green: "Grün", blue: "Blau", free: "Freie Fläche", "screen.tolerance": "Farbtoleranz", "screen.fit": "Bild", cover: "Füllend beschneiden", stretch: "Auf die Ecken strecken",
      corners: "Ecken bearbeiten", cornersSave: "Speichern", cancel: "Abbrechen", cornersAuto: "Automatisch", cornersBad: "Die Ecken müssen ein Viereck ohne Einbuchtung bilden", found: "Fläche gefunden", missing: "nichts gefunden", noSignal: "kein Eingang", signal: "Eingang läuft",
      screensHint: "Grüne oder blaue Flächen im Hintergrundbild zeigen ein weiteres Live-Bild (Eingänge „Monitor 1“ und „Monitor 2“ im Flow-Editor). Liegt die Kulisse darüber, dort „leer“ wählen.", "builtin:screens": "Studiowand mit Monitoren", noPicture: "kein Bild", viewHint: "Nur das Kontrollbild; der Ausgang zeigt immer das Programm.",
      mode: "Betriebsart", "mode.chroma": "Farbwand", "mode.person": "Ohne Wand", "mode.bypass": "Umgehen",
      noModel: "Modelldatei der Personenerkennung fehlt (make studio-model)",
      key: "Freistellen", pick: "Farbe aus dem Bild wählen", picking: "In das Bild auf die Wand klicken", auto: "Automatisch",
      plate: "Leere Wand aufnehmen", plateOn: "Wandaufnahme löschen", plateHint: "Leere Wand aufnehmen gleicht ungleiches Licht aus. Dafür muss die Person aus dem Bild sein.",
      "key.tolerance": "Toleranz", "key.softness": "Weichheit", "key.spill": "Farbstich entfernen", "key.shadow": "Schatten übernehmen",
      "key.range": "Farbwinkel", "key.spillRange": "Farbwinkel Farbstich", "matte.smooth": "Matte glätten", fine: "Matte in voller Auflösung", more: "Weitere Regler",
      "crop.left": "Links", "crop.right": "Rechts", "crop.top": "Oben", "crop.bottom": "Unten", crop: "Rand abdecken",
      "person.softness": "Weichheit der Kante", "person.shrink": "Kante nach innen", "person.every": "Erkennung jedes n-te Bild (0 = automatisch)",
      studio: "Studio", "background.image": "Hintergrund", "set.image": "Kulisse", "front.image": "Vordergrund", none: "— leer —",
      upload: "Hochladen …", remove: "Entfernen", removeAsk: "Bild „{n}“ in den Papierkorb legen?", removeAnyway: "{d}\n\nTrotzdem in den Papierkorb legen?", uploaded: "„{n}“ hochgeladen", removed: "„{n}“ liegt im Papierkorb (Reiter Dateien)", replaceAsk: "„{n}“ gibt es schon. Ersetzen?", badType: "Nur PNG oder JPEG", noStore: "Der Medienordner dieser Instanz ({d}) ist kein beschreibbarer Ort im Dateispeicher.", notVisible: "Hochgeladen, aber diese Instanz sieht die Datei nicht (anderer Rechner ohne gemeinsamen Ordner?).",
      "background.blur": "Unschärfe", "background.depth": "Tiefe", "background.floor": "Bodenlinie", "set.depth": "Tiefe", "set.floor": "Bodenlinie", "front.depth": "Nähe",
      "scene.margin": "Bewegungsreserve", imgHint: "Eigene Bilder (PNG, JPEG) hier oder im Reiter Dateien hochladen; Kulisse und Vordergrund als PNG mit Transparenz.",
      "builtin:skyline": "Stadt am Abend", "builtin:neutral": "Neutral", "builtin:grid": "Raster (Einrichten)", "builtin:window": "Fensterwand", "builtin:desk": "Pult", "live:blur": "Kamerabild, unscharf",
      camera: "Kamera", "camera.source": "Bewegung", manual: "Von Hand", drift: "Langsam pendeln", person: "Folgt der Person", tracking: "Kameradaten (UDP)", image: "Aus dem Bild", imageOn: "Folgt der echten Kamera", imageLost: "Zu wenig Struktur im Hintergrund — Lage bleibt stehen", imageZero: "Nullstellung setzen",
      "camera.x": "Seitlich", "camera.y": "Höhe", "camera.zoom": "Zoom", "camera.time": "Fahrzeit", "camera.amount": "Stärke", "camera.period": "Dauer", ptzHint: "PTZ-Steuerung (VISCA über IP): {a} — im PTZ-Node als Ziel eintragen.", center: "Mitte", padHint: "Ziehen: Kamera bewegen",
      "tracking.port": "UDP-Port", "tracking.camera": "Kameranummer (0 = jede)", "tracking.delayMs": "Verzögerung", "tracking.fovWide": "Bildwinkel weit", "tracking.fovTele": "Bildwinkel tele",
      "tracking.rawWide": "Zoomwert weit", "tracking.rawTele": "Zoomwert tele", "tracking.distance": "Abstand zur Person", reference: "Jetzige Lage als Bezug", trackOn: "Daten kommen an", trackOff: "keine Daten",
      presets: "Voreinstellungen", name: "Name", save: "Speichern", recall: "Abrufen", del: "Löschen", delAsk: "Voreinstellung „{n}“ löschen?", overwrite: "Voreinstellung „{n}“ überschreiben?", noPresets: "Noch keine gespeichert.",
      cpu: "{ms} ms je Bild · {p} % der Bildzeit · {d} Bilder ausgelassen", idle: "Sparbetrieb: am Ausgang liest niemand — nur jedes 5. Bild wird berechnet", idleMark: "Reduzierte Bildrate — am Ausgang liest niemand", fail: "Fehler: {d}", reset: "Doppelklick: Vorgabe",
      e3d: "3D-Set (Splat-Aufnahme oder glTF)", "e3d.open": "Editor öffnen", "e3d.close": "Editor schließen", "e3d.file": "3D-Datei (.ply, .glb)", "e3d.load": "Laden", "e3d.upload": "Hochladen …", "e3d.sets": "Gespeicherte Sets", "e3d.edit": "Bearbeiten",
      "e3d.none": "Zuerst eine Datei laden: .ply (Gaussian-Splatting-Aufnahme) oder .glb (glTF-Set).", "e3d.badType": "Nur .ply- oder .glb-Dateien", "e3d.busy": "Rechnet …", "e3d.info": "{p} Elemente · Vorschau {ms} ms · ohne Bild {h} %",
      "e3d.look": "Umsehen", "e3d.floor": "Boden ausrichten", "e3d.person": "Person hinstellen", "e3d.floorStep": "Boden: Punkt {n} von 3 anklicken (weit auseinander, nicht auf einer Linie)", "e3d.personStep": "Auf den Boden klicken, wo die Person steht (ohne „Boden ausrichten“: eine sichtbare Stelle Boden)", "e3d.floorBad": "Die drei Punkte liegen auf einer Linie — noch einmal",
      "e3d.move": "Ziehen: umsehen · W/S vor und zurück · A/D seitlich · Q/E auf und ab · Mausrad vor und zurück (Vorschau anklicken)", "e3d.fov": "Bildwinkel", "e3d.near": "Ausblenden bis Abstand", "e3d.far": "Sichtweite", "e3d.speed": "Schrittweite",
      "e3d.flip": "Kopfüber drehen", "e3d.frontOnly": "Nur zeigen, was vor die Person kommt", "e3d.name": "Name des Sets", "e3d.save": "Speichern und verwenden", "e3d.saved": "Set „{n}“ gespeichert und eingestellt", "e3d.overwrite": "Das Set „{n}“ gibt es schon. Ersetzen?", "e3d.hint": "Monitorfläche: nach dem Speichern oben bei „Monitorflächen“ eine freie Fläche wählen und die Ecken ziehen.",
    },
    en: {
      program: "Program", source: "Camera", matte: "Matte", backdrop: "Background",
      screens: "Screen areas", screen: "Area {n} (input “Monitor {n}”)", "screen.color": "Detect", "off": "Off", green: "Green", blue: "Blue", free: "Free area", "screen.tolerance": "Colour tolerance", "screen.fit": "Picture", cover: "Fill and crop", stretch: "Stretch to corners",
      corners: "Edit corners", cornersSave: "Save", cancel: "Cancel", cornersAuto: "Automatic", cornersBad: "The corners must form a quadrilateral without a dent", found: "area found", missing: "nothing found", noSignal: "no input", signal: "input running",
      screensHint: "Green or blue areas in the background picture show another live picture (inputs “Monitor 1” and “Monitor 2” in the flow editor). If the set layer covers them, choose “empty” there.", "builtin:screens": "Studio wall with screens", noPicture: "no picture", viewHint: "Monitor only; the output always carries the program.",
      mode: "Mode", "mode.chroma": "Colour screen", "mode.person": "No screen", "mode.bypass": "Bypass",
      noModel: "Model file for person detection is missing (make studio-model)",
      key: "Key", pick: "Pick colour from picture", picking: "Click the screen in the picture", auto: "Automatic",
      plate: "Capture empty screen", plateOn: "Remove screen capture", plateHint: "Capturing the empty screen evens out uneven light. The person must be out of the picture.",
      "key.tolerance": "Tolerance", "key.softness": "Softness", "key.spill": "Remove spill", "key.shadow": "Keep shadows",
      "key.range": "Hue angle", "key.spillRange": "Spill hue angle", "matte.smooth": "Smooth matte", fine: "Full-resolution matte", more: "More controls",
      "crop.left": "Left", "crop.right": "Right", "crop.top": "Top", "crop.bottom": "Bottom", crop: "Mask edges",
      "person.softness": "Edge softness", "person.shrink": "Pull edge in", "person.every": "Detect every nth frame (0 = automatic)",
      studio: "Studio", "background.image": "Background", "set.image": "Set", "front.image": "Foreground", none: "— empty —",
      upload: "Upload …", remove: "Remove", removeAsk: "Move picture “{n}” to the trash?", removeAnyway: "{d}\n\nMove it to the trash anyway?", uploaded: "“{n}” uploaded", removed: "“{n}” is in the trash (Files tab)", replaceAsk: "“{n}” already exists. Replace it?", badType: "PNG or JPEG only", noStore: "The media folder of this instance ({d}) is not a writable location in the file storage.", notVisible: "Uploaded, but this instance does not see the file (another machine without a shared folder?).",
      "background.blur": "Blur", "background.depth": "Depth", "background.floor": "Floor line", "set.depth": "Depth", "set.floor": "Floor line", "front.depth": "Closeness",
      "scene.margin": "Movement reserve", imgHint: "Upload your own pictures (PNG, JPEG) here or in the Files tab; set and foreground as PNG with transparency.",
      "builtin:skyline": "City at dusk", "builtin:neutral": "Neutral", "builtin:grid": "Grid (set-up)", "builtin:window": "Window wall", "builtin:desk": "Desk", "live:blur": "Camera picture, blurred",
      camera: "Camera", "camera.source": "Movement", manual: "Manual", drift: "Slow drift", person: "Follows the person", tracking: "Camera data (UDP)", image: "From the picture", imageOn: "Following the real camera", imageLost: "Not enough detail in the background — position is held", imageZero: "Set zero position",
      "camera.x": "Sideways", "camera.y": "Height", "camera.zoom": "Zoom", "camera.time": "Travel time", "camera.amount": "Amount", "camera.period": "Period", ptzHint: "PTZ control (VISCA over IP): {a} — enter as target in the PTZ node.", center: "Centre", padHint: "Drag to move the camera",
      "tracking.port": "UDP port", "tracking.camera": "Camera number (0 = any)", "tracking.delayMs": "Delay", "tracking.fovWide": "Angle wide", "tracking.fovTele": "Angle tele",
      "tracking.rawWide": "Zoom value wide", "tracking.rawTele": "Zoom value tele", "tracking.distance": "Distance to person", reference: "Use current position as reference", trackOn: "data arriving", trackOff: "no data",
      presets: "Presets", name: "Name", save: "Save", recall: "Recall", del: "Delete", delAsk: "Delete preset “{n}”?", overwrite: "Overwrite preset “{n}”?", noPresets: "None saved yet.",
      cpu: "{ms} ms per frame · {p} % of the frame time · {d} frames skipped", idle: "Saving power: nothing reads the output — only every 5th frame is computed", idleMark: "Reduced frame rate — nothing reads the output", fail: "Error: {d}", reset: "Double-click: default",
      e3d: "3D set (splat capture or glTF)", "e3d.open": "Open editor", "e3d.close": "Close editor", "e3d.file": "3D file (.ply, .glb)", "e3d.load": "Load", "e3d.upload": "Upload …", "e3d.sets": "Saved sets", "e3d.edit": "Edit",
      "e3d.none": "Load a file first: .ply (Gaussian splatting capture) or .glb (glTF set).", "e3d.badType": ".ply or .glb files only", "e3d.busy": "Computing …", "e3d.info": "{p} elements · preview {ms} ms · without picture {h} %",
      "e3d.look": "Look around", "e3d.floor": "Level floor", "e3d.person": "Place person", "e3d.floorStep": "Floor: click point {n} of 3 (far apart, not on one line)", "e3d.personStep": "Click the floor where the person stands (without “Level floor”: a visible spot of floor)", "e3d.floorBad": "The three points lie on one line — try again",
      "e3d.move": "Drag to look · W/S forward and back · A/D sideways · Q/E up and down · mouse wheel forward and back (click the preview)", "e3d.fov": "Field of view", "e3d.near": "Hide up to distance", "e3d.far": "View distance", "e3d.speed": "Step size",
      "e3d.flip": "Turn upside down", "e3d.frontOnly": "Show only what goes in front of the person", "e3d.name": "Name of the set", "e3d.save": "Save and use", "e3d.saved": "Set “{n}” saved and applied", "e3d.overwrite": "The set “{n}” already exists. Replace it?", "e3d.hint": "Screen area: after saving, choose a free area under “Screen areas” above and drag the corners.",
    },
  };
  const lang = document.documentElement.lang === "en" ? "en" : "de";
  return (k, p) => {
    let s = D[lang][k] ?? D.de[k] ?? k;
    if (p) for (const x in p) s = s.split("{" + x + "}").join(p[x]);
    return s;
  };
})();

function h(tag, attrs, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k === "class") el.className = v;
    else if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
    else if (k === "value") el.value = v;
    else el.setAttribute(k, v === true ? "" : v);
  }
  for (const kid of kids.flat(Infinity)) if (kid !== null && kid !== undefined && kid !== false) el.append(kid instanceof Node ? kid : document.createTextNode(String(kid)));
  return el;
}

// [min, max, Schritt, Vorgabe, Einheit] — Grenzen wie im Node (src/settings.rs).
const N = {
  "key.tolerance": [0, 100, 1, 35, "%"], "key.softness": [2, 100, 1, 80, "%"], "key.spill": [0, 100, 1, 100, "%"], "key.shadow": [0, 100, 1, 50, "%"],
  "key.range": [30, 170, 1, 120, "°"], "key.spillRange": [30, 175, 1, 165, "°"], "matte.smooth": [0, 3, 1, 1, ""],
  "crop.left": [0, 100, 1, 0, "%"], "crop.right": [0, 100, 1, 0, "%"], "crop.top": [0, 100, 1, 0, "%"], "crop.bottom": [0, 100, 1, 0, "%"],
  "person.softness": [10, 100, 1, 50, "%"], "person.shrink": [0, 100, 1, 30, "%"], "person.every": [0, 4, 1, 0, ""],
  "background.blur": [0, 100, 1, 15, "%"], "background.depth": [0, 100, 1, 100, "%"], "background.floor": [10, 100, 1, 100, "%"],
  "set.depth": [0, 100, 1, 45, "%"], "set.floor": [10, 100, 1, 78, "%"], "front.depth": [0, 100, 1, 30, "%"], "scene.margin": [0, 50, 1, 20, "%"],
  "screen1.tolerance": [0, 100, 1, 50, "%"], "screen2.tolerance": [0, 100, 1, 50, "%"],
  "camera.x": [-100, 100, 1, 0, "%"], "camera.y": [-100, 100, 1, 0, "%"], "camera.zoom": [100, 300, 1, 100, "%"], "camera.time": [0, 20, 0.1, 1.5, "s"],
  "camera.amount": [0, 100, 1, 50, "%"], "camera.period": [5, 120, 1, 30, "s"], "tracking.delayMs": [0, 1000, 5, 80, "ms"],
};

const STYLE = `
  :host { display: block; position: relative; font-family: system-ui, sans-serif; color: #e6e6e6; font-size: 12px;
    --bg: #1b1b1d; --bg2: #232326; --bg3: #2c2c30; --bd: #3a3a40; --mut: #9a9aa2; --acc: #4a90d9; --err: #c74444; }
  * { box-sizing: border-box; }
  button, input, select { font: inherit; color: inherit; border: 1px solid var(--bd); border-radius: 0; }
  button { cursor: pointer; background: var(--bg3); padding: 6px 10px; }
  button:hover:not(:disabled) { border-color: var(--acc); }
  button:disabled { opacity: .45; cursor: default; }
  button.on { background: var(--acc); border-color: var(--acc); color: #fff; }
  input[type=number], input[type=text], select { background: var(--bg); padding: 4px 6px; min-width: 0; width: 100%; }
  input[type=range] { width: 100%; accent-color: var(--acc); margin: 0; }
  .banner { display: none; position: absolute; top: 4px; left: 4px; right: 4px; z-index: 20; padding: 5px 8px; background: var(--err); color: #fff; pointer-events: none; }
  .banner.show { display: block; }
  .cols { display: grid; grid-template-columns: minmax(300px, 480px) minmax(300px, 1fr); gap: 12px; align-items: start; }
  @media (max-width: 760px) { .cols { grid-template-columns: 1fr; } }
  .mon { position: relative; aspect-ratio: 16 / 9; background: #000; border: 1px solid var(--bd); }
  .mon img { width: 100%; height: 100%; display: block; object-fit: contain; }
  .mon.pick { cursor: crosshair; outline: 2px solid var(--acc); }
  .mon .empty { position: absolute; inset: 0; display: flex; align-items: center; justify-content: center; color: var(--mut); }
  .tip { position: absolute; left: 0; right: 0; bottom: 0; padding: 4px 8px; background: #000a; text-align: center; visibility: hidden; }
  .pick .tip { visibility: visible; }
  .row { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; margin: 6px 0; }
  .seg { display: flex; } .seg button { flex: 1; } .seg button + button { border-left: 0; }
  .mon .idlemark { position: absolute; left: 0; right: 0; bottom: 0; padding: 3px 8px; background: #000c; color: #e8a33d; border-top: 2px solid #e8a33d; font-size: 12px; text-align: center; pointer-events: none; }
  .mon .idlemark[hidden] { display: none; }
  .meta { color: var(--mut); min-height: 16px; font-variant-numeric: tabular-nums; }
  .note { color: #e0a94a; min-height: 32px; }
  .box { border: 1px solid var(--bd); background: var(--bg2); padding: 8px 10px; margin-bottom: 8px; }
  .box h4 { margin: 0 0 6px; font-size: 11px; color: var(--mut); font-weight: 600; }
  .sl { display: grid; grid-template-columns: 130px 1fr 58px; gap: 8px; align-items: center; min-height: 24px; }
  .sl span:last-child { text-align: right; font-variant-numeric: tabular-nums; color: var(--mut); }
  .fld { display: grid; grid-template-columns: 130px 1fr; gap: 8px; align-items: center; min-height: 28px; }
  .sw { width: 28px; height: 28px; border: 1px solid var(--bd); }
  .pad { position: relative; aspect-ratio: 16 / 9; width: 180px; background: var(--bg); border: 1px solid var(--bd); touch-action: none; cursor: grab; }
  .pad::before, .pad::after { content: ""; position: absolute; background: var(--bd); }
  .pad::before { left: 50%; top: 0; bottom: 0; width: 1px; } .pad::after { top: 50%; left: 0; right: 0; height: 1px; }
  .dot { position: absolute; width: 14px; height: 14px; margin: -7px 0 0 -7px; background: var(--acc); pointer-events: none; z-index: 1; }
  .cam { display: grid; grid-template-columns: 180px 1fr; gap: 12px; align-items: start; }
  details > summary { cursor: pointer; color: var(--mut); padding: 4px 0; }
  .hint { color: var(--mut); margin: 6px 0 0; }
  .pre { display: grid; grid-template-columns: 1fr auto auto; gap: 6px; align-items: center; margin-bottom: 4px; }
  .pre > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .quad { position: absolute; z-index: 2; touch-action: none; }
  .quad svg { position: absolute; inset: 0; width: 100%; height: 100%; overflow: visible; }
  .quad polygon { fill: none; stroke: #ffd24a; stroke-width: 2; vector-effect: non-scaling-stroke; }
  .quad i { position: absolute; width: 14px; height: 14px; margin: -7px 0 0 -7px; border: 2px solid #ffd24a; background: #000a; cursor: move; }
  .e3d .view { position: relative; aspect-ratio: 16 / 9; background: #000; border: 1px solid var(--bd); max-width: 960px; touch-action: none; cursor: grab; outline: 0; }
  .e3d .view:focus { border-color: var(--acc); }
  .e3d .view.pick { cursor: crosshair; }
  .e3d .view img { width: 100%; height: 100%; display: block; user-select: none; }
  .e3d .view b { position: absolute; width: 12px; height: 12px; margin: -6px 0 0 -6px; background: #ffd24a; border: 2px solid #000; pointer-events: none; }
  .e3d .view b.who { background: var(--acc); width: 16px; height: 16px; margin: -8px 0 0 -8px; }
  .edit { visibility: hidden; } .editing .edit { visibility: visible; }
  [hidden] { display: none !important; }
`;

// Rückfrage in der Optik der Shell.
const ask = (shadow, text) => new Promise((done) => {
  const end = (v) => { d.close(); d.remove(); done(v); };
  const d = h("dialog", { style: "background:#232326;color:inherit;border:1px solid #3a3a40;border-radius:0;padding:14px;max-width:360px", oncancel: () => end(false) },
    h("p", { style: "margin:0 0 12px" }, text), h("div", { class: "row", style: "justify-content:flex-end" }, h("button", { onclick: () => end(false) }, document.documentElement.lang === "en" ? "Cancel" : "Abbrechen"), h("button", { class: "on", onclick: () => end(true) }, "OK")));
  shadow.append(d); d.showModal();
});

// ── Editor für 3D-Sets (Kap. 198.2). Kamera = Ort, Richtung (gier, nick) und „oben“; gerechnet wird im Node.
const add = (a, b, k = 1) => a.map((v, i) => v + k * b[i]);
const dot3 = (a, b) => a[0] * b[0] + a[1] * b[1] + a[2] * b[2];
const cross3 = (a, b) => [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]];
const unit3 = (a) => { const n = Math.hypot(...a); return n > 1e-9 ? a.map((v) => v / n) : null; };
// Bezugsachsen quer zu „oben“: vorn aus der z-Achse (sonst x), rechts dazu.
const ground = (up) => { const z = Math.abs(up[2]) < 0.9 ? [0, 0, 1] : [1, 0, 0]; const f = unit3(add(z, up, -dot3(z, up))); return [f, cross3(f, up)]; };
const forwardOf = (c) => { const [f, r] = ground(c.up); return add(add([0, 0, 0], add(f.map((v) => v * Math.cos(c.yaw)), r, Math.sin(c.yaw)), Math.cos(c.pitch)), c.up, Math.sin(c.pitch)); };
const anglesOf = (c, fwd) => { const [f, r] = ground(c.up); const h = dot3(fwd, c.up); c.pitch = Math.asin(Math.max(-1, Math.min(1, h))); c.yaw = Math.atan2(dot3(fwd, r), dot3(fwd, f)); };

function editor3d({ base, shadow, json, h: el, ask: confirm, show, say, errText, upload }) {
  let open = false, seq = Date.now() % 1e9, st = null, cam = null, person = null, floor = null, mode = "look", points = [], shownSeq = 0, viewSeq = 0, waiting = null, url = null;
  const send = async (request) => {
    const r = await fetch(`${base}/methods/set3d`, { method: "POST", headers: json, body: JSON.stringify({ request: JSON.stringify(request) }) }).catch((e) => ({ ok: false, text: async () => String(e) }));
    if (!r.ok) show(await errText(r));
    return r.ok;
  };
  const job = (action, more) => { const id = ++seq; return send({ seq: id, action, file: st?.info?.file, ...more }).then((ok) => { if (ok) tick(true); return ok && id; }); };
  const camera = () => ({ eye: cam.eye, target: add(cam.eye, forwardOf(cam)), up: cam.up, fov: Number(fov.value), near: Number(near.value) * st.info.radius, far: Number(far.value) >= 10 ? 1e9 : Number(far.value) * st.info.radius });
  // Beim Ziehen höchstens ein Auftrag unterwegs; die jüngste Stellung folgt danach.
  let busy = false, again = false;
  const render = async () => {
    if (!cam) return;
    if (busy) { again = true; return; }
    busy = true;
    viewSeq = await job("view", { camera: camera(), person, frontOnly: frontOnly.checked });
    if (!viewSeq) busy = false;
    marks();
  };
  const file = el("select"), sets = el("select"), state = el("div", { class: "meta" }), step = el("div", { class: "note" });
  const img = el("img", { alt: "", draggable: "false", hidden: true }), view = el("div", { class: "view", tabindex: "0" }, img);
  const slider = (label, min, max, st_, def) => { const i = el("input", { type: "range", min, max, step: st_, value: def, oninput: () => render() }); return [i, el("label", { class: "sl" }, el("span", {}, T(label)), i, el("span"))]; };
  const [fov, fovRow] = slider("e3d.fov", 20, 110, 1, 60), [near, nearRow] = slider("e3d.near", 0, 1, 0.01, 0), [far, farRow] = slider("e3d.far", 0.5, 10, 0.1, 10), [speed, speedRow] = slider("e3d.speed", 0.01, 0.3, 0.01, 0.06);
  speed.oninput = null;
  const frontOnly = el("input", { type: "checkbox", onchange: () => render() });
  const name = el("input", { type: "text", maxlength: "60", placeholder: T("e3d.name") });
  const marks = () => {
    view.querySelectorAll("b").forEach((b) => b.remove());
    if (!cam) return;
    const f = forwardOf(cam), r = unit3(cross3(f, cam.up)), d = cross3(f, r), focal = 0.5 / Math.tan((Number(fov.value) * Math.PI) / 360);
    for (const [p, cls] of [...points.map((p) => [p, ""]), ...(person ? [[person, "who"]] : [])]) {
      const rel = add(p, cam.eye, -1), z = dot3(rel, f);
      if (z <= 0) continue;
      const x = 0.5 + (dot3(rel, r) / z) * focal, y = 0.5 + ((dot3(rel, d) / z) * focal * 16) / 9;
      if (x >= 0 && x <= 1 && y >= 0 && y <= 1) view.append(el("b", { class: cls, style: `left:${x * 100}%;top:${y * 100}%` }));
    }
  };
  const setMode = (m) => {
    mode = m; points = [];
    for (const [b, v] of modes) b.classList.toggle("on", v === m);
    view.classList.toggle("pick", m !== "look");
    step.textContent = m === "floor" ? T("e3d.floorStep", { n: 1 }) : m === "person" ? T("e3d.personStep") : "";
    marks();
  };
  const modes = ["look", "floor", "person"].map((v) => [el("button", { onclick: () => setMode(v) }, T(`e3d.${v}`)), v]);
  const picked = (p) => {
    if (mode === "person") { person = p; setMode("look"); return render(); }
    points.push(p);
    if (points.length < 3) { step.textContent = T("e3d.floorStep", { n: points.length + 1 }); return marks(); }
    const [a, b, c] = points, ab = add(b, a, -1), ac = add(c, a, -1);
    let n = cross3(ab, ac);
    if (Math.hypot(...n) < 0.05 * Math.hypot(...ab) * Math.hypot(...ac)) { setMode("floor"); step.textContent = T("e3d.floorBad"); return; }
    n = unit3(n);
    if (dot3(n, add(cam.eye, a, -1)) < 0) n = n.map((v) => -v);
    const fwd = forwardOf(cam);
    cam.up = n; floor = a; anglesOf(cam, fwd); setMode("look"); render();
  };
  const move = (forward, right, upwards) => {
    if (!cam) return;
    const [f, r] = ground(cam.up), s = Number(speed.value) * st.info.radius;
    const ahead = add(f.map((v) => v * Math.cos(cam.yaw)), r, Math.sin(cam.yaw)), side = cross3(ahead, cam.up);
    cam.eye = add(add(add(cam.eye, ahead, forward * s), side, right * s), cam.up, upwards * s);
    render();
  };
  let from = null;
  view.addEventListener("pointerdown", (e) => {
    view.focus(); e.preventDefault();
    if (!cam) return;
    if (mode !== "look") {
      const r = img.getBoundingClientRect(), x = (e.clientX - r.left) / r.width, y = (e.clientY - r.top) / r.height;
      if (x < 0 || x > 1 || y < 0 || y > 1) return;
      // Mit bekanntem Boden steht die Person auf dieser Ebene, auch wenn ein Tisch davor die Füße verdeckt.
      if (mode === "person" && floor) {
        const f = forwardOf(cam), right = unit3(cross3(f, cam.up)), down = cross3(f, right), focal = 0.5 / Math.tan((Number(fov.value) * Math.PI) / 360);
        const ray = add(add(f, right, (x - 0.5) / focal), down, ((y - 0.5) * 9) / 16 / focal);
        const t = dot3(add(floor, cam.eye, -1), cam.up) / dot3(ray, cam.up);
        if (t > 0) { person = add(cam.eye, ray, t); setMode("look"); return render(); }
      }
      job("pick", { x, y }).then((id) => { waiting = id; });
      return;
    }
    from = [e.clientX, e.clientY]; view.setPointerCapture(e.pointerId);
  });
  view.addEventListener("pointermove", (e) => {
    if (!from) return;
    const k = (Number(fov.value) * Math.PI) / 180 / view.clientWidth;
    cam.yaw -= (e.clientX - from[0]) * k; cam.pitch = Math.max(-1.4, Math.min(1.4, cam.pitch + (e.clientY - from[1]) * k));
    from = [e.clientX, e.clientY]; render();
  });
  for (const ev of ["pointerup", "pointercancel"]) view.addEventListener(ev, () => { from = null; });
  view.addEventListener("wheel", (e) => { e.preventDefault(); move(e.deltaY < 0 ? 1 : -1, 0, 0); }, { passive: false });
  view.addEventListener("keydown", (e) => {
    const m = { w: [1, 0, 0], s: [-1, 0, 0], a: [0, -1, 0], d: [0, 1, 0], q: [0, 0, -1], e: [0, 0, 1] }[e.key.toLowerCase()];
    if (!m || e.ctrlKey || e.metaKey || e.altKey) return;
    e.preventDefault(); e.stopPropagation(); move(...m);
  });

  const loaded = () => {
    const r = st.recipe, { center, radius } = st.info;
    const c = r?.camera || st.info.camera, up = st.info.up;
    // glTF blickt üblicherweise nach -z, Aufnahmen nach +z.
    const ahead = st.info.mesh ? -1 : 1;
    cam = { eye: c?.eye || [center[0], center[1], center[2] - ahead * radius], up: c?.up || up, yaw: st.info.mesh ? Math.PI : 0, pitch: 0 };
    if (c) { anglesOf(cam, unit3(add(c.target, c.eye, -1))); fov.value = c.fov ?? 60; near.value = (c.near ?? 0) / radius; far.value = c.far >= 1e8 ? 10 : c.far / radius; }
    person = r?.person || null; floor = r?.floor || null; name.value = r?.name || ""; setMode("look"); render();
  };
  const fill = (sel, names) => { const sig = names.join("\n"); if (sel.dataset.sig !== sig) { const v = sel.value; sel.dataset.sig = sig; sel.replaceChildren(...names.map((n) => el("option", { value: n }, n.replace(/\.set3d\.json$/, "")))); if (names.includes(v)) sel.value = v; } };
  let timer = null, wantLoad = null, wantSave = null, ticking = false;
  const tick = async (soon) => {
    clearTimeout(timer);
    if (!open || ticking) { if (open) timer = setTimeout(tick, 60); return; }
    ticking = true;
    try {
      const r = await fetch(`${base}/params/set3dStatus`);
      if (r.ok) {
        st = JSON.parse((await r.json()).value);
        fill(file, st.files); fill(sets, st.sets);
        const done = st.seq;
        if (st.error && done !== shownSeq) { show(st.error); shownSeq = done; }
        if (wantLoad && done >= wantLoad) { wantLoad = null; if (!st.error && st.info?.file) loaded(); }
        if (waiting && done >= waiting) { waiting = null; if (st.pick?.point && st.pick.seq <= done) picked(st.pick.point); }
        if (wantSave && done >= wantSave) { wantSave = null; if (!st.error) say(T("e3d.saved", { n: st.saved })); }
        if (viewSeq && done >= viewSeq) {
          viewSeq = 0;
          if (!st.error) {
            const p = await fetch(`${base}/stream/set3dPreviewUrl`, { cache: "no-store" });
            if (p.ok) { const u = URL.createObjectURL(await p.blob()); img.src = u; img.hidden = false; if (url) URL.revokeObjectURL(url); url = u; }
          }
          busy = false;
          if (again) { again = false; render(); }
        }
        state.textContent = st.busy ? T("e3d.busy") : st.info?.file ? T("e3d.info", { p: Number(st.info.points).toLocaleString(), ms: st.info.renderMs ?? "–", h: st.info.holes ?? "–" }) : T("e3d.none");
      }
    } catch { /* nächster Takt */ }
    ticking = false;
    timer = setTimeout(tick, st?.busy || viewSeq || waiting || wantLoad || wantSave ? 80 : 1500);
  };
  const load = (action, more) => { busy = again = false; viewSeq = 0; cam = null; img.hidden = true; job(action, more).then((id) => { wantLoad = id; }); };
  const save = async () => {
    const n = name.value.trim();
    if (!cam || !n) return name.focus();
    if (st.sets.includes(`studio/${n}.set3d.json`) && !(await confirm(shadow, T("e3d.overwrite", { n })))) return;
    wantSave = await job("save", { name: n, camera: camera(), person, floor });
  };
  const pick = el("input", { type: "file", accept: ".ply,.glb", hidden: true, onchange: async () => {
    const f = pick.files[0]; pick.value = "";
    if (!f) return;
    if (!/\.(ply|glb)$/i.test(f.name)) return show(T("e3d.badType"));
    state.textContent = T("e3d.busy");
    const path = await upload(f);
    if (path) load("open", { file: path });
  } });
  const body = el("div", { hidden: true },
    el("div", { class: "row" }, el("span", {}, T("e3d.file")), el("div", { style: "width:280px" }, file), el("button", { onclick: () => file.value && load("open", { file: file.value }) }, T("e3d.load")), el("button", { onclick: () => pick.click() }, T("e3d.upload")), pick),
    el("div", { class: "row" }, el("span", {}, T("e3d.sets")), el("div", { style: "width:280px" }, sets), el("button", { onclick: () => sets.value && load("load", { name: sets.value }) }, T("e3d.edit"))),
    state,
    el("div", { class: "row" }, el("div", { class: "seg" }, modes.map((m) => m[0])), el("button", { onclick: () => { if (cam) { const fwd = forwardOf(cam); cam.up = cam.up.map((v) => -v); anglesOf(cam, fwd); render(); } } }, T("e3d.flip")), el("label", { class: "row", style: "margin:0" }, frontOnly, T("e3d.frontOnly"))),
    step, view, el("p", { class: "hint" }, T("e3d.move")), fovRow, speedRow, nearRow, farRow,
    el("div", { class: "row" }, el("div", { style: "width:280px" }, name), el("button", { class: "on", onclick: save }, T("e3d.save"))),
    el("p", { class: "hint" }, T("e3d.hint")));
  const toggle = el("button", { onclick: () => {
    open = !open; body.hidden = !open; toggle.textContent = T(open ? "e3d.close" : "e3d.open");
    if (open) tick(); else { clearTimeout(timer); busy = again = false; if (st?.info?.file) send({ seq: ++seq, action: "close" }); cam = null; img.hidden = true; }
  } }, T("e3d.open"));
  setMode("look");
  return { el: el("div", { class: "box e3d" }, el("h4", {}, T("e3d")), toggle, body), stop: () => clearTimeout(timer), resume: () => open && tick() };
}

class OmpVirtualStudioPanel extends HTMLElement {
  connectedCallback() {
    if (this.shadowRoot) return this._start();
    const base = `/api/v1/nodes/${this.getAttribute("node-id")}`;
    const shadow = this.attachShadow({ mode: "open" });
    const json = { "Content-Type": "application/json" };
    const banner = h("div", { class: "banner" });
    let bt = null;
    const show = (d) => { banner.textContent = T("fail", { d }); banner.classList.add("show"); clearTimeout(bt); bt = setTimeout(() => banner.classList.remove("show"), 6000); };
    const errText = async (r) => { const t = await r.text().catch(() => ""); try { return JSON.parse(t).error || t || r.status; } catch { return t || r.status; } };
    const call = async (m, body) => {
      const r = await fetch(`${base}/methods/${m}`, { method: "POST", headers: json, body: JSON.stringify(body || {}) }).catch((e) => ({ ok: false, text: async () => String(e) }));
      if (!r.ok) show(await errText(r));
      poll(); return r.ok;
    };
    // Regler senden höchstens einen Wert je 60 ms, der letzte gewinnt; bis zur Antwort überschreibt die Abfrage den Regler nicht.
    const pending = new Map(), held = new Map();
    let sending = false;
    const flush = async () => {
      if (sending) return;
      sending = true;
      while (pending.size) {
        const batch = [...pending]; pending.clear();
        for (const [n, value] of batch) {
          held.set(n, Date.now() + 1200);
          const r = await fetch(`${base}/params/${encodeURIComponent(n)}`, { method: "PATCH", headers: json, body: JSON.stringify({ value }) }).catch(() => null);
          if (!r || !r.ok) { held.delete(n); show(r ? await errText(r) : n); }
        }
        await new Promise((r) => setTimeout(r, 60));
      }
      sending = false;
    };
    const set = (n, v) => { held.set(n, Date.now() + 1200); pending.set(n, v); flush(); };

    const sync = []; // je Bedienelement: (Status) => Anzeige angleichen
    const free = (n, el) => !(held.get(n) > Date.now()) && shadow.activeElement !== el;
    const slider = (n) => {
      const [min, max, step, def, unit] = N[n];
      const label = T(n.startsWith("screen") ? "screen.tolerance" : n);
      const out = h("span"), inp = h("input", { type: "range", min, max, step, "aria-label": label, title: T("reset") });
      const text = (v) => { out.textContent = `${Number(v).toLocaleString(document.documentElement.lang || "de", { maximumFractionDigits: 1 })} ${unit}`; };
      const put = (v) => { inp.value = v; text(v); set(n, Number(v)); };
      inp.addEventListener("input", () => put(inp.value));
      inp.addEventListener("dblclick", () => put(def));
      sync.push((s) => { if (!(held.get(n) > Date.now())) { inp.value = s.settings[n]; text(s.settings[n]); } });
      return h("label", { class: "sl" }, h("span", {}, label), inp, out);
    };
    const number = (n, step) => {
      const inp = h("input", { type: "number", step: step || 1, onchange: () => set(n, Number(inp.value)) });
      sync.push((s) => { if (free(n, inp)) inp.value = s.settings[n]; });
      return h("label", { class: "fld" }, h("span", {}, T(n)), inp);
    };
    const choice = (n, options, label) => {
      const btns = options.map((o) => h("button", { "data-v": o, onclick: () => { mark(o); set(n, o); } }, label(o)));
      const mark = (v) => btns.forEach((b) => b.classList.toggle("on", b.dataset.v === v));
      sync.push((s) => { if (!(held.get(n) > Date.now())) mark(s.settings[n]); });
      return h("div", { class: "seg" }, btns);
    };
    const picture = (n, kind) => {
      const sel = h("select", { onchange: () => set(n, sel.value) });
      const fill = (images, cur) => {
        const names = [...(kind === "background" ? [] : [""]), ...((images || {})[kind] || [])];
        if (!names.includes(cur)) names.push(cur);
        const sig = names.join("\n");
        if (sel.dataset.sig !== sig) { sel.dataset.sig = sig; sel.replaceChildren(...names.map((v) => h("option", { value: v }, v === "" ? T("none") : T(v)))); }
        sel.value = cur;
      };
      const file = h("input", { type: "file", accept: "image/png,image/jpeg", hidden: true, onchange: () => { const f = file.files[0]; file.value = ""; if (f) upload(n, f); } });
      const up = h("button", { onclick: () => file.click() }, T("upload")), rm = h("button", { onclick: () => remove(n, sel.value) }, T("remove"));
      sync.push((s) => {
        if (free(n, sel)) fill(this._images, s.settings[n]);
        up.disabled = !store || busy; rm.disabled = !store || busy || !isFile(sel.value);
        up.title = rm.title = store ? "" : T("noStore", { d: mediaDir });
      });
      sel.addEventListener("change", () => { rm.disabled = !store || busy || !isFile(sel.value); });
      return h("div", {}, h("label", { class: "fld" }, h("span", {}, T(n)), sel), h("div", { class: "fld" }, h("span"), h("div", { class: "row", style: "margin:0 0 4px" }, up, rm, file)));
    };
    // ── Eigene Bilder: liegen im Dateispeicher (Ort, der den Medienordner des Nodes enthält), Uploads unter „studio/“.
    let store = null, mediaDir = "", busy = false; // store: { id, prefix } — prefix = Medienordner innerhalb des Orts
    const isFile = (v) => !!v && !v.startsWith("builtin:") && !v.startsWith("live:");
    const findStore = async () => {
      const m = await fetch(`${base}/params/mediaDir`); // einfacher Text, kein JSON wie „status“
      mediaDir = (m.ok && (await m.json()).value) || "";
      const r = await fetch("/api/v1/files/roots");
      if (!r.ok) return;
      const fits = (await r.json()).filter((x) => !x.readOnly && x.reachable && x.path && (mediaDir === x.path || mediaDir.startsWith(x.path + "/")));
      const best = fits.sort((a, b) => b.path.length - a.path.length)[0];
      store = best ? { id: best.id, prefix: mediaDir.slice(best.path.length).replace(/^\//, "") } : null;
    };
    const inStore = (name) => (store.prefix ? `${store.prefix}/${name}` : name);
    const working = async (fn) => {
      busy = true; if (this._st) sync.forEach((f) => f(this._st));
      try { await fn(); } catch (e) { show(String(e)); } finally { busy = false; await images(); await poll(); }
    };
    const upload = (n, f) => working(async () => {
      if (!/\.(png|jpe?g)$/i.test(f.name)) return show(T("badType"));
      const clean = f.name.normalize("NFC").replace(/[^\p{L}\p{N}._ -]/gu, "_").replace(/^\.+/, "") || "bild.png";
      const name = `studio/${clean}`;
      const send = (over) => fetch(`/api/v1/files/upload?root=${encodeURIComponent(store.id)}&path=${encodeURIComponent(inStore(name))}${over ? "&overwrite=1" : ""}`, { method: "POST", body: f });
      let r = await send(false);
      if (r.status === 409) { if (!(await ask(shadow, T("replaceAsk", { n: clean })))) return; r = await send(true); }
      if (!r.ok) return show(await errText(r));
      await images();
      const kind = n.split(".")[0];
      if (!(this._images?.[kind] || []).includes(name)) return show(T("notVisible"));
      if (await patch(n, name)) say(T("uploaded", { n: clean }));
    });
    const remove = (n, name) => working(async () => {
      if (!isFile(name) || !(await ask(shadow, T("removeAsk", { n: name })))) return;
      const send = (confirm) => fetch("/api/v1/files/delete", { method: "POST", headers: json, body: JSON.stringify({ root: store.id, paths: [inStore(name)], confirm }) });
      let r = await send(false), res = await r.json().catch(() => ({}));
      const items = () => res.plan?.items || res.items || [];
      if (!r.ok && items().some((i) => i.status === "confirm") && !items().some((i) => i.status === "blocked" || i.status === "locked")) {
        if (!(await ask(shadow, T("removeAnyway", { d: res.error })))) return;
        r = await send(true); res = await r.json().catch(() => ({}));
      }
      const failed = items().find((i) => i.status === "error");
      if (!r.ok || failed) return show(res.error || failed?.error || r.status);
      // Ebenen, die das Bild zeigten, auf die Vorgabe stellen.
      for (const k of ["background.image", "set.image", "front.image"]) if (this._st?.settings[k] === name) await patch(k, k === "background.image" ? "builtin:skyline" : "");
      say(T("removed", { n: name }));
    });
    const info = h("div", { class: "meta" });
    let it = null;
    const say = (text) => { info.textContent = text; clearTimeout(it); it = setTimeout(() => { info.textContent = ""; }, 6000); };

    const box = (title, ...kids) => h("div", { class: "box" }, h("h4", {}, title), kids);

    // ── Kontrollbild
    const img = h("img", { alt: "", hidden: true }), empty = h("div", { class: "empty" }, T("noPicture"));
    const idleMark = h("div", { class: "idlemark", hidden: true, title: T("idle") }, T("idleMark"));
    const mon = h("div", { class: "mon" }, img, empty, h("div", { class: "tip" }, T("picking")), idleMark);
    let view = "program", before = null;
    const views = ["program", "source", "matte", "backdrop"].map((v) => h("button", { "data-v": v, class: v === view ? "on" : "", onclick: () => { stopPick(false); stopEdit(false); setView(v); } }, T(v)));
    const setView = (v) => { view = v; views.forEach((b) => b.classList.toggle("on", b.dataset.v === v)); set("preview.view", v); };
    const pickBtn = h("button", { onclick: () => (before === null ? startPick() : stopPick(true)) }, T("pick"));
    const startPick = () => { stopEdit(true); before = view; mon.classList.add("pick"); pickBtn.classList.add("on"); setView("source"); };
    const stopPick = (back) => { if (before === null) return; const b = before; before = null; mon.classList.remove("pick"); pickBtn.classList.remove("on"); if (back) setView(b); };
    mon.addEventListener("click", async (e) => {
      if (before === null || !img.naturalWidth) return;
      // Bildfläche innerhalb des Rahmens (object-fit: contain)
      const r = img.getBoundingClientRect(), k = Math.min(r.width / img.naturalWidth, r.height / img.naturalHeight);
      const x = (e.clientX - r.left - (r.width - img.naturalWidth * k) / 2) / (img.naturalWidth * k), y = (e.clientY - r.top - (r.height - img.naturalHeight * k) / 2) / (img.naturalHeight * k);
      if (x < 0 || x > 1 || y < 0 || y > 1) return;
      if (await call("pickColor", { x, y })) stopPick(true);
    });
    const meta = h("div", { class: "meta" }), note = h("div", { class: "note" });

    // ── Freistellen
    const swatch = h("span", { class: "sw" });
    const plateBtn = h("button", { onclick: () => call(this._st?.plate ? "clearPlate" : "capturePlate") }, T("plate"));
    const fine = h("input", { type: "checkbox", onchange: () => set("matte.quality", fine.checked ? "full" : "half") });
    const keyBox = box(T("key"), h("div", { class: "row" }, swatch, pickBtn, h("button", { onclick: () => call("autoColor") }, T("auto")), plateBtn),
      ["key.tolerance", "key.softness", "key.spill", "key.shadow"].map(slider),
      h("details", {}, h("summary", {}, T("more")), ["key.range", "key.spillRange", "matte.smooth"].map(slider), h("label", { class: "row" }, fine, T("fine")), h("p", { class: "hint" }, T("plateHint"))));
    const personBox = box(T("key"), ["person.softness", "person.shrink", "person.every"].map(slider));
    const cropBox = box(T("crop"), ["crop.left", "crop.right", "crop.top", "crop.bottom"].map(slider));

    // ── Monitorflächen: Ecken ziehen im Bild „Hintergrund“, erst „Speichern“ übernimmt sie.
    const NS = "http://www.w3.org/2000/svg";
    const poly = document.createElementNS(NS, "polygon"), svg = document.createElementNS(NS, "svg");
    svg.setAttribute("viewBox", "0 0 1 1"); svg.setAttribute("preserveAspectRatio", "none"); svg.append(poly);
    let edit = null; // { n, q, back, box }
    const handles = [0, 1, 2, 3].map((i) => h("i", {
      onpointerdown: (e) => { e.target.setPointerCapture(e.pointerId); e.preventDefault(); },
      onpointermove: (e) => {
        if (!edit || !e.target.hasPointerCapture(e.pointerId)) return;
        const r = quad.getBoundingClientRect(), c = (v) => Math.max(0, Math.min(1, v));
        edit.q[i] = [c((e.clientX - r.left) / r.width), c((e.clientY - r.top) / r.height)];
        drawQuad();
      },
    }));
    const quad = h("div", { class: "quad", hidden: true }, svg, handles);
    mon.append(quad);
    const drawQuad = () => {
      if (!edit) return;
      // Deckungsgleich mit der Bildfläche im Rahmen (object-fit: contain).
      const W = mon.clientWidth, H = mon.clientHeight, iw = img.naturalWidth || 16, ih = img.naturalHeight || 9, k = Math.min(W / iw, H / ih);
      Object.assign(quad.style, { left: `${(W - iw * k) / 2}px`, top: `${(H - ih * k) / 2}px`, width: `${iw * k}px`, height: `${ih * k}px` });
      poly.setAttribute("points", edit.q.map((p) => p.join(",")).join(" "));
      edit.q.forEach((p, i) => { handles[i].style.left = `${p[0] * 100}%`; handles[i].style.top = `${p[1] * 100}%`; });
    };
    const stopEdit = (back) => {
      if (!edit) return;
      const e = edit; edit = null; quad.hidden = true; e.box.classList.remove("editing");
      if (back) setView(e.back);
    };
    const startEdit = (n, box) => {
      stopPick(true); stopEdit(true);
      const found = this._st?.screens?.[n - 1]?.corners;
      edit = { n, box, back: view, q: (found || [[0.3, 0.25], [0.7, 0.25], [0.7, 0.65], [0.3, 0.65]]).map((p) => [...p]) };
      box.classList.add("editing"); setView("backdrop"); quad.hidden = false; drawQuad();
    };
    const convex = (q) => [0, 1, 2, 3].every((i) => { const a = q[i], b = q[(i + 1) % 4], c = q[(i + 2) % 4]; return (b[0] - a[0]) * (c[1] - b[1]) - (b[1] - a[1]) * (c[0] - b[0]) > 1e-4; });
    const patch = async (n, value) => {
      const r = await fetch(`${base}/params/${encodeURIComponent(n)}`, { method: "PATCH", headers: json, body: JSON.stringify({ value }) }).catch(() => null);
      if (!r || !r.ok) show(r ? await errText(r) : n);
      return !!r && r.ok;
    };
    const saveQuad = async () => {
      if (!edit) return;
      if (!convex(edit.q)) return show(T("cornersBad"));
      if (await patch(`screen${edit.n}.corners`, edit.q.map((p) => p.map((v) => v.toFixed(4)).join(",")).join(";"))) { stopEdit(true); poll(); }
    };
    const screenPart = (n) => {
      const name = (k) => `screen${n}.${k}`;
      const select = (k, options) => {
        const sel = h("select", { onchange: () => { stopEdit(true); set(name(k), sel.value); } }, options.map((o) => h("option", { value: o }, T(o))));
        sync.push((s) => { if (free(name(k), sel)) sel.value = s.settings[name(k)]; });
        return h("label", { class: "fld" }, h("span", {}, T(`screen.${k}`)), sel);
      };
      const state = h("div", { class: "meta" });
      const editBtn = h("button", { onclick: () => startEdit(n, part) }, T("corners"));
      const rest = h("div", {}, slider(name("tolerance")), select("fit", ["cover", "stretch"]), h("div", { class: "row" }, editBtn,
        h("button", { class: "edit on", onclick: saveQuad }, T("cornersSave")), h("button", { class: "edit", onclick: () => stopEdit(true) }, T("cancel")),
        h("button", { onclick: async () => { stopEdit(true); if (await patch(name("corners"), "")) poll(); } }, T("cornersAuto"))), state);
      const part = h("div", {}, h("h4", {}, T("screen", { n })), select("color", ["off", "green", "blue", "free"]), rest);
      sync.push((s) => {
        const on = s.settings[name("color")] !== "off", info = s.screens?.[n - 1];
        rest.hidden = !on;
        state.textContent = on && info ? `${T(info.corners ? "found" : "missing")} · ${T(info.input ? "signal" : "noSignal")}` : "";
      });
      return part;
    };
    const screenBox = box(T("screens"), screenPart(1), screenPart(2), h("p", { class: "hint" }, T("screensHint")));

    // ── Studio und Kamera
    const layerDetail = h("details", {}, h("summary", {}, T("more")),
      h("h4", {}, T("background.image")), ["background.depth", "background.floor"].map(slider), h("h4", {}, T("set.image")), ["set.depth", "set.floor"].map(slider), h("h4", {}, T("front.image")), slider("front.depth"), slider("scene.margin"));
    const setSel = picture("set.image", "set"), frontSel = picture("front.image", "front");
    sync.push((s) => { const live = s.settings["background.image"] === "live:blur"; for (const f of [setSel, frontSel]) f.querySelector("select").disabled = live; });
    const studioBox = box(T("studio"), picture("background.image", "background"), slider("background.blur"), setSel, frontSel, layerDetail, info, h("p", { class: "hint" }, T("imgHint")));

    const dot = h("div", { class: "dot" }), pad = h("div", { class: "pad", title: T("padHint") }, dot);
    const place = (x, y) => { dot.style.left = `${50 + x / 2}%`; dot.style.top = `${50 - y / 2}%`; };
    const sx = slider("camera.x"), sy = slider("camera.y");
    let drag = false;
    const move = (e) => {
      const r = pad.getBoundingClientRect(), c = (v) => Math.round(Math.max(-100, Math.min(100, v)));
      const x = c(((e.clientX - r.left) / r.width) * 200 - 100), y = c(100 - ((e.clientY - r.top) / r.height) * 200);
      place(x, y); set("camera.x", x); set("camera.y", y);
    };
    pad.addEventListener("pointerdown", (e) => { drag = true; pad.setPointerCapture(e.pointerId); move(e); e.preventDefault(); });
    pad.addEventListener("pointermove", (e) => drag && move(e));
    for (const ev of ["pointerup", "pointercancel"]) pad.addEventListener(ev, () => { drag = false; });
    sync.push((s) => { if (!drag && !(held.get("camera.x") > Date.now())) place(s.settings["camera.x"], s.settings["camera.y"]); });
    const move2 = h("div", {}, slider("camera.amount"), slider("camera.period"));
    const imageLine = h("span", { class: "meta" });
    const imageBox = h("div", { class: "row" }, imageLine, h("button", { onclick: () => call("setReference") }, T("imageZero")));
    sync.push((s) => {
      imageBox.hidden = s.settings["camera.source"] !== "image";
      imageLine.textContent = s.imagePoints > 0 ? `${T("imageOn")} (${s.imagePoints})` : T("imageLost");
    });
    const trackLine = h("span", { class: "meta" });
    const track = h("div", {}, h("div", { class: "row" }, trackLine, h("button", { onclick: () => call("setReference") }, T("reference"))),
      number("tracking.port"), number("tracking.camera"), slider("tracking.delayMs"), number("tracking.distance", 0.1), number("tracking.fovWide", 0.1), number("tracking.fovTele", 0.1), number("tracking.rawWide"), number("tracking.rawTele"));
    const ptzLine = h("p", { class: "hint" });
    sync.push((s) => { ptzLine.textContent = s.ptzAddress ? T("ptzHint", { a: s.ptzAddress }) : ""; });
    const camBox = box(T("camera"), choice("camera.source", ["manual", "drift", "person", "tracking", "image"], T), h("div", { class: "cam", style: "margin-top:8px" },
      h("div", {}, pad, h("div", { class: "row" }, h("button", { onclick: () => call("setPose", { x: 0, y: 0, zoom: 100 }) }, T("center")))), h("div", {}, sx, sy, slider("camera.zoom"), slider("camera.time"), move2)), track, imageBox, ptzLine);

    // ── Voreinstellungen
    const nameIn = h("input", { type: "text", maxlength: 40, placeholder: T("name") }), list = h("div");
    const save = async () => {
      const n = nameIn.value.trim();
      if (!n || ((this._st?.presets || []).includes(n) && !(await ask(shadow, T("overwrite", { n }))))) return;
      if (await call("savePreset", { name: n })) nameIn.value = "";
    };
    const preBox = box(T("presets"), list, h("div", { class: "pre" }, nameIn, h("button", { onclick: save }, T("save"))));
    let preSig = null;
    sync.push((s) => {
      if (preSig === s.presets.join("\n")) return;
      preSig = s.presets.join("\n");
      list.replaceChildren(...(s.presets.length ? s.presets.map((n) => h("div", { class: "pre" }, h("span", { title: n }, n), h("button", { onclick: () => call("recallPreset", { name: n }) }, T("recall")),
        h("button", { onclick: async () => { if (await ask(shadow, T("delAsk", { n }))) call("deletePreset", { name: n }); } }, T("del")))) : [h("p", { class: "hint", style: "margin:0 0 6px" }, T("noPresets"))]));
    });

    const modeSeg = choice("mode", ["chroma", "person", "bypass"], (m) => T(`mode.${m}`));
    sync.push((s) => {
      const c = s.settings, mode = c.mode;
      const person = modeSeg.children[1];
      person.disabled = !s.personAvailable; person.title = s.personAvailable ? "" : T("noModel");
      keyBox.hidden = mode !== "chroma"; personBox.hidden = mode !== "person"; cropBox.hidden = studioBox.hidden = camBox.hidden = screenBox.hidden = mode === "bypass";
      drawQuad();
      move2.hidden = !["drift", "person"].includes(c["camera.source"]); track.hidden = c["camera.source"] !== "tracking";
      const y = (c["key.y"] - 64) / 876, cb = (c["key.cb"] - 512) / 896, cr = (c["key.cr"] - 512) / 896, b = (v) => Math.round(255 * Math.max(0, Math.min(1, v)));
      swatch.style.background = `rgb(${b(y + 1.5748 * cr)},${b(y - 0.1873 * cb - 0.4681 * cr)},${b(y + 1.8556 * cb)})`;
      plateBtn.textContent = T(s.plate ? "plateOn" : "plate"); plateBtn.classList.toggle("on", s.plate);
      if (free("matte.quality", fine)) fine.checked = c["matte.quality"] === "full";
      const t = s.stats;
      idleMark.hidden = !t.idle;
      meta.textContent = t.idle ? T("idle") : T("cpu", { ms: t.frameMs, p: t.corePercent, d: t.dropped });
      note.textContent = [...(s.videoMode.startsWith("abgelehnt") ? [s.videoMode] : []), ...s.notice].join(" · ");
      const p = s.tracking.sample;
      trackLine.textContent = s.tracking.active && p ? `${T("trackOn")}: ${p.pan.toFixed(1)}° / ${p.tilt.toFixed(1)}° · ${p.zoom}` : T("trackOff");
      if (before === null && !edit && view !== s.view && !(held.get("preview.view") > Date.now())) { view = s.view; views.forEach((x) => x.classList.toggle("on", x.dataset.v === view)); }
    });

    const splatUpload = async (f) => {
      if (!store) { show(T("noStore", { d: mediaDir })); return null; }
      const clean = f.name.normalize("NFC").replace(/[^\p{L}\p{N}._ -]/gu, "_").replace(/^\.+/, "") || "szene.ply";
      const name = `studio/${clean}`;
      const put = (over) => fetch(`/api/v1/files/upload?root=${encodeURIComponent(store.id)}&path=${encodeURIComponent(inStore(name))}${over ? "&overwrite=1" : ""}`, { method: "POST", body: f });
      let r = await put(false);
      if (r.status === 409) { if (!(await ask(shadow, T("replaceAsk", { n: clean })))) return null; r = await put(true); }
      if (!r.ok) { show(await errText(r)); return null; }
      return name;
    };
    const set3d = editor3d({ base, shadow, json, h, ask, show, say, errText, upload: splatUpload });

    shadow.append(h("style", {}, STYLE), banner, h("div", { class: "cols" },
      h("div", {}, mon, h("div", { class: "row" }, h("div", { class: "seg", title: T("viewHint") }, views)), meta, note, box(T("mode"), modeSeg), preBox),
      h("div", {}, keyBox, personBox, studioBox, screenBox, camBox, cropBox)), set3d.el);

    const param = async (n) => { const r = await fetch(`${base}/params/${n}`); return r.ok ? JSON.parse((await r.json()).value) : null; };
    const poll = async () => {
      try {
        const s = await param("status");
        if (!s) return;
        this._st = s;
        sync.forEach((f) => f(s));
      } catch { /* nächster Takt */ }
    };
    const images = async () => { try { this._images = await param("images"); } catch { /* bleibt */ } };
    let url = null;
    const frame = async () => {
      while (this._run) {
        const t = Date.now();
        try {
          const r = document.hidden ? null : await fetch(`${base}/stream/previewUrl`, { cache: "no-store" });
          if (r && r.ok && (r.headers.get("Content-Type") || "").startsWith("image/")) {
            const u = URL.createObjectURL(await r.blob());
            img.src = u; await img.decode().catch(() => {});
            if (url) URL.revokeObjectURL(url);
            url = u;
          }
          const live = !!(r && r.ok) && this._st?.flowing !== false;
          if (r) { img.hidden = !live; empty.hidden = live; }
        } catch { /* nächster Versuch */ }
        await new Promise((r) => setTimeout(r, Math.max(30, 150 - (Date.now() - t))));
      }
    };
    this._set3d = set3d;
    this._start = () => {
      this._run = true;
      findStore().catch(() => {}); images().then(poll); frame(); set3d.resume();
      this._t = [setInterval(poll, 700), setInterval(images, 10000)];
    };
    this._start();
  }
  disconnectedCallback() { this._set3d?.stop(); this._run = false; (this._t || []).forEach(clearInterval); }
}
if (!customElements.get("omp-virtual-studio-panel")) customElements.define("omp-virtual-studio-panel", OmpVirtualStudioPanel);
