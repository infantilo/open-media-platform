// ui/modules/host.ts
function host() {
  const h = globalThis.__omp;
  if (!h) throw new Error("Host-Schnittstelle der Shell fehlt (globalThis.__omp)");
  return h;
}
var t = (key, params) => host().t(key, params);
var addMessages = (lang, dict) => host().addMessages(lang, dict);
var apiFetch = (input, init) => host().apiFetch(input, init);
var showToast = (message, opts) => host().showToast(message, opts);
var dateLocale = () => host().dateLocale();
var confirmDialog = (message, opts) => host().confirmDialog(message, opts);
var deckTabRegister = (id, label, el2) => host().deckTab?.register(id, label, el2);
var deckTabUnregister = (id) => host().deckTab?.unregister(id);

// ui/modules/newscut/messages.ts
var messages = {
  de: {
    "nc.title": "News Cut",
    "nc.new": "Neues Schnittprojekt",
    "nc.name": "Titel",
    "nc.format": "Format",
    "nc.create": "Anlegen",
    "nc.open": "\xD6ffnen",
    "nc.delete": "L\xF6schen",
    "nc.deleteAsk": "Projekt \u201E{p0}\u201C l\xF6schen? Gerenderte Assets bleiben erhalten.",
    "nc.noProjects": "Noch kein Projekt.",
    "nc.updated": "Ge\xE4ndert",
    "nc.back": "\u2190 Projekte",
    "nc.save": "Speichern",
    "nc.unsaved": "Nicht gespeicherte \xC4nderungen verwerfen?",
    "nc.dirty": "nicht gespeichert",
    "nc.saved": "gespeichert",
    "nc.conflict": "Das Projekt wurde inzwischen von jemand anderem gespeichert. Bitte neu \xF6ffnen.",
    "nc.sources": "Material",
    "nc.search": "Suchen",
    "nc.recording": "\u25CF Aufnahme l\xE4uft",
    "nc.noSources": "Kein Material im Eingang.",
    "nc.source": "Quelle",
    "nc.pickSource": "Links Material w\xE4hlen.",
    "nc.preparing": "Schnitt-Proxy wird vorbereitet \u2026",
    "nc.available": "{p0} verf\xFCgbar",
    "nc.stillGrowing": "w\xE4chst noch",
    "nc.proxyError": "Proxy fehlgeschlagen: {p0}",
    "nc.retry": "Erneut versuchen",
    "nc.unverified": "Proxy weicht von der fertigen Datei ab \u2013 bitte neu erzeugen.",
    "nc.play": "\u25B6",
    "nc.markIn": "In (I)",
    "nc.markOut": "Out (O)",
    "nc.insertAV": "Einf\xFCgen Bild+Ton",
    "nc.overAV": "\xDCberschreiben Bild+Ton",
    "nc.overV": "Nur Bild dar\xFCber",
    "nc.addAtmo": "Ton auf A2",
    "nc.timeline": "Zeitleiste",
    "nc.cursor": "Einf\xFCgemarke",
    "nc.noPicture": "kein Bild",
    "nc.rulerHint": "Klicken oder ziehen: Einf\xFCgemarke setzen",
    "nc.toPlayout": "An Playlist anh\xE4ngen",
    "nc.playoutDenied": "Playout-Automationen nicht abrufbar (Rechte?)",
    "nc.noAutomation": "Keine laufende Playout-Automation",
    "nc.pickAutomation": "Anh\xE4ngen an: ",
    "nc.appendAsk": "{p0} Clips an die Playlist von \u201E{p1}\u201C anh\xE4ngen?",
    "nc.appended": "An {p0} angeh\xE4ngt",
    "nc.dragHint": "Kante ziehen: k\xFCrzen/verl\xE4ngern \xB7 Clip ziehen: umsortieren \xB7 mit Shift: ohne Nachr\xFCcken, frei platzieren \xB7 Entf: gew\xE4hlten Clip l\xF6schen (Shift+Entf: L\xFCcke schlie\xDFen) \xB7 Strg+Z / Strg+Umschalt+Z: r\xFCckg\xE4ngig / wiederholen \xB7 Tasten wirken auf den markierten Bereich (\u2328)",
    "nc.focus": "Tastatur",
    "nc.keysHint": "Leertaste: Wiedergabe/Pause \xB7 L: Wiedergabe (erneut: schneller) \xB7 K/Esc: Stopp \xB7 J: 1 s zur\xFCck \xB7 \u2190/\u2192: 1 Bild (Umschalt: 10) \xB7 \u2191/\u2193: Schnitt zur\xFCck/vor \xB7 Pos1/Ende \xB7 I/O: Marken \xB7 Entf: l\xF6schen \xB7 Strg+Z/Y \xB7 Strg+S: speichern",
    "nc.nothingToUndo": "Nichts r\xFCckg\xE4ngig zu machen.",
    "nc.nothingToRedo": "Nichts zu wiederholen.",
    "nc.toEnd": "ans Ende",
    "nc.trackV": "V Bild",
    "nc.trackA1": "A1 O-Ton",
    "nc.trackA2": "A2 Voice-over",
    "nc.trackG1": "G1 Grafik",
    "nc.gfx": "Grafik",
    "nc.gfxAdd": "\uFF0B Grafik",
    "nc.tplEdit": "Vorlagen bearbeiten \u2026",
    "nc.gfxEditNoNode": "Der Vorlagen-Editor braucht einen laufenden Grafik-Node (omp-ograf). Bitte einen starten.",
    "nc.gfxNone": "(keine Vorlagen)",
    "nc.gfxLen": "L\xE4nge (Bilder)",
    "nc.gfxSteps": "Fortsetzen bei",
    "nc.gfxStepsHint": "Bilder ab Beginn der Grafik, getrennt durch Komma (mehrstufige Vorlagen)",
    "nc.gfxAddItem": "\uFF0B Eintrag",
    "nc.gfxEdit": "Felder bearbeiten \u2026",
    "nc.close": "Schlie\xDFen",
    "nc.monitor": "Monitor Zeitleiste",
    "nc.removeHint": "Gew\xE4hlten Clip bzw. die gew\xE4hlte Grafik entfernen (Entf)",
    "nc.gfxNoNode": "Keine Grafik-Vorlagen gefunden (Verzeichnis OMP_OGRAF_TEMPLATES).",
    "nc.gfxCancel": "Abbrechen",
    "nc.gfxCancelHint": "Schlie\xDFen und die \xC4nderungen an dieser Grafik seit dem \xD6ffnen verwerfen (Esc)",
    "nc.gfxSaveRender": "Speichern und Vorschau rendern",
    "nc.gfxSaveRenderHint": "Speichert das Projekt und rendert die Vorschau im Hintergrund",
    "nc.gfxAddHint": "Legt an der Einf\xFCgemarke einen Platzhalter auf G1 an; die Grafik w\xE4hlst du im Grafikfenster",
    "nc.gfxPlaceholder": "\u2014 Grafik w\xE4hlen \u2014",
    "nc.gfxPickPlaceholder": "\u2014 Grafik w\xE4hlen \u2014",
    "nc.gfxChoose": "Grafik w\xE4hlen \u2026",
    "nc.gfxChooseHint": "W\xE4hle oben eine Grafik. Danach erscheinen hier ihre Felder (und bei Grafiken des Renderdienstes die Vorschau).",
    "nc.gfxMissing": "Die Vorlage \u201E{p0}\u201C gibt es in der Bibliothek nicht mehr. W\xE4hle oben eine andere.",
    "nc.gfxGroupBuiltin": "Eingebaut (Vorschau im Monitor)",
    "nc.gfxGroupRenderer": "Renderdienst (Vorschau im Grafikfenster)",
    "nc.gfxOut": "Aus bei",
    "nc.gfxOutHint": "Beginn der Ausblendung (Bilder ab Beginn der Grafik); leer = automatisch am Ende",
    "nc.gfxDur": "{p0} Bilder ({p1})",
    "nc.gfxFrame": "Bild {p0} von {p1} \xB7 {p2}",
    "nc.gfxSetContinue": "C setzen",
    "nc.gfxSetContinueHint": "\u201EFortsetzen\u201C-Marke an diesem Bild setzen (Taste C)",
    "nc.gfxSetOut": "O setzen",
    "nc.gfxSetOutHint": "Aus-Marke an diesem Bild setzen: hier beginnt die Ausblendung (Taste O)",
    "nc.gfxClearMarks": "Marken l\xF6schen",
    "nc.gfxScrubHint": "Ziehen zum Durchsehen \xB7 \u2190/\u2192 ein Bild, Umschalt \xB110 \xB7 C = Fortsetzen, O = Aus",
    "nc.gfxPreviewWait": "Vorschau wird gerendert \u2026",
    "nc.gfxProvider": "Gerendert von",
    "nc.gfxProviderAuto": "automatisch ({p0})",
    "nc.gfxProviderBuiltin": "eingebaut",
    "nc.gfxProviderRenderer": "Renderdienst",
    "nc.gfxNeedsRenderer": "Diese Vorlage braucht den externen Renderdienst; er ist in dieser Installation nicht eingerichtet.",
    "nc.gfxRendererMark": "Vorschau im Grafikfenster",
    "nc.clip": "Clip",
    "nc.noClip": "Clip in der Zeitleiste anklicken.",
    "nc.in": "In (Bild der Quelle)",
    "nc.out": "Out (exklusiv)",
    "nc.at": "Position",
    "nc.gain": "Pegel dB",
    "nc.fadeIn": "Einblende (Bilder)",
    "nc.fadeOut": "Ausblende (Bilder)",
    "nc.unlink": "Bild/Ton l\xF6sen",
    "nc.remove": "Entfernen",
    "nc.removeRipple": "Entfernen und aufr\xFCcken",
    "nc.impossible": "Nicht m\xF6glich: ung\xFCltiger Bereich oder \xDCberlappung.",
    "nc.record": "\u25CF Voice-over aufnehmen",
    "nc.stop": "\u25A0 Aufnahme beenden",
    "nc.latency": "Mikrofon-Verz\xF6gerung ms",
    "nc.noMic": "Mikrofon nicht verf\xFCgbar (Freigabe fehlt oder keine sichere Verbindung).",
    "nc.output": "Ausgabe",
    "nc.preview": "Vorschau rendern",
    "nc.renderMxf": "Als MXF ausgeben",
    "nc.renderMp4": "Als MP4 ausgeben",
    "nc.otio": "OpenTimelineIO exportieren",
    "nc.playout": "Playout-Liste exportieren",
    "nc.notDirect": "Nicht direkt sendbar: {p0}",
    "nc.direct": "Direkt sendbar (\xDCberg\xE4nge im Player noch nicht nachgemessen).",
    "nc.saveFirst": "Bitte zuerst speichern.",
    "nc.job": "{p0}: {p1}",
    "nc.queued": "wartet",
    "nc.running": "l\xE4uft",
    "nc.runningPct": "l\xE4uft \u2014 {p0} %",
    "nc.meterHint": "Mikrofonpegel w\xE4hrend der Aufnahme (Spitze in dBFS): Sprache m\xF6glichst zwischen \u221218 und \u22126 dB; rot hei\xDFt \xFCbersteuert. Die Lautheit wird nach der Aufnahme ohnehin auf \u221223 LUFS angeglichen.",
    "nc.livePlay": "\u25B6 Zeitleiste abspielen",
    "nc.liveStop": "\u25A0 Stopp",
    "nc.liveHint": "Spielt die Zeitleiste ab der Einf\xFCgemarke live aus den Proxys ab, ohne zu rendern (Eingabetaste; Esc stoppt). Pegel, Blenden und das Absenken des O-Tons unter Voice-over wie beim Rendern; an Clipgrenzen kann es kurz haken.",
    "nc.liveNoProxy": "{p0} Quelle(n) noch ohne fertigen Proxy \u2014 diese Stellen bleiben schwarz bzw. stumm.",
    "nc.audioBlocked": "Der Browser l\xE4sst noch keinen Ton zu \u2014 einmal in die Seite klicken (z. B. in die Zeitleiste), dann l\xE4uft er.",
    "nc.deck.timeline": "ZEITLEISTE",
    "nc.deck.insert": "EINF\xDCGEN",
    "nc.deck.over": "\xDCBERSCHR.",
    "nc.deck.atmo": "ATMO",
    "nc.deck.end": "ANS ENDE",
    "nc.deck.save": "SPEICHERN",
    "nc.deck.preview": "VORSCHAU",
    "nc.deck.jog": "Quelle",
    "nc.deck.cursor": "Einf\xFCgemarke",
    "nc.deck.openProject": "Projekt \xF6ffnen",
    "nc.renderStarted": "Ausgabe gestartet \u2014 der Fortschritt steht unter der Vorschau.",
    "nc.done": "fertig",
    "nc.failed": "fehlgeschlagen",
    "nc.inReview": "fertig \u2013 neues Asset im Eingang",
    "nc.stale": "Vorschau zeigt einen \xE4lteren Stand.",
    "nc.staleUnsaved": "Zeitleiste ge\xE4ndert \u2014 die Vorschau zeigt den alten Stand. Speichern, dann neu rendern (oder \u201E\u25B6 Zeitleiste abspielen\u201C).",
    "nc.renderAgain": "Vorschau neu rendern",
    "nc.voiceUnavailable": "Voice-over-Aufnahme l\xE4sst sich nicht laden \u2014 l\xE4uft der Orchestrator in der aktuellen Version?",
    "nc.error": "Fehler: {p0}"
  },
  en: {
    "nc.title": "News Cut",
    "nc.new": "New cut project",
    "nc.name": "Title",
    "nc.format": "Format",
    "nc.create": "Create",
    "nc.open": "Open",
    "nc.delete": "Delete",
    "nc.deleteAsk": "Delete project \u201C{p0}\u201D? Rendered assets are kept.",
    "nc.noProjects": "No project yet.",
    "nc.updated": "Changed",
    "nc.back": "\u2190 Projects",
    "nc.save": "Save",
    "nc.unsaved": "Discard unsaved changes?",
    "nc.dirty": "not saved",
    "nc.saved": "saved",
    "nc.conflict": "Someone else saved this project in the meantime. Please reopen it.",
    "nc.sources": "Material",
    "nc.search": "Search",
    "nc.recording": "\u25CF recording",
    "nc.noSources": "No material in the intake.",
    "nc.source": "Source",
    "nc.pickSource": "Pick material on the left.",
    "nc.preparing": "Preparing editing proxy \u2026",
    "nc.available": "{p0} available",
    "nc.stillGrowing": "still growing",
    "nc.proxyError": "Proxy failed: {p0}",
    "nc.retry": "Retry",
    "nc.unverified": "Proxy differs from the finished file \u2013 please rebuild.",
    "nc.play": "\u25B6",
    "nc.markIn": "In (I)",
    "nc.markOut": "Out (O)",
    "nc.insertAV": "Insert picture+sound",
    "nc.overAV": "Overwrite picture+sound",
    "nc.overV": "Picture only on top",
    "nc.addAtmo": "Sound to A2",
    "nc.timeline": "Timeline",
    "nc.cursor": "Insert point",
    "nc.noPicture": "no picture",
    "nc.rulerHint": "Click or drag to set the insert point",
    "nc.toPlayout": "Append to playlist",
    "nc.playoutDenied": "Cannot list playout automations (rights?)",
    "nc.noAutomation": "No playout automation is running",
    "nc.pickAutomation": "Append to: ",
    "nc.appendAsk": "Append {p0} clips to the playlist of {p1}?",
    "nc.appended": "Appended to {p0}",
    "nc.dragHint": "Drag an edge: trim \xB7 drag a clip: reorder \xB7 with Shift: no ripple, free placement \xB7 Del: delete selected clip (Shift+Del: close the gap) \xB7 Ctrl+Z / Ctrl+Shift+Z: undo / redo \xB7 keys act on the marked area (\u2328)",
    "nc.focus": "Keyboard",
    "nc.keysHint": "Space: play/pause \xB7 L: play (again: faster) \xB7 K/Esc: stop \xB7 J: back 1 s \xB7 \u2190/\u2192: 1 frame (Shift: 10) \xB7 \u2191/\u2193: previous/next cut \xB7 Home/End \xB7 I/O: marks \xB7 Del: delete \xB7 Ctrl+Z/Y \xB7 Ctrl+S: save",
    "nc.nothingToUndo": "Nothing to undo.",
    "nc.nothingToRedo": "Nothing to redo.",
    "nc.toEnd": "to end",
    "nc.trackV": "V picture",
    "nc.trackA1": "A1 sound",
    "nc.trackA2": "A2 voice-over",
    "nc.trackG1": "G1 graphics",
    "nc.gfx": "Graphic",
    "nc.gfxAdd": "\uFF0B Graphic",
    "nc.tplEdit": "Edit templates \u2026",
    "nc.gfxEditNoNode": "The template editor needs a running graphics node (omp-ograf). Please start one.",
    "nc.gfxNone": "(no templates)",
    "nc.gfxLen": "Length (frames)",
    "nc.gfxSteps": "Continue at",
    "nc.gfxStepsHint": "Frames from the graphic's start, comma separated (multi-step templates)",
    "nc.gfxAddItem": "\uFF0B Item",
    "nc.gfxEdit": "Edit fields \u2026",
    "nc.close": "Close",
    "nc.monitor": "Timeline monitor",
    "nc.removeHint": "Remove the selected clip or graphic (Del)",
    "nc.gfxNoNode": "No graphics templates found (directory OMP_OGRAF_TEMPLATES).",
    "nc.gfxCancel": "Cancel",
    "nc.gfxCancelHint": "Close and discard the changes to this graphic since opening (Esc)",
    "nc.gfxSaveRender": "Save and render preview",
    "nc.gfxSaveRenderHint": "Saves the project and renders the preview in the background",
    "nc.gfxAddHint": "Adds a placeholder on G1 at the insert point; choose the graphic in the graphics window",
    "nc.gfxPlaceholder": "\u2014 choose a graphic \u2014",
    "nc.gfxPickPlaceholder": "\u2014 choose a graphic \u2014",
    "nc.gfxChoose": "Choose graphic \u2026",
    "nc.gfxChooseHint": "Choose a graphic above. Its fields then appear here (and, for renderer graphics, the preview).",
    "nc.gfxMissing": "The template \u201C{p0}\u201D is no longer in the library. Choose another one above.",
    "nc.gfxGroupBuiltin": "Built-in (preview in the monitor)",
    "nc.gfxGroupRenderer": "Renderer (preview in the graphics window)",
    "nc.gfxOut": "Out at",
    "nc.gfxOutHint": "Start of the out animation (frames from the graphic's start); empty = automatic at the end",
    "nc.gfxDur": "{p0} frames ({p1})",
    "nc.gfxFrame": "Frame {p0} of {p1} \xB7 {p2}",
    "nc.gfxSetContinue": "Set C",
    "nc.gfxSetContinueHint": "Set a continue marker at this frame (key C)",
    "nc.gfxSetOut": "Set O",
    "nc.gfxSetOutHint": "Set the out marker at this frame: the out animation starts here (key O)",
    "nc.gfxClearMarks": "Clear markers",
    "nc.gfxScrubHint": "Drag to scrub \xB7 \u2190/\u2192 one frame, Shift \xB110 \xB7 C = continue, O = out",
    "nc.gfxPreviewWait": "Rendering preview \u2026",
    "nc.gfxProvider": "Rendered by",
    "nc.gfxProviderAuto": "automatic ({p0})",
    "nc.gfxProviderBuiltin": "built-in",
    "nc.gfxProviderRenderer": "renderer",
    "nc.gfxNeedsRenderer": "This template needs the external renderer, which is not set up in this installation.",
    "nc.gfxRendererMark": "preview in the graphics window",
    "nc.clip": "Clip",
    "nc.noClip": "Click a clip in the timeline.",
    "nc.in": "In (source frame)",
    "nc.out": "Out (exclusive)",
    "nc.at": "Position",
    "nc.gain": "Level dB",
    "nc.fadeIn": "Fade in (frames)",
    "nc.fadeOut": "Fade out (frames)",
    "nc.unlink": "Unlink picture/sound",
    "nc.remove": "Remove",
    "nc.removeRipple": "Remove and close gap",
    "nc.impossible": "Not possible: invalid range or overlap.",
    "nc.record": "\u25CF Record voice-over",
    "nc.stop": "\u25A0 Stop recording",
    "nc.latency": "Microphone delay ms",
    "nc.noMic": "Microphone not available (permission missing or insecure connection).",
    "nc.output": "Output",
    "nc.preview": "Render preview",
    "nc.renderMxf": "Render MXF",
    "nc.renderMp4": "Render MP4",
    "nc.otio": "Export OpenTimelineIO",
    "nc.playout": "Export playout list",
    "nc.notDirect": "Not directly playable: {p0}",
    "nc.direct": "Directly playable (transitions in the player not yet measured).",
    "nc.saveFirst": "Please save first.",
    "nc.job": "{p0}: {p1}",
    "nc.queued": "queued",
    "nc.running": "running",
    "nc.runningPct": "running \u2014 {p0} %",
    "nc.meterHint": "Microphone level while recording (peak in dBFS): keep speech roughly between \u221218 and \u22126 dB; red means clipping. Loudness is normalised to \u221223 LUFS after recording anyway.",
    "nc.livePlay": "\u25B6 Play timeline",
    "nc.liveStop": "\u25A0 Stop",
    "nc.liveHint": "Plays the timeline live from the insert point using the proxies, without rendering (Enter; Esc stops). Levels, fades and ducking of natural sound under voice-over as in the render; may hitch briefly at clip boundaries.",
    "nc.liveNoProxy": "{p0} source(s) have no finished proxy yet \u2014 those parts stay black or silent.",
    "nc.audioBlocked": "The browser does not allow sound yet \u2014 click once into the page (e.g. the timeline), then it plays.",
    "nc.deck.timeline": "TIMELINE",
    "nc.deck.insert": "INSERT",
    "nc.deck.over": "OVERWRITE",
    "nc.deck.atmo": "AMBIENCE",
    "nc.deck.end": "TO END",
    "nc.deck.save": "SAVE",
    "nc.deck.preview": "PREVIEW",
    "nc.deck.jog": "Source",
    "nc.deck.cursor": "Insert point",
    "nc.deck.openProject": "Open a project",
    "nc.renderStarted": "Render started \u2014 progress is shown below the preview.",
    "nc.done": "done",
    "nc.failed": "failed",
    "nc.inReview": "done \u2013 new asset in the intake",
    "nc.stale": "Preview shows an older version.",
    "nc.staleUnsaved": "Timeline changed \u2014 the preview shows the old version. Save, then render again (or \u201C\u25B6 Play timeline\u201D).",
    "nc.renderAgain": "Render preview again",
    "nc.voiceUnavailable": "Voice-over recording cannot be loaded \u2014 is the orchestrator running the current version?",
    "nc.error": "Error: {p0}"
  }
};

// ui/modules/newscut/register.ts
addMessages("de", messages.de);
addMessages("en", messages.en);

// ui/modules/newscut/deck-logic.ts
function jobKey(label, j, dirty, t3) {
  if (j?.state === "running") return {
    label,
    sub: `${j.progress ?? 0} %`,
    state: "cue"
  };
  if (j?.state === "queued") return {
    label,
    sub: t3("nc.queued"),
    state: "cue"
  };
  if (j?.state === "failed") return {
    label,
    sub: t3("nc.failed"),
    state: "error",
    dim: dirty
  };
  return {
    label,
    dim: dirty
  };
}
function deckKeys(s, t3) {
  const src = !s.source;
  return [
    {
      act: "step-1",
      key: {
        label: "\u25C0 1",
        dim: src
      }
    },
    {
      act: "play",
      key: {
        label: s.playing ? "\u275A\u275A" : "\u25B6",
        sub: s.frameTc || void 0,
        state: s.playing ? "onair" : "off",
        dim: src
      }
    },
    {
      act: "step+1",
      key: {
        label: "1 \u25B6",
        dim: src
      }
    },
    {
      act: "in",
      key: {
        label: "IN",
        sub: s.inTc || void 0,
        state: s.range ? "preset" : "off",
        dim: src
      }
    },
    {
      act: "out",
      key: {
        label: "OUT",
        sub: s.outTc || void 0,
        state: s.range ? "preset" : "off",
        dim: src
      }
    },
    {
      act: "insert",
      key: {
        label: t3("nc.deck.insert"),
        sub: s.cursorTc,
        state: s.range ? "cue" : "off",
        dim: !s.range
      }
    },
    {
      act: "over",
      key: {
        label: t3("nc.deck.over"),
        sub: s.cursorTc,
        dim: !s.range
      }
    },
    {
      act: "broll",
      key: {
        label: "B-ROLL",
        dim: !s.range
      }
    },
    {
      act: "atmo",
      key: {
        label: t3("nc.deck.atmo"),
        dim: !s.range
      }
    },
    {
      act: "step-10",
      key: {
        label: "\u25C0\u25C0 10",
        dim: src
      }
    },
    {
      act: "step+10",
      key: {
        label: "10 \u25B6\u25B6",
        dim: src
      }
    },
    {
      act: "end",
      key: {
        label: t3("nc.deck.end"),
        sub: s.cursorTc
      }
    },
    {
      act: "save",
      key: {
        label: t3("nc.deck.save"),
        sub: s.dirty ? t3("nc.dirty") : t3("nc.saved"),
        state: s.dirty ? "error" : "off",
        dim: !s.dirty
      }
    },
    // Ausgeben nur mit gespeichertem Stand (wie die Knöpfe): gedimmt, solange ungespeichert
    {
      act: "preview",
      key: jobKey(t3("nc.deck.preview"), s.jobs.preview, s.dirty, t3)
    },
    {
      act: "mxf",
      key: jobKey("MXF", s.jobs.mxf, s.dirty, t3)
    },
    {
      act: "mp4",
      key: jobKey("MP4", s.jobs.mp4, s.dirty, t3)
    },
    {
      act: "live",
      key: {
        label: s.live ? "\u25A0" : "\u25B6",
        sub: t3("nc.deck.timeline"),
        state: s.live ? "onair" : "off"
      }
    }
  ];
}
function layoutNewsCut(s, ctx2, t3) {
  const rows = Math.max(0, ctx2.rows), cols = Math.max(0, ctx2.cols);
  const keys = Array.from({
    length: rows
  }, () => Array(cols).fill(null));
  const acts = Array.from({
    length: rows
  }, () => Array(cols).fill(null));
  const dials = [];
  const dialActs = [];
  if (rows * cols === 0) return {
    keys,
    acts,
    dials,
    dialActs
  };
  if (!s.open) {
    keys[0][0] = {
      label: t3("nc.deck.openProject"),
      dim: true
    };
    return {
      keys,
      acts,
      dials,
      dialActs
    };
  }
  const all = deckKeys(s, t3);
  const cells = rows * cols;
  const perPage = all.length > cells ? Math.max(1, cells - 1) : cells;
  const pages = Math.max(1, Math.ceil(all.length / perPage));
  const page = Math.min(Math.max(0, ctx2.page), pages - 1);
  all.slice(page * perPage, (page + 1) * perPage).forEach((k, i) => {
    keys[Math.floor(i / cols)][i % cols] = k.key;
    acts[Math.floor(i / cols)][i % cols] = k.act;
  });
  const all2 = [
    [
      {
        label: t3("nc.deck.jog"),
        value: s.frameTc || "\u2013",
        dim: !s.source
      },
      "jog"
    ],
    [
      {
        label: t3("nc.deck.cursor"),
        value: s.cursorTc
      },
      "cursor"
    ],
    [
      {
        label: "IN \u2013 OUT",
        value: s.range ? `${s.inTc} \u2013 ${s.outTc}` : "\u2013",
        dim: !s.range
      },
      null
    ]
  ];
  for (const [d, a] of all2.slice(0, Math.max(0, ctx2.dials))) {
    dials.push(d);
    dialActs.push(a);
  }
  return {
    keys,
    acts,
    dials,
    dialActs,
    pages
  };
}

// ui/modules/newscut/live-logic.ts
var DUCK_DB = -12;
var DUCK_RAMP_S = 0.25;
var end = (c) => c.at + (c.out - c.in);
function laneAt(clips, track, f) {
  const c = clips.find((x) => x.track === track && f >= x.at && f < end(x));
  return c ? {
    clip: c,
    srcFrame: c.in + (f - c.at)
  } : null;
}
function duckFactor(clips, f, rate) {
  const t3 = f * rate.den / rate.num;
  const g = Math.pow(10, DUCK_DB / 20);
  let k = 1;
  for (const c of clips) {
    if (c.track !== "a2" || !c.ref.startsWith("vo:")) continue;
    const a = c.at * rate.den / rate.num, b = end(c) * rate.den / rate.num;
    const clip01 = (x) => Math.max(0, Math.min(1, x));
    const w = clip01((t3 - (a - DUCK_RAMP_S)) / DUCK_RAMP_S) * clip01((b + DUCK_RAMP_S - t3) / DUCK_RAMP_S);
    k *= 1 - (1 - g) * w;
  }
  return k;
}
function clipVolume(clips, c, f, rate) {
  let v = Math.pow(10, (c.gainDb ?? 0) / 20);
  const pos = f - c.at, len = c.out - c.in;
  if (c.fadeIn && pos < c.fadeIn) v *= Math.max(0, pos / c.fadeIn);
  if (c.fadeOut && pos >= len - c.fadeOut) v *= Math.max(0, (len - pos) / c.fadeOut);
  if (c.track === "a1") v *= duckFactor(clips, f, rate);
  return Math.max(0, Math.min(1, v));
}

// ui/modules/newscut/gapless-audio.ts
var RESYNC_S = 0.12;
var RESYNC_MIN_MS = 400;
var START_DELAY_S = 0.04;
var AHEAD = 2;
var ctx = null;
function unlockAudio() {
  try {
    ctx ??= new AudioContext();
    if (ctx.state === "suspended") void ctx.resume().catch(() => {
    });
  } catch {
    return null;
  }
  return ctx;
}
function schedulePlan(anchorCtx, anchorPos, seg, segS, dur, now) {
  const when = anchorCtx + (seg * segS - anchorPos);
  if (when + dur <= now) return null;
  if (when >= now) return {
    when,
    offset: 0
  };
  return {
    when: now,
    offset: now - when
  };
}
function needsResync(actual, expected, sinceSyncMs) {
  return sinceSyncMs >= RESYNC_MIN_MS && Math.abs(actual - expected) > RESYNC_S;
}
var GaplessAudio = class {
  url;
  #gain;
  #key;
  #bufs;
  #loading;
  #sched;
  #anchor;
  #synced;
  /** Der Browser lässt noch keinen Ton zu (AudioContext angehalten). */
  onBlocked;
  constructor(url) {
    this.url = url;
    this.#gain = null;
    this.#key = "";
    this.#bufs = /* @__PURE__ */ new Map();
    this.#loading = /* @__PURE__ */ new Set();
    this.#sched = /* @__PURE__ */ new Map();
    this.#anchor = null;
    this.#synced = -1e9;
    this.onBlocked = () => {
    };
    this.#bufKey = (p, seg) => `${p.key}/${seg}`;
  }
  #bufKey;
  #load(p, seg) {
    const k = this.#bufKey(p, seg);
    const c = ctx;
    if (!c || this.#bufs.has(k) || this.#loading.has(k) || seg < 0 || seg * p.segFrames >= p.frames) return Promise.resolve();
    this.#loading.add(k);
    return fetch(this.url(p.key, seg)).then((r) => r.ok ? r.arrayBuffer() : Promise.reject(new Error(String(r.status)))).then((b) => c.decodeAudioData(b)).then((b) => void this.#bufs.set(k, b)).catch(() => void this.#bufs.set(k, null)).finally(() => this.#loading.delete(k));
  }
  #stopAll() {
    for (const s of this.#sched.values()) {
      try {
        s.stop();
      } catch {
      }
      s.disconnect();
    }
    this.#sched.clear();
    this.#anchor = null;
  }
  /** Lädt die Stücke ab der Position und wartet darauf (höchstens `timeoutMs`), damit der erste Ton nicht fehlt. */
  async prime(p, fps, srcFrame, timeoutMs = 1500) {
    if (!unlockAudio()) return;
    const cur = Math.floor(srcFrame / p.segFrames);
    const all = Promise.all([
      this.#load(p, cur),
      this.#load(p, cur + 1)
    ]);
    await Promise.race([
      all,
      new Promise((r) => setTimeout(r, timeoutMs))
    ]);
    void fps;
  }
  /** Je Bild aufrufen: hält den Ton bei `srcFrame` (Quellbild der Zeitleistenposition). */
  follow(p, fps, srcFrame, volume, nowMs) {
    const c = unlockAudio();
    if (!c) return;
    if (c.state !== "running") {
      this.onBlocked();
      return;
    }
    if (p.key !== this.#key) {
      this.#stopAll();
      this.#bufs.clear();
      this.#loading.clear();
      this.#key = p.key;
    }
    if (!this.#gain) {
      this.#gain = c.createGain();
      this.#gain.connect(c.destination);
    }
    this.#gain.gain.setTargetAtTime(Math.max(0, Math.min(1, volume)), c.currentTime, 0.01);
    const segS = p.segFrames / fps;
    const pos = srcFrame / fps;
    const cur = Math.floor(pos / segS + 1e-9);
    for (let k = cur; k <= cur + AHEAD; k++) void this.#load(p, k);
    if (this.#anchor) {
      const actual = this.#anchor.pos + (c.currentTime - this.#anchor.ctx);
      if (needsResync(actual, pos, nowMs - this.#synced)) this.#stopAll();
    }
    if (!this.#anchor) {
      this.#anchor = {
        ctx: c.currentTime + START_DELAY_S,
        pos: pos + START_DELAY_S
      };
      this.#synced = nowMs;
    }
    const a = this.#anchor;
    for (let k = cur; k <= cur + AHEAD; k++) {
      if (this.#sched.has(k)) continue;
      const b = this.#bufs.get(this.#bufKey(p, k));
      if (!b) continue;
      const plan = schedulePlan(a.ctx, a.pos, k, segS, b.duration, c.currentTime + 5e-3);
      if (!plan) continue;
      const s = c.createBufferSource();
      s.buffer = b;
      s.connect(this.#gain);
      s.onended = () => {
        s.disconnect();
        if (this.#sched.get(k) === s) this.#sched.delete(k);
      };
      s.start(plan.when, plan.offset);
      this.#sched.set(k, s);
    }
    for (const key of this.#bufs.keys()) {
      const seg = Number(key.slice(key.lastIndexOf("/") + 1));
      if (seg < cur - 2) this.#bufs.delete(key);
    }
  }
  pause() {
    this.#stopAll();
  }
  clear() {
    this.#stopAll();
    this.#bufs.clear();
    this.#loading.clear();
    this.#key = "";
  }
};

// ui/shell/i18n.ts
var STORAGE_KEY = "omp-lang";
function isLang(v) {
  return v === "de" || v === "en";
}
function detect() {
  if (typeof document === "undefined") return "de";
  try {
    const saved = localStorage.getItem(STORAGE_KEY);
    if (isLang(saved)) return saved;
  } catch {
  }
  try {
    return navigator.language?.toLowerCase().startsWith("de") ? "de" : "en";
  } catch {
    return "de";
  }
}
var current = detect();
try {
  document.documentElement.lang = current;
} catch {
}

// ui/kit/validate.ts
var RULE = "data-omp-rule";
function setRule(field, rule) {
  field.setAttribute(RULE, rule);
}

// ui/kit/gfx-fields.ts
function defaultsOf(schema) {
  const out = {};
  for (const [k, p] of Object.entries(schema?.properties ?? {})) {
    if (p.default !== void 0) out[k] = p.default;
    else if (p.type === "object" && p.properties) out[k] = defaultsOf(p);
  }
  return out;
}
var INPUT = "min-width:0;box-sizing:border-box;";
function small(label, title, on) {
  const b = document.createElement("button");
  b.type = "button";
  b.textContent = label;
  b.title = title;
  b.addEventListener("click", on);
  return b;
}
function buildFields(schema, initial, onChange, labels) {
  const sc = schema ?? {};
  const type = sc.type ?? (sc.properties ? "object" : sc.items ? "array" : "string");
  const wrap = document.createElement("div");
  wrap.style.cssText = "display:flex;flex-direction:column;gap:3px;flex:1;min-width:0;";
  const val = initial !== void 0 ? initial : sc.default;
  if (Array.isArray(sc.enum) && sc.enum.length) {
    const sel = document.createElement("select");
    sc.enum.forEach((v, i) => {
      const o = document.createElement("option");
      o.value = String(v);
      o.textContent = sc.enumNames?.[i] ?? String(v);
      sel.append(o);
    });
    sel.value = String(val ?? sc.enum[0]);
    sel.style.cssText = INPUT;
    sel.addEventListener("change", onChange);
    wrap.append(sel);
    const num3 = type === "integer" || type === "number";
    return {
      el: wrap,
      get: () => num3 ? Number(sel.value) : sel.value,
      set: (v) => void (sel.value = String(v ?? sc.enum[0]))
    };
  }
  if (type === "boolean") {
    const c = document.createElement("input");
    c.type = "checkbox";
    c.checked = !!val;
    c.addEventListener("change", onChange);
    wrap.append(c);
    return {
      el: wrap,
      get: () => c.checked,
      set: (v) => void (c.checked = !!v)
    };
  }
  if (type === "integer" || type === "number") {
    const n = document.createElement("input");
    n.type = "number";
    n.step = type === "integer" ? "1" : "any";
    if (type === "integer") setRule(n, "int");
    if (typeof sc.minimum === "number") n.min = String(sc.minimum);
    if (typeof sc.maximum === "number") n.max = String(sc.maximum);
    n.value = val === void 0 || val === null ? "" : String(val);
    n.style.cssText = INPUT;
    n.addEventListener("input", onChange);
    wrap.append(n);
    return {
      el: wrap,
      get: () => n.value === "" ? 0 : Number(n.value),
      set: (v) => void (n.value = v === void 0 || v === null ? "" : String(v))
    };
  }
  if (type === "array") {
    const rows = [];
    const list = document.createElement("div");
    list.style.cssText = "display:flex;flex-direction:column;gap:3px;";
    const add = (v) => {
      const row = document.createElement("div");
      row.style.cssText = "display:flex;gap:4px;align-items:flex-start;";
      const ed = buildFields(sc.items ?? {
        type: "string"
      }, v, onChange, labels);
      const rec = {
        row,
        ed
      };
      row.append(ed.el, small("\u2715", labels.remove, () => {
        rows.splice(rows.indexOf(rec), 1);
        row.remove();
        onChange();
      }));
      rows.push(rec);
      list.append(row);
    };
    const set = (arr) => {
      rows.length = 0;
      list.replaceChildren();
      (Array.isArray(arr) ? arr : []).forEach(add);
    };
    wrap.append(list, small(labels.add, "", () => {
      add(void 0);
      onChange();
    }));
    set(val ?? []);
    return {
      el: wrap,
      get: () => rows.map((r) => r.ed.get()),
      set
    };
  }
  if (type === "object" && sc.properties) {
    const parts = [];
    const box = document.createElement("div");
    box.style.cssText = "display:flex;flex-direction:column;gap:6px;";
    const init = val && typeof val === "object" ? val : {};
    for (const [k, p] of Object.entries(sc.properties)) {
      const row = document.createElement("label");
      row.style.cssText = "display:flex;flex-direction:column;gap:2px;";
      const lab = document.createElement("span");
      lab.textContent = p.title ?? k;
      lab.title = p.description ?? k;
      lab.style.cssText = "font-size:var(--omp-font-size-xs);color:var(--omp-text-dim);";
      const ed = isColorProp(p, init[k]) ? colorField(p, init[k], onChange) : buildFields(p, init[k], onChange, labels);
      row.append(lab, ed.el);
      box.append(row);
      parts.push([
        k,
        ed
      ]);
    }
    wrap.append(box);
    return {
      el: wrap,
      get: () => Object.fromEntries(parts.map(([k, ed]) => [
        k,
        ed.get()
      ])),
      set: (v) => parts.forEach(([k, ed]) => ed.set(v && typeof v === "object" ? v[k] : void 0))
    };
  }
  const t3 = document.createElement("input");
  t3.type = "text";
  t3.value = val === void 0 || val === null ? "" : String(val);
  t3.style.cssText = INPUT;
  t3.addEventListener("input", onChange);
  wrap.append(t3);
  return {
    el: wrap,
    get: () => t3.value,
    set: (v) => void (t3.value = v === void 0 || v === null ? "" : String(v))
  };
}
function isColorProp(p, initial) {
  if (p.gddType !== "color-rrggbb") return false;
  const v = initial ?? p.default;
  return v === void 0 || v === null || v === "" || typeof v === "string" && /^#[0-9a-fA-F]{6}$/.test(v);
}
function colorField(sc, initial, onChange) {
  const wrap = document.createElement("div");
  wrap.style.cssText = "display:flex;gap:6px;align-items:center;";
  const c = document.createElement("input");
  c.type = "color";
  const cur = (v) => typeof v === "string" && /^#[0-9a-fA-F]{6}$/.test(v) ? v : "#000000";
  c.value = cur(initial ?? sc.default);
  c.addEventListener("input", onChange);
  wrap.append(c);
  return {
    el: wrap,
    get: () => c.value,
    set: (v) => void (c.value = cur(v))
  };
}

// ui/modules/newscut/gfx-logic.ts
var gfxEnd = (g) => g.at + g.len;
function restoreGfx(gs, id, before) {
  return gs.flatMap((g) => g.id !== id ? [
    g
  ] : before ? [
    before
  ] : []);
}
function gfxRows(gs) {
  const ends = [];
  const out = /* @__PURE__ */ new Map();
  for (const g of [
    ...gs
  ].sort((a, b) => a.at - b.at)) {
    let r = ends.findIndex((e) => e <= g.at);
    if (r < 0) r = ends.length;
    ends[r] = gfxEnd(g);
    out.set(g.id, r);
  }
  return out;
}
function gfxAt(gs, frame) {
  return gs.filter((g) => frame >= g.at && frame < gfxEnd(g));
}
function scheduleFor(g, fps, outMs) {
  const ms = (f) => Math.round(f * 1e3 / fps);
  const total = ms(g.len);
  const out = [
    {
      timestamp: 0,
      action: {
        type: "playAction",
        params: {}
      }
    }
  ];
  for (const s of g.steps ?? []) if (s > 0 && s < g.len) out.push({
    timestamp: ms(s),
    action: {
      type: "playAction",
      params: {}
    }
  });
  const stop = g.out && g.out > 0 && g.out < g.len ? ms(g.out) : total - Math.max(0, outMs);
  out.push({
    timestamp: Math.max(ms(g.steps?.length ? g.steps[g.steps.length - 1] : 0), stop),
    action: {
      type: "stopAction",
      params: {}
    }
  });
  return out;
}
function fmtDur(frames, fps) {
  const f = Math.max(0, Math.round(frames));
  const whole = Math.max(1, Math.round(fps));
  const s = Math.floor(f / whole), rest2 = f % whole;
  const two = (n) => String(n).padStart(2, "0");
  const base = s >= 3600 ? `${Math.floor(s / 3600)}:${two(Math.floor(s / 60) % 60)}:${two(s % 60)}` : `${two(Math.floor(s / 60))}:${two(s % 60)}`;
  return rest2 ? `${base}+${rest2}` : base;
}
function addStep(g, frame) {
  const f = Math.round(frame);
  if (f <= 0 || f >= g.len) return {};
  const steps = [
    .../* @__PURE__ */ new Set([
      ...g.steps ?? [],
      f
    ])
  ].sort((a, b) => a - b);
  return {
    steps,
    out: g.out && g.out > steps[steps.length - 1] ? g.out : void 0
  };
}
var timeMs = (g, frame, fps) => Math.max(0, Math.round((frame - g.at) * 1e3 / fps));
function sceneOutMs(scene) {
  let m = 0;
  for (const e of scene?.elements ?? []) {
    const o = e.anim?.out;
    if (o) m = Math.max(m, (o.delay ?? 0) + (o.ms ?? 400));
  }
  return m;
}
function parseSteps(text, len) {
  const out = [];
  for (const part of text.split(/[,;\s]+/)) {
    const n = Math.round(Number(part));
    if (part !== "" && Number.isFinite(n) && n > 0 && n < len && (out.length === 0 || n > out[out.length - 1])) out.push(n);
  }
  return out;
}
function changeGfx(gs, id, patch) {
  return gs.map((g) => {
    if (g.id !== id) return g;
    const n = {
      ...g,
      ...patch
    };
    n.at = Math.max(0, Math.round(n.at));
    n.len = Math.max(1, Math.round(n.len));
    n.steps = (n.steps ?? []).filter((s) => s > 0 && s < n.len);
    if (!n.steps.length) delete n.steps;
    const last = n.steps?.length ? n.steps[n.steps.length - 1] : 0;
    if (n.out !== void 0) n.out = Math.round(n.out);
    if (!n.out || n.out <= last || n.out >= n.len) delete n.out;
    return n;
  });
}

// ui/modules/ograf-editor/runtime.js
function bindText(text, data) {
  return String(text ?? "").replace(/\{\{\s*([A-Za-z_][A-Za-z0-9_]*)\s*\}\}/g, (_, k) => {
    const v = data ? data[k] : void 0;
    return v === void 0 || v === null ? "" : String(v);
  });
}
function keyframesFor(type, dir, dist = 80) {
  const slide = (t3) => [
    {
      opacity: 0,
      transform: t3
    },
    {
      opacity: 1,
      transform: "none"
    }
  ];
  let pair;
  switch (type) {
    case "fade":
      pair = [
        {
          opacity: 0
        },
        {
          opacity: 1
        }
      ];
      break;
    case "fromLeft":
      pair = slide(`translateX(${-dist}px)`);
      break;
    case "fromRight":
      pair = slide(`translateX(${dist}px)`);
      break;
    case "fromTop":
      pair = slide(`translateY(${-dist}px)`);
      break;
    case "fromBottom":
      pair = slide(`translateY(${dist}px)`);
      break;
    case "scale":
      pair = slide("scale(0.8)");
      break;
    case "wipe":
      pair = [
        {
          clipPath: "inset(0 100% 0 0)"
        },
        {
          clipPath: "inset(0 0 0 0)"
        }
      ];
      break;
    default:
      return null;
  }
  return dir === "in" ? pair : [
    pair[1],
    pair[0]
  ];
}
function autofit(inner, e) {
  if (e.kind !== "text" || !e.autofit) return;
  let size = e.size || 40;
  const min = e.minSize || 12;
  const s = inner.style;
  const keep = s.alignItems;
  s.alignItems = "flex-start";
  s.fontSize = `${size}px`;
  for (let guard = 0; guard < 60 && size > min && (inner.scrollHeight > inner.clientHeight + 1 || inner.scrollWidth > inner.clientWidth + 1); guard++) {
    size = Math.max(min, size - Math.max(1, Math.round(size * 0.04)));
    s.fontSize = `${size}px`;
  }
  s.alignItems = keep;
}
var FONTS = /* @__PURE__ */ new Set();
function loadFonts(scene, resolveAsset) {
  if (typeof FontFace === "undefined" || !document.fonts || !resolveAsset) return Promise.resolve();
  const jobs = [];
  for (const f of scene.fonts || []) {
    const url = resolveAsset(f.file);
    if (!url) continue;
    const key = `${f.family}|${url}`;
    if (FONTS.has(key)) continue;
    FONTS.add(key);
    const face = new FontFace(f.family, `url("${url}")`);
    document.fonts.add(face);
    jobs.push(face.load().catch(() => {
    }));
  }
  return Promise.all(jobs).then(() => {
  });
}
function inStep(e, step) {
  const from = e.from ?? 0;
  const to = e.to ?? -1;
  return step >= from && (to < 0 || step <= to);
}
function effectKeyframes(type) {
  switch (type) {
    case "pulse":
      return [
        {
          transform: "scale(1)"
        },
        {
          transform: "scale(1.12)"
        },
        {
          transform: "scale(1)"
        }
      ];
    case "flash":
      return [
        {
          opacity: 1
        },
        {
          opacity: 0.15
        },
        {
          opacity: 1
        }
      ];
    case "shake":
      return [
        {
          transform: "translateX(0)"
        },
        {
          transform: "translateX(-14px)"
        },
        {
          transform: "translateX(14px)"
        },
        {
          transform: "translateX(-10px)"
        },
        {
          transform: "translateX(10px)"
        },
        {
          transform: "translateX(0)"
        }
      ];
    case "bounce":
      return [
        {
          transform: "translateY(0)"
        },
        {
          transform: "translateY(-28px)"
        },
        {
          transform: "translateY(0)"
        }
      ];
    default:
      return null;
  }
}
function planAt(scene, schedule, T, baseData = {}) {
  const count = Math.max(1, scene.stepCount || 1);
  const events = [
    ...schedule || []
  ].filter((x) => x && x.action && Number.isFinite(x.timestamp)).sort((a, b) => a.timestamp - b.timestamp);
  const els = scene.elements || [];
  const last = /* @__PURE__ */ new Map();
  const shown = new Map(els.map((e) => [
    e.id,
    false
  ]));
  let step = -1;
  let data = {
    ...baseData
  };
  const effects = [];
  for (const ev of events) {
    if (ev.timestamp > T) break;
    const { type, params } = ev.action;
    const p = params || {};
    if (type === "playAction") {
      if (typeof p.goto === "number") step = Math.max(0, Math.min(count - 1, p.goto));
      else step = step < 0 ? 0 : Math.max(0, Math.min(count - 1, step + (typeof p.delta === "number" ? p.delta : 1)));
    } else if (type === "stopAction") step = -1;
    else if (type === "updateAction") data = {
      ...data,
      ...p.data || {}
    };
    else if (type === "customAction") {
      const act = (scene.actions || []).find((x) => x.id === p.id);
      for (const fx of act && act.effects || []) effects.push({
        target: fx.target,
        type: fx.type,
        ms: Math.max(50, fx.ms || 600),
        delay: fx.delay || 0,
        t0: ev.timestamp
      });
    }
    for (const e of els) {
      const vis = step >= 0 && inStep(e, step);
      if (vis !== shown.get(e.id)) {
        shown.set(e.id, vis);
        last.set(e.id, {
          dir: vis ? "in" : "out",
          t0: ev.timestamp
        });
      }
    }
  }
  return {
    data,
    step,
    elements: els.map((e) => ({
      id: e.id,
      dir: last.has(e.id) ? last.get(e.id).dir : null,
      t0: last.has(e.id) ? last.get(e.id).t0 : 0
    })),
    effects: effects.filter((f) => T - f.t0 < f.delay + f.ms)
  };
}
function applyBox(el2, e) {
  const s = el2.style;
  s.position = "absolute";
  s.left = `${e.x}px`;
  s.top = `${e.y}px`;
  s.width = `${e.w}px`;
  s.height = `${e.h}px`;
  s.transform = e.rotation ? `rotate(${e.rotation}deg)` : "none";
  s.boxSizing = "border-box";
}
function paint(inner, e, data) {
  const s = inner.style;
  const color = (c) => bindText(c, data);
  if (e.kind === "rect") {
    s.background = color(e.fill || "transparent");
    s.borderRadius = `${e.radius || 0}px`;
    s.border = e.strokeW ? `${e.strokeW}px solid ${color(e.stroke || "#fff")}` : "none";
  } else if (e.kind === "text") {
    inner.textContent = bindText(e.text, data);
    s.font = `${e.weight || 400} ${e.size || 40}px/${e.lineHeight || 1.2} ${e.font || "system-ui, sans-serif"}`;
    s.color = color(e.color || "#fff");
    s.textAlign = e.align || "left";
    s.whiteSpace = "pre-wrap";
    s.overflow = "hidden";
    s.display = "flex";
    s.alignItems = {
      top: "flex-start",
      middle: "center",
      bottom: "flex-end"
    }[e.valign || "top"];
    s.justifyContent = {
      left: "flex-start",
      center: "center",
      right: "flex-end"
    }[e.align || "left"];
    s.background = e.bg ? color(e.bg) : "transparent";
    s.padding = `${e.padding || 0}px`;
    s.borderRadius = `${e.radius || 0}px`;
  } else if (e.kind === "image") {
    s.objectFit = e.fit || "contain";
    s.borderRadius = `${e.radius || 0}px`;
  }
}
function renderScene(root, scene, data, opts = {}) {
  const stage = document.createElement("div");
  stage.style.cssText = `position:absolute;left:0;top:0;width:${scene.width}px;height:${scene.height}px;transform-origin:0 0;overflow:hidden`;
  const scaleOf = opts.scale || (() => (window.innerWidth || scene.width) / scene.width);
  const fit = () => {
    stage.style.transform = `scale(${scaleOf()})`;
  };
  fit();
  const onResize = () => fit();
  window.addEventListener("resize", onResize);
  const items = [];
  for (const e of scene.elements || []) {
    const wrap = document.createElement("div");
    applyBox(wrap, e);
    wrap.style.opacity = String(e.opacity ?? 1);
    if (opts.editor && opts.step !== void 0 && !inStep(e, opts.step)) wrap.style.opacity = String((e.opacity ?? 1) * 0.2);
    wrap.dataset.elementId = e.id;
    let inner;
    if (e.kind === "image") {
      inner = document.createElement("img");
      inner.alt = "";
      if (e.file && opts.resolveAsset) inner.src = opts.resolveAsset(e.file);
    } else {
      inner = document.createElement("div");
    }
    inner.style.cssText += ";width:100%;height:100%;box-sizing:border-box";
    if (e.kind === "zone") {
      wrap.setAttribute("data-ograf-zone", e.zone || "zone");
      if (opts.editor) inner.style.outline = "2px dashed #00c8ff";
    }
    paint(inner, e, data);
    wrap.append(inner);
    stage.append(wrap);
    items.push({
      e,
      wrap,
      inner,
      anims: [],
      shown: false
    });
  }
  root.append(stage);
  const fitAll = () => {
    for (const it of items) autofit(it.inner, it.e);
  };
  fitAll();
  const ready = loadFonts(scene, opts.resolveAsset).then(fitAll);
  const clear = (it) => {
    for (const a of it.anims) a.cancel();
    it.anims = [];
  };
  const run = (it, dir) => {
    const spec = it.e.anim && it.e.anim[dir];
    const kf = spec ? keyframesFor(spec.type, dir) : null;
    clear(it);
    if (it.e.kind === "zone") it.wrap.style.visibility = dir === "in" ? "visible" : "hidden";
    if (!kf) {
      it.inner.style.visibility = dir === "in" ? "visible" : "hidden";
      return Promise.resolve();
    }
    it.inner.style.visibility = "visible";
    const a = it.inner.animate(kf, {
      duration: spec.ms ?? 400,
      delay: spec.delay ?? 0,
      easing: spec.ease || "ease-out",
      fill: "both"
    });
    it.anims.push(a);
    return a.finished.catch(() => {
    });
  };
  if (!opts.editor) {
    for (const it of items) {
      it.inner.style.visibility = "hidden";
      if (it.e.kind === "zone") it.wrap.style.visibility = "hidden";
    }
  }
  const goto = (step) => Promise.all(items.map((it) => {
    const vis = inStep(it.e, step);
    if (vis && !it.shown) {
      it.shown = true;
      return run(it, "in");
    }
    if (!vis && it.shown) {
      it.shown = false;
      return run(it, "out");
    }
    return Promise.resolve();
  }));
  const action = (id) => {
    const a = (scene.actions || []).find((x) => x.id === id);
    if (!a) return Promise.resolve();
    const jobs = [];
    for (const fx of a.effects || []) {
      const it = items.find((i) => i.e.id === fx.target);
      const kf = effectKeyframes(fx.type);
      if (!it || !kf) continue;
      const anim = it.inner.animate(kf, {
        duration: Math.max(50, fx.ms || 600),
        delay: fx.delay || 0,
        easing: "ease-in-out"
      });
      jobs.push(anim.finished.catch(() => {
      }));
    }
    return Promise.all(jobs);
  };
  const scrub = (dir, t3) => {
    for (const it of items) {
      clear(it);
      const spec = it.e.anim && it.e.anim[dir];
      const kf = spec ? keyframesFor(spec.type, dir) : null;
      it.inner.style.visibility = "visible";
      if (!kf) continue;
      const a = it.inner.animate(kf, {
        duration: spec.ms ?? 400,
        delay: spec.delay ?? 0,
        easing: spec.ease || "ease-out",
        fill: "both"
      });
      a.pause();
      a.currentTime = t3;
      it.anims.push(a);
    }
  };
  const seekTo = async (schedule, T, baseData) => {
    const plan = planAt(scene, schedule, T, baseData);
    for (const it of items) {
      clear(it);
      paint(it.inner, it.e, plan.data);
      it.shown = false;
      const st = plan.elements.find((x) => x.id === it.e.id);
      const vis = st && st.dir === "in" ? "visible" : "hidden";
      if (it.e.kind === "zone") it.wrap.style.visibility = vis;
      it.inner.style.visibility = vis;
      if (!st || !st.dir) continue;
      const spec = it.e.anim && it.e.anim[st.dir];
      const kf = spec ? keyframesFor(spec.type, st.dir) : null;
      if (!kf) continue;
      it.inner.style.visibility = "visible";
      const a = it.inner.animate(kf, {
        duration: spec.ms ?? 400,
        delay: spec.delay ?? 0,
        easing: spec.ease || "ease-out",
        fill: "both"
      });
      a.pause();
      a.currentTime = Math.max(0, T - st.t0);
      it.anims.push(a);
      if (st.dir === "out" && T - st.t0 >= (spec.delay ?? 0) + (spec.ms ?? 400)) it.inner.style.visibility = "hidden";
    }
    fitAll();
    for (const fx of plan.effects) {
      const it = items.find((i) => i.e.id === fx.target);
      const kf = effectKeyframes(fx.type);
      if (!it || !kf) continue;
      const a = it.inner.animate(kf, {
        duration: fx.ms,
        delay: fx.delay,
        easing: "ease-in-out"
      });
      a.pause();
      a.currentTime = T - fx.t0;
      it.anims.push(a);
    }
    await new Promise((r) => {
      const t3 = setTimeout(r, 80);
      if (typeof requestAnimationFrame === "function") requestAnimationFrame(() => requestAnimationFrame(() => {
        clearTimeout(t3);
        r();
      }));
    });
    return plan;
  };
  const unscrub = () => {
    for (const it of items) {
      clear(it);
      it.inner.style.visibility = "visible";
    }
  };
  return {
    stage,
    ready,
    action,
    scrub,
    unscrub,
    seekTo,
    goto,
    play: (step = 0) => goto(step),
    stop: () => Promise.all(items.filter((it) => it.shown).map((it) => {
      it.shown = false;
      return run(it, "out");
    })),
    update(next) {
      for (const it of items) {
        paint(it.inner, it.e, next);
        autofit(it.inner, it.e);
      }
    },
    destroy() {
      window.removeEventListener("resize", onResize);
      for (const it of items) clear(it);
      stage.remove();
    }
  };
}
var codeTags = /* @__PURE__ */ new Map();
var nextFrame = () => new Promise((res) => {
  const t3 = setTimeout(res, 80);
  requestAnimationFrame(() => requestAnimationFrame(() => {
    clearTimeout(t3);
    res();
  }));
});
function renderCode(host2, data, opts) {
  const W = opts.width || 1920, H = opts.height || 1080;
  const stage = document.createElement("div");
  stage.style.cssText = `position:absolute;left:0;top:0;width:${W}px;height:${H}px;transform-origin:0 0;overflow:hidden;`;
  host2.append(stage);
  const fit = () => {
    stage.style.transform = `scale(${opts.scale ? opts.scale() : 1})`;
  };
  fit();
  let el2 = null, applied = 0, lastT = -1, baseSig = "";
  const anims = /* @__PURE__ */ new Map();
  const nonRT = !!opts.nonRealTime;
  async function tagFor() {
    let tag = codeTags.get(opts.moduleUrl);
    if (tag) return tag;
    const mod = await import(opts.moduleUrl);
    tag = `omp-gfx-code-${codeTags.size + 1}`;
    customElements.define(tag, class extends mod.default {
    });
    codeTags.set(opts.moduleUrl, tag);
    return tag;
  }
  const allAnimations = () => {
    const out = [
      ...document.getAnimations()
    ];
    const walk = (root) => {
      for (const n of root.querySelectorAll("*")) {
        if (n.shadowRoot) {
          if (n.shadowRoot.getAnimations) out.push(...n.shadowRoot.getAnimations());
          walk(n.shadowRoot);
        }
      }
    };
    walk(stage);
    return out;
  };
  const track = (t0) => {
    for (const a of allAnimations()) {
      if (!anims.has(a)) {
        anims.set(a, t0);
        a.pause();
      }
    }
  };
  async function fresh(d) {
    if (el2) {
      try {
        await el2.dispose?.();
      } catch {
      }
      el2.remove();
    }
    anims.clear();
    el2 = document.createElement(await tagFor());
    stage.append(el2);
    const r = await el2.load({
      renderType: nonRT ? "non-realtime" : "realtime",
      data: d || {},
      renderCharacteristics: {
        resolution: {
          width: W,
          height: H
        },
        frameRate: 25,
        accessibleRender: false
      }
    });
    if (r && r.statusCode >= 400) throw new Error(r.statusMessage || `load: ${r.statusCode}`);
    applied = 0;
    lastT = -1;
    await nextFrame();
    track(0);
  }
  const ready = fresh(data);
  return {
    ready,
    async seekTo(schedule, T, d) {
      await ready;
      fit();
      const sig = JSON.stringify([
        d,
        schedule
      ]);
      if (nonRT) {
        if (sig !== baseSig) {
          baseSig = sig;
          await el2.setActionsSchedule?.({
            schedule
          });
        }
        await el2.goToTime?.({
          timestamp: T
        });
        await nextFrame();
        return;
      }
      if (baseSig === "") baseSig = sig;
      else if (T < lastT || sig !== baseSig) {
        baseSig = sig;
        await fresh(d);
      }
      lastT = T;
      while (applied < schedule.length && schedule[applied].timestamp <= T) {
        const a = schedule[applied++];
        const fn = el2[a.action.type];
        if (typeof fn === "function") {
          const p = fn.call(el2, a.action.params || {});
          if (p && p.catch) p.catch(() => {
          });
        }
        await Promise.resolve();
        track(a.timestamp);
        await nextFrame();
        track(a.timestamp);
      }
      for (const [a, t0] of anims) {
        try {
          a.currentTime = Math.max(0, T - t0);
        } catch {
        }
      }
      await nextFrame();
    },
    destroy() {
      try {
        el2?.dispose?.();
      } catch {
      }
      stage.remove();
    }
  };
}

// ui/modules/newscut/ext.ts
var API = "/api/v1/ext/newscut";
var TTL_S = 3600;
var prefixes = {};
async function sign(path) {
  const cur = prefixes[path];
  if (cur && Date.now() < cur.until - 5 * 6e4) return;
  const res = await apiFetch(`${API}/_media-url`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json"
    },
    body: JSON.stringify({
      path,
      prefix: true,
      ttlSeconds: TTL_S
    })
  });
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  const d = await res.json();
  prefixes[path] = {
    url: d.url,
    until: Date.now() + TTL_S * 1e3
  };
}
async function ensureSigned() {
  await Promise.all([
    sign("/media/"),
    sign("/graphics/templates/")
  ]);
}
var rest = (p) => p.replace(/^\/+/, "");
var mediaUrl = (path) => prefixes["/media/"] ? prefixes["/media/"].url + rest(path) : "";
var templateUrl = (path) => prefixes["/graphics/templates/"] ? prefixes["/graphics/templates/"].url + rest(path) : "";

// ui/modules/newscut/gfx-source.ts
var rendererAvailable = false;
var scenes = /* @__PURE__ */ new Map();
async function listTemplates() {
  try {
    const r = await apiFetch(`${API}/graphics/templates`);
    if (!r.ok) return [];
    return parseList(await r.json());
  } catch {
    return [];
  }
}
function parseList(body) {
  const b = body;
  rendererAvailable = !!b?.renderer;
  const v = b?.templates;
  return (Array.isArray(v) ? v : []).filter((x) => x && typeof x.id === "string").map((x) => ({
    id: x.id,
    label: x.label ?? x.id,
    stepCount: x.stepCount ?? 1,
    schema: x.schema ?? null,
    hasScene: !!x.hasScene,
    main: x.main,
    nonRealTime: !!x.nonRealTime,
    version: x.version,
    provider: x.provider === "renderer" ? "renderer" : "builtin",
    providerAuto: x.providerAuto,
    providerSet: x.providerSet,
    needsRenderer: !!x.needsRenderer
  }));
}
async function setProvider(id, provider) {
  try {
    const r = await apiFetch(`${API}/graphics/templates/${encodeURIComponent(id)}/provider`, {
      method: "PUT",
      headers: {
        "Content-Type": "application/json"
      },
      body: JSON.stringify({
        provider
      })
    });
    if (!r.ok) return {
      list: null,
      error: (await r.json().catch(() => ({}))).error ?? `HTTP ${r.status}`
    };
    infos.clear();
    return {
      list: parseList(await r.json())
    };
  } catch (e) {
    return {
      list: null,
      error: String(e)
    };
  }
}
async function fetchPreview(projectId, g, frame, signal) {
  const r = await apiFetch(`${API}/projects/${encodeURIComponent(projectId)}/graphics/preview`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json"
    },
    body: JSON.stringify({
      graphic: g,
      frame
    }),
    signal
  });
  if (!r.ok) throw new Error((await r.json().catch(() => ({}))).error ?? `HTTP ${r.status}`);
  return await r.blob();
}
function loadScene(id) {
  let p = scenes.get(id);
  if (!p) {
    p = (async () => {
      try {
        const r = await apiFetch(`${API}/graphics/templates/${encodeURIComponent(id)}/scene`);
        return r.ok ? await r.json() : null;
      } catch {
        return null;
      }
    })();
    scenes.set(id, p);
  }
  return p;
}
var infos = /* @__PURE__ */ new Map();
function templateInfo(id) {
  let p = infos.get(id);
  if (!p) {
    p = listTemplates().then((l) => l.find((x) => x.id === id) ?? null);
    infos.set(id, p);
  }
  return p;
}
var templateFileUrl = (id, path, version) => templateUrl(`${encodeURIComponent(id)}/files/${path.split("/").map(encodeURIComponent).join("/")}`) + (version ? `?v=${encodeURIComponent(version)}` : "");

// ui/modules/newscut/gfx-preview.ts
var GfxOverlay = class {
  el = document.createElement("div");
  #live = /* @__PURE__ */ new Map();
  #busy = false;
  #next = null;
  /** Zusatz der Markierung für Grafiken des Renderdienstes (übersetzt von der Ansicht gesetzt). */
  rendererNote = "Renderer";
  constructor() {
    this.el.style.cssText = "position:absolute;inset:0;pointer-events:none;overflow:hidden;";
    this.el.setAttribute("data-role", "nc-gfx-overlay");
  }
  clear() {
    for (const l of this.#live.values()) {
      l.handle?.destroy();
      l.host.remove();
    }
    this.#live.clear();
  }
  /** Stellt die Grafiken auf Bild `frame`. Überholte Aufrufe werden zusammengefasst (nur der letzte zählt). */
  show(gs, frame, fps) {
    this.#next = {
      gs,
      frame,
      fps
    };
    if (!this.#busy) void this.#run();
  }
  async #run() {
    this.#busy = true;
    try {
      while (this.#next) {
        const { gs, frame, fps } = this.#next;
        this.#next = null;
        await this.#apply(gs, frame, fps);
      }
    } finally {
      this.#busy = false;
    }
  }
  async #apply(gs, frame, fps) {
    const active = gfxAt(gs, frame).filter((g) => g.ref);
    const ids = new Set(active.map((g) => g.id));
    for (const [id, l] of this.#live) {
      if (!ids.has(id)) {
        l.handle?.destroy();
        l.host.remove();
        this.#live.delete(id);
      }
    }
    for (const g of active) {
      let l = this.#live.get(g.id);
      const sig = JSON.stringify([
        g.ref,
        g.data,
        g.steps,
        g.len,
        g.out
      ]);
      if (l && l.sig !== sig) {
        l.handle?.destroy();
        l.host.remove();
        this.#live.delete(g.id);
        l = void 0;
      }
      if (!l) {
        const host2 = document.createElement("div");
        host2.style.cssText = "position:absolute;inset:0;";
        this.el.append(host2);
        let info = await templateInfo(g.ref);
        const external = info?.provider === "renderer";
        const scene = external ? null : await loadScene(g.ref);
        let handle = null;
        let outMs = 0;
        if (external) {
          info = null;
        } else if (scene) {
          const width = () => this.el.clientWidth || scene.width;
          handle = renderScene(host2, scene, g.data ?? {}, {
            scale: () => width() / scene.width
          });
          await handle.ready;
          outMs = sceneOutMs(scene);
        } else if (info?.main) {
          outMs = 1e3;
          const width = () => this.el.clientWidth || 1920;
          handle = renderCode(host2, g.data ?? {}, {
            moduleUrl: new URL(templateFileUrl(g.ref, info.main, info.version), location.href).href,
            nonRealTime: !!info.nonRealTime,
            scale: () => width() / 1920
          });
          try {
            await handle.ready;
          } catch {
            handle.destroy();
            handle = null;
          }
        }
        if (!handle) {
          const mark = document.createElement("div");
          mark.textContent = `\u25A3 ${g.label ?? g.ref}${external ? ` \xB7 ${this.rendererNote}` : ""}`;
          mark.style.cssText = "position:absolute;left:6%;bottom:8%;padding:2px 8px;background:rgba(0,0,0,.6);color:#fff;font-size:12px;";
          host2.append(mark);
        }
        l = {
          g,
          host: host2,
          handle,
          outMs,
          sig
        };
        this.#live.set(g.id, l);
      }
      if (l.handle) await l.handle.seekTo(scheduleFor(g, fps, l.outMs), timeMs(g, frame, fps), g.data ?? {});
    }
  }
};

// ui/modules/ograf-editor/runtime.js with { type: 'text' }
var runtime_default = '// Laufzeit der Designer-Vorlagen des OGraf-Editors (Kapitel 90.5). Diese EINE Datei wird\n//  (a) vom Editor f\xFCr die Leinwand-Vorschau benutzt und\n//  (b) als Text in jede mit der Leinwand gebaute Vorlage kopiert (`<id>.js` = diese Datei + `export default createSceneElement(...)`),\n// damit Vorschau und Sendung denselben Code ausf\xFChren. Reines JavaScript ohne Abh\xE4ngigkeiten, ES-Modul.\n// Das Szenenmodell steht in `scene.json` des Pakets (Format `omp-ograf-scene/1`, s. scene.ts).\n\n/** Ersetzt `{{schluessel}}` durch Werte aus `data` (fehlend = leer). */\nexport function bindText(text, data) {\n  return String(text ?? "").replace(/\\{\\{\\s*([A-Za-z_][A-Za-z0-9_]*)\\s*\\}\\}/g, (_, k) => {\n    const v = data ? data[k] : undefined;\n    return v === undefined || v === null ? "" : String(v);\n  });\n}\n\n/** Alle Animationsarten: Anzeigename-Schl\xFCssel \u2192 Start-Keyframes (Zustand \u201Eweg\u201C) und Ziel \u201Eda\u201C. */\nexport const ANIM_TYPES = ["none", "fade", "fromLeft", "fromRight", "fromTop", "fromBottom", "scale", "wipe"];\n\n/** Keyframes f\xFCr Einblenden (`dir` = "in") bzw. Ausblenden ("out", r\xFCckw\xE4rts). `dist` = Weg in Bildpunkten. */\nexport function keyframesFor(type, dir, dist = 80) {\n  const slide = (t) => [{ opacity: 0, transform: t }, { opacity: 1, transform: "none" }];\n  let pair;\n  switch (type) {\n    case "fade": pair = [{ opacity: 0 }, { opacity: 1 }]; break;\n    case "fromLeft": pair = slide(`translateX(${-dist}px)`); break;\n    case "fromRight": pair = slide(`translateX(${dist}px)`); break;\n    case "fromTop": pair = slide(`translateY(${-dist}px)`); break;\n    case "fromBottom": pair = slide(`translateY(${dist}px)`); break;\n    case "scale": pair = slide("scale(0.8)"); break;\n    case "wipe": pair = [{ clipPath: "inset(0 100% 0 0)" }, { clipPath: "inset(0 0 0 0)" }]; break;\n    default: return null;\n  }\n  return dir === "in" ? pair : [pair[1], pair[0]];\n}\n\n/** Schrift verkleinern, bis der Text ins Feld passt (nur bei `e.autofit`, nicht unter `e.minSize`). Braucht ein eingeh\xE4ngtes Element. */\nexport function autofit(inner, e) {\n  if (e.kind !== "text" || !e.autofit) return;\n  let size = e.size || 40;\n  const min = e.minSize || 12;\n  const s = inner.style;\n  const keep = s.alignItems;\n  s.alignItems = "flex-start"; // sonst z\xE4hlt der \xDCberstand nach oben nicht in scrollHeight\n  s.fontSize = `${size}px`;\n  for (let guard = 0; guard < 60 && size > min && (inner.scrollHeight > inner.clientHeight + 1 || inner.scrollWidth > inner.clientWidth + 1); guard++) {\n    size = Math.max(min, size - Math.max(1, Math.round(size * 0.04)));\n    s.fontSize = `${size}px`;\n  }\n  s.alignItems = keep;\n}\n\nconst FONTS = new Set();\n/** Schriftdateien der Szene als Schriftfamilien anmelden; Ergebnis: Versprechen, das nach dem Laden aller erf\xFCllt ist. */\nfunction loadFonts(scene, resolveAsset) {\n  if (typeof FontFace === "undefined" || !document.fonts || !resolveAsset) return Promise.resolve();\n  const jobs = [];\n  for (const f of scene.fonts || []) {\n    const url = resolveAsset(f.file);\n    if (!url) continue;\n    const key = `${f.family}|${url}`;\n    if (FONTS.has(key)) continue;\n    FONTS.add(key);\n    const face = new FontFace(f.family, `url("${url}")`);\n    document.fonts.add(face);\n    jobs.push(face.load().catch(() => {}));\n  }\n  return Promise.all(jobs).then(() => {});\n}\n\n/** Ist das Element im Schritt `step` sichtbar? (`from` Standard 0, `to` \u22121 = bis zum letzten Schritt.) */\nexport function inStep(e, step) {\n  const from = e.from ?? 0;\n  const to = e.to ?? -1;\n  return step >= from && (to < 0 || step <= to);\n}\n\n/** Hervorhebe-Effekte f\xFCr Aktionen (kehren zum Ausgangszustand zur\xFCck). */\nexport const EFFECT_TYPES = ["pulse", "flash", "shake", "bounce"];\nexport function effectKeyframes(type) {\n  switch (type) {\n    case "pulse": return [{ transform: "scale(1)" }, { transform: "scale(1.12)" }, { transform: "scale(1)" }];\n    case "flash": return [{ opacity: 1 }, { opacity: 0.15 }, { opacity: 1 }];\n    case "shake": return [{ transform: "translateX(0)" }, { transform: "translateX(-14px)" }, { transform: "translateX(14px)" }, { transform: "translateX(-10px)" }, { transform: "translateX(10px)" }, { transform: "translateX(0)" }];\n    case "bounce": return [{ transform: "translateY(0)" }, { transform: "translateY(-28px)" }, { transform: "translateY(0)" }];\n    default: return null;\n  }\n}\n\n/**\n * Nicht-Echtzeit (OGraf `setActionsSchedule` + `goToTime`): was zum Zeitpunkt `T` ms zu sehen ist, rein rechnerisch.\n * `schedule` = [{timestamp, action:{type, params}}] (play-/stop-/update-/customAction). Ohne Aktionen bleibt alles unsichtbar.\n * Ergebnis: `data` (Daten nach allen Aktualisierungen bis T), `step` (\u22121 = weg), je Element `{id, dir, t0}` (letzter \xDCbergang\n * bis T: Einblenden \u201Ein\u201C / Ausblenden \u201Eout\u201C ab t0 ms; null = noch nie gezeigt) und die laufenden Effekte `{target, type, ms, delay, t0}`.\n */\nexport function planAt(scene, schedule, T, baseData = {}) {\n  const count = Math.max(1, scene.stepCount || 1);\n  const events = [...(schedule || [])].filter((x) => x && x.action && Number.isFinite(x.timestamp)).sort((a, b) => a.timestamp - b.timestamp);\n  const els = scene.elements || [];\n  const last = new Map(); // id \u2192 {dir, t0}\n  const shown = new Map(els.map((e) => [e.id, false]));\n  let step = -1;\n  let data = { ...baseData };\n  const effects = [];\n  for (const ev of events) {\n    if (ev.timestamp > T) break;\n    const { type, params } = ev.action;\n    const p = params || {};\n    if (type === "playAction") {\n      if (typeof p.goto === "number") step = Math.max(0, Math.min(count - 1, p.goto));\n      else step = step < 0 ? 0 : Math.max(0, Math.min(count - 1, step + (typeof p.delta === "number" ? p.delta : 1)));\n    } else if (type === "stopAction") step = -1;\n    else if (type === "updateAction") data = { ...data, ...(p.data || {}) };\n    else if (type === "customAction") {\n      const act = (scene.actions || []).find((x) => x.id === p.id);\n      for (const fx of (act && act.effects) || []) effects.push({ target: fx.target, type: fx.type, ms: Math.max(50, fx.ms || 600), delay: fx.delay || 0, t0: ev.timestamp });\n    }\n    for (const e of els) {\n      const vis = step >= 0 && inStep(e, step);\n      if (vis !== shown.get(e.id)) { shown.set(e.id, vis); last.set(e.id, { dir: vis ? "in" : "out", t0: ev.timestamp }); }\n    }\n  }\n  return {\n    data,\n    step,\n    elements: els.map((e) => ({ id: e.id, dir: last.has(e.id) ? last.get(e.id).dir : null, t0: last.has(e.id) ? last.get(e.id).t0 : 0 })),\n    effects: effects.filter((f) => T - f.t0 < f.delay + f.ms),\n  };\n}\n\nfunction applyBox(el, e) {\n  const s = el.style;\n  s.position = "absolute";\n  s.left = `${e.x}px`;\n  s.top = `${e.y}px`;\n  s.width = `${e.w}px`;\n  s.height = `${e.h}px`;\n  s.transform = e.rotation ? `rotate(${e.rotation}deg)` : "none";\n  s.boxSizing = "border-box";\n}\n\nfunction paint(inner, e, data) {\n  const s = inner.style;\n  const color = (c) => bindText(c, data);\n  if (e.kind === "rect") {\n    s.background = color(e.fill || "transparent");\n    s.borderRadius = `${e.radius || 0}px`;\n    s.border = e.strokeW ? `${e.strokeW}px solid ${color(e.stroke || "#fff")}` : "none";\n  } else if (e.kind === "text") {\n    inner.textContent = bindText(e.text, data);\n    s.font = `${e.weight || 400} ${e.size || 40}px/${e.lineHeight || 1.2} ${e.font || "system-ui, sans-serif"}`;\n    s.color = color(e.color || "#fff");\n    s.textAlign = e.align || "left";\n    s.whiteSpace = "pre-wrap";\n    s.overflow = "hidden";\n    s.display = "flex";\n    s.alignItems = { top: "flex-start", middle: "center", bottom: "flex-end" }[e.valign || "top"];\n    s.justifyContent = { left: "flex-start", center: "center", right: "flex-end" }[e.align || "left"];\n    s.background = e.bg ? color(e.bg) : "transparent";\n    s.padding = `${e.padding || 0}px`;\n    s.borderRadius = `${e.radius || 0}px`;\n  } else if (e.kind === "image") {\n    s.objectFit = e.fit || "contain";\n    s.borderRadius = `${e.radius || 0}px`;\n  }\n}\n\n/**\n * Baut die Szene in `root` (ShadowRoot oder Element) und liefert den Griff `{play, stop, update, destroy, stage}`.\n * `opts.resolveAsset(datei) \u2192 URL`, `opts.scale() \u2192 Faktor` (Standard: Breite des Fensters / Szenenbreite),\n * `opts.editor = true` zeigt Zonen als gestrichelte Rahmen und spielt keine Animation (alles sichtbar).\n */\nexport function renderScene(root, scene, data, opts = {}) {\n  const stage = document.createElement("div");\n  stage.style.cssText = `position:absolute;left:0;top:0;width:${scene.width}px;height:${scene.height}px;transform-origin:0 0;overflow:hidden`;\n  const scaleOf = opts.scale || (() => (window.innerWidth || scene.width) / scene.width);\n  const fit = () => { stage.style.transform = `scale(${scaleOf()})`; };\n  fit();\n  const onResize = () => fit();\n  window.addEventListener("resize", onResize);\n  const items = [];\n  for (const e of scene.elements || []) {\n    const wrap = document.createElement("div");\n    applyBox(wrap, e);\n    wrap.style.opacity = String(e.opacity ?? 1);\n    if (opts.editor && opts.step !== undefined && !inStep(e, opts.step)) wrap.style.opacity = String((e.opacity ?? 1) * 0.2);\n    wrap.dataset.elementId = e.id;\n    let inner;\n    if (e.kind === "image") {\n      inner = document.createElement("img");\n      inner.alt = "";\n      if (e.file && opts.resolveAsset) inner.src = opts.resolveAsset(e.file);\n    } else {\n      inner = document.createElement("div");\n    }\n    inner.style.cssText += ";width:100%;height:100%;box-sizing:border-box";\n    if (e.kind === "zone") {\n      wrap.setAttribute("data-ograf-zone", e.zone || "zone");\n      if (opts.editor) inner.style.outline = "2px dashed #00c8ff";\n    }\n    paint(inner, e, data);\n    wrap.append(inner);\n    stage.append(wrap);\n    items.push({ e, wrap, inner, anims: [], shown: false });\n  }\n  root.append(stage);\n  const fitAll = () => { for (const it of items) autofit(it.inner, it.e); };\n  fitAll();\n  const ready = loadFonts(scene, opts.resolveAsset).then(fitAll);\n  const clear = (it) => { for (const a of it.anims) a.cancel(); it.anims = []; };\n  const run = (it, dir) => {\n    const spec = it.e.anim && it.e.anim[dir];\n    const kf = spec ? keyframesFor(spec.type, dir) : null;\n    clear(it);\n    // Zonen melden ihr Rechteck \xFCber das umgebende Element; au\xDFerhalb ihrer Schritte gelten sie als unsichtbar\n    if (it.e.kind === "zone") it.wrap.style.visibility = dir === "in" ? "visible" : "hidden";\n    if (!kf) { it.inner.style.visibility = dir === "in" ? "visible" : "hidden"; return Promise.resolve(); }\n    it.inner.style.visibility = "visible";\n    const a = it.inner.animate(kf, { duration: spec.ms ?? 400, delay: spec.delay ?? 0, easing: spec.ease || "ease-out", fill: "both" });\n    it.anims.push(a);\n    return a.finished.catch(() => {});\n  };\n  if (!opts.editor) {\n    for (const it of items) {\n      it.inner.style.visibility = "hidden";\n      if (it.e.kind === "zone") it.wrap.style.visibility = "hidden";\n    }\n  }\n  const goto = (step) => Promise.all(items.map((it) => {\n    const vis = inStep(it.e, step);\n    if (vis && !it.shown) { it.shown = true; return run(it, "in"); }\n    if (!vis && it.shown) { it.shown = false; return run(it, "out"); }\n    return Promise.resolve();\n  }));\n  /** Aktion der Szene abspielen (Effekte auf Elementen); unbekannte Aktion/Elemente werden \xFCbersprungen. */\n  const action = (id) => {\n    const a = (scene.actions || []).find((x) => x.id === id);\n    if (!a) return Promise.resolve();\n    const jobs = [];\n    for (const fx of a.effects || []) {\n      const it = items.find((i) => i.e.id === fx.target);\n      const kf = effectKeyframes(fx.type);\n      if (!it || !kf) continue;\n      const anim = it.inner.animate(kf, { duration: Math.max(50, fx.ms || 600), delay: fx.delay || 0, easing: "ease-in-out" });\n      jobs.push(anim.finished.catch(() => {}));\n    }\n    return Promise.all(jobs);\n  };\n  /** Zeitleisten-Wiedergabekopf (nur Editor): alle Animationen einer Richtung angehalten bei `t` ms zeigen. */\n  const scrub = (dir, t) => {\n    for (const it of items) {\n      clear(it);\n      const spec = it.e.anim && it.e.anim[dir];\n      const kf = spec ? keyframesFor(spec.type, dir) : null;\n      it.inner.style.visibility = "visible";\n      if (!kf) continue;\n      const a = it.inner.animate(kf, { duration: spec.ms ?? 400, delay: spec.delay ?? 0, easing: spec.ease || "ease-out", fill: "both" });\n      a.pause();\n      a.currentTime = t;\n      it.anims.push(a);\n    }\n  };\n  /** Nicht-Echtzeit: Zustand zum Zeitpunkt `T` ms nach `schedule` anhalten und zeigen (Antwort, sobald das Bild steht). */\n  const seekTo = async (schedule, T, baseData) => {\n    const plan = planAt(scene, schedule, T, baseData);\n    for (const it of items) {\n      clear(it);\n      paint(it.inner, it.e, plan.data);\n      it.shown = false;\n      const st = plan.elements.find((x) => x.id === it.e.id);\n      const vis = st && st.dir === "in" ? "visible" : "hidden";\n      if (it.e.kind === "zone") it.wrap.style.visibility = vis;\n      it.inner.style.visibility = vis;\n      if (!st || !st.dir) continue;\n      const spec = it.e.anim && it.e.anim[st.dir];\n      const kf = spec ? keyframesFor(spec.type, st.dir) : null;\n      if (!kf) continue;\n      it.inner.style.visibility = "visible"; // Ausblenden: bis zum Ende sichtbar, Endzustand verbirgt per Keyframe\n      const a = it.inner.animate(kf, { duration: spec.ms ?? 400, delay: spec.delay ?? 0, easing: spec.ease || "ease-out", fill: "both" });\n      a.pause();\n      a.currentTime = Math.max(0, T - st.t0);\n      it.anims.push(a);\n      if (st.dir === "out" && T - st.t0 >= (spec.delay ?? 0) + (spec.ms ?? 400)) it.inner.style.visibility = "hidden";\n    }\n    fitAll();\n    for (const fx of plan.effects) {\n      const it = items.find((i) => i.e.id === fx.target);\n      const kf = effectKeyframes(fx.type);\n      if (!it || !kf) continue;\n      const a = it.inner.animate(kf, { duration: fx.ms, delay: fx.delay, easing: "ease-in-out" });\n      a.pause();\n      a.currentTime = T - fx.t0;\n      it.anims.push(a);\n    }\n    await new Promise((r) => {\n      const t = setTimeout(r, 80);\n      if (typeof requestAnimationFrame === "function") requestAnimationFrame(() => requestAnimationFrame(() => { clearTimeout(t); r(); }));\n    });\n    return plan;\n  };\n  const unscrub = () => { for (const it of items) { clear(it); it.inner.style.visibility = "visible"; } };\n  return {\n    stage,\n    ready,\n    action,\n    scrub,\n    unscrub,\n    seekTo,\n    goto,\n    play: (step = 0) => goto(step),\n    stop: () => Promise.all(items.filter((it) => it.shown).map((it) => { it.shown = false; return run(it, "out"); })),\n    update(next) { for (const it of items) { paint(it.inner, it.e, next); autofit(it.inner, it.e); } },\n    destroy() { window.removeEventListener("resize", onResize); for (const it of items) clear(it); stage.remove(); },\n  };\n}\n\n/** Die Web-Component-Klasse, die OGraf als `default export` erwartet. `base` = `import.meta.url` des Hauptmoduls. */\nexport function createSceneElement(scene, base) {\n  return class SceneGraphic extends HTMLElement {\n    constructor() {\n      super();\n      const sr = this.attachShadow({ mode: "open" });\n      const st = document.createElement("style");\n      st.textContent = ":host{position:fixed;inset:0;display:block;pointer-events:none}";\n      sr.append(st);\n    }\n    async load(p) {\n      this._data = (p && p.data) || {};\n      this._base = this._data;\n      this._h = renderScene(this.shadowRoot, scene, this._data, { resolveAsset: (f) => new URL(f, base).href });\n      await this._h.ready;\n      return { statusCode: 200 };\n    }\n    async setActionsSchedule(p) {\n      this._sched = (p && Array.isArray(p.schedule)) ? p.schedule : [];\n      return { statusCode: 200 };\n    }\n    async goToTime(p) {\n      await this._h.seekTo(this._sched || [], Number(p && p.timestamp) || 0, this._base);\n      return { statusCode: 200 };\n    }\n    async dispose() { if (this._h) this._h.destroy(); return { statusCode: 200 }; }\n    async playAction(p) {\n      const count = Math.max(1, scene.stepCount || 1);\n      const want = p && typeof p.goto === "number" ? p.goto : 0;\n      this._step = Math.max(0, Math.min(count - 1, want));\n      await this._h.goto(this._step);\n      return { statusCode: 200, currentStep: this._step };\n    }\n    async continueAction() {\n      const count = Math.max(1, scene.stepCount || 1);\n      this._step = Math.min(count - 1, (this._step || 0) + 1);\n      await this._h.goto(this._step);\n      return { statusCode: 200, currentStep: this._step };\n    }\n    async stopAction() { await this._h.stop(); return { statusCode: 200 }; }\n    async updateAction(p) { this._data = { ...this._data, ...((p && p.data) || {}) }; this._h.update(this._data); return { statusCode: 200 }; }\n    async customAction(p) {\n      if (p && p.id && this._h) await this._h.action(p.id);\n      return { statusCode: 200 };\n    }\n  };\n}\n\n// ---- Vorlagen mit eigenem Code (ohne Szene) -----------------------------------------------------------------------------------\n// L\xE4dt das Modul einer OGraf-Vorlage als Webkomponente und stellt sie auf eine Zeit. Vorlagen mit Nicht-Echtzeit-Unterst\xFCtzung\n// bekommen `setActionsSchedule` + `goToTime`; alle anderen laufen in Echtzeit: die Aktionen werden zu ihren Zeitpunkten\n// ausgel\xF6st, die dabei entstehenden Web-Animationen (CSS-Animationen/-\xDCberg\xE4nge, `element.animate`) sofort angehalten und auf\n// die Zeit gesetzt. Eigene Zeitgeber der Vorlage (setTimeout, requestAnimationFrame) lassen sich so nicht lenken.\nconst codeTags = new Map();\nconst nextFrame = () => new Promise((res) => {\n  const t = setTimeout(res, 80);\n  requestAnimationFrame(() => requestAnimationFrame(() => { clearTimeout(t); res(); }));\n});\n\n/** opts: { moduleUrl, nonRealTime, width, height, scale: () => number }. R\xFCckgabe wie renderScene: { ready, seekTo, destroy }. */\nexport function renderCode(host, data, opts) {\n  const W = opts.width || 1920, H = opts.height || 1080;\n  const stage = document.createElement("div");\n  stage.style.cssText = `position:absolute;left:0;top:0;width:${W}px;height:${H}px;transform-origin:0 0;overflow:hidden;`;\n  host.append(stage);\n  const fit = () => { stage.style.transform = `scale(${opts.scale ? opts.scale() : 1})`; };\n  fit();\n  let el = null, applied = 0, lastT = -1, baseSig = "";\n  const anims = new Map(); // Animation \u2192 Zeit (ms) der Aktion, die sie gestartet hat\n  const nonRT = !!opts.nonRealTime;\n\n  async function tagFor() {\n    let tag = codeTags.get(opts.moduleUrl);\n    if (tag) return tag;\n    const mod = await import(opts.moduleUrl);\n    tag = `omp-gfx-code-${codeTags.size + 1}`;\n    customElements.define(tag, class extends mod.default {});\n    codeTags.set(opts.moduleUrl, tag);\n    return tag;\n  }\n  // document.getAnimations() sieht Animationen in Schatten-DOMs (Webkomponenten) nicht: alle Schattenwurzeln unterhalb der B\xFChne einsammeln\n  const allAnimations = () => {\n    const out = [...document.getAnimations()];\n    const walk = (root) => {\n      for (const n of root.querySelectorAll("*")) {\n        if (n.shadowRoot) {\n          if (n.shadowRoot.getAnimations) out.push(...n.shadowRoot.getAnimations());\n          walk(n.shadowRoot);\n        }\n      }\n    };\n    walk(stage);\n    return out;\n  };\n  const track = (t0) => {\n    for (const a of allAnimations()) {\n      if (!anims.has(a)) { anims.set(a, t0); a.pause(); }\n    }\n  };\n  async function fresh(d) {\n    if (el) { try { await el.dispose?.(); } catch { /* egal */ } el.remove(); }\n    anims.clear();\n    el = document.createElement(await tagFor());\n    stage.append(el);\n    const r = await el.load({ renderType: nonRT ? "non-realtime" : "realtime", data: d || {}, renderCharacteristics: { resolution: { width: W, height: H }, frameRate: 25, accessibleRender: false } });\n    if (r && r.statusCode >= 400) throw new Error(r.statusMessage || `load: ${r.statusCode}`);\n    applied = 0; lastT = -1;\n    await nextFrame();\n    track(0); // Dauer-Animationen des Hintergrunds\n  }\n  const ready = fresh(data);\n  return {\n    ready,\n    async seekTo(schedule, T, d) {\n      await ready;\n      fit();\n      const sig = JSON.stringify([d, schedule]);\n      if (nonRT) {\n        if (sig !== baseSig) { baseSig = sig; await el.setActionsSchedule?.({ schedule }); }\n        await el.goToTime?.({ timestamp: T });\n        await nextFrame();\n        return;\n      }\n      if (baseSig === "") baseSig = sig; // erster Aufruf: gerade erst geladen\n      else if (T < lastT || sig !== baseSig) { baseSig = sig; await fresh(d); }\n      lastT = T;\n      while (applied < schedule.length && schedule[applied].timestamp <= T) {\n        const a = schedule[applied++];\n        const fn = el[a.action.type];\n        if (typeof fn === "function") {\n          const p = fn.call(el, a.action.params || {});\n          if (p && p.catch) p.catch(() => {});\n        }\n        await Promise.resolve();\n        track(a.timestamp);\n        await nextFrame();\n        track(a.timestamp);\n      }\n      for (const [a, t0] of anims) {\n        try { a.currentTime = Math.max(0, T - t0); } catch { /* beendet */ }\n      }\n      await nextFrame();\n    },\n    destroy() {\n      try { el?.dispose?.(); } catch { /* egal */ }\n      stage.remove();\n    },\n  };\n}\n';

// ui/modules/ograf-editor/logic.ts
var SCHEMA_URL = "https://ograf.ebu.io/v1/specification/json-schemas/graphics/schema.json";
var PACKAGE_FORMAT = "omp-ograf-package/1";
function slugify(name) {
  const map = {
    "\xE4": "ae",
    "\xF6": "oe",
    "\xFC": "ue",
    "\xDF": "ss"
  };
  const s = name.toLowerCase().replace(/[äöüß]/g, (c) => map[c]).normalize("NFD").replace(/[̀-ͯ]/g, "").replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 63).replace(/-+$/g, "");
  return s;
}
function nextFreeId(base, taken) {
  const set = new Set(taken);
  const b = slugify(base) || "vorlage";
  if (!set.has(b)) return b;
  for (let i = 2; i < 1e3; i++) {
    const c = `${b.slice(0, 58)}-${i}`;
    if (!set.has(c)) return c;
  }
  return `${b.slice(0, 50)}-${Date.now() % 1e5}`;
}
function sameFiles(a, b) {
  const ka = Object.keys(a);
  return ka.length === Object.keys(b).length && ka.every((k) => a[k] === b[k]);
}
function assetDataUrl(files, name) {
  const c = files[name] ?? "";
  const ext = name.slice(name.lastIndexOf(".") + 1).toLowerCase();
  if (c.startsWith("base64:")) {
    const mime = [
      "woff",
      "woff2",
      "ttf"
    ].includes(ext) ? `font/${ext}` : `image/${ext === "jpg" ? "jpeg" : ext === "svg" ? "svg+xml" : ext}`;
    return `data:${mime};base64,${c.slice(7)}`;
  }
  return ext === "svg" ? `data:image/svg+xml;charset=utf-8,${encodeURIComponent(c)}` : "";
}
function manifestFileName(files) {
  return Object.keys(files).find((n) => n.endsWith(".ograf.json")) ?? null;
}
function parseManifest(files) {
  const n = manifestFileName(files);
  if (!n) return null;
  try {
    const v = JSON.parse(files[n]);
    return v && typeof v === "object" && !Array.isArray(v) ? v : null;
  } catch {
    return null;
  }
}
var str = (v) => typeof v === "string" ? v : "";
var num = (v, d = 0) => typeof v === "number" && Number.isFinite(v) ? v : d;
function ideal(c) {
  return c && typeof c === "object" ? num(c.ideal) : 0;
}
function formFromManifest(m) {
  const author = m.author && typeof m.author === "object" ? m.author : {};
  const req = Array.isArray(m.renderRequirements) && m.renderRequirements[0] && typeof m.renderRequirements[0] === "object" ? m.renderRequirements[0] : {};
  const res = req.resolution && typeof req.resolution === "object" ? req.resolution : {};
  return {
    name: str(m.name),
    version: str(m.version),
    description: str(m.description),
    authorName: str(author.name),
    authorEmail: str(author.email),
    authorUrl: str(author.url),
    stepCount: num(m.stepCount, 1),
    supportsRealTime: m.supportsRealTime === true,
    supportsNonRealTime: m.supportsNonRealTime === true,
    width: ideal(res.width),
    height: ideal(res.height),
    frameRate: ideal(req.frameRate),
    thumbnail: Array.isArray(m.thumbnails) && m.thumbnails[0] && typeof m.thumbnails[0] === "object" ? str(m.thumbnails[0].file) : ""
  };
}
function applyForm(prev, f, id) {
  const m = {
    ...prev,
    $schema: SCHEMA_URL,
    id,
    name: f.name,
    supportsRealTime: f.supportsRealTime,
    supportsNonRealTime: f.supportsNonRealTime
  };
  const opt = (k, v, empty) => {
    if (empty) delete m[k];
    else m[k] = v;
  };
  opt("version", f.version, f.version === "");
  opt("description", f.description, f.description === "");
  m.stepCount = Math.max(-1, Math.round(f.stepCount));
  const oldAuthor = prev.author && typeof prev.author === "object" ? prev.author : {};
  if (f.authorName) {
    const a = {
      ...oldAuthor,
      name: f.authorName
    };
    if (f.authorEmail) a.email = f.authorEmail;
    else delete a.email;
    if (f.authorUrl) a.url = f.authorUrl;
    else delete a.url;
    m.author = a;
  } else delete m.author;
  const reqs = Array.isArray(prev.renderRequirements) ? [
    ...prev.renderRequirements
  ] : [];
  const first = {
    ...reqs[0] ?? {}
  };
  if (f.width > 0 && f.height > 0) first.resolution = {
    width: {
      ideal: f.width
    },
    height: {
      ideal: f.height
    }
  };
  else delete first.resolution;
  if (f.frameRate > 0) first.frameRate = {
    ideal: f.frameRate
  };
  else delete first.frameRate;
  if (Object.keys(first).length) reqs[0] = first;
  else reqs.shift();
  opt("renderRequirements", reqs, reqs.length === 0);
  const thumbs = Array.isArray(prev.thumbnails) ? [
    ...prev.thumbnails
  ] : [];
  if (f.thumbnail) thumbs[0] = {
    ...thumbs[0] ?? {},
    file: f.thumbnail
  };
  else thumbs.shift();
  opt("thumbnails", thumbs, thumbs.length === 0);
  return m;
}
function stringify(m) {
  return JSON.stringify(m, null, 2) + "\n";
}
var FIELD_KINDS = [
  "text",
  "multiline",
  "number",
  "bool",
  "color",
  "choice"
];
var COLOR_PATTERN = "^#[0-9a-f]{6}$";
var OWN_PROPS = /* @__PURE__ */ new Set([
  "type",
  "title",
  "default",
  "enum",
  "pattern"
]);
var KIND_GDD = /* @__PURE__ */ new Set([
  "color-rrggbb",
  "multi-line"
]);
function kindOf(p) {
  if (p.type === "array" || p.type === "object" || p.gddType === "select" || p.gddType === "select-multiple" || p.gddType === "color-rrggbbaa") return "raw";
  if (Array.isArray(p.enum) && p.enum.length) return "choice";
  if (p.type === "boolean") return "bool";
  if (p.type === "number" || p.type === "integer") return "number";
  if (p.gddType === "color-rrggbb" || p.gddType === "color-rrggbbaa") return "color";
  if (p.gddType === "multi-line") return "multiline";
  return "text";
}
function fieldsFromSchema(schema) {
  const s = schema && typeof schema === "object" ? schema : {};
  const props = s.properties && typeof s.properties === "object" ? s.properties : {};
  const required = Array.isArray(s.required) ? s.required.filter((x) => typeof x === "string") : [];
  return Object.entries(props).map(([key, p]) => {
    const prop = p && typeof p === "object" ? p : {};
    const kind = kindOf(prop);
    const extra = {};
    for (const [k, v] of Object.entries(prop)) {
      if (kind === "raw") extra[k] = v;
      else if (!OWN_PROPS.has(k) && !(k === "gddType" && KIND_GDD.has(String(v)))) extra[k] = v;
    }
    return {
      key,
      title: str(prop.title),
      kind,
      def: kind === "raw" || prop.default === void 0 ? "" : String(prop.default),
      choices: Array.isArray(prop.enum) ? prop.enum.map(String) : [],
      required: required.includes(key),
      extra
    };
  });
}
function schemaFromFields(fields, prev) {
  const base = prev && typeof prev === "object" && !Array.isArray(prev) ? {
    ...prev
  } : {};
  const properties = {};
  for (const f of fields) {
    if (f.kind === "raw") {
      properties[f.key] = {
        ...f.extra,
        ...f.title ? {
          title: f.title
        } : {}
      };
      continue;
    }
    const p = {
      ...f.extra
    };
    if (f.title) p.title = f.title;
    switch (f.kind) {
      case "number":
        p.type = "number";
        if (f.def.trim() !== "" && Number.isFinite(Number(f.def))) p.default = Number(f.def);
        break;
      case "bool":
        p.type = "boolean";
        if (f.def !== "") p.default = f.def === "true";
        break;
      case "color":
        p.type = "string";
        p.gddType = "color-rrggbb";
        p.pattern = COLOR_PATTERN;
        if (f.def) p.default = f.def.toLowerCase();
        break;
      case "choice":
        p.type = "string";
        p.enum = f.choices;
        if (f.def) p.default = f.def;
        break;
      case "multiline":
        p.type = "string";
        p.gddType = "multi-line";
        if (f.def !== "") p.default = f.def;
        break;
      default:
        p.type = "string";
        if (f.def !== "") p.default = f.def;
    }
    properties[f.key] = p;
  }
  base.type = "object";
  base.properties = properties;
  const required = fields.filter((f) => f.required).map((f) => f.key);
  if (required.length) base.required = required;
  else delete base.required;
  return base;
}
function validateFields(fields) {
  const out = [];
  const seen = /* @__PURE__ */ new Set();
  for (const f of fields) {
    if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(f.key)) out.push(`Schl\xFCssel \u201E${f.key}\u201C ung\xFCltig (Buchstaben, Ziffern, _; nicht mit Ziffer beginnen)`);
    if (seen.has(f.key)) out.push(`Schl\xFCssel \u201E${f.key}\u201C doppelt`);
    seen.add(f.key);
    if (f.kind === "choice" && f.choices.length === 0) out.push(`\u201E${f.key}\u201C: Auswahl ohne Eintr\xE4ge`);
    if (f.kind === "choice" && f.def && !f.choices.includes(f.def)) out.push(`\u201E${f.key}\u201C: Vorgabe nicht in der Auswahl`);
    if (f.kind === "number" && f.def.trim() !== "" && !Number.isFinite(Number(f.def))) out.push(`\u201E${f.key}\u201C: Vorgabe keine Zahl`);
    if (f.kind === "color" && f.def && !/^#[0-9a-fA-F]{6}$/.test(f.def)) out.push(`\u201E${f.key}\u201C: Farbe als #rrggbb`);
    if (f.kind === "raw") continue;
  }
  return out;
}
function defaultsOf2(fields) {
  const o = {};
  for (const f of fields) {
    if (f.def === "" || f.kind === "raw") continue;
    o[f.key] = f.kind === "number" ? Number(f.def) : f.kind === "bool" ? f.def === "true" : f.def;
  }
  return o;
}
function importPackage(text) {
  let v;
  try {
    v = JSON.parse(text);
  } catch {
    return {
      error: "Datei ist kein g\xFCltiges JSON"
    };
  }
  const o = v;
  if (!o || o.format !== PACKAGE_FORMAT) return {
    error: `Unbekanntes Format (erwartet ${PACKAGE_FORMAT})`
  };
  const files = o.files;
  if (!files || typeof files !== "object") return {
    error: "files fehlt"
  };
  const out = {};
  for (const [k, c] of Object.entries(files)) {
    if (typeof c !== "string") return {
      error: `Datei \u201E${k}\u201C ist kein Text`
    };
    out[k] = c;
  }
  const id = typeof o.id === "string" ? o.id : "";
  if (!id) return {
    error: "id fehlt"
  };
  return {
    id,
    files: out
  };
}
function renamePackage(files, from, to) {
  const out = {};
  const m = parseManifest(files) ?? {};
  const oldMain = str(m.main);
  const newMain = oldMain === `${from}.js` ? `${to}.js` : oldMain;
  for (const [n, c] of Object.entries(files)) {
    if (n.endsWith(".ograf.json")) continue;
    out[n === oldMain && newMain !== oldMain ? newMain : n] = c;
  }
  out[`${to}.ograf.json`] = stringify({
    ...m,
    id: to,
    main: newMain
  });
  return out;
}
function swatchColor(value, params) {
  const bound = /^\{\{\s*(\w+)\s*\}\}$/.exec((value ?? "").trim());
  const v = (bound ? params.find((p) => p.key === bound[1])?.def : value)?.trim() ?? "";
  if (/^#[0-9a-fA-F]{3}$/.test(v)) return "#" + [
    ...v.slice(1)
  ].map((c) => c + c).join("").toLowerCase();
  return /^#[0-9a-fA-F]{6}([0-9a-fA-F]{2})?$/.test(v) ? v.slice(0, 7).toLowerCase() : "#000000";
}

// ui/modules/ograf-editor/scene.ts
var SCENE_FORMAT = "omp-ograf-scene/1";
var KINDS = [
  "text",
  "rect",
  "image",
  "zone"
];
var ANIM_TYPES = [
  "none",
  "fade",
  "fromLeft",
  "fromRight",
  "fromTop",
  "fromBottom",
  "scale",
  "wipe"
];
var EFFECT_TYPES = [
  "pulse",
  "flash",
  "shake",
  "bounce"
];
var MIN_SIZE = 4;
var num2 = (v, d) => typeof v === "number" && Number.isFinite(v) ? v : d;
var str2 = (v, d = "") => typeof v === "string" ? v : d;
function newScene(width = 1920, height = 1080) {
  return {
    format: SCENE_FORMAT,
    width,
    height,
    elements: []
  };
}
function uniqueId(scene, base) {
  const ids = new Set(scene.elements.map((e) => e.id));
  for (let i = 1; i < 1e4; i++) if (!ids.has(`${base}${i}`)) return `${base}${i}`;
  return `${base}${Date.now()}`;
}
var LABEL = {
  text: "Text",
  rect: "Fl\xE4che",
  image: "Bild",
  zone: "Zone"
};
function newElement(kind, scene) {
  const id = uniqueId(scene, kind === "zone" ? "z" : kind[0]);
  const same = scene.elements.filter((e) => e.kind === kind).length + 1;
  const base = {
    id,
    kind,
    name: `${LABEL[kind]} ${same}`,
    rotation: 0,
    opacity: 1
  };
  const w = kind === "text" ? 720 : kind === "zone" ? 640 : 480;
  const h = kind === "text" ? 100 : kind === "zone" ? 360 : 270;
  const box = {
    x: Math.round((scene.width - w) / 2),
    y: Math.round((scene.height - h) / 2),
    w,
    h
  };
  switch (kind) {
    case "text":
      return {
        ...base,
        ...box,
        text: "Text",
        font: "system-ui, sans-serif",
        size: 64,
        weight: 600,
        color: "#ffffff",
        align: "left",
        valign: "middle",
        lineHeight: 1.2,
        padding: 0,
        anim: {
          in: {
            type: "fade",
            ms: 300,
            delay: 0,
            ease: "ease-out"
          },
          out: {
            type: "fade",
            ms: 300,
            delay: 0,
            ease: "ease-in"
          }
        }
      };
    case "rect":
      return {
        ...base,
        ...box,
        fill: "#10151f",
        radius: 0,
        stroke: "",
        strokeW: 0,
        anim: {
          in: {
            type: "fade",
            ms: 300,
            delay: 0,
            ease: "ease-out"
          },
          out: {
            type: "fade",
            ms: 300,
            delay: 0,
            ease: "ease-in"
          }
        }
      };
    case "image":
      return {
        ...base,
        ...box,
        file: "",
        fit: "contain",
        anim: {
          in: {
            type: "fade",
            ms: 300,
            delay: 0,
            ease: "ease-out"
          },
          out: {
            type: "fade",
            ms: 300,
            delay: 0,
            ease: "ease-in"
          }
        }
      };
    default:
      return {
        ...base,
        ...box,
        zone: uniqueZone(scene)
      };
  }
}
function uniqueZone(scene) {
  const used = new Set(scene.elements.filter((e) => e.kind === "zone").map((e) => e.zone));
  if (!used.has("window")) return "window";
  for (let i = 2; i < 100; i++) if (!used.has(`window${i}`)) return `window${i}`;
  return "zone";
}
function parseAnim(v) {
  if (!v || typeof v !== "object") return void 0;
  const o = v;
  const type = str2(o.type, "none");
  return {
    type: ANIM_TYPES.includes(type) ? type : "none",
    ms: Math.max(0, num2(o.ms, 400)),
    delay: Math.max(0, num2(o.delay, 0)),
    ease: str2(o.ease, "ease-out")
  };
}
function parseScene(text) {
  let v;
  try {
    v = JSON.parse(text);
  } catch {
    return null;
  }
  const o = v;
  if (!o || o.format !== SCENE_FORMAT || !Array.isArray(o.elements)) return null;
  const scene = newScene(Math.max(16, num2(o.width, 1920)), Math.max(16, num2(o.height, 1080)));
  if (Array.isArray(o.actions)) {
    const ids = /* @__PURE__ */ new Set();
    scene.actions = [];
    for (const a of o.actions) {
      if (!a || typeof a.id !== "string" || !/^[A-Za-z0-9_-]{1,40}$/.test(a.id) || ids.has(a.id)) continue;
      ids.add(a.id);
      const effects = (Array.isArray(a.effects) ? a.effects : []).filter((f) => f && typeof f.target === "string" && EFFECT_TYPES.includes(f.type)).map((f) => ({
        target: f.target,
        type: f.type,
        ms: Math.max(50, num2(f.ms, 600)),
        delay: Math.max(0, num2(f.delay, 0))
      }));
      scene.actions.push({
        id: a.id,
        name: str2(a.name, a.id),
        effects
      });
    }
  }
  scene.stepCount = Math.min(20, Math.max(1, Math.round(num2(o.stepCount, 1))));
  if (Array.isArray(o.fonts)) {
    scene.fonts = o.fonts.filter((f) => f && typeof f.family === "string" && /^[^"'\\;{}]+$/.test(f.family) && typeof f.file === "string" && /^[A-Za-z0-9._-]+$/.test(f.file)).map((f) => ({
      family: f.family,
      file: f.file
    }));
  }
  const seen = /* @__PURE__ */ new Set();
  for (const raw of o.elements) {
    const e = raw;
    if (!e || typeof e !== "object" || !KINDS.includes(e.kind)) continue;
    let id = str2(e.id) || "e";
    while (seen.has(id)) id += "x";
    seen.add(id);
    const anim = e.anim && typeof e.anim === "object" ? e.anim : {};
    scene.elements.push({
      ...e,
      id,
      kind: e.kind,
      name: str2(e.name, id),
      x: num2(e.x, 0),
      y: num2(e.y, 0),
      w: Math.max(MIN_SIZE, num2(e.w, 100)),
      h: Math.max(MIN_SIZE, num2(e.h, 100)),
      rotation: num2(e.rotation, 0),
      opacity: Math.min(1, Math.max(0, num2(e.opacity, 1))),
      from: Math.max(0, Math.round(num2(e.from, 0))),
      to: Math.max(-1, Math.round(num2(e.to, -1))),
      anim: {
        in: parseAnim(anim.in),
        out: parseAnim(anim.out)
      }
    });
  }
  return scene;
}
var withElements = (s, elements) => ({
  ...s,
  elements
});
function updateElement(s, id, patch) {
  return withElements(s, s.elements.map((e) => e.id === id ? clampElement({
    ...e,
    ...patch
  }) : e));
}
function clampElement(e) {
  return {
    ...e,
    w: Math.max(MIN_SIZE, e.w),
    h: Math.max(MIN_SIZE, e.h),
    opacity: Math.min(1, Math.max(0, e.opacity))
  };
}
function addElement(s, e) {
  return withElements(s, [
    ...s.elements,
    e
  ]);
}
function removeElements(s, ids) {
  return withElements(s, s.elements.filter((e) => !ids.includes(e.id)));
}
function duplicateElement(s, id) {
  const src = s.elements.find((e) => e.id === id);
  if (!src) return {
    scene: s,
    id: ""
  };
  const nid = uniqueId(s, src.kind === "zone" ? "z" : src.kind[0]);
  const copy = {
    ...structuredClone(src),
    id: nid,
    name: `${src.name} (Kopie)`,
    x: src.x + 40,
    y: src.y + 40
  };
  if (copy.kind === "zone") copy.zone = uniqueZone(s);
  const i = s.elements.findIndex((e) => e.id === id);
  const els = [
    ...s.elements
  ];
  els.splice(i + 1, 0, copy);
  return {
    scene: withElements(s, els),
    id: nid
  };
}
function moveElements(s, ids, dx, dy) {
  return withElements(s, s.elements.map((e) => ids.includes(e.id) ? {
    ...e,
    x: Math.round(e.x + dx),
    y: Math.round(e.y + dy)
  } : e));
}
function reorder(s, id, how) {
  const i = s.elements.findIndex((e2) => e2.id === id);
  if (i < 0) return s;
  const els = [
    ...s.elements
  ];
  const [e] = els.splice(i, 1);
  const j = how === "front" ? els.length : how === "back" ? 0 : how === "up" ? Math.min(els.length, i + 1) : Math.max(0, i - 1);
  els.splice(j, 0, e);
  return withElements(s, els);
}
function setTiming(s, id, dir, patch) {
  const e = s.elements.find((x) => x.id === id);
  if (!e) return s;
  const cur = e.anim?.[dir] ?? {
    type: "fade",
    ms: 300,
    delay: 0,
    ease: "ease-out"
  };
  const snap = (v) => Math.max(0, Math.round(v / 50) * 50);
  const next = {
    ...cur,
    type: cur.type === "none" ? "fade" : cur.type,
    ms: patch.ms !== void 0 ? Math.max(50, snap(patch.ms)) : cur.ms,
    delay: patch.delay !== void 0 ? snap(patch.delay) : cur.delay
  };
  return updateElement(s, id, {
    anim: {
      ...e.anim,
      [dir]: next
    }
  });
}
function timelineEnd(s, dir, min = 1e3) {
  let end2 = min;
  for (const e of s.elements) {
    const a = e.anim?.[dir];
    if (a && a.type !== "none") end2 = Math.max(end2, a.delay + a.ms);
  }
  return Math.ceil(end2 / 250) * 250;
}
function newAction(s) {
  const used = new Set((s.actions ?? []).map((a) => a.id));
  let i = 1;
  while (used.has(`aktion${i}`)) i++;
  const target = s.elements.find((e) => e.kind === "text") ?? s.elements.find((e) => e.kind !== "zone");
  return {
    id: `aktion${i}`,
    name: i === 1 ? "Hervorheben" : `Aktion ${i}`,
    effects: target ? [
      {
        target: target.id,
        type: "pulse",
        ms: 600,
        delay: 0
      }
    ] : []
  };
}
function setActions(s, actions) {
  return {
    ...s,
    actions
  };
}
function checkScene(s, fileNames, paramKeys) {
  const errors = [];
  const warnings = [];
  const files = new Set(fileNames);
  const ids = new Set(s.elements.map((e) => e.id));
  const zones = /* @__PURE__ */ new Map();
  for (const e of s.elements) {
    const who = `\u201E${e.name}\u201C`;
    if (e.kind === "image") {
      if (!e.file) errors.push(`${who}: kein Bild gew\xE4hlt`);
      else if (!files.has(e.file)) errors.push(`${who}: Bilddatei \u201E${e.file}\u201C fehlt im Paket`);
    }
    if (e.kind === "zone") zones.set(e.zone ?? "", (zones.get(e.zone ?? "") ?? 0) + 1);
    if (e.kind === "text" && !(e.text ?? "").trim()) warnings.push(`${who}: leerer Text`);
    if (e.x + e.w <= 0 || e.y + e.h <= 0 || e.x >= s.width || e.y >= s.height) warnings.push(`${who}: liegt ganz au\xDFerhalb der Fl\xE4che`);
    if (e.opacity === 0) warnings.push(`${who}: Deckkraft 0 \u2014 unsichtbar`);
    if ((e.from ?? 0) >= (s.stepCount ?? 1)) warnings.push(`${who}: erscheint erst nach dem letzten Schritt`);
    if (e.to !== void 0 && e.to >= 0 && e.to < (e.from ?? 0)) warnings.push(`${who}: \u201Ebis\u201C liegt vor \u201Evon\u201C (Schritt)`);
  }
  for (const [z, n] of zones) if (n > 1) errors.push(`Zone \u201E${z}\u201C kommt ${n}\xD7 vor \u2014 die ID muss eindeutig sein`);
  for (const f of s.fonts ?? []) if (!files.has(f.file)) errors.push(`Schrift \u201E${f.family}\u201C: Datei \u201E${f.file}\u201C fehlt im Paket`);
  for (const a of s.actions ?? []) {
    if (!a.effects.length) warnings.push(`Aktion \u201E${a.name}\u201C hat keine Effekte`);
    for (const fx of a.effects) if (!ids.has(fx.target)) errors.push(`Aktion \u201E${a.name}\u201C: Ziel \u201E${fx.target}\u201C gibt es nicht mehr`);
  }
  const keys = new Set(paramKeys);
  for (const p of placeholders(s)) if (!keys.has(p)) warnings.push(`Platzhalter {{${p}}} hat noch keinen Parameter (wird beim Speichern erg\xE4nzt)`);
  return {
    errors,
    warnings
  };
}
function setStepCount(s, n) {
  const count = Math.min(20, Math.max(1, Math.round(n)));
  return {
    ...s,
    stepCount: count,
    elements: s.elements.map((e) => ({
      ...e,
      from: Math.min(e.from ?? 0, count - 1),
      to: (e.to ?? -1) >= count ? -1 : e.to ?? -1
    }))
  };
}
function alignToScene(s, id, how) {
  const e = s.elements.find((x) => x.id === id);
  if (!e) return s;
  const p = how === "left" ? {
    x: 0
  } : how === "hcenter" ? {
    x: Math.round((s.width - e.w) / 2)
  } : how === "right" ? {
    x: s.width - e.w
  } : how === "top" ? {
    y: 0
  } : how === "vcenter" ? {
    y: Math.round((s.height - e.h) / 2)
  } : {
    y: s.height - e.h
  };
  return updateElement(s, id, p);
}
function hits(e, px, py) {
  const cx = e.x + e.w / 2, cy = e.y + e.h / 2;
  const a = -(e.rotation * Math.PI) / 180;
  const dx = px - cx, dy = py - cy;
  const lx = dx * Math.cos(a) - dy * Math.sin(a), ly = dx * Math.sin(a) + dy * Math.cos(a);
  return Math.abs(lx) <= e.w / 2 && Math.abs(ly) <= e.h / 2;
}
function hitTest(s, px, py) {
  for (let i = s.elements.length - 1; i >= 0; i--) if (hits(s.elements[i], px, py)) return s.elements[i].id;
  return null;
}
var HANDLES = [
  "nw",
  "n",
  "ne",
  "e",
  "se",
  "s",
  "sw",
  "w"
];
function resizeBox(b, handle, dx, dy, keepRatio = false) {
  let { x, y, w, h } = b;
  const ratio = b.w / b.h;
  if (handle.includes("e")) w = b.w + dx;
  if (handle.includes("w")) {
    w = b.w - dx;
    x = b.x + dx;
  }
  if (handle.includes("s")) h = b.h + dy;
  if (handle.includes("n")) {
    h = b.h - dy;
    y = b.y + dy;
  }
  if (keepRatio && handle.length === 2) {
    if (Math.abs(w - b.w) / b.w >= Math.abs(h - b.h) / b.h) h = w / ratio;
    else w = h * ratio;
    if (handle.includes("w")) x = b.x + b.w - w;
    if (handle.includes("n")) y = b.y + b.h - h;
  }
  if (w < MIN_SIZE) {
    if (handle.includes("w")) x -= MIN_SIZE - w;
    w = MIN_SIZE;
  }
  if (h < MIN_SIZE) {
    if (handle.includes("n")) y -= MIN_SIZE - h;
    h = MIN_SIZE;
  }
  return {
    x: Math.round(x),
    y: Math.round(y),
    w: Math.round(w),
    h: Math.round(h)
  };
}
function resizeRotated(b, rotation, handle, dx, dy, keepRatio = false) {
  const a = rotation * Math.PI / 180;
  const c = Math.cos(a), sn = Math.sin(a);
  const ldx = dx * c + dy * sn, ldy = -dx * sn + dy * c;
  const nb = resizeBox({
    x: 0,
    y: 0,
    w: b.w,
    h: b.h
  }, handle, ldx, ldy, keepRatio);
  const shiftX = nb.x + nb.w / 2 - b.w / 2, shiftY = nb.y + nb.h / 2 - b.h / 2;
  const cx = b.x + b.w / 2 + shiftX * c - shiftY * sn;
  const cy = b.y + b.h / 2 + shiftX * sn + shiftY * c;
  return {
    x: Math.round(cx - nb.w / 2),
    y: Math.round(cy - nb.h / 2),
    w: nb.w,
    h: nb.h
  };
}
function angleFor(b, px, py, snap = false) {
  let deg = Math.atan2(py - (b.y + b.h / 2), px - (b.x + b.w / 2)) * 180 / Math.PI + 90;
  deg = ((deg + 180) % 360 + 360) % 360 - 180;
  if (snap) deg = Math.round(deg / 15) * 15;
  return Math.round(deg * 10) / 10;
}
function boundsOf(s, ids) {
  const els = s.elements.filter((e) => ids.includes(e.id));
  if (!els.length) return null;
  const x1 = Math.min(...els.map((e) => e.x)), y1 = Math.min(...els.map((e) => e.y));
  const x2 = Math.max(...els.map((e) => e.x + e.w)), y2 = Math.max(...els.map((e) => e.y + e.h));
  return {
    x: x1,
    y: y1,
    w: x2 - x1,
    h: y2 - y1
  };
}
function elementsInRect(s, r) {
  return s.elements.filter((e) => e.x < r.x + r.w && e.x + e.w > r.x && e.y < r.y + r.h && e.y + e.h > r.y).map((e) => e.id);
}
function alignGroup(s, ids, how) {
  const b = boundsOf(s, ids);
  if (!b || ids.length < 2) return s;
  return withElements(s, s.elements.map((e) => {
    if (!ids.includes(e.id)) return e;
    switch (how) {
      case "left":
        return {
          ...e,
          x: b.x
        };
      case "hcenter":
        return {
          ...e,
          x: Math.round(b.x + (b.w - e.w) / 2)
        };
      case "right":
        return {
          ...e,
          x: b.x + b.w - e.w
        };
      case "top":
        return {
          ...e,
          y: b.y
        };
      case "vcenter":
        return {
          ...e,
          y: Math.round(b.y + (b.h - e.h) / 2)
        };
      default:
        return {
          ...e,
          y: b.y + b.h - e.h
        };
    }
  }));
}
function distribute(s, ids, axis) {
  const els = s.elements.filter((e) => ids.includes(e.id));
  if (els.length < 3) return s;
  const size = axis === "x" ? "w" : "h";
  const sorted = [
    ...els
  ].sort((a, b) => a[axis] - b[axis]);
  const first = sorted[0], last = sorted[sorted.length - 1];
  const total = last[axis] + last[size] - first[axis];
  const gap = (total - sorted.reduce((a, e) => a + e[size], 0)) / (sorted.length - 1);
  const pos = /* @__PURE__ */ new Map();
  let at = first[axis];
  for (const e of sorted) {
    pos.set(e.id, Math.round(at));
    at += e[size] + gap;
  }
  return withElements(s, s.elements.map((e) => pos.has(e.id) ? {
    ...e,
    [axis]: pos.get(e.id)
  } : e));
}
function duplicateMany(s, ids) {
  let cur = s;
  const out = [];
  for (const id of ids) {
    const r = duplicateElement(cur, id);
    cur = r.scene;
    if (r.id) out.push(r.id);
  }
  return {
    scene: cur,
    ids: out
  };
}
function snapBox(b, s, skipIds, threshold) {
  const xs = [
    0,
    s.width / 2,
    s.width
  ];
  const ys = [
    0,
    s.height / 2,
    s.height
  ];
  for (const e of s.elements) {
    if (skipIds.includes(e.id)) continue;
    xs.push(e.x, e.x + e.w / 2, e.x + e.w);
    ys.push(e.y, e.y + e.h / 2, e.y + e.h);
  }
  const pick = (own, targets) => {
    let best = null;
    for (const o of own) for (const t3 of targets) {
      const d = t3 - o;
      if (Math.abs(d) <= threshold && (!best || Math.abs(d) < Math.abs(best.d))) best = {
        d,
        at: t3
      };
    }
    return best;
  };
  const sx = pick([
    b.x,
    b.x + b.w / 2,
    b.x + b.w
  ], xs);
  const sy = pick([
    b.y,
    b.y + b.h / 2,
    b.y + b.h
  ], ys);
  const guides = [];
  if (sx) guides.push({
    axis: "x",
    at: sx.at
  });
  if (sy) guides.push({
    axis: "y",
    at: sy.at
  });
  return {
    box: {
      ...b,
      x: Math.round(b.x + (sx?.d ?? 0)),
      y: Math.round(b.y + (sy?.d ?? 0))
    },
    guides
  };
}
var PLACEHOLDER = /\{\{\s*([A-Za-z_][A-Za-z0-9_]*)\s*\}\}/g;
function placeholders(s) {
  const out = [];
  const add = (v) => {
    if (typeof v !== "string") return;
    for (const m of v.matchAll(PLACEHOLDER)) if (!out.includes(m[1])) out.push(m[1]);
  };
  for (const e of s.elements) for (const k of [
    "text",
    "fill",
    "stroke",
    "color",
    "bg"
  ]) add(e[k]);
  return out;
}
function isDesigner(files) {
  return "scene.json" in files;
}
var HEADER = "// ERZEUGT vom OGraf-Editor (Leinwand) \u2014 \xC4nderungen bitte in der Leinwand machen, sie werden beim Speichern \xFCberschrieben.\n";
function generateMain(runtime, scene) {
  return `${HEADER}${runtime}
export default createSceneElement(${JSON.stringify(scene)}, import.meta.url);
`;
}
function applyScene(files, id, scene, runtime) {
  const out = {
    ...files,
    "scene.json": JSON.stringify(scene, null, 2) + "\n",
    [`${id}.js`]: generateMain(runtime, scene)
  };
  const mname = Object.keys(out).find((n) => n.endsWith(".ograf.json"));
  if (mname) {
    try {
      const m = JSON.parse(out[mname]);
      const steps = Math.max(1, scene.stepCount ?? 1);
      const next = {
        ...m,
        main: `${id}.js`,
        stepCount: steps,
        supportsNonRealTime: true
      };
      const acts = (scene.actions ?? []).map((a) => ({
        id: a.id,
        name: a.name
      }));
      if (acts.length) next.customActions = acts;
      else delete next.customActions;
      if (JSON.stringify(next) !== JSON.stringify(m)) out[mname] = stringify(next);
    } catch {
    }
  }
  return out;
}
function newDesignerPackage(id, name, runtime) {
  const scene = newScene();
  const bar = {
    ...newElement("rect", scene),
    name: "Balken",
    x: 120,
    y: 820,
    w: 900,
    h: 150,
    fill: "{{barColor}}"
  };
  scene.elements.push(bar);
  const accent = {
    ...newElement("rect", withElements(scene, scene.elements)),
    name: "Akzent",
    x: 120,
    y: 820,
    w: 12,
    h: 150,
    fill: "{{accentColor}}"
  };
  accent.id = "r2";
  scene.elements.push(accent);
  const t1 = {
    ...newElement("text", withElements(scene, scene.elements)),
    name: "Name",
    id: "t1",
    x: 160,
    y: 830,
    w: 840,
    h: 80,
    text: "{{name}}",
    size: 60,
    weight: 700
  };
  t1.anim = {
    in: {
      type: "fromLeft",
      ms: 400,
      delay: 150,
      ease: "ease-out"
    },
    out: {
      type: "fade",
      ms: 250,
      delay: 0,
      ease: "ease-in"
    }
  };
  scene.elements.push(t1);
  const t22 = {
    ...newElement("text", withElements(scene, scene.elements)),
    name: "Untertitel",
    id: "t2",
    x: 160,
    y: 905,
    w: 840,
    h: 55,
    text: "{{title}}",
    size: 38,
    weight: 400,
    color: "#c8d0dc"
  };
  t22.anim = {
    in: {
      type: "fromLeft",
      ms: 400,
      delay: 280,
      ease: "ease-out"
    },
    out: {
      type: "fade",
      ms: 250,
      delay: 0,
      ease: "ease-in"
    }
  };
  scene.elements.push(t22);
  const manifest = {
    $schema: SCHEMA_URL,
    id,
    name,
    version: "1.0.0",
    main: `${id}.js`,
    supportsRealTime: true,
    supportsNonRealTime: false,
    stepCount: 1,
    schema: {
      type: "object",
      properties: {
        name: {
          type: "string",
          title: "Name",
          default: "Max Mustermann"
        },
        title: {
          type: "string",
          title: "Untertitel",
          default: "Reporter"
        },
        barColor: {
          type: "string",
          title: "Balkenfarbe",
          gddType: "color-rrggbb",
          pattern: COLOR_PATTERN,
          default: "#10151f"
        },
        accentColor: {
          type: "string",
          title: "Akzentfarbe",
          gddType: "color-rrggbb",
          pattern: COLOR_PATTERN,
          default: "#00c8ff"
        }
      }
    }
  };
  return applyScene({
    [`${id}.ograf.json`]: stringify(manifest)
  }, id, scene, runtime);
}
function ensureParams(fields, s) {
  const have = new Set(fields.map((f) => f.key));
  const colorKeys = /* @__PURE__ */ new Set();
  for (const e of s.elements) {
    for (const k of [
      "fill",
      "stroke",
      "color",
      "bg"
    ]) {
      const v = e[k];
      if (typeof v === "string") for (const m of v.matchAll(PLACEHOLDER)) colorKeys.add(m[1]);
    }
  }
  const out = [
    ...fields
  ];
  for (const k of placeholders(s)) {
    if (have.has(k)) continue;
    const isColor = colorKeys.has(k);
    out.push({
      key: k,
      title: k,
      kind: isColor ? "color" : "text",
      def: isColor ? "#ffffff" : "",
      choices: [],
      required: false,
      extra: {}
    });
  }
  return out;
}
var History = class {
  current;
  limit;
  #past;
  #future;
  constructor(current2, limit = 100) {
    this.current = current2;
    this.limit = limit;
    this.#past = [];
    this.#future = [];
  }
  get value() {
    return this.current;
  }
  push(next) {
    this.#past.push(this.current);
    if (this.#past.length > this.limit) this.#past.shift();
    this.#future = [];
    this.current = next;
  }
  /** Aktuellen Stand ersetzen, ohne Verlaufseintrag (laufende Zeigergeste). */
  replaceCurrent(next) {
    this.current = next;
  }
  get canUndo() {
    return this.#past.length > 0;
  }
  get canRedo() {
    return this.#future.length > 0;
  }
  undo() {
    const p = this.#past.pop();
    if (p !== void 0) {
      this.#future.push(this.current);
      this.current = p;
    }
    return this.current;
  }
  redo() {
    const f = this.#future.pop();
    if (f !== void 0) {
      this.#past.push(this.current);
      this.current = f;
    }
    return this.current;
  }
};

// ui/modules/ograf-editor/messages.ts
var messages2 = {
  de: {
    pvTitle: "Vorschau mit diesen Werten (noch nicht auf Sendung)",
    pvThumb: "Vorschaubild der Vorlage (ohne die eingegebenen Werte)",
    pvNone: "Keine Vorschau: diese Vorlage bringt ein eigenes Programm mit und l\xE4uft nur im Grafik-Node.",
    noManifest: "Manifest (*.ograf.json) fehlt oder ist kein JSON",
    saveHint: "Speichern (Strg+S)",
    title: "Vorlagen-Bibliothek",
    back: "\u2039 Zur Sendung",
    openLib: "Vorlagen bearbeiten",
    newTpl: "\uFF0B Neu",
    duplicate: "Duplizieren",
    delete: "L\xF6schen",
    importBtn: "Import\u2026",
    exportBtn: "Export (ZIP)",
    search: "Suchen\u2026",
    rename: "ID \xE4ndern\u2026",
    askRename: "Neue Kennung (ID) f\xFCr \u201E{id}\u201C",
    renameFailed: "ID \xE4ndern fehlgeschlagen: {why}",
    upload: "Hochladen\u2026",
    binaryInfo: "Bin\xE4rdatei, {kb} KB",
    importSkipped: "Importiert. Nicht \xFCbernommen: {list}",
    importedMany: "{n} Vorlagen importiert.",
    importEval: "Importiert. Enth\xE4lt eval/new Function (z. B. Lottie-Ausdr\xFCcke), das die Sicherheitsrichtlinie blockt \u2013 l\xE4uft evtl. nicht: {list}",
    importSpx: "Importiert. SPX-Vorlagen laufen mit eigenen Zeitgebern (Scrubben nur ungef\xE4hr), Daten eines SPX-Servers fehlen: {list}",
    noMatch: "Keine Treffer.",
    save: "Speichern",
    revert: "Verwerfen",
    dirty: "\u25CF ungespeichert",
    saved: "Gespeichert.",
    none: "Keine Vorlage gew\xE4hlt.",
    empty: "Noch keine Vorlagen.",
    tabGeneral: "Allgemein",
    tabParams: "Parameter",
    tabSource: "Quelltext",
    askName: "Name der neuen Vorlage",
    askCopyName: "Name der Kopie",
    askDelete: "Vorlage \u201E{id}\u201C endg\xFCltig l\xF6schen?",
    valid: "g\xFCltig",
    invalid: "fehlerhaft",
    errors: "Fehler",
    warnings: "Hinweise",
    name: "Name",
    id: "Kennung (ID)",
    version: "Version",
    description: "Beschreibung",
    author: "Autor",
    authorEmail: "E-Mail",
    authorUrl: "Web",
    steps: "Schritte (stepCount, \u22121 = dynamisch)",
    realtime: "Echtzeit (supportsRealTime)",
    nonRealtime: "Nicht-Echtzeit (supportsNonRealTime)",
    resolution: "Renderaufl\xF6sung (0 = keine Angabe)",
    frameRate: "Bildrate (0 = keine Angabe)",
    addField: "\uFF0B Parameter",
    key: "Schl\xFCssel",
    fieldTitle: "Beschriftung",
    kind: "Art",
    def: "Vorgabe",
    choices: "Auswahl (kommagetrennt)",
    required: "Pflicht",
    remove: "Entfernen",
    up: "Nach oben",
    down: "Nach unten",
    kText: "Text",
    kMulti: "Mehrzeilig",
    kNumber: "Zahl",
    kBool: "Ja/Nein",
    kColor: "Farbe",
    kChoice: "Auswahl",
    file: "Datei",
    addFile: "\uFF0B Datei",
    delFile: "Datei l\xF6schen",
    askFile: "Dateiname (z. B. stil.css)",
    importFailed: "Import fehlgeschlagen: {why}",
    importExists: "Vorlage \u201E{id}\u201C gibt es schon. Als \u201E{newId}\u201C importieren?",
    loadFailed: "Laden fehlgeschlagen",
    saveFailed: "Speichern fehlgeschlagen: {why}",
    leaveDirty: "Ungespeicherte \xC4nderungen verwerfen?",
    manifestBroken: "Das Manifest ist kein g\xFCltiges JSON \u2014 bitte im Quelltext reparieren.",
    tabCanvas: "Leinwand",
    newDesigner: "\uFF0B Designer",
    kRect: "Fl\xE4che",
    kImage: "Bild",
    kZone: "Zone",
    undo: "R\xFCckg\xE4ngig (Strg+Z)",
    redo: "Wiederholen (Strg+Y)",
    previewHint: "Vorschau: Einblenden, kurz halten, Ausblenden",
    snap: "Einrasten (Alt beim Ziehen = aus)",
    canvasEmpty: "Noch keine Elemente. Oben eines hinzuf\xFCgen.",
    noSelection: "Nichts ausgew\xE4hlt. Auf ein Element klicken oder in der Liste w\xE4hlen.",
    rotation: "Drehung \xB0",
    opacity: "Deckkraft",
    align: "Ausrichten",
    content: "Inhalt",
    insertParam: "Parameter einf\xFCgen",
    font: "Schrift",
    size: "Gr\xF6\xDFe / St\xE4rke",
    color: "Farbe",
    hAlign: "Ausrichtung",
    lineHeight: "Zeilenh\xF6he / Rand",
    background: "Hintergrund",
    fill: "F\xFCllung",
    radius: "Rundung",
    stroke: "Rahmen",
    strokeW: "Rahmenst\xE4rke",
    fit: "Einpassen",
    noImages: "Keine Bilder im Paket \u2014 im Reiter Quelltext hochladen.",
    zoneId: "Zonen-ID",
    zoneHint: "Eine Zone ist ein Fenster: Der Bildmischer legt dort ein Bild ein (Squeeze-back) oder f\xE4hrt den Paternoster.",
    animIn: "Einblenden",
    animOut: "Ausblenden",
    animType: "Art",
    animMs: "Dauer / Verzug ms",
    animEase: "Verlauf",
    anim_none: "keine",
    anim_fade: "\xDCberblenden",
    anim_fromLeft: "von links",
    anim_fromRight: "von rechts",
    anim_fromTop: "von oben",
    anim_fromBottom: "von unten",
    anim_scale: "Zoom",
    anim_wipe: "Wischen",
    fonts: "Schriften",
    autofit: "Passend verkleinern / min.",
    groupCount: "{n} Elemente gew\xE4hlt",
    alignLeft: "Links b\xFCndig",
    alignHCenter: "Horizontal zentrieren",
    alignRight: "Rechts b\xFCndig",
    alignTop: "Oben b\xFCndig",
    alignVCenter: "Vertikal zentrieren",
    alignBottom: "Unten b\xFCndig",
    distributeX: "Waagerecht gleichm\xE4\xDFig verteilen",
    distributeY: "Senkrecht gleichm\xE4\xDFig verteilen",
    stepsLabel: "Schritte",
    viewStep: "Ansicht dieses Schritts (andere Elemente blass)",
    previewStop: "Vorschau beenden (Ausblenden)",
    previewNext: "N\xE4chster Schritt (Weiter)",
    timeline: "Zeitleiste",
    noAnim: "Keine Animation \u2014 Doppelklick legt eine an",
    stepRange: "Sichtbar in Schritten",
    fromTo: "von / bis (0 = Ende)",
    testShow: "\u25B6 Sendetest",
    testNext: "\u23ED",
    testOff: "\u25A0",
    testHint: "Vorlage auf dem Grafik-Node einblenden (Ebene \u201Eeditor-test\u201C)",
    testNextHint: "Weiter (n\xE4chster Schritt)",
    testOffHint: "Sendetest ausblenden",
    saveFirst: "Erst speichern, dann testen.",
    testFailed: "Sendetest fehlgeschlagen: {why}",
    scrub: "Wiedergabekopf: Zeitpunkt der Animation ansehen (loslassen = zur\xFCck)",
    actions: "Aktionen",
    actionPlay: "Aktion in der Vorschau abspielen",
    addAction: "\uFF0B Aktion",
    addEffect: "\uFF0B Effekt",
    fx_pulse: "Puls",
    fx_flash: "Blinken",
    fx_shake: "Wackeln",
    fx_bounce: "H\xFCpfen",
    kRaw: "Erweitert",
    rawField: "Erweiterte Eigenschaft (z. B. Mehrfachauswahl) \u2014 im Quelltext bearbeiten",
    check: "Pr\xFCfung",
    checkOk: "in Ordnung",
    thumbnail: "Vorschaubild",
    noThumb: "\u2013 keines \u2013",
    layoutNone: "Keine Zonen: Die stehende Grafik meldet kein Fenster (Element mit data-ograf-zone).",
    layoutHidden: "Grafik nicht auf Sendung",
    layoutHiddenHint: "Zuerst die Grafik einblenden, dann koppeln",
    layoutOn: "Fenster aktiv",
    layoutOff: "Fenster aus",
    layoutUnbind: "L\xF6sen",
    layoutBind: "Koppeln",
    kindPip: "Bild im Fenster (PIP)",
    kindWindow: "Fenster f\xFCr Paternoster",
    kindFollow: "Fenster folgt PIP-Slot (Klick-Vergr\xF6\xDFern bleibt im Mischer)",
    mixer: "Mischer",
    source: "Quelle",
    slot: "PIP-Slot",
    srcPst: "Preset (pst:1)",
    noMixer: "Kein Videomischer gefunden.",
    generated: "Erzeugt aus der Leinwand \u2014 nicht von Hand bearbeiten."
  },
  en: {
    pvTitle: "Preview with these values (not on air yet)",
    pvThumb: "Thumbnail of the template (without the values entered)",
    pvNone: "No preview: this template brings its own program and only runs in the graphics node.",
    noManifest: "Manifest (*.ograf.json) is missing or not valid JSON",
    saveHint: "Save (Ctrl+S)",
    title: "Template library",
    back: "\u2039 Back to on-air",
    openLib: "Edit templates",
    newTpl: "\uFF0B New",
    duplicate: "Duplicate",
    delete: "Delete",
    importBtn: "Import\u2026",
    exportBtn: "Export (ZIP)",
    search: "Search\u2026",
    rename: "Change ID\u2026",
    askRename: "New identifier (ID) for \u201C{id}\u201D",
    renameFailed: "Changing the ID failed: {why}",
    upload: "Upload\u2026",
    binaryInfo: "Binary file, {kb} KB",
    importSkipped: "Imported. Not taken over: {list}",
    importedMany: "{n} templates imported.",
    importEval: "Imported. Contains eval/new Function (e.g. Lottie expressions), which the security policy blocks \u2013 may not run: {list}",
    importSpx: "Imported. SPX templates run on their own timers (scrubbing is approximate); data from an SPX server is missing: {list}",
    noMatch: "No matches.",
    save: "Save",
    revert: "Discard",
    dirty: "\u25CF unsaved",
    saved: "Saved.",
    none: "No template selected.",
    empty: "No templates yet.",
    tabGeneral: "General",
    tabParams: "Parameters",
    tabSource: "Source",
    askName: "Name of the new template",
    askCopyName: "Name of the copy",
    askDelete: "Delete template \u201C{id}\u201D permanently?",
    valid: "valid",
    invalid: "faulty",
    errors: "Errors",
    warnings: "Notes",
    name: "Name",
    id: "Identifier (ID)",
    version: "Version",
    description: "Description",
    author: "Author",
    authorEmail: "E-mail",
    authorUrl: "Web",
    steps: "Steps (stepCount, \u22121 = dynamic)",
    realtime: "Real time (supportsRealTime)",
    nonRealtime: "Non-real time (supportsNonRealTime)",
    resolution: "Render resolution (0 = unspecified)",
    frameRate: "Frame rate (0 = unspecified)",
    addField: "\uFF0B Parameter",
    key: "Key",
    fieldTitle: "Label",
    kind: "Kind",
    def: "Default",
    choices: "Choices (comma-separated)",
    required: "Required",
    remove: "Remove",
    up: "Move up",
    down: "Move down",
    kText: "Text",
    kMulti: "Multi-line",
    kNumber: "Number",
    kBool: "Yes/No",
    kColor: "Colour",
    kChoice: "Choice",
    file: "File",
    addFile: "\uFF0B File",
    delFile: "Delete file",
    askFile: "File name (e.g. style.css)",
    importFailed: "Import failed: {why}",
    importExists: "Template \u201C{id}\u201D already exists. Import as \u201C{newId}\u201D?",
    loadFailed: "Loading failed",
    saveFailed: "Saving failed: {why}",
    leaveDirty: "Discard unsaved changes?",
    manifestBroken: "The manifest is not valid JSON \u2014 please repair it in the source tab.",
    tabCanvas: "Canvas",
    newDesigner: "\uFF0B Designer",
    kRect: "Shape",
    kImage: "Image",
    kZone: "Zone",
    undo: "Undo (Ctrl+Z)",
    redo: "Redo (Ctrl+Y)",
    previewHint: "Preview: animate in, hold briefly, animate out",
    snap: "Snap (Alt while dragging = off)",
    canvasEmpty: "No elements yet. Add one above.",
    noSelection: "Nothing selected. Click an element or choose one in the list.",
    rotation: "Rotation \xB0",
    opacity: "Opacity",
    align: "Align",
    content: "Content",
    insertParam: "Insert parameter",
    font: "Font",
    size: "Size / weight",
    color: "Colour",
    hAlign: "Alignment",
    lineHeight: "Line height / padding",
    background: "Background",
    fill: "Fill",
    radius: "Radius",
    stroke: "Border",
    strokeW: "Border width",
    fit: "Fit",
    noImages: "No images in the package \u2014 upload them in the Source tab.",
    zoneId: "Zone ID",
    zoneHint: "A zone is a window: the video mixer places a picture there (squeeze-back) or runs the paternoster.",
    animIn: "Animate in",
    animOut: "Animate out",
    animType: "Type",
    animMs: "Duration / delay ms",
    animEase: "Easing",
    anim_none: "none",
    anim_fade: "Fade",
    anim_fromLeft: "from left",
    anim_fromRight: "from right",
    anim_fromTop: "from top",
    anim_fromBottom: "from bottom",
    anim_scale: "Zoom",
    anim_wipe: "Wipe",
    fonts: "Fonts",
    autofit: "Shrink to fit / min.",
    groupCount: "{n} elements selected",
    alignLeft: "Align left",
    alignHCenter: "Centre horizontally",
    alignRight: "Align right",
    alignTop: "Align top",
    alignVCenter: "Centre vertically",
    alignBottom: "Align bottom",
    distributeX: "Distribute horizontally",
    distributeY: "Distribute vertically",
    stepsLabel: "Steps",
    viewStep: "View this step (other elements dimmed)",
    previewStop: "End preview (animate out)",
    previewNext: "Next step (continue)",
    timeline: "Timeline",
    noAnim: "No animation \u2014 double-click adds one",
    stepRange: "Visible in steps",
    fromTo: "from / to (0 = end)",
    testShow: "\u25B6 On-air test",
    testNext: "\u23ED",
    testOff: "\u25A0",
    testHint: "Show the template on the graphics node (layer \u201Ceditor-test\u201D)",
    testNextHint: "Continue (next step)",
    testOffHint: "Hide the on-air test",
    saveFirst: "Save first, then test.",
    testFailed: "On-air test failed: {why}",
    scrub: "Playhead: view the animation at a point in time (release = back)",
    actions: "Actions",
    actionPlay: "Play the action in the preview",
    addAction: "\uFF0B Action",
    addEffect: "\uFF0B Effect",
    fx_pulse: "Pulse",
    fx_flash: "Flash",
    fx_shake: "Shake",
    fx_bounce: "Bounce",
    kRaw: "Advanced",
    rawField: "Advanced property (e.g. multiple choice) \u2014 edit in the Source tab",
    check: "Check",
    checkOk: "all good",
    thumbnail: "Thumbnail",
    noThumb: "\u2013 none \u2013",
    layoutNone: "No zones: the graphic on air reports no window (element with data-ograf-zone).",
    layoutHidden: "graphic not on air",
    layoutHiddenHint: "Show the graphic first, then couple",
    layoutOn: "window active",
    layoutOff: "window off",
    layoutUnbind: "Release",
    layoutBind: "Couple",
    kindPip: "Picture in window (PIP)",
    kindWindow: "Window for paternoster",
    kindFollow: "Window follows PIP slot (click-to-enlarge stays in the mixer)",
    mixer: "Mixer",
    source: "Source",
    slot: "PIP slot",
    srcPst: "Preset (pst:1)",
    noMixer: "No video mixer found.",
    generated: "Generated from the canvas \u2014 do not edit by hand."
  }
};

// ui/modules/ograf-editor/canvas.ts
var L = (document.documentElement.lang || "de").startsWith("en") ? "en" : "de";
var tr = (k) => messages2[L][k] ?? messages2.de[k] ?? k;
var STYLE = `
:host { display: block; }
.cv { display: grid; grid-template-columns: 200px minmax(360px, 1fr) 280px; gap: 10px; align-items: start; }
.col { display: flex; flex-direction: column; gap: 6px; min-width: 0; }
.tools { display: flex; flex-wrap: wrap; gap: 4px; }
.vp { position: relative; width: 100%; background: repeating-conic-gradient(#2a2d31 0% 25%, #222529 0% 50%) 0 0 / 24px 24px; border: 1px solid var(--omp-border, #2e3338); overflow: hidden; outline: none; user-select: none; touch-action: none; }
.ov { position: absolute; left: 0; top: 0; width: 100%; height: 100%; pointer-events: none; }
.sel { position: absolute; border: 1px solid #00c8ff; box-sizing: border-box; }
.hd { position: absolute; width: 9px; height: 9px; margin: -5px 0 0 -5px; background: #fff; border: 1px solid #00c8ff; box-sizing: border-box; pointer-events: auto; }
.guide { position: absolute; background: #ff3b81; }
.tl { border: 1px solid var(--omp-border, #2e3338); border-radius: 0; padding: 4px; display: flex; flex-direction: column; gap: 2px; }
.tl .hd2 { display: flex; gap: 6px; align-items: center; }
.tl .row { display: grid; grid-template-columns: 110px 1fr; gap: 6px; align-items: center; }
.tl .nm { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; cursor: pointer; }
.tl .nm.on { color: #fff; background: var(--omp-info, #4285f4); border-radius: 0; padding: 0 3px; }
.tl .track { position: relative; height: 16px; background: var(--omp-bg-2, #1c1f22); border-radius: 0; }
.tl .bar { position: absolute; top: 2px; height: 12px; border-radius: 0; background: #4285f4; cursor: grab; box-sizing: border-box; min-width: 4px; }
.tl .bar.out { background: #d97706; }
.tl .bar .gr { position: absolute; right: 0; top: 0; width: 6px; height: 100%; cursor: ew-resize; background: rgba(255,255,255,.45); border-radius: 0; }
.tl .ruler { position: relative; height: 12px; color: var(--omp-text-dim, #9aa0a6); font-size: 10px; }
.layers { display: flex; flex-direction: column; border: 1px solid var(--omp-border, #2e3338); border-radius: 0; max-height: 360px; overflow: auto; }
.ly { display: flex; align-items: center; gap: 4px; padding: 3px 6px; cursor: pointer; border: 0; background: transparent; color: inherit; font: inherit; text-align: left; }
.ly.on { background: var(--omp-info, #4285f4); color: #fff; }
.ly .n { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pp { display: grid; grid-template-columns: 90px 1fr; gap: 4px 6px; align-items: center; }
.pp h4 { grid-column: 1 / -1; margin: 6px 0 0; font-size: 11px; color: var(--omp-text-dim, #9aa0a6); text-transform: uppercase; letter-spacing: .05em; }
.pp label { color: var(--omp-text-dim, #9aa0a6); }
.pp .two { display: flex; gap: 4px; }
button.s { cursor: pointer; font: inherit; padding: 3px 8px; border-radius: 0; border: 1px solid var(--omp-border, #3a3f45); background: var(--omp-surface-raised, #2f3339); color: inherit; }
button.s:disabled { opacity: .4; cursor: default; }
button.s.on { background: var(--omp-info, #4285f4); border-color: var(--omp-info, #4285f4); color: #fff; }
input, select, textarea { font: inherit; padding: 2px 5px; border-radius: 0; background: var(--omp-bg-2, #1c1f22); color: var(--omp-text, #e8eaed); border: 1px solid var(--omp-border, #2e3338); min-width: 0; width: 100%; box-sizing: border-box; }
input[type=color] { padding: 2px; height: 22px; width: 40px; flex: none; }
input[type=color]::-webkit-color-swatch-wrapper { padding: 0; }
textarea { min-height: 54px; resize: vertical; }
`;
var KIND_LABEL = {
  text: "kText",
  rect: "kRect",
  image: "kImage",
  zone: "kZone"
};
var CanvasEditor = class {
  el;
  #root;
  #host;
  #hist;
  #selIds = [];
  #vp;
  #ov;
  #side;
  #layers;
  #tools;
  #scale = 1;
  #handle = null;
  #guides = [];
  #drag = null;
  #marquee = null;
  #viewStep = 0;
  #pvStep = 0;
  #tl;
  #tlDir = "in";
  #tdrag = null;
  #preview = false;
  #ro;
  #snap = true;
  constructor(host2) {
    this.#host = host2;
    this.#hist = new History(host2.scene);
    this.el = document.createElement("div");
    this.#root = this.el.attachShadow({
      mode: "open"
    });
    this.#build();
    this.#ro = new ResizeObserver(() => this.#fit());
    this.#ro.observe(this.#vp);
    queueMicrotask(() => this.#redraw());
  }
  get scene() {
    return this.#hist.value;
  }
  /** Nach Änderungen außerhalb (neue Bilder/Schriften im Paket) Listen und Vorschau neu aufbauen. */
  refresh() {
    this.#redraw();
  }
  destroy() {
    cancelAnimationFrame(this.#moveRaf);
    this.#ro.disconnect();
    this.#handle?.destroy();
  }
  /** Szene von außen ersetzen (z. B. nach Verwerfen). */
  setScene(s) {
    this.#hist = new History(s);
    this.#pick(this.#selIds);
    this.#redraw();
  }
  // ── Aufbau ──
  #btn(label, onClick, title = "", cls = "", disabled = false) {
    const b = document.createElement("button");
    b.type = "button";
    b.disabled = disabled;
    b.className = `s ${cls}`.trim();
    b.textContent = label;
    b.title = title;
    b.addEventListener("click", onClick);
    return b;
  }
  #build() {
    const style = document.createElement("style");
    style.textContent = STYLE;
    const cv = document.createElement("div");
    cv.className = "cv";
    const left = document.createElement("div");
    left.className = "col";
    this.#tools = document.createElement("div");
    this.#tools.className = "tools";
    this.#layers = document.createElement("div");
    this.#layers.className = "layers";
    left.append(this.#tools, this.#layers);
    const mid = document.createElement("div");
    mid.className = "col";
    this.#vp = document.createElement("div");
    this.#vp.className = "vp";
    this.#vp.tabIndex = 0;
    this.#ov = document.createElement("div");
    this.#ov.className = "ov";
    this.#vp.append(this.#ov);
    this.#tl = document.createElement("div");
    this.#tl.className = "tl";
    mid.append(this.#vp, this.#tl);
    this.#side = document.createElement("div");
    this.#side.className = "col";
    cv.append(left, mid, this.#side);
    this.#root.append(style, cv);
    this.#vp.addEventListener("pointerdown", (e) => this.#down(e));
    this.#vp.addEventListener("pointermove", (e) => this.#move(e));
    this.#vp.addEventListener("pointerup", (e) => this.#up(e));
    this.#vp.addEventListener("pointercancel", (e) => this.#up(e));
    this.#vp.addEventListener("keydown", (e) => this.#key(e));
  }
  // ── Zeichnen ──
  #fit() {
    const s = this.scene;
    const w = this.#vp.clientWidth || 640;
    this.#scale = w / s.width;
    this.#vp.style.height = `${Math.round(s.height * this.#scale)}px`;
    this.#drawOverlay();
    if (this.#handle) this.#handle.stage.style.transform = `scale(${this.#scale})`;
  }
  #redraw() {
    this.#handle?.destroy();
    const s = this.scene;
    this.#scale = (this.#vp.clientWidth || 640) / s.width;
    this.#vp.style.height = `${Math.round(s.height * this.#scale)}px`;
    this.#handle = renderScene(this.#vp, s, this.#host.data(), {
      editor: !this.#preview,
      step: this.#viewStep,
      scale: () => this.#scale,
      resolveAsset: (f) => this.#host.assetUrl(f)
    });
    this.#vp.insertBefore(this.#handle.stage, this.#ov);
    this.#drawOverlay();
    this.#drawTimeline();
    this.#drawTools();
    this.#drawLayers();
    this.#drawProps();
  }
  /** Das einzelne gewählte Element (nur bei genau einer Auswahl). */
  #selected() {
    return this.#selIds.length === 1 ? this.scene.elements.find((e) => e.id === this.#selIds[0]) : void 0;
  }
  #pick(ids) {
    this.#selIds = ids.filter((id) => this.scene.elements.some((e) => e.id === id));
  }
  #drawOverlay() {
    this.#ov.innerHTML = "";
    if (this.#preview) return;
    const k = this.#scale;
    const single = this.#selected();
    for (const id of this.#selIds) {
      const e = this.scene.elements.find((x) => x.id === id);
      if (!e) continue;
      const sel = document.createElement("div");
      sel.className = "sel";
      sel.style.cssText = `left:${e.x * k}px;top:${e.y * k}px;width:${e.w * k}px;height:${e.h * k}px;transform:rotate(${e.rotation}deg)`;
      if (e === single) {
        for (const h of HANDLES) {
          const d = document.createElement("div");
          d.className = "hd";
          d.dataset.handle = h;
          d.style.cursor = `${h}-resize`;
          d.style.left = h.includes("w") ? "0" : h.includes("e") ? "100%" : "50%";
          d.style.top = h.includes("n") ? "0" : h.includes("s") ? "100%" : "50%";
          sel.append(d);
        }
        const rot = document.createElement("div");
        rot.className = "hd rot";
        rot.dataset.handle = "rot";
        rot.style.cssText = "left:50%;top:-22px;border-radius:50%;cursor:grab";
        const stem = document.createElement("div");
        stem.style.cssText = "position:absolute;left:50%;top:-17px;width:1px;height:17px;background:#00c8ff";
        sel.append(stem, rot);
      }
      this.#ov.append(sel);
    }
    if (this.#selIds.length > 1) {
      const bb = boundsOf(this.scene, this.#selIds);
      if (bb) {
        const g = document.createElement("div");
        g.className = "sel";
        g.style.cssText = `left:${bb.x * k}px;top:${bb.y * k}px;width:${bb.w * k}px;height:${bb.h * k}px;border-style:dashed`;
        this.#ov.append(g);
      }
    }
    if (this.#marquee) {
      const m = this.#marquee;
      const d = document.createElement("div");
      d.className = "sel";
      d.style.cssText = `left:${m.x * k}px;top:${m.y * k}px;width:${m.w * k}px;height:${m.h * k}px;background:rgba(0,200,255,.12)`;
      this.#ov.append(d);
    }
    for (const g of this.#guides) {
      const d = document.createElement("div");
      d.className = "guide";
      d.style.cssText = g.axis === "x" ? `left:${g.at * k}px;top:0;width:1px;height:100%` : `top:${g.at * k}px;left:0;height:1px;width:100%`;
      this.#ov.append(d);
    }
  }
  #drawTools() {
    const t3 = this.#tools;
    t3.innerHTML = "";
    if (this.#preview) {
      const n2 = this.scene.stepCount ?? 1;
      t3.append(this.#btn("\u25A0", () => void this.#togglePreview(), tr("previewStop"), "on"), this.#btn("\u23ED", () => void this.#pvNext(), tr("previewNext"), "", n2 < 2 || this.#pvStep >= n2 - 1), document.createTextNode(` ${this.#pvStep + 1}/${n2}`));
      return;
    }
    for (const k of KINDS) t3.append(this.#btn(`\uFF0B ${tr(KIND_LABEL[k])}`, () => this.#add(k)));
    const sel = this.#selIds.length > 0;
    t3.append(this.#btn("\u21B6", () => this.#undo(), tr("undo"), "", !this.#hist.canUndo), this.#btn("\u21B7", () => this.#redo(), tr("redo"), "", !this.#hist.canRedo), this.#btn("\u29C9", () => this.#dup(), tr("duplicate"), "", !sel), this.#btn("\u2715", () => this.#del(), tr("delete"), "", !sel), this.#btn("\u25B6", () => void this.#togglePreview(), tr("previewHint")), this.#btn("\u2317", () => {
      this.#snap = !this.#snap;
      this.#drawTools();
    }, tr("snap"), this.#snap ? "on" : ""));
    const n = this.scene.stepCount ?? 1;
    const row = document.createElement("div");
    row.style.cssText = "display:flex;gap:4px;align-items:center;flex-basis:100%";
    const lab = document.createElement("span");
    lab.textContent = tr("stepsLabel");
    const cnt = document.createElement("input");
    cnt.type = "number";
    cnt.min = "1";
    cnt.max = "20";
    cnt.value = String(n);
    cnt.style.width = "52px";
    cnt.addEventListener("change", () => this.#commit(setStepCount(this.scene, Number(cnt.value) || 1)));
    row.append(lab, cnt);
    if (n > 1) {
      for (let i = 0; i < n; i++) row.append(this.#btn(String(i + 1), () => {
        this.#viewStep = i;
        this.#redraw();
      }, tr("viewStep"), i === this.#viewStep ? "on" : ""));
    }
    t3.append(row);
  }
  #drawLayers() {
    const box = this.#layers;
    box.innerHTML = "";
    for (const e of [
      ...this.scene.elements
    ].reverse()) {
      const b = document.createElement("button");
      b.type = "button";
      b.className = `ly${this.#selIds.includes(e.id) ? " on" : ""}`;
      const icon = {
        text: "T",
        rect: "\u25AD",
        image: "\u{1F5BC}",
        zone: "\u2B1A"
      }[e.kind];
      const n = document.createElement("span");
      n.className = "n";
      n.textContent = `${icon} ${e.name}`;
      b.append(n);
      for (const [l, how, ttl] of [
        [
          "\u25B2",
          "up",
          tr("up")
        ],
        [
          "\u25BC",
          "down",
          tr("down")
        ]
      ]) {
        const m = document.createElement("span");
        m.textContent = l;
        m.title = ttl;
        m.style.padding = "0 3px";
        m.addEventListener("click", (ev) => {
          ev.stopPropagation();
          this.#commit(reorder(this.scene, e.id, how));
        });
        b.append(m);
      }
      b.addEventListener("click", (ev) => {
        this.#selIds = ev.shiftKey ? this.#selIds.includes(e.id) ? this.#selIds.filter((x) => x !== e.id) : [
          ...this.#selIds,
          e.id
        ] : [
          e.id
        ];
        this.#redraw();
      });
      box.append(b);
    }
    if (!this.scene.elements.length) box.append(document.createTextNode(tr("canvasEmpty")));
    this.#drawFonts();
    this.#drawActions();
    this.#drawCheck();
  }
  #chkBox;
  #drawCheck() {
    if (!this.#chkBox) {
      this.#chkBox = document.createElement("div");
      this.#chkBox.className = "col";
      (this.#actBox ?? this.#layers).after(this.#chkBox);
    }
    const box = this.#chkBox;
    box.innerHTML = "";
    const r = checkScene(this.scene, this.#host.files(), this.#host.params().map((p) => p.key));
    const h = document.createElement("div");
    h.textContent = `${tr("check")}: ${r.errors.length ? `${r.errors.length} ${tr("errors")}` : tr("checkOk")}${r.warnings.length ? ` \xB7 ${r.warnings.length} ${tr("warnings")}` : ""}`;
    h.style.cssText = `font-size:11px;color:${r.errors.length ? "#ff7b72" : "#3fb950"}`;
    box.append(h);
    for (const [list, color] of [
      [
        r.errors,
        "#ff7b72"
      ],
      [
        r.warnings,
        "#e3b341"
      ]
    ]) {
      for (const m of list) {
        const d = document.createElement("div");
        d.textContent = `\u2022 ${m}`;
        d.style.cssText = `font-size:11px;color:${color}`;
        box.append(d);
      }
    }
  }
  #actBox;
  #fontBox;
  #drawActions() {
    if (!this.#actBox) {
      this.#actBox = document.createElement("div");
      this.#actBox.className = "col";
      (this.#fontBox ?? this.#layers).after(this.#actBox);
    }
    const box = this.#actBox;
    box.innerHTML = "";
    const h = document.createElement("div");
    h.textContent = tr("actions");
    h.style.cssText = "color:var(--omp-text-dim,#9aa0a6);font-size:11px;text-transform:uppercase;letter-spacing:.05em";
    box.append(h);
    const acts = this.scene.actions ?? [];
    const names = this.scene.elements.filter((e) => e.kind !== "zone");
    const save = (next) => this.#commit(setActions(this.scene, next));
    acts.forEach((a, ai) => {
      const card = document.createElement("div");
      card.style.cssText = "border:1px solid var(--omp-border,#2e3338);border-radius:0;padding:4px;display:flex;flex-direction:column;gap:3px";
      const top = document.createElement("div");
      top.style.cssText = "display:flex;gap:4px";
      const nm = document.createElement("input");
      nm.value = a.name;
      nm.title = `ID: ${a.id}`;
      nm.addEventListener("change", () => save(acts.map((x, i) => i === ai ? {
        ...x,
        name: nm.value || x.id
      } : x)));
      top.append(nm, this.#btn("\u25B6", () => void this.#handle?.action(a.id), tr("actionPlay")), this.#btn("\u2715", () => save(acts.filter((_, i) => i !== ai)), tr("remove")));
      card.append(top);
      a.effects.forEach((fx, fi) => {
        const row = document.createElement("div");
        row.style.cssText = "display:grid;grid-template-columns:1fr 78px 50px auto;gap:3px";
        const set = (p) => save(acts.map((x, i) => i === ai ? {
          ...x,
          effects: x.effects.map((f, j) => j === fi ? {
            ...f,
            ...p
          } : f)
        } : x));
        const tgt = document.createElement("select");
        for (const e of names) {
          const o = document.createElement("option");
          o.value = e.id;
          o.textContent = e.name;
          tgt.append(o);
        }
        tgt.value = fx.target;
        tgt.addEventListener("change", () => set({
          target: tgt.value
        }));
        const typ = document.createElement("select");
        for (const t3 of EFFECT_TYPES) {
          const o = document.createElement("option");
          o.value = t3;
          o.textContent = tr(`fx_${t3}`);
          typ.append(o);
        }
        typ.value = fx.type;
        typ.addEventListener("change", () => set({
          type: typ.value
        }));
        const ms = document.createElement("input");
        ms.type = "number";
        ms.value = String(fx.ms);
        ms.title = tr("animMs");
        ms.addEventListener("change", () => set({
          ms: Math.max(50, Number(ms.value) || 600)
        }));
        row.append(tgt, typ, ms, this.#btn("\u2715", () => save(acts.map((x, i) => i === ai ? {
          ...x,
          effects: x.effects.filter((_, j) => j !== fi)
        } : x)), tr("remove")));
        card.append(row);
      });
      card.append(this.#btn(tr("addEffect"), () => {
        const first = names[0];
        if (first) save(acts.map((x, i) => i === ai ? {
          ...x,
          effects: [
            ...x.effects,
            {
              target: first.id,
              type: "pulse",
              ms: 600,
              delay: 0
            }
          ]
        } : x));
      }));
      box.append(card);
    });
    box.append(this.#btn(tr("addAction"), () => save([
      ...acts,
      newAction(this.scene)
    ])));
  }
  #drawFonts() {
    if (!this.#fontBox) {
      this.#fontBox = document.createElement("div");
      this.#fontBox.className = "col";
      this.#layers.after(this.#fontBox);
    }
    const box = this.#fontBox;
    box.innerHTML = "";
    const files = this.#host.fonts();
    if (!files.length) return;
    const h = document.createElement("div");
    h.textContent = tr("fonts");
    h.style.cssText = "color:var(--omp-text-dim,#9aa0a6);font-size:11px;text-transform:uppercase;letter-spacing:.05em";
    box.append(h);
    for (const f of files) {
      const used = (this.scene.fonts ?? []).find((x) => x.file === f);
      const row = document.createElement("label");
      row.style.cssText = "display:flex;gap:6px;align-items:center";
      const cb = document.createElement("input");
      cb.type = "checkbox";
      cb.style.width = "auto";
      cb.checked = !!used;
      cb.addEventListener("change", () => {
        const fonts = (this.scene.fonts ?? []).filter((x) => x.file !== f);
        if (cb.checked) fonts.push({
          family: f.replace(/\.[^.]+$/, "").replace(/[^A-Za-z0-9 _-]/g, " ").trim() || "Schrift",
          file: f
        });
        this.#commit({
          ...this.scene,
          fonts
        });
      });
      row.append(cb, document.createTextNode(used ? `${f} \u2192 \u201E${used.family}\u201C` : f));
      box.append(row);
    }
  }
  // ── Eigenschaften ──
  #drawProps() {
    const side = this.#side;
    side.innerHTML = "";
    const e = this.#selected();
    if (this.#selIds.length > 1) {
      this.#drawGroupProps(side);
      return;
    }
    if (!e) {
      side.append(document.createTextNode(tr("noSelection")));
      return;
    }
    const pp = document.createElement("div");
    pp.className = "pp";
    const head = (t3) => {
      const h = document.createElement("h4");
      h.textContent = t3;
      pp.append(h);
    };
    const row = (label, ...els) => {
      const l = document.createElement("label");
      l.textContent = label;
      const w = document.createElement("div");
      w.className = els.length > 1 ? "two" : "";
      w.append(...els);
      pp.append(l, w);
    };
    const patch = (p, live = false) => {
      if (live) this.#live(updateElement(this.scene, e.id, p));
      else this.#commit(updateElement(this.scene, e.id, p));
    };
    const text = (v, on) => {
      const i = document.createElement("input");
      i.value = v;
      i.addEventListener("change", () => on(i.value));
      return i;
    };
    const number = (v, on, step = 1) => {
      const i = document.createElement("input");
      i.type = "number";
      i.step = String(step);
      i.value = String(Math.round(v * 100) / 100);
      i.addEventListener("change", () => {
        const n = Number(i.value);
        if (Number.isFinite(n)) on(n);
      });
      return i;
    };
    const select = (v, opts, on) => {
      const s = document.createElement("select");
      for (const [val, label] of opts) {
        const o = document.createElement("option");
        o.value = val;
        o.textContent = label;
        s.append(o);
      }
      s.value = v;
      s.addEventListener("change", () => on(s.value));
      return s;
    };
    const color = (v, on) => {
      const c = document.createElement("input");
      c.type = "color";
      c.value = swatchColor(v, this.#host.params());
      c.addEventListener("change", () => on(c.value));
      const t3 = text(v ?? "", on);
      t3.placeholder = "#rrggbb / {{farbe}}";
      return [
        c,
        t3
      ];
    };
    head(tr(KIND_LABEL[e.kind]));
    row(tr("name"), text(e.name, (s) => patch({
      name: s
    })));
    row("X / Y", number(e.x, (n) => patch({
      x: Math.round(n)
    })), number(e.y, (n) => patch({
      y: Math.round(n)
    })));
    row("B / H", number(e.w, (n) => patch({
      w: Math.round(n)
    })), number(e.h, (n) => patch({
      h: Math.round(n)
    })));
    row(tr("rotation"), number(e.rotation, (n) => patch({
      rotation: n
    })));
    row(tr("opacity"), number(e.opacity, (n) => patch({
      opacity: n
    }), 0.05));
    const al = (how, l) => this.#btn(l, () => this.#commit(alignToScene(this.scene, e.id, how)));
    row(tr("align"), al("left", "\u21E4"), al("hcenter", "\u2194"), al("right", "\u21E5"));
    row("", al("top", "\u2912"), al("vcenter", "\u2195"), al("bottom", "\u2913"));
    if (e.kind === "text") {
      head(tr("kText"));
      const ta = document.createElement("textarea");
      ta.value = e.text ?? "";
      ta.addEventListener("change", () => patch({
        text: ta.value
      }));
      row(tr("content"), ta);
      const keys = this.#host.params().map((p) => p.key);
      if (keys.length) {
        row(tr("insertParam"), select("", [
          [
            "",
            "\u2026"
          ],
          ...keys.map((k) => [
            k,
            k
          ])
        ], (k) => {
          if (k) patch({
            text: `${e.text ?? ""}{{${k}}}`
          });
        }));
      }
      const own = (this.scene.fonts ?? []).map((f) => [
        `"${f.family}", system-ui, sans-serif`,
        f.family
      ]);
      row(tr("font"), select(e.font ?? "", [
        [
          "system-ui, sans-serif",
          "Sans"
        ],
        [
          "Georgia, serif",
          "Serif"
        ],
        [
          "ui-monospace, monospace",
          "Mono"
        ],
        [
          "Impact, sans-serif",
          "Impact"
        ],
        ...own
      ], (s) => patch({
        font: s
      })));
      row(tr("size"), number(e.size ?? 40, (n) => patch({
        size: n
      })), number(e.weight ?? 400, (n) => patch({
        weight: n
      }), 100));
      row(tr("color"), ...color(e.color, (s) => patch({
        color: s
      })));
      row(tr("hAlign"), select(e.align ?? "left", [
        [
          "left",
          "\u25C0"
        ],
        [
          "center",
          "\u25C6"
        ],
        [
          "right",
          "\u25B6"
        ]
      ], (s) => patch({
        align: s
      })), select(e.valign ?? "top", [
        [
          "top",
          "\u25B2"
        ],
        [
          "middle",
          "\u25C6"
        ],
        [
          "bottom",
          "\u25BC"
        ]
      ], (s) => patch({
        valign: s
      })));
      row(tr("lineHeight"), number(e.lineHeight ?? 1.2, (n) => patch({
        lineHeight: n
      }), 0.1), number(e.padding ?? 0, (n) => patch({
        padding: n
      })));
      row(tr("background"), ...color(e.bg, (s) => patch({
        bg: s
      })));
      const af = document.createElement("input");
      af.type = "checkbox";
      af.style.width = "auto";
      af.checked = !!e.autofit;
      af.addEventListener("change", () => patch({
        autofit: af.checked
      }));
      row(tr("autofit"), af, number(e.minSize ?? 12, (n) => patch({
        minSize: Math.max(4, n)
      })));
    } else if (e.kind === "rect") {
      head(tr("kRect"));
      row(tr("fill"), ...color(e.fill, (s) => patch({
        fill: s
      })));
      row(tr("radius"), number(e.radius ?? 0, (n) => patch({
        radius: n
      })));
      row(tr("stroke"), ...color(e.stroke, (s) => patch({
        stroke: s
      })));
      row(tr("strokeW"), number(e.strokeW ?? 0, (n) => patch({
        strokeW: n
      })));
    } else if (e.kind === "image") {
      head(tr("kImage"));
      const imgs = this.#host.images();
      row(tr("file"), select(e.file ?? "", [
        [
          "",
          "\u2013"
        ],
        ...imgs.map((f) => [
          f,
          f
        ])
      ], (s) => patch({
        file: s
      })));
      row(tr("fit"), select(e.fit ?? "contain", [
        [
          "contain",
          "contain"
        ],
        [
          "cover",
          "cover"
        ],
        [
          "fill",
          "fill"
        ]
      ], (s) => patch({
        fit: s
      })));
      row(tr("radius"), number(e.radius ?? 0, (n) => patch({
        radius: n
      })));
      if (!imgs.length) pp.append(document.createTextNode(tr("noImages")));
    } else {
      head(tr("kZone"));
      row(tr("zoneId"), text(e.zone ?? "", (s) => patch({
        zone: s.replace(/[^A-Za-z0-9_-]/g, "") || "zone"
      })));
      pp.append(document.createTextNode(tr("zoneHint")));
    }
    if ((this.scene.stepCount ?? 1) > 1) {
      head(tr("stepRange"));
      row(tr("fromTo"), number((e.from ?? 0) + 1, (n) => patch({
        from: Math.max(0, Math.round(n) - 1)
      })), number(e.to ?? -1, (n) => patch({
        to: n <= 0 ? -1 : Math.round(n) - 1
      })));
    }
    if (e.kind !== "zone") {
      for (const dir of [
        "in",
        "out"
      ]) {
        head(dir === "in" ? tr("animIn") : tr("animOut"));
        const a = e.anim?.[dir] ?? {
          type: "none",
          ms: 300,
          delay: 0,
          ease: "ease-out"
        };
        const set = (p) => patch({
          anim: {
            ...e.anim,
            [dir]: {
              ...a,
              ...p
            }
          }
        });
        row(tr("animType"), select(a.type, ANIM_TYPES.map((t3) => [
          t3,
          tr(`anim_${t3}`)
        ]), (s) => set({
          type: s
        })));
        row(tr("animMs"), number(a.ms, (n) => set({
          ms: Math.max(0, n)
        }), 50), number(a.delay, (n) => set({
          delay: Math.max(0, n)
        }), 50));
        row(tr("animEase"), select(a.ease, [
          [
            "linear",
            "linear"
          ],
          [
            "ease-out",
            "ease-out"
          ],
          [
            "ease-in",
            "ease-in"
          ],
          [
            "ease-in-out",
            "ease-in-out"
          ]
        ], (s) => set({
          ease: s
        })));
      }
    }
    side.append(pp);
  }
  #drawGroupProps(side) {
    const info = document.createElement("div");
    info.textContent = tr("groupCount").replace("{n}", String(this.#selIds.length));
    const bar = document.createElement("div");
    bar.className = "tools";
    const al = (how, l, ttl) => this.#btn(l, () => this.#commit(alignGroup(this.scene, this.#selIds, how)), ttl);
    bar.append(al("left", "\u21E4", tr("alignLeft")), al("hcenter", "\u2194", tr("alignHCenter")), al("right", "\u21E5", tr("alignRight")), al("top", "\u2912", tr("alignTop")), al("vcenter", "\u2195", tr("alignVCenter")), al("bottom", "\u2913", tr("alignBottom")));
    const dist = document.createElement("div");
    dist.className = "tools";
    dist.append(this.#btn("\u21F9", () => this.#commit(distribute(this.scene, this.#selIds, "x")), tr("distributeX")), this.#btn("\u21F3", () => this.#commit(distribute(this.scene, this.#selIds, "y")), tr("distributeY")));
    side.append(info, bar, dist);
  }
  // ── Änderungen ──
  /** Änderung ohne Verlaufseintrag (während des Ziehens). */
  #live(s) {
    this.#hist.replaceCurrent(s);
    this.#host.onChange(s);
    this.#redrawStage();
  }
  #redrawStage() {
    this.#handle?.destroy();
    this.#handle = renderScene(this.#vp, this.scene, this.#host.data(), {
      editor: !this.#preview,
      step: this.#viewStep,
      scale: () => this.#scale,
      resolveAsset: (f) => this.#host.assetUrl(f)
    });
    this.#drawTimeline();
    this.#vp.insertBefore(this.#handle.stage, this.#ov);
    this.#drawOverlay();
  }
  #commit(s) {
    if (s === this.scene) return;
    this.#hist.push(s);
    this.#host.onChange(s);
    this.#redraw();
  }
  #add(kind) {
    const e = newElement(kind, this.scene);
    this.#selIds = [
      e.id
    ];
    this.#commit(addElement(this.scene, e));
    this.#vp.focus();
  }
  #del() {
    if (!this.#selIds.length) return;
    const ids = this.#selIds;
    this.#selIds = [];
    this.#commit(removeElements(this.scene, ids));
  }
  #dup() {
    if (!this.#selIds.length) return;
    const r = duplicateMany(this.scene, this.#selIds);
    this.#selIds = r.ids;
    this.#commit(r.scene);
  }
  #undo() {
    if (!this.#hist.canUndo) return;
    this.#hist.undo();
    this.#host.onChange(this.scene);
    this.#pick(this.#selIds);
    this.#redraw();
  }
  #redo() {
    if (!this.#hist.canRedo) return;
    this.#hist.redo();
    this.#host.onChange(this.scene);
    this.#pick(this.#selIds);
    this.#redraw();
  }
  async #togglePreview() {
    if (!this.#preview) {
      this.#preview = true;
      this.#pvStep = 0;
      this.#redraw();
      await this.#handle?.ready;
      await this.#handle?.play(0);
      return;
    }
    const h = this.#handle;
    this.#preview = false;
    this.#drawTools();
    await h?.stop();
    this.#redraw();
  }
  async #pvNext() {
    const n = this.scene.stepCount ?? 1;
    this.#pvStep = Math.min(n - 1, this.#pvStep + 1);
    this.#drawTools();
    await this.#handle?.goto(this.#pvStep);
  }
  // ── Zeitleiste ──
  #drawTimeline() {
    const box = this.#tl;
    box.innerHTML = "";
    const s = this.scene;
    const dir = this.#tlDir;
    const end2 = timelineEnd(s, dir);
    const head = document.createElement("div");
    head.className = "hd2";
    head.append(this.#btn(tr("animIn"), () => {
      this.#tlDir = "in";
      this.#drawTimeline();
    }, "", dir === "in" ? "on" : ""), this.#btn(tr("animOut"), () => {
      this.#tlDir = "out";
      this.#drawTimeline();
    }, "", dir === "out" ? "on" : ""), document.createTextNode(`${tr("timeline")} \xB7 ${end2} ms`));
    const scrub = document.createElement("input");
    scrub.type = "range";
    scrub.min = "0";
    scrub.max = String(end2);
    scrub.step = "10";
    scrub.value = "0";
    scrub.title = tr("scrub");
    scrub.style.cssText = "flex:1;min-width:120px;padding:0";
    scrub.addEventListener("input", () => this.#handle?.scrub(dir, Number(scrub.value)));
    scrub.addEventListener("change", () => {
      scrub.value = "0";
      this.#redrawStage();
    });
    head.append(scrub);
    box.append(head);
    const ruler = document.createElement("div");
    ruler.className = "row";
    const rp = document.createElement("div");
    const rt = document.createElement("div");
    rt.className = "ruler";
    for (let t3 = 0; t3 <= end2; t3 += end2 / 4) {
      const m = document.createElement("span");
      m.style.cssText = `position:absolute;left:${t3 / end2 * 100}%;transform:translateX(${t3 === end2 ? "-100%" : "0"})`;
      m.textContent = `${Math.round(t3)}`;
      rt.append(m);
    }
    ruler.append(rp, rt);
    box.append(ruler);
    for (const e of [
      ...s.elements
    ].reverse()) {
      if (e.kind === "zone") continue;
      const a = e.anim?.[dir];
      const row = document.createElement("div");
      row.className = "row";
      const nm = document.createElement("div");
      nm.className = `nm${this.#selIds.includes(e.id) ? " on" : ""}`;
      nm.textContent = e.name;
      nm.title = e.name;
      nm.addEventListener("click", () => {
        this.#selIds = [
          e.id
        ];
        this.#redraw();
      });
      const track = document.createElement("div");
      track.className = "track";
      if (a && a.type !== "none") {
        const bar = document.createElement("div");
        bar.className = `bar ${dir}`;
        bar.style.left = `${a.delay / end2 * 100}%`;
        bar.style.width = `${Math.max(1, a.ms / end2 * 100)}%`;
        bar.title = `${tr(`anim_${a.type}`)} \xB7 ${a.delay} + ${a.ms} ms`;
        const grip = document.createElement("div");
        grip.className = "gr";
        bar.append(grip);
        bar.addEventListener("pointerdown", (ev) => {
          ev.preventDefault();
          this.#tdrag = {
            id: e.id,
            mode: ev.target === grip ? "size" : "move",
            sx: ev.clientX,
            base: this.scene,
            end: end2,
            w: track.clientWidth || 1,
            changed: false
          };
          this.#selIds = [
            e.id
          ];
          bar.setPointerCapture(ev.pointerId);
        });
        bar.addEventListener("pointermove", (ev) => this.#tlMove(ev));
        bar.addEventListener("pointerup", () => this.#tlUp());
        bar.addEventListener("pointercancel", () => this.#tlUp());
        track.append(bar);
      } else {
        track.title = tr("noAnim");
        track.style.opacity = ".5";
        track.addEventListener("dblclick", () => this.#commit(setTiming(this.scene, e.id, dir, {
          ms: 400
        })));
      }
      row.append(nm, track);
      box.append(row);
    }
  }
  #tlMove(ev) {
    const d = this.#tdrag;
    if (!d) return;
    const dms = (ev.clientX - d.sx) / d.w * d.end;
    d.changed = d.changed || Math.abs(ev.clientX - d.sx) > 1;
    const dir = this.#tlDir;
    const cur = d.base.elements.find((e) => e.id === d.id)?.anim?.[dir];
    if (!cur) return;
    const next = d.mode === "move" ? setTiming(d.base, d.id, dir, {
      delay: cur.delay + dms
    }) : setTiming(d.base, d.id, dir, {
      ms: cur.ms + dms
    });
    this.#hist.replaceCurrent(next);
    this.#host.onChange(next);
    this.#drawTimeline();
  }
  #tlUp() {
    const d = this.#tdrag;
    this.#tdrag = null;
    if (!d) return;
    if (d.changed) {
      const final = this.scene;
      this.#hist.replaceCurrent(d.base);
      this.#hist.push(final);
      this.#host.onChange(final);
    }
    this.#redraw();
  }
  // ── Zeigereingaben ──
  #toScene(ev) {
    const r = this.#vp.getBoundingClientRect();
    return {
      x: (ev.clientX - r.left) / this.#scale,
      y: (ev.clientY - r.top) / this.#scale
    };
  }
  #down(ev) {
    if (this.#preview || ev.button !== 0) return;
    this.#vp.focus();
    const target = ev.target;
    const h = target.dataset?.handle;
    const p = this.#toScene(ev);
    let id = this.#selIds[0] ?? "";
    let mode = "move";
    if (h && this.#selected()) mode = h;
    else {
      const hit = hitTest(this.scene, p.x, p.y) ?? "";
      if (hit && ev.shiftKey) {
        this.#selIds = this.#selIds.includes(hit) ? this.#selIds.filter((x) => x !== hit) : [
          ...this.#selIds,
          hit
        ];
        id = hit;
      } else if (hit) {
        if (!this.#selIds.includes(hit)) this.#selIds = [
          hit
        ];
        id = hit;
      } else {
        if (!ev.shiftKey) this.#selIds = [];
        mode = "marquee";
        id = "";
      }
    }
    this.#drag = {
      mode,
      sx: ev.clientX,
      sy: ev.clientY,
      base: this.scene,
      id,
      changed: false,
      add: ev.shiftKey
    };
    try {
      this.#vp.setPointerCapture(ev.pointerId);
    } catch {
    }
    this.#drawOverlay();
    this.#drawLayers();
    this.#drawProps();
    this.#drawTools();
  }
  /** Zeigerbewegungen kommen öfter als Bilder: nur die letzte je Bild anwenden (jede zeichnet die ganze Szene neu). */
  #moveEv = null;
  #moveRaf = 0;
  #move(ev) {
    if (!this.#drag) return;
    this.#moveEv = ev;
    this.#moveRaf ||= requestAnimationFrame(() => this.#flushMove());
  }
  #flushMove() {
    cancelAnimationFrame(this.#moveRaf);
    this.#moveRaf = 0;
    const ev = this.#moveEv;
    this.#moveEv = null;
    if (ev) this.#applyMove(ev);
  }
  #applyMove(ev) {
    const d = this.#drag;
    if (!d) return;
    const dx = (ev.clientX - d.sx) / this.#scale;
    const dy = (ev.clientY - d.sy) / this.#scale;
    d.changed = d.changed || Math.abs(dx) + Math.abs(dy) > 0.5;
    if (d.mode === "marquee") {
      const p0 = {
        x: (d.sx - this.#vp.getBoundingClientRect().left) / this.#scale,
        y: (d.sy - this.#vp.getBoundingClientRect().top) / this.#scale
      };
      this.#marquee = {
        x: Math.min(p0.x, p0.x + dx),
        y: Math.min(p0.y, p0.y + dy),
        w: Math.abs(dx),
        h: Math.abs(dy)
      };
      this.#drawOverlay();
      return;
    }
    if (d.mode === "move") {
      const ids = this.#selIds;
      const bb = boundsOf(d.base, ids);
      if (!bb) return;
      let box = {
        ...bb,
        x: bb.x + dx,
        y: bb.y + dy
      };
      this.#guides = [];
      if (this.#snap && !ev.altKey) {
        const sn = snapBox(box, d.base, ids, 8 / this.#scale);
        box = sn.box;
        this.#guides = sn.guides;
      }
      const mx = Math.round(box.x - bb.x), my = Math.round(box.y - bb.y);
      this.#hist.replaceCurrent(moveElements(d.base, ids, mx, my));
    } else {
      const base = d.base.elements.find((e) => e.id === d.id);
      if (!base) return;
      if (d.mode === "rot") {
        const p = this.#toScene(ev);
        this.#hist.replaceCurrent(updateElement(d.base, d.id, {
          rotation: angleFor(base, p.x, p.y, ev.shiftKey)
        }));
      } else {
        const b0 = {
          x: base.x,
          y: base.y,
          w: base.w,
          h: base.h
        };
        const box = base.rotation ? resizeRotated(b0, base.rotation, d.mode, dx, dy, ev.shiftKey) : resizeBox(b0, d.mode, dx, dy, ev.shiftKey);
        this.#hist.replaceCurrent(updateElement(d.base, d.id, box));
      }
    }
    this.#host.onChange(this.scene);
    this.#redrawStage();
  }
  #up(_ev) {
    this.#flushMove();
    const d = this.#drag;
    this.#drag = null;
    this.#guides = [];
    const m = this.#marquee;
    this.#marquee = null;
    if (!d) return;
    if (d.mode === "marquee") {
      if (m && (m.w > 3 || m.h > 3)) {
        const inside = elementsInRect(this.scene, m);
        this.#selIds = d.add ? [
          .../* @__PURE__ */ new Set([
            ...this.#selIds,
            ...inside
          ])
        ] : inside;
      }
      this.#redraw();
      return;
    }
    if (d.changed) {
      const final = this.scene;
      this.#hist.replaceCurrent(d.base);
      this.#hist.push(final);
      this.#host.onChange(final);
    }
    this.#redraw();
  }
  #key(ev) {
    const mod = ev.ctrlKey || ev.metaKey;
    if (this.#preview) {
      if (ev.key === "Escape") void this.#togglePreview();
      return;
    }
    if (this.#drag) return;
    if (mod && ev.key.toLowerCase() === "z") {
      ev.preventDefault();
      if (ev.shiftKey) this.#redo();
      else this.#undo();
    } else if (mod && ev.key.toLowerCase() === "y") {
      ev.preventDefault();
      this.#redo();
    } else if (mod && ev.key.toLowerCase() === "d") {
      ev.preventDefault();
      this.#dup();
    } else if (ev.key === "Delete" || ev.key === "Backspace") {
      ev.preventDefault();
      this.#del();
    } else if (mod && ev.key.toLowerCase() === "a") {
      ev.preventDefault();
      this.#selIds = this.scene.elements.map((e) => e.id);
      this.#redraw();
    } else if (this.#selIds.length && ev.key.startsWith("Arrow")) {
      ev.preventDefault();
      const n = ev.shiftKey ? 10 : 1;
      const [dx, dy] = {
        ArrowLeft: [
          -n,
          0
        ],
        ArrowRight: [
          n,
          0
        ],
        ArrowUp: [
          0,
          -n
        ],
        ArrowDown: [
          0,
          n
        ]
      }[ev.key] ?? [
        0,
        0
      ];
      this.#commit(moveElements(this.scene, this.#selIds, dx, dy));
    }
  }
};

// ui/kit/visible-interval.ts
function visibleInterval(fn, ms, hidden = () => globalThis.document?.hidden === true) {
  let last = Date.now();
  return setInterval(() => {
    if (hidden() || Date.now() - last < ms - 50) return;
    last = Date.now();
    fn();
  }, Math.min(ms, 1e3));
}

// ui/modules/ograf-editor/layout-panel.ts
var L2 = (document.documentElement.lang || "de").startsWith("en") ? "en" : "de";
var tr2 = (k, p) => {
  let s = messages2[L2][k] ?? messages2.de[k] ?? k;
  for (const [a, b] of Object.entries(p ?? {})) s = s.split(`{${a}}`).join(b);
  return s;
};
function auth() {
  try {
    const t3 = localStorage.getItem("omp-auth-token");
    return t3 ? {
      Authorization: `Bearer ${t3}`
    } : {};
  } catch {
    return {};
  }
}
async function get(path) {
  try {
    const r = await fetch(`/api/v1/${path}`, {
      headers: auth()
    });
    return r.ok ? await r.json() : null;
  } catch {
    return null;
  }
}
var STYLE2 = `
:host { display: block; font-size: 11px; }
* { box-sizing: border-box; }
.zone { border: 1px solid var(--omp-border, #2e3338); border-radius: 0; padding: 6px; margin-bottom: 6px; display: flex; flex-direction: column; gap: 4px; }
.zone h4 { margin: 0; font-size: 12px; }
.row { display: grid; grid-template-columns: 80px 1fr; gap: 4px; align-items: center; }
.row label { color: var(--omp-text-dim, #9aa0a6); }
select, input { width: 100%; font: inherit; padding: 2px 4px; border-radius: 0; background: var(--omp-bg-2, #1c1f22); color: var(--omp-text, #e8eaed); border: 1px solid var(--omp-border, #2e3338); }
button { cursor: pointer; font: inherit; padding: 3px 10px; border-radius: 0; border: 1px solid var(--omp-border, #3a3f45); background: var(--omp-surface-raised, #2f3339); color: inherit; }
button.primary { background: var(--omp-info, #4285f4); border-color: var(--omp-info, #4285f4); color: #fff; }
.ok { color: #3fb950; } .bad { color: #ff7b72; } .dim { color: var(--omp-text-dim, #9aa0a6); }
`;
var OmpOgrafLayout = class extends HTMLElement {
  #nodeId = "";
  #timer = 0;
  #mixers = [];
  #sources = /* @__PURE__ */ new Map();
  /** Auswahl je Zone, bleibt über das Neuzeichnen erhalten. */
  #draft = /* @__PURE__ */ new Map();
  #busy = false;
  #last = "";
  #layers = [];
  /** Deklarierte Zonen je Vorlage (aus dem Manifest). */
  #declared = /* @__PURE__ */ new Map();
  connectedCallback() {
    this.#nodeId = this.getAttribute("node-id") ?? "";
    this.attachShadow({
      mode: "open"
    });
    void this.#tick();
    this.#timer = visibleInterval(() => void this.#tick(), 2e3);
  }
  disconnectedCallback() {
    window.clearInterval(this.#timer);
  }
  async #call(method, body) {
    const r = await fetch(`/api/v1/nodes/${this.#nodeId}/methods/${method}`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        ...auth()
      },
      body: JSON.stringify(body)
    });
    if (r.ok) return null;
    try {
      const j = await r.json();
      return String(j.error ?? j.message ?? r.status);
    } catch {
      return String(r.status);
    }
  }
  async #loadMixers() {
    const inst = await get("instances");
    const nodes = await get("nodes");
    if (!nodes) return;
    const labels = new Map(nodes.map((n) => [
      n.label,
      n.id
    ]));
    const mixers = (inst ?? []).filter((i) => i.type === "omp-video-mixer-me" && labels.has(i.label)).map((i) => ({
      nodeId: labels.get(i.label),
      label: i.label
    }));
    this.#mixers = mixers;
  }
  async #loadSources(m) {
    const v = await get(`nodes/${m.nodeId}/params/crosspoint.inputs`);
    const list = (v?.value ?? []).filter((e) => e.senderId && !/lowres/i.test(e.label)).map((e) => ({
      senderId: e.senderId,
      label: e.label
    }));
    this.#sources.set(m.label, [
      {
        senderId: "pst:1",
        label: tr2("srcPst")
      },
      ...list
    ]);
  }
  async #tick() {
    if (this.#busy || !this.isConnected) return;
    this.#busy = true;
    try {
      const zones = (await get(`nodes/${this.#nodeId}/params/zones`))?.value ?? {};
      const bindings = (await get(`nodes/${this.#nodeId}/params/layout`))?.value ?? [];
      this.#layers = (await get(`nodes/${this.#nodeId}/params/layers`))?.value ?? [];
      this.#declared = new Map(((await get(`nodes/${this.#nodeId}/params/templates`))?.value ?? []).map((t3) => [
        t3.id,
        t3.zones ?? []
      ]));
      if (!this.#mixers.length) await this.#loadMixers();
      const sig = JSON.stringify([
        zones,
        bindings,
        this.#layers
      ]);
      if (sig === this.#last && this.shadowRoot?.querySelector("select:focus,input:focus")) return;
      for (const m of this.#mixers) if (!this.#sources.has(m.label)) await this.#loadSources(m);
      this.#last = sig;
      this.#render(zones, bindings);
    } finally {
      this.#busy = false;
    }
  }
  #el(tag, cls, text) {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== void 0) e.textContent = text;
    return e;
  }
  #select(options, value, on) {
    const s = this.#el("select");
    for (const [v, l] of options) {
      const o = this.#el("option", "", l);
      o.value = v;
      s.append(o);
    }
    s.value = value;
    s.addEventListener("change", () => on(s.value));
    return s;
  }
  #render(zones, bindings) {
    const root = this.shadowRoot;
    if (root.querySelector("select:focus,input:focus")) return;
    root.innerHTML = "";
    const style = this.#el("style");
    style.textContent = STYLE2;
    root.append(style);
    const tplOf = (layer) => this.#layers.find((l) => l.id === layer)?.templateId ?? "";
    const keys = /* @__PURE__ */ new Map();
    for (const [layer, zs] of Object.entries(zones)) for (const z of zs) keys.set(`${layer}/${tplOf(layer)}/${z.id}`, {
      layer,
      zone: z.id,
      template: tplOf(layer)
    });
    for (const b of bindings) {
      const t3 = b.templateId ?? "";
      if (t3 && t3 !== tplOf(b.layerId)) continue;
      keys.set(`${b.layerId}/${t3}/${b.zone}`, {
        layer: b.layerId,
        zone: b.zone,
        template: t3
      });
    }
    if (!keys.size) {
      root.append(this.#el("div", "dim", tr2("layoutNone")));
      return;
    }
    for (const [key, { layer, zone, template }] of keys) {
      const bound = bindings.find((b) => b.layerId === layer && b.zone === zone && ((b.templateId ?? "") === template || !b.templateId));
      const live = (zones[layer] ?? []).some((z) => z.id === zone);
      const card = this.#el("div", "zone");
      const decl = (this.#declared.get(template) ?? []).find((z) => z.id === zone);
      card.append(this.#el("h4", "", `${layer} \xB7 ${decl?.name ?? zone}${live ? "" : ` (${tr2("layoutHidden")})`}`));
      if (bound) {
        const what = bound.kind === "window" ? tr2("kindWindow") : bound.kind === "follow" ? `${tr2("kindFollow")} ${bound.slot + 1}` : `${tr2("kindPip")} ${bound.slot + 1}`;
        card.append(this.#el("div", bound.error ? "bad" : "ok", `${what} \u2192 ${bound.mixer}${bound.kind === "window" || bound.kind === "follow" ? "" : ` \xB7 ${bound.senderId === "pst:1" ? tr2("srcPst") : (this.#sources.get(bound.mixer) ?? []).find((x) => x.senderId === bound.senderId)?.label ?? bound.senderId.slice(0, 8)}`}${bound.error ? ` \xB7 ${bound.error}` : bound.enabled ? ` \xB7 ${tr2("layoutOn")}` : ` \xB7 ${tr2("layoutOff")}`}${bound.lagMs !== void 0 && !bound.error ? ` \xB7 ${Math.round(bound.lagMs)} ms` : ""}`));
        const un = this.#el("button", "", tr2("layoutUnbind"));
        un.addEventListener("click", async () => {
          await this.#call("layout.unbind", {
            layerId: layer,
            zone,
            templateId: bound.templateId ?? ""
          });
          this.#last = "";
          void this.#tick();
        });
        card.append(un);
        root.append(card);
        continue;
      }
      const hint = decl?.slot && decl.slot > 0 ? decl.slot - 1 : -1;
      const d = this.#draft.get(key) ?? {
        kind: hint >= 0 ? "follow" : "pip",
        mixer: this.#mixers[0]?.label ?? "",
        sender: "pst:1",
        slot: Math.max(0, hint),
        level: 0
      };
      this.#draft.set(key, d);
      const row = (label, el2) => {
        const r = this.#el("div", "row");
        r.append(this.#el("label", "", label), el2);
        card.append(r);
      };
      row(tr2("kind"), this.#select([
        [
          "pip",
          tr2("kindPip")
        ],
        [
          "window",
          tr2("kindWindow")
        ],
        [
          "follow",
          tr2("kindFollow")
        ]
      ], d.kind, (v) => {
        d.kind = v;
        this.#last = "";
        this.#render(zones, bindings);
      }));
      if (!this.#mixers.length) card.append(this.#el("div", "bad", tr2("noMixer")));
      row(tr2("mixer"), this.#select(this.#mixers.map((m) => [
        m.label,
        m.label
      ]), d.mixer, (v) => {
        d.mixer = v;
        d.sender = "pst:1";
        this.#render(zones, bindings);
      }));
      if (d.kind === "pip" || d.kind === "follow") {
        if (d.kind === "pip") {
          const src = this.#sources.get(d.mixer) ?? [
            {
              senderId: "pst:1",
              label: tr2("srcPst")
            }
          ];
          row(tr2("source"), this.#select(src.map((s) => [
            s.senderId,
            s.label
          ]), d.sender, (v) => {
            d.sender = v;
          }));
        }
        const slot = this.#el("input");
        slot.type = "number";
        slot.min = "1";
        slot.value = String(d.slot + 1);
        slot.addEventListener("change", () => {
          d.slot = Math.max(0, (Number(slot.value) || 1) - 1);
        });
        row(tr2("slot"), slot);
      }
      const go = this.#el("button", "primary", tr2("layoutBind"));
      go.disabled = !this.#mixers.length || !live;
      go.title = live ? "" : tr2("layoutHiddenHint");
      go.addEventListener("click", async () => {
        const err = await this.#call("layout.bind", {
          layerId: layer,
          zone,
          mixer: d.mixer,
          kind: d.kind === "window" || d.kind === "follow" ? d.kind : "",
          senderId: d.kind === "pip" ? d.sender : "",
          slot: d.slot,
          level: d.level,
          templateId: template
        });
        if (err) card.append(this.#el("div", "bad", err));
        this.#last = "";
        void this.#tick();
      });
      card.append(go);
      root.append(card);
    }
  }
};
if (!customElements.get("omp-ograf-layout")) customElements.define("omp-ograf-layout", OmpOgrafLayout);

// ui/modules/ograf-editor/preview.ts
var L3 = (document.documentElement.lang || "de").startsWith("en") ? "en" : "de";
var tr3 = (k) => messages2[L3][k] ?? messages2.de[k] ?? k;
var STYLE3 = `
:host { display: block; }
.cap { font-size: 11px; color: var(--omp-text-dim, #9aa0a6); margin-bottom: 3px; }
.vp { position: relative; width: 100%; max-width: 640px; aspect-ratio: 16 / 9; overflow: hidden; border: 1px solid var(--omp-border, #2e3338); box-sizing: border-box;
  background: repeating-conic-gradient(#2a2d31 0% 25%, #222529 0% 50%) 0 0 / 24px 24px; }
.vp img.thumb { width: 100%; height: 100%; object-fit: contain; }
.note { font-size: 11px; color: var(--omp-text-dim, #9aa0a6); }
`;
var OmpOgrafPreview = class extends HTMLElement {
  #root = this.attachShadow({
    mode: "open"
  });
  #cap = document.createElement("div");
  #vp = document.createElement("div");
  #id = "";
  #data = {};
  #scene = null;
  #handle = null;
  #ro = new ResizeObserver(() => this.#fit());
  constructor() {
    super();
    const style = document.createElement("style");
    style.textContent = STYLE3;
    this.#cap.className = "cap";
    this.#vp.className = "vp";
    this.#vp.hidden = true;
    this.#root.append(style, this.#cap, this.#vp);
  }
  connectedCallback() {
    this.#ro.observe(this.#vp);
  }
  disconnectedCallback() {
    this.#ro.disconnect();
  }
  show(id, data) {
    this.#data = data;
    if (id === this.#id) return this.update(data);
    this.#id = id;
    void this.#load();
  }
  update(data) {
    this.#data = data;
    this.#handle?.update(data);
  }
  reload() {
    void this.#load();
  }
  async #load() {
    const id = this.#id;
    let files = null;
    if (id) {
      try {
        let tok = null;
        try {
          tok = localStorage.getItem("omp-auth-token");
        } catch {
        }
        const r = await fetch(`/api/v1/nodes/${this.getAttribute("node-id") ?? ""}/params/library.${id}`, {
          headers: tok ? {
            Authorization: `Bearer ${tok}`
          } : {}
        });
        if (r.ok) files = (await r.json()).value?.files ?? null;
      } catch {
      }
    }
    if (id !== this.#id) return;
    this.#handle?.destroy();
    this.#handle = null;
    this.#vp.replaceChildren();
    this.#scene = files?.["scene.json"] ? parseScene(files["scene.json"]) : null;
    const scene = this.#scene;
    if (scene && files) {
      const f = files;
      this.#vp.style.aspectRatio = `${scene.width} / ${scene.height}`;
      this.#vp.hidden = false;
      this.#cap.textContent = tr3("pvTitle");
      this.#handle = renderScene(this.#vp, scene, this.#data, {
        editor: true,
        step: 0,
        scale: () => this.#scale(),
        resolveAsset: (n) => assetDataUrl(f, n)
      });
      return;
    }
    const thumb = files ? thumbnailOf(files) : "";
    this.#vp.hidden = !thumb;
    this.#cap.textContent = !files ? "" : thumb ? tr3("pvThumb") : tr3("pvNone");
    if (thumb) {
      const img = document.createElement("img");
      img.className = "thumb";
      img.alt = "";
      img.src = thumb;
      this.#vp.style.aspectRatio = "16 / 9";
      this.#vp.append(img);
    }
  }
  #scale() {
    return (this.#vp.clientWidth || 320) / (this.#scene?.width || 1920);
  }
  #fit() {
    if (this.#handle) this.#handle.stage.style.transform = `scale(${this.#scale()})`;
  }
};
function thumbnailOf(files) {
  const list = parseManifest(files)?.thumbnails;
  const file = Array.isArray(list) ? list.find((t3) => t3?.file && files[t3.file])?.file : void 0;
  return file ? assetDataUrl(files, file) : "";
}
if (!customElements.get("omp-ograf-preview")) customElements.define("omp-ograf-preview", OmpOgrafPreview);

// ui/modules/ograf-editor/zip.ts
var TEXT_EXT = [
  "js",
  "mjs",
  "json",
  "css",
  "svg",
  "html",
  "txt"
];
var BINARY_EXT = [
  "png",
  "jpg",
  "jpeg",
  "webp",
  "gif",
  "woff",
  "woff2",
  "ttf"
];
var BINARY_PREFIX = "base64:";
var MAX_ENTRIES = 2e3;
var MAX_UNPACKED = 96 * 1024 * 1024;
var extOf = (n) => n.includes(".") ? n.slice(n.lastIndexOf(".") + 1).toLowerCase() : "";
var isBinaryName = (n) => BINARY_EXT.includes(extOf(n));
var isTextName = (n) => TEXT_EXT.includes(extOf(n));
var CRC = null;
function crc32(data) {
  if (!CRC) {
    CRC = new Uint32Array(256);
    for (let n = 0; n < 256; n++) {
      let c2 = n;
      for (let k = 0; k < 8; k++) c2 = c2 & 1 ? 3988292384 ^ c2 >>> 1 : c2 >>> 1;
      CRC[n] = c2 >>> 0;
    }
  }
  let c = 4294967295;
  for (let i = 0; i < data.length; i++) c = CRC[(c ^ data[i]) & 255] ^ c >>> 8;
  return (c ^ 4294967295) >>> 0;
}
function bytesToBase64(b) {
  let s = "";
  for (let i = 0; i < b.length; i += 32768) s += String.fromCharCode(...b.subarray(i, i + 32768));
  return btoa(s);
}
function base64ToBytes(s) {
  const bin = atob(s);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}
function filesToBytes(files) {
  const out = {};
  for (const [n, c] of Object.entries(files)) {
    out[n] = isBinaryName(n) && c.startsWith(BINARY_PREFIX) ? base64ToBytes(c.slice(BINARY_PREFIX.length)) : new TextEncoder().encode(c);
  }
  return out;
}
function makeZip(entries) {
  const enc = new TextEncoder();
  const chunks = [];
  const central = [];
  let offset = 0;
  const u16 = (v) => new Uint8Array([
    v & 255,
    v >> 8 & 255
  ]);
  const u32 = (v) => new Uint8Array([
    v & 255,
    v >> 8 & 255,
    v >> 16 & 255,
    v >>> 24 & 255
  ]);
  const cat = (...p) => {
    const o = new Uint8Array(p.reduce((a, b) => a + b.length, 0));
    let i = 0;
    for (const x of p) {
      o.set(x, i);
      i += x.length;
    }
    return o;
  };
  const DOS_TIME = 0, DOS_DATE = 1 << 5 | 1 | 2026 - 1980 << 9;
  for (const [name, data] of Object.entries(entries)) {
    const nm = enc.encode(name);
    const crc = crc32(data);
    const local = cat(u32(67324752), u16(20), u16(2048), u16(0), u16(DOS_TIME), u16(DOS_DATE), u32(crc), u32(data.length), u32(data.length), u16(nm.length), u16(0), nm, data);
    central.push(cat(u32(33639248), u16(20), u16(20), u16(2048), u16(0), u16(DOS_TIME), u16(DOS_DATE), u32(crc), u32(data.length), u32(data.length), u16(nm.length), u16(0), u16(0), u16(0), u16(0), u32(0), u32(offset), nm));
    chunks.push(local);
    offset += local.length;
  }
  const cdSize = central.reduce((a, b) => a + b.length, 0);
  const count = Object.keys(entries).length;
  return cat(...chunks, ...central, u32(101010256), u16(0), u16(0), u16(count), u16(count), u32(cdSize), u32(offset), u16(0));
}
async function inflate(raw) {
  const ds = new DecompressionStream("deflate-raw");
  const w = ds.writable.getWriter();
  void w.write(raw).then(() => w.close()).catch(() => {
  });
  const buf = await new Response(ds.readable).arrayBuffer();
  return new Uint8Array(buf);
}
async function readEntries(data) {
  const dv = new DataView(data.buffer, data.byteOffset, data.byteLength);
  let eocd = -1;
  for (let i = data.length - 22; i >= Math.max(0, data.length - 22 - 65535); i--) {
    if (dv.getUint32(i, true) === 101010256) {
      eocd = i;
      break;
    }
  }
  if (eocd < 0) throw new Error("kein ZIP-Archiv");
  const count = dv.getUint16(eocd + 10, true);
  let p = dv.getUint32(eocd + 16, true);
  if (count > MAX_ENTRIES) throw new Error("zu viele Eintr\xE4ge im Archiv");
  const dec = new TextDecoder();
  const raw = [];
  let unpacked = 0;
  for (let n = 0; n < count; n++) {
    if (p + 46 > data.length || dv.getUint32(p, true) !== 33639248) throw new Error("Archiv besch\xE4digt");
    const flags = dv.getUint16(p + 8, true);
    const method = dv.getUint16(p + 10, true);
    const crc = dv.getUint32(p + 16, true);
    const csize = dv.getUint32(p + 20, true);
    const usize = dv.getUint32(p + 24, true);
    const nlen = dv.getUint16(p + 28, true), elen = dv.getUint16(p + 30, true), clen = dv.getUint16(p + 32, true);
    const lho = dv.getUint32(p + 42, true);
    const name = dec.decode(data.subarray(p + 46, p + 46 + nlen));
    p += 46 + nlen + elen + clen;
    if (name.endsWith("/")) continue;
    if (flags & 1) throw new Error("verschl\xFCsseltes Archiv wird nicht unterst\xFCtzt");
    if (csize === 4294967295 || usize === 4294967295) throw new Error("ZIP64 wird nicht unterst\xFCtzt");
    unpacked += usize;
    if (unpacked > MAX_UNPACKED) throw new Error("Archiv entpackt zu gro\xDF");
    if (lho + 30 > data.length || dv.getUint32(lho, true) !== 67324752) throw new Error("Archiv besch\xE4digt");
    const start = lho + 30 + dv.getUint16(lho + 26, true) + dv.getUint16(lho + 28, true);
    const body = data.subarray(start, start + csize);
    if (body.length !== csize) throw new Error("Archiv besch\xE4digt");
    let out;
    if (method === 0) out = body;
    else if (method === 8) out = await inflate(body);
    else throw new Error(`Kompressionsmethode ${method} wird nicht unterst\xFCtzt`);
    if (out.length !== usize || crc32(out) !== crc) throw new Error(`Pr\xFCfsumme von \u201E${name}\u201C stimmt nicht`);
    raw.push({
      name,
      data: out
    });
  }
  return raw;
}
function bytesToFiles(entries) {
  const out = {};
  for (const [n, b] of Object.entries(entries)) {
    out[n] = isBinaryName(n) ? BINARY_PREFIX + bytesToBase64(b) : new TextDecoder().decode(b);
  }
  return out;
}
var REL_OK = /^[A-Za-z0-9._-]+$/;
var MAX_DEPTH = 6;
var validRel = (rel) => {
  const parts = rel.split("/");
  return rel.length <= 160 && parts.length <= MAX_DEPTH && parts.every((p) => REL_OK.test(p) && !p.startsWith(".")) && (isTextName(rel) || isBinaryName(rel));
};
function referencedDirs(text) {
  const out = /* @__PURE__ */ new Set();
  for (const m of text.matchAll(/[A-Za-z0-9._\-]+(?:\/[A-Za-z0-9._\-]+)+\.[A-Za-z0-9]+/g)) {
    const parts = m[0].replace(/^(\.\/)+/, "").split("/");
    parts.pop();
    if (parts.length && parts[0] !== "..") out.add(parts.join("/"));
  }
  return [
    ...out
  ];
}
async function readZipPackages(data) {
  const raw = (await readEntries(data)).filter((r) => !r.name.startsWith("__MACOSX/"));
  const dirOf = (n) => n.includes("/") ? n.slice(0, n.lastIndexOf("/") + 1) : "";
  const manifests = raw.filter((r) => r.name.endsWith(".ograf.json"));
  const dirs = new Set(manifests.map((r) => dirOf(r.name)));
  const owner = (n) => {
    let best = null;
    for (const d of dirs) if (n.startsWith(d) && (best === null || d.length > best.length)) best = d;
    return best;
  };
  const dec = new TextDecoder();
  const used = /* @__PURE__ */ new Set();
  const packages = [];
  for (const mf of manifests) {
    const dir = dirOf(mf.name);
    const siblings = manifests.filter((x) => dirOf(x.name) === dir);
    let main = "";
    try {
      const j = JSON.parse(dec.decode(mf.data));
      if (typeof j.main === "string") main = j.main.replace(/^(\.\/)+/, "");
    } catch {
    }
    const otherMains = /* @__PURE__ */ new Set();
    for (const sb of siblings) {
      if (sb === mf) continue;
      try {
        const j = JSON.parse(dec.decode(sb.data));
        if (typeof j.main === "string") otherMains.add(j.main.replace(/^(\.\/)+/, ""));
      } catch {
      }
    }
    const mainRaw = raw.find((r) => r.name === dir + main);
    const refs = siblings.length > 1 && mainRaw ? referencedDirs(dec.decode(mainRaw.data)) : [];
    const files = {};
    for (const r of raw) {
      if (!r.name.startsWith(dir) || owner(r.name) !== dir) continue;
      const rel = r.name.slice(dir.length);
      if (rel.endsWith(".ograf.json") && !rel.includes("/") && r !== mf) continue;
      if (siblings.length > 1) {
        if (!rel.includes("/")) {
          if (otherMains.has(rel) && rel !== main) continue;
        } else if (!refs.some((d) => rel.startsWith(d + "/"))) continue;
      }
      if (!validRel(rel)) continue;
      files[rel] = r.data;
      used.add(r.name);
    }
    packages.push({
      dir,
      files
    });
  }
  const skipped = raw.filter((r) => !used.has(r.name) && !r.name.endsWith("/")).map((r) => r.name);
  return {
    packages,
    skipped
  };
}

// ui/modules/ograf-editor/library.ts
var L4 = (document.documentElement.lang || "de").startsWith("en") ? "en" : "de";
var D = messages2[L4];
var tr4 = (k, p) => {
  let s = D[k] ?? messages2.de[k] ?? k;
  for (const [a, b] of Object.entries(p ?? {})) s = s.split(`{${a}}`).join(b);
  return s;
};
function authHeaders() {
  let tok = null;
  try {
    tok = localStorage.getItem("omp-auth-token");
  } catch {
  }
  return tok ? {
    Authorization: `Bearer ${tok}`
  } : {};
}
function confirmDialog2(message) {
  return new Promise((resolve) => {
    if (!customElements.get("omp-confirm")) return resolve(false);
    const el2 = document.createElement("omp-confirm");
    el2.textContent = message;
    el2.addEventListener("resolve", (ev) => {
      resolve(ev.detail);
      el2.remove();
    }, {
      once: true
    });
    document.body.appendChild(el2);
  });
}
function promptDialog(message, initial = "") {
  return new Promise((resolve) => {
    if (!customElements.get("omp-prompt")) return resolve(null);
    const el2 = document.createElement("omp-prompt");
    el2.textContent = message;
    if (initial) el2.setAttribute("value", initial);
    el2.addEventListener("resolve", (ev) => {
      resolve(ev.detail);
      el2.remove();
    }, {
      once: true
    });
    document.body.appendChild(el2);
  });
}
var isBinaryOrSvg = (n) => isBinaryName(n) || n.toLowerCase().endsWith(".svg");
var KIND_LABEL2 = {
  text: "kText",
  multiline: "kMulti",
  number: "kNumber",
  bool: "kBool",
  color: "kColor",
  choice: "kChoice",
  raw: "kRaw"
};
var STYLE4 = `
:host { display: block; font-family: var(--omp-font, system-ui, sans-serif); color: var(--omp-text, #e8eaed); font-size: var(--omp-font-size-sm, 12px); }
* { box-sizing: border-box; }
.wrap { display: grid; grid-template-columns: 220px 1fr; gap: 10px; min-height: 420px; }
.side { display: flex; flex-direction: column; gap: 6px; min-width: 0; }
.list { display: flex; flex-direction: column; gap: 2px; overflow: auto; max-height: 60vh; border: 1px solid var(--omp-border, #2e3338); border-radius: 0; }
.item { display: flex; align-items: center; gap: 6px; padding: 5px 8px; cursor: pointer; border: 0; background: transparent; color: inherit; text-align: left; font: inherit; }
.item:hover { background: var(--omp-bg-2, #1c1f22); }
.item.sel { background: var(--omp-info, #4285f4); color: #fff; }
.item .lbl { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.dot { width: 8px; height: 8px; border-radius: 50%; background: #3fb950; flex: none; }
.dot.bad { background: #f85149; }
.bar { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
button.b, label.b { cursor: pointer; font: inherit; padding: 4px 10px; border-radius: 0; border: 1px solid var(--omp-border, #3a3f45); background: var(--omp-surface-raised, #2f3339); color: inherit; }
button.b:hover { filter: brightness(1.15); }
button.b.primary { background: var(--omp-info, #4285f4); border-color: var(--omp-info, #4285f4); color: #fff; }
button.b:disabled { opacity: .45; cursor: default; }
.main { display: flex; flex-direction: column; gap: 8px; min-width: 0; }
.head { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.head h3 { margin: 0; font-size: 14px; }
.pill { font-size: 11px; padding: 1px 8px; border-radius: 0; background: #1f6f3a; }
.pill.bad { background: #8b2a26; }
.dirty { color: #e3b341; font-size: 11px; }
.tabs { display: flex; gap: 4px; border-bottom: 1px solid var(--omp-border, #2e3338); }
.tab { cursor: pointer; padding: 5px 12px; border: 0; background: transparent; color: var(--omp-text-dim, #9aa0a6); font: inherit; border-bottom: 2px solid transparent; }
.tab.on { color: var(--omp-text, #e8eaed); border-bottom-color: var(--omp-info, #4285f4); }
.form { display: grid; grid-template-columns: 200px 1fr; gap: 6px 10px; align-items: center; max-width: 720px; }
.form label.k { color: var(--omp-text-dim, #9aa0a6); }
input[type=text], input[type=number], textarea, select { width: 100%; font: inherit; padding: 3px 6px; border-radius: 0; background: var(--omp-bg-2, #1c1f22); color: var(--omp-text, #e8eaed); border: 1px solid var(--omp-border, #2e3338); }
textarea { font-family: var(--omp-mono, monospace); min-height: 300px; resize: vertical; white-space: pre; tab-size: 2; }
.row2 { display: flex; gap: 6px; }
.msgs { margin: 0; padding-left: 18px; }
.msgs.err { color: #ff7b72; }
.msgs.warn { color: #e3b341; }
.fields { display: flex; flex-direction: column; gap: 6px; }
.field { display: grid; grid-template-columns: 130px 150px 110px 1fr 70px auto; gap: 6px; align-items: center; padding: 6px; border: 1px solid var(--omp-border, #2e3338); border-radius: 0; }
.field .ch { grid-column: 1 / -1; }
.status { min-height: 16px; color: var(--omp-text-dim, #9aa0a6); }
.status.bad { color: #ff7b72; }
.fileBar { display: flex; gap: 6px; align-items: center; }
.fileBar select { width: auto; min-width: 200px; }
`;
var OmpOgrafLibrary = class extends HTMLElement {
  #nodeId = "";
  #root;
  #list = [];
  #selected = "";
  #files = {};
  /** Zuletzt geladener bzw. gespeicherter Stand (zum Vergleichen und Verwerfen). */
  #orig = {};
  #origId = "";
  #serverErrors = [];
  #serverWarnings = [];
  #tab = "general";
  #fields = [];
  #sourceFile = "";
  #filter = "";
  #canvas = null;
  #status = "";
  #statusBad = false;
  connectedCallback() {
    this.#nodeId = this.getAttribute("node-id") ?? "";
    this.#root = this.shadowRoot ?? this.attachShadow({
      mode: "open"
    });
    void this.#loadList().then(() => this.#render());
    this.addEventListener("keydown", this.#onKey);
  }
  disconnectedCallback() {
    this.removeEventListener("keydown", this.#onKey);
  }
  /** Strg+S speichert (statt des Speichern-Dialogs des Browsers). */
  #onKey = (ev) => {
    if (!(ev.ctrlKey || ev.metaKey) || ev.key.toLowerCase() !== "s") return;
    ev.preventDefault();
    let a = this.#root.activeElement;
    while (a?.shadowRoot?.activeElement) a = a.shadowRoot.activeElement;
    a?.blur();
    if (this.#dirty()) void this.#save();
  };
  // ── Zugriff auf den Node ──
  async #param(name) {
    const r = await fetch(`/api/v1/nodes/${this.#nodeId}/params/${name}`, {
      headers: authHeaders()
    });
    if (!r.ok) throw new Error(`${r.status}`);
    return (await r.json()).value;
  }
  async #call(method, body) {
    const r = await fetch(`/api/v1/nodes/${this.#nodeId}/methods/${method}`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        ...authHeaders()
      },
      body: JSON.stringify(body)
    });
    if (r.ok) return null;
    try {
      const j = await r.json();
      return String(j.error ?? j.message ?? r.status);
    } catch {
      return String(r.status);
    }
  }
  async #loadList() {
    try {
      this.#list = await this.#param("library");
    } catch {
      this.#list = [];
      this.#say(tr4("loadFailed"), true);
    }
  }
  async #open(id) {
    if (this.#dirty() && !await confirmDialog2(tr4("leaveDirty"))) return;
    try {
      const pkg = await this.#param(`library.${id}`);
      this.#selected = id;
      this.#files = {
        ...pkg.files
      };
      this.#serverErrors = pkg.errors;
      this.#serverWarnings = pkg.warnings;
      this.#origId = id;
      this.#canvas?.destroy();
      this.#canvas = null;
      this.#tab = isDesigner(this.#files) ? "canvas" : this.#tab === "canvas" ? "general" : this.#tab;
      this.#orig = this.#files;
      this.#syncFields();
      this.#sourceFile = Object.keys(this.#files).find((n) => !n.endsWith(".ograf.json")) ?? "";
      this.#say("", false);
    } catch {
      this.#say(tr4("loadFailed"), true);
    }
    this.#render();
  }
  #dirty() {
    return this.#selected !== "" && !sameFiles(this.#files, this.#orig);
  }
  #say(msg, bad) {
    this.#status = msg;
    this.#statusBad = bad;
    const el2 = this.#root?.querySelector(".status");
    if (el2) {
      el2.textContent = msg;
      el2.classList.toggle("bad", bad);
    }
  }
  #syncFields() {
    const m = parseManifest(this.#files);
    this.#fields = fieldsFromSchema(m?.schema);
  }
  /** Feldliste und Formular in `files` zurückschreiben (Manifest ist die einzige Quelle der Wahrheit). */
  #writeManifest(mutate) {
    const name = manifestFileName(this.#files);
    const m = parseManifest(this.#files);
    if (!name || !m) return;
    this.#files = {
      ...this.#files,
      [name]: stringify(mutate(m))
    };
    this.#markDirty();
  }
  #markDirty() {
    const d = this.#dirty();
    const dot = this.#root.querySelector(".dirty");
    if (dot) dot.style.display = d ? "" : "none";
    const save = this.#root.querySelector("button.save");
    if (save) save.disabled = !d;
    const revert = this.#root.querySelector("button.revert");
    if (revert) revert.disabled = !d;
  }
  // ── Aktionen ──
  async #newTemplate(designer = false) {
    const name = await promptDialog(tr4("askName"));
    if (!name?.trim()) return;
    const id = nextFreeId(name, this.#list.map((e) => e.id));
    const err = designer ? await this.#call("library.save", {
      id,
      files: newDesignerPackage(id, name.trim(), runtime_default)
    }) : await this.#call("library.new", {
      id,
      name: name.trim()
    });
    if (err) return this.#say(tr4("saveFailed", {
      why: err
    }), true);
    await this.#loadList();
    await this.#open(id);
  }
  /** Sendetest: die gespeicherte Vorlage auf dem Grafik-Node einblenden, weiterschalten oder ausblenden. */
  async #test(what) {
    if (!this.#selected) return;
    if (what === "show" && this.#dirty()) return this.#say(tr4("saveFirst"), true);
    const body = {
      layerId: "editor-test"
    };
    if (what === "show") {
      body.templateId = this.#selected;
      body.data = defaultsOf2(this.#fields);
    }
    const err = await this.#call(what, body);
    this.#say(err ? tr4("testFailed", {
      why: err
    }) : "", !!err);
  }
  async #duplicate() {
    if (!this.#selected) return;
    const name = await promptDialog(tr4("askCopyName"), `${this.#selected}-kopie`);
    if (!name?.trim()) return;
    const id = nextFreeId(name, this.#list.map((e) => e.id));
    const err = await this.#call("library.duplicate", {
      id: this.#selected,
      newId: id
    });
    if (err) return this.#say(tr4("saveFailed", {
      why: err
    }), true);
    await this.#loadList();
    await this.#open(id);
  }
  async #delete() {
    if (!this.#selected || !await confirmDialog2(tr4("askDelete", {
      id: this.#selected
    }))) return;
    const err = await this.#call("library.delete", {
      id: this.#selected
    });
    if (err) return this.#say(tr4("saveFailed", {
      why: err
    }), true);
    this.#selected = "";
    this.#files = {};
    this.#orig = {};
    await this.#loadList();
    this.#render();
  }
  async #save() {
    const bad = validateFields(this.#fields);
    if (bad.length) return this.#say(bad.join("; "), true);
    const err = await this.#call("library.save", {
      id: this.#selected,
      files: this.#files
    });
    if (err) return this.#say(tr4("saveFailed", {
      why: err
    }), true);
    const id = this.#selected;
    const sent = this.#files;
    await this.#loadList();
    try {
      const pkg = await this.#param(`library.${id}`);
      if (this.#selected !== id) return;
      this.#orig = sameFiles(pkg.files, sent) ? sent : pkg.files;
      if (this.#files === sent) this.#files = this.#orig;
      this.#serverErrors = pkg.errors;
      this.#serverWarnings = pkg.warnings;
    } catch {
      this.#orig = sent;
    }
    this.#render();
    this.#say(tr4("saved"), false);
  }
  #export() {
    if (!this.#selected) return;
    const zip = makeZip(filesToBytes(this.#files));
    const a = document.createElement("a");
    a.href = URL.createObjectURL(new Blob([
      zip
    ], {
      type: "application/zip"
    }));
    a.download = `${this.#selected}.zip`;
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 2e3);
  }
  async #rename() {
    if (!this.#selected) return;
    if (this.#dirty() && !await confirmDialog2(tr4("leaveDirty"))) return;
    const old = this.#selected;
    const wanted = await promptDialog(tr4("askRename", {
      id: old
    }), old);
    const id = slugify(wanted ?? "");
    if (!id || id === old) return;
    if (this.#list.some((e) => e.id === id)) return this.#say(tr4("renameFailed", {
      why: id
    }), true);
    const files = renamePackage(this.#files, old, id);
    let err = await this.#call("library.save", {
      id,
      files
    });
    if (err) return this.#say(tr4("renameFailed", {
      why: err
    }), true);
    err = await this.#call("library.delete", {
      id: old
    });
    if (err) this.#say(tr4("renameFailed", {
      why: err
    }), true);
    this.#orig = {};
    this.#selected = "";
    await this.#loadList();
    await this.#open(id);
  }
  /** Speichert ein gelesenes Paket; `batch`: bei vorhandener ID ohne Rückfrage unter freier ID anlegen. Liefert die ID oder "". */
  async #saveImported(id, files, batch) {
    const taken = this.#list.map((e) => e.id);
    if (taken.includes(id)) {
      const newId = nextFreeId(id, taken);
      if (!batch && !await confirmDialog2(tr4("importExists", {
        id,
        newId
      }))) return "";
      files = renamePackage(files, id, newId);
      id = newId;
    }
    const err = await this.#call("library.save", {
      id,
      files
    });
    if (err) {
      this.#say(tr4("importFailed", {
        why: `${id}: ${err}`
      }), true);
      return "";
    }
    this.#list = [
      ...this.#list,
      {
        id,
        label: id
      }
    ];
    if (Object.entries(files).some(([n, c]) => /\.m?js$/.test(n) && !c.startsWith("base64:") && /\beval\s*\(|new\s+Function\s*\(/.test(c))) this.#evalIds.push(id);
    if (Object.keys(files).some((n) => /^resources\/.+\.html$/.test(n)) && /SPX|spx/.test(files[manifestFileName(files) ?? ""] ?? "")) this.#spxIds.push(id);
    return id;
  }
  /** Paket aus Dateien eines Archivs: ID aus dem Manifest, Manifest-Dateiname und `main` angleichen. */
  #normalizePackage(files, fallbackName) {
    const m = parseManifest(files);
    if (!m) return tr4("noManifest");
    const id = typeof m.id === "string" && slugify(m.id) === m.id ? m.id : slugify(String(m.name ?? fallbackName));
    if (!id) return "id";
    const had = typeof m.id === "string" ? m.id : id;
    if (had !== id || manifestFileName(files) !== `${id}.ograf.json`) files = renamePackage(files, manifestFileName(files).replace(/\.ograf\.json$/, ""), id);
    return {
      id,
      files
    };
  }
  async #import(file) {
    const done = [];
    let skipped = [];
    if (file.name.toLowerCase().endsWith(".zip")) {
      let pk;
      try {
        pk = await readZipPackages(new Uint8Array(await file.arrayBuffer()));
      } catch (e) {
        this.#say(tr4("importFailed", {
          why: e.message
        }), true);
        return done;
      }
      if (!pk.packages.length) {
        this.#say(tr4("importFailed", {
          why: tr4("noManifest")
        }), true);
        return done;
      }
      skipped = pk.skipped;
      const batch = pk.packages.length > 1;
      for (const p of pk.packages) {
        const r = this.#normalizePackage(bytesToFiles(p.files), file.name.replace(/\.zip$/i, ""));
        if (typeof r === "string") {
          this.#say(tr4("importFailed", {
            why: r
          }), true);
          continue;
        }
        const id = await this.#saveImported(r.id, r.files, batch);
        if (id) done.push(id);
      }
    } else {
      const r = importPackage(await file.text());
      if ("error" in r) {
        this.#say(tr4("importFailed", {
          why: r.error
        }), true);
        return done;
      }
      const id = await this.#saveImported(r.id, r.files, false);
      if (id) done.push(id);
    }
    if (skipped.length) this.#say(tr4("importSkipped", {
      list: skipped.slice(0, 12).join(", ") + (skipped.length > 12 ? ` \u2026 (+${skipped.length - 12})` : "")
    }), false);
    return done;
  }
  #evalIds = [];
  #spxIds = [];
  async #importAll(list) {
    this.#evalIds = [];
    this.#spxIds = [];
    let last = "";
    let n = 0;
    for (const f of list) {
      const ids = await this.#import(f);
      n += ids.length;
      if (ids.length) last = ids[ids.length - 1];
    }
    await this.#loadList();
    if (last) await this.#open(last);
    const msgs = [];
    if (n > 1) msgs.push(tr4("importedMany", {
      n: String(n)
    }));
    if (this.#evalIds.length) msgs.push(tr4("importEval", {
      list: this.#evalIds.join(", ")
    }));
    if (this.#spxIds.length) msgs.push(tr4("importSpx", {
      list: this.#spxIds.join(", ")
    }));
    if (msgs.length) this.#say(msgs.join(" \xB7 "), this.#evalIds.length > 0);
  }
  // ── Darstellung ──
  #el(tag, cls, text) {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== void 0) e.textContent = text;
    return e;
  }
  #tip(el2, title) {
    el2.title = title;
    return el2;
  }
  #btn(label, onClick, cls = "", disabled = false) {
    const b = this.#el("button", `b ${cls}`.trim(), label);
    b.type = "button";
    b.disabled = disabled;
    b.addEventListener("click", onClick);
    return b;
  }
  #render() {
    const root = this.#root;
    root.innerHTML = "";
    const style = this.#el("style");
    style.textContent = STYLE4;
    const wrap = this.#el("div", "wrap");
    wrap.append(this.#renderSide(), this.#renderMain());
    root.append(style, wrap);
  }
  #renderSide() {
    const side = this.#el("div", "side");
    const bar = this.#el("div", "bar");
    const imp = this.#el("label", "b", tr4("importBtn"));
    const input = this.#el("input");
    input.type = "file";
    input.accept = ".zip,.json,application/zip,application/json";
    input.multiple = true;
    input.style.display = "none";
    input.addEventListener("change", () => {
      const fl = [
        ...input.files ?? []
      ];
      input.value = "";
      if (fl.length) void this.#importAll(fl);
    });
    imp.append(input);
    bar.append(this.#btn(tr4("newTpl"), () => void this.#newTemplate(), "primary"), this.#btn(tr4("newDesigner"), () => void this.#newTemplate(true), "primary"), imp);
    const search = this.#el("input");
    search.type = "text";
    search.placeholder = tr4("search");
    search.value = this.#filter;
    search.addEventListener("input", () => {
      this.#filter = search.value;
      const pos = search.selectionStart;
      this.#render();
      const again = this.#root.querySelector(".side input[type=text]");
      again?.focus();
      again?.setSelectionRange(pos, pos);
    });
    const list = this.#el("div", "list");
    const q = this.#filter.trim().toLowerCase();
    const shown = this.#list.filter((e) => !q || e.label.toLowerCase().includes(q) || e.id.includes(q));
    if (!this.#list.length) list.append(this.#el("div", "status", tr4("empty")));
    else if (!shown.length) list.append(this.#el("div", "status", tr4("noMatch")));
    for (const e of shown) {
      const it = this.#el("button", `item${e.id === this.#selected ? " sel" : ""}`);
      it.type = "button";
      it.title = e.errors.join("\n") || e.id;
      const dot = this.#el("span", `dot${e.valid ? "" : " bad"}`);
      it.append(dot, this.#el("span", "lbl", e.label));
      it.addEventListener("click", () => void this.#open(e.id));
      list.append(it);
    }
    side.append(bar, search, list);
    return side;
  }
  #renderMain() {
    const main = this.#el("div", "main");
    if (!this.#selected) {
      main.append(this.#el("div", "status", tr4("none")), this.#statusEl());
      return main;
    }
    const m = parseManifest(this.#files);
    const head = this.#el("div", "head");
    const valid = this.#serverErrors.length === 0;
    head.append(this.#el("h3", "", String(m?.name ?? this.#selected)), this.#el("span", `pill${valid ? "" : " bad"}`, valid ? tr4("valid") : tr4("invalid")));
    const dirty = this.#el("span", "dirty", tr4("dirty"));
    dirty.style.display = this.#dirty() ? "" : "none";
    head.append(dirty);
    const spacer = this.#el("span");
    spacer.style.flex = "1";
    const save = this.#btn(tr4("save"), () => void this.#save(), "primary save", !this.#dirty());
    save.title = tr4("saveHint");
    head.append(spacer, this.#tip(this.#btn(tr4("testShow"), () => void this.#test("show")), tr4("testHint")), this.#tip(this.#btn(tr4("testNext"), () => void this.#test("continue")), tr4("testNextHint")), this.#tip(this.#btn(tr4("testOff"), () => void this.#test("hide")), tr4("testOffHint")), this.#btn(tr4("duplicate"), () => void this.#duplicate()), this.#btn(tr4("rename"), () => void this.#rename()), this.#btn(tr4("exportBtn"), () => this.#export()), this.#btn(tr4("delete"), () => void this.#delete()), this.#btn(tr4("revert"), () => this.#revert(), "revert", !this.#dirty()), save);
    main.append(head);
    if (this.#serverErrors.length) main.append(this.#list_("err", tr4("errors"), this.#serverErrors));
    if (this.#serverWarnings.length) main.append(this.#list_("warn", tr4("warnings"), this.#serverWarnings));
    const tabs = this.#el("div", "tabs");
    const tabList = [
      [
        "general",
        tr4("tabGeneral")
      ],
      [
        "params",
        tr4("tabParams")
      ],
      [
        "source",
        tr4("tabSource")
      ]
    ];
    if (isDesigner(this.#files)) tabList.unshift([
      "canvas",
      tr4("tabCanvas")
    ]);
    for (const [id, label] of tabList) {
      const t3 = this.#el("button", `tab${this.#tab === id ? " on" : ""}`, label);
      t3.type = "button";
      t3.addEventListener("click", () => {
        if (this.#tab === "source") this.#syncFields();
        this.#tab = id;
        this.#render();
      });
      tabs.append(t3);
    }
    main.append(tabs);
    if (!m && this.#tab !== "source") main.append(this.#el("div", "status bad", tr4("manifestBroken")));
    else if (this.#tab === "canvas" && isDesigner(this.#files)) main.append(this.#renderCanvas());
    else if (this.#tab === "general") main.append(this.#renderGeneral(m));
    else if (this.#tab === "params") main.append(this.#renderParams());
    else main.append(this.#renderSource());
    main.append(this.#statusEl());
    return main;
  }
  #revert() {
    if (!this.#dirty()) return;
    this.#files = this.#orig;
    this.#syncFields();
    const sc = this.#files["scene.json"] ? parseScene(this.#files["scene.json"]) : null;
    if (sc) this.#canvas?.setScene(sc);
    this.#render();
  }
  #statusEl() {
    return this.#el("div", `status${this.#statusBad ? " bad" : ""}`, this.#status);
  }
  #list_(cls, title, items) {
    const box = this.#el("div");
    box.append(this.#el("strong", "", `${title}:`));
    const ul = this.#el("ul", `msgs ${cls}`);
    for (const i of items) ul.append(this.#el("li", "", i));
    box.append(ul);
    return box;
  }
  #input(value, type, onInput, readonly = false) {
    const i = this.#el("input");
    i.type = type;
    i.value = String(value);
    i.readOnly = readonly;
    i.addEventListener("input", () => onInput(i.value));
    return i;
  }
  #check(value, onChange) {
    const i = this.#el("input");
    i.type = "checkbox";
    i.checked = value;
    i.addEventListener("change", () => onChange(i.checked));
    return i;
  }
  #renderGeneral(m) {
    const f = formFromManifest(m);
    const form = this.#el("div", "form");
    const upd = (patch) => {
      Object.assign(f, patch);
      this.#writeManifest((prev) => applyForm(prev, f, this.#selected));
    };
    const row = (label, el2) => form.append(this.#el("label", "k", label), el2);
    row(tr4("name"), this.#input(f.name, "text", (v) => upd({
      name: v
    })));
    row(tr4("id"), this.#input(this.#selected, "text", () => {
    }, true));
    row(tr4("version"), this.#input(f.version, "text", (v) => upd({
      version: v
    })));
    const desc = this.#el("textarea");
    desc.style.minHeight = "60px";
    desc.style.whiteSpace = "pre-wrap";
    desc.value = f.description;
    desc.addEventListener("input", () => upd({
      description: desc.value
    }));
    row(tr4("description"), desc);
    row(tr4("author"), this.#input(f.authorName, "text", (v) => upd({
      authorName: v
    })));
    row(tr4("authorEmail"), this.#input(f.authorEmail, "text", (v) => upd({
      authorEmail: v
    })));
    row(tr4("authorUrl"), this.#input(f.authorUrl, "text", (v) => upd({
      authorUrl: v
    })));
    row(tr4("steps"), this.#input(f.stepCount, "number", (v) => upd({
      stepCount: Number(v) || 1
    })));
    row(tr4("realtime"), this.#check(f.supportsRealTime, (v) => upd({
      supportsRealTime: v
    })));
    row(tr4("nonRealtime"), this.#check(f.supportsNonRealTime, (v) => upd({
      supportsNonRealTime: v
    })));
    const res = this.#el("div", "row2");
    res.append(this.#input(f.width, "number", (v) => upd({
      width: Number(v) || 0
    })), this.#input(f.height, "number", (v) => upd({
      height: Number(v) || 0
    })));
    row(tr4("resolution"), res);
    row(tr4("frameRate"), this.#input(f.frameRate, "number", (v) => upd({
      frameRate: Number(v) || 0
    })));
    const thumb = this.#el("select");
    for (const n of [
      "",
      ...Object.keys(this.#files).filter((n2) => /\.(png|jpe?g|webp|gif)$/i.test(n2))
    ]) {
      const o = this.#el("option", "", n || tr4("noThumb"));
      o.value = n;
      thumb.append(o);
    }
    thumb.value = f.thumbnail;
    thumb.addEventListener("change", () => upd({
      thumbnail: thumb.value
    }));
    row(tr4("thumbnail"), thumb);
    return form;
  }
  #writeFields() {
    this.#writeManifest((m) => ({
      ...m,
      schema: schemaFromFields(this.#fields, m.schema)
    }));
  }
  #renderParams() {
    const box = this.#el("div", "fields");
    const kinds = FIELD_KINDS;
    this.#fields.forEach((fd, i) => {
      const row = this.#el("div", "field");
      row.append(this.#input(fd.key, "text", (v) => {
        fd.key = v;
        this.#writeFields();
      }), this.#input(fd.title, "text", (v) => {
        fd.title = v;
        this.#writeFields();
      }));
      if (fd.kind === "raw") {
        const note = this.#el("span", "status", tr4("rawField"));
        note.style.gridColumn = "3 / 5";
        row.append(note);
        const ctl0 = this.#el("span", "bar");
        ctl0.append(this.#btn("\u25B2", () => this.#move(i, -1), "", i === 0), this.#btn("\u25BC", () => this.#move(i, 1), "", i === this.#fields.length - 1), this.#btn("\u2715", () => {
          this.#fields.splice(i, 1);
          this.#writeFields();
          this.#render();
        }));
        row.append(this.#el("span"), ctl0);
        box.append(row);
        return;
      }
      const sel = this.#el("select");
      for (const k of kinds) {
        const o = this.#el("option", "", tr4(KIND_LABEL2[k]));
        o.value = k;
        sel.append(o);
      }
      sel.value = fd.kind;
      sel.addEventListener("change", () => {
        fd.kind = sel.value;
        this.#writeFields();
        this.#render();
      });
      row.append(sel, this.#defaultInput(fd));
      const req = this.#el("label");
      req.append(this.#check(fd.required, (v) => {
        fd.required = v;
        this.#writeFields();
      }), document.createTextNode(` ${tr4("required")}`));
      const ctl = this.#el("span", "bar");
      ctl.append(this.#btn("\u25B2", () => this.#move(i, -1), "", i === 0), this.#btn("\u25BC", () => this.#move(i, 1), "", i === this.#fields.length - 1), this.#btn("\u2715", () => {
        this.#fields.splice(i, 1);
        this.#writeFields();
        this.#render();
      }));
      ctl.title = `${tr4("up")} / ${tr4("down")} / ${tr4("remove")}`;
      row.append(req, ctl);
      if (fd.kind === "choice") {
        const ch = this.#el("div", "ch");
        ch.append(this.#el("span", "", `${tr4("choices")}: `));
        ch.append(this.#input(fd.choices.join(", "), "text", (v) => {
          fd.choices = v.split(",").map((s) => s.trim()).filter(Boolean);
          this.#writeFields();
        }));
        row.append(ch);
      }
      box.append(row);
    });
    const issues = validateFields(this.#fields);
    if (issues.length) box.append(this.#list_("err", tr4("errors"), issues));
    box.append(this.#btn(tr4("addField"), () => {
      let n = 1;
      while (this.#fields.some((f) => f.key === `feld${n}`)) n++;
      this.#fields.push({
        key: `feld${n}`,
        title: "",
        kind: "text",
        def: "",
        choices: [],
        required: false,
        extra: {}
      });
      this.#writeFields();
      this.#render();
    }));
    return box;
  }
  #defaultInput(fd) {
    if (fd.kind === "bool") {
      const s = this.#el("select");
      for (const [v, l] of [
        [
          "",
          "\u2013"
        ],
        [
          "true",
          tr4("kBool") + ": \u2713"
        ],
        [
          "false",
          tr4("kBool") + ": \u2717"
        ]
      ]) {
        const o = this.#el("option", "", l);
        o.value = v;
        s.append(o);
      }
      s.value = fd.def;
      s.addEventListener("change", () => {
        fd.def = s.value;
        this.#writeFields();
      });
      return s;
    }
    if (fd.kind === "color") {
      const c = this.#el("input");
      c.type = "color";
      c.value = /^#[0-9a-fA-F]{6}$/.test(fd.def) ? fd.def : "#000000";
      c.addEventListener("input", () => {
        fd.def = c.value;
        this.#writeFields();
      });
      return c;
    }
    return this.#input(fd.def, fd.kind === "number" ? "number" : "text", (v) => {
      fd.def = v;
      this.#writeFields();
    });
  }
  #move(i, d) {
    const j = i + d;
    if (j < 0 || j >= this.#fields.length) return;
    [this.#fields[i], this.#fields[j]] = [
      this.#fields[j],
      this.#fields[i]
    ];
    this.#writeFields();
    this.#render();
  }
  #renderCanvas() {
    const scene = parseScene(this.#files["scene.json"] ?? "");
    if (!scene) return this.#el("div", "status bad", tr4("manifestBroken"));
    if (!this.#canvas) {
      this.#canvas = new CanvasEditor({
        scene,
        images: () => Object.keys(this.#files).filter(isBinaryOrSvg),
        files: () => Object.keys(this.#files),
        assetUrl: (n) => this.#assetUrl(n),
        fonts: () => Object.keys(this.#files).filter((n) => /\.(woff2?|ttf)$/i.test(n)),
        params: () => this.#fields.map((f) => ({
          key: f.key,
          kind: f.kind,
          def: f.def
        })),
        data: () => defaultsOf2(this.#fields),
        onChange: (sc) => this.#onScene(sc)
      });
    } else queueMicrotask(() => this.#canvas?.refresh());
    return this.#canvas.el;
  }
  #assetUrl(name) {
    return assetDataUrl(this.#files, name);
  }
  /** Szene → Paketdateien (`scene.json`, erzeugtes Hauptmodul) und fehlende Parameter im Manifest-Schema. */
  #onScene(sc) {
    this.#files = applyScene(this.#files, this.#selected, sc, runtime_default);
    const next = ensureParams(this.#fields, sc);
    if (next.length !== this.#fields.length) {
      this.#fields = next;
      this.#writeFields();
    } else this.#markDirty();
  }
  #renderSource() {
    const box = this.#el("div", "fields");
    const bar = this.#el("div", "fileBar");
    const sel = this.#el("select");
    for (const n of Object.keys(this.#files)) {
      const o = this.#el("option", "", n);
      o.value = n;
      sel.append(o);
    }
    if (this.#files[this.#sourceFile] === void 0) this.#sourceFile = Object.keys(this.#files)[0] ?? "";
    sel.value = this.#sourceFile;
    sel.addEventListener("change", () => {
      this.#sourceFile = sel.value;
      this.#render();
    });
    const isManifest = this.#sourceFile.endsWith(".ograf.json");
    bar.append(this.#el("span", "", `${tr4("file")}:`), sel, this.#btn(tr4("addFile"), () => void this.#addFile()), this.#btn(tr4("delFile"), () => {
      const n = this.#sourceFile;
      const { [n]: _gone, ...rest2 } = this.#files;
      this.#files = rest2;
      this.#sourceFile = "";
      this.#markDirty();
      this.#render();
    }, "", isManifest));
    const upload = this.#el("label", "b", tr4("upload"));
    const up = this.#el("input");
    up.type = "file";
    up.style.display = "none";
    up.addEventListener("change", () => {
      const f = up.files?.[0];
      up.value = "";
      if (f) void this.#uploadFile(f);
    });
    upload.append(up);
    bar.append(upload);
    if (isBinaryName(this.#sourceFile)) {
      const content = this.#files[this.#sourceFile] ?? "";
      const info = this.#el("div", "fields");
      info.append(this.#el("div", "status", tr4("binaryInfo", {
        kb: String(Math.round(content.length * 3 / 4 / 1024))
      })));
      const ext = this.#sourceFile.slice(this.#sourceFile.lastIndexOf(".") + 1).toLowerCase();
      if ([
        "png",
        "jpg",
        "jpeg",
        "webp",
        "gif"
      ].includes(ext)) {
        const img = this.#el("img");
        img.src = `data:image/${ext === "jpg" ? "jpeg" : ext};base64,${content.replace(/^base64:/, "")}`;
        img.style.cssText = "max-width:420px;max-height:260px;background:#444;border-radius:0;align-self:flex-start";
        info.append(img);
      }
      box.append(bar, info);
      return box;
    }
    const ta = this.#el("textarea");
    ta.spellcheck = false;
    ta.value = this.#files[this.#sourceFile] ?? "";
    if (isDesigner(this.#files) && (this.#sourceFile === `${this.#selected}.js` || this.#sourceFile === "scene.json")) {
      ta.readOnly = true;
      box.append(this.#el("div", "status", tr4("generated")));
    }
    ta.addEventListener("input", () => {
      this.#files = {
        ...this.#files,
        [this.#sourceFile]: ta.value
      };
      this.#markDirty();
    });
    ta.addEventListener("keydown", (e) => {
      if (e.key === "Tab") {
        e.preventDefault();
        const s = ta.selectionStart;
        ta.setRangeText("  ", s, ta.selectionEnd, "end");
        ta.dispatchEvent(new Event("input"));
      }
    });
    box.append(bar, ta);
    return box;
  }
  async #uploadFile(f) {
    const name = f.name.replace(/[^A-Za-z0-9._-]/g, "-");
    const bytes = new Uint8Array(await f.arrayBuffer());
    const content = bytesToFiles({
      [name]: bytes
    })[name];
    this.#files = {
      ...this.#files,
      [name]: content
    };
    this.#sourceFile = name;
    this.#markDirty();
    this.#render();
  }
  async #addFile() {
    const name = await promptDialog(tr4("askFile"));
    const n = (name ?? "").trim();
    if (!n || this.#files[n] !== void 0) return;
    this.#files = {
      ...this.#files,
      [n]: ""
    };
    this.#sourceFile = n;
    this.#markDirty();
    this.#render();
  }
};
if (!customElements.get("omp-ograf-library")) customElements.define("omp-ograf-library", OmpOgrafLibrary);

// ui/modules/newscut/logic.ts
var TRACKS = [
  "v",
  "a1",
  "a2"
];
var clipLen = (c) => c.out - c.in;
var clipEnd = (c) => c.at + clipLen(c);
var timelineLength = (clips) => clips.reduce((n, c) => Math.max(n, clipEnd(c)), 0);
function fitFades(c) {
  const len = clipLen(c);
  const fadeIn = Math.min(c.fadeIn ?? 0, len);
  const fadeOut = Math.min(c.fadeOut ?? 0, len - fadeIn);
  return {
    ...c,
    fadeIn: fadeIn || void 0,
    fadeOut: fadeOut || void 0
  };
}
function splitAt(clips, pos, tracks, id) {
  const links = /* @__PURE__ */ new Map();
  return clips.flatMap((c) => {
    if (!tracks.includes(c.track) || pos <= c.at || pos >= clipEnd(c)) return [
      c
    ];
    const cut = c.in + (pos - c.at);
    let link = c.link;
    if (link) {
      if (!links.has(link)) links.set(link, id());
      link = links.get(link);
    }
    return [
      fitFades({
        ...c,
        out: cut,
        fadeOut: void 0
      }),
      fitFades({
        ...c,
        id: id(),
        in: cut,
        at: pos,
        fadeIn: void 0,
        link
      })
    ];
  });
}
function newClips(sel, tracks, at, id) {
  const link = tracks.length > 1 ? id() : void 0;
  return tracks.map((track) => ({
    id: id(),
    track,
    ref: sel.ref,
    in: sel.in,
    out: sel.out,
    at,
    link
  }));
}
function insert(clips, sel, tracks, at, id) {
  const ripple = tracks.includes("a2") ? [
    "a2"
  ] : [
    "v",
    "a1"
  ];
  const len = sel.out - sel.in;
  const split = splitAt(clips, at, ripple, id);
  return [
    ...split.map((c) => ripple.includes(c.track) && c.at >= at ? {
      ...c,
      at: c.at + len
    } : c),
    ...newClips(sel, tracks, at, id)
  ];
}
function overwrite(clips, sel, tracks, at, id) {
  const end2 = at + (sel.out - sel.in);
  const split = splitAt(splitAt(clips, at, tracks, id), end2, tracks, id);
  return [
    ...split.filter((c) => !tracks.includes(c.track) || clipEnd(c) <= at || c.at >= end2),
    ...newClips(sel, tracks, at, id)
  ];
}
var partners = (clips, c) => new Set(clips.filter((x) => x.id === c.id || c.link && x.link === c.link).map((x) => x.id));
function remove(clips, clipId, ripple) {
  const c = clips.find((x) => x.id === clipId);
  if (!c) return clips;
  const gone = partners(clips, c);
  const rest2 = clips.filter((x) => !gone.has(x.id));
  if (!ripple || c.track === "a2") return rest2;
  const end2 = clipEnd(c);
  const main = rest2.filter((x) => x.track !== "a2");
  if (main.some((x) => x.at < end2 && clipEnd(x) > c.at)) return rest2;
  return rest2.map((x) => x.track !== "a2" && x.at >= end2 ? {
    ...x,
    at: x.at - clipLen(c)
  } : x);
}
function overlaps(clips) {
  return TRACKS.some((t3) => {
    const own = clips.filter((c) => c.track === t3).sort((a, b) => a.at - b.at);
    return own.some((c, i) => i > 0 && c.at < clipEnd(own[i - 1]));
  });
}
function change(clips, clipId, patch) {
  const c = clips.find((x) => x.id === clipId);
  if (!c) return null;
  const ids = partners(clips, c);
  const dIn = (patch.in ?? c.in) - c.in, dOut = (patch.out ?? c.out) - c.out, dAt = (patch.at ?? c.at) - c.at;
  let bad = false;
  const next = clips.map((x) => {
    if (!ids.has(x.id)) return x;
    const y = {
      ...x,
      in: x.in + dIn,
      out: x.out + dOut,
      at: x.at + dAt
    };
    if (x.id === c.id) {
      for (const k of [
        "gainDb",
        "fadeIn",
        "fadeOut"
      ]) {
        if (patch[k] !== void 0) y[k] = patch[k] || void 0;
      }
    }
    if (y.in < 0 || y.out <= y.in || y.at < 0 || (y.fadeIn ?? 0) < 0 || (y.fadeOut ?? 0) < 0) bad = true;
    return fitFades(y);
  });
  return bad || overlaps(next) ? null : next;
}
function standsAlone(clips, group) {
  if (group.some((c) => c.track === "a2")) return false;
  const ids = new Set(group.map((c) => c.id));
  const start = Math.min(...group.map((c) => c.at)), end2 = Math.max(...group.map(clipEnd));
  return !clips.some((x) => x.track !== "a2" && !ids.has(x.id) && x.at < end2 && clipEnd(x) > start);
}
function trim(clips, clipId, side, delta, ripple, frames) {
  const c = clips.find((x) => x.id === clipId);
  if (!c) return clips;
  const ids = partners(clips, c);
  const group = clips.filter((x) => ids.has(x.id));
  const end2 = Math.max(...group.map(clipEnd));
  const follow = ripple && standsAlone(clips, group);
  for (let d = Math.round(delta); d !== 0; d -= Math.sign(d)) {
    const grow = side === "out" ? d : -d;
    let bad = false;
    const next = clips.map((x) => {
      if (!ids.has(x.id)) return follow && x.track !== "a2" && x.at >= end2 ? {
        ...x,
        at: x.at + grow
      } : x;
      const y = side === "out" ? {
        ...x,
        out: x.out + d
      } : {
        ...x,
        in: x.in + d,
        at: follow ? x.at : x.at + d
      };
      if (y.in < 0 || y.at < 0 || y.out <= y.in || frames !== void 0 && y.out > Math.max(frames, x.out)) bad = true;
      return fitFades(y);
    });
    if (!bad && !overlaps(next)) return next;
  }
  return clips;
}
function move(clips, clipId, at, pointer, free, id) {
  const c = clips.find((x) => x.id === clipId);
  if (!c) return null;
  const ids = partners(clips, c);
  const group = clips.filter((x) => ids.has(x.id));
  if (free || !standsAlone(clips, group)) {
    return change(clips, clipId, {
      at: Math.max(0, Math.round(at), c.at - Math.min(...group.map((x) => x.at)))
    });
  }
  const start = Math.min(...group.map((x) => x.at)), len = Math.max(...group.map(clipEnd)) - start;
  const rest2 = clips.filter((x) => !ids.has(x.id));
  const edges = [
    0,
    ...rest2.filter((x) => x.track !== "a2").flatMap((x) => [
      x.at,
      clipEnd(x)
    ])
  ];
  const edge = edges.reduce((a, b) => Math.abs(b - pointer) < Math.abs(a - pointer) ? b : a);
  const target = edge >= start + len ? edge - len : edge;
  if (target === start) return clips;
  const closed = rest2.map((x) => x.track !== "a2" && x.at >= start + len ? {
    ...x,
    at: x.at - len
  } : x);
  const open = splitAt(closed, target, [
    "v",
    "a1"
  ], id).map((x) => x.track !== "a2" && x.at >= target ? {
    ...x,
    at: x.at + len
  } : x);
  const next = [
    ...open,
    ...group.map((x) => ({
      ...x,
      at: target + x.at - start
    }))
  ];
  return overlaps(next) ? null : next;
}
function unlink(clips, clipId) {
  const c = clips.find((x) => x.id === clipId);
  return c?.link ? clips.map((x) => x.link === c.link ? {
    ...x,
    link: void 0
  } : x) : clips;
}
function segmentFor(frame, segFrames) {
  return {
    index: Math.floor(frame / segFrames),
    local: frame % segFrames
  };
}
function timecode(frame, num3, den) {
  const fps = Math.round(num3 / den);
  const p = (n) => String(n).padStart(2, "0");
  const s = Math.floor(frame / fps);
  return `${p(Math.floor(s / 3600))}:${p(Math.floor(s / 60) % 60)}:${p(s % 60)}:${p(frame % fps)}`;
}

// ui/modules/newscut/keys-logic.ts
function keyAction(e) {
  if (e.altKey) return null;
  const k = e.key.length === 1 ? e.key.toLowerCase() : e.key;
  if (e.ctrlKey || e.metaKey) {
    if (k === "z") return {
      kind: e.shiftKey ? "redo" : "undo"
    };
    if (k === "y") return {
      kind: "redo"
    };
    if (k === "s") return {
      kind: "save"
    };
    return null;
  }
  switch (k) {
    case " ":
    case "MediaPlayPause":
      return {
        kind: "playPause"
      };
    case "k":
    case "MediaStop":
    case "Escape":
      return {
        kind: "stop"
      };
    case "l":
      return {
        kind: "play"
      };
    case "j":
      return {
        kind: "second",
        dir: -1
      };
    case "Enter":
      return {
        kind: "live"
      };
    case "i":
      return {
        kind: "markIn"
      };
    case "o":
      return {
        kind: "markOut"
      };
    case "ArrowLeft":
      return {
        kind: "step",
        frames: e.shiftKey ? -10 : -1
      };
    case "ArrowRight":
      return {
        kind: "step",
        frames: e.shiftKey ? 10 : 1
      };
    case "ArrowUp":
      return {
        kind: "cut",
        dir: -1
      };
    case "ArrowDown":
      return {
        kind: "cut",
        dir: 1
      };
    case "Home":
      return {
        kind: "jump",
        to: "start"
      };
    case "End":
      return {
        kind: "jump",
        to: "end"
      };
    case "Delete":
    case "Backspace":
      return {
        kind: e.shiftKey ? "deleteRipple" : "delete"
      };
    default:
      return null;
  }
}
function nextCut(edges, position, dir) {
  const sorted = [
    .../* @__PURE__ */ new Set([
      0,
      ...edges
    ])
  ].sort((a, b) => a - b);
  const hit = dir < 0 ? sorted.filter((e) => e < position).pop() : sorted.find((e) => e > position);
  return hit ?? position;
}
var nextRate = (rate) => rate >= 4 ? 1 : rate * 2;

// ui/modules/newscut/view.ts
var FORMATS = [
  [
    "1080p25",
    25,
    1,
    1920,
    1080
  ],
  [
    "1080p50",
    50,
    1,
    1920,
    1080
  ],
  [
    "720p50",
    50,
    1,
    1280,
    720
  ],
  [
    "1080p29.97",
    3e4,
    1001,
    1920,
    1080
  ],
  [
    "1080p30",
    30,
    1,
    1920,
    1080
  ]
];
function el(tag, css = "", text = "") {
  const e = document.createElement(tag);
  if (css) e.style.cssText = css;
  if (text) e.textContent = text;
  return e;
}
function btn(text, role, onClick) {
  const b = el("button", "", text);
  b.type = "button";
  b.setAttribute("data-role", role);
  b.addEventListener("click", onClick);
  return b;
}
var DIM = "color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);";
var BOX = "border:1px solid var(--omp-border);border-radius:0;padding:8px;box-sizing:border-box;min-width:0;";
var ROW = "display:flex;gap:6px;align-items:center;flex-wrap:wrap;";
var COL = "display:flex;flex-direction:column;min-height:0;";
function fitScreen(...children) {
  const slot = el("div", "flex:1;min-height:50px;container-type:size;display:flex;align-items:center;justify-content:center;");
  const screen = el("div", "position:relative;width:min(100cqw, calc(100cqh * 16 / 9));aspect-ratio:16/9;");
  screen.append(...children);
  slot.append(screen);
  return {
    slot,
    screen
  };
}
var uid = () => Math.random().toString(36).slice(2, 10) + Date.now().toString(36).slice(-4);
async function call(method, path, body) {
  try {
    const blob = body instanceof Blob;
    const res = await apiFetch(`${API}${path}`, {
      method,
      headers: body === void 0 || blob ? void 0 : {
        "Content-Type": "application/json"
      },
      body: body === void 0 ? void 0 : blob ? body : JSON.stringify(body)
    });
    const data = await res.json().catch(() => ({}));
    return {
      ok: res.ok,
      status: res.status,
      data,
      error: data.problems?.join(" \xB7 ") || data.error || `HTTP ${res.status}`
    };
  } catch (e) {
    return {
      ok: false,
      status: 0,
      data: {},
      error: String(e)
    };
  }
}
var toastError = (text) => showToast(t("nc.error", {
  p0: text
}));
function download(name, data) {
  const a = document.createElement("a");
  a.href = URL.createObjectURL(new Blob([
    JSON.stringify(data, null, 2)
  ], {
    type: "application/json"
  }));
  a.download = name.replace(/[^\w.-]+/g, "_");
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(a.href), 5e3);
}
var SegmentPlayer = class {
  video = el("video", "width:100%;aspect-ratio:16/9;background:#000;display:block;");
  frame = 0;
  #index = -1;
  #time = 0;
  #proxy = null;
  #rate = {
    num: 25,
    den: 1
  };
  onFrame = () => {
  };
  constructor() {
    this.video.preload = "auto";
    this.video.setAttribute("data-role", "nc-source-video");
    this.video.addEventListener("timeupdate", () => {
      if (!this.#proxy || this.video.paused) return;
      this.frame = this.#index * this.#proxy.segFrames + Math.floor(this.video.currentTime * this.#fps() + 1e-3);
      this.onFrame();
    });
    this.video.addEventListener("ended", () => {
      if (!this.#proxy) return;
      const next = (this.#index + 1) * this.#proxy.segFrames;
      if (next < this.#proxy.frames) {
        this.seek(next);
        void this.video.play().catch(() => {
        });
      }
    });
  }
  #fps = () => this.#rate.num / this.#rate.den;
  load(proxy, rate) {
    const other = this.#proxy?.key !== proxy.key;
    this.#proxy = proxy;
    this.#rate = rate;
    if (other) {
      this.#index = -1;
      this.frame = 0;
    }
    if (this.#index < 0 && proxy.frames > 0) this.seek(this.frame);
  }
  clear() {
    this.#proxy = null;
    this.#index = -1;
    this.frame = 0;
    this.video.removeAttribute("src");
    this.video.load();
  }
  seek(frame) {
    const p = this.#proxy;
    if (!p || p.frames === 0) return;
    this.frame = Math.max(0, Math.min(p.frames - 1, Math.round(frame)));
    const { index, local } = segmentFor(this.frame, p.segFrames);
    this.#time = (local + 0.5) / this.#fps();
    if (index !== this.#index) {
      if (this.#index >= 0) this.#holdLastFrame();
      this.#index = index;
      this.video.src = mediaUrl(`${p.key}/${index}.mp4`);
      this.video.addEventListener("loadedmetadata", () => this.video.currentTime = this.#time, {
        once: true
      });
    } else {
      this.video.currentTime = this.#time;
    }
    this.onFrame();
  }
  // Beim Stückwechsel zeigt das Video kurz Schwarz, bis das neue Stück ein Bild hat: das letzte Bild als Platzhalter (poster) halten.
  #holdLastFrame() {
    const v = this.video;
    if (v.readyState < 2 || !v.videoWidth) return;
    try {
      this.#canvas ??= document.createElement("canvas");
      this.#canvas.width = v.videoWidth;
      this.#canvas.height = v.videoHeight;
      this.#canvas.getContext("2d").drawImage(v, 0, 0);
      v.poster = this.#canvas.toDataURL("image/jpeg", 0.8);
    } catch {
    }
  }
  #canvas = null;
  toggle() {
    if (this.video.paused) void this.video.play().catch(() => {
    });
    else this.video.pause();
  }
};
var LiveLane = class {
  seg = new SegmentPlayer();
  audio = new Audio();
  // Material-Ton: zwei Elemente im Wechsel, damit an den Stückgrenzen des Proxys keine Lücke entsteht
  mat = new GaplessAudio((key, seg) => mediaUrl(`${key}/${seg}.mp4`));
  constructor() {
    this.audio.preload = "auto";
  }
  stop() {
    this.seg.video.pause();
    this.audio.pause();
    this.mat.pause();
  }
  clear() {
    this.stop();
    this.seg.clear();
    this.mat.clear();
    this.audio.removeAttribute("src");
  }
};
function startMeter(stream, bar, text) {
  const ctx2 = new AudioContext();
  const an = ctx2.createAnalyser();
  an.fftSize = 2048;
  ctx2.createMediaStreamSource(stream).connect(an);
  const buf = new Float32Array(an.fftSize);
  let raf = 0, hold = -Infinity, holdAt = 0;
  const tick = () => {
    an.getFloatTimeDomainData(buf);
    let peak = 0;
    for (const v of buf) peak = Math.max(peak, Math.abs(v));
    const db = peak > 0 ? 20 * Math.log10(peak) : -Infinity;
    const now = performance.now();
    if (db >= hold || now - holdAt > 1500) {
      hold = db;
      holdAt = now;
    }
    bar.style.width = `${Math.max(0, Math.min(100, (db + 60) / 60 * 100))}%`;
    bar.style.background = db >= -3 ? "#ef5350" : db >= -12 ? "#fdd835" : "#43a047";
    text.textContent = Number.isFinite(hold) ? `${hold.toFixed(1)} dB` : "\u2212\u221E dB";
    raf = requestAnimationFrame(tick);
  };
  tick();
  return () => {
    cancelAnimationFrame(raf);
    void ctx2.close();
    bar.style.width = "0";
    text.textContent = "";
  };
}
var NewsCutView = class extends HTMLElement {
  #data = null;
  #sources = /* @__PURE__ */ new Map();
  #dirty = false;
  #selected = "";
  // Rückgängig/Wiederholen: Stände der Zeitleiste (je Änderung einer, auch über Speichern hinweg)
  #undo = [];
  #redo = [];
  #lastClips = [];
  // Bereich, auf den die Tastatur wirkt (zuletzt angeklickt, im Kopf des Bereichs markiert)
  #focus = "source";
  #focusBoxes = {};
  #playButton = null;
  #playingBoxes = {};
  #cursor = 0;
  #current = null;
  #markIn = 0;
  #markOut = 0;
  #player = new SegmentPlayer();
  #proxyTimer;
  #jobTimer;
  #recorder = null;
  // Live-Vorschau der Zeitleiste (ohne Rendern): Bildspur im Monitor, Tonspuren in eigenen Playern.
  #live = null;
  #liveButton = null;
  #scale = 1;
  // Pegelanzeige der Voice-over-Aufnahme (feste Größe, springt nicht)
  #meterBar = el("div", "height:100%;width:0;background:#43a047;");
  #meterText = el("span", DIM + "display:inline-block;width:5.5em;text-align:right;font-family:ui-monospace,monospace;");
  #meterStop = null;
  #previewShown = "";
  #previewRev = -1;
  // Überlagerung der Ausgabe, wenn die gerenderte Vorschau nicht (mehr) zur Zeitleiste passt (Overlay: kein Layoutsprung)
  #outStale = el("div", "position:absolute;left:0;right:0;top:0;padding:6px 8px;display:none;gap:8px;align-items:center;flex-wrap:wrap;background:rgba(0,0,0,0.72);color:#fff;font-size:12px;");
  // Laufendes Ziehen in der Zeitleiste: Vorschau der Clips bei eingefrorenem Maßstab.
  #drag = null;
  // Bild an der gezogenen Kante: schwebt über der Oberfläche (verschiebt nichts), eigener Player.
  #trimPlayer = new SegmentPlayer();
  #trimBox = null;
  #trimProxies = /* @__PURE__ */ new Map();
  // Vorschaubilder in der Zeitleiste: je Quelle einmal den Proxy-Stand holen (Schlüssel für /media/<key>/thumb/<frame>).
  #thumbAsked = /* @__PURE__ */ new Set();
  #trimWanted = null;
  // Bild an der Einfügemarke (rote Linie): fester Monitor neben der Zeitleiste.
  #cursorPlayer = new SegmentPlayer();
  #cursorWanted = null;
  #gfx = Object.assign(new GfxOverlay(), {
    rendererNote: t("nc.gfxRendererMark")
  });
  #templates = [];
  #selectedGfx = "";
  #gfxForm = null;
  #cursorLabel = el("div", DIM + "min-height:2.6em;font-family:ui-monospace,monospace;");
  // Teile des Editors, die einzeln neu gezeichnet werden
  #state = el("span", DIM + "min-width:110px;");
  #sourceList = el("div", "overflow-y:auto;flex:1;min-height:0;");
  #sourceInfo = el("div", DIM + "min-height:2.6em;");
  #marks = el("div", "font-family:ui-monospace,monospace;font-size:var(--omp-font-size-sm);min-height:1.4em;");
  #scrub = el("input", "width:100%;margin:4px 0;box-sizing:border-box;min-width:0;");
  #timeline = el("div", "overflow-x:auto;");
  #inspector = el("div", BOX + "width:100%;flex:0 1 110px;min-height:50px;overflow:auto;");
  #preview = el("video", "width:100%;aspect-ratio:16/9;background:#000;display:block;");
  #previewFollow = false;
  #previewRaf = 0;
  #jobs = el("div", DIM + "min-height:3em;");
  #direct = el("div", DIM + "min-height:1.4em;");
  #signTimer = 0;
  connectedCallback() {
    document.addEventListener("keydown", this.#onKey, true);
    const sign2 = () => void ensureSigned().catch(() => void 0);
    sign2();
    this.#signTimer = window.setInterval(sign2, 20 * 6e4);
    if (!this.#previewFollow) this.#followPreview();
    deckTabRegister("newscut", "News Cut", this);
    this.style.cssText = "display:flex;flex-direction:column;gap:8px;box-sizing:border-box;width:100%;height:100%;overflow:auto;padding:12px 16px 56px;";
    this.tabIndex = -1;
    if (this.#data) void this.#pollJobs();
    else void this.#showList();
  }
  disconnectedCallback() {
    clearInterval(this.#signTimer);
    document.removeEventListener("keydown", this.#onKey, true);
    this.#closeGfxDialog("keep");
    this.#stopLive();
    this.#preview.pause();
    deckTabUnregister("newscut");
    clearTimeout(this.#deckTimer);
    clearTimeout(this.#proxyTimer);
    clearTimeout(this.#jobTimer);
    this.#player.video.pause();
    this.#preview.pause();
    this.#recorder?.stop();
    this.#hideTrimFrame();
  }
  #showTrimFrame(ref, frame, label, x, y) {
    const rate = this.#sources.get(ref)?.rate ?? this.#data.project.rate;
    if (!this.#trimBox) {
      const box = el("div", "position:fixed;z-index:50;width:320px;pointer-events:none;background:#000;border:1px solid var(--omp-border);border-radius:0;box-shadow:0 8px 24px rgba(0,0,0,.6);");
      box.setAttribute("data-role", "nc-trim-frame");
      this.#trimPlayer.video.setAttribute("data-role", "nc-trim-video");
      this.#trimPlayer.video.muted = true;
      box.append(this.#trimPlayer.video, el("div", "color:#fff;font-family:ui-monospace,monospace;font-size:var(--omp-font-size-xs);padding:2px 6px;"));
      document.body.append(box);
      this.#trimBox = box;
    }
    this.#trimBox.lastElementChild.textContent = `${label} ${timecode(frame, rate.num, rate.den)}`;
    this.#trimBox.style.left = `${Math.max(4, Math.min(innerWidth - 330, x - 160))}px`;
    this.#trimBox.style.top = `${Math.max(4, y - 220)}px`;
    const asked = this.#trimWanted?.ref === ref;
    this.#trimWanted = {
      ref,
      frame,
      rate
    };
    this.#loadFrame(this.#trimPlayer, () => this.#trimWanted, asked);
  }
  // Zeigt das verlangte Einzelbild; die Vorschau der Quelle wird bei Bedarf geholt (`asked`: Anfrage läuft schon).
  #loadFrame(player, wanted, asked) {
    const now = wanted();
    const known = this.#trimProxies.get(now.ref);
    if (known) {
      player.load(known, now.rate);
      player.seek(now.frame);
      return;
    }
    if (asked) return;
    player.clear();
    void call("POST", "/proxy", {
      ref: now.ref
    }).then((r) => {
      const later = wanted();
      if (!r.ok || !later || later.ref !== now.ref) return;
      if (r.data.proxy.state === "done") this.#trimProxies.set(now.ref, r.data.proxy);
      player.load(r.data.proxy, later.rate);
      player.seek(later.frame);
    });
  }
  // Bild der Bildspur an der Einfügemarke; in einer Lücke oder am Ende schwarz.
  #showCursorFrame() {
    const p = this.#data.project;
    const c = p.doc.clips.find((x) => x.track === "v" && this.#cursor >= x.at && this.#cursor < clipEnd(x));
    const at = `${t("nc.cursor")} ${timecode(this.#cursor, p.rate.num, p.rate.den)}`;
    if (!c) {
      this.#cursorWanted = null;
      this.#cursorPlayer.clear();
      this.#cursorLabel.textContent = `${at} \xB7 ${t("nc.noPicture")}`;
      return;
    }
    const rate = this.#sources.get(c.ref)?.rate ?? p.rate;
    const frame = c.in + (this.#cursor - c.at);
    const before = this.#cursorWanted;
    if (before?.ref === c.ref && before.frame === frame) return;
    this.#cursorWanted = {
      ref: c.ref,
      frame,
      rate
    };
    this.#cursorLabel.textContent = `${at} \xB7 ${this.#sources.get(c.ref)?.title ?? c.ref}`;
    this.#loadFrame(this.#cursorPlayer, () => this.#cursorWanted, before?.ref === c.ref && !this.#trimProxies.has(c.ref));
  }
  #hideTrimFrame() {
    this.#trimBox?.remove();
    this.#trimBox = null;
    this.#trimWanted = null;
    this.#trimPlayer.clear();
  }
  // ---- Projektliste --------------------------------------------------------
  async #showList() {
    this.#stopLive();
    this.#deckChanged();
    this.#data = null;
    clearTimeout(this.#proxyTimer);
    clearTimeout(this.#jobTimer);
    const r = await call("GET", "/projects");
    this.replaceChildren(el("h2", "margin:0 0 8px;", t("nc.title")));
    if (!r.ok) {
      this.append(el("div", "color:var(--omp-error);", t("nc.error", {
        p0: r.error
      })));
      return;
    }
    const name = el("input", "min-width:260px;");
    name.placeholder = t("nc.name");
    name.setAttribute("data-role", "nc-new-title");
    const format = el("select");
    FORMATS.forEach((f, i) => format.appendChild(new Option(f[0], String(i))));
    const create = btn(t("nc.create"), "nc-create", async () => {
      const [, num3, den, width, height] = FORMATS[Number(format.value)];
      const res = await call("POST", "/projects", {
        title: name.value,
        rate: {
          num: num3,
          den
        },
        width,
        height
      });
      if (res.ok) void this.#openProject(res.data.id);
      else toastError(res.error);
    });
    create.className = "omp-btn-primary";
    const form = el("div", ROW + "margin-bottom:12px;");
    form.append(el("span", "", t("nc.new")), name, format, create);
    this.append(form);
    if (r.data.projects.length === 0) this.append(el("div", DIM, t("nc.noProjects")));
    for (const p of r.data.projects) {
      const row = el("div", ROW + "padding:6px 0;border-bottom:1px solid var(--omp-border);");
      row.append(el("span", "flex:1;min-width:200px;", p.title), el("span", DIM, `${timecode(timelineLength(p.doc.clips), p.rate.num, p.rate.den)} \xB7 ${t("nc.updated")}: ${new Date(p.updatedAt).toLocaleString(dateLocale())} ${p.updatedBy}`), btn(t("nc.open"), "nc-open", () => void this.#openProject(p.id)), btn(t("nc.delete"), "nc-delete", async () => {
        if (!await confirmDialog(t("nc.deleteAsk", {
          p0: p.title
        }))) return;
        const res = await call("DELETE", `/projects/${p.id}`);
        if (!res.ok) toastError(res.error);
        void this.#showList();
      }));
      this.append(row);
    }
  }
  // ---- Editor --------------------------------------------------------------
  async #openProject(id) {
    const r = await call("GET", `/projects/${id}`);
    if (!r.ok) return toastError(r.error);
    this.#data = r.data;
    this.#sources = new Map(Object.entries(r.data.sources));
    this.#dirty = false;
    this.#selected = "";
    this.#undo = [];
    this.#redo = [];
    this.#lastClips = structuredClone(r.data.project.doc.clips);
    this.#selectedGfx = "";
    this.#gfx.clear();
    void listTemplates().then((tp) => {
      this.#templates = tp;
      this.#gfxFill();
      if (this.#data) this.#renderTimeline();
    });
    this.#current = null;
    this.#cursor = timelineLength(r.data.project.doc.clips);
    this.#previewShown = "";
    this.#preview.removeAttribute("src");
    this.#player.clear();
    this.#buildEditor();
    this.#renderAll();
    void this.#loadSources("");
    void this.#pollJobs();
  }
  #buildEditor() {
    const p = this.#data.project;
    const head = el("div", ROW + "flex-shrink:0;");
    const title = el("input", "min-width:280px;font-weight:600;");
    title.value = p.title;
    title.setAttribute("data-role", "nc-title");
    title.addEventListener("input", () => {
      p.title = title.value;
      this.#touch();
    });
    const save = btn(t("nc.save"), "nc-save", () => void this.#save());
    save.className = "omp-btn-primary";
    head.append(btn(t("nc.back"), "nc-back", async () => {
      if (this.#dirty && !await confirmDialog(t("nc.unsaved"))) return;
      void this.#showList();
    }), title, save, this.#state);
    const search = el("input", "width:100%;box-sizing:border-box;margin-bottom:4px;");
    search.placeholder = t("nc.search");
    search.addEventListener("input", () => void this.#loadSources(search.value));
    const material = el("div", BOX + COL + "width:clamp(180px,14vw,260px);flex-shrink:0;");
    material.append(el("div", "font-weight:600;margin-bottom:4px;", t("nc.sources")), search, this.#sourceList);
    this.#scrub.type = "range";
    this.#scrub.min = "0";
    this.#scrub.max = "0";
    this.#scrub.setAttribute("data-role", "nc-scrub");
    this.#scrub.addEventListener("input", () => {
      this.#player.video.pause();
      this.#player.seek(Number(this.#scrub.value));
    });
    this.#player.onFrame = () => this.#renderMarks();
    this.#player.video.addEventListener("play", () => this.#onlyPlay("source"));
    for (const ev of [
      "play",
      "pause"
    ]) {
      this.#player.video.addEventListener(ev, () => {
        this.#showPlaying();
        this.#deckChanged();
      });
    }
    const transport = el("div", ROW);
    transport.append(btn("\u22121", "nc-step-back", () => this.#step(-1)), this.#playButton = btn(t("nc.play"), "nc-play", () => this.#player.toggle()), btn("+1", "nc-step", () => this.#step(1)), btn(t("nc.markIn"), "nc-mark-in", () => this.#mark("in")), btn(t("nc.markOut"), "nc-mark-out", () => this.#mark("out")));
    const actions = el("div", ROW + "margin-top:6px;");
    actions.append(btn(t("nc.insertAV"), "nc-insert", () => this.#add("insert", [
      "v",
      "a1"
    ])), btn(t("nc.overAV"), "nc-overwrite", () => this.#add("over", [
      "v",
      "a1"
    ])), btn(t("nc.overV"), "nc-broll", () => this.#add("over", [
      "v"
    ])), btn(t("nc.addAtmo"), "nc-atmo", () => this.#add("over", [
      "a2"
    ])));
    const source = el("div", BOX + COL + "flex:1;min-width:280px;");
    source.append(el("div", "font-weight:600;margin-bottom:4px;", t("nc.source")), fitScreen(this.#player.video).slot, this.#scrub, this.#marks, this.#sourceInfo, transport, actions);
    this.#preview.controls = true;
    this.#preview.setAttribute("data-role", "nc-preview-video");
    const outputs = el("div", ROW);
    outputs.append(btn(t("nc.preview"), "nc-preview", () => void this.#render("preview")), btn(t("nc.renderMxf"), "nc-render-mxf", () => void this.#render("mxf")), btn(t("nc.renderMp4"), "nc-render-mp4", () => void this.#render("mp4")), btn(t("nc.otio"), "nc-otio", () => void this.#export("otio", "otio")), btn(t("nc.playout"), "nc-playout", () => void this.#export("playout", "playout.json")), btn(t("nc.toPlayout"), "nc-to-playout", () => void this.#toPlayout()));
    const out = el("div", BOX + COL + "flex:1;min-width:280px;");
    this.#outStale.setAttribute("data-role", "nc-out-stale");
    const outScreen = fitScreen(this.#preview, this.#outStale);
    out.append(el("div", "font-weight:600;margin-bottom:4px;", t("nc.output")), outScreen.slot, outputs, this.#jobs, this.#direct);
    const top = el("div", "display:flex;gap:8px;align-items:stretch;flex:5 1 0;min-height:280px;");
    top.append(material, source, out);
    const tools = el("div", ROW + "margin-bottom:4px;");
    const latency = el("input", "width:70px;");
    latency.type = "number";
    latency.value = localStorage.getItem("omp-newscut-latency") ?? "0";
    latency.addEventListener("change", () => localStorage.setItem("omp-newscut-latency", latency.value));
    const record = btn(t("nc.record"), "nc-record", () => void this.#toggleRecording(record, Number(latency.value) || 0));
    const live = btn(t("nc.livePlay"), "nc-live", () => this.#live ? this.#stopLive() : void this.#startLive(false));
    live.style.minWidth = "190px";
    live.title = t("nc.liveHint");
    this.#liveButton = live;
    record.style.minWidth = "220px";
    const meter = el("div", "display:inline-block;width:140px;height:10px;background:rgba(128,128,128,0.25);border-radius:0;overflow:hidden;vertical-align:middle;");
    meter.setAttribute("data-role", "nc-vo-meter");
    meter.title = t("nc.meterHint");
    meter.append(this.#meterBar);
    this.#meterText.textContent = "";
    tools.append(el("span", "font-weight:600;", t("nc.timeline")), live, this.#gfxAddControl(), this.#rmBtn, btn(t("nc.toEnd"), "nc-cursor-end", () => {
      this.#cursor = timelineLength(p.doc.clips);
      this.#renderTimeline();
    }), record, meter, this.#meterText, el("span", DIM, t("nc.latency")), latency);
    const line = el("div", BOX + "flex:1;min-width:0;min-height:0;overflow:auto;");
    line.append(tools, this.#timeline);
    const bottom = el("div", "display:flex;gap:8px;align-items:stretch;flex:4 1 0;min-height:270px;");
    this.#cursorPlayer.video.setAttribute("data-role", "nc-cursor-video");
    this.#cursorPlayer.video.muted = true;
    this.#cursorWanted = null;
    this.#cursorPlayer.clear();
    const side = el("div", "display:flex;flex-direction:column;gap:8px;min-height:0;width:clamp(300px,28vw,560px);flex-shrink:0;");
    const monitor = el("div", BOX + COL + "flex:1 1 0;min-height:130px;overflow:hidden;");
    const mon = fitScreen(this.#cursorPlayer.video, this.#gfx.el);
    const monScreen = mon.screen;
    monScreen.addEventListener("click", () => this.#stopLive());
    monitor.append(el("div", "font-weight:600;margin-bottom:4px;", t("nc.monitor")), mon.slot, this.#cursorLabel);
    side.append(monitor, this.#inspector);
    bottom.append(line, side);
    this.replaceChildren(head, top, bottom);
    this.#playingBoxes = {
      source,
      output: out,
      live: monitor
    };
    this.#showPlaying();
    this.#focusBoxes = {
      source,
      output: out,
      timeline: line
    };
    for (const [area, box, title2] of [
      [
        "source",
        source,
        source.firstElementChild
      ],
      [
        "output",
        out,
        out.firstElementChild
      ],
      [
        "timeline",
        line,
        tools.firstElementChild
      ]
    ]) {
      box.addEventListener("pointerdown", () => this.#setFocusArea(area), {
        capture: true
      });
      const badge = el("span", "margin-left:8px;padding:0 6px;font-size:var(--omp-font-size-xs);background:var(--omp-accent-cyan);color:var(--omp-bg);", `\u2328 ${t("nc.focus")}`);
      badge.dataset.role = "nc-focus";
      badge.title = t("nc.keysHint");
      title2.append(badge);
    }
    monitor.addEventListener("pointerdown", () => this.#setFocusArea("timeline"), {
      capture: true
    });
    this.#setFocusArea(this.#focus);
  }
  // ---- Fokus und Tastatur ------------------------------------------------------
  #setFocusArea(area) {
    this.#focus = area;
    for (const [name, box] of Object.entries(this.#focusBoxes)) {
      const on = name === area;
      box.style.borderColor = on ? "var(--omp-accent-cyan)" : "var(--omp-border)";
      box.style.boxShadow = on ? "inset 0 0 0 1px var(--omp-accent-cyan)" : "";
      box.toggleAttribute("data-focus", on);
      const badge = box.querySelector("[data-role=nc-focus]");
      if (badge) badge.style.visibility = on ? "visible" : "hidden";
    }
  }
  // Auf dem Dokument statt auf dem Element: nach dem Neuzeichnen der Zeitleiste liegt der Browser-Fokus oft auf <body>.
  #onKey = (e) => {
    const target = e.composedPath()[0];
    const inside = target === document.body || this.contains(target);
    if (!inside || !this.#data || !this.contains(this.#timeline) || !this.getClientRects().length || e.defaultPrevented) return;
    if (target.matches?.("textarea,select,[contenteditable]") || target.matches?.("input") && !/^(range|checkbox|radio|button)$/.test(target.type)) return;
    const action = keyAction(e);
    if (!action) return;
    e.preventDefault();
    e.stopPropagation();
    this.#runKey(action);
  };
  #runKey(a) {
    const p = this.#data.project;
    const fps = p.rate.num / p.rate.den;
    const focus = this.#focus;
    const media = focus === "output" ? this.#preview : this.#player.video;
    switch (a.kind) {
      case "playPause":
        if (this.#stopPlaying()) return;
        return this.#playFocused(1);
      case "play": {
        const running = focus === "timeline" ? !!this.#live : !media.paused;
        if (focus === "timeline") return running ? void 0 : void this.#startLive(false);
        return this.#playFocused(running ? nextRate(media.playbackRate) : 1);
      }
      case "stop":
        return void this.#stopPlaying();
      case "live":
        return this.#live ? this.#stopLive() : void this.#startLive(false);
      case "markIn":
        return this.#mark("in");
      case "markOut":
        return this.#mark("out");
      case "step":
        return this.#moveBy(a.frames);
      case "second":
        return this.#moveBy(a.dir * Math.round(fps));
      case "cut": {
        if (focus !== "timeline") return this.#moveBy(a.dir * Math.round(fps));
        this.#stopLive();
        return this.#setCursor(nextCut(p.doc.clips.flatMap((c) => [
          c.at,
          clipEnd(c)
        ]), this.#cursor, a.dir), 1e9);
      }
      case "jump": {
        this.#stopPlaying();
        const toEnd = a.to === "end";
        if (focus === "timeline") return this.#setCursor(toEnd ? timelineLength(p.doc.clips) : 0, 1e9);
        if (focus === "output") {
          if (this.#preview.src) this.#preview.currentTime = toEnd ? this.#preview.duration || 0 : 0;
          return;
        }
        return this.#player.seek(toEnd ? Number.MAX_SAFE_INTEGER : 0);
      }
      case "delete":
      case "deleteRipple":
        return this.#selected ? this.#removeSelected(a.kind === "deleteRipple") : void 0;
      case "undo":
      case "redo":
        return this.#undoRedo(a.kind === "redo");
      case "save":
        return this.#dirty ? void this.#save() : void 0;
    }
  }
  #playFocused(rate) {
    if (this.#focus === "timeline") return void this.#startLive(false);
    const media = this.#focus === "output" ? this.#preview : this.#player.video;
    if (this.#focus === "output" && !this.#preview.src) return;
    media.defaultPlaybackRate = rate;
    media.playbackRate = rate;
    void media.play().catch(() => {
    });
  }
  #moveBy(frames) {
    const p = this.#data.project;
    if (this.#focus === "timeline") {
      this.#stopLive();
      return this.#setCursor(this.#cursor + frames, 1e9);
    }
    if (this.#focus === "output") {
      this.#preview.pause();
      if (this.#preview.src) this.#preview.currentTime = Math.max(0, this.#preview.currentTime + frames * p.rate.den / p.rate.num);
      return;
    }
    this.#step(frames);
  }
  // ---- Wiedergabe: es läuft immer nur ein Player ------------------------------
  // Wer startet, hält die anderen an. Während der Voice-over-Aufnahme läuft die Zeitleiste stumm weiter: Quelle und Ausgabe
  // lassen sich dann nicht starten (sie würden die Aufnahme abbrechen oder ins Mikrofon klingen).
  #onlyPlay(who) {
    if (who !== "live" && this.#recorder) {
      (who === "source" ? this.#player.video : this.#preview).pause();
      return;
    }
    if (who !== "source") this.#player.video.pause();
    if (who !== "output") this.#preview.pause();
    if (who !== "live") this.#stopLive();
  }
  // Hält an, was läuft; false = es lief nichts.
  #stopPlaying() {
    const running = !!this.#live || !this.#player.video.paused || !this.#preview.paused;
    this.#stopLive();
    for (const v of [
      this.#player.video,
      this.#preview
    ]) v.defaultPlaybackRate = v.playbackRate = 1;
    this.#player.video.pause();
    this.#preview.pause();
    return running;
  }
  // Der laufende Player ist am Rahmen seines Feldes zu erkennen.
  #showPlaying() {
    const on = {
      source: !this.#player.video.paused,
      output: !this.#preview.paused,
      live: !!this.#live
    };
    for (const k of [
      "source",
      "output",
      "live"
    ]) {
      const box = this.#playingBoxes[k];
      if (!box) continue;
      box.style.outline = on[k] ? "2px solid var(--omp-accent-cyan)" : "";
      box.style.outlineOffset = "-2px";
      box.toggleAttribute("data-playing", on[k]);
    }
    if (this.#playButton) this.#playButton.textContent = on.source ? "\u275A\u275A" : "\u25B6";
  }
  // ---- Stream Deck ----------------------------------------------------------
  #deck = null;
  #deckGrid = null;
  #deckTimer;
  /** Belegung fürs Stream Deck (vom Broker über adapterOf gefunden). */
  get streamDeck() {
    this.#deck ??= {
      onChange: () => {
      },
      onError: (_e) => {
      },
      getLayout: (ctx2) => this.#deckGrid = layoutNewsCut(this.#deckState(), ctx2, t),
      onKey: (row, col, down) => {
        const act = this.#deckGrid?.acts[row]?.[col];
        if (down && act) this.#deckAct(act);
      },
      onDial: (i, delta) => {
        const a = this.#deckGrid?.dialActs[i];
        if (!this.#data || !a) return;
        if (a === "jog" && this.#current) this.#step(delta);
        if (a === "cursor") {
          this.#cursor = Math.max(0, this.#cursor + delta);
          this.#renderTimeline();
        }
      },
      onDialPress: (i, down) => {
        if (down && this.#deckGrid?.dialActs[i] === "jog" && this.#current) this.#player.toggle();
      }
    };
    return this.#deck;
  }
  // Gerät neu zeichnen, gebündelt (beim Abspielen kommt jedes Bild hier an)
  #deckChanged() {
    if (!this.#deck || this.#deckTimer !== void 0) return;
    this.#deckTimer = setTimeout(() => {
      this.#deckTimer = void 0;
      this.#deck?.onChange();
    }, 150);
  }
  #deckState() {
    const d = this.#data;
    const s = this.#current;
    const tc = (f) => s ? timecode(f, s.rate.num, s.rate.den) : "";
    const jobs = {};
    for (const j of d?.renders ?? []) {
      const k = j.profile;
      if (!jobs[k]) jobs[k] = {
        state: j.state,
        progress: j.progress
      };
    }
    return {
      open: !!d && this.contains(this.#timeline),
      source: !!s,
      playing: !!s && !this.#player.video.paused,
      frameTc: tc(this.#player.frame),
      inTc: tc(this.#markIn),
      outTc: tc(this.#markOut),
      cursorTc: d ? timecode(this.#cursor, d.project.rate.num, d.project.rate.den) : "",
      range: !!s && this.#markOut > this.#markIn,
      dirty: this.#dirty,
      live: !!this.#live,
      jobs
    };
  }
  #deckAct(a) {
    if (!this.#data || !this.contains(this.#timeline)) return;
    switch (a) {
      case "step-1":
        return this.#step(-1);
      case "step+1":
        return this.#step(1);
      case "step-10":
        return this.#step(-10);
      case "step+10":
        return this.#step(10);
      case "play":
        return this.#current ? this.#player.toggle() : void 0;
      case "in":
        return this.#mark("in");
      case "out":
        return this.#mark("out");
      case "insert":
        return this.#add("insert", [
          "v",
          "a1"
        ]);
      case "over":
        return this.#add("over", [
          "v",
          "a1"
        ]);
      case "broll":
        return this.#add("over", [
          "v"
        ]);
      case "atmo":
        return this.#add("over", [
          "a2"
        ]);
      case "end":
        this.#cursor = timelineLength(this.#data.project.doc.clips);
        return this.#renderTimeline();
      case "save":
        return this.#dirty ? void this.#save() : void 0;
      case "preview":
      case "mxf":
      case "mp4":
        return void this.#render(a);
      case "live":
        return this.#live ? this.#stopLive() : void this.#startLive(false);
    }
  }
  #renderAll() {
    this.#state.textContent = this.#dirty ? t("nc.dirty") : t("nc.saved");
    this.#renderTimeline();
    this.#renderInspector();
    this.#renderMarks();
    const why = this.#data.directBlockers ?? [];
    this.#direct.textContent = this.#dirty ? "" : why.length ? t("nc.notDirect", {
      p0: why.join(", ")
    }) : t("nc.direct");
    if (!this.#dirty && this.#data.problems?.length) this.#direct.textContent = this.#data.problems.join(" \xB7 ");
  }
  #touch() {
    const now = this.#data.project.doc.clips;
    if (JSON.stringify(now) !== JSON.stringify(this.#lastClips)) {
      this.#undo.push(this.#lastClips);
      if (this.#undo.length > 100) this.#undo.shift();
      this.#redo = [];
      this.#lastClips = structuredClone(now);
    }
    this.#dirty = true;
    this.#renderAll();
    this.#showOutStale();
  }
  // Ausgabe veraltet: nach Schnittänderungen (gespeichert oder nicht) zeigt die gerenderte Vorschau noch den alten Stand.
  #outIsStale() {
    return !!this.#previewShown && !!this.#data && (this.#dirty || this.#previewRev !== this.#data.project.revision);
  }
  #showOutStale() {
    const stale = this.#outIsStale();
    this.#outStale.style.display = stale ? "flex" : "none";
    if (!stale) return;
    const again = btn(t("nc.renderAgain"), "nc-out-rerender", () => void this.#render("preview"));
    again.disabled = this.#dirty;
    again.title = this.#dirty ? t("nc.saveFirst") : "";
    this.#outStale.replaceChildren(el("span", "", this.#dirty ? t("nc.staleUnsaved") : t("nc.stale")), again);
  }
  async #save() {
    const p = this.#data.project;
    const r = await call("PUT", `/projects/${p.id}`, {
      title: p.title,
      doc: p.doc,
      revision: p.revision
    });
    if (!r.ok) return toastError(r.status === 409 ? t("nc.conflict") : r.error);
    p.revision = r.data.project.revision;
    p.doc = r.data.project.doc;
    this.#data = {
      ...r.data,
      project: p
    };
    this.#dirty = false;
    if (this.#gfxDraft) {
      const id = this.#gfxDraft.id;
      this.#gfxDraft = {
        id,
        before: structuredClone((p.doc.graphics ?? []).find((x) => x.id === id) ?? null),
        doc: JSON.stringify(p.doc),
        dirty: false
      };
    }
    this.#renderAll();
    this.#showOutStale();
  }
  // ---- Material und Quellplayer ---------------------------------------------
  async #loadSources(query) {
    const r = await call("GET", `/sources?q=${encodeURIComponent(query)}`);
    this.#sourceList.replaceChildren();
    if (!r.ok) return void this.#sourceList.append(el("div", DIM, r.error));
    if (r.data.sources.length === 0) this.#sourceList.append(el("div", DIM, t("nc.noSources")));
    for (const s of r.data.sources) {
      const b = btn(s.title + (s.growing ? ` ${t("nc.recording")}` : ""), "nc-source", () => void this.#select(s.ref));
      b.style.cssText = "display:block;width:100%;text-align:left;margin-bottom:3px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;";
      b.title = s.title;
      this.#sourceList.append(b);
    }
  }
  async #select(ref, retry = false) {
    clearTimeout(this.#proxyTimer);
    if (this.#current?.ref !== ref) {
      this.#player.clear();
      this.#current = null;
      this.#markIn = 0;
      this.#markOut = 0;
    }
    this.#sourceInfo.textContent = t("nc.preparing");
    const poll = async (first) => {
      const r = await call("POST", "/proxy", {
        ref,
        retry: first && retry
      });
      if (!this.isConnected || !this.#data) return;
      if (!r.ok) {
        this.#sourceInfo.textContent = t("nc.error", {
          p0: r.error
        });
        if (r.status === 409) this.#proxyTimer = setTimeout(() => void poll(false), 3e3);
        return;
      }
      const { proxy, source } = r.data;
      const full = this.#markOut === 0 || this.#markOut === this.#current?.frames;
      this.#current = source;
      this.#sources.set(ref, source);
      if (full) this.#markOut = source.frames;
      this.#scrub.max = String(Math.max(0, source.frames - 1));
      this.#player.load(proxy, source.rate);
      this.#sourceInfo.textContent = proxy.state === "error" ? t("nc.proxyError", {
        p0: proxy.error ?? ""
      }) : `${source.title} \xB7 ${t("nc.available", {
        p0: timecode(proxy.frames, source.rate.num, source.rate.den)
      })}${source.growing ? ` \xB7 ${t("nc.stillGrowing")}` : ""}`;
      if (proxy.state === "done" && !proxy.verified && !source.growing) this.#sourceInfo.textContent = t("nc.unverified");
      if (proxy.state === "error" || proxy.state === "done" && !proxy.verified && !source.growing) {
        this.#sourceInfo.append(" ", btn(t("nc.retry"), "nc-retry", () => void this.#select(ref, true)));
      }
      this.#renderMarks();
      if (proxy.state !== "error" && (proxy.state !== "done" || source.growing)) this.#proxyTimer = setTimeout(() => void poll(false), 2e3);
    };
    await poll(true);
  }
  #step(n) {
    this.#player.video.pause();
    this.#player.seek(this.#player.frame + n);
  }
  #mark(which) {
    if (!this.#current) return;
    if (which === "in") {
      this.#markIn = this.#player.frame;
      if (this.#markOut <= this.#markIn) this.#markOut = this.#current.frames;
    } else {
      this.#markOut = this.#player.frame + 1;
      if (this.#markIn >= this.#markOut) this.#markIn = 0;
    }
    this.#renderMarks();
  }
  #renderMarks() {
    const s = this.#current;
    this.#scrub.value = String(this.#player.frame);
    if (!s) {
      this.#marks.textContent = t("nc.pickSource");
      return;
    }
    const tc = (f) => timecode(f, s.rate.num, s.rate.den);
    this.#marks.textContent = `${tc(this.#player.frame)}  [ ${tc(this.#markIn)} \u2013 ${tc(this.#markOut)} )  ${tc(Math.max(0, this.#markOut - this.#markIn))}`;
    this.#deckChanged();
  }
  #add(mode, tracks) {
    const s = this.#current;
    const p = this.#data.project;
    if (!s || this.#markOut <= this.#markIn) return toastError(t("nc.pickSource"));
    if (s.rate.num * p.rate.den !== p.rate.num * s.rate.den) return toastError(`${s.rate.num}/${s.rate.den} \u2260 ${p.rate.num}/${p.rate.den}`);
    const use = s.audioStreams > 0 ? tracks : tracks.filter((x) => x === "v");
    if (use.length === 0) return toastError(t("nc.impossible"));
    const sel = {
      ref: s.ref,
      in: this.#markIn,
      out: this.#markOut
    };
    p.doc.clips = (mode === "insert" ? insert : overwrite)(p.doc.clips, sel, use, this.#cursor, uid);
    this.#cursor += sel.out - sel.in;
    this.#touch();
  }
  // ---- Zeitleiste ------------------------------------------------------------
  #renderTimeline() {
    const p = this.#data.project;
    const total = Math.max(timelineLength(p.doc.clips), this.#cursor, Math.round(p.rate.num / p.rate.den) * 30, ...(p.doc.graphics ?? []).map(gfxEnd));
    const scale = this.#drag?.scale ?? Math.max(600, this.#timeline.clientWidth - 110) / total;
    this.#scale = scale;
    const clips = this.#drag?.clips ?? p.doc.clips;
    const width = Math.max(600, this.#timeline.clientWidth - 110, Math.max(total, timelineLength(clips)) * scale);
    const rows = TRACKS.map((track) => {
      const row = el("div", "display:flex;align-items:center;gap:4px;margin-bottom:3px;");
      const label = el("span", DIM + "width:100px;flex-shrink:0;", t(track === "v" ? "nc.trackV" : track === "a1" ? "nc.trackA1" : "nc.trackA2"));
      const lane = el("div", `position:relative;height:34px;width:${width}px;flex-shrink:0;background:rgba(128,128,128,0.12);cursor:text;`);
      lane.setAttribute("data-role", `nc-lane-${track}`);
      lane.addEventListener("click", (e) => this.#setCursor((e.clientX - lane.getBoundingClientRect().left) / scale, scale));
      for (const c of clips.filter((x) => x.track === track)) {
        const title = this.#sources.get(c.ref)?.title ?? c.ref;
        const box = el("div", `position:absolute;top:1px;bottom:1px;left:${c.at * scale}px;width:${Math.max(2, clipLen(c) * scale)}px;overflow:hidden;white-space:nowrap;font-size:var(--omp-font-size-xs);padding:0 8px;box-sizing:border-box;cursor:grab;border-radius:0;color:#fff;background:${track === "v" ? "#3a5a7d" : track === "a1" ? "#4a7d4a" : "#7d5a3a"};border:2px solid ${c.id === this.#selected ? "#fff" : "transparent"};`, title);
        box.title = title;
        box.setAttribute("data-role", "nc-clip");
        box.style.touchAction = "none";
        box.style.userSelect = "none";
        box.addEventListener("pointerdown", (e) => this.#startDrag(e, c, "move", scale));
        if (track === "v") {
          box.textContent = "";
          box.append(el("span", "position:relative;z-index:1;text-shadow:0 0 3px #000,0 0 2px #000;", title));
          this.#clipThumbs(box, c);
        }
        for (const side of [
          "in",
          "out"
        ]) {
          const grip = el("div", `position:absolute;top:0;bottom:0;${side === "in" ? "left" : "right"}:0;width:7px;max-width:40%;cursor:ew-resize;background:rgba(255,255,255,0.35);`);
          grip.setAttribute("data-role", `nc-trim-${side}`);
          grip.title = t("nc.dragHint");
          grip.addEventListener("pointerdown", (e) => {
            e.stopPropagation();
            this.#startDrag(e, c, side, scale);
          });
          box.append(grip);
        }
        box.addEventListener("click", (e) => e.stopPropagation());
        lane.append(box);
      }
      const line = el("div", `position:absolute;top:0;bottom:0;left:${this.#cursor * scale}px;width:2px;background:var(--omp-error);pointer-events:none;`);
      line.dataset.cursorOffset = "0";
      lane.append(line);
      row.append(label, lane);
      return row;
    });
    rows.unshift(this.#gfxRow(width, scale));
    const info = el("div", DIM, `${t("nc.cursor")} ${timecode(this.#cursor, p.rate.num, p.rate.den)} \xB7 \u03A3 ${timecode(timelineLength(p.doc.clips), p.rate.num, p.rate.den)}`);
    info.append(el("span", "margin-left:12px;", t("nc.dragHint")));
    const ruler = el("div", "display:flex;align-items:center;gap:4px;margin-bottom:3px;");
    const bar = el("div", `position:relative;height:16px;width:${width}px;flex-shrink:0;background:rgba(128,128,128,0.28);cursor:col-resize;touch-action:none;user-select:none;`);
    bar.setAttribute("data-role", "nc-ruler");
    bar.title = t("nc.rulerHint");
    const handle = el("div", `position:absolute;top:0;bottom:0;left:${this.#cursor * scale - 4}px;width:10px;background:var(--omp-error);pointer-events:none;border-radius:0;`);
    handle.dataset.cursorOffset = "-4";
    bar.append(handle);
    bar.addEventListener("pointerdown", (down) => {
      if (down.button !== 0) return;
      down.preventDefault();
      const left = bar.getBoundingClientRect().left;
      const at = (e) => this.#setCursor((e.clientX - left) / scale, scale);
      const end2 = () => {
        removeEventListener("pointermove", at);
        removeEventListener("pointerup", end2);
        removeEventListener("pointercancel", end2);
      };
      addEventListener("pointermove", at);
      addEventListener("pointerup", end2);
      addEventListener("pointercancel", end2);
      at(down);
    });
    ruler.append(el("span", "width:100px;flex-shrink:0;"), bar);
    this.#timeline.replaceChildren(ruler, ...rows, info);
    this.#rmBtn.disabled = !(this.#selected || this.#selectedGfx);
    this.#deckChanged();
    if (!this.#drag && !this.#live) {
      this.#showCursorFrame();
      this.#gfx.show(p.doc.graphics ?? [], this.#cursor, p.rate.num / p.rate.den);
    }
  }
  // Vorschaubilder an In und Out eines Video-Clips (feste Größe, unter Titel und Griffen; bei schmalen Clips nur In).
  #clipThumbs(box, c) {
    const proxy = this.#trimProxies.get(c.ref);
    if (!proxy) {
      if (!this.#thumbAsked.has(c.ref)) {
        this.#thumbAsked.add(c.ref);
        void call("POST", "/proxy", {
          ref: c.ref
        }).then((r) => {
          if (r.ok && r.data.proxy.state === "done") {
            this.#trimProxies.set(c.ref, r.data.proxy);
            if (!this.#drag && this.#data) this.#renderTimeline();
          } else {
            this.#thumbAsked.delete(c.ref);
          }
        });
      }
      return;
    }
    const w = parseFloat(box.style.width);
    const frames = [
      c.in,
      ...w >= 130 ? [
        c.out - 1
      ] : []
    ].filter((f) => f >= 0 && f < proxy.frames);
    frames.forEach((f, i) => {
      const img = el("img", `position:absolute;top:0;bottom:0;height:100%;width:auto;max-width:45%;object-fit:cover;${i === 0 ? "left:0" : "right:0"};pointer-events:none;opacity:.85;`);
      img.alt = "";
      img.loading = "lazy";
      img.draggable = false;
      img.dataset.role = i === 0 ? "nc-thumb-in" : "nc-thumb-out";
      img.addEventListener("error", () => img.remove(), {
        once: true
      });
      img.src = mediaUrl(`${proxy.key}/thumb/${f}.jpg`);
      box.prepend(img);
    });
  }
  // Die Wiedergabeposition der gerenderten Vorschau führt die Einfügemarke mit: beim Abspielen flüssig (nur die Marke
  // wandert), bei Pause oder Sprung wird sie gesetzt und die Zeitleiste neu gezeichnet. Bild f liegt bei (f+0.5)/fps.
  #followPreview() {
    this.#previewFollow = true;
    const v = this.#preview;
    const frameNow = () => {
      const p = this.#data?.project;
      if (!p) return null;
      const total = timelineLength(p.doc.clips);
      return Math.max(0, Math.min(Math.max(0, total - 1), Math.floor(v.currentTime * p.rate.num / p.rate.den)));
    };
    const tick = () => {
      const f = frameNow();
      if (f !== null && !this.#live && !this.#drag && !this.#outIsStale()) {
        const exact = v.currentTime * this.#data.project.rate.num / this.#data.project.rate.den;
        for (const m of this.#timeline.querySelectorAll("[data-cursor-offset]")) m.style.left = `${exact * this.#scale + Number(m.dataset.cursorOffset)}px`;
        this.#cursor = f;
        const p = this.#data.project;
        this.#cursorLabel.textContent = `${t("nc.output")} \u25B6 ${timecode(f, p.rate.num, p.rate.den)}`;
      }
      this.#previewRaf = v.paused ? 0 : requestAnimationFrame(tick);
    };
    v.addEventListener("play", () => {
      cancelAnimationFrame(this.#previewRaf);
      this.#onlyPlay("output");
      this.#showPlaying();
      if (this.#recorder) return;
      this.#previewRaf = requestAnimationFrame(tick);
    });
    const settle = () => {
      if (!v.paused || this.#live || this.#drag || this.#outIsStale()) return;
      const f = frameNow();
      if (f === null) return;
      cancelAnimationFrame(this.#previewRaf);
      this.#previewRaf = 0;
      this.#cursor = f;
      this.#deckChanged();
      this.#renderTimeline();
    };
    v.addEventListener("pause", () => {
      this.#showPlaying();
      settle();
    });
    v.addEventListener("seeked", () => {
      if (!v.paused) return;
      const f = frameNow();
      if (f !== null && f !== this.#cursor) settle();
    });
  }
  // Setzt die Einfügemarke; nahe Schnittkanten rastet sie ein.
  #setCursor(position, scale) {
    const p = this.#data.project;
    let f = Math.max(0, Math.round(position));
    for (const edge of [
      0,
      ...p.doc.clips.flatMap((c) => [
        c.at,
        clipEnd(c)
      ])
    ]) if (Math.abs(edge - f) * scale < 8) f = edge;
    this.#cursor = f;
    if (this.#preview.src) this.#preview.currentTime = (f + 0.5) * p.rate.den / p.rate.num;
    this.#renderTimeline();
  }
  // Kante ziehen = trimmen, Clip ziehen = umsortieren; Shift: ohne Nachrücken bzw. frei platzieren.
  #startDrag(down, c, kind, scale) {
    if (down.button !== 0) return;
    down.preventDefault();
    const p = this.#data.project;
    const original = p.doc.clips;
    const grab = down.clientX;
    const grabFrame = c.at + (down.clientX - down.target.getBoundingClientRect().left) / scale;
    const ids = [];
    let moved = false;
    const onMove = (e) => {
      if (!moved && Math.abs(e.clientX - grab) < 4) return;
      moved = true;
      const delta = Math.round((e.clientX - grab) / scale);
      let n = 0;
      const next = kind === "move" ? move(original, c.id, c.at + delta, grabFrame + delta, e.shiftKey, () => ids[n++] ??= uid()) : trim(original, c.id, kind, delta, !e.shiftKey, this.#sources.get(c.ref)?.frames);
      this.#selected = c.id;
      this.#selectedGfx = "";
      if (next) this.#drag = {
        scale,
        clips: next
      };
      else this.#drag ??= {
        scale,
        clips: original
      };
      this.#renderTimeline();
      const now = kind === "move" ? void 0 : this.#drag.clips.find((x) => x.id === c.id);
      if (now) this.#showTrimFrame(now.ref, kind === "in" ? now.in : now.out - 1, t(kind === "in" ? "nc.in" : "nc.out"), e.clientX, e.clientY);
    };
    const finish = (apply) => {
      removeEventListener("pointermove", onMove);
      removeEventListener("pointerup", onUp);
      removeEventListener("pointercancel", onCancel);
      this.#hideTrimFrame();
      const result = this.#drag?.clips;
      this.#drag = null;
      if (this.#data?.project !== p) return;
      if (!moved) {
        this.#selected = c.id;
        this.#selectedGfx = "";
        this.#renderTimeline();
        return this.#renderInspector();
      }
      if (apply && result && result !== original) {
        p.doc.clips = result;
        this.#touch();
      } else {
        this.#renderTimeline();
        this.#renderInspector();
      }
    };
    const onUp = () => finish(true);
    const onCancel = () => finish(false);
    addEventListener("pointermove", onMove);
    addEventListener("pointerup", onUp);
    addEventListener("pointercancel", onCancel);
  }
  #removeSelected(ripple) {
    const p = this.#data.project;
    if (this.#selectedGfx) {
      p.doc.graphics = (p.doc.graphics ?? []).filter((g) => g.id !== this.#selectedGfx);
      this.#selectedGfx = "";
      return this.#touch();
    }
    if (!p.doc.clips.some((x) => x.id === this.#selected)) return;
    p.doc.clips = remove(p.doc.clips, this.#selected, ripple);
    this.#selected = "";
    this.#touch();
  }
  #undoRedo(redo) {
    if (!this.#data || this.#drag) return;
    const from = redo ? this.#redo : this.#undo, to = redo ? this.#undo : this.#redo;
    const next = from.pop();
    if (!next) return showToast(t(redo ? "nc.nothingToRedo" : "nc.nothingToUndo"));
    to.push(this.#lastClips);
    this.#data.project.doc.clips = structuredClone(next);
    this.#lastClips = next;
    if (!next.some((c) => c.id === this.#selected)) this.#selected = "";
    this.#dirty = true;
    this.#renderAll();
    this.#showOutStale();
  }
  #renderInspector() {
    const p = this.#data.project;
    const gsel = (p.doc.graphics ?? []).find((x) => x.id === this.#selectedGfx);
    if (this.#gfxDialog && this.#gfxDialog.dataset.gfx !== (gsel?.id ?? "")) this.#closeGfxDialog("keep");
    if (gsel) return this.#renderGfxInspector(gsel);
    const c = p.doc.clips.find((x) => x.id === this.#selected);
    this.#inspector.replaceChildren(el("div", "font-weight:600;margin-bottom:4px;", t("nc.clip")));
    if (!c) return void this.#inspector.append(el("div", DIM, t("nc.noClip")));
    this.#inspector.append(el("div", DIM, `${this.#sources.get(c.ref)?.title ?? c.ref} \xB7 ${c.track.toUpperCase()}`));
    const field = (key, label) => {
      const row = el("label", "display:flex;justify-content:space-between;gap:6px;margin-top:4px;align-items:center;");
      const i = el("input", "width:90px;");
      i.type = "number";
      i.setAttribute("data-role", `nc-field-${key}`);
      i.required = true;
      i.value = String(c[key] ?? 0);
      i.addEventListener("change", () => {
        const v = Number(i.value);
        const next = Number.isFinite(v) ? change(p.doc.clips, c.id, {
          [key]: key === "gainDb" ? v : Math.round(v)
        }) : null;
        const limit = this.#sources.get(c.ref)?.frames;
        if (!next || limit && next.some((x) => x.ref === c.ref && x.out > limit)) {
          toastError(t("nc.impossible"));
          return this.#renderInspector();
        }
        p.doc.clips = next;
        this.#touch();
      });
      row.append(el("span", "", label), i);
      this.#inspector.append(row);
    };
    field("in", t("nc.in"));
    field("out", t("nc.out"));
    field("at", t("nc.at"));
    if (c.track !== "v") {
      field("gainDb", t("nc.gain"));
      field("fadeIn", t("nc.fadeIn"));
      field("fadeOut", t("nc.fadeOut"));
    }
    const act = el("div", ROW + "margin-top:8px;");
    const drop = (ripple) => this.#removeSelected(ripple);
    if (c.link) {
      act.append(btn(t("nc.unlink"), "nc-unlink", () => {
        p.doc.clips = unlink(p.doc.clips, c.id);
        this.#touch();
      }));
    }
    act.append(btn(t("nc.remove"), "nc-remove", () => drop(false)), btn(t("nc.removeRipple"), "nc-remove-ripple", () => drop(true)));
    this.#inspector.append(act);
  }
  // ---- Grafikspur (Platz „graphics“, Entwurf CONTRACT-GRAPHICS.md) ----------------
  #gfxRow(width, scale) {
    const p = this.#data.project;
    const row = el("div", "display:flex;align-items:center;gap:4px;margin-bottom:3px;");
    const label = el("span", DIM + "width:100px;flex-shrink:0;", t("nc.trackG1"));
    const rowOf = gfxRows(p.doc.graphics ?? []);
    const rows = Math.max(1, ...[
      ...rowOf.values()
    ].map((r) => r + 1));
    const lane = el("div", `position:relative;height:${rows * 30}px;width:${width}px;flex-shrink:0;background:rgba(128,128,128,0.12);cursor:text;`);
    lane.setAttribute("data-role", "nc-lane-g1");
    lane.addEventListener("click", (e) => this.#setCursor((e.clientX - lane.getBoundingClientRect().left) / scale, scale));
    for (const g of p.doc.graphics ?? []) {
      const top = (rowOf.get(g.id) ?? 0) * 30;
      const empty = !g.ref;
      const name = empty ? t("nc.gfxPlaceholder") : g.label || this.#templates.find((x) => x.id === g.ref)?.label || g.ref;
      const sel = g.id === this.#selectedGfx;
      const box = el("div", `position:absolute;top:${top + 1}px;height:28px;line-height:24px;left:${g.at * scale}px;width:${Math.max(4, g.len * scale)}px;overflow:hidden;white-space:nowrap;font-size:var(--omp-font-size-xs);padding:0 8px;box-sizing:border-box;cursor:grab;color:#fff;background:${empty ? "rgba(125,58,106,.35)" : "#7d3a6a"};border:2px ${empty ? "dashed" : "solid"} ${sel ? "#fff" : empty ? "rgba(255,255,255,.5)" : "transparent"};touch-action:none;user-select:none;`, name);
      if (empty) box.setAttribute("data-placeholder", "1");
      box.title = name;
      box.setAttribute("data-role", "nc-gfx");
      for (const m of g.steps ?? []) box.append(el("span", `position:absolute;top:0;bottom:0;left:${m * scale}px;width:1px;background:rgba(255,255,255,.8);`));
      if (g.out) {
        const o = el("span", `position:absolute;top:0;bottom:0;left:${g.out * scale}px;width:2px;background:#f2c14e;`);
        o.setAttribute("data-role", "nc-gfx-outmark");
        box.append(o);
      }
      for (const side of [
        "in",
        "out"
      ]) {
        const grip = el("div", `position:absolute;top:0;bottom:0;${side === "in" ? "left" : "right"}:0;width:7px;max-width:40%;cursor:ew-resize;background:rgba(255,255,255,0.35);`);
        grip.setAttribute("data-role", `nc-gfx-trim-${side}`);
        grip.title = t("nc.dragHint");
        grip.addEventListener("pointerdown", (down) => {
          if (down.button !== 0) return;
          down.preventDefault();
          down.stopPropagation();
          this.#selectedGfx = g.id;
          this.#selected = "";
          const start = down.clientX, at0 = g.at, len0 = g.len, end0 = g.at + g.len;
          let moved = false;
          const move2 = (e) => {
            moved = true;
            const d = Math.round((e.clientX - start) / scale);
            const patch = side === "out" ? {
              len: len0 + d
            } : {
              at: Math.min(at0 + d, end0 - 1),
              len: end0 - Math.min(Math.max(0, at0 + d), end0 - 1)
            };
            p.doc.graphics = changeGfx(p.doc.graphics ?? [], g.id, patch);
            const n = (p.doc.graphics ?? []).find((x) => x.id === g.id);
            box.style.left = `${n.at * scale}px`;
            box.style.width = `${Math.max(4, n.len * scale)}px`;
          };
          const end2 = () => {
            removeEventListener("pointermove", move2);
            removeEventListener("pointerup", end2);
            removeEventListener("pointercancel", end2);
            if (moved) this.#touch();
            else {
              this.#renderTimeline();
              this.#renderInspector();
            }
          };
          addEventListener("pointermove", move2);
          addEventListener("pointerup", end2);
          addEventListener("pointercancel", end2);
        });
        box.append(grip);
      }
      box.addEventListener("click", (e) => e.stopPropagation());
      box.addEventListener("pointerdown", (down) => {
        if (down.button !== 0) return;
        down.preventDefault();
        down.stopPropagation();
        const now = performance.now();
        const twice = this.#gfxDown.id === g.id && now - this.#gfxDown.t < 450;
        this.#gfxDown = {
          id: g.id,
          t: now
        };
        this.#selectedGfx = g.id;
        this.#selected = "";
        if (twice) {
          this.#renderInspector();
          if (this.#gfxDialog?.dataset.gfx !== g.id) this.#openGfxDialog(g.id);
          return;
        }
        const start = down.clientX, at0 = g.at;
        let moved = false;
        const move2 = (e) => {
          if (!moved && Math.abs(e.clientX - start) < 3) return;
          moved = true;
          const d = Math.round((e.clientX - start) / scale);
          p.doc.graphics = changeGfx(p.doc.graphics ?? [], g.id, {
            at: at0 + d
          });
          box.style.left = `${Math.max(0, at0 + d) * scale}px`;
        };
        const end2 = () => {
          removeEventListener("pointermove", move2);
          removeEventListener("pointerup", end2);
          removeEventListener("pointercancel", end2);
          if (moved) this.#touch();
          else {
            this.#renderTimeline();
            this.#renderInspector();
            if (this.#gfxDialog?.dataset.gfx !== g.id) this.#openGfxDialog(g.id);
          }
        };
        addEventListener("pointermove", move2);
        addEventListener("pointerup", end2);
        addEventListener("pointercancel", end2);
      });
      lane.append(box);
    }
    const line = el("div", `position:absolute;top:0;bottom:0;left:${this.#cursor * scale}px;width:2px;background:var(--omp-error);pointer-events:none;`);
    line.dataset.cursorOffset = "0";
    lane.append(line);
    row.append(label, lane);
    return row;
  }
  // „＋ Grafik“ legt an der Einfügemarke einen Platzhalter auf G1 an und öffnet das Grafikfenster; dort wird die Vorlage gewählt.
  #gfxAddControl() {
    const box = el("span", ROW);
    const add = btn(t("nc.gfxAdd"), "nc-gfx-add", () => this.#addGfx());
    add.title = t("nc.gfxAddHint");
    box.append(add, btn(t("nc.tplEdit"), "nc-tpl-edit", () => void this.#openTemplateEditor()));
    return box;
  }
  /** Auswahl der Vorlage (oben im Grafikfenster): gruppiert nach Anbieter, erster Eintrag „— Grafik wählen —“. */
  #templateSelect(current2) {
    const sel = el("select", "min-width:0;flex:1;max-width:320px;font-weight:normal;");
    sel.setAttribute("data-role", "nc-gfx-template");
    const head = el("option", "", this.#templates.length ? t("nc.gfxPickPlaceholder") : t("nc.gfxNone"));
    head.value = "";
    sel.append(head);
    for (const prov of [
      "builtin",
      "renderer"
    ]) {
      const list = this.#templates.filter((x) => (x.provider ?? "builtin") === prov);
      if (!list.length) continue;
      const g = el("optgroup");
      g.label = prov === "renderer" ? t("nc.gfxGroupRenderer") : t("nc.gfxGroupBuiltin");
      g.append(...list.map((x) => {
        const o = el("option", "", x.needsRenderer ? `${x.label} \u26A0` : x.label);
        o.value = x.id;
        return o;
      }));
      sel.append(g);
    }
    if (current2 && !this.#templates.some((x) => x.id === current2)) {
      const o = el("option", "", current2);
      o.value = current2;
      sel.append(o);
    }
    sel.value = current2;
    return sel;
  }
  /** Setzt die Vorlage einer Grafik: Felder auf die Vorgaben der neuen Vorlage, gleichnamige Werte bleiben; Marken bleiben, wenn sie passen. */
  #setTemplate(id, templateId) {
    const p = this.#data.project;
    const g = (p.doc.graphics ?? []).find((x) => x.id === id);
    const tp = this.#templates.find((x) => x.id === templateId);
    if (!g || !tp) return;
    const data = defaultsOf(tp.schema);
    for (const k of Object.keys(data)) if (g.data && k in g.data) data[k] = g.data[k];
    p.doc.graphics = changeGfx(p.doc.graphics ?? [], id, {
      ref: tp.id,
      label: tp.label,
      version: tp.version,
      data,
      steps: (tp.stepCount ?? 1) > 1 ? g.steps : []
    });
    this.#touch();
    this.#openGfxDialog(id);
  }
  /** Nach neu gelesener Vorlagenliste: ein offenes Grafikfenster mit der neuen Auswahl neu aufbauen. */
  #gfxFill = () => {
    const id = this.#gfxDialog?.dataset.gfx;
    if (id && this.#data) this.#openGfxDialog(id);
  };
  // Vorlagen-Editor (derselbe wie im Panel des Grafik-Nodes) als großes Fenster; er arbeitet über einen laufenden Grafik-Node
  // auf der einen Bibliothek. Beim Schließen wird die Vorlagenliste neu gelesen.
  #tplEditor = null;
  async #openTemplateEditor() {
    if (this.#tplEditor) return;
    const [instances, nodes] = await Promise.all([
      apiFetch("/api/v1/instances"),
      apiFetch("/api/v1/nodes")
    ]);
    if (!instances.ok || !nodes.ok) return void showToast(t("nc.playoutDenied"));
    const ids = new Set((await instances.json()).filter((x) => x.type === "omp-ograf" || x.type === "omp-ograf-pkg").map((x) => x.id));
    const node = (await nodes.json()).find((n) => n.online && n.instance_id && ids.has(n.instance_id));
    if (!node) return void showToast(t("nc.gfxEditNoNode"));
    const dlg = document.createElement("dialog");
    dlg.setAttribute("data-role", "nc-tpl-editor");
    dlg.style.cssText = "position:fixed;z-index:1500;inset:24px;margin:0;width:calc(100vw - 48px);height:calc(100vh - 48px);max-width:none;max-height:none;display:flex;flex-direction:column;padding:0;border:1px solid var(--omp-border);border-radius:0;background:var(--omp-bg,#14171a);color:var(--omp-text,#e8eaed);box-shadow:none;";
    const head = el("div", "display:flex;align-items:center;justify-content:space-between;gap:8px;padding:8px 10px;border-bottom:1px solid var(--omp-border);font-weight:600;");
    const close = btn("\u2715", "nc-tpl-editor-close", () => dlg.close());
    close.title = t("nc.close");
    head.append(el("span", "", t("nc.tplEdit")), close);
    const ed = document.createElement("omp-ograf-library");
    ed.setAttribute("node-id", node.id);
    ed.style.cssText = "flex:1;min-height:0;overflow:auto;display:block;";
    dlg.append(head, ed);
    dlg.addEventListener("keydown", (e) => e.stopPropagation());
    dlg.addEventListener("close", () => {
      dlg.remove();
      this.#tplEditor = null;
      void listTemplates().then((tp) => {
        this.#templates = tp;
        this.#gfxFill();
        if (this.#data) this.#renderTimeline();
      });
    });
    this.append(dlg);
    dlg.show();
    this.#tplEditor = dlg;
  }
  // Entfernen-Knopf der Zeitleiste: löscht den gewählten Clip bzw. die gewählte Grafik (wie Entf-Taste)
  #rmBtn = (() => {
    const b = btn(t("nc.remove"), "nc-remove-timeline", () => this.#removeSelected(false));
    b.disabled = true;
    b.title = t("nc.removeHint");
    return b;
  })();
  // Platzhalter (noch ohne Vorlage, 5 s) an der Einfügemarke; das Grafikfenster öffnet sich gleich zum Wählen der Vorlage.
  #addGfx() {
    const p = this.#data.project;
    const fps = p.rate.num / p.rate.den;
    const g = {
      id: uid(),
      ref: "",
      at: this.#cursor,
      len: Math.round(fps * 5)
    };
    this.#closeGfxDialog("keep");
    this.#gfxDraft = {
      id: g.id,
      before: null,
      doc: JSON.stringify(p.doc),
      dirty: this.#dirty
    };
    p.doc.graphics = [
      ...p.doc.graphics ?? [],
      g
    ];
    this.#selectedGfx = g.id;
    this.#selected = "";
    this.#touch();
    this.#openGfxDialog(g.id);
    if (!this.#templates.length) {
      void listTemplates().then((tp) => {
        this.#templates = tp;
        if (this.#gfxDialog?.dataset.gfx === g.id) this.#openGfxDialog(g.id);
      });
    }
  }
  // Grafikfenster: frei stehendes, nicht-modales Fenster rechts oben (Monitor und Zeitleiste bleiben bedienbar, Eingaben wirken
  // sofort in Monitor/Vorschau). „Speichern“ speichert das Projekt, „Speichern und Vorschau rendern“ startet danach die Vorschau im
  // Hintergrund. ✕, „Abbrechen“ oder Esc verwerfen die Änderungen an dieser Grafik seit dem Öffnen (eine eben mit „＋ Grafik“
  // angelegte Grafik verschwindet dann wieder). Die Auswahl eines anderen Elements schließt das Fenster und behält die Änderungen.
  #gfxDown = {
    id: "",
    t: 0
  };
  #gfxDialog = null;
  /** Stand beim Öffnen des Grafikfensters zum Verwerfen: die Grafik selbst, dazu Dokument und „ungespeichert“. */
  #gfxDraft = null;
  #closeGfxDialog(how = "cancel") {
    this.#gfxDialog?.close();
    this.#gfxDialog?.remove();
    this.#gfxDialog = null;
    this.#gfxForm = null;
    this.#gfxDialogSync = null;
    if (how === "rebuild") return;
    const d = this.#gfxDraft;
    this.#gfxDraft = null;
    const p = this.#data?.project;
    if (how !== "cancel" || !d || !p || !(p.doc.graphics ?? []).some((g) => g.id === d.id)) return;
    const restored = restoreGfx(p.doc.graphics ?? [], d.id, d.before);
    if (JSON.stringify(p.doc.graphics ?? []) === JSON.stringify(restored)) return;
    p.doc.graphics = restored;
    this.#dirty = JSON.stringify(p.doc) === d.doc ? d.dirty : true;
    if (this.#selectedGfx === d.id && !d.before) this.#selectedGfx = "";
    this.#renderAll();
    this.#gfx.show(p.doc.graphics, this.#cursor, p.rate.num / p.rate.den);
    this.#showOutStale();
  }
  /** Übernimmt die Änderungen des Grafikfensters und speichert das Projekt; mit render danach Vorschau rendern (im Hintergrund). */
  async #saveGfxDialog(render) {
    this.#closeGfxDialog("keep");
    if (this.#dirty) await this.#save();
    if (render && !this.#dirty) await this.#render("preview");
  }
  /** Gleicht das Grafikfenster mit dem Dokument ab (Länge, Marken, Vorschau), nachdem Zeitleiste oder Inspektor etwas geändert haben. */
  #gfxDialogSync = null;
  // Vorschau einer Grafik des Renderdienstes im Grafikfenster: Standbild genau des Bildes, das gerendert wird, Scrubben über die
  // Bilder der Grafik, „Fortsetzen“- (C) und Aus-Marke (O) am gezeigten Bild setzen. Der Monitor zeigt diese Grafiken nicht.
  #rendererPreview(id, tp) {
    const p = this.#data.project;
    const fps = p.rate.num / p.rate.den;
    const cur = () => (this.#data?.project.doc.graphics ?? []).find((x) => x.id === id);
    const g0 = cur();
    let frame = this.#cursor > g0.at && this.#cursor < gfxEnd(g0) ? this.#cursor - g0.at : Math.min(g0.len - 1, Math.round(fps));
    const patch = (x) => {
      p.doc.graphics = changeGfx(p.doc.graphics ?? [], id, x);
      this.#touch();
    };
    const box = el("div", "display:flex;flex-direction:column;gap:6px;");
    box.setAttribute("data-role", "nc-gfx-preview");
    const screen = el("div", "position:relative;height:290px;display:flex;justify-content:center;align-items:center;background:#000;");
    const frameBox = el("div", `position:relative;height:100%;max-width:100%;aspect-ratio:${p.width}/${p.height};background:repeating-conic-gradient(#3a3d40 0% 25%,#2a2d30 0% 50%) 0 0/16px 16px;`);
    const img = el("img", "position:absolute;inset:0;width:100%;height:100%;object-fit:contain;");
    img.alt = "";
    img.setAttribute("data-role", "nc-gfx-preview-img");
    const status = el("div", "position:absolute;left:6px;top:6px;padding:2px 6px;background:rgba(0,0,0,.65);color:#fff;font-size:var(--omp-font-size-xs);max-width:calc(100% - 24px);");
    status.setAttribute("data-role", "nc-gfx-preview-status");
    frameBox.append(img, status);
    screen.append(frameBox);
    const slider = el("input", "width:100%;min-width:0;margin:0;padding:0;box-sizing:border-box;");
    slider.type = "range";
    slider.min = "0";
    slider.step = "1";
    slider.setAttribute("data-role", "nc-gfx-scrub");
    slider.title = t("nc.gfxScrubHint");
    const marks = el("div", "position:relative;height:14px;margin:0 8px;font-size:10px;line-height:14px;");
    const readout = el("span", "font-variant-numeric:tabular-nums;");
    readout.setAttribute("data-role", "nc-gfx-frame");
    const setC = btn(t("nc.gfxSetContinue"), "nc-gfx-set-c", () => {
      const g = cur();
      if (g) patch(addStep(g, frame));
    });
    setC.title = t("nc.gfxSetContinueHint");
    const setO = btn(t("nc.gfxSetOut"), "nc-gfx-set-o", () => {
      const g = cur();
      if (!g) return;
      const last = g.steps?.length ? g.steps[g.steps.length - 1] : 0;
      if (frame <= last || frame <= 0) return void showToast(t("nc.gfxOutHint"));
      patch({
        out: frame
      });
    });
    setO.title = t("nc.gfxSetOutHint");
    const clear = btn(t("nc.gfxClearMarks"), "nc-gfx-clear-marks", () => patch({
      steps: [],
      out: void 0
    }));
    const tools = el("div", ROW + "justify-content:space-between;flex-wrap:wrap;");
    const btns = el("span", ROW);
    btns.append(...(tp.stepCount ?? 1) > 1 ? [
      setC
    ] : [], setO, clear);
    tools.append(readout, btns);
    const lenRow = el("label", ROW);
    const len = el("input", "width:80px;");
    len.type = "number";
    len.min = "1";
    len.setAttribute("data-role", "nc-gfx-dialog-len");
    const lenText = el("span", DIM);
    len.addEventListener("change", () => Number(len.value) >= 1 && patch({
      len: Number(len.value)
    }));
    lenRow.append(el("span", "", t("nc.gfxLen")), len, lenText);
    box.append(screen, slider, marks, tools, lenRow);
    let busy = false, have = "";
    let timer;
    const sig = (g) => JSON.stringify([
      g.ref,
      g.data,
      g.steps,
      g.out,
      g.len,
      frame
    ]);
    const load = async () => {
      const g = cur();
      if (busy || !g || !box.isConnected || sig(g) === have) return;
      busy = true;
      const s = sig(g);
      status.textContent = t("nc.gfxPreviewWait");
      status.style.color = "#fff";
      status.style.display = "";
      try {
        const b = await fetchPreview(p.id, g, frame);
        const old = img.src;
        img.src = URL.createObjectURL(b);
        if (old.startsWith("blob:")) URL.revokeObjectURL(old);
        status.style.display = "none";
      } catch (e) {
        status.textContent = e instanceof Error ? e.message : String(e);
        status.style.color = "var(--omp-error)";
      } finally {
        have = s;
        busy = false;
      }
      void load();
    };
    const request = (delay = 0) => {
      clearTimeout(timer);
      timer = setTimeout(() => void load(), delay);
    };
    const show = () => {
      const g = cur();
      if (!g) return;
      frame = Math.min(Math.max(0, frame), g.len - 1);
      slider.max = String(g.len - 1);
      slider.value = String(frame);
      readout.textContent = t("nc.gfxFrame", {
        p0: String(frame),
        p1: String(g.len),
        p2: fmtDur(frame, fps)
      });
      if (document.activeElement !== len) len.value = String(g.len);
      lenText.textContent = `(${fmtDur(g.len, fps)})`;
      const pos = (f) => `${f / Math.max(1, g.len - 1) * 100}%`;
      const mark = (f, text, color, role) => {
        const m = el("span", `position:absolute;top:0;left:${pos(f)};transform:translateX(-50%);padding:0 3px;cursor:pointer;color:#000;background:${color};`, text);
        m.setAttribute("data-role", role);
        m.title = `${text} \xB7 ${f} (${fmtDur(f, fps)})`;
        m.addEventListener("click", () => {
          frame = f;
          show();
          request();
        });
        return m;
      };
      marks.replaceChildren(...(g.steps ?? []).map((s) => mark(s, "C", "#fff", "nc-gfx-mark-c")), ...g.out ? [
        mark(g.out, "O", "#f2c14e", "nc-gfx-mark-o")
      ] : []);
    };
    slider.addEventListener("input", () => {
      frame = Number(slider.value);
      show();
      request();
    });
    const key = (e) => {
      const tg = e.target;
      if (tg !== slider && tg.closest("input,textarea,select,[contenteditable=true]")) return false;
      const k = e.key.toLowerCase();
      if (k === "c" && (tp.stepCount ?? 1) > 1) setC.click();
      else if (k === "o") setO.click();
      else if ((k === "arrowleft" || k === "arrowright") && tg !== slider) {
        frame += (k === "arrowleft" ? -1 : 1) * (e.shiftKey ? 10 : 1);
        show();
        request();
      } else return false;
      return true;
    };
    show();
    return {
      el: box,
      key,
      /** nach Änderungen am Dokument (Felder: verzögert, damit nicht jeder Tastendruck rendert) */
      sync: (typing = false) => {
        show();
        request(typing ? 300 : 0);
      },
      dispose: () => {
        clearTimeout(timer);
        if (img.src.startsWith("blob:")) URL.revokeObjectURL(img.src);
      }
    };
  }
  #openGfxDialog(id) {
    const p = this.#data.project;
    const g = (p.doc.graphics ?? []).find((x) => x.id === id);
    if (!g) return;
    const tp = this.#templates.find((x) => x.id === g.ref);
    this.#closeGfxDialog(this.#gfxDraft?.id === id ? "rebuild" : "keep");
    if (this.#gfxDraft?.id !== id) this.#gfxDraft = {
      id,
      before: structuredClone(g),
      doc: JSON.stringify(p.doc),
      dirty: this.#dirty
    };
    const dlg = document.createElement("dialog");
    dlg.setAttribute("data-role", "nc-gfx-dialog");
    dlg.dataset.gfx = id;
    dlg.style.cssText = "position:fixed;inset:56px 16px auto auto;margin:0;width:560px;max-width:calc(100vw - 32px);min-height:min(420px,calc(100vh - 100px));max-height:calc(100vh - 80px);display:flex;flex-direction:column;padding:0;border:1px solid var(--omp-border);border-radius:0;background:var(--omp-bg-2,#1c1f22);color:var(--omp-text,#e8eaed);box-shadow:none;";
    const head = el("div", "display:flex;align-items:center;justify-content:space-between;gap:8px;padding:8px 10px;border-bottom:1px solid var(--omp-border);font-weight:600;");
    const close = btn("\u2715", "nc-gfx-dialog-close", () => this.#closeGfxDialog("cancel"));
    close.title = t("nc.gfxCancelHint");
    const pick = this.#templateSelect(g.ref);
    pick.addEventListener("change", () => pick.value && this.#setTemplate(id, pick.value));
    const title = el("span", "display:flex;align-items:center;gap:8px;min-width:0;flex:1;");
    title.append(el("span", "flex-shrink:0;", `${t("nc.gfx")}:`), pick);
    head.append(title, close);
    const body = el("div", "overflow-y:auto;padding:14px;display:flex;flex-direction:column;gap:12px;flex:1;");
    const foot = el("div", "display:flex;justify-content:flex-end;gap:8px;flex-wrap:wrap;padding:8px 10px;border-top:1px solid var(--omp-border);");
    const cancel = btn(t("nc.gfxCancel"), "nc-gfx-cancel", () => this.#closeGfxDialog("cancel"));
    cancel.title = t("nc.gfxCancelHint");
    const save = btn(t("nc.save"), "nc-gfx-save", () => void this.#saveGfxDialog(false));
    save.className = "omp-btn-primary";
    const saveRender = btn(t("nc.gfxSaveRender"), "nc-gfx-save-render", () => void this.#saveGfxDialog(true));
    saveRender.title = t("nc.gfxSaveRenderHint");
    foot.append(cancel, save, saveRender);
    dlg.append(head, body, foot);
    dlg.addEventListener("keydown", (e) => {
      e.stopPropagation();
      if (e.key === "Escape") {
        e.preventDefault();
        this.#closeGfxDialog("cancel");
      }
    });
    if (!tp) {
      const hint = el("div", DIM + "font-size:inherit;", g.ref ? t("nc.gfxMissing", {
        p0: g.ref
      }) : t("nc.gfxChooseHint"));
      hint.setAttribute("data-role", "nc-gfx-choose-hint");
      body.append(hint);
      this.append(dlg);
      dlg.show();
      this.#gfxDialog = dlg;
      dlg.addEventListener("close", () => {
        if (this.#gfxDialog === dlg) this.#gfxDialog = null;
      });
      pick.focus();
      return;
    }
    const pv = tp.provider === "renderer" ? this.#rendererPreview(id, tp) : null;
    if (pv) body.append(pv.el);
    this.#gfxForm = buildFields(tp.schema, g.data ?? {}, () => {
      p.doc.graphics = changeGfx(p.doc.graphics ?? [], g.id, {
        data: this.#gfxForm.get()
      });
      this.#dirty = true;
      this.#state.textContent = t("nc.dirty");
      this.#gfx.show(p.doc.graphics, this.#cursor, p.rate.num / p.rate.den);
      this.#showOutStale();
      pv?.sync(true);
    }, {
      add: t("nc.gfxAddItem"),
      remove: t("nc.remove")
    });
    body.append(this.#gfxForm.el);
    this.#gfxDialogSync = pv ? () => pv.sync() : null;
    dlg.addEventListener("close", () => {
      pv?.dispose();
      if (this.#gfxDialog === dlg) this.#gfxDialog = null;
    });
    dlg.addEventListener("keydown", (e) => {
      if (e.target !== pick && pv?.key(e)) e.preventDefault();
    });
    this.append(dlg);
    dlg.show();
    this.#gfxDialog = dlg;
    if (pv) {
      pv.sync();
      dlg.querySelector("[data-role=nc-gfx-scrub]")?.focus();
    } else dlg.querySelector("input,select,textarea")?.focus();
  }
  #renderGfxInspector(g) {
    const p = this.#data.project;
    const tp = this.#templates.find((x) => x.id === g.ref);
    this.#inspector.replaceChildren(el("div", "font-weight:600;margin-bottom:4px;", t("nc.gfx")), el("div", DIM, g.ref ? tp?.label ?? g.ref : t("nc.gfxPlaceholder")));
    const patch = (x) => {
      p.doc.graphics = changeGfx(p.doc.graphics ?? [], g.id, x);
      this.#touch();
    };
    const num3 = (key, label) => {
      const row = el("label", "display:flex;justify-content:space-between;gap:6px;margin-top:4px;align-items:center;");
      const i = el("input", "width:90px;");
      i.type = "number";
      i.setAttribute("data-role", `nc-gfx-${key}`);
      i.required = true;
      i.min = "0";
      i.value = String(g[key]);
      i.addEventListener("change", () => Number.isFinite(Number(i.value)) && patch({
        [key]: Number(i.value)
      }));
      row.append(el("span", "", label), i);
      this.#inspector.append(row);
    };
    num3("at", t("nc.at"));
    num3("len", t("nc.gfxLen"));
    const fps = p.rate.num / p.rate.den;
    const dur = el("div", DIM + "text-align:right;", t("nc.gfxDur", {
      p0: String(g.len),
      p1: fmtDur(g.len, fps)
    }));
    dur.setAttribute("data-role", "nc-gfx-dur");
    this.#inspector.append(dur);
    if ((tp?.stepCount ?? 1) > 1 || g.steps?.length) {
      const row = el("label", "display:flex;justify-content:space-between;gap:6px;margin-top:4px;align-items:center;");
      const i = el("input", "width:110px;");
      i.setAttribute("data-role", "nc-gfx-steps");
      i.title = t("nc.gfxStepsHint");
      i.value = (g.steps ?? []).join(", ");
      i.addEventListener("change", () => patch({
        steps: parseSteps(i.value, g.len)
      }));
      row.append(el("span", "", t("nc.gfxSteps")), i);
      this.#inspector.append(row);
    }
    {
      const row = el("label", "display:flex;justify-content:space-between;gap:6px;margin-top:4px;align-items:center;");
      const i = el("input", "width:90px;");
      i.type = "number";
      i.min = "1";
      i.placeholder = "auto";
      i.setAttribute("data-role", "nc-gfx-out");
      i.title = t("nc.gfxOutHint");
      i.value = g.out ? String(g.out) : "";
      i.addEventListener("change", () => {
        const v = i.value.trim() === "" ? void 0 : Number(i.value);
        if (v !== void 0 && !Number.isFinite(v)) return;
        patch({
          out: v
        });
        if (v !== void 0 && !(p.doc.graphics ?? []).find((x) => x.id === g.id)?.out) showToast(t("nc.gfxOutHint"));
      });
      row.append(el("span", "", t("nc.gfxOut")), i);
      this.#inspector.append(row);
    }
    if (tp && (rendererAvailable || tp.needsRenderer)) {
      const row = el("label", "display:flex;justify-content:space-between;gap:6px;margin-top:4px;align-items:center;");
      const s = el("select", "max-width:150px;");
      s.setAttribute("data-role", "nc-gfx-provider");
      const name = (v) => v === "renderer" ? t("nc.gfxProviderRenderer") : t("nc.gfxProviderBuiltin");
      for (const [v, label] of [
        [
          "",
          t("nc.gfxProviderAuto", {
            p0: name(tp.providerAuto)
          })
        ],
        [
          "builtin",
          name("builtin")
        ],
        [
          "renderer",
          name("renderer")
        ]
      ]) {
        const o = el("option", "", label);
        o.value = v;
        s.append(o);
      }
      s.value = tp.providerSet ?? "";
      s.disabled = !rendererAvailable;
      s.addEventListener("change", async () => {
        const r = await setProvider(tp.id, s.value);
        if (!r.list) return toastError(r.error ?? "");
        this.#templates = r.list;
        this.#gfx.clear();
        this.#renderAll();
        const open = this.#gfxDialog?.dataset.gfx;
        if (open) this.#openGfxDialog(open);
      });
      row.append(el("span", "", t("nc.gfxProvider")), s);
      this.#inspector.append(row);
      if (tp.needsRenderer) this.#inspector.append(el("div", "color:var(--omp-warning,#f2c14e);font-size:var(--omp-font-size-xs);margin-top:4px;", t("nc.gfxNeedsRenderer")));
    }
    const edit = btn(tp ? t("nc.gfxEdit") : t("nc.gfxChoose"), "nc-gfx-edit", () => this.#openGfxDialog(g.id));
    edit.className = "omp-btn-primary";
    edit.style.marginTop = "8px";
    this.#inspector.append(edit);
    if (!this.#templates.length) this.#inspector.append(el("div", DIM + "margin-top:6px;", t("nc.gfxNoNode")));
    const act = el("div", ROW + "margin-top:8px;");
    act.append(btn(t("nc.remove"), "nc-gfx-remove", () => this.#removeSelected(false)));
    this.#inspector.append(act);
    if (this.#gfxDialog?.dataset.gfx === g.id) this.#gfxDialogSync?.();
  }
  // ---- Voice-over ------------------------------------------------------------
  async #toggleRecording(button, latencyMs) {
    if (this.#recorder) return this.#recorder.stop();
    let stream;
    try {
      stream = await navigator.mediaDevices.getUserMedia({
        audio: {
          echoCancellation: false,
          noiseSuppression: false,
          autoGainControl: false
        }
      });
    } catch {
      return toastError(t("nc.noMic"));
    }
    const project = this.#data.project;
    const at = this.#cursor;
    const chunks = [];
    const rec = new MediaRecorder(stream);
    this.#recorder = rec;
    rec.ondataavailable = (e) => chunks.push(e.data);
    this.#meterStop = startMeter(stream, this.#meterBar, this.#meterText);
    rec.onstop = async () => {
      this.#recorder = null;
      this.#meterStop?.();
      this.#meterStop = null;
      this.#stopLive();
      button.textContent = t("nc.record");
      this.#preview.pause();
      this.#preview.muted = false;
      stream.getTracks().forEach((x) => x.stop());
      if (this.#data?.project !== project) return;
      const r = await call("POST", `/projects/${project.id}/voice`, new Blob(chunks, {
        type: rec.mimeType
      }));
      if (!r.ok) return toastError(r.error);
      this.#sources.set(r.data.ref, r.data);
      const skip = Math.max(0, Math.round(latencyMs * project.rate.num / (1e3 * project.rate.den)));
      if (skip >= r.data.frames) return;
      project.doc.clips = overwrite(project.doc.clips, {
        ref: r.data.ref,
        in: skip,
        out: r.data.frames
      }, [
        "a2"
      ], at, uid);
      this.#touch();
    };
    rec.start();
    button.textContent = t("nc.stop");
    void this.#startLive(true);
  }
  // ---- Live-Vorschau der Zeitleiste --------------------------------------------
  // Startet an der Einfügemarke (am Ende: von vorn). muted: nur Bild (Voice-over-Aufnahme).
  async #startLive(muted) {
    unlockAudio();
    if (!this.#data || this.#live) return;
    const p = this.#data.project;
    const total = timelineLength(p.doc.clips);
    if (total === 0) return;
    const refs = [
      ...new Set(p.doc.clips.map((c) => c.ref).filter((r) => !r.startsWith("vo:") && !this.#trimProxies.has(r)))
    ];
    const got = await Promise.all(refs.map((ref) => call("POST", "/proxy", {
      ref
    })));
    let missing = 0;
    got.forEach((r, i) => {
      if (r.ok && r.data.proxy.state === "done") this.#trimProxies.set(refs[i], r.data.proxy);
      else missing++;
    });
    if (missing) showToast(t("nc.liveNoProxy", {
      p0: missing
    }));
    if (this.#live || !this.isConnected || this.#data?.project !== p) return;
    const f0 = this.#cursor >= total ? 0 : this.#cursor;
    this.#cursorPlayer.video.muted = true;
    const lanes = {
      a1: new LiveLane(),
      a2: new LiveLane()
    };
    if (!muted) {
      await Promise.all([
        "a1",
        "a2"
      ].map((tr5) => {
        const a = laneAt(p.doc.clips, tr5, f0);
        const px = a && !a.clip.ref.startsWith("vo:") ? this.#trimProxies.get(a.clip.ref) : void 0;
        const r = a ? this.#sources.get(a.clip.ref)?.rate ?? p.rate : p.rate;
        return px ? lanes[tr5].mat.prime(px, r.num / r.den, a.srcFrame) : Promise.resolve();
      }));
      if (this.#live || !this.isConnected || this.#data?.project !== p) return;
    }
    for (const ln of Object.values(lanes)) ln.mat.onBlocked = () => this.#audioBlocked();
    this.#onlyPlay("live");
    this.#live = {
      raf: 0,
      t0: performance.now(),
      f0,
      f: f0,
      muted,
      cur: {},
      synced: {},
      a1: lanes.a1,
      a2: lanes.a2
    };
    if (this.#liveButton) this.#liveButton.textContent = t("nc.liveStop");
    this.#showPlaying();
    this.#deckChanged();
    this.#liveTick();
  }
  #blockedShown = false;
  // Der Browser lässt Ton erst nach einer Nutzeraktion zu: einmal darauf hinweisen, danach reicht ein Klick in die Seite.
  #audioBlocked() {
    if (this.#blockedShown) return;
    this.#blockedShown = true;
    unlockAudio();
    toastError(t("nc.audioBlocked"));
    addEventListener("pointerdown", () => {
      this.#blockedShown = false;
    }, {
      once: true
    });
  }
  #stopLive() {
    const l = this.#live;
    if (!l) return;
    cancelAnimationFrame(l.raf);
    this.#live = null;
    this.#cursorPlayer.video.pause();
    l.a1.clear();
    l.a2.clear();
    if (this.#liveButton) this.#liveButton.textContent = t("nc.livePlay");
    this.#showPlaying();
    this.#deckChanged();
    this.#cursor = Math.round(l.f);
    this.#cursorWanted = null;
    if (this.#data) this.#renderTimeline();
  }
  #liveTick() {
    const l = this.#live, d = this.#data;
    if (!l || !d) return;
    const p = d.project, fps = p.rate.num / p.rate.den;
    const f = l.f0 + (performance.now() - l.t0) / 1e3 * fps;
    l.f = f;
    if (f >= timelineLength(p.doc.clips)) return this.#stopLive();
    const fi = Math.floor(f);
    const v = laneAt(p.doc.clips, "v", fi);
    this.#liveFollow("v", v?.clip ?? null, v?.srcFrame ?? 0, this.#cursorPlayer, null, 0);
    for (const tr5 of [
      "a1",
      "a2"
    ]) {
      const a = laneAt(p.doc.clips, tr5, fi);
      const vol = a && !l.muted ? clipVolume(p.doc.clips, a.clip, fi, p.rate) : 0;
      this.#liveFollow(tr5, a?.clip ?? null, a?.srcFrame ?? 0, l[tr5].seg, l[tr5], vol);
    }
    this.#gfx.show(p.doc.graphics ?? [], fi, fps);
    for (const m of this.#timeline.querySelectorAll("[data-cursor-offset]")) m.style.left = `${f * this.#scale + Number(m.dataset.cursorOffset)}px`;
    this.#cursorLabel.textContent = `\u25B6 ${timecode(fi, p.rate.num, p.rate.den)}`;
    l.raf = requestAnimationFrame(() => this.#liveTick());
  }
  // Hält einen Spur-Player beim gewünschten Clip und Quellbild: Wechsel → neu laden; Abweichung > 12 Bilder → nachsetzen,
  // höchstens einmal je Sekunde (die Bildposition des Players kommt nur mit timeupdate, ein Stück lädt erst).
  #liveFollow(track, c, srcFrame, seg, lane, volume) {
    const l = this.#live;
    const changed = (c?.id ?? "") !== (l.cur[track] ?? "");
    l.cur[track] = c?.id ?? "";
    if (!c) {
      if (changed) lane ? lane.stop() : seg.clear();
      return;
    }
    const rate = this.#sources.get(c.ref)?.rate ?? this.#data.project.rate;
    if (c.ref.startsWith("vo:") && lane) {
      const want = srcFrame * rate.den / rate.num;
      if (changed) {
        lane.seg.video.pause();
        lane.mat.pause();
        lane.audio.src = mediaUrl(`voice/${c.ref.slice(3)}.wav`);
        lane.audio.addEventListener("error", () => toastError(t("nc.voiceUnavailable")), {
          once: true
        });
        lane.audio.currentTime = want;
        void lane.audio.play().catch(() => {
        });
      } else if (Math.abs(lane.audio.currentTime - want) > 0.25) lane.audio.currentTime = want;
      lane.audio.volume = volume;
      return;
    }
    const proxy = this.#trimProxies.get(c.ref);
    if (!proxy) return;
    if (lane) {
      lane.audio.pause();
      lane.seg.video.pause();
      lane.mat.follow(proxy, rate.num / rate.den, srcFrame, volume, performance.now());
      return;
    }
    if (changed) {
      l.synced[track] = performance.now();
      seg.load(proxy, rate);
      seg.seek(srcFrame);
      void seg.video.play().catch(() => {
      });
    } else if (Math.abs(seg.frame - srcFrame) > 12 && performance.now() - (l.synced[track] ?? 0) > 1e3) {
      l.synced[track] = performance.now();
      seg.seek(srcFrame);
      void seg.video.play().catch(() => {
      });
    }
  }
  // ---- Ausgabe ---------------------------------------------------------------
  async #render(profile) {
    if (this.#dirty) return toastError(t("nc.saveFirst"));
    const id = this.#data.project.id;
    const r = await call("POST", `/projects/${id}/${profile === "preview" ? "preview" : `render/${profile}`}`);
    if (!r.ok) return toastError(r.error);
    showToast(t("nc.renderStarted"));
    void this.#pollJobs();
  }
  async #export(path, suffix) {
    if (this.#dirty) return toastError(t("nc.saveFirst"));
    const p = this.#data.project;
    const r = await call("GET", `/projects/${p.id}/${path}`);
    if (!r.ok) return toastError(r.error);
    download(`${p.title}.${suffix}`, r.data);
  }
  // Direkt sendbare Schnittliste an eine Playout-Automation ANHÄNGEN (nie ersetzen: die Liste kann auf Sendung sein).
  async #toPlayout() {
    if (this.#dirty) return toastError(t("nc.saveFirst"));
    const p = this.#data.project;
    const r = await call("GET", `/projects/${p.id}/playout`);
    if (!r.ok) return toastError(r.error);
    if (!r.data.document) return toastError((r.data.documentProblems ?? []).join(" \xB7 "));
    const [instances, nodes] = await Promise.all([
      apiFetch("/api/v1/instances"),
      apiFetch("/api/v1/nodes")
    ]);
    if (!instances.ok || !nodes.ok) return toastError(t("nc.playoutDenied"));
    const types = new Set((await instances.json()).filter((x) => x.type === "omp-playout-automation").map((x) => x.id));
    const targets = (await nodes.json()).filter((n) => n.online && n.instance_id && types.has(n.instance_id));
    if (targets.length === 0) return toastError(t("nc.noAutomation"));
    this.#direct.replaceChildren(el("span", "", t("nc.pickAutomation")), ...targets.map((n) => btn(n.label, "nc-automation", async () => {
      if (!await confirmDialog(t("nc.appendAsk", {
        p0: r.data.events.length,
        p1: n.label
      }))) return;
      const res = await apiFetch(`/api/v1/nodes/${n.id}/methods/playlist.import`, {
        method: "POST",
        headers: {
          "Content-Type": "application/json"
        },
        body: JSON.stringify({
          documentJson: r.data.document,
          mode: "append"
        })
      });
      if (!res.ok) return toastError(t("nc.error", {
        p0: `HTTP ${res.status} ${await res.text()}`
      }));
      this.#direct.textContent = t("nc.appended", {
        p0: n.label
      });
    })));
  }
  async #pollJobs() {
    clearTimeout(this.#jobTimer);
    const data = this.#data;
    if (!data) return;
    const r = await call("GET", `/projects/${data.project.id}`);
    if (!r.ok || !this.isConnected || this.#data?.project !== data.project) return;
    const jobs = r.data.renders;
    this.#jobs.replaceChildren(...jobs.slice(0, 4).map((j) => {
      const state = j.state === "done" && j.assetId ? t("nc.inReview") : j.state === "running" ? t("nc.runningPct", {
        p0: j.progress ?? 0
      }) : t(`nc.${j.state}`);
      const row = el("div", j.state === "failed" ? "color:var(--omp-error);" : "", t("nc.job", {
        p0: j.profile,
        p1: state
      }) + (j.error ? ` \u2014 ${j.error}` : ""));
      if (j.state === "running" || j.state === "queued") {
        row.dataset.role = "nc-job-progress";
        const bar = el("div", "height:4px;background:var(--omp-surface-raised);border-radius:0;overflow:hidden;margin:2px 0 4px;");
        bar.setAttribute("role", "progressbar");
        bar.setAttribute("aria-valuenow", String(j.progress ?? 0));
        bar.append(el("div", `height:100%;width:${j.state === "running" ? j.progress ?? 0 : 0}%;background:var(--omp-info);transition:width .4s;`));
        row.append(bar);
      }
      return row;
    }));
    const preview = jobs.find((j) => j.profile === "preview" && j.state === "done");
    if (preview) {
      if (preview.id !== this.#previewShown) {
        this.#previewShown = preview.id;
        this.#preview.src = mediaUrl(`render/${preview.id}`);
      }
      this.#previewRev = preview.revision;
    }
    this.#showOutStale();
    this.#deckChanged();
    if (jobs.some((j) => j.state === "queued" || j.state === "running")) this.#jobTimer = setTimeout(() => void this.#pollJobs(), 1500);
  }
};
customElements.define("omp-newscut-view", NewsCutView);
