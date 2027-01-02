// i18n (de/en): Sprache aus <html lang> (setzt die Shell, ui/shell/i18n.ts),
// Fallback Deutsch. Eigenes Mini-t(), weil Node-Bundles keine Shell-Imports nutzen.
const T = (() => {
  const D = {
    de: {
        "x.onair": "● On Air",
        "x.step": " · Schritt ",
        "x.off": "○ Aus",
        "ogr.c25756": "Template suchen…",
        "ogr.069330": "Update",
        "ogr.83988d": "Geänderte Felder live in die laufende Grafik übernehmen",
        "ogr.c39838": "Weiter",
        "ogr.9090e4": "Steuerung",
        "ogr.25406b": "Auf Sendung / Vorlage",
        "ogr.344a7f": "Editor",
        "ogr.98b54b": "keine Vorlage gewählt",
        "ogr.79eed3": "Auf Sendung (",
        "ogr.25b279": "Klick: im Editor öffnen (Live-Update)",
        "ogr.398d8a": "Schritt ",
        "ogr.419ff4": "Diese Grafik ausblenden",
        "ogr.e8bc14": "keine Templates gefunden",
        "ctl.on": "▶ Ein", "ctl.off": "■ Aus", "ctl.offAll": "■ Alle aus", "ctl.offAllTip": "Alle stehenden Grafiken ausblenden",
        "ctl.nothing": "Nichts auf Sendung", "ctl.onairNow": "Auf Sendung: ", "ctl.unsent": "Geänderte Felder sind noch nicht auf Sendung",
        "ctl.failed": "Fehlgeschlagen: ", "ctl.offline": "Grafik-Node antwortet nicht", "ctl.layer": "Ebene ",
        "ctl.noMatch": "keine Vorlage passt zur Suche", "ctl.noFields": "Diese Vorlage hat keine Felder.",
        "ctl.fps": "{n} Bilder/s", "ctl.fpsTip": "Vom Renderer ausgelieferte Bilder je Sekunde; geändert: {c}", "pv.title": "Vorschau",
        "lib.open": "Vorlagen bearbeiten…",
        "lib.back": "‹ Zur Sendung",
        "lay.title": "Layout-Kopplung (Bildmischer)",
        "kv.text": "Text", "kv.number": "Zahl", "kv.bool": "Ja/Nein", "kv.list": "Liste", "kv.object": "Gruppe",
        "kv.remove": "Entfernen", "kv.addItem": "＋ Eintrag", "kv.addField": "＋ Feld", "kv.name": "Name"
    },
    en: {
        "x.onair": "● On air",
        "x.step": " · step ",
        "x.off": "○ Off",
        "ogr.c25756": "Search template…",
        "ogr.069330": "Update",
        "ogr.83988d": "Apply changed fields live to the running graphic",
        "ogr.c39838": "Next",
        "ogr.9090e4": "Control",
        "ogr.25406b": "On air / template",
        "ogr.344a7f": "Editor",
        "ogr.98b54b": "no template chosen",
        "ogr.79eed3": "On air (",
        "ogr.25b279": "Click: open in the editor (live update)",
        "ogr.398d8a": "Step ",
        "ogr.419ff4": "Hide this graphic",
        "ogr.e8bc14": "no templates found",
        "ctl.on": "▶ On", "ctl.off": "■ Off", "ctl.offAll": "■ All off", "ctl.offAllTip": "Hide all graphics that are on air",
        "ctl.nothing": "Nothing on air", "ctl.onairNow": "On air: ", "ctl.unsent": "Changed fields are not on air yet",
        "ctl.failed": "Failed: ", "ctl.offline": "Graphics node does not answer", "ctl.layer": "Layer ",
        "ctl.noMatch": "no template matches the search", "ctl.noFields": "This template has no fields.",
        "ctl.fps": "{n} frames/s", "ctl.fpsTip": "Frames delivered by the renderer per second; changed: {c}", "pv.title": "Preview",
        "lib.open": "Edit templates…",
        "lib.back": "‹ Back to on-air",
        "lay.title": "Layout coupling (video mixer)",
        "kv.text": "Text", "kv.number": "Number", "kv.bool": "Yes/No", "kv.list": "List", "kv.object": "Group",
        "kv.remove": "Remove", "kv.addItem": "＋ Item", "kv.addField": "＋ Field", "kv.name": "Name"
    },
  };
  const lang = document.documentElement.lang === "en" ? "en" : "de";
  return (k, p) => {
    let s = (D[lang] && D[lang][k]) ?? D.de[k] ?? k;
    if (p) for (const x in p) s = s.split("{" + x + "}").join(p[x]);
    return s;
  };
})();

// Vergleich zweier Feldwerte unabhängig von der Reihenfolge der Schlüssel (der Node liefert sie sortiert).
const same = (a, b) => {
  if (a === b) return true;
  if (!a || !b || typeof a !== "object" || typeof b !== "object" || Array.isArray(a) !== Array.isArray(b)) return false;
  const ka = Object.keys(a), kb = Object.keys(b);
  return ka.length === kb.length && ka.every((k) => k in b && same(a[k], b[k]));
};

