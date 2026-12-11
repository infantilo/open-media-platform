// i18n (de/en): Sprache aus <html lang> (setzt die Shell, ui/shell/i18n.ts),
// Fallback Deutsch. Eigenes Mini-t(), weil Node-Bundles keine Shell-Imports nutzen.
const T = (() => {
  const D = {
    de: {
        "x.choose": "— auswählen —",
        "mvc.modeFree": "Freies Layout",
        "mvc.modeGrid": "Raster",
        "mvc.mode": "Anordnung",
        "mvc.count": "Kacheln",
        "mvc.addMeter": "+ Pegel",
        "mvc.lowLatency": "Low Latency",
        "mvc.lowLatencyHint": "Geringste Verzögerung: Kacheln ungedrosselt und ohne Haltepuffer, Vorschau mit 25 statt 5 Bildern/s. Braucht mehr CPU. Wirkt nach „Speichern“.",
        "mvc.orientation": "Pegelbalken je Kante",
        "mvc.horizontal": "waagrecht",
        "mvc.vertical": "senkrecht",
        "mvc.left": "links",
        "mvc.right": "rechts",
        "mvc.top": "oben",
        "mvc.bottom": "unten",
        "mvc.edge": "Kante",
        "mvc.label": "Beschriftung",
        "mvc.removeMeter": "Pegel entfernen",
        "mvc.audioSource": "Audioquelle",
        "mvc.meter": "Pegel",
        "mvc.routable": "Über X/Y-Panel schaltbar",
        "mvc.routableHint": "Die Kachel erscheint als eigenes Ziel (Bild, mit Pegel auch Ton). Mit Pegel in der Kachel immer an.",
        "mvc.pipMeter": "Pegel in der Kachel",
        "mvc.companion": "Automatisch: Ton zum Bild",
        "mvc.byFollow": "Automatisch: nach Tag",
        "mvc.follow": "Ton nach Tag/Name",
        "mvc.followHint": "Tag oder Namensteil, z. B. ST-PT; mehrere mit Komma (alle müssen passen)",
        "mvc.side": "Seite",
        "mvc.channels": "Kanäle",
        "mvc.allChannels": "Alle",
        "mvc.firstChannel": "Ab Kanal",
        "mvc.applyAll": "Für alle Kacheln übernehmen",
        "mvc.settings": "Einstellungen",
        "mvc.settingsTitle": "Leinwand, Layouts und Optionen",
        "mvc.close": "Schließen",
        "mvc.burn": "Untertitel ins PGM-Bild einbrennen",
        "mvc.burnHint": "Aus (Standard): der Untertitel erscheint nur als Overlay in der Vorschau und spart Rechenzeit. An: er wird zusätzlich in den echten PGM-Ausgang gerendert (Aux-Eingang „Untertitel“ muss verbunden sein).",
        "mvc.26bc42": "Leinwand\n            ",
        "mvc.f30ff5": "+ PIP",
        "mvc.3ee601": "Beim Ziehen der Größenänderungs-Ecke bleibt das aktuelle Breite/Höhe-Verhältnis der Kachel erhalten, statt frei verzerrbar zu sein.",
        "mvc.2fe42e": " Seitenverhältnis beim Ziehen beibehalten\n          ",
        "mvc.6e5595": "Neu laden",
        "mvc.b97d23": "Speichern",
        "mvc.e7e31a": "Gespeicherte Layouts\n            ",
        "mvc.1e116b": "— auswählen —",
        "mvc.2ac895": "Das ausgewählte gespeicherte Layout als aktuelles Layout übernehmen und sofort anwenden.",
        "mvc.c450c6": "Anwenden",
        "mvc.ad983a": "Das ausgewählte gespeicherte Layout endgültig löschen.",
        "mvc.1010b0": "Löschen",
        "mvc.69c4c0": "Das ausgewählte gespeicherte Layout als JSON-Datei herunterladen.",
        "mvc.0095a9": "Export",
        "mvc.32d4bc": "Name für neues Layout",
        "mvc.b80ac8": "Das aktuell im Editor angezeigte Layout unter diesem Namen ablegen (überschreibt einen gleichnamigen Eintrag).",
        "mvc.024bb3": "Speichern als …",
        "mvc.6a5ccd": "Eine zuvor exportierte Layout-Datei (.json) importieren.",
        "mvc.3331b7": "\n            Import\n            ",
        "mvc.4446bb": "Lädt …",
        "mvc.2b891b": "Laden fehlgeschlagen: {p0}",
        "mvc.b55aba": "Speichert …",
        "mvc.616d9c": "Speichern fehlgeschlagen: {p0}",
        "mvc.d88dae": "Gespeichert.",
        "mvc.e7452a": "Kein gespeichertes Layout ausgewählt.",
        "mvc.040f62": "Wendet an …",
        "mvc.7bbb64": "Anwenden fehlgeschlagen: {p0}",
        "mvc.5f37b7": "Layout „{p0}\" angewendet.",
        "mvc.2e04c4": "Gespeichertes Layout „{p0}\" wirklich löschen?",
        "mvc.ca71a2": "Löscht …",
        "mvc.05f6da": "Löschen fehlgeschlagen: {p0}",
        "mvc.062b66": "Layout „{p0}\" gelöscht.",
        "mvc.5a6db4": "Kein gespeichertes Layout zum Exportieren ausgewählt.",
        "mvc.edc754": "Layout „{p0}\" exportiert.",
        "mvc.885464": "Name für \"Speichern als …\" fehlt.",
        "mvc.0c6337": "Layout „{p0}\" existiert bereits — überschreiben?",
        "mvc.2237b3": "Layout „{p0}\" gespeichert.",
        "mvc.e7dba3": "Import fehlgeschlagen: Datei ist kein gültiges JSON ({p0})",
        "mvc.397ffc": "Import fehlgeschlagen: Datei enthält kein gültiges Layout-Dokument.",
        "mvc.75338e": "Name für das importierte Layout:",
        "mvc.74aa7e": "Ungespeicherte Änderungen.",
        "mvc.715d8e": "{p0} (nicht gefunden)",
        "mvc.28ba47": "— keine Quelle —",
        "mvc.5751b0": "kein Signal",
        "mvc.9cd414": "Kachel entfernen",
        "mvc.f82c39": "Größe ändern",
        "mvc.0d7350": "Noch keine Kachel — \"+ PIP\" anklicken.",
        "mvc.fb71d8": "Kachel anklicken, um sie zu bearbeiten.",
        "mvc.d3402e": "Quelle",
        "mvc.526407": "Breite",
        "mvc.46f51f": "Höhe"
    },
    en: {
        "mvc.settings": "Settings",
        "mvc.settingsTitle": "Canvas, layouts and options",
        "mvc.close": "Close",
        "mvc.burn": "Burn subtitles into the PGM picture",
        "mvc.burnHint": "Off (default): the subtitle only appears as an overlay in the preview and saves processing. On: it is additionally rendered into the real PGM output (the aux input “Subtitle” must be connected).",
        "x.choose": "— choose —",
        "mvc.modeFree": "Free layout",
        "mvc.modeGrid": "Grid",
        "mvc.mode": "Arrangement",
        "mvc.count": "Tiles",
        "mvc.addMeter": "+ Meter",
        "mvc.lowLatency": "Low latency",
        "mvc.lowLatencyHint": "Lowest delay: tiles unthrottled and without hold buffers, preview at 25 instead of 5 frames/s. Needs more CPU. Takes effect after “Save”.",
        "mvc.orientation": "Meter bars per edge",
        "mvc.horizontal": "horizontal",
        "mvc.vertical": "vertical",
        "mvc.left": "left",
        "mvc.right": "right",
        "mvc.top": "top",
        "mvc.bottom": "bottom",
        "mvc.edge": "Edge",
        "mvc.label": "Label",
        "mvc.removeMeter": "Remove meter",
        "mvc.audioSource": "Audio source",
        "mvc.meter": "Meter",
        "mvc.routable": "Routable from the X/Y panel",
        "mvc.routableHint": "The picture appears as its own destination (video, with a meter also audio). Always on with a meter inside the picture.",
        "mvc.pipMeter": "Meter inside the picture",
        "mvc.companion": "Automatic: audio of the video",
        "mvc.byFollow": "Automatic: by tag",
        "mvc.follow": "Audio by tag/name",
        "mvc.followHint": "Tag or part of the name, e.g. ST-PT; separate several with commas (all must match)",
        "mvc.side": "Side",
        "mvc.channels": "Channels",
        "mvc.allChannels": "All",
        "mvc.firstChannel": "From channel",
        "mvc.applyAll": "Apply to all pictures",
        "mvc.26bc42": "Canvas\n            ",
        "mvc.f30ff5": "+ PIP",
        "mvc.3ee601": "When dragging the resize corner the current width/height ratio of the tile is kept instead of being freely distortable.",
        "mvc.2fe42e": " Keep aspect ratio while dragging\n          ",
        "mvc.6e5595": "Reload",
        "mvc.b97d23": "Save",
        "mvc.e7e31a": "Saved layouts\n            ",
        "mvc.1e116b": "— choose —",
        "mvc.2ac895": "Take the selected saved layout as the current layout and apply it immediately.",
        "mvc.c450c6": "Apply",
        "mvc.ad983a": "Delete the selected saved layout permanently.",
        "mvc.1010b0": "Delete",
        "mvc.69c4c0": "Download the selected saved layout as a JSON file.",
        "mvc.0095a9": "Export",
        "mvc.32d4bc": "Name for new layout",
        "mvc.b80ac8": "Store the layout currently shown in the editor under this name (overwrites an entry of the same name).",
        "mvc.024bb3": "Save as …",
        "mvc.6a5ccd": "Import a previously exported layout file (.json).",
        "mvc.3331b7": "\n            Import\n            ",
        "mvc.4446bb": "Loading …",
        "mvc.2b891b": "Loading failed: {p0}",
        "mvc.b55aba": "Saving …",
        "mvc.616d9c": "Saving failed: {p0}",
        "mvc.d88dae": "Saved.",
        "mvc.e7452a": "No saved layout selected.",
        "mvc.040f62": "Applying …",
        "mvc.7bbb64": "Applying failed: {p0}",
        "mvc.5f37b7": "Layout “{p0}” applied.",
        "mvc.2e04c4": "Really delete saved layout “{p0}”?",
        "mvc.ca71a2": "Deleting …",
        "mvc.05f6da": "Deleting failed: {p0}",
        "mvc.062b66": "Layout “{p0}” deleted.",
        "mvc.5a6db4": "No saved layout selected for export.",
        "mvc.edc754": "Layout “{p0}” exported.",
        "mvc.885464": "Name for “Save as …” missing.",
        "mvc.0c6337": "Layout “{p0}” already exists — overwrite?",
        "mvc.2237b3": "Layout “{p0}” saved.",
        "mvc.e7dba3": "Import failed: file is not valid JSON ({p0})",
        "mvc.397ffc": "Import failed: file does not contain a valid layout document.",
        "mvc.75338e": "Name for the imported layout:",
        "mvc.74aa7e": "Unsaved changes.",
        "mvc.715d8e": "{p0} (not found)",
        "mvc.28ba47": "— no source —",
        "mvc.5751b0": "no signal",
        "mvc.9cd414": "Remove tile",
        "mvc.f82c39": "Resize",
        "mvc.0d7350": "No tile yet — click \"+ PIP\".",
        "mvc.fb71d8": "Click a tile to edit it.",
        "mvc.d3402e": "Source",
        "mvc.526407": "Width",
        "mvc.46f51f": "Height"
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

// Node-UI-Bundle des manuell konfigurierten Multiviewers (Nutzerauftrag
// 2026-08-20: "layout editor, selektierbare quellen, dynamische anzahl an
// pip's. tally und umd pro pip"). Gleiches Muster wie
// omp-video-mixer-me/omp-audio-mixer: eigenständiges Custom-Element-
// Bundle, kein Framework/Import (ui/kit/design-tokens.css sind bereits
// von der Shell geladen, `var(--omp-*)` durchdringt die Shadow-DOM-
// Grenze, s. dortiger Kommentar), generische Node-Proxy-API
// (`/api/v1/nodes/<id>/state`, `/params/<name>`).
//
// **Explizites Speichern statt Live-Apply pro Drag-Schritt** (Nutzer-
// Feedback aus einer früheren Sitzung, Flow-Editor-Workflow-Bearbeitung:
// "Editoren brauchen ein explizites Speichern, kein PUT pro Klick") —
// Drag/Resize/Formularänderungen ändern nur den lokalen Entwurf
// (`this._layout`), erst der "Speichern"-Klick sendet `POST .../state`.
// Zusätzlicher praktischer Grund hier: jede Layout-Änderung baut auf dem
// Node die GESAMTE GStreamer-Pipeline neu auf (`pipeline.rs`-Moduldoku)
// — ein Rebuild pro Drag-Pixel wäre nicht nur unnötig, sondern sichtbar
// ruckelig.
//
// Layout-Koordinaten sind Pixel der konfigurierten Leinwand
// (canvasWidth/canvasHeight, Default 1280×720) — die Editor-Fläche
// selbst ist nur eine skalierte Voransicht (EDITOR_WIDTH fest, Höhe
// ergibt sich aus dem Seitenverhältnis).

const EDITOR_WIDTH = 720;
const MIN_PIP_SIZE = 32; // muss zu pipeline::MIN_PIP_SIZE passen (Rust-Konstante, hier dupliziert wie MS_PER_TRANS_FRAME im Mixer-Bundle — kein Framework-Zwang, s. Moduldoku).
const RESIZE_HANDLE_PX = 14;

const MAX_GRID = 36;
const MAX_METERS = 64;
const EDGES = ["left", "right", "top", "bottom"];
const DEFAULT_ORIENTATION = { left: "vertical", right: "vertical", top: "horizontal", bottom: "horizontal" };

function defaultLayout() {
  return withDefaults({ canvasWidth: 1280, canvasHeight: 720, pips: [] });
}

// Der Node lässt leere Felder weg.
function withDefaults(l) {
  l.pips ||= [];
  l.meters ||= [];
  l.meterOrientation = { ...DEFAULT_ORIENTATION, ...l.meterOrientation };
  return l;
}

// --- Geometrie: Nachbildung von src/layout.rs, damit der Editor ungespeicherte Entwürfe richtig zeigt.
// ui/geometry_test.ts und der Rust-Test `geometry_fixture` prüfen beide gegen dieselben Fälle.

const even = (v) => Math.trunc(Math.max(0, v)) & ~1;
const MAX_STRIP_SHARE = 0.3;

function arrangeMeters(cw, ch, edges, orientations) {
  const unit = ch / 720;
  const cells = edges.map(() => ({ x: 0, y: 0, width: 2, height: 2 }));
  const members = (edge) => edges.flatMap((e, i) => (e === edge ? [i] : []));
  let topHeight = 0;
  let bottomHeight = 0;
  for (const edge of ["top", "bottom"]) {
    const ids = members(edge);
    const n = ids.length;
    if (!n) continue;
    const flat = orientations[edge] === "horizontal";
    const cols = flat ? clamp(Math.floor(cw / (300 * unit)), 1, n) : n;
    const rows = Math.ceil(n / cols);
    const cellH = Math.max(2, even(Math.min(flat ? 40 * unit : 160 * unit, (ch * MAX_STRIP_SHARE) / rows)));
    const height = cellH * rows;
    const y0 = edge === "top" ? 0 : ch - height;
    const cellW = Math.max(2, even(flat ? cw / cols : Math.min(48 * unit, cw / cols)));
    const x0 = even((cw - cellW * cols) / 2);
    ids.forEach((i, k) => (cells[i] = { x: x0 + (k % cols) * cellW, y: y0 + Math.floor(k / cols) * cellH, width: cellW, height: cellH }));
    if (edge === "top") topHeight = height;
    else bottomHeight = height;
  }
  const middle = Math.max(2, ch - topHeight - bottomHeight);
  let leftWidth = 0;
  let rightWidth = 0;
  for (const edge of ["left", "right"]) {
    const ids = members(edge);
    const n = ids.length;
    if (!n) continue;
    const vertical = orientations[edge] === "vertical";
    const cellW = Math.max(2, even(vertical ? Math.min(40 * unit, (cw * MAX_STRIP_SHARE) / n) : Math.min(200 * unit, cw * MAX_STRIP_SHARE)));
    const cellH = vertical ? middle & ~1 : Math.max(2, even(Math.min(44 * unit, middle / n)));
    const width = vertical ? cellW * n : cellW;
    const x0 = edge === "left" ? 0 : cw - width;
    ids.forEach((i, k) => (cells[i] = { x: x0 + (vertical ? k * cellW : 0), y: topHeight + (vertical ? 0 : k * cellH), width: cellW, height: cellH }));
    if (edge === "left") leftWidth = width;
    else rightWidth = width;
  }
  return { area: { x: leftWidth, y: topHeight, width: Math.max(2, cw - leftWidth - rightWidth), height: middle }, cells };
}

function gridCells(n, area) {
  if (!n) return [];
  const cols = Math.ceil(Math.sqrt(n));
  const rows = Math.ceil(n / cols);
  const tileW = Math.min(area.width / cols, ((area.height / rows) * 16) / 9);
  const w = Math.max(2, even(tileW));
  const h = Math.max(2, even((tileW * 9) / 16));
  const y0 = area.y + even((area.height - h * rows) / 2);
  return Array.from({ length: n }, (_, i) => {
    const col = i % cols;
    const row = Math.floor(i / cols);
    const x0 = area.x + even((area.width - w * (row === rows - 1 ? n - row * cols : cols)) / 2);
    return { x: x0 + col * w, y: y0 + row * h, width: w, height: h };
  });
}

function fitCanvas(cw, ch, area) {
  const scale = Math.min(area.width / cw, area.height / ch);
  return { x: area.x + (area.width - cw * scale) / 2, y: area.y + (area.height - ch * scale) / 2, scale };
}

function applyFit(f, r) {
  if (f.scale === 1 && f.x === 0 && f.y === 0) return { x: r.x, y: r.y, width: r.width, height: r.height };
  return {
    x: Math.round(f.x + r.x * f.scale),
    y: Math.round(f.y + r.y * f.scale),
    width: Math.max(2, Math.round(r.width * f.scale)),
    height: Math.max(2, Math.round(r.height * f.scale)),
  };
}

// Kachel mit gekoppeltem Pegel: Bild seitenrichtig verkleinert, daneben die Leiste (wie `pip_meter` im Node).
function pipMeter(t, side, channels) {
  if (t.width < 64 || t.height < 36) return null;
  const margin = Math.max(2, Math.trunc(t.height / 90));
  const strip = Math.min(Math.max(3, Math.trunc(t.width / 80)) * Math.max(1, channels), Math.trunc((t.width * 35) / 100));
  const width = t.width - strip - 2 * margin;
  const height = Math.trunc((width * t.height) / t.width);
  const left = side === "left";
  return {
    video: { x: left ? t.x + strip + 2 * margin : t.x, y: t.y + Math.trunc((t.height - height) / 2), width, height },
    meter: { x: left ? t.x + margin : t.x + width + margin, y: t.y + margin, width: strip, height: t.height - 2 * margin },
  };
}

export function computeGeometry(layout) {
  const { canvasWidth: cw, canvasHeight: ch } = layout;
  const { area, cells } = arrangeMeters(cw, ch, (layout.meters || []).map((m) => m.edge), { ...DEFAULT_ORIENTATION, ...layout.meterOrientation });
  const fit = fitCanvas(cw, ch, area);
  const pips = layout.grid ? gridCells(layout.grid, area) : (layout.pips || []).map((p) => applyFit(fit, p));
  const tiles = pips.slice(0, (layout.pips || []).length); // wie das `zip` im Node
  const coupled = tiles.map((tile, i) => {
    const m = layout.pips[i].meters;
    return m ? pipMeter(tile, m.side, m.channels ?? 2) : null;
  });
  return { area, meters: cells, pips, videos: tiles.map((tile, i) => coupled[i]?.video ?? tile), pipMeters: coupled.map((c) => c?.meter ?? null), fit };
}

// Raster-Modus: fehlende Kacheln ergänzen (wie `pad_grid` im Node, damit sie schon vor dem Speichern wählbar sind).
function padGrid(layout) {
  if (!layout.grid) return;
  const cells = gridCells(layout.grid, { x: 0, y: 0, width: layout.canvasWidth, height: layout.canvasHeight });
  while (layout.pips.length < layout.grid) {
    layout.pips.push({ id: newPipId(), senderId: null, ...cells[layout.pips.length], umd: "" });
  }
}

function newPipId() {
  return "pip-" + Date.now().toString(36) + "-" + Math.random().toString(36).slice(2, 6);
}

function clamp(v, lo, hi) {
  return Math.min(hi, Math.max(lo, v));
}

class OmpMultiviewerCustomPanel extends HTMLElement {
  async connectedCallback() {
    this._nodeId = this.getAttribute("node-id");
    this._layout = defaultLayout();
    this._sources = [];
    this._audioSources = [];
    this._catalog = null;
    this._audioCatalog = null;
    this._selectedMeterId = null;
    // Ein Element für das Live-Bild, über alle Neuzeichnungen hinweg (Push über ompPictures).
    this._liveImg = document.createElement("img");
    this._liveImg.className = "live";
    this._liveImg.alt = "";
    this._liveImg.style.display = "none";
    this._liveImg.addEventListener("load", () => { this._liveImg.style.display = ""; });
    this._liveImg.addEventListener("error", () => { this._liveImg.style.display = "none"; });
    this._selectedPipId = null;
    this._dirty = false;
    this._loadError = null;
    this._saveStatus = "";
    this._drag = null;

    const shadow = this.attachShadow({ mode: "open" });
    this._shadow = shadow;
    shadow.innerHTML = `
      <style>${this._css()}</style>
      <div class="wrap">
        <div class="toolbar">
          <label>${T("mvc.mode")} <select class="mode"><option value="free">${T("mvc.modeFree")}</option><option value="grid">${T("mvc.modeGrid")}</option></select></label>
          <label class="count-label">${T("mvc.count")} <select class="count">${Array.from({ length: MAX_GRID }, (_, i) => `<option>${i + 1}</option>`).join("")}</select></label>
          <button class="add-pip">${T("mvc.f30ff5")}</button>
          <button class="add-meter">${T("mvc.addMeter")}</button>
          <label title="${T("mvc.lowLatencyHint")}"><input type="checkbox" class="low-latency"> ${T("mvc.lowLatency")}</label>
          <span class="spacer"></span>
          <span class="status"></span>
          <button class="reload">${T("mvc.6e5595")}</button>
          <button class="save omp-btn-primary">${T("mvc.b97d23")}</button>
          <button class="settings-btn" title="${T("mvc.settingsTitle")}">⚙ ${T("mvc.settings")}</button>
        </div>
        <div class="settings-overlay" hidden>
          <div class="settings-dialog" role="dialog" aria-label="${T("mvc.settings")}">
            <div class="settings-head"><span>${T("mvc.settings")}</span><button class="settings-close" title="${T("mvc.close")}" aria-label="${T("mvc.close")}">✕</button></div>
            <div class="toolbar">
          <label>${T("mvc.26bc42")}
            <input type="number" class="canvas-w" min="${MIN_PIP_SIZE}" max="7680" step="1"> ×
            <input type="number" class="canvas-h" min="${MIN_PIP_SIZE}" max="4320" step="1">
          </label>
          <label class="keep-ratio-label" title="${T("mvc.3ee601")}">
            <input type="checkbox" class="keep-ratio" checked> ${T("mvc.2fe42e")}
          </label>
          <label class="burn-label" title="${T("mvc.burnHint")}">
            <input type="checkbox" class="burn"> ${T("mvc.burn")}
          </label>
            </div>
            <div class="toolbar layouts-toolbar">
              <span>${T("mvc.orientation")}:</span>
              ${EDGES.map((e) => `<label>${T("mvc." + e)} <select data-orientation="${e}"><option value="vertical">${T("mvc.vertical")}</option><option value="horizontal">${T("mvc.horizontal")}</option></select></label>`).join("")}
            </div>
        <div class="toolbar layouts-toolbar">
          <label>${T("mvc.e7e31a")}
            <select class="layout-select"><option value="">${T("mvc.1e116b")}</option></select>
          </label>
          <button class="layout-apply" title="${T("mvc.2ac895")}">${T("mvc.c450c6")}</button>
          <button class="layout-delete omp-btn-danger" title="${T("mvc.ad983a")}">${T("mvc.1010b0")}</button>
          <button class="layout-export" title="${T("mvc.69c4c0")}">${T("mvc.0095a9")}</button>
          <span class="toolbar-sep"></span>
          <input type="text" class="layout-save-as-name" placeholder="${T("mvc.32d4bc")}">
          <button class="layout-save-as" title="${T("mvc.b80ac8")}">${T("mvc.024bb3")}</button>
          <label class="layout-import-label" title="${T("mvc.6a5ccd")}">
            ${T("mvc.3331b7")}
            <input type="file" class="layout-import-file" accept="application/json,.json">
          </label>
        </div>
          </div>
        </div>
        <div class="body">
          <div class="canvas-outer">
            <div class="canvas"></div>
          </div>
          <div class="inspector"></div>
        </div>
      </div>
    `;

    this._el = {
      canvasW: shadow.querySelector(".canvas-w"),
      canvasH: shadow.querySelector(".canvas-h"),
      addPip: shadow.querySelector(".add-pip"),
      addMeter: shadow.querySelector(".add-meter"),
      mode: shadow.querySelector(".mode"),
      count: shadow.querySelector(".count"),
      countLabel: shadow.querySelector(".count-label"),
      lowLatency: shadow.querySelector(".low-latency"),
      orientations: [...shadow.querySelectorAll("[data-orientation]")],
      keepRatio: shadow.querySelector(".keep-ratio"),
      burn: shadow.querySelector(".burn"),
      reload: shadow.querySelector(".reload"),
      save: shadow.querySelector(".save"),
      status: shadow.querySelector(".status"),
      canvas: shadow.querySelector(".canvas"),
      inspector: shadow.querySelector(".inspector"),
      layoutSelect: shadow.querySelector(".layout-select"),
      layoutApply: shadow.querySelector(".layout-apply"),
      layoutDelete: shadow.querySelector(".layout-delete"),
      layoutExport: shadow.querySelector(".layout-export"),
      layoutSaveAsName: shadow.querySelector(".layout-save-as-name"),
      layoutSaveAs: shadow.querySelector(".layout-save-as"),
      layoutImportFile: shadow.querySelector(".layout-import-file"),
    };
    // Nutzerauftrag 2026-08-20: "mehrere layouts pro multiviewer
    // anlegbar/aufrufbar machen, layouts export/import" — zusätzlich zum
    // EINEN aktuell aktiven Layout (oben) beliebig viele benannte,
    // gespeicherte Layouts (`GET/POST /layouts`, `.../<name>/apply`,
    // DELETE `.../<name>` — s. main.rs NamedLayout-Doku).
    this._savedLayouts = [];
    this._el.layoutApply.addEventListener("click", () => this._applySelectedLayout());
    this._el.layoutDelete.addEventListener("click", () => this._deleteSelectedLayout());
    this._el.layoutExport.addEventListener("click", () => this._exportSelectedLayout());
    this._el.layoutSaveAs.addEventListener("click", () => this._saveAsNamedLayout());
    this._el.layoutImportFile.addEventListener("change", () => this._importLayoutFile());
    this._el.layoutSelect.addEventListener("change", () => {
      const hasSelection = !!this._el.layoutSelect.value;
      this._el.layoutApply.disabled = !hasSelection;
      this._el.layoutDelete.disabled = !hasSelection;
      this._el.layoutExport.disabled = !hasSelection;
    });
    // Nutzerauftrag 2026-08-20: "preserve aspect ratio (optional) bei
    // drag&drop" — ein einziger, session-weiter Umschalter (kein
    // Modifier-Key wie Shift, damit es auch ohne Tastatur/in
    // Touch-Umgebungen bedienbar bleibt) statt pro-Kachel-Zustand: gilt
    // für JEDEN Resize-Drag, solange aktiviert. Bewusst NICHT Teil von
    // `this._layout` — reine Editor-Sitzungseinstellung, kein
    // Node-Zustand, der mitgespeichert werden müsste.
    // Untertitel einbrennen (Aux-Eingang „Untertitel“): sofort wirksam, kein Speichern nötig
    fetch(`/api/v1/nodes/${this._nodeId}/params/burnSubtitle`).then((r) => (r.ok ? r.json() : null)).then((b) => { if (b) this._el.burn.checked = !!b.value; }).catch(() => {});
    this._el.burn.addEventListener("change", () => {
      fetch(`/api/v1/nodes/${this._nodeId}/params/burnSubtitle`, { method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ value: this._el.burn.checked }) }).catch(() => {});
    });
    this._keepAspectRatio = true; // Standard AN (Nutzerauftrag 2026-10-09); Checkbox ist `checked` vorbelegt
    this._el.keepRatio.addEventListener("change", () => {
      this._keepAspectRatio = this._el.keepRatio.checked;
    });

    this._el.canvasW.addEventListener("change", () => {
      this._layout.canvasWidth = clamp(parseInt(this._el.canvasW.value, 10) || this._layout.canvasWidth, MIN_PIP_SIZE, 7680);
      this._dirty = true;
      this._render();
    });
    this._el.canvasH.addEventListener("change", () => {
      this._layout.canvasHeight = clamp(parseInt(this._el.canvasH.value, 10) || this._layout.canvasHeight, MIN_PIP_SIZE, 4320);
      this._dirty = true;
      this._render();
    });
    this._el.addPip.addEventListener("click", () => this._addPip());
    this._el.addMeter.addEventListener("click", () => this._addMeter());
    this._el.mode.addEventListener("change", () => {
      if (this._el.mode.value === "grid") this._layout.grid = clamp(this._layout.pips.length || 4, 1, MAX_GRID);
      else delete this._layout.grid;
      this._changed();
    });
    this._el.count.addEventListener("change", () => { this._layout.grid = Number(this._el.count.value); this._changed(); });
    this._el.lowLatency.addEventListener("change", () => { this._layout.lowLatency = this._el.lowLatency.checked; this._changed(); });
    for (const sel of this._el.orientations) {
      sel.addEventListener("change", () => { this._layout.meterOrientation[sel.dataset.orientation] = sel.value; this._changed(); });
    }
    this._el.reload.addEventListener("click", () => this._reload());
    this._el.save.addEventListener("click", () => this._save());

    // Einstellungen (Leinwand, Layouts, Optionen) in einem Dialog statt dauerhaft im Panel. Die Elemente liegen von
    // Anfang an im (versteckten) Dialog, die übrige Logik greift unverändert auf sie zu.
    const overlay = shadow.querySelector(".settings-overlay");
    const setSettings = (open) => { overlay.hidden = !open; };
    shadow.querySelector(".settings-btn").addEventListener("click", () => setSettings(overlay.hidden));
    shadow.querySelector(".settings-close").addEventListener("click", () => setSettings(false));
    overlay.addEventListener("click", (ev) => { if (ev.target === overlay) setSettings(false); });
    this._onKey = (ev) => { if (ev.key === "Escape" && !overlay.hidden) setSettings(false); };
    window.addEventListener("keydown", this._onKey);

    this._onPointerMove = this._onPointerMove.bind(this);
    this._onPointerUp = this._onPointerUp.bind(this);
    window.addEventListener("pointermove", this._onPointerMove);
    window.addEventListener("pointerup", this._onPointerUp);

    // Leinwand füllt die verfügbare Panelbreite (Rahmen 2×(2+4) px abgezogen)
    this._availWidth = 0;
    this._resizeObs = new ResizeObserver(() => {
      const w = Math.floor(this.getBoundingClientRect().width) - 2 * 12 - 12;
      if (w > 200 && Math.abs(w - this._availWidth) > 4) {
        this._availWidth = w;
        if (this._layout && !this._drag) this._render();
      }
    });
    this._resizeObs.observe(this);

    // Live-Vorschau als Leinwand-Hintergrund: Push, jedes Bild sobald es fertig ist.
    globalThis.ompPictures.attach(this._liveImg, this._nodeId);

    await this._reload();
    // Schaltungen über das X/Y-Panel ändern das Layout im Node: nachziehen, solange hier nichts ungespeichert ist.
    this._follow = setInterval(() => this._followState(), 2000);
  }

  async _followState() {
    if (this._dirty || this._drag || this._shadow.activeElement) return;
    try {
      const res = await fetch(`/api/v1/nodes/${this._nodeId}/state`);
      const body = res.ok ? await res.json() : null;
      if (!body?.state || this._dirty || this._drag) return;
      const next = withDefaults(body.state);
      padGrid(next);
      if (JSON.stringify(next) !== JSON.stringify(this._layout)) {
        this._layout = next;
        this._render();
      }
    } catch {
      // nächster Versuch im nächsten Takt
    }
  }

  disconnectedCallback() {
    clearInterval(this._follow);
    if (this._resizeObs) this._resizeObs.disconnect();
    globalThis.ompPictures.detach(this._liveImg);
    window.removeEventListener("keydown", this._onKey);
    window.removeEventListener("pointermove", this._onPointerMove);
    window.removeEventListener("pointerup", this._onPointerUp);
  }

  _css() {
    return `
      :host { display:block; font-family: var(--omp-font, system-ui); color: var(--omp-text, #e8eaed); }
      .pip-meter { position:absolute; background:rgba(67,160,71,.35); border:1px solid #43a047; box-sizing:border-box; pointer-events:none; }
      .check { display:flex; align-items:center; gap:6px; font-size: var(--omp-font-size-sm, 12px); }
      .wrap { display:flex; flex-direction:column; gap: var(--omp-space-3, 12px); padding: var(--omp-space-3, 12px); box-sizing:border-box; }
      .toolbar { display:flex; align-items:center; gap: var(--omp-space-3, 12px); flex-wrap:wrap; }
      .toolbar label { display:flex; align-items:center; gap:4px; font-size: var(--omp-font-size-sm, 12px); color: var(--omp-text-dim, #9aa0a6); }
      .toolbar input[type="number"] { width:70px; }
      .spacer { flex:1; }
      .settings-overlay { position:fixed; inset:0; z-index:1000; background:rgba(0,0,0,.55); display:flex; align-items:center; justify-content:center; }
      .settings-overlay[hidden] { display:none; }
      .settings-dialog { background: var(--omp-surface, #1a1d21); border:1px solid var(--omp-border, #2e3338); border-radius: var(--omp-radius, 6px); padding: var(--omp-space-3, 12px); width:min(92vw, 640px); max-height:86vh; overflow:auto; display:flex; flex-direction:column; gap: var(--omp-space-3, 12px); }
      .settings-head { display:flex; justify-content:space-between; align-items:center; font-weight:700; text-transform:uppercase; letter-spacing:.04em; font-size: var(--omp-font-size-sm, 12px); }
      .settings-close { cursor:pointer; }
      .layouts-toolbar { padding-top: var(--omp-space-2, 8px); border-top: 1px solid var(--omp-border, #2e3338); }
      .layouts-toolbar select { max-width:160px; }
      omp-source-selector { display:block; width:100%; }
      .layout-save-as-name { width:150px; }
      .toolbar-sep { width:1px; align-self:stretch; background: var(--omp-border, #2e3338); }
      .layout-import-label { display:inline-flex; align-items:center; gap:4px; font-size: var(--omp-font-size-sm, 12px); color: var(--omp-text, #e8eaed); background: var(--omp-surface-raised, #22262b); border:1px solid var(--omp-border, #2e3338); border-radius: var(--omp-radius, 6px); padding: var(--omp-space-1, 4px) var(--omp-space-2, 8px); cursor:pointer; }
      .layout-import-label:hover { background: var(--omp-surface, #1a1d21); }
      .layout-import-file { display:none; }
      .status { font-size: var(--omp-font-size-xs, 11px); color: var(--omp-text-dim, #9aa0a6); min-width:120px; }
      .status.dirty { color: var(--omp-cue, #fb8c00); }
      .status.error { color: var(--omp-error, #ef5350); }
      .status.ok { color: var(--omp-preset, #43a047); }
      .body { display:flex; flex-direction:column; gap: var(--omp-space-3, 12px); align-items:stretch; }
      .canvas-outer { align-self:flex-start; max-width:100%; box-sizing:border-box; }
      /* Nutzerfund 2026-08-20: "im ui editor sind die leinwand grenzen
         nicht sichtbar" — ein einzelner 1px-Rand in Border-Farbe ging
         gegen den fast gleich dunklen Seitenhintergrund unter, vor allem
         dort, wo eine Kachel bis an den Rand reicht. Deutlich hellerer/
         dickerer Rahmen + Glow auf BEIDEN verschachtelten Elementen
         (Außenrahmen UND das Leinwand-Rechteck selbst), damit die
         Leinwandgrenze auch bei angrenzenden Kacheln eindeutig erkennbar
         bleibt. */
      .canvas-outer { background: var(--omp-bg, #101214); border:2px solid var(--omp-info, #4285f4); border-radius: var(--omp-radius, 6px); padding:4px; box-shadow: 0 0 0 1px rgba(66,133,244,0.35), 0 0 12px rgba(66,133,244,0.25); }
      .canvas { position:relative; outline:1px solid var(--omp-info, #4285f4); background:
        repeating-conic-gradient(#1c1f23 0% 25%, #16181b 0% 50%) 0 0 / 20px 20px;
        overflow:hidden; }
      .pip { position:absolute; box-sizing:border-box; border:2px solid var(--omp-border, #2e3338); background: rgba(30,33,37,0.25); cursor:move; display:flex; flex-direction:column; }
      .pip.selected { border-color: var(--omp-info, #4285f4); box-shadow: 0 0 0 1px var(--omp-info, #4285f4); }
      .pip .label { position:relative; align-self:flex-start; max-width:100%; box-sizing:border-box; font-size:13px; line-height:1.3; color:#fff; background:rgba(0,0,0,0.65); padding:1px 5px; pointer-events:none; white-space:nowrap; overflow:hidden; text-overflow:ellipsis; }
      .pip .umd { margin-top:auto; font-size:13px; line-height:1.3; font-weight:600; color:#fff; background:rgba(0,0,0,0.65); padding:2px 5px; text-align:center; pointer-events:none; white-space:nowrap; overflow:hidden; text-overflow:ellipsis; }
      .pip .no-source { flex:1; display:flex; align-items:center; justify-content:center; font-size:12px; color: var(--omp-text-disabled, #5f6368); pointer-events:none; }
      .pip .remove { position:absolute; top:1px; right:1px; width:14px; height:14px; line-height:12px; text-align:center; font-size:11px; background: var(--omp-error, #ef5350); color:#fff; border-radius:2px; cursor:pointer; }
      .pip .resize { position:absolute; right:0; bottom:0; width:${RESIZE_HANDLE_PX}px; height:${RESIZE_HANDLE_PX}px; cursor:nwse-resize; background: linear-gradient(135deg, transparent 50%, var(--omp-text-dim, #9aa0a6) 50%); }
      .inspector { display:grid; grid-template-columns:repeat(auto-fill, minmax(150px, 1fr)); gap: var(--omp-space-2, 8px); align-items:end; }
      .inspector .empty-hint, .inspector > :not(.field):not(.row) { grid-column:1 / -1; }
      .meter { position:absolute; box-sizing:border-box; border:1px solid var(--omp-border, #2e3338); cursor:pointer; }
      .meter.selected { border-color: var(--omp-info, #4285f4); box-shadow: 0 0 0 1px var(--omp-info, #4285f4); }
      .toolbar [hidden] { display:none; }
      .canvas .live { position:absolute; inset:0; width:100%; height:100%; object-fit:fill; pointer-events:none; }
      .inspector .field { display:flex; flex-direction:column; gap:2px; font-size: var(--omp-font-size-xs, 11px); color: var(--omp-text-dim, #9aa0a6); }
      .inspector .row { display:flex; gap:6px; }
      .inspector .row .field { flex:1; }
      .empty-hint { color: var(--omp-text-disabled, #5f6368); font-size: var(--omp-font-size-sm, 12px); }
    `;
  }

  async _reload() {
    this._setStatus(T("mvc.4446bb"), "");
    try {
      const [stateRes, sourcesRes, layoutsRes, audioRes] = await Promise.all([
        fetch(`/api/v1/nodes/${this._nodeId}/state`),
        fetch(`/api/v1/nodes/${this._nodeId}/params/sources`),
        fetch(`/api/v1/nodes/${this._nodeId}/layouts`),
        fetch(`/api/v1/nodes/${this._nodeId}/params/audioSources`),
      ]);
      if (stateRes.ok) {
        const body = await stateRes.json();
        if (body.state) this._layout = withDefaults(body.state);
      }
      if (sourcesRes.ok) {
        const body = await sourcesRes.json();
        this._sources = Array.isArray(body.value) ? body.value : [];
        // Workflow/Node/grouphint-Metadaten für den hierarchischen Quellen-Picker
        // (degradiert bei Fehlern zu Einträgen ohne Metadaten).
        const catalog = await customElements.get("omp-source-selector").loadCatalog(this._nodeId, this._sources);
        this._catalog = catalog;
      }
      if (audioRes.ok) {
        const body = await audioRes.json();
        this._audioSources = Array.isArray(body.value) ? body.value : [];
        this._audioCatalog = await customElements.get("omp-source-selector").loadCatalog(this._nodeId, this._audioSources);
      }
      if (layoutsRes.ok) {
        const body = await layoutsRes.json();
        this._savedLayouts = Array.isArray(body.layouts) ? body.layouts : [];
      }
      this._dirty = false;
      this._setStatus("", "");
    } catch (err) {
      this._setStatus(T("mvc.2b891b", { p0: err }), "error");
    }
    this._render();
  }

  async _save() {
    this._setStatus(T("mvc.b55aba"), "");
    try {
      const res = await fetch(`/api/v1/nodes/${this._nodeId}/state`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ state: this._layout }),
      });
      if (!res.ok) {
        const body = await res.json().catch(() => ({}));
        this._setStatus(T("mvc.616d9c", { p0: body.error || res.status }), "error");
        return;
      }
      this._dirty = false;
      this._setStatus(T("mvc.d88dae"), "ok");
    } catch (err) {
      this._setStatus(T("mvc.616d9c", { p0: err }), "error");
    }
    this._render();
  }

  // --- Benannte, gespeicherte Layouts (Nutzerauftrag 2026-08-20) ---

  _selectedSavedLayoutName() {
    return this._el.layoutSelect.value || null;
  }

  async _applySelectedLayout() {
    const name = this._selectedSavedLayoutName();
    if (!name) {
      this._setStatus(T("mvc.e7452a"), "error");
      return;
    }
    this._setStatus(T("mvc.040f62"), "");
    try {
      const res = await fetch(`/api/v1/nodes/${this._nodeId}/layouts/${encodeURIComponent(name)}/apply`, { method: "POST" });
      if (!res.ok) {
        const body = await res.json().catch(() => ({}));
        this._setStatus(T("mvc.7bbb64", { p0: body.error || res.status }), "error");
        return;
      }
      // Serverseitig ist das benannte Layout jetzt das aktive — lokalen
      // Entwurf synchron nachziehen, ohne den kompletten Reload-Umweg
      // (Quellen/gespeicherte Layouts ändern sich durch einen reinen
      // Apply-Aufruf nicht).
      const applied = this._savedLayouts.find((l) => l.name === name);
      if (applied) this._layout = withDefaults(JSON.parse(JSON.stringify(applied.layout)));
      this._selectedPipId = null;
      this._selectedMeterId = null;
      this._dirty = false;
      this._setStatus(T("mvc.5f37b7", { p0: name }), "ok");
    } catch (err) {
      this._setStatus(T("mvc.7bbb64", { p0: err }), "error");
    }
    this._render();
  }

  async _deleteSelectedLayout() {
    const name = this._selectedSavedLayoutName();
    if (!name) {
      this._setStatus(T("mvc.e7452a"), "error");
      return;
    }
    if (!(await confirmDialog(T("mvc.2e04c4", { p0: name })))) return;
    this._setStatus(T("mvc.ca71a2"), "");
    try {
      const res = await fetch(`/api/v1/nodes/${this._nodeId}/layouts/${encodeURIComponent(name)}`, { method: "DELETE" });
      if (!res.ok) {
        const body = await res.json().catch(() => ({}));
        this._setStatus(T("mvc.05f6da", { p0: body.error || res.status }), "error");
        return;
      }
      this._savedLayouts = this._savedLayouts.filter((l) => l.name !== name);
      this._setStatus(T("mvc.062b66", { p0: name }), "ok");
    } catch (err) {
      this._setStatus(T("mvc.05f6da", { p0: err }), "error");
    }
    this._render();
  }

  // Export braucht keine eigene Backend-Route (s. main.rs NamedLayout-
  // Doku): `GET /layouts` liefert bereits die vollen Dokumente, ein
  // Klick baut daraus lokal eine herunterladbare JSON-Datei — Standard-
  // Blob+Objekt-URL-Muster, funktioniert in jedem echten Browser-Tab
  // (anders als z. B. eine Artifact-Sandbox gibt es hier keine
  // Download-Einschränkung, dies ist die reguläre Orchestrator-Shell).
  _exportSelectedLayout() {
    const name = this._selectedSavedLayoutName();
    const entry = this._savedLayouts.find((l) => l.name === name);
    if (!entry) {
      this._setStatus(T("mvc.5a6db4"), "error");
      return;
    }
    const blob = new Blob([JSON.stringify(entry, null, 2)], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `${entry.name.replace(/[^\w\- ]+/g, "_")}.multiviewer-layout.json`;
    this._shadow.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
    this._setStatus(T("mvc.edc754", { p0: name }), "ok");
  }

  async _saveAsNamedLayout() {
    const name = this._el.layoutSaveAsName.value.trim();
    if (!name) {
      this._setStatus(T("mvc.885464"), "error");
      return;
    }
    if (this._savedLayouts.some((l) => l.name === name) && !(await confirmDialog(T("mvc.0c6337", { p0: name })))) {
      return;
    }
    await this._postNamedLayout(name, this._layout);
  }

  // Gemeinsamer POST /layouts-Aufruf für "Speichern als …" UND Import
  // (Nutzerauftrag "layouts export/import") — Import ist funktional
  // nichts anderes als ein Speichern-als mit dem Inhalt einer
  // hochgeladenen Datei statt des aktuellen Editor-Entwurfs.
  async _postNamedLayout(name, layout) {
    this._setStatus(T("mvc.b55aba"), "");
    try {
      const res = await fetch(`/api/v1/nodes/${this._nodeId}/layouts`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name, layout }),
      });
      if (!res.ok) {
        const body = await res.json().catch(() => ({}));
        this._setStatus(T("mvc.616d9c", { p0: body.error || res.status }), "error");
        return;
      }
      const existing = this._savedLayouts.find((l) => l.name === name);
      if (existing) {
        existing.layout = layout;
      } else {
        this._savedLayouts.push({ name, layout });
      }
      this._el.layoutSaveAsName.value = "";
      this._setStatus(T("mvc.2237b3", { p0: name }), "ok");
    } catch (err) {
      this._setStatus(T("mvc.616d9c", { p0: err }), "error");
    }
    this._render();
  }

  async _importLayoutFile() {
    const file = this._el.layoutImportFile.files[0];
    this._el.layoutImportFile.value = "";
    if (!file) return;
    let doc;
    try {
      doc = JSON.parse(await file.text());
    } catch (err) {
      this._setStatus(T("mvc.e7dba3", { p0: err }), "error");
      return;
    }
    // Exportierte Dateien haben die Form {name, layout:{...}} (s.
    // _exportSelectedLayout) — akzeptiert wird aber auch ein reines
    // Layout-Dokument ({canvasWidth,canvasHeight,pips}) ohne Namen, dann
    // wird nach einem Namen gefragt (z. B. eine von Hand gebaute Datei).
    const layout = doc && typeof doc === "object" && doc.layout ? doc.layout : doc;
    if (!layout || !Array.isArray(layout.pips)) {
      this._setStatus(T("mvc.397ffc"), "error");
      return;
    }
    const suggestedName = (doc && doc.name) || file.name.replace(/\.multiviewer-layout\.json$|\.json$/i, "");
    const name = await promptDialog(T("mvc.75338e"), suggestedName);
    if (!name || !name.trim()) return;
    await this._postNamedLayout(name.trim(), layout);
  }

  _setStatus(text, cls) {
    this._saveStatus = text;
    this._saveStatusClass = cls;
    if (this._el && this._el.status) {
      this._el.status.textContent = text;
      this._el.status.className = "status" + (cls ? ` ${cls}` : "");
    }
  }

  _addPip() {
    const w = Math.max(MIN_PIP_SIZE, Math.round(this._layout.canvasWidth / 4));
    const h = Math.max(MIN_PIP_SIZE, Math.round(this._layout.canvasHeight / 4));
    const cascade = (this._layout.pips.length % 6) * Math.round(this._layout.canvasWidth * 0.02);
    this._layout.pips.push({
      id: newPipId(),
      senderId: null,
      x: clamp(cascade, 0, Math.max(0, this._layout.canvasWidth - w)),
      y: clamp(cascade, 0, Math.max(0, this._layout.canvasHeight - h)),
      width: w,
      height: h,
      umd: "",
    });
    this._selectedPipId = this._layout.pips[this._layout.pips.length - 1].id;
    this._selectedMeterId = null;
    this._dirty = true;
    this._setStatus(T("mvc.74aa7e"), "dirty");
    this._render();
  }

  _changed() {
    this._dirty = true;
    this._setStatus(T("mvc.74aa7e"), "dirty");
    this._render();
  }

  _addMeter() {
    if (this._layout.meters.length >= MAX_METERS) return;
    const meter = { id: "m-" + newPipId(), senderId: null, edge: this._meter()?.edge ?? "left", umd: "" };
    this._layout.meters.push(meter);
    this._selectedMeterId = meter.id;
    this._selectedPipId = null;
    this._changed();
  }

  _meter() {
    return this._layout.meters.find((m) => m.id === this._selectedMeterId) || null;
  }

  _removePip(id) {
    this._layout.pips = this._layout.pips.filter((p) => p.id !== id);
    if (this._selectedPipId === id) this._selectedPipId = null;
    this._dirty = true;
    this._setStatus(T("mvc.74aa7e"), "dirty");
    this._render();
  }

  _pip(id) {
    return this._layout.pips.find((p) => p.id === id) || null;
  }

  _scale() {
    const avail = this._availWidth > 0 ? this._availWidth : EDITOR_WIDTH;
    return Math.min(avail, 1600) / Math.max(1, this._layout.canvasWidth);
  }

  // --- Drag/Resize: ändert nur das In-Memory-Modell + die Box-Inline-
  // Styles direkt (kein voller _render() pro Pointer-Move, s. Moduldoku)
  // — ein _render() am Ende synchronisiert die Zahleneingaben im
  // Inspector einmalig.

  _onPipPointerDown(ev, pip, mode) {
    ev.preventDefault();
    ev.stopPropagation();
    this._selectedPipId = pip.id;
    this._selectedMeterId = null;
    if (this._layout.grid) return this._render(); // Raster: nur auswählen
    this._drag = {
      mode, // "move" | "resize"
      pipId: pip.id,
      startScreenX: ev.clientX,
      startScreenY: ev.clientY,
      startX: pip.x,
      startY: pip.y,
      startWidth: pip.width,
      startHeight: pip.height,
    };
    this._render();
  }

  _onPointerMove(ev) {
    if (!this._drag) return;
    const pip = this._pip(this._drag.pipId);
    if (!pip) return;
    const scale = this._scale();
    const fit = computeGeometry(this._layout).fit;
    const dx = Math.round((ev.clientX - this._drag.startScreenX) / (scale * fit.scale));
    const dy = Math.round((ev.clientY - this._drag.startScreenY) / (scale * fit.scale));

    if (this._drag.mode === "move") {
      pip.x = clamp(this._drag.startX + dx, 0, Math.max(0, this._layout.canvasWidth - pip.width));
      pip.y = clamp(this._drag.startY + dy, 0, Math.max(0, this._layout.canvasHeight - pip.height));
    } else if (this._keepAspectRatio) {
      // Nutzerauftrag 2026-08-20: "preserve aspect ratio (optional) bei
      // drag&drop" — Breite folgt dx (der Ecke, an der gezogen wird),
      // Höhe wird aus dem beim Drag-Start erfassten Verhältnis abgeleitet
      // statt frei aus dy. An der Leinwandgrenze wird zuerst die Höhe
      // geklemmt und die Breite danach ERNEUT aus dem Verhältnis
      // zurückgerechnet — sonst würde eine Kachel direkt am Rand leicht
      // verzerrt wirken, statt exakt proportional zu bleiben.
      const ratio = this._drag.startWidth / this._drag.startHeight;
      const maxWidth = this._layout.canvasWidth - pip.x;
      const maxHeight = this._layout.canvasHeight - pip.y;
      let newWidth = Math.min(Math.max(MIN_PIP_SIZE, this._drag.startWidth + dx), maxWidth);
      let newHeight = Math.round(newWidth / ratio);
      if (newHeight > maxHeight) {
        newHeight = maxHeight;
        newWidth = Math.round(newHeight * ratio);
      }
      pip.width = clamp(newWidth, MIN_PIP_SIZE, maxWidth);
      pip.height = clamp(newHeight, MIN_PIP_SIZE, maxHeight);
    } else {
      pip.width = clamp(this._drag.startWidth + dx, MIN_PIP_SIZE, this._layout.canvasWidth - pip.x);
      pip.height = clamp(this._drag.startHeight + dy, MIN_PIP_SIZE, this._layout.canvasHeight - pip.y);
    }

    const box = this._el.canvas.querySelector(`[data-pip-id="${cssEscape(pip.id)}"]`);
    if (box) place(box, applyFit(fit, pip), scale);
    this._dirty = true;
  }

  _onPointerUp() {
    if (!this._drag) return;
    this._drag = null;
    this._setStatus(T("mvc.74aa7e"), "dirty");
    this._render();
  }

  _sourceLabel(senderId) {
    if (!senderId) return null;
    const src = this._sources.find((s) => s.senderId === senderId);
    return src ? src.label : T("mvc.715d8e", { p0: senderId });
  }

  _renderLayoutSelect() {
    const previousValue = this._el.layoutSelect.value;
    this._el.layoutSelect.innerHTML = '<option value="">' + T("x.choose") + '</option>';
    for (const entry of this._savedLayouts) {
      const opt = document.createElement("option");
      opt.value = entry.name;
      opt.textContent = entry.name;
      this._el.layoutSelect.appendChild(opt);
    }
    if (this._savedLayouts.some((l) => l.name === previousValue)) {
      this._el.layoutSelect.value = previousValue;
    }
    const hasSelection = !!this._el.layoutSelect.value;
    this._el.layoutApply.disabled = !hasSelection;
    this._el.layoutDelete.disabled = !hasSelection;
    this._el.layoutExport.disabled = !hasSelection;
  }

  _render() {
    const scale = this._scale();
    this._el.canvasW.value = this._layout.canvasWidth;
    this._el.canvasH.value = this._layout.canvasHeight;
    this._el.canvas.style.width = `${Math.round(this._layout.canvasWidth * scale)}px`;
    this._el.canvas.style.height = `${Math.round(this._layout.canvasHeight * scale)}px`;
    this._renderLayoutSelect();
    if (this._saveStatus) {
      this._el.status.textContent = this._saveStatus;
      this._el.status.className = "status" + (this._saveStatusClass ? ` ${this._saveStatusClass}` : "");
    }

    padGrid(this._layout);
    const grid = this._layout.grid;
    const geometry = computeGeometry(this._layout);
    this._el.mode.value = grid ? "grid" : "free";
    this._el.countLabel.hidden = !grid;
    this._el.addPip.hidden = !!grid;
    if (grid) this._el.count.value = String(grid);
    this._el.lowLatency.checked = !!this._layout.lowLatency;
    for (const sel of this._el.orientations) sel.value = this._layout.meterOrientation[sel.dataset.orientation];

    this._el.canvas.replaceChildren(this._liveImg);
    this._layout.meters.forEach((meter, i) => {
      const box = document.createElement("div");
      box.className = "meter" + (meter.id === this._selectedMeterId ? " selected" : "");
      box.title = meter.umd || this._audioSources.find((s) => s.senderId === meter.senderId)?.label || T("mvc.meter");
      place(box, geometry.meters[i], scale);
      box.addEventListener("pointerdown", () => {
        this._selectedMeterId = meter.id;
        this._selectedPipId = null;
        this._render();
      });
      this._el.canvas.appendChild(box);
    });
    for (const [index, pip] of this._layout.pips.slice(0, grid || undefined).entries()) {
      const box = document.createElement("div");
      box.className = "pip" + (pip.id === this._selectedPipId ? " selected" : "");
      box.dataset.pipId = pip.id;
      place(box, geometry.pips[index], scale);
      if (grid) box.style.cursor = "pointer";
      const strip = geometry.pipMeters[index];
      if (strip) {
        const mark = document.createElement("div");
        mark.className = "pip-meter";
        const tile = geometry.pips[index];
        place(mark, { ...strip, x: strip.x - tile.x, y: strip.y - tile.y }, scale);
        box.appendChild(mark);
      }
      box.addEventListener("pointerdown", (ev) => this._onPipPointerDown(ev, pip, "move"));

      const label = document.createElement("div");
      label.className = "label";
      const sourceLabel = this._sourceLabel(pip.senderId);
      label.textContent = sourceLabel || T("mvc.28ba47");
      box.appendChild(label);

      if (!pip.senderId) {
        const hint = document.createElement("div");
        hint.className = "no-source";
        hint.textContent = T("mvc.5751b0");
        box.appendChild(hint);
      }

      if (pip.umd) {
        const umd = document.createElement("div");
        umd.className = "umd";
        umd.textContent = pip.umd;
        box.appendChild(umd);
      }

      const remove = document.createElement("div");
      remove.className = "remove";
      remove.textContent = "×";
      remove.title = T("mvc.9cd414");
      remove.addEventListener("pointerdown", (ev) => ev.stopPropagation());
      remove.addEventListener("click", (ev) => {
        ev.stopPropagation();
        this._removePip(pip.id);
      });
      if (!grid) box.appendChild(remove);

      const resize = document.createElement("div");
      resize.className = "resize";
      resize.title = T("mvc.f82c39");
      resize.addEventListener("pointerdown", (ev) => this._onPipPointerDown(ev, pip, "resize"));
      if (!grid) box.appendChild(resize);

      this._el.canvas.appendChild(box);
    }

    this._renderInspector();
  }

  _renderInspector() {
    const inspector = this._el.inspector;
    inspector.innerHTML = "";
    const meter = this._meter();
    if (meter) return this._renderMeterInspector(inspector, meter);
    const pip = this._pip(this._selectedPipId);
    if (!pip) {
      const hint = document.createElement("div");
      hint.className = "empty-hint";
      hint.textContent = this._layout.pips.length === 0 ? T("mvc.0d7350") : T("mvc.fb71d8");
      inspector.appendChild(hint);
      return;
    }

    const sourceField = this._field(T("mvc.d3402e"));
    // Hierarchischer Picker (ui/kit/omp-source-selector.ts), Wert = Sender-ID wie zuvor.
    const select = document.createElement("omp-source-selector");
    select.emptyLabel = T("mvc.28ba47");
    select.accepts = ["video"];
    select.excludeRoles = ["low"];
    select.currentWorkflowId = this._catalog?.currentWorkflowId ?? null;
    select.entries = this._catalog?.entries
      ?? this._sources.map((src) => ({ id: src.senderId, label: src.label || src.senderId }));
    select.value = pip.senderId || "";
    select.addEventListener("change", () => {
      pip.senderId = select.value || null;
      if (pip.meters) pip.meters.senderId = null; // Ton wieder zum neuen Bild
      this._dirty = true;
      this._setStatus(T("mvc.74aa7e"), "dirty");
      this._render();
    });
    sourceField.appendChild(select);
    inspector.appendChild(sourceField);

    const umdField = this._field("UMD-Text");
    const umdInput = document.createElement("input");
    umdInput.type = "text";
    umdInput.maxLength = 32;
    umdInput.placeholder = "z. B. CAM 1";
    umdInput.value = pip.umd || "";
    umdInput.addEventListener("change", () => {
      pip.umd = umdInput.value;
      this._dirty = true;
      this._setStatus(T("mvc.74aa7e"), "dirty");
      this._render();
    });
    umdField.appendChild(umdInput);
    inspector.appendChild(umdField);
    this._renderPipMeters(inspector, pip);
    if (this._layout.grid) return;

    const row1 = document.createElement("div");
    row1.className = "row";
    row1.appendChild(this._numberField("X", pip.x, (v) => {
      pip.x = clamp(v, 0, Math.max(0, this._layout.canvasWidth - pip.width));
    }));
    row1.appendChild(this._numberField("Y", pip.y, (v) => {
      pip.y = clamp(v, 0, Math.max(0, this._layout.canvasHeight - pip.height));
    }));
    inspector.appendChild(row1);

    const row2 = document.createElement("div");
    row2.className = "row";
    row2.appendChild(this._numberField(T("mvc.526407"), pip.width, (v) => {
      pip.width = clamp(v, MIN_PIP_SIZE, this._layout.canvasWidth - pip.x);
    }));
    row2.appendChild(this._numberField(T("mvc.46f51f"), pip.height, (v) => {
      pip.height = clamp(v, MIN_PIP_SIZE, this._layout.canvasHeight - pip.y);
    }));
    inspector.appendChild(row2);
  }

  /** Schaltbarkeit und gekoppelter Pegel einer Kachel. */
  _renderPipMeters(inspector, pip) {
    const check = (text, checked, onChange, title) => {
      const label = document.createElement("label");
      label.className = "check";
      if (title) label.title = title;
      const box = document.createElement("input");
      box.type = "checkbox";
      box.checked = checked;
      box.addEventListener("change", () => { onChange(box.checked); box.blur(); this._changed(); });
      label.append(box, document.createTextNode(text));
      return label;
    };
    // Mit Pegel in der Kachel ist sie immer ein Ziel (der Node legt Bild- und Ton-Eingang an) — Häkchen dann fest.
    const routable = check(T("mvc.routable"), !!(pip.routable || pip.meters), (on) => { if (on) pip.routable = true; else delete pip.routable; }, T("mvc.routableHint"));
    routable.querySelector("input").disabled = !!pip.meters;
    inspector.appendChild(routable);
    inspector.appendChild(check(T("mvc.pipMeter"), !!pip.meters, (on) => { if (on) pip.meters = { side: "right" }; else delete pip.meters; }));
    const meter = pip.meters;
    if (meter) {
      const sourceField = this._field(T("mvc.audioSource"));
      sourceField.appendChild(this._audioPicker(meter, T("mvc.companion")));
      const sideField = this._field(T("mvc.side"));
      const side = document.createElement("select");
      for (const e of ["right", "left"]) side.add(new Option(T("mvc." + e), e, false, e === (meter.side || "right")));
      side.addEventListener("change", () => { meter.side = side.value; this._changed(); });
      sideField.appendChild(side);
      inspector.append(sourceField, this._followField(meter), sideField, this._channelFields(meter, "2"));
    }
    const all = document.createElement("button");
    all.textContent = T("mvc.applyAll");
    all.addEventListener("click", () => {
      for (const other of this._layout.pips) {
        if (other === pip) continue;
        if (pip.routable) other.routable = true;
        else delete other.routable;
        if (pip.meters) other.meters = { ...pip.meters, senderId: other.meters?.senderId ?? null };
        else delete other.meters;
      }
      this._changed();
    });
    inspector.appendChild(all);
  }

  _audioPicker(meter, emptyLabel) {
    const select = document.createElement("omp-source-selector");
    select.emptyLabel = emptyLabel;
    select.accepts = ["audio"];
    select.currentWorkflowId = this._audioCatalog?.currentWorkflowId ?? null;
    select.entries = this._audioCatalog?.entries
      ?? this._audioSources.map((src) => ({ id: src.senderId, label: src.label || src.senderId }));
    select.value = meter.senderId || "";
    select.addEventListener("change", () => { meter.senderId = select.value || null; this._changed(); });
    return select;
  }

  /** Tag bzw. Namensteil, dem der Ton folgt (z. B. „ST-PT“). */
  _followField(meter) {
    const field = this._field(T("mvc.follow"));
    const input = document.createElement("input");
    input.type = "text";
    input.maxLength = 64;
    input.placeholder = "ST-PT";
    input.title = T("mvc.followHint");
    input.value = meter.follow || "";
    input.addEventListener("change", () => { meter.follow = input.value.trim(); input.blur(); this._changed(); });
    field.appendChild(input);
    return field;
  }

  _channelFields(meter, defaultText) {
    const row = document.createElement("div");
    row.className = "row";
    const countField = this._field(T("mvc.channels"));
    const count = document.createElement("select");
    count.add(new Option(defaultText === "2" ? "2" : defaultText, ""));
    for (const n of [1, 2, 4, 6, 8, 16].filter((n) => String(n) !== defaultText)) count.add(new Option(String(n), String(n), false, meter.channels === n));
    count.addEventListener("change", () => {
      if (count.value) meter.channels = Number(count.value);
      else delete meter.channels;
      this._changed();
    });
    countField.appendChild(count);
    const first = this._numberField(T("mvc.firstChannel"), meter.firstChannel ?? 1, (v) => {
      if (v > 1) meter.firstChannel = clamp(v, 1, 64);
      else delete meter.firstChannel;
    });
    row.append(countField, first);
    return row;
  }

  _renderMeterInspector(inspector, meter) {
    const sourceField = this._field(T("mvc.audioSource"));
    sourceField.appendChild(this._audioPicker(meter, meter.follow ? T("mvc.byFollow") : T("mvc.28ba47")));

    const edgeField = this._field(T("mvc.edge"));
    const edge = document.createElement("select");
    for (const e of EDGES) edge.add(new Option(T("mvc." + e), e, false, e === meter.edge));
    edge.addEventListener("change", () => { meter.edge = edge.value; this._changed(); });
    edgeField.appendChild(edge);

    const labelField = this._field(T("mvc.label"));
    const label = document.createElement("input");
    label.type = "text";
    label.maxLength = 32;
    label.value = meter.umd || "";
    label.addEventListener("change", () => { meter.umd = label.value; this._changed(); });
    labelField.appendChild(label);

    const remove = document.createElement("button");
    remove.className = "omp-btn-danger";
    remove.textContent = T("mvc.removeMeter");
    remove.addEventListener("click", () => {
      this._layout.meters = this._layout.meters.filter((m) => m !== meter);
      this._selectedMeterId = null;
      this._changed();
    });
    inspector.append(sourceField, this._followField(meter), this._channelFields(meter, T("mvc.allChannels")), edgeField, labelField, remove);
  }

  _field(labelText) {
    const field = document.createElement("div");
    field.className = "field";
    const label = document.createElement("label");
    label.textContent = labelText;
    field.appendChild(label);
    return field;
  }

  _numberField(labelText, value, onChange) {
    const field = this._field(labelText);
    const input = document.createElement("input");
    input.type = "number";
    input.value = value;
    input.addEventListener("change", () => {
      const v = parseInt(input.value, 10);
      if (Number.isFinite(v)) onChange(v);
      this._dirty = true;
      this._setStatus(T("mvc.74aa7e"), "dirty");
      this._render();
    });
    field.appendChild(input);
    return field;
  }
}

