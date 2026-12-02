// i18n (de/en): Sprache aus <html lang> (setzt die Shell, ui/shell/i18n.ts),
// Fallback Deutsch. Eigenes Mini-t(), weil Node-Bundles keine Shell-Imports nutzen.
const T = (() => {
  const D = {
    de: {
      "loadingPreview": "lade Vorschau …",
      "notConnected": "nicht verbunden",
      "frameRate": "Bildrate",
      "fps": "{fps} Bilder/s",
      "audioInputs": "Audio-Eingänge",
      "addAudioInput": "+ Audio-Eingang",
      "settings": "Einstellungen",
      "settingsTitle": "Bildrate und Audio-Eingänge",
      "close": "Schließen",
      "removeInput": "Audio-Eingang entfernen",
      "noInputs": "keine Audio-Eingänge"
  },
    en: {
      "loadingPreview": "loading preview …",
      "notConnected": "not connected",
      "frameRate": "Frame rate",
      "fps": "{fps} fps",
      "audioInputs": "Audio inputs",
      "addAudioInput": "+ Audio input",
      "settings": "Settings",
      "settingsTitle": "Frame rate and audio inputs",
      "close": "Close",
      "removeInput": "Remove audio input",
      "noInputs": "no audio inputs"
  },
  };
  const lang = document.documentElement.lang === "en" ? "en" : "de";
  return (k, p) => {
    let s = (D[lang] && D[lang][k]) ?? D.de[k] ?? k;
    if (p) for (const x in p) s = s.split("{" + x + "}").join(p[x]);
    return s;
  };
})();

// Bilder per Push (WebSocket, jedes sofort, sobald der Node es fertig hat); kommt keiner zustande, Einzelbild-Polling wie
// zuvor. Nachricht binaer = JPEG, "noframe" = kein Bild; jedes verarbeitete Bild wird quittiert, damit sich nichts staut.
// Gleiche Funktion in omp-viewer und omp-multiviewer (Node-Bundles haben keine gemeinsamen Importe).
function showPictures(img, base, token) {
  const query = token ? `?access_token=${encodeURIComponent(token)}` : "";
  let ws, poll, retry, objectUrl, stopped = false, pollMs = 500;
  const stopPolling = () => { clearInterval(poll); poll = undefined; };
  const startPolling = () => {
    stopPolling();
    const next = () => { img.src = `${base}${query}${query ? "&" : "?"}_=${Date.now()}`; };
    next();
    poll = setInterval(() => { if (img.complete) next(); }, pollMs);
  };
  const connect = () => {
    ws = new WebSocket(`${location.protocol === "https:" ? "wss" : "ws"}://${location.host}${base}/ws${query}`);
    ws.onmessage = (ev) => {
      stopPolling();
      const ack = () => { if (ws.readyState === WebSocket.OPEN) ws.send("1"); };
      if (typeof ev.data === "string") {
        img.removeAttribute("src");
        img.dispatchEvent(new Event("error"));
        return;
      }
      const previous = objectUrl;
      objectUrl = URL.createObjectURL(ev.data);
      img.src = objectUrl;
      img.decode().catch(() => {}).finally(() => { if (previous) URL.revokeObjectURL(previous); ack(); });
    };
    ws.onclose = () => {
      if (stopped) return;
      if (!poll) startPolling();
      retry = setTimeout(connect, 3000);
    };
  };
  connect();
  return {
    setPollMs(ms) { pollMs = ms; if (poll) startPolling(); },
    stop() {
      stopped = true;
      stopPolling();
      clearTimeout(retry);
      ws.close();
      if (objectUrl) URL.revokeObjectURL(objectUrl);
    },
  };
}