// Node-UI-Bundle von omp-ograf (ARCHITECTURE.md §4.5, gleiches Muster wie
// omp-video-mixer-me/omp-switcher, s. dortige uibundle.rs-Doku): das
// generische, aus dem Descriptor erzeugte Panel kann `templates` (ein
// JSON-Array von {id,label,stepCount,schema}) nicht sinnvoll darstellen
// (v0-Descriptor-Schema kennt keinen Array-Typ, `main.rs` deklariert es
// pragmatisch als String wie bei den anderen Nodes dieser Art) — das
// readonly-Feld landete im generischen Panel bisher als `String(value)`
// auf dem Wert eines Objekt-Arrays, sichtbar als "[object Object]"
// (gemeldeter Bug). Ersetzt das komplett durch einen echten, aus dem
// realen EBU-OGraf-JSON-Schema (`schema.properties`) generierten
// Template-Picker + Editor (DOM-API statt HTML-String-Interpolation).
//
// Mehrere Ebenen (Nutzerwunsch 2026-10-01):
// oben die Liste der gerade on air stehenden Grafiken (Klick öffnet sie im
// Editor darunter, dort Live-Update, Weiter und Aus), "Weiter" erscheint nur
// bei Templates mit mehreren Schritten (stepCount > 1 oder -1 = unbekannt).
// „Ein“ legt je Template eine Ebene an (Ebenen-ID = Template-ID). Ebenen mit
// eigener ID (Workflow, Automation, Untertitel, Sendetest des Editors) sind über
// die On-Air-Liste genauso bedienbar.
class OmpOgrafPanel extends HTMLElement {
  connectedCallback() {
    const nodeId = this.getAttribute("node-id");
    const shadow = this.shadowRoot || this.attachShadow({ mode: "open" });
    shadow.replaceChildren(); // erneutes Einhängen desselben Elements

    const style = document.createElement("style");
    style.textContent = `
      :host {
        display: block;
        font-family: var(--omp-font, system-ui, sans-serif);
        color: var(--omp-text, #e8eaed);
        font-size: var(--omp-font-size-sm, 12px);
      }
      .search {
        width: 100%; box-sizing: border-box; height: 26px; font-size: 11px;
        border-radius: 0; margin-bottom: 6px; padding: 0 6px;
        background: var(--omp-bg-2, #1c1f22); color: var(--omp-text, #e8eaed);
        border: 1px solid var(--omp-border, #2e3338);
      }
      select.tpl-select {
        width: 100%; box-sizing: border-box; height: 26px; font-size: 11px;
        border-radius: 0; margin-bottom: 8px;
        background: var(--omp-bg-2, #1c1f22); color: var(--omp-text, #e8eaed);
        border: 1px solid var(--omp-border, #2e3338);
      }
      .fields { min-width: 0; display: flex; flex-direction: column; gap: 4px; margin-bottom: 8px; }
      .field-row { display: flex; align-items: flex-start; gap: 6px; }
      .field-label {
        width: 110px; flex-shrink: 0; padding-top: 4px; font-size: var(--omp-font-size-xs, 11px);
        color: var(--omp-text-dim, #9aa0a6); overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
      }
      .field-row input[type="text"], .field-row input[type="number"], .field-row select, .field-row textarea {
        flex: 1; min-width: 0; box-sizing: border-box; font-size: 11px; border-radius: 0;
        background: var(--omp-bg-2, #1c1f22); color: var(--omp-text, #e8eaed);
        border: 1px solid var(--omp-border, #2e3338); padding: 3px 5px;
      }
      /* flex: none — in der senkrechten Editor-Box drückte flex: 1 das Feld zum Strich zusammen, die Farbe war nicht zu sehen. */
      .field-row input[type="color"] {
        flex: none; width: 100%; box-sizing: border-box; height: 24px; padding: 2px; border-radius: 0; cursor: pointer;
        border: 1px solid var(--omp-border, #2e3338); background: var(--omp-bg-2, #1c1f22);
      }
      .field-row input[type="color"]::-webkit-color-swatch-wrapper { padding: 0; }
      .field-row input[type="color"]::-webkit-color-swatch { border: 0; border-radius: 0; }
      .field-row textarea { font-family: var(--omp-mono, monospace); resize: vertical; }
      .field-row input[type="checkbox"] { width: 16px; height: 16px; }
      /* Steuerung: feste Geometrie, damit die Knöpfe im Live-Betrieb NIE ihre
         Position ändern — vier gleich breite Spalten, feste Höhe, und der
         Weiter-Knopf behält auch bei einstufigen Templates seinen Platz
         (dann nur unsichtbar). Die Steuerung steht ganz oben, der Editor
         (variable Höhe) darunter. */
      .actions { display: grid; grid-template-columns: repeat(4, 1fr); gap: 6px; margin-bottom: 6px; }
      .actions omp-button { height: 34px; min-width: 0; }
      .ctl-target {
        display: flex; align-items: center; gap: 6px; height: 22px; margin-bottom: 6px; overflow: hidden;
        font-size: var(--omp-font-size-sm, 12px); white-space: nowrap;
      }
      .ctl-target .name { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; font-weight: 600; }
      .ctl-target .badge { flex-shrink: 0; font-size: var(--omp-font-size-xs, 11px); padding: 1px 6px; border-radius: 0;
        border: 1px solid var(--omp-border, #2e3338); color: var(--omp-text-dim, #9aa0a6); }
      .status { min-width: 0; height: 18px; overflow: hidden; }
      .status .msg { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
      .actions omp-button { white-space: nowrap; }
      .ctl-target .badge.live { border-color: #34a853; color: #34a853; }
      /* Feste Höhe (drei Zeilen, darüber hinaus scrollen): sonst springt alles darunter bei jedem Ein/Aus. */
      .onair { display: flex; flex-direction: column; gap: 3px; margin-bottom: 8px; height: 84px; overflow-y: auto; }
      .onair-head { display: flex; align-items: center; height: 22px; margin-bottom: 4px; }
      .onair-title { flex: 1; font-size: var(--omp-font-size-xs, 11px); color: var(--omp-text-dim, #9aa0a6); }
      .layer-row {
        display: flex; align-items: center; gap: 6px; padding: 0 6px; height: 26px; box-sizing: border-box; flex-shrink: 0; border-radius: 0; cursor: pointer;
        background: var(--omp-bg-2, #1c1f22); border: 1px solid var(--omp-border, #2e3338);
      }
      .layer-row.selected { border-color: var(--omp-onair, #34a853); }
      .layer-row .dot { width: 8px; height: 8px; border-radius: 50%; background: #34a853; flex-shrink: 0; }
      .layer-row .name { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
      .layer-row .step { font-size: var(--omp-font-size-xs, 11px); color: var(--omp-text-dim, #9aa0a6); }
      .layer-row button, .onair-head button {
        border: 1px solid var(--omp-border, #2e3338); background: transparent; color: var(--omp-text, #e8eaed);
        border-radius: 0; cursor: pointer; font-size: 11px; padding: 1px 6px;
      }
      .layer-row button { padding: 2px 12px; }
      .onair-head button:disabled { opacity: .4; cursor: default; }
      .status { display: flex; align-items: center; gap: 6px; font-size: var(--omp-font-size-xs, 11px); color: var(--omp-text-dim, #9aa0a6); }
      .status .dot { width: 8px; height: 8px; border-radius: 50%; background: var(--omp-border, #2e3338); flex-shrink: 0; }
      .status .dot.live { background: #34a853; }
      .status.bad { color: #ff7b72; }
      .status.bad .dot { background: #f85149; }
      .status .fps { margin-left: auto; flex-shrink: 0; }
      input:invalid { border-color: #f85149 !important; }
      p.empty { font-size: var(--omp-font-size-xs, 11px); color: var(--omp-text-dim, #9aa0a6); margin: 4px 0 0; }
    `;

    const search = document.createElement("input");
    search.type = "text";
    search.className = "search";
    search.placeholder = T("ogr.c25756");

    const select = document.createElement("select");
    select.className = "tpl-select";

    const fields = document.createElement("div");
    fields.className = "fields";

    const showBtn = document.createElement("omp-button");
    showBtn.textContent = T("ctl.on");
    showBtn.setAttribute("color", "onair");
    const updateBtn = document.createElement("omp-button");
    updateBtn.textContent = T("ogr.069330");
    updateBtn.title = T("ogr.83988d");
    updateBtn.setAttribute("color", "cue");
    // Nur sichtbar bei Templates mit mehreren Schritten.
    const continueBtn = document.createElement("omp-button");
    continueBtn.textContent = T("ogr.c39838");
    continueBtn.style.visibility = "hidden";
    const hideBtn = document.createElement("omp-button");
    hideBtn.textContent = T("ctl.off");

    const actions = document.createElement("div");
    actions.className = "actions";
    actions.append(showBtn, updateBtn, continueBtn, hideBtn);

    // Aktionen der Vorlage (OGraf customActions), nur bei stehender Grafik bedienbar
    const actionRow = document.createElement("div");
    actionRow.style.cssText = "display:flex;flex-wrap:wrap;gap:6px;margin-bottom:6px;";
    const onairHead = document.createElement("div");
    onairHead.className = "onair-head";
    const onairTitle = document.createElement("span");
    onairTitle.className = "onair-title";
    onairTitle.textContent = T("ctl.nothing");
    const allOffBtn = document.createElement("button");
    allOffBtn.type = "button";
    allOffBtn.textContent = T("ctl.offAll");
    allOffBtn.title = T("ctl.offAllTip");
    allOffBtn.disabled = true;
    onairHead.append(onairTitle, allOffBtn);
    const onair = document.createElement("div");
    onair.className = "onair";

    const status = document.createElement("div");
    status.className = "status";
    const statusDot = document.createElement("span");
    statusDot.className = "dot";
    const statusText = document.createElement("span");
    statusText.className = "msg";
    statusText.textContent = T("ctl.nothing");
    const fpsText = document.createElement("span");
    fpsText.className = "fps";
    status.append(statusDot, statusText, fpsText);

    // Welche Grafik die Knöpfe gerade steuern, und ob sie on air ist.
    const target = document.createElement("div");
    target.className = "ctl-target";
    const targetName = document.createElement("span");
    targetName.className = "name";
    const targetBadge = document.createElement("span");
    targetBadge.className = "badge";
    target.append(targetName, targetBadge);

    // Drei Teile: Steuerung (fest, oben), Auswahl (On-Air-Liste + Vorlage),
    // Editor (Felder, variable Höhe).
    const controlSection = document.createElement("omp-panel-section");
    controlSection.setAttribute("label", T("ogr.9090e4"));
    controlSection.append(target, actions, actionRow, status);

    const pickSection = document.createElement("omp-panel-section");
    pickSection.setAttribute("label", T("ogr.25406b"));
    pickSection.append(onairHead, onair, search, select);

    const editSection = document.createElement("omp-panel-section");
    editSection.setAttribute("label", T("ogr.344a7f"));
    editSection.append(fields);
    // Vorschau mit den Feldwerten, bevor etwas auf Sendung geht (Element aus library.js; blendet sich selbst aus, wenn die Vorlage keine hat)
    const preview = customElements.get("omp-ograf-preview") ? document.createElement("omp-ograf-preview") : null;
    if (preview) {
      preview.setAttribute("node-id", nodeId);
      editSection.append(preview);
    }

    // Kapitel 90.4: Vorlagen-Bibliothek/Editor (eigenes Element `omp-ograf-library`, kommt mit diesem Bundle, s. library.js).
    const libToggle = document.createElement("button");
    libToggle.type = "button";
    libToggle.textContent = T("lib.open");
    libToggle.style.cssText = "cursor:pointer;font-size:11px;padding:3px 10px;border-radius:0;border:1px solid var(--omp-border,#3a3f45);background:var(--omp-surface-raised,#2f3339);color:inherit;margin-bottom:6px;";
    const libHost = document.createElement("div");
    libHost.style.display = "none";
    const liveParts = [controlSection, pickSection, editSection];
    let libOpen = false;
    libToggle.addEventListener("click", () => {
      libOpen = !libOpen;
      libToggle.textContent = libOpen ? T("lib.back") : T("lib.open");
      libHost.style.display = libOpen ? "" : "none";
      for (const part of liveParts) part.style.display = libOpen ? "none" : "";
      if (libOpen && !libHost.firstChild && customElements.get("omp-ograf-library")) {
        const lib = document.createElement("omp-ograf-library");
        lib.setAttribute("node-id", nodeId);
        libHost.append(lib);
      }
      if (!libOpen) { templatesAt = 0; preview?.reload(); refresh(); } // im Editor können Vorlagen entstanden oder geändert worden sein
    });
    // Layout-Kopplung (Kapitel 90.8): Zonen der stehenden Grafik an den Bildmischer koppeln (Element kommt aus library.js)
    const layoutSection = document.createElement("omp-panel-section");
    layoutSection.setAttribute("label", T("lay.title"));
    if (customElements.get("omp-ograf-layout")) {
      const lay = document.createElement("omp-ograf-layout");
      lay.setAttribute("node-id", nodeId);
      layoutSection.append(lay);
    } else layoutSection.style.display = "none";
    liveParts.push(layoutSection);
    shadow.append(style, libToggle, libHost, controlSection, pickSection, editSection, layoutSection);

    // Meldung eines fehlgeschlagenen Aufrufs: bleibt in der Statuszeile stehen, bis der nächste Aufruf gelingt oder 8 s um sind.
    let failure = "";
    let failureTimer = 0;
    const fail = (msg) => {
      failure = msg;
      clearTimeout(failureTimer);
      if (msg) failureTimer = setTimeout(() => { failure = ""; renderStatus(); }, 8000);
      renderStatus();
    };
    const call = async (method, body) => {
      try {
        const r = await fetch(`/api/v1/nodes/${nodeId}/methods/${method}`, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(body || {}),
        });
        if (r.ok) fail("");
        else {
          const text = await r.text();
          let why = text;
          try { const j = JSON.parse(text); why = j.error || j.message || text; } catch { /* Klartext */ }
          fail(T("ctl.failed") + (String(why).trim().slice(0, 200) || r.status));
        }
      } catch {
        fail(T("ctl.offline"));
      }
      await refresh();
    };