function place(box, r, scale) {
  box.style.left = `${Math.round(r.x * scale)}px`;
  box.style.top = `${Math.round(r.y * scale)}px`;
  box.style.width = `${Math.round(r.width * scale)}px`;
  box.style.height = `${Math.round(r.height * scale)}px`;
}

// `querySelector`s Attribut-Selektor bricht bei Sonderzeichen in
// `data-pip-id` (unsere eigenen IDs enthalten nur [a-z0-9-], aber robust
// gegen künftige ID-Formate) — minimaler Ersatz für `CSS.escape` ohne
// Browser-Kompatibilitätsannahmen.
function cssEscape(s) {
  return String(s).replace(/[^a-zA-Z0-9_-]/g, (c) => `\\${c}`);
}

// `if (!customElements.get(...))`-Guard (Nutzerfund 2026-08-24, "zeigt
// im property panel keine ui sondern nur mehr das JSON sources"): fehlte
// hier bislang, anders als bei jedem anderen Node-UI-Bundle in diesem
// Repo (omp-video-mixer-me/omp-audio-mixer/omp-viewer/...). `mountUIBundle`
// (ui/shell/ui-bundle.ts) importiert `<apiBase>/ui/bundle.js` per
// natives `import()`, mit `apiBase` = `/api/v1/nodes/<nodeId>` — jede
// zweite Instanz dieses Node-Typs (oder dieselbe Instanz nach einem
// Rollen-Neustart mit neuer nodeId) hat eine andere Bundle-URL, der
// Browser cacht Module NUR pro exakter URL, führt das Modul also ein
// zweites Mal aus — `customElements.define` ohne Guard warf dann
// `NotSupportedError`, das `mountUIBundle`s try/catch still schluckte
// und auf das generische Parameter-Panel zurückfallen ließ (dort
// erscheint "sources" als roher JSON-String, s. main.rs `readonly:true`).
if (!customElements.get("omp-multiviewer-custom-panel")) {
  customElements.define("omp-multiviewer-custom-panel", OmpMultiviewerCustomPanel);
}

// Bestätigung/Texteingabe über die Kit-Elemente <omp-confirm>/<omp-prompt> der Shell (nie window.confirm/prompt/alert).
// Ohne die Elemente (Bundle außerhalb der Shell): ablehnen bzw. abbrechen.
function confirmDialog(message, confirmLabel) {
  return new Promise((resolve) => {
    if (!customElements.get("omp-confirm")) return resolve(false);
    const el = document.createElement("omp-confirm");
    el.textContent = message;
    if (confirmLabel) el.setAttribute("confirm-label", confirmLabel);
    el.addEventListener("resolve", (ev) => { resolve(ev.detail); el.remove(); }, { once: true });
    document.body.appendChild(el);
  });
}
function promptDialog(message, initial) {
  return new Promise((resolve) => {
    if (!customElements.get("omp-prompt")) return resolve(null);
    const el = document.createElement("omp-prompt");
    el.textContent = message;
    if (initial) el.setAttribute("value", initial);
    el.addEventListener("resolve", (ev) => { resolve(ev.detail); el.remove(); }, { once: true });
    document.body.appendChild(el);
  });
}