// Node-UI-Bundle des Viewers (UMSETZUNG.md C6, ARCHITECTURE.md §4.5):
// zeigt den MJPEG-Preview-Stream als <img>. Bis K4 (docs/END-GOAL-
// FEATURES.md Kapitel 10 Entscheidungssitzung Punkt 5) zeigte die Quelle
// direkt auf den node-eigenen, zweiten Preview-HTTP-Listener
// (OMP_VIEWER_PREVIEW_PORT, preview.rs) — das umging die Orchestrator-
// Auth komplett und verlangte, dass der Browser jeden Node-Host direkt
// erreicht. Jetzt läuft der Stream durch den generischen
// Orchestrator-Proxy (`GET /api/v1/nodes/<id>/stream/previewUrl`, löst
// intern denselben previewUrl-Parameter auf und reicht die Antwort
// durch) — derselbe Auth-Schutz wie jeder andere `/api/v1`-Endpunkt,
// der Browser kennt nie Host/Port des zweiten Node-Ports.
//
// 2026-08-06 (Nutzerwunsch: "dynamische Anzahl an Eingängen ... damit
// ich zb den mxf player hinrouten kann und alle Gruppen sehe"): zeigt
// jetzt zusätzlich `<omp-meter>`-Pegelbalken für beliebig viele, zur
// Laufzeit hinzufügbare Audio-Eingänge — jeder ein eigener,
// NMOS-discoverbarer IS-05-Receiver (`main.rs`s `addAudioInput`/
// `removeAudioInput`, `omp_node_sdk::NodeHandle::add_receiver`, erste
// Nutzung dieser SDK-Fähigkeit). `<omp-meter>` selbst kommt aus
// `ui/kit` (global von der Shell registriert, s. `ui/kit/index.ts`) —
// hier direkt per `document.createElement`, kein eigener Import nötig.
class OmpViewerPanel extends HTMLElement {
  connectedCallback() {
    const nodeId = this.getAttribute("node-id");
    const shadow = this.attachShadow({ mode: "open" });

    const style = document.createElement("style");
    style.textContent = `
      :host { display: block; font-family: sans-serif; color: #eee; }
      .preview-wrap { position: relative; container-type: inline-size; }
      /* Ohne Video (nicht verbunden): schwarze 16:9-Fläche, damit das Untertitel-Overlay trotzdem sichtbar ist
         (Aux-Eingang „Untertitel“ funktioniert unabhängig vom Videoeingang) */
      .preview-wrap.novideo { aspect-ratio: 16 / 9; background: #000; border: 1px solid #444; box-sizing: border-box; }
      /* Untertitel (Aux-Eingang): HTML-Overlay, nicht ins Bild gerendert */
      .sub {
        position: absolute; left: 4%; right: 4%; bottom: 14%; text-align: center; color: #fff;
        font-size: 4.4cqw; line-height: 1.25; font-weight: 600; white-space: pre-line; pointer-events: none;
        text-shadow: 0 0 3px #000, 0 0 3px #000, 1px 1px 2px #000;
      }
      .sub:empty { display: none; }
      .tc {
        position: absolute; left: 6px; top: 6px; background: rgba(0,0,0,.65); color: #fff; font: 600 13px monospace;
        padding: 1px 6px; border-radius: 3px; pointer-events: none;
      }
      .umd {
        position: absolute; left: 0; right: 0; bottom: 0; text-align: center;
        background: rgba(0,0,0,.6); color: #fff; font-size: 12px; padding: 2px 4px;
        pointer-events: none;
      }
      img {
        display: block; width: 100%; background: #000;
        border: 1px solid #444;
      }
      p { font-size: 12px; color: #888; }
      .fps-control {
        display: flex; align-items: center; gap: 6px; margin-top: 6px;
      }
      .fps-control label { font-size: 11px; color: #aaa; }
      .fps-control select {
        background: #333; color: #eee; border: 1px solid #555; border-radius: 3px;
        font-size: 11px; padding: 2px 4px;
      }
      .settings-btn {
        margin-top: 6px; background: #333; color: #eee; border: 1px solid #555; border-radius: 3px;
        cursor: pointer; font-size: 11px; padding: 3px 8px;
      }
      .settings-overlay { position: fixed; inset: 0; z-index: 1000; background: rgba(0,0,0,.55); display: flex; align-items: center; justify-content: center; }
      .settings-overlay[hidden] { display: none; }
      .settings-dialog { background: #1e1e1e; border: 1px solid #555; border-radius: 6px; padding: 12px; width: min(92vw, 420px); max-height: 86vh; overflow: auto; display: flex; flex-direction: column; gap: 10px; }
      .settings-head { display: flex; justify-content: space-between; align-items: center; font-weight: 700; font-size: 12px; text-transform: uppercase; letter-spacing: .04em; }
      .settings-close { background: none; border: none; color: #eee; cursor: pointer; font-size: 14px; }
      /* Audio-Pegel als HTML-Overlay über dem Bild (nicht ins Video gerendert): senkrechte Balken am rechten Rand */
      .meters-overlay {
        position: absolute; right: 6px; top: 6px; bottom: 26px; display: flex; flex-direction: row; gap: 3px;
        align-items: stretch; pointer-events: none; padding: 3px; border-radius: 3px; background: rgba(0,0,0,.35);
      }
      .meters-overlay:empty { display: none; }
      .meters-overlay .meter-col { display: flex; }
      .meters-overlay omp-meter { width: 8px; height: 100%; }
      .audio-inputs { margin-top: 10px; }
      .audio-inputs h4 { margin: 0 0 6px 0; font-size: 12px; color: #aaa; font-weight: normal; }
      .input-row {
        display: flex; align-items: center; gap: 8px; margin-bottom: 6px;
      }
      .input-row .label { font-size: 11px; flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
      .input-row button {
        background: #333; color: #eee; border: 1px solid #555; border-radius: 3px;
        cursor: pointer; font-size: 11px; padding: 2px 6px;
      }
      .add-btn {
        margin-top: 4px; background: #2d4a2d; color: #eee; border: 1px solid #4a7a4a;
        border-radius: 3px; cursor: pointer; font-size: 11px; padding: 4px 8px;
      }
    `;

    // Einmal hier oben geholt (vormaliger Bug: `token` war nur INNERHALB
    // von `previewUrl()`s eigenem Scope deklariert, ein zweiter, davon
    // unabhängiger Verweis weiter unten bei `levelsUrl` griff auf eine
    // dort gar nicht existierende Variable zu — per Lesen gefunden, beim
    // FPS-Umbau gleich mitbehoben).
    const token = localStorage.getItem("omp-auth-token");

    const call = (method, body) =>
      fetch(`/api/v1/nodes/${nodeId}/methods/${method}`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body || {}),
      });

    const setParam = (name, value) =>
      fetch(`/api/v1/nodes/${nodeId}/params/${encodeURIComponent(name)}`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ value }),
      });

    const getParam = async (name) => {
      const res = await fetch(`/api/v1/nodes/${nodeId}/params/${encodeURIComponent(name)}`);
      if (!res.ok) return undefined;
      return (await res.json()).value;
    };

    const img = document.createElement("img");
    img.alt = "Vorschau";
    img.width = 320;
    // Bis zum ersten erfolgreichen Frame (oder dauerhaft, falls nie
    // verbunden) versteckt — sonst zeigt der Browser sein natives
    // "broken image"-Icon an, sobald `/preview` mangels verbundenem
    // Sender mit 503 statt echtem JPEG antwortet (Nutzerfund
    // 2026-08-21: "wenn viewer nicht connected, dann wird ein broken
    // image angezeigt, stattdessen sollte 'not connected' stehen").
    img.style.display = "none";

    // Quellenbezeichnung als HTML-Overlay über dem Bild (nicht ins Video
    // gerendert — das kostete CPU je Bild).
    const wrap = document.createElement("div");
    wrap.className = "preview-wrap novideo";
    const umd = document.createElement("div");
    umd.className = "umd";
    const sub = document.createElement("div");
    sub.className = "sub";
    const tcBox = document.createElement("div");
    tcBox.className = "tc";
    tcBox.dataset.role = "viewer-timecode";
    tcBox.style.display = "none";
    wrap.append(img, sub, umd, tcBox);
    const refreshSubtitle = async () => {
      const t = await getParam("subtitle");
      sub.textContent = t || "";
      const tc = await getParam("timecode");
      tcBox.textContent = tc || "";
      tcBox.style.display = tc ? "" : "none";
    };
    refreshSubtitle();
    this._subInterval = setInterval(refreshSubtitle, 250);
    const refreshLabel = async () => {
      const l = await getParam("connectedLabel");
      umd.textContent = l || "";
      umd.style.display = l ? "" : "none";
    };
    refreshLabel();
    this._labelInterval = setInterval(refreshLabel, 2000);

    const status = document.createElement("p");
    status.textContent = T("loadingPreview");

    // Vorschau-Bildrate (Nutzerauftrag 2026-09-03: "die fps ...
    // einstellbar in der UI, damit man auch ruckelfrei das Video
    // kontrollieren kann") — steuert ZWEI Dinge zugleich: den Server-
    // seitigen MJPEG-Encode-Takt (`PATCH .../params/previewFps`,
    // `pipeline::rebuild_mjpeg_branch`) UND das eigene Poll-Intervall
    // hier (schneller pollen als der Server encodiert brächte nichts —
    // immer dasselbe letzte Bild, s. `nodes/omp-mediaio/src/preview.rs`).
    const fpsRow = document.createElement("div");
    fpsRow.className = "fps-control";
    const fpsLabel = document.createElement("label");
    fpsLabel.textContent = T("frameRate");
    fpsLabel.htmlFor = "fps-select";
    const fpsSelect = document.createElement("select");
    fpsSelect.id = "fps-select";
    for (const fps of [1, 2, 5, 10, 15, 25]) {
      const opt = document.createElement("option");
      opt.value = String(fps);
      opt.textContent = T("fps", { fps });
      fpsSelect.appendChild(opt);
    }
    fpsRow.append(fpsLabel, fpsSelect);

    const rowsContainer = document.createElement("div");
    rowsContainer.className = "meters-overlay";
    wrap.append(rowsContainer);
    const addBtn = document.createElement("button");
    addBtn.className = "add-btn";
    addBtn.textContent = T("addAudioInput");
    // Die Pegel liegen als Overlay über dem Bild; Bildrate und Verwalten (+/✕) im Einstellungsdialog.

    const settingsBtn = document.createElement("button");
    settingsBtn.className = "settings-btn";
    settingsBtn.textContent = `⚙ ${T("settings")}`;
    settingsBtn.title = T("settingsTitle");
    const overlay = document.createElement("div");
    overlay.className = "settings-overlay";
    overlay.hidden = true;
    const dialog = document.createElement("div");
    dialog.className = "settings-dialog";
    dialog.setAttribute("role", "dialog");
    const head = document.createElement("div");
    head.className = "settings-head";
    const headTitle = document.createElement("span");
    headTitle.textContent = T("settings");
    const closeBtn = document.createElement("button");
    closeBtn.className = "settings-close";
    closeBtn.textContent = "✕";
    closeBtn.title = T("close");
    head.append(headTitle, closeBtn);
    const manageSection = document.createElement("div");
    manageSection.className = "audio-inputs";
    const manageTitle = document.createElement("h4");
    manageTitle.textContent = T("audioInputs");
    const manageList = document.createElement("div");
    manageSection.append(manageTitle, manageList, addBtn);
    dialog.append(head, fpsRow, manageSection);
    overlay.append(dialog);
    const setSettings = (open) => {
      overlay.hidden = !open;
      if (open) renderInputs();
    };
    settingsBtn.addEventListener("click", () => setSettings(overlay.hidden));
    closeBtn.addEventListener("click", () => setSettings(false));
    overlay.addEventListener("click", (ev) => { if (ev.target === overlay) setSettings(false); });
    this._onKey = (ev) => { if (ev.key === "Escape" && !overlay.hidden) setSettings(false); };
    window.addEventListener("keydown", this._onKey);

    shadow.append(style, wrap, status, settingsBtn, overlay);

    // Bewusst per `style.display` statt `status.remove()` umgeschaltet
    // (vormaliger Bug: nach dem ersten erfolgreichen Frame war `status`
    // dauerhaft aus dem DOM entfernt — trennte sich der Sender SPÄTER
    // wieder, lief der `error`-Handler zwar noch, änderte aber nur noch
    // ein bereits entferntes, unsichtbares Element; das Bild blieb als
    // Browser-natives "broken image"-Icon sichtbar, ohne jeden Text).
    img.addEventListener("load", () => {
      status.style.display = "none";
      img.style.display = "";
      wrap.classList.remove("novideo");
    });
    img.addEventListener("error", () => {
      img.style.display = "none";
      wrap.classList.add("novideo");
      status.textContent = T("notConnected");
      status.style.display = "";
    });
    // `multipart/x-mixed-replace` rendert Chromium nicht mehr (s. `omp-mediaio/src/preview.rs`), daher Einzelbilder.
    this._pictures = showPictures(img, `/api/v1/nodes/${nodeId}/stream/previewUrl`, token);

    // Aktuellen Server-Wert beim Laden übernehmen (Select + eigenes
    // Poll-Tempo) statt immer bei den festen 500ms zu bleiben — betrifft
    // z. B. einen Reload derselben Node-Instanz, deren FPS zuvor schon
    // geändert wurde.
    getParam("previewFps").then((fps) => {
      if (!fps) return;
      fpsSelect.value = String(fps);
      this._pictures.setPollMs(Math.max(20, Math.round(1000 / fps)));
    });
    fpsSelect.addEventListener("change", () => {
      const fps = Number(fpsSelect.value);
      setParam("previewFps", fps);
      this._pictures.setPollMs(Math.max(20, Math.round(1000 / fps)));
    });

    // id -> {row, meter}. Neu ankommende `inputId`s aus dem SSE-Strom,
    // die (noch) keine Zeile haben (Race zwischen `addAudioInput`-Antwort
    // und dem nächsten `renderInputs()`-Poll), werden einfach verworfen —
    // der nächste Poll holt sie nach.
    const meterEls = new Map();

    const renderInputs = async () => {
      const inputs = (await getParam("audioInputs")) || [];
      renderManage(inputs);
      const currentIds = new Set(inputs.map((i) => i.id));
      for (const id of meterEls.keys()) {
        if (!currentIds.has(id)) {
          meterEls.get(id).row.remove();
          meterEls.delete(id);
        }
      }
      for (const input of inputs) {
        if (meterEls.has(input.id)) {
          meterEls.get(input.id).row.title = input.label;
          continue;
        }
        const row = document.createElement("div");
        row.className = "meter-col";
        row.title = input.label;
        const meter = document.createElement("omp-meter");
        row.append(meter);
        rowsContainer.appendChild(row);
        meterEls.set(input.id, { row, meter });
      }
    };

    // Verwaltungsliste im Dialog (Entfernen); nur gefüllt, solange der Dialog sichtbar sein kann
    const renderManage = (inputs) => {
      manageList.textContent = "";
      if (!inputs.length) {
        const p = document.createElement("p");
        p.textContent = T("noInputs");
        manageList.append(p);
        return;
      }
      for (const input of inputs) {
        const row = document.createElement("div");
        row.className = "input-row";
        const labelEl = document.createElement("span");
        labelEl.className = "label";
        labelEl.textContent = input.label;
        const removeBtn = document.createElement("button");
        removeBtn.textContent = "✕";
        removeBtn.title = T("removeInput");
        removeBtn.addEventListener("click", () => call("removeAudioInput", { id: input.id }).then(renderInputs));
        row.append(labelEl, removeBtn);
        manageList.append(row);
      }
    };
    addBtn.addEventListener("click", () => {
      // Drag & Drop im Flow-Editor verbindet die Quelle danach wie bei
      // jedem anderen Receiver auch (IS-05-PATCH, `AudioInputControl`
      // in `main.rs`) — dieser Button legt nur den leeren Empfänger an.
      call("addAudioInput", {}).then(() => setTimeout(renderInputs, 500));
    });

    renderInputs();
    this._inputsInterval = setInterval(renderInputs, 3000);

    // Ein SSE-Strom für ALLE Audio-Eingänge (`inputId`-markiert), s.
    // `main.rs`/`audio_meters.rs`-Moduldoku — gleiches Muster wie
    // `omp-audio-mixer`s `/levels`.
    getParam("levelsUrl").then((url) => {
      if (!url) return;
      const streamUrl = token
        ? `/api/v1/nodes/${nodeId}/stream/levelsUrl?access_token=${encodeURIComponent(token)}`
        : `/api/v1/nodes/${nodeId}/stream/levelsUrl`;
      this._levelsSource = new EventSource(streamUrl);
      this._levelsSource.onmessage = (ev) => {
        let parsed;
        try {
          parsed = JSON.parse(ev.data);
        } catch {
          return;
        }
        const refs = meterEls.get(parsed.inputId);
        if (refs) {
          refs.meter.value = parsed.rms;
          refs.meter.peak = parsed.peak;
        }
      };
    });
  }

  disconnectedCallback() {
    window.removeEventListener("keydown", this._onKey);
    clearInterval(this._inputsInterval);
    this._pictures?.stop();
    clearInterval(this._labelInterval);
    clearInterval(this._subInterval);
    if (this._levelsSource) this._levelsSource.close();
  }
}

if (!customElements.get("omp-viewer-panel")) {
  customElements.define("omp-viewer-panel", OmpViewerPanel);
}