    let templates = [];
    let templatesAt = 0;
    // Alle on-air stehenden Ebenen (Param "layers").
    let layers = [];
    let render = null;
    let online = true;
    // In der On-Air-Liste angeklickte Ebene; ohne Wahl gilt die vom Panel selbst angelegte (Ebenen-ID = Template-ID), sonst
    // die oberste, die die gewählte Vorlage zeigt.
    let pickedLayer = null;
    const currentLayer = () => {
      const own = layers.filter((l) => l.templateId === select.value);
      return own.find((l) => l.id === pickedLayer) || own.find((l) => l.id === select.value) || own[own.length - 1] || null;
    };

    // Property-Key -> Editor ({el, get, set}), für Show/Hide-Auslesen ohne
    // erneute Schema-Suche (Werte werden erst beim Klick aus den echten DOM-
    // Elementen gelesen, nicht separat mitgeführt — vermeidet
    // Sync-Bugs zwischen zwei Kopien desselben Zustands).
    let activeFieldEls = new Map();

    const selectedTemplate = () => templates.find((t) => t.id === select.value) || null;

    // Strukturierter Editor für Listen/Objekte (statt JSON-Text): folgt dem Schema (properties/items), ohne Schema allgemeine
    // Felder (Name, Typ, Wert). `get()` liefert den Wert, `set(v)` füllt den Editor — die Werte leben in den Feldern selbst.
    const KINDS = ["text", "number", "bool", "list", "object"];
    const kindOf = (v) => (Array.isArray(v) ? "list" : v !== null && typeof v === "object" ? "object" : typeof v === "number" ? "number" : typeof v === "boolean" ? "bool" : "text");
    const smallBtn = (label, title, onclick) => {
      const b = document.createElement("button");
      b.type = "button"; b.textContent = label; b.title = title || ""; b.addEventListener("click", onclick);
      b.style.cssText = "cursor:pointer;font-size:11px;padding:1px 6px;border-radius:0;border:1px solid var(--omp-border,#2e3338);background:var(--omp-bg-2,#1c1f22);color:var(--omp-text,#e8eaed);";
      return b;
    };
    function makeEditor(schema, initial) {
      const sc = schema || {};
      const wrap = document.createElement("div");
      wrap.style.cssText = "display:flex;flex-direction:column;gap:3px;flex:1;min-width:0;";
      const type = sc.type || (sc.properties ? "object" : sc.items ? "array" : null);
      if (Array.isArray(sc.enum) && sc.enum.length) {
        const sel = document.createElement("select");
        sc.enum.forEach((v, i) => { const o = document.createElement("option"); o.value = v; o.textContent = (sc.enumNames && sc.enumNames[i]) || v; sel.appendChild(o); });
        sel.value = initial ?? sc.default ?? sc.enum[0];
        wrap.appendChild(sel);
        return { el: wrap, get: () => (type === "integer" || type === "number" ? Number(sel.value) : sel.value), set: (v) => { sel.value = v ?? sc.enum[0]; } };
      }
      if (type === "boolean") {
        const c = document.createElement("input"); c.type = "checkbox"; c.checked = !!(initial ?? sc.default);
        wrap.appendChild(c);
        return { el: wrap, get: () => c.checked, set: (v) => { c.checked = !!v; } };
      }
      if (type === "integer" || type === "number") {
        const n = document.createElement("input"); n.type = "number"; n.step = type === "integer" ? "1" : "any";
        if (typeof sc.minimum === "number") n.min = String(sc.minimum);
        if (typeof sc.maximum === "number") n.max = String(sc.maximum);
        n.value = initial ?? sc.default ?? "";
        wrap.appendChild(n);
        return { el: wrap, get: () => (n.value === "" ? undefined : Number(n.value)), set: (v) => { n.value = v ?? ""; } }; // leer = nicht angegeben, nicht 0
      }
      if (sc.gddType === "color-rrggbb") {
        const c = document.createElement("input"); c.type = "color"; c.value = initial ?? sc.default ?? "#000000";
        wrap.appendChild(c);
        return { el: wrap, get: () => c.value, set: (v) => { c.value = v || "#000000"; } };
      }
      if (sc.gddType === "multi-line") {
        const a = document.createElement("textarea"); a.rows = 3; a.value = initial ?? sc.default ?? "";
        wrap.appendChild(a);
        return { el: wrap, get: () => a.value, set: (v) => { a.value = v ?? ""; } };
      }
      if (type !== "array" && type !== "object") {
        const t = document.createElement("input"); t.type = "text"; t.value = initial ?? sc.default ?? "";
        wrap.appendChild(t);
        return { el: wrap, get: () => t.value, set: (v) => { t.value = v ?? ""; } };
      }
      if (type === "array") {
        const rows = [];
        const list = document.createElement("div"); list.style.cssText = "display:flex;flex-direction:column;gap:3px;";
        const addRow = (v) => {
          const row = document.createElement("div"); row.style.cssText = "display:flex;gap:4px;align-items:flex-start;";
          const ed = makeEditor(sc.items || null, v);
          const rec = { row, ed };
          row.appendChild(ed.el);
          row.appendChild(smallBtn("✕", T("kv.remove"), () => { rows.splice(rows.indexOf(rec), 1); row.remove(); }));
          rows.push(rec); list.appendChild(row);
        };
        const set = (arr) => { rows.length = 0; list.innerHTML = ""; (Array.isArray(arr) ? arr : []).forEach(addRow); };
        wrap.append(list, smallBtn(T("kv.addItem"), "", () => addRow(undefined)));
        set(initial ?? sc.default ?? []);
        return { el: wrap, get: () => rows.map((r) => r.ed.get() ?? 0), set };
      }
      if (type === "object" && sc.properties) {
        const parts = [];
        const box = document.createElement("div"); box.style.cssText = "display:flex;flex-direction:column;gap:3px;border-left:2px solid var(--omp-border,#2e3338);padding-left:6px;";
        for (const [k, p] of Object.entries(sc.properties)) {
          const row = document.createElement("div"); row.style.cssText = "display:flex;gap:6px;align-items:flex-start;";
          const lab = document.createElement("span"); lab.className = "field-label"; lab.textContent = (p && p.title) || k; lab.title = (p && p.description) || k;
          const ed = makeEditor(p, initial && initial[k]);
          row.append(lab, ed.el); box.appendChild(row); parts.push([k, ed]);
        }
        wrap.appendChild(box);
        return { el: wrap, get: () => Object.fromEntries(parts.map(([k, ed]) => [k, ed.get()])), set: (v) => parts.forEach(([k, ed]) => ed.set(v ? v[k] : undefined)) };
      }
      // Ohne Schema (frei): Felder bzw. Einträge mit Typwahl
      return makeFreeEditor(type === "array" ? "list" : "object", initial);
    }
    function makeFreeValue(kind, v) {
      if (kind === "number") { const n = document.createElement("input"); n.type = "number"; n.step = "any"; n.value = v ?? 0; return { el: n, get: () => Number(n.value || 0), set: (x) => { n.value = x ?? 0; } }; }
      if (kind === "bool") { const c = document.createElement("input"); c.type = "checkbox"; c.checked = !!v; return { el: c, get: () => c.checked, set: (x) => { c.checked = !!x; } }; }
      if (kind === "list" || kind === "object") return makeFreeEditor(kind, v);
      const t = document.createElement("input"); t.type = "text"; t.value = v ?? ""; return { el: t, get: () => t.value, set: (x) => { t.value = x ?? ""; } };
    }
    function makeFreeEditor(kind, initial) {
      const wrap = document.createElement("div");
      wrap.style.cssText = "display:flex;flex-direction:column;gap:3px;flex:1;min-width:0;border-left:2px solid var(--omp-border,#2e3338);padding-left:6px;";
      const rows = [];
      const list = document.createElement("div"); list.style.cssText = "display:flex;flex-direction:column;gap:3px;";
      const addRow = (name, v) => {
        const row = document.createElement("div"); row.style.cssText = "display:flex;gap:4px;align-items:flex-start;";
        let nameIn = null;
        if (kind === "object") { nameIn = document.createElement("input"); nameIn.type = "text"; nameIn.placeholder = T("kv.name"); nameIn.value = name; nameIn.style.cssText = "width:30%;"; row.appendChild(nameIn); }
        const sel = document.createElement("select");
        KINDS.forEach((k) => { const o = document.createElement("option"); o.value = k; o.textContent = T(`kv.${k}`); sel.appendChild(o); });
        sel.value = kindOf(v);
        const rec = { row, nameIn, sel, val: makeFreeValue(sel.value, v) };
        const slot = document.createElement("div"); slot.style.cssText = "flex:1;min-width:0;display:flex;"; slot.appendChild(rec.val.el);
        sel.addEventListener("change", () => { rec.val = makeFreeValue(sel.value, undefined); slot.replaceChildren(rec.val.el); });
        row.append(sel, slot, smallBtn("✕", T("kv.remove"), () => { rows.splice(rows.indexOf(rec), 1); row.remove(); }));
        rows.push(rec); list.appendChild(row);
      };
      const set = (v) => {
        rows.length = 0; list.innerHTML = "";
        if (kind === "object") Object.entries(v && typeof v === "object" && !Array.isArray(v) ? v : {}).forEach(([k, x]) => addRow(k, x));
        else (Array.isArray(v) ? v : []).forEach((x) => addRow("", x));
      };
      wrap.append(list, smallBtn(kind === "object" ? T("kv.addField") : T("kv.addItem"), "", () => addRow(kind === "object" ? `${T("kv.name")}${rows.length + 1}` : "", "")));
      set(initial);
      const get = () => {
        if (kind === "object") return Object.fromEntries(rows.filter((r) => r.nameIn.value.trim()).map((r) => [r.nameIn.value.trim(), r.val.get()]));
        return rows.map((r) => r.val.get());
      };
      return { el: wrap, get, set };
    }


    function buildFieldRow(key, prop) {
      const row = document.createElement("div");
      row.className = "field-row";
      const label = document.createElement("span");
      label.className = "field-label";
      label.textContent = prop.title || key;
      label.title = prop.description || key;
      row.appendChild(label);

      const ed = makeEditor(prop, prop.default);
      row.appendChild(ed.el);
      activeFieldEls.set(key, ed);
      return row;
    }

    function renderFields(tpl) {
      fields.innerHTML = "";
      activeFieldEls = new Map();
      if (!tpl) return;
      const props = (tpl.schema && tpl.schema.properties) || {};
      for (const [key, prop] of Object.entries(props)) {
        fields.appendChild(buildFieldRow(key, prop || {}));
      }
      if (!activeFieldEls.size) {
        const p = document.createElement("p");
        p.className = "empty";
        p.textContent = T("ctl.noFields");
        fields.appendChild(p);
      }
    }

    function readFieldData() {
      const data = {};
      for (const [key, ed] of activeFieldEls) {
        const v = ed.get();
        if (v !== undefined) data[key] = v;
      }
      return data;
    }

    // Feldwerte aus gespeicherten Ebenen-Daten setzen (Editor öffnen).
    function applyFieldData(data) {
      for (const [key, ed] of activeFieldEls) if (data && key in data) ed.set(data[key]);
    }

    // Ist das gewählte Template on air, zeigt der Editor dessen laufende Daten.
    function loadSelected() {
      const tpl = selectedTemplate();
      renderFields(tpl);
      const layer = currentLayer();
      if (layer) applyFieldData(layer.data);
      preview?.show(tpl ? tpl.id : "", readFieldData());
      renderControls();
      renderOnAir();
    }

    select.addEventListener("change", () => { pickedLayer = null; loadSelected(); });

    // Jede Änderung an den Feldern (auch Eintrag hinzufügen/entfernen): Vorschau und Kennzeichnung „noch nicht gesendet“ nachziehen.
    let fieldsChanged = 0;
    const onFields = () => {
      cancelAnimationFrame(fieldsChanged);
      fieldsChanged = requestAnimationFrame(() => { preview?.update(readFieldData()); renderControls(); });
    };
    for (const ev of ["input", "change", "click"]) fields.addEventListener(ev, onFields);

    // Auswahlliste nach Suchtext; eine Stelle für Suche und laufende Aktualisierung, damit der Filter bestehen bleibt.
    function fillOptions() {
      const q = search.value.trim().toLowerCase();
      const live = new Set(layers.map((l) => l.templateId));
      const shown = templates.filter((t) => !q || t.label.toLowerCase().includes(q) || t.id.toLowerCase().includes(q));
      const key = JSON.stringify(shown.map((t) => [t.id, t.label, live.has(t.id)]));
      // Nur bei Änderung neu bauen, sonst klappt ein offenes Dropdown bei jeder Aktualisierung zu.
      if (select.dataset.optionsKey === key) return;
      select.dataset.optionsKey = key;
      const keep = select.value;
      select.replaceChildren(...shown.map((t) => new Option(live.has(t.id) ? `● ${t.label}` : t.label, t.id)));
      if (!shown.length) select.append(new Option(T(templates.length ? "ctl.noMatch" : "ogr.e8bc14"), ""));
      // Bleibt die Vorlage gewählt, gehören die Felder dem Bediener und werden nicht angefasst.
      if (shown.some((t) => t.id === keep)) select.value = keep;
      else loadSelected();
    }
    search.addEventListener("input", fillOptions);

    showBtn.addEventListener("click", () => {
      const tpl = selectedTemplate();
      if (!tpl || isOff(showBtn)) return;
      pickedLayer = null;
      call("show", { templateId: tpl.id, data: readFieldData() });
    });
    updateBtn.addEventListener("click", () => {
      const l = currentLayer();
      if (l && !isOff(updateBtn)) call("update", { layerId: l.id, data: readFieldData() });
    });
    continueBtn.addEventListener("click", () => {
      const l = currentLayer();
      if (l && !isOff(continueBtn)) call("continue", { layerId: l.id });
    });
    hideBtn.addEventListener("click", () => {
      const l = currentLayer();
      if (l && !isOff(hideBtn)) call("hide", { layerId: l.id });
    });
    allOffBtn.addEventListener("click", () => call("hide", {}));

    const setDisabled = (btn, off) => btn.toggleAttribute("disabled", !!off);
    const isOff = (btn) => btn.hasAttribute("disabled");

    // Knöpfe je nach Zustand des gewählten Templates: Ein nur wenn nicht on
    // air; Update/Aus nur wenn on air; Weiter nur bei mehrstufigen Templates.
    function renderControls() {
      const tpl = selectedTemplate();
      const layer = tpl ? currentLayer() : null;
      // omp-button kennt nur das ATTRIBUT disabled (keine Property) — ein
      // "btn.disabled = true" würde wirkungslos auf dem Host landen.
      setDisabled(showBtn, !tpl || !!layer);
      setDisabled(updateBtn, !layer);
      const unsent = !!layer && Object.entries(readFieldData()).some(([k, v]) => !same(v, (layer.data || {})[k]));
      updateBtn.toggleAttribute("active", unsent);
      updateBtn.title = unsent ? T("ctl.unsent") : T("ogr.83988d");
      setDisabled(hideBtn, !layer);
      // Weiter: nur bei mehrstufigen Templates vorhanden (sonst unsichtbar, der
      // Platz bleibt erhalten) und nur bedienbar, solange on air und noch ein
      // weiterer Schritt existiert.
      const steps = tpl ? tpl.stepCount ?? 1 : 1;
      const multi = steps > 1 || steps === -1;
      continueBtn.style.visibility = multi ? "visible" : "hidden";
      setDisabled(continueBtn, !layer || !layer.canContinue);
      // Beschriftung bleibt konstant (feste Knopfbreite); der Schritt steht im Zustands-Badge.
      // Aktionsknöpfe nur bei anderer Vorlage neu bauen: ein Neubau während des Klicks verschluckt ihn.
      const acts = tpl && Array.isArray(tpl.actions) ? tpl.actions : [];
      const actsKey = JSON.stringify([tpl && tpl.id, acts]);
      if (actionRow.dataset.key !== actsKey) {
        actionRow.dataset.key = actsKey;
        actionRow.replaceChildren(...acts.map((a) => {
          const ab = document.createElement("omp-button");
          ab.textContent = a.name || a.id;
          if (a.description) ab.title = a.description;
          ab.addEventListener("click", () => {
            const l = currentLayer();
            if (l && !isOff(ab)) call("action", { layerId: l.id, id: a.id });
          });
          return ab;
        }));
      }
      for (const ab of actionRow.children) setDisabled(ab, !layer);
      targetName.textContent = tpl ? tpl.label : T("ogr.98b54b");
      targetBadge.textContent = layer ? T("x.onair") + (multi ? T("x.step") + stepText(layer) : "") : T("x.off");
      targetBadge.className = layer ? "badge live" : "badge";
    }

    const stepText = (l) => (l.step + 1) + (l.stepCount > 0 ? "/" + l.stepCount : "");

    function renderStatus() {
      const bad = failure || (online ? "" : T("ctl.offline"));
      status.className = bad ? "status bad" : "status";
      statusDot.className = layers.length ? "dot live" : "dot";
      statusText.textContent = bad || (layers.length ? T("ctl.onairNow") + layers.map((l) => l.label).join(", ") : T("ctl.nothing"));
      statusText.title = statusText.textContent;
      fpsText.textContent = render && render.active && layers.length ? T("ctl.fps", { n: Math.round(render.fps) }) : "";
      fpsText.title = render ? T("ctl.fpsTip", { c: Math.round(render.changedFps) }) : "";
    }

    // On-Air-Liste: Klick auf eine Zeile öffnet die Grafik im Editor.
    function renderOnAir() {
      const cur = currentLayer();
      const key = JSON.stringify([cur && cur.id, layers.map((l) => [l.id, l.label, l.step, l.stepCount])]);
      if (onair.dataset.key === key) return;
      onair.dataset.key = key;
      onairTitle.textContent = layers.length ? T("ogr.79eed3") + layers.length + ")" : T("ctl.nothing");
      allOffBtn.disabled = !layers.length;
      onair.replaceChildren();
      for (const l of layers) {
        const row = document.createElement("div");
        row.className = "layer-row" + (cur && l.id === cur.id ? " selected" : "");
        row.title = T("ogr.25b279");
        const dot = document.createElement("span");
        dot.className = "dot";
        const name = document.createElement("span");
        name.className = "name";
        name.textContent = l.label;
        if (l.id !== l.templateId) name.textContent += ` · ${T("ctl.layer")}${l.id}`;
        row.append(dot, name);
        if (l.stepCount > 1 || l.stepCount === -1) {
          const st = document.createElement("span");
          st.className = "step";
          st.textContent = T("ogr.398d8a") + stepText(l);
          row.appendChild(st);
        }
        const off = document.createElement("button");
        off.textContent = "■";
        off.title = T("ogr.419ff4");
        off.addEventListener("click", (ev) => {
          ev.stopPropagation();
          call("hide", { layerId: l.id });
        });
        row.appendChild(off);
        row.addEventListener("click", () => {
          pickedLayer = l.id;
          if (![...select.options].some((o) => o.value === l.templateId)) {
            search.value = "";
            fillOptions();
          }
          select.value = l.templateId;
          loadSelected();
        });
        onair.appendChild(row);
      }
    }

    const param = async (name) => {
      const r = await fetch(`/api/v1/nodes/${nodeId}/params/${name}`);
      if (!r.ok) throw new Error(String(r.status));
      return (await r.json()).value;
    };
    // Die Vorlagenliste ist groß (alle Schemas) und ändert sich selten: nur alle 30 s, der On-Air-Zustand alle 2 s.
    const TEMPLATES_MS = 30000;
    let seq = 0;
    const refresh = async () => {
      const my = ++seq;
      try {
        const needTemplates = Date.now() - templatesAt > TEMPLATES_MS;
        const [t, l, r] = await Promise.all([needTemplates ? param("templates") : null, param("layers"), param("render").catch(() => null)]);
        if (t) { templates = t || []; templatesAt = Date.now(); }
        if (my !== seq) return; // eine neuere Abfrage läuft schon, ihr Stand zählt
        layers = l || [];
        render = r;
        online = true;
      } catch {
        if (my !== seq) return;
        online = false;
      }
      // zeigt ein anderer Bediener eine unbekannte (neue) Vorlage, Liste sofort nachladen
      if (online && templatesAt && layers.some((x) => !templates.some((y) => y.id === x.templateId)) && Date.now() - templatesAt > 3000) templatesAt = 0;
      fillOptions();
      renderStatus();
      renderControls();
      renderOnAir();
    };

    refresh();
    this._interval = setInterval(() => { if (!document.hidden) refresh(); }, 2000);
    this._onVisible = () => { if (!document.hidden) refresh(); };
    document.addEventListener("visibilitychange", this._onVisible);

    const ssePath = (() => {
      const token = localStorage.getItem("omp-auth-token");
      return token ? `/api/v1/events?access_token=${encodeURIComponent(token)}` : "/api/v1/events";
    })();
    this._es = new EventSource(ssePath);
    this._es.onmessage = (ev) => {
      let parsed;
      try {
        parsed = JSON.parse(ev.data);
      } catch {
        return;
      }
      if (parsed.type === `omp.tally.${nodeId}`) refresh();
    };
  }

  disconnectedCallback() {
    clearInterval(this._interval);
    document.removeEventListener("visibilitychange", this._onVisible);
    if (this._es) this._es.close();
  }
}

if (!customElements.get("omp-ograf-panel")) {
  customElements.define("omp-ograf-panel", OmpOgrafPanel);
}
