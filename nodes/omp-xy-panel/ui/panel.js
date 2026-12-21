// Bedienoberfläche des X/Y-Panels (Kapitel 38). Reine Logik: logic.js
// (`globalThis.OmpXyLogic`, davor im selben Bundle). Alles Schalten läuft über
// die Orchestrator-API (`POST /api/v1/graph/edges`), nie am Node vorbei.
//
// i18n (de/en): Sprache aus <html lang> (setzt die Shell), Fallback Deutsch.
const XY_T = (() => {
  const D = {
    de: {
      sources: "Quellen", sinks: "Ziele", home: "Home", up: "Eine Ebene hoch",
      ifcOut: "Ausgang", ifcIn: "Eingang", ifcNotRunning: "Workflow läuft nicht", ifcRouted: "{from} → Workflow-Eingang {to} geschaltet ({n} Mitglieder)",
      unassigned: "Nicht zugewiesen", all: "Alle", video: "Video", audio: "Audio", data: "Daten",
      search: "Suchen (Name, Node, Tag) …", empty: "Nichts auf dieser Ebene.", offline: "offline",
      take: "Take", nodeAll: "Alle Ports", nodeAllTip: "Ganzen Node wählen: Video und Audio gemeinsam schalten (nach Tags, sonst 1:1)", nodeRouted: "{n} Verbindungen geschaltet ({tag} nach Tags, {order} 1:1)", nodeNoPairs: "Keine passenden Ports zwischen {from} und {to}.", disconnect: "Trennen", clear: "Auswahl aufheben", autoTake: "Sofort schalten", nodeModeTags: "Nach Tags, sonst 1:1", nodeModeTagsOnly: "Nur nach Tags", nodeModeOrder: "Nur 1:1 (Reihenfolge)", nodeModeLabel: "Zuordnung der Ports",
      noSource: "keine Quelle gewählt", noSink: "kein Ziel gewählt", from: "Quelle", to: "Ziel",
      routed: "{from} → {to} geschaltet", disconnected: "{to} getrennt",
      failed: "Schalten fehlgeschlagen: {detail}", incompatible: "Quelle und Ziel passen nicht zusammen (Medientyp).",
      pickSourceFirst: "Erst eine Quelle wählen.", selected: "gewählt", liveFrom: "von {from}", notRouted: "nicht geschaltet",
      bouquets: "Bouquets", tagRouting: "Tag-Schaltung", record: "Bouquet aufzeichnen",
      recording: "Aufzeichnung: {n} Schaltung(en)", saveBouquet: "Speichern", cancel: "Abbrechen", close: "Schließen",
      bouquetName: "Name des Bouquets", noBouquets: "Noch keine Bouquets.", run: "Schalten", delete: "Löschen",
      kindRoutes: "feste Schaltungen", kindTags: "per Tags", routesN: "{n} Schaltungen",
      ranBouquet: "{name}: {n} geschaltet", missingN: "{n} nicht auffindbar/nicht schaltbar: {list}",
      sourceNode: "Quell-Node", sinkNode: "Ziel-Node", fallbackOrder: "Rest nach Reihenfolge verbinden",
      preview: "Vorschau", noPairs: "Keine Paarung gefunden — Tags an Quelle und Ziel prüfen.",
      byTag: "Tag", byOrder: "Reihenfolge", unmatched: "Ohne Partner", saveAsBouquet: "Als Bouquet speichern",
      choose: "— wählen —", saved: "Bouquet gespeichert.", removed: "Bouquet gelöscht.",
      loadError: "Daten konnten nicht geladen werden.", undo: "Rückgängig", undone: "Rückgängig gemacht ({n} Ziel(e))", undoFailed: "Rückgängig fehlgeschlagen: {detail}", needSelection: "Quell- und Ziel-Node wählen.",
      composeBundle: "Bouquet zusammenstellen", recordRoutes: "Feste Schaltungen aufzeichnen", kindBundle: "Bündel",
      bundling: "Bouquet: {n} Quelle(n) — Quellen anklicken (Reihenfolge = Kanalreihenfolge, nochmal klicken entfernt)",
      modeOrder: "1:1 (nach Reihenfolge)", modeTags: "per Tag", targetNode: "Ziel-Node", mode: "Zuordnung",
      pickTarget: "Ziel-Node wählen.", nothingToRoute: "Nichts zu schalten — Zuordnung prüfen.", moveUp: "Nach oben",
      skinNew: "Konsole 2 ▸", skinClassic: "◂ Klassisch", skinTip: "Optik umschalten (nur Darstellung)", moveDown: "Nach unten",
      bundleN: "{n} Quellen", notMatched: "Ohne Partner",
      viewList: "Listen", viewMatrix: "Matrix", viewRouter: "Router", rtLevels: "Ebenen", rtAllLevels: "Alle Ebenen", rtEmpty: "leer", rtPick: "Quelle oder Ziel wählen, dann erscheinen die Ebenen.", rtNone: "nicht belegt", otherDomain: "Andere MXL-Domain — dafür ist eine Domain-Brücke nötig.", domain: "Domain", domainAll: "alle Domains", collapseAll: "Alle zu", expandAll: "Alle auf", mxTip: "Zeile = Ziel, Spalte = Quelle. Klick auf einen Kreuzpunkt schaltet, Klick auf einen aktiven Kreuzpunkt trennt. Node-Kopf klicken: auf-/zuklappen.", mxCorner: "Ziele ↓ / Quellen →", mxGroup: "{n} Punkte, {r} geschaltet (zum Aufklappen klicken)", mxEmpty: "Keine Quellen oder Ziele für diesen Filter.",
      grant: "Schalten über dieses Panel freigeben", grantHint: "Nutzer/Gruppen mit Bedienrecht (operate) auf diesem Panel dürfen darüber beliebige Ziele schalten.", grantFailed: "Freigabe konnte nicht gespeichert werden: {detail}",
    },
    en: {
      sources: "Sources", sinks: "Destinations", home: "Home", up: "Up one level",
      ifcOut: "Output", ifcIn: "Input", ifcNotRunning: "Workflow is not running", ifcRouted: "{from} → workflow input {to} switched ({n} members)",
      unassigned: "Unassigned", all: "All", video: "Video", audio: "Audio", data: "Data",
      search: "Search (name, node, tag) …", empty: "Nothing at this level.", offline: "offline",
      take: "Take", nodeAll: "All ports", nodeAllTip: "Select the whole node: route video and audio together (by tags, otherwise 1:1)", nodeRouted: "{n} connections routed ({tag} by tags, {order} 1:1)", nodeNoPairs: "No matching ports between {from} and {to}.", disconnect: "Disconnect", clear: "Clear selection", autoTake: "Switch immediately", nodeModeTags: "By tags, otherwise 1:1", nodeModeTagsOnly: "By tags only", nodeModeOrder: "1:1 only (by order)", nodeModeLabel: "Port mapping",
      noSource: "no source selected", noSink: "no destination selected", from: "Source", to: "Destination",
      routed: "{from} → {to} routed", disconnected: "{to} disconnected",
      failed: "Routing failed: {detail}", incompatible: "Source and destination do not match (media type).",
      pickSourceFirst: "Select a source first.", selected: "selected", liveFrom: "from {from}", notRouted: "not routed",
      bouquets: "Bouquets", tagRouting: "Tag routing", record: "Record bouquet",
      recording: "Recording: {n} route(s)", saveBouquet: "Save", cancel: "Cancel", close: "Close",
      bouquetName: "Bouquet name", noBouquets: "No bouquets yet.", run: "Route", delete: "Delete",
      kindRoutes: "fixed routes", kindTags: "by tags", routesN: "{n} routes",
      ranBouquet: "{name}: {n} routed", missingN: "{n} not found / not routable: {list}",
      sourceNode: "Source node", sinkNode: "Destination node", fallbackOrder: "Connect the rest in order",
      preview: "Preview", noPairs: "No pairing found — check the tags on source and destination.",
      byTag: "tag", byOrder: "order", unmatched: "Without partner", saveAsBouquet: "Save as bouquet",
      choose: "— choose —", saved: "Bouquet saved.", removed: "Bouquet deleted.",
      loadError: "Data could not be loaded.", undo: "Undo", undone: "Undone ({n} destination(s))", undoFailed: "Undo failed: {detail}", needSelection: "Choose source and destination node.",
      composeBundle: "Compose bouquet", recordRoutes: "Record fixed routes", kindBundle: "bundle",
      bundling: "Bouquet: {n} source(s) — click sources (order = channel order, click again to remove)",
      modeOrder: "1:1 (by order)", modeTags: "by tag", targetNode: "Destination node", mode: "Mapping",
      pickTarget: "Choose a destination node.", nothingToRoute: "Nothing to route — check the mapping.", moveUp: "Move up",
      skinNew: "Console 2 ▸", skinClassic: "◂ Classic", skinTip: "Switch look (display only)", moveDown: "Move down",
      bundleN: "{n} sources", notMatched: "No partner",
      viewList: "Lists", viewMatrix: "Matrix", viewRouter: "Router", rtLevels: "Levels", rtAllLevels: "All levels", rtEmpty: "empty", rtPick: "Pick a source or destination to see its levels.", rtNone: "not connected", otherDomain: "Different MXL domain — a domain bridge is needed.", domain: "Domain", domainAll: "all domains", collapseAll: "Collapse all", expandAll: "Expand all", mxTip: "Row = destination, column = source. Click a crosspoint to route, click an active crosspoint to disconnect. Click a node header to expand/collapse.", mxCorner: "Destinations ↓ / Sources →", mxGroup: "{n} points, {r} routed (click to expand)", mxEmpty: "No sources or destinations for this filter.",
      grant: "Allow routing via this panel", grantHint: "Users/groups with operate rights on this panel may route any destination through it.", grantFailed: "Could not save the permission: {detail}",
    },
  };
  const lang = document.documentElement.lang === "en" ? "en" : "de";
  return (k, p) => {
    let s = (D[lang] && D[lang][k]) ?? D.de[k] ?? k;
    if (p) for (const x in p) s = s.split("{" + x + "}").join(p[x]);
    return s;
  };
})();

const XY_CSS = `
:host { display: block; container-type: inline-size; font-family: var(--omp-font, system-ui, sans-serif);
  font-size: var(--omp-font-size-sm, 12px); color: var(--omp-text, #eaf0fa); }
* { box-sizing: border-box; }
button { font: inherit; color: inherit; cursor: pointer; background: var(--omp-surface-raised, #172033);
  border: 1px solid var(--omp-border, #223049); border-radius: 0; padding: 3px 8px; min-height: 28px; }
button:hover:not(:disabled) { border-color: var(--omp-accent-cyan, #19d3f3); }
button:disabled { opacity: .45; cursor: default; }
button:focus-visible, input:focus-visible, select:focus-visible { outline: none; box-shadow: var(--omp-focus-ring, 0 0 0 3px rgba(25,211,243,.2)); }
input[type=search], select { font: inherit; color: inherit; background: var(--omp-bg, #080c16); border: 1px solid var(--omp-border, #223049);
  border-radius: 0; padding: 3px 6px; min-height: 28px; width: 100%; }
.root { display: flex; flex-direction: column; gap: 5px; min-height: 240px; }
.top { display: flex; flex-wrap: wrap; gap: 5px; align-items: center; justify-content: space-between; }
.top .grp { display: flex; flex-wrap: wrap; gap: 5px; align-items: center; }
.nodeall { font-size: 11px; padding: 1px 8px; margin-left: 6px; }
.nodeall.sel { outline: 2px solid currentColor; }
.auto { display: flex; gap: 6px; align-items: center; min-height: 28px; }
.tabs { display: none; gap: 8px; }
.tabs button { flex: 1; min-height: 34px; }
.tabs button.on { border-color: var(--omp-accent-cyan, #19d3f3); background: var(--omp-surface, #0f1522); }
.cols { display: grid; grid-template-columns: 1fr 1fr; gap: 5px; align-items: start; }
.side { background: var(--omp-surface, #0f1522); border: 1px solid var(--omp-border, #223049); border-radius: 0;
  padding: 5px; display: flex; flex-direction: column; gap: 5px; min-width: 0; }
.side h3 { margin: 0; font-size: var(--omp-font-size-md, 13px); }
.nav { display: flex; gap: 4px; align-items: center; flex-wrap: wrap; }
.crumbs { color: var(--omp-text-dim, #93a1ba); font-size: var(--omp-font-size-sm, 12px); overflow-wrap: anywhere; }
.chips { display: flex; gap: 4px; flex-wrap: wrap; }
.chips button { min-height: 22px; padding: 1px 7px; font-size: var(--omp-font-size-sm, 12px); }
.chips button.on { border-color: var(--omp-accent-cyan, #19d3f3); }
.list { display: flex; flex-direction: column; gap: 4px; max-height: 56vh; overflow: auto; padding-right: 2px; }
.folders { display: grid; grid-template-columns: repeat(auto-fill, minmax(120px, 1fr)); gap: 5px; }
.folder { text-align: left; min-height: 36px; display: flex; flex-direction: column; justify-content: center; }
.folder small { color: var(--omp-text-dim, #93a1ba); }
.folder.wf { border-left: 3px solid var(--omp-info, #2f8cff); }
.folder.grp { border-left: 3px solid var(--omp-accent-violet, #a45cff); }
.folder.unassigned { border-left: 3px solid var(--omp-text-disabled, #5f6368); }
.node > summary { cursor: pointer; padding: 4px 2px; color: var(--omp-text-dim, #93a1ba); font-weight: 600; }
.points { display: grid; grid-template-columns: repeat(auto-fill, minmax(120px, 1fr)); gap: 4px; padding: 2px 0 4px; }
.pt { text-align: left; min-height: 34px; display: flex; flex-direction: column; justify-content: center; overflow: hidden; }
.pt .n { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pt small { color: var(--omp-text-dim, #93a1ba); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pt.video { border-left: 3px solid var(--omp-info, #2f8cff); }
.pt.audio { border-left: 3px solid var(--omp-preset, #43a047); }
.pt.data { border-left: 3px solid var(--omp-cue, #fb8c00); }
.pt small.from { color: var(--omp-text, #eaf0fa); font-weight: 600; }
.pt.sel { border-color: var(--omp-onair, #e53935); box-shadow: var(--omp-glow-onair, 0 0 6px 1px rgba(229,57,53,.6)); }
.pt.live { background: color-mix(in srgb, var(--omp-preset, #43a047) 16%, var(--omp-surface-raised, #172033)); }
.pt.dim { opacity: .35; }
.pt.off { opacity: .55; border-style: dashed; }
.empty { color: var(--omp-text-dim, #93a1ba); padding: 6px 4px; }
.bar { display: flex; flex-wrap: wrap; gap: 5px; align-items: center; background: var(--omp-surface, #0f1522);
  border: 1px solid var(--omp-border, #223049); border-radius: 0; padding: 4px 6px; position: sticky; bottom: 0; }
.bar .txt { flex: 1 1 220px; min-width: 0; overflow-wrap: anywhere; }
.bar .txt b { color: var(--omp-accent-cyan, #19d3f3); }
.bar button.go { border-color: var(--omp-onair, #e53935); min-width: 72px; font-weight: 700; }
.msg { min-height: 14px; font-size: var(--omp-font-size-sm, 12px); }
.msg.err { color: var(--omp-error, #ef5350); }
.rec { border-color: var(--omp-cue, #fb8c00); position: static; }
.rec .items { display: flex; flex-direction: column; gap: 4px; width: 100%; font-size: var(--omp-font-size-sm, 12px); }
.rec .row { display: flex; gap: 8px; align-items: center; }
.rec .row span { flex: 1; overflow-wrap: anywhere; }
.rec .row button { min-height: 26px; padding: 0 8px; }
.modal { position: fixed; inset: 0; background: rgba(0,0,0,.6); display: flex; align-items: center; justify-content: center; z-index: 50; padding: 12px; }
.dlg { background: var(--omp-surface, #0f1522); border: 1px solid var(--omp-border, #223049); border-radius: 0;
  width: min(640px, 100%); max-height: 90vh; overflow: auto; padding: 14px; display: flex; flex-direction: column; gap: 10px; }
.dlg h3 { margin: 0; }
.dlg .row { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.dlg .row > * { flex: 1 1 160px; }
.dlg .row.btn > * { flex: 0 0 auto; }
.pairs { display: flex; flex-direction: column; gap: 4px; font-size: var(--omp-font-size-sm, 12px); }
.pairs div { padding: 4px 6px; border-radius: 0; background: var(--omp-surface-raised, #172033); overflow-wrap: anywhere; }
.pairs .un { color: var(--omp-cue, #fb8c00); }
.bq { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; padding: 6px; border: 1px solid var(--omp-border, #223049); border-radius: 0; }
.bq .nm { flex: 1 1 160px; }
.bq .full { flex: 1 1 100%; }
.bq .nm small { display: block; color: var(--omp-text-dim, #93a1ba); }
.views { display: flex; gap: 0; }
.views button { border-radius: 0; }
.views button:first-child { border-radius: 0; }
.views button:last-child { border-radius: 0; }
.views button.on { border-color: var(--omp-accent-cyan, #19d3f3); background: var(--omp-surface, #0f1522); }
.mxbox { background: var(--omp-surface, #0f1522); border: 1px solid var(--omp-border, #223049); border-radius: 0; padding: 5px; display: flex; flex-direction: column; gap: 5px; min-width: 0; }
.mxtools { display: flex; gap: 6px; flex-wrap: wrap; align-items: center; }
.mxtools input[type=search] { width: 180px; max-width: 100%; }
.mxf { display: flex; gap: 5px; align-items: center; flex-wrap: wrap; padding: 2px 6px; border-left: 3px solid var(--omp-accent-cyan, #19d3f3); }
.mxf .chips { flex-direction: column; flex-wrap: nowrap; align-items: stretch; }
.mxf { align-items: flex-start; }
.mxf.d { border-left-color: var(--omp-accent-violet, #a45cff); }
.mxtools .tip { color: var(--omp-text-dim, #93a1ba); font-size: var(--omp-font-size-sm, 12px); flex: 1 1 240px; }
.mxwrap { overflow: auto; max-height: 68vh; border: 1px solid var(--omp-border, #223049); border-radius: 0; background: var(--omp-bg, #080c16); }
table.mx { border-collapse: separate; border-spacing: 0; font-size: var(--omp-font-size-sm, 12px); }
table.mx th { background: var(--omp-surface-raised, #172033); font-weight: 600; padding: 0; white-space: nowrap; }
table.mx th.corner { position: sticky; left: 0; top: 0; z-index: 4; padding: 4px 6px; font-weight: 400; color: var(--omp-text-dim, #93a1ba); text-align: left; }
table.mx th.sgrp { position: sticky; top: 0; z-index: 3; height: var(--sgh, 24px); padding: 0 6px; text-align: left; overflow: hidden; max-width: 0; text-overflow: ellipsis; cursor: pointer; border-left: 2px solid var(--omp-border, #223049); color: var(--omp-accent-cyan, #19d3f3); }
table.mx th.sgrp.vert { padding: 4px 0; max-width: none; text-align: center; vertical-align: bottom; }
table.mx th.sgrp.vert span { display: block; writing-mode: vertical-rl; transform: rotate(180deg); margin: 0 auto; max-height: 196px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
table.mx th.scol { position: sticky; top: var(--sgh, 24px); z-index: 3; height: 150px; width: 22px; min-width: 22px; vertical-align: bottom; border-left: 1px solid var(--omp-border, #223049); }
table.mx th.scol span { display: block; writing-mode: vertical-rl; transform: rotate(180deg); padding: 6px 0; margin: 0 auto; max-height: 148px; overflow: hidden; text-overflow: ellipsis; }
table.mx th.dgrp { position: sticky; left: 0; z-index: 2; width: 160px; min-width: 160px; max-width: 160px; padding: 2px 6px; text-align: left; vertical-align: top; white-space: normal; overflow-wrap: anywhere; line-height: 1.2; cursor: pointer; border-top: 2px solid var(--omp-border, #223049); color: var(--omp-accent-violet, #a45cff); }
table.mx th.drow { position: sticky; left: 160px; z-index: 2; min-width: 140px; max-width: 260px; height: 22px; padding: 1px 6px; white-space: normal; overflow-wrap: anywhere; line-height: 1.2; text-align: left;  border-top: 1px solid var(--omp-border, #223049); }
table.mx th.video { box-shadow: inset 3px 0 0 var(--omp-info, #2f8cff); }
table.mx th.audio { box-shadow: inset 3px 0 0 var(--omp-preset, #43a047); }
table.mx th.data { box-shadow: inset 3px 0 0 var(--omp-cue, #fb8c00); }
table.mx th.scol.video { box-shadow: inset 0 -3px 0 var(--omp-info, #2f8cff); }
table.mx th.scol.audio { box-shadow: inset 0 -3px 0 var(--omp-preset, #43a047); }
table.mx th.scol.data { box-shadow: inset 0 -3px 0 var(--omp-cue, #fb8c00); }
table.mx th.off { opacity: .55; font-style: italic; }
table.mx td { width: 22px; min-width: 22px; height: 22px; padding: 0; border-top: 1px solid var(--omp-border, #223049); border-left: 1px solid var(--omp-border, #223049); text-align: center; cursor: pointer; line-height: 1; }
table.mx td.no { cursor: not-allowed; background: repeating-linear-gradient(45deg, transparent 0 4px, rgba(255,255,255,.04) 4px 8px); }
table.mx td.agg { cursor: default; }
table.mx td.on { background: var(--omp-preset, #43a047); box-shadow: inset 0 0 0 3px var(--omp-bg, #080c16); }
table.mx td.agg.on { background: color-mix(in srgb, var(--omp-preset, #43a047) 55%, transparent); }
table.mx td.sel { outline: 2px solid var(--omp-onair, #e53935); outline-offset: -2px; }
table.mx td.hl { background-color: color-mix(in srgb, var(--omp-accent-cyan, #19d3f3) 18%, transparent); }
table.mx td.on.hl { background: var(--omp-accent-cyan, #19d3f3); }
table.mx th.hl { color: var(--omp-accent-cyan, #19d3f3); background: color-mix(in srgb, var(--omp-accent-cyan, #19d3f3) 18%, var(--omp-surface-raised, #172033)); }
@container (max-width: 760px) {
  .tabs { display: flex; }
  .cols { grid-template-columns: 1fr; }
  .side.hide { display: none; }
  .list { max-height: none; }
  button { min-height: 36px; }
  .chips button { min-height: 30px; }
  .points, .folders { grid-template-columns: repeat(auto-fill, minmax(110px, 1fr)); }
  .pt { min-height: 42px; }
}
`;


// Konsole 2: dichte Pult-Optik (wie Audio-/Videomischer). Reine Darstellung; Wahl in localStorage `omp-mixer-skin`
// (gemeinsam mit den Mischern; Standard "v2" = neue Optik, "classic" = alt).
const XY_SKIN_KEY = "omp-mixer-skin";
const XY_C2_CSS = `
:host([data-skin="c2"]) {
  --omp-bg: #111; --omp-surface: #1a1a1a; --omp-surface-raised: #262626; --omp-border: #2c2c2c;
  --omp-text: #d8dde2; --omp-text-dim: #7d848c; --omp-text-disabled: #555;
  --omp-font: ui-monospace, "JetBrains Mono", "SF Mono", Menlo, Consolas, monospace;
  --omp-font-size-sm: 11px; --omp-font-size-md: 12px; --omp-radius: 3px;
  --omp-onair: #ff4040; --omp-preset: #25d366; --omp-cue: #ff9f1c; --omp-info: #1fa4e6;
  --omp-accent-cyan: #27e0f0; --omp-accent-violet: #b57bff;
  --omp-glow-onair: 0 0 8px 1px rgba(255, 64, 64, .55);
  background: #111; padding: 6px; line-height: 1.2; user-select: none;
}
:host([data-skin="c2"]) button { background: #303030; border: 1px solid #060606; text-transform: uppercase;
  letter-spacing: .03em; font-weight: 700; font-size: 10px; box-shadow: 0 1px 0 rgba(255,255,255,.12) inset, 0 1px 2px rgba(0,0,0,.5); }
:host([data-skin="c2"]) button:hover:not(:disabled) { background: #383838; }
:host([data-skin="c2"]) button.on { background: #249dac; color: #001a1f; border-color: #46e6f6; }
:host([data-skin="c2"]) .side { background: #161616; border-color: #060606; border-radius: 0; padding: 0 5px 5px; }
:host([data-skin="c2"]) .side h3 { margin: 0 -5px; padding: 5px 8px; font-size: 12px; text-align: center; background: #27c3e0; color: #04131c; text-shadow: 0 1px 0 #fff4; }
:host([data-skin="c2"]) .cols .side + .side h3 { background: #ff4f9a; }
:host([data-skin="c2"]) .pt { background: #272727; border: 1px solid #060606; border-left-width: 3px; }
:host([data-skin="c2"]) .pt.live { background: #174a2d; }
:host([data-skin="c2"]) .pt.sel { background: #4a1818; color: #fff; }
:host([data-skin="c2"]) .folder { background: #272727; text-transform: none; }
:host([data-skin="c2"]) .bar { background: #1b1b1b; border-color: #060606; }
:host([data-skin="c2"]) .bar button.go { background: #df3c3c; color: #fff; border-color: #000; }
:host([data-skin="c2"]), :host([data-skin="c2"]) * { scrollbar-color: #444 #161616; scrollbar-width: thin; }
:host([data-skin="c2"]) .dlg { background: #1a1a1a; border-color: #444; }
:host([data-skin="c2"]) input[type=search], :host([data-skin="c2"]) select { background: #06121c; color: #27e0f0; border-color: #1d3b52; }
.skin-toggle { margin-left: auto; min-height: 22px !important; padding: 0 9px !important; font-size: 10px !important; }
`;

function xyEl(tag, attrs, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k === "class") e.className = v;
    else if (k.startsWith("on")) e.addEventListener(k.slice(2), v);
    else if (k === "text") e.textContent = v;
    else e.setAttribute(k, v === true ? "" : v);
  }
  for (const c of kids.flat()) if (c !== null && c !== undefined && c !== false) e.append(c.nodeType ? c : document.createTextNode(String(c)));
  return e;
}

const XY_RT_CSS = `
.rt { display: flex; flex-direction: column; gap: 8px; }
.rt .blk { background: #141a24; border: 1px solid #0a0d13; border-radius: 0; padding: 6px 8px 8px; }
.rt .blk > h4 { margin: 0 0 6px; font-size: 14px; font-weight: 500; }
.rt .banks { display: flex; gap: 4px; margin: 0 0 6px 4px; flex-wrap: wrap; }
.rt .banks button { min-width: 90px; background: #232b38; border-color: #0a0d13; font-size: 11px; }
.rt .banks button.on { background: #3a4a63; border-color: #6d86ad; color: #fff; }
.rt .row { display: flex; gap: 8px; align-items: stretch; }
.rt .tiles { flex: 1; display: grid; grid-template-columns: repeat(auto-fill, minmax(62px, 1fr)); grid-auto-rows: 66px; gap: 6px;
  min-height: 138px; max-height: 280px; overflow: auto; align-content: start;
  background-image: repeating-linear-gradient(#0000 0 66px, #0000 66px 72px); }
.rt .side-btns { display: grid; grid-template-columns: repeat(2, 62px); grid-auto-rows: 66px; gap: 6px; padding-left: 8px; border-left: 1px solid #0a0d13; align-content: start; }
.rt .side-btns button, .rt .tiles button { width: 100%; height: 100%; padding: 2px; font-size: 10px; line-height: 1.15; text-align: center; border-radius: 0;
  display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 2px; overflow: hidden; overflow-wrap: anywhere; text-transform: none; letter-spacing: 0; }
.rt .tiles button { background: #2a3350; border: 1px solid #0a0d13; color: #aab8ff; font-family: ui-monospace, monospace; }
.rt .tiles button .n { font-weight: 600; }
.rt .tiles button small { font-size: 9px; opacity: .8; }
.rt .tiles button.audio { background: #1f3a2b; color: #8fe0a8; }
.rt .tiles button.data { background: #2a2748; color: #b0a8f0; }
.rt .tiles button.video { background: #2a3350; color: #aab8ff; }
.rt .tiles button.live { box-shadow: inset 0 0 0 1px #3fbf6a; }
.rt .tiles button.sel { background: #d8d8d8; color: #111; border-color: #fff; }
.rt .tiles button.dim { opacity: .3; }
.rt .tiles button.off { opacity: .45; border-style: dashed; }
.rt .tiles button.folder { background: #3a3220; color: #e8c97a; }
.rt .tiles .none { background: #1b212c; border: 1px solid #10151d; border-radius: 0; }
.rt .side-btns button { background: #232b38; border: 1px solid #0a0d13; color: #9fb0c8; }
.rt .side-btns button:disabled { opacity: .35; cursor: default; }
.rt .side-btns button.clear { color: #6fb4ff; }
.rt .side-btns button.disc { color: #e0b44a; font-size: 9px; letter-spacing: -0.04em; }
.rt .side-btns button.take { background: #5a1818; color: #ff6060; border-color: #a02020; font-weight: 600; }
.rt .side-btns button.take:disabled { opacity: .35; }
.rt .lv { display: flex; gap: 8px; align-items: stretch; min-height: 150px; }
.rt .lv .lvall { width: 70px; flex: none; background: #3a3414; color: #ffe27a; border: 1px solid #0a0d13; border-radius: 0; font-size: 11px; }
.rt .lvg { flex: 1 1 0; min-width: 90px; display: flex; flex-direction: column; gap: 4px; border: 1px solid; border-radius: 0; padding: 4px; }
.rt .lvg.audio { flex-grow: 3; border-color: #2c8a54; background: #0f2418; }
.rt .lvg.video { border-color: #8a5a22; background: #2a1d0f; }
.rt .lvg.data { border-color: #4a45a0; background: #17162e; }
.rt .lvg > button.lvh { background: none; border: 0; box-shadow: none; min-height: 20px; font-size: 13px; }
.rt .lvg.video > .lvh { color: #ffb35c; } .rt .lvg.audio > .lvh { color: #5be08a; } .rt .lvg.data > .lvh { color: #9d93ff; }
.rt .lvc { display: grid; grid-template-columns: repeat(auto-fill, minmax(72px, 1fr)); grid-auto-rows: 78px; gap: 4px; max-height: 164px; overflow: auto; }
.rt .lvc button { display: flex; flex-direction: column; justify-content: space-between; align-items: stretch; padding: 2px; min-width: 0; overflow: hidden;
  font-size: 10px; line-height: 1.15; border: 1px solid #0a0d13; border-radius: 0; text-transform: none; letter-spacing: 0; }
.rt .lvg.video .lvc button { background: #4a331a; color: #ffcf96; }
.rt .lvg.audio .lvc button { background: #17402a; color: #a6efbf; }
.rt .lvg.data .lvc button { background: #26244a; color: #c4beff; }
.rt .lvc button.off { opacity: .32; }
.rt .lvc button .n { font-weight: 700; overflow: hidden; overflow-wrap: anywhere; max-height: 24px; }
.rt .lvc button .p { overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
.rt .lvc button .c { background: #000; color: #d8dde2; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
.rt .lvhint { color: var(--omp-text-dim, #93a1ba); align-self: center; flex: 1; text-align: center; }
.dom { font-size: 9px; color: #ffe27a; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; max-width: 100%; }
.rt .tiles button.sel .dom, .rt .tiles button.sel small { color: #333; opacity: 1; }
.rt .tiles button.sel:hover:not(:disabled) { background: #e8e8e8; color: #111; }
`;

class OmpXyPanel extends HTMLElement {
  connectedCallback() {
    if (this._started) { this._restart && this._restart(); return; }
    this._started = true;
    const L = globalThis.OmpXyLogic;
    const t = XY_T;
    const shadow = this.attachShadow({ mode: "open" });
    shadow.append(xyEl("style", { text: XY_CSS + XY_C2_CSS + XY_RT_CSS }));
    const host = this;
    const skinNow = () => { try { return new URLSearchParams(location.search).get("skin") === "classic" || localStorage.getItem(XY_SKIN_KEY) === "classic" ? "classic" : "v2"; } catch { return "v2"; } };
    const applySkin = (skin) => host.setAttribute("data-skin", skin === "v2" ? "c2" : "classic");
    applySkin(skinNow());

    // ---- Zustand ----------------------------------------------------------
    const st = {
      sources: [], sinks: [], ifcSources: [], ifcSinks: [], ifcVirtual: [], edges: [], nodes: [], groupTree: { groups: {} }, workflows: [], bouquets: [],
      model: L.buildModel({ nodes: [], groupTree: null, workflows: [] }),
      names: new Map(), // nodeId → Anzeigename ohne Instanz-Kurz-ID
      side: {
        // open: vom Bediener auf-/zugeklappte Nodes (nodeId → bool), überlebt jedes Neuzeichnen; scroll: Listenposition.
        src: { path: [], media: "", query: "", open: new Map(), scroll: 0 },
        dst: { path: [], media: "", query: "", open: new Map(), scroll: 0 },
      },
      selSrc: null, selDst: null, selSrcNode: null, selDstNode: null,
      auto: localStorage.getItem("omp-xy-auto") !== "0",
      nodeMode: ["tags", "tagsOnly", "order"].includes(localStorage.getItem("omp-xy-nodemode")) ? localStorage.getItem("omp-xy-nodemode") : "tags",
      tab: "src",
      view: ["matrix", "router"].includes(localStorage.getItem("omp-xy-view")) ? localStorage.getItem("omp-xy-view") : "list",
      rt: { off: new Set() }, // abgewählte Ebenen (Port-IDs)
      domain: null, // Domain-Filter: null = Vorgabe (eigene Domain eines abgeschotteten Workflows), "" = alle
      mx: { sm: "", sq: "", dm: "", dq: "", closedSrc: new Set(), closedDst: new Set(), top: 0, left: 0 },
      draft: null, // null = aus, sonst [{from,to}]
      bundle: null, // null = aus, sonst {items:[Quellpunkte], name, mode}
      modal: null,
      msg: "", msgErr: false, loaded: false,
    };
    let lastSig = "";

    // Workflow-Schnittstellen (Kap. 88): Kopien der Sender unter virtuellen Ausgangs-Nodes, virtuelle Eingangs-Senken.
    // Bei gleicher ID gewinnt das Original (steht in der Map zuletzt).
    const rawSources = () => [...st.ifcSources, ...st.sources];
    const rawSinks = () => [...st.ifcSinks, ...st.sinks];
    const domainOf = (p) => p.domain || "default";
    const domains = () => [...new Set([...st.sources, ...st.sinks].map(domainOf))].sort();
    const multiDomain = () => domains().length > 1;
    // Ein Panel in einem abgeschotteten Workflow zeigt ohne eigene Wahl nur dessen Domain.
    const ownDomain = () => (st.workflows.find((w) => w.ownDomain && Object.values(w.runtime || {}).some((r) => r && r.nodeId === panelId)) || {}).ownDomain || "";
    const domainFilter = () => (!multiDomain() ? "" : st.domain === null ? ownDomain() : st.domain);
    const inDomain = (p) => !domainFilter() || p.ifc || domainOf(p) === domainFilter();
    const allSources = () => rawSources().filter(inDomain);
    const allSinks = () => rawSinks().filter(inDomain);
    const domLabel = (d) => (st.workflows.find((w) => w.ownDomain === d) || {}).name || d;
    const domBadge = (p) => (multiDomain() && !p.ifc ? xyEl("span", { class: "dom", title: t("domain") + ": " + domainOf(p), text: "⬡ " + domLabel(domainOf(p)) }) : null);
    const bySrc = () => new Map(allSources().map((p) => [p.id, p]));
    const byDst = () => new Map(allSinks().map((p) => [p.id, p]));

    // ---- API ----------------------------------------------------------------
    const jget = async (url) => {
      const r = await fetch(url);
      if (!r.ok) throw new Error(`${url}: ${r.status}`);
      return r.json();
    };
    const jgetOpt = async (url) => {
      try { const r = await fetch(url); return r.ok ? await r.json() : null; } catch { return null; }
    };
    const panelId = this.getAttribute("node-id") || "";
    const panelHdr = () => (panelId ? { "X-OMP-Panel": panelId } : {});
    const GRANTS = "xy-panel-grants";
    async function loadGrant() {
      const me = await jgetOpt("/api/v1/auth/whoami");
      if (!me || !me.canConfigure || !panelId) return { can: false, on: false };
      const doc = (await jgetOpt(`/api/v1/layouts/${GRANTS}`)) || {};
      return { can: true, on: !!(doc.grants && doc.grants[panelId]) };
    }
    async function saveGrant(on) {
      const doc = (await jgetOpt(`/api/v1/layouts/${GRANTS}`)) || {};
      const grants = { ...(doc.grants || {}) };
      if (on) grants[panelId] = true; else delete grants[panelId];
      const r = await fetch(`/api/v1/layouts/${GRANTS}`, {
        method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ grants }),
      });
      if (!r.ok) throw new Error((await r.text()).trim() || String(r.status));
    }
    async function connect(from, to) {
      if (to.ifc) return connectIfc(to, [from.id]);
      const r = await fetch("/api/v1/graph/edges", {
        method: "POST", headers: { "Content-Type": "application/json", ...panelHdr() },
        body: JSON.stringify({ from: from.id, to: to.id }),
      });
      if (!r.ok) throw new Error((await r.text()).trim() || String(r.status));
    }
    async function connectIfc(to, senderIds) {
      const r = await fetch(`/api/v1/workflows/${encodeURIComponent(to.ifc.workflowId)}/interface/inputs/${encodeURIComponent(to.ifc.name)}/connect`, {
        method: "POST", headers: { "Content-Type": "application/json", ...panelHdr() }, body: JSON.stringify({ senderIds }),
      });
      if (!r.ok) throw new Error((await r.text()).trim() || (r.status === 409 ? t("ifcNotRunning") : String(r.status)));
    }
    async function disconnect(to) {
      if (to.ifc) {
        const r = await fetch(`/api/v1/workflows/${encodeURIComponent(to.ifc.workflowId)}/interface/inputs/${encodeURIComponent(to.ifc.name)}/disconnect`, { method: "POST", headers: panelHdr() });
        if (!r.ok) throw new Error((await r.text()).trim() || String(r.status));
        return;
      }
      const r = await fetch(`/api/v1/graph/edges/${encodeURIComponent(to.id)}`, { method: "DELETE", headers: panelHdr() });
      if (!r.ok) throw new Error((await r.text()).trim() || String(r.status));
    }
    async function loadBouquets() {
      const blob = await jgetOpt(`/api/v1/layouts/${L.BOUQUET_LAYOUT}`);
      return L.parseBouquets(blob);
    }
    async function mutateBouquets(fn) {
      const fresh = await loadBouquets(); // frisch lesen: andere Panels könnten gespeichert haben
      const next = fn(fresh);
      const r = await fetch(`/api/v1/layouts/${L.BOUQUET_LAYOUT}`, {
        method: "PUT", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ version: 1, bouquets: next }),
      });
      if (!r.ok) throw new Error((await r.text()).trim() || String(r.status));
      st.bouquets = next;
    }

    async function refresh(full) {
      try {
        const [graph, sources, sinks] = await Promise.all([
          jget("/api/v1/graph"), jget("/api/v1/sources"), jget("/api/v1/sinks"),
        ]);
        let slow = null;
        if (full || !st.loaded) {
          const [layout, workflows, bouquets] = await Promise.all([
            jgetOpt("/api/v1/layouts/default"), jgetOpt("/api/v1/workflows"), loadBouquets(),
          ]);
          slow = { layout, workflows, bouquets };
        }
        // Workflow-Schnittstellen: nur für Workflows, die eine definiert haben (jede Antwort enthält die aktuell speisenden Sender).
        const wfList = (slow ? slow.workflows : st.workflows) || [];
        const ifcWf = (Array.isArray(wfList) ? wfList : []).filter((w) => {
          const i = w.definition && w.definition.interface;
          return i && ((i.outputs || []).length + (i.inputs || []).length > 0);
        });
        const resolved = (await Promise.all(ifcWf.map((w) => jgetOpt(`/api/v1/workflows/${encodeURIComponent(w.id)}/interface`)))).filter(Boolean);
        const sig = JSON.stringify([graph, sources, sinks, slow, resolved]);
        if (sig === lastSig && st.loaded) return;
        lastSig = sig;
        st.nodes = graph.nodes || [];
        st.edges = graph.edges || [];
        st.sources = L.normSources(sources);
        st.sinks = L.normSinks(sinks);
        const ifcPts = L.interfacePoints(resolved, st.sources, { out: t("ifcOut"), in: t("ifcIn") });
        st.ifcSources = ifcPts.sources;
        st.ifcSinks = ifcPts.sinks;
        st.ifcVirtual = ifcPts.virtual;
        st.names = L.nodeNames([...rawSources(), ...rawSinks()]);
        if (slow) {
          st.groupTree = (slow.layout && slow.layout.groups) || { groups: {} };
          st.workflows = Array.isArray(slow.workflows) ? slow.workflows : [];
          st.bouquets = slow.bouquets;
        }
        st.model = L.buildModel({ nodes: st.nodes, groupTree: st.groupTree, workflows: st.workflows, virtual: st.ifcVirtual, sinks: st.sinks });
        // Auswahl verwerfen, wenn der Punkt verschwunden ist; Pfade auf gültige Ordner kürzen.
        if (st.selSrc && !bySrc().has(st.selSrc)) st.selSrc = null;
        if (st.selSrcNode && !allSources().some((x) => x.nodeId === st.selSrcNode)) st.selSrcNode = null;
        if (st.selDstNode && !allSinks().some((x) => x.nodeId === st.selDstNode)) st.selDstNode = null;
        if (st.selDst && !byDst().has(st.selDst)) st.selDst = null;
        for (const s of [st.side.src, st.side.dst]) {
          const ok = s.path.findIndex((f) => !st.model.folders.has(f));
          if (ok >= 0) s.path = s.path.slice(0, ok);
        }
        st.loaded = true;
        if (st.msg === t("loadError")) setMsg("");
        render();
      } catch (e) {
        if (!st.loaded) setMsg(t("loadError"), true);
      }
    }

    // ---- Aktionen ---------------------------------------------------------------
    function setMsg(text, err) {
      st.msg = text; st.msgErr = !!err;
      const m = shadow.getElementById("msg");
      if (m) { m.textContent = text; m.className = "msg" + (err ? " err" : ""); }
    }
    const nodeName = (p) => st.names.get(p.nodeId) ?? L.stripInstanceId(p.nodeLabel);
    const pointName = (p) => L.fullName(p, nodeName(p));

    // Undo (60 s): vor jeder Änderung den bisherigen Zustand der betroffenen Ziele merken.
    const UNDO_MS = 60000;
    const undoStack = []; // {at, prev:[{to, from|null}]}
    function pushUndo(tos) {
      const rm = L.routeMap(st.edges);
      tos = tos.filter((to) => !to.ifc); // Workflow-Eingänge sind nicht rückgängig zu machen (keine Kante)
      if (!tos.length) return;
      undoStack.push({ at: Date.now(), prev: tos.map((to) => ({ to, from: rm.get(to.id) ?? null })) });
      updateUndo();
    }
    function liveUndo() {
      while (undoStack.length && Date.now() - undoStack[0].at > UNDO_MS) undoStack.shift();
      return undoStack[undoStack.length - 1];
    }
    function updateUndo() {
      const b = shadow.getElementById("undo");
      if (!b) return;
      const e = liveUndo();
      b.disabled = !e;
      b.textContent = "↶ " + t("undo") + (e ? ` (${Math.max(0, Math.ceil((UNDO_MS - (Date.now() - e.at)) / 1000))})` : "");
    }
    async function doUndo() {
      const e = liveUndo();
      if (!e) { updateUndo(); return; }
      undoStack.pop();
      const bad = []; let n = 0;
      for (const p of e.prev) {
        try { if (p.from) await connect({ id: p.from }, p.to); else await disconnect(p.to); n++; }
        catch (err) { bad.push(err.message); }
      }
      await refresh(false);
      updateUndo();
      if (bad.length) setMsg(t("undoFailed", { detail: bad.join("; ") }), true); else setMsg(t("undone", { n }));
    }

    async function doTake(from, to) {
      if (!L.compatible(from, to)) { setMsg(t(L.domainConflict(from, to) ? "otherDomain" : "incompatible"), true); return; }
      if (st.draft) {
        if (!st.draft.some((d) => d.from.id === from.id && d.to.id === to.id)) st.draft.push({ from, to });
        st.selDst = null; render(); return;
      }
      try {
        pushUndo([to]);
        await connect(from, to);
        setMsg(t("routed", { from: pointName(from), to: pointName(to) }));
        st.selDst = null;
        await refresh(false);
      } catch (e) { setMsg(t("failed", { detail: e.message }), true); }
    }
    async function doDisconnect(to) {
      try {
        pushUndo([to]);
        await disconnect(to);
        setMsg(t("disconnected", { to: pointName(to) }));
        st.selDst = null;
        await refresh(false);
      } catch (e) { setMsg(t("failed", { detail: e.message }), true); }
    }
    /** Mehrere Schaltungen nacheinander; Fehler einzeln sammeln statt abzubrechen. */
    async function runRoutes(routes) {
      let ok = 0; const bad = [];
      if (routes.length) pushUndo(routes.map((r) => r.to));
      for (const r of routes) {
        try { await connect(r.from, r.to); ok++; } catch (e) { bad.push(`${pointName(r.to)} (${e.message})`); }
      }
      await refresh(false);
      return { ok, bad };
    }

    /** Ganzer Node → ganzer Node: Ports gleichen Medientyps nach gemeinsamen Tags, je nach st.nodeMode mit 1:1-Rückfall oder nur 1:1. */
    async function doNodeTake(srcNode, dstNode) {
      const srcs = allSources().filter((x) => x.nodeId === srcNode);
      const dsts = allSinks().filter((x) => x.nodeId === dstNode);
      const ifcSink = dsts.find((d) => d.ifc);
      if (ifcSink) {
        // Workflow-Eingang: alle Quellen des Nodes auf einmal, der Orchestrator ordnet sie den Mitgliedern nach Format zu.
        const ids = srcs.filter((x) => x.online).map((x) => x.id);
        const from = nodeNameById(srcNode), to = nodeNameById(dstNode);
        if (!ids.length) { setMsg(t("nodeNoPairs", { from, to }), true); return; }
        try {
          await connectIfc(ifcSink, ids);
          setMsg(t("ifcRouted", { from, to, n: ids.length }));
        } catch (e) { setMsg(t("failed", { detail: e.message }), true); }
        st.selDstNode = null;
        await refresh(false);
        return;
      }
      const plan = L.planTagRoutes(srcs, dsts, { fallbackOrder: st.nodeMode === "tags", byTags: st.nodeMode !== "order" });
      const from = nodeNameById(srcNode), to = nodeNameById(dstNode);
      if (!plan.routes.length) { setMsg(t("nodeNoPairs", { from, to }), true); return; }
      const { ok, bad } = await runRoutes(plan.routes);
      st.selDstNode = null;
      if (bad.length) setMsg(t("failed", { detail: bad.join("; ") }), true);
      else setMsg(t("nodeRouted", { n: ok, tag: plan.routes.filter((r) => r.reason === "tag").length, order: plan.routes.filter((r) => r.reason === "order").length }));
      render();
    }
    function nodeNameById(id) {
      const p = allSources().find((x) => x.nodeId === id) || allSinks().find((x) => x.nodeId === id);
      return st.names.get(id) ?? L.stripInstanceId(p ? p.nodeLabel : id);
    }
    function pickNode(kind, id) {
      if (kind === "src") {
        st.selSrcNode = st.selSrcNode === id ? null : id; st.selSrc = null;
        if (st.selSrcNode && st.selDstNode && st.auto) { doNodeTake(st.selSrcNode, st.selDstNode); return; }
        if (st.selSrcNode) st.tab = "dst";
      } else {
        st.selDstNode = st.selDstNode === id ? null : id; st.selDst = null;
        if (st.selDstNode && st.selSrcNode && st.auto) { doNodeTake(st.selSrcNode, st.selDstNode); return; }
        if (st.selDstNode && !st.selSrcNode) setMsg(t("pickSourceFirst"));
      }
      render();
    }

    function pick(kind, p) {
      if (kind === "src") st.selSrcNode = null; else st.selDstNode = null;
      if (kind === "src" && st.bundle) {
        const i = st.bundle.items.findIndex((x) => x.id === p.id);
        if (i >= 0) st.bundle.items.splice(i, 1); else st.bundle.items.push(p);
        render(); return;
      }
      if (kind === "src") {
        st.selSrc = st.selSrc === p.id ? null : p.id;
        if (st.selSrc) {
          const dst = byDst().get(st.selDst);
          if (dst && st.auto) { doTake(p, dst); return; }
          st.tab = "dst"; // Mobil: nach der Quellwahl gleich zu den Zielen
        }
      } else {
        st.selDst = st.selDst === p.id ? null : p.id;
        const src = bySrc().get(st.selSrc);
        if (st.selDst && src && st.auto) { doTake(src, p); return; }
        if (st.selDst && !src) setMsg(t("pickSourceFirst"));
      }
      render();
    }

    // ---- Rendering ------------------------------------------------------------------
    const root = xyEl("div", { class: "root" });
    shadow.append(root);

    function renderPoint(kind, p, routeOfSink, srcMap) {
      const sel = kind === "src" ? (st.bundle ? st.bundle.items.some((x) => x.id === p.id) : st.selSrc === p.id) : st.selDst === p.id;
      const selSrcPt = bySrc().get(st.selSrc);
      let dim = false;
      if (kind === "dst" && selSrcPt) dim = !L.compatible(selSrcPt, p);
      let sub = nodeName(p);
      let live = false;
      let subTitle = "";
      if (kind === "dst") {
        const from = p.ifc ? (p.feedSenderIds || [])[0] : routeOfSink.get(p.id);
        if (from) {
          const s = srcMap.get(from);
          sub = "◄ " + (s ? pointName(s) : from.slice(0, 8));
          subTitle = t("liveFrom", { from: s ? pointName(s) : from });
          live = true;
        } else sub = t("notRouted");
      } else if (st.selDst) {
        const d = byDst().get(st.selDst);
        dim = !L.compatible(p, d);
      }
      return xyEl("button", {
        class: ["pt", p.mediaType, sel ? "sel" : "", live ? "live" : "", dim ? "dim" : "", p.online ? "" : "off"].filter(Boolean).join(" "),
        title: `${pointName(p)}${subTitle ? "\n" + subTitle : ""}${p.tags.length ? "\n" + p.tags.join(", ") : ""}${p.online ? "" : "\n" + t("offline")}`,
        "aria-pressed": sel ? "true" : "false",
        onclick: () => pick(kind, p),
      }, xyEl("span", { class: "n", text: L.shortLabel(p, nodeName(p)) }), xyEl("small", { class: live ? "from" : "", text: sub }), domBadge(p));
    }

    function renderSide(kind) {
      const s = st.side[kind];
      const all = kind === "src" ? allSources() : allSinks();
      const filtered = L.filterPoints(all, { media: s.media, query: "" });
      const lvl = L.levelContents(st.model, s.path, L.groupPointsByNode(filtered)); // Brotkrumen
      const routeOfSink = L.routeMap(st.edges);
      const srcMap = bySrc();
      const title = kind === "src" ? t("sources") : t("sinks");

      const crumbText = [t("home"), ...lvl.crumbs.map((c) => L.folderLabel({ kind: c.kind, label: c.label }, t))].join(" › ");
      const nav = xyEl("div", { class: "nav" },
        xyEl("button", { "aria-label": t("home"), title: t("home"), disabled: s.path.length === 0, onclick: () => { s.path = []; render(); } }, "⌂"),
        xyEl("button", { "aria-label": t("up"), title: t("up"), disabled: s.path.length === 0, onclick: () => { s.path = s.path.slice(0, -1); render(); } }, "↑"),
        xyEl("span", { class: "crumbs", text: crumbText }));

      const chips = xyEl("div", { class: "chips" },
        ...[["", "all"], ["video", "video"], ["audio", "audio"], ["data", "data"]].map(([m, key]) =>
          xyEl("button", { class: s.media === m ? "on" : "", onclick: () => { s.media = m; render(); } }, t(key))));

      const search = xyEl("input", { type: "search", placeholder: t("search"), value: s.query, "aria-label": t("search"), "data-side": kind });
      search.value = s.query;
      search.addEventListener("input", () => { s.query = search.value; renderList(); });

      const listHost = xyEl("div", { class: "list" });
      const renderList = () => {
        const f2 = L.filterPoints(all, { media: s.media, query: s.query });
        // Suche gilt über alle Ebenen: Treffer als flache Node-Liste, unabhängig von Ordner/Home.
        const searching = s.query.trim() !== "";
        const byNode = L.groupPointsByNode(f2);
        const l2 = searching
          ? { folders: [], nodes: [...byNode].map(([id, points]) => ({ id, label: points[0].nodeLabel, points })) }
          : L.levelContents(st.model, s.path, byNode);
        listHost.replaceChildren();
        if (l2.folders.length) {
          listHost.append(xyEl("div", { class: "folders" }, l2.folders.map((f) =>
            xyEl("button", { class: "folder " + (f.kind === "workflow" ? "wf" : f.kind === "group" ? "grp" : "unassigned"), onclick: () => { s.path = [...s.path, f.id]; render(); } },
              xyEl("span", { text: L.folderLabel(f, t) }), xyEl("small", { text: String(f.count) })))));
        }
        for (const n of l2.nodes) {
          const nsel = (kind === "src" ? st.selSrcNode : st.selDstNode) === n.id;
          const wasOpen = s.open.get(n.id);
          const det = xyEl("details", { class: "node", open: (wasOpen !== undefined ? wasOpen : n.points.length <= 8 || s.query.trim() !== "") ? true : null },
            xyEl("summary", {},
              `${st.names.get(n.id) ?? L.stripInstanceId(n.label)} (${n.points.length}) `,
              (n.points.length > 1 || n.points[0].ifc) ? xyEl("button", { class: "nodeall" + (nsel ? " sel" : ""), title: t("nodeAllTip"), "aria-pressed": nsel ? "true" : "false",
                onclick: (e) => { e.preventDefault(); e.stopPropagation(); pickNode(kind, n.id); } }, "⇉ " + t("nodeAll")) : ""),
            xyEl("div", { class: "points" }, n.points.map((p) => renderPoint(kind, p, routeOfSink, srcMap))));
          det.addEventListener("toggle", () => s.open.set(n.id, det.open));
          listHost.append(det);
        }
        if (!l2.folders.length && !l2.nodes.length) listHost.append(xyEl("div", { class: "empty", text: t("empty") }));
      };
      renderList();
      listHost.addEventListener("scroll", () => { s.scroll = listHost.scrollTop; });
      // scrollTop lässt sich erst setzen, wenn der Knoten im DOM hängt (nach root.replaceChildren in render()).
      queueMicrotask(() => { listHost.scrollTop = s.scroll; });
      return xyEl("section", { class: "side" + (st.tab === kind ? "" : " hide") }, xyEl("h3", { text: title }), nav, chips, search, listHost);
    }

    /** Kreuzschiene: Zeilen = Ziele, Spalten = Quellen, gruppiert nach Node (auf-/zuklappbar). */
    function renderMatrix() {
      const m = st.mx;
      const srcs = L.filterPoints(allSources(), { media: m.sm, query: m.sq });
      const dsts = L.filterPoints(allSinks(), { media: m.dm, query: m.dq });
      const routeOf = L.routeMap(st.edges);
      const feeds = (d) => (d.ifc ? new Set(d.feedSenderIds || []) : new Set(routeOf.has(d.id) ? [routeOf.get(d.id)] : []));
      const feedOf = new Map(dsts.map((d) => [d.id, feeds(d)]));
      const units = (points, closed) => [...L.groupPointsByNode(points)].map(([id, pts]) => ({
        id, pts, label: (st.names.get(id) ?? L.stripInstanceId(pts[0].nodeLabel)) + (multiDomain() && !pts[0].ifc ? " ⬡ " + domLabel(domainOf(pts[0])) : ""), closed: closed.has(id) && pts.length > 1,
      })).sort((a, b) => a.label.localeCompare(b.label));
      const cu = units(srcs, m.closedSrc), ru = units(dsts, m.closedDst);

      const filt = (title, mk, qk, side) => xyEl("div", { class: "mxf " + side },
        xyEl("b", { text: title }),
        xyEl("div", { class: "chips" }, ...[["", "all"], ["video", "video"], ["audio", "audio"], ["data", "data"]].map(([k, key]) =>
          xyEl("button", { class: m[mk] === k ? "on" : "", onclick: () => { m[mk] = k; render(); } }, t(key)))),
        (() => { const i = xyEl("input", { type: "search", placeholder: t("search"), "aria-label": title + ": " + t("search"), "data-side": "mx" + qk }); i.value = m[qk];
          i.addEventListener("input", () => { m[qk] = i.value; render(); }); return i; })());
      const tools = xyEl("div", { class: "mxtools" },
        filt(t("sources"), "sm", "sq", "s"), filt(t("sinks"), "dm", "dq", "d"),
        xyEl("button", { onclick: () => { m.closedSrc = new Set(cu.map((u) => u.id)); m.closedDst = new Set(ru.map((u) => u.id)); render(); } }, "▸ " + t("collapseAll")),
        xyEl("button", { onclick: () => { m.closedSrc.clear(); m.closedDst.clear(); render(); } }, "▾ " + t("expandAll")),
        xyEl("span", { class: "tip", text: t("mxTip") }));
      if (!cu.length || !ru.length) return xyEl("div", { class: "mxbox" }, tools, xyEl("div", { class: "empty", text: t("mxEmpty") }));

      // Spalten: je Node entweder jeder Punkt einzeln oder eine Sammelspalte.
      const cols = [];
      for (const u of cu) { if (u.closed) cols.push({ u, pts: u.pts, agg: true }); else for (const p of u.pts) cols.push({ u, pts: [p], agg: false }); }
      const gh = xyEl("tr", {}, xyEl("th", { class: "corner", rowspan: 2, colspan: 2, text: t("mxCorner") }),
        ...cu.map((u) => xyEl("th", { class: "sgrp" + ((u.closed ? 1 : u.pts.length) <= 4 ? " vert" : ""), colspan: u.closed ? 1 : u.pts.length, title: u.label, onclick: () => { if (u.pts.length > 1) { if (m.closedSrc.has(u.id)) m.closedSrc.delete(u.id); else m.closedSrc.add(u.id); render(); } } },
          xyEl("span", { text: (u.pts.length > 1 ? (u.closed ? "▸ " : "▾ ") : "") + u.label }))));
      const ph = xyEl("tr", {}, ...cols.map((c) => c.agg
        ? xyEl("th", { class: "scol", title: c.u.label }, xyEl("span", { text: `${c.u.label} (${c.pts.length})` }))
        : xyEl("th", { class: `scol ${c.pts[0].mediaType} ${c.pts[0].online ? "" : "off"}`, title: pointName(c.pts[0]) + (c.pts[0].tags.length ? "\n" + c.pts[0].tags.join(", ") : ""), "data-c": c.pts[0].id },
          xyEl("span", { text: L.shortLabel(c.pts[0], c.u.label) }))));
      const rows = [];
      for (const u of ru) {
        const rs = u.closed ? [{ pts: u.pts, agg: true }] : u.pts.map((p) => ({ pts: [p], agg: false }));
        rs.forEach((r, i) => {
          const tds = cols.map((c) => {
            if (!r.agg && !c.agg) {
              const s = c.pts[0], d = r.pts[0];
              const ok = L.compatible(s, d), on = feedOf.get(d.id).has(s.id);
              return xyEl("td", { class: [on ? "on" : ok ? "" : "no", st.selSrc === s.id && st.selDst === d.id ? "sel" : ""].filter(Boolean).join(" "),
                "data-c": s.id, "data-r": d.id, title: `${pointName(s)} → ${pointName(d)}` });
            }
            const n = c.pts.reduce((a, s) => a + r.pts.filter((d) => feedOf.get(d.id).has(s.id)).length, 0);
            return xyEl("td", { class: "agg" + (n ? " on" : ""), title: t("mxGroup", { n: c.pts.length * r.pts.length, r: n }) });
          });
          const cells = [];
          if (i === 0) cells.push(xyEl("th", { class: "dgrp", rowspan: rs.length, title: u.label, onclick: () => { if (u.pts.length > 1) { if (m.closedDst.has(u.id)) m.closedDst.delete(u.id); else m.closedDst.add(u.id); render(); } } },
            (u.pts.length > 1 ? (u.closed ? "▸ " : "▾ ") : "") + u.label));
          cells.push(r.agg ? xyEl("th", { class: "drow", text: `${u.label} (${u.pts.length})` })
            : xyEl("th", { class: `drow ${r.pts[0].mediaType} ${r.pts[0].online ? "" : "off"}`, title: pointName(r.pts[0]) + (r.pts[0].tags.length ? "\n" + r.pts[0].tags.join(", ") : ""), "data-r": r.pts[0].id, text: L.shortLabel(r.pts[0], u.label) }));
          rows.push(xyEl("tr", {}, ...cells, ...tds));
        });
      }
      const table = xyEl("table", { class: "mx" }, xyEl("thead", {}, gh, ph), xyEl("tbody", {}, rows));
      if (cu.some((u) => (u.closed ? 1 : u.pts.length) <= 4)) table.style.setProperty("--sgh", "206px");
      const wrap = xyEl("div", { class: "mxwrap" }, table);
      let hl = [];
      const clearHl = () => { hl.forEach((e) => e.classList.remove("hl")); hl = []; };
      table.addEventListener("mouseover", (e) => {
        const td = e.target.closest("td[data-c]");
        clearHl();
        if (!td) return;
        const c = td.getAttribute("data-c"), r = td.getAttribute("data-r");
        hl = [td, ...table.querySelectorAll(`th[data-c="${CSS.escape(c)}"], th[data-r="${CSS.escape(r)}"]`)];
        hl.forEach((x) => x.classList.add("hl"));
      });
      table.addEventListener("mouseleave", clearHl);
      table.addEventListener("click", (e) => {
        const td = e.target.closest("td[data-c]");
        if (!td || td.classList.contains("no")) return;
        const s = bySrc().get(td.getAttribute("data-c")), d = byDst().get(td.getAttribute("data-r"));
        if (!s || !d) return;
        const on = feedOf.get(d.id) && feedOf.get(d.id).has(s.id);
        if (!st.auto) { st.selSrc = s.id; st.selDst = d.id; st.selSrcNode = null; st.selDstNode = null; render(); return; }
        if (on) doDisconnect(d); else doTake(s, d);
      });
      wrap.addEventListener("scroll", () => { m.top = wrap.scrollTop; m.left = wrap.scrollLeft; });
      queueMicrotask(() => { wrap.scrollTop = m.top; wrap.scrollLeft = m.left; });
      return xyEl("div", { class: "mxbox" }, tools, wrap);
    }

    // ---- Router-Ansicht ----------------------------------------------------------
    /** Ports der gewählten Nodes und die daraus folgende Ebenen-Planung. */
    function routerState() {
      const srcs = st.selSrcNode ? allSources().filter((x) => x.nodeId === st.selSrcNode) : [];
      const dsts = st.selDstNode ? allSinks().filter((x) => x.nodeId === st.selDstNode) : [];
      const ifc = dsts.find((d) => d.ifc) || null;
      const plan = L.levelPlan(srcs, ifc ? [] : dsts, { mode: st.nodeMode, off: st.rt.off });
      const feedIds = ifc ? srcs.filter((x) => x.online && !st.rt.off.has(x.id)).map((x) => x.id) : [];
      return { srcs, dsts, ifc, plan, feedIds };
    }
    async function routerTake() {
      const r = routerState();
      if (!r.srcs.length || !r.dsts.length) return;
      const from = nodeNameById(st.selSrcNode), to = nodeNameById(st.selDstNode);
      if (r.ifc) {
        if (!r.feedIds.length) { setMsg(t("nodeNoPairs", { from, to }), true); return; }
        try { await connectIfc(r.ifc, r.feedIds); setMsg(t("ifcRouted", { from, to, n: r.feedIds.length })); }
        catch (e) { setMsg(t("failed", { detail: e.message }), true); }
        await refresh(false); render(); return;
      }
      const routes = r.plan.routes;
      if (!routes.length) {
        setMsg(r.srcs.every((a) => r.dsts.every((b) => L.domainConflict(a, b))) ? t("otherDomain") : t("nodeNoPairs", { from, to }), true);
        return;
      }
      if (st.draft) {
        for (const x of routes) if (!st.draft.some((d) => d.from.id === x.from.id && d.to.id === x.to.id)) st.draft.push(x);
        st.selDstNode = null; render(); return;
      }
      const { ok, bad } = await runRoutes(routes);
      if (bad.length) setMsg(t("failed", { detail: bad.join("; ") }), true);
      else setMsg(t("nodeRouted", { n: ok, tag: routes.filter((x) => x.reason === "tag").length, order: routes.filter((x) => x.reason === "order").length }));
      render();
    }
    async function routerDisconnect(sinks) {
      pushUndo(sinks);
      const bad = [];
      for (const d of sinks) { try { await disconnect(d); } catch (e) { bad.push(`${pointName(d)} (${e.message})`); } }
      await refresh(false);
      if (bad.length) setMsg(t("failed", { detail: bad.join("; ") }), true);
      else setMsg(t("disconnected", { to: nodeNameById(st.selDstNode) }));
      render();
    }
    function routerPick(kind, nodeId) {
      const key = kind === "src" ? "selSrcNode" : "selDstNode";
      st.selSrc = null; st.selDst = null;
      st[key] = st[key] === nodeId ? null : nodeId;
      if (st[key] && st.auto && st.selSrcNode && st.selDstNode) { render(); routerTake(); return; }
      render();
    }

    /** Eine Kachel je Node (Quelle bzw. Ziel); seine einzelnen Ports stehen als Ebenen in der Mitte. */
    function renderNodeTile(kind, n, routeOfSink, srcMap) {
      const sel = (kind === "src" ? st.selSrcNode : st.selDstNode) === n.id;
      const count = (m) => n.points.filter((p) => p.mediaType === m).length;
      const parts = [["video", "V"], ["audio", "A"], ["data", "D"]].filter(([m]) => count(m)).map(([m, k]) => count(m) + k).join(" · ");
      const other = kind === "src" ? st.selDstNode : st.selSrcNode;
      let dim = false;
      if (other) {
        const o = (kind === "src" ? allSinks() : allSources()).filter((x) => x.nodeId === other);
        dim = !n.points.some((p) => o.some((q) => p.ifc || q.ifc || (kind === "src" ? L.compatible(p, q) : L.compatible(q, p))));
      }
      let sub = parts, live = false;
      if (kind === "dst") {
        const feeds = n.points.flatMap((p) => (p.ifc ? p.feedSenderIds || [] : routeOfSink.has(p.id) ? [routeOfSink.get(p.id)] : []));
        const names = [...new Set(feeds.map((id) => (srcMap.get(id) ? nodeName(srcMap.get(id)) : id.slice(0, 8))))];
        live = names.length > 0;
        if (live) sub = "◄ " + names.join(", ");
      }
      const name = st.names.get(n.id) ?? L.stripInstanceId(n.label);
      const cls = ["node-tile", count("video") ? "video" : count("audio") ? "audio" : "data", sel ? "sel" : "", live ? "live" : "", dim ? "dim" : "",
        n.points.some((p) => p.online) ? "" : "off"].filter(Boolean).join(" ");
      return xyEl("button", { class: cls, title: `${name} (${parts})${live ? "\n" + sub : ""}`, "aria-pressed": sel ? "true" : "false", onclick: () => routerPick(kind, n.id) },
        xyEl("span", { class: "n", text: name }), xyEl("small", { text: sub }), domBadge(n.points[0]));
    }

    function renderLevels(r, routeOfSink, srcMap) {
      const toggle = (ids, off) => { for (const id of ids) { if (off) st.rt.off.add(id); else st.rt.off.delete(id); } render(); };
      const all = xyEl("button", { class: "lvall", onclick: () => { st.rt.off.clear(); render(); } }, t("rtAllLevels"));
      if (!r.plan.rows.length) return xyEl("div", { class: "lv" }, all, xyEl("div", { class: "lvhint", text: t("rtPick") }));
      const toSinks = r.dsts.length > 0 && !r.ifc;
      const group = (media) => {
        const rows = r.plan.rows.filter((x) => x.media === media);
        const ids = rows.map((x) => x.port.id);
        return xyEl("div", { class: "lvg " + media },
          xyEl("button", { class: "lvh", disabled: !rows.length, onclick: () => toggle(ids, !rows.every((x) => x.off)) }, t(media)),
          xyEl("div", { class: "lvc" }, rows.map((x) => {
            const label = L.shortLabel(x.port, nodeName(x.port));
            const planned = x.from ? L.shortLabel(x.from, nodeName(x.from)) : "";
            const cur = toSinks ? srcMap.get(routeOfSink.get(x.port.id)) : null;
            const curText = !toSinks ? "" : cur ? `${nodeName(cur)} ${L.shortLabel(cur, nodeName(cur))}` : t("rtNone");
            return xyEl("button", {
              class: x.off ? "off" : "", "aria-pressed": x.off ? "false" : "true",
              title: pointName(x.port) + (planned ? "\n◄ " + pointName(x.from) : "") + (curText ? "\n" + curText : ""),
              onclick: () => toggle([x.port.id], !x.off),
            }, xyEl("span", { class: "n", text: label }), xyEl("span", { class: "p", text: planned ? "◄ " + planned : "" }), xyEl("span", { class: "c", text: curText }));
          })));
      };
      return xyEl("div", { class: "lv" }, all, group("video"), group("audio"), group("data"));
    }

    /** Router-Ansicht: Quellen-Bank, Ebenen, Ziele-Bank, Take (Kachelraster wie ein Hardware-Router-Panel). */
    function renderRouter() {
      const routeOfSink = L.routeMap(st.edges);
      const srcMap = new Map(rawSources().map((p) => [p.id, p]));
      const MIN_TILES = 18;
      const bank = (kind) => {
        const s = st.side[kind];
        const byNode = L.groupPointsByNode(kind === "src" ? allSources() : allSinks());
        const top = L.levelContents(st.model, [], byNode);
        const lvl = L.levelContents(st.model, s.path, byNode);
        const banks = xyEl("div", { class: "banks" },
          xyEl("button", { class: s.path.length === 0 ? "on" : "", onclick: () => { s.path = []; render(); } }, t("home")),
          top.folders.map((f) => xyEl("button", { class: s.path[0] === f.id ? "on" : "", title: L.folderLabel(f, t), onclick: () => { s.path = [f.id]; render(); } }, L.folderLabel(f, t))));
        const tiles = [
          ...lvl.folders.map((f) => xyEl("button", { class: "folder", onclick: () => { s.path = [...s.path, f.id]; render(); } },
            xyEl("span", { class: "n", text: L.folderLabel(f, t) }), xyEl("small", { text: String(f.count) }))),
          ...lvl.nodes.map((n) => renderNodeTile(kind, n, routeOfSink, srcMap)),
        ];
        while (tiles.length < MIN_TILES) tiles.push(xyEl("div", { class: "none" }));
        return { banks, tiles: xyEl("div", { class: "tiles" }, tiles) };
      };
      const r = routerState();
      const connected = r.plan.rows.filter((x) => !x.off && r.dsts.length && !r.ifc && routeOfSink.has(x.port.id)).map((x) => x.port);
      const ifcFed = r.ifc && (r.ifc.feedSenderIds || []).length ? [r.ifc] : [];
      const cut = r.ifc ? ifcFed : connected;
      const canTake = !!(r.srcs.length && r.dsts.length && (r.ifc ? r.feedIds.length : r.plan.routes.length));
      const anySel = st.selSrcNode || st.selDstNode;
      const clearSel = () => { st.selSrcNode = null; st.selDstNode = null; st.rt.off.clear(); render(); };
      const sb = bank("src");
      const db = bank("dst");
      return xyEl("div", { class: "rt" },
        xyEl("div", { class: "blk" }, xyEl("h4", { text: t("sources") }), sb.banks,
          xyEl("div", { class: "row" }, sb.tiles, xyEl("div", { class: "side-btns" },
            xyEl("button", { class: "clear", disabled: !anySel, onclick: clearSel }, t("clear"))))),
        xyEl("div", { class: "blk" }, xyEl("h4", { text: t("rtLevels") }), renderLevels(r, routeOfSink, srcMap)),
        xyEl("div", { class: "blk" }, xyEl("h4", { text: t("sinks") }), db.banks,
          xyEl("div", { class: "row" }, db.tiles, xyEl("div", { class: "side-btns" },
            xyEl("button", { class: "clear", disabled: !anySel, onclick: clearSel }, t("clear")),
            xyEl("button", { class: "disc", disabled: !cut.length, onclick: () => routerDisconnect(cut) }, t("disconnect")),
            xyEl("button", { disabled: !liveUndo(), onclick: doUndo }, "↶ " + t("undo")),
            xyEl("button", { class: "take", disabled: !canTake, onclick: routerTake }, t("take"))))));
    }

    function renderBar() {
      const src = bySrc().get(st.selSrc);
      const dst = byDst().get(st.selDst);
      const connected = dst && L.routeMap(st.edges).has(dst.id);
      const nodeMode = st.selSrcNode && st.selDstNode;
      const txt = xyEl("div", { class: "txt" },
        xyEl("span", {}, t("from") + ": "), src ? xyEl("b", { text: pointName(src) }) : st.selSrcNode ? xyEl("b", { text: "⇉ " + nodeNameById(st.selSrcNode) }) : xyEl("i", { text: t("noSource") }),
        "  →  ",
        xyEl("span", {}, t("to") + ": "), dst ? xyEl("b", { text: pointName(dst) }) : st.selDstNode ? xyEl("b", { text: "⇉ " + nodeNameById(st.selDstNode) }) : xyEl("i", { text: t("noSink") }));
      const nodeModeSel = (st.selSrcNode || st.selDstNode) ? xyEl("select", { "aria-label": t("nodeModeLabel"), title: t("nodeModeLabel"), onchange: (e) => {
        st.nodeMode = e.target.value;
        try { localStorage.setItem("omp-xy-nodemode", st.nodeMode); } catch { /* ignorieren */ }
      } }, xyEl("option", { value: "tags", text: t("nodeModeTags") }), xyEl("option", { value: "tagsOnly", text: t("nodeModeTagsOnly") }), xyEl("option", { value: "order", text: t("nodeModeOrder") })) : null;
      if (nodeModeSel) nodeModeSel.value = st.nodeMode;
      return xyEl("div", { class: "bar" }, txt, ...(nodeModeSel ? [nodeModeSel] : []),
        xyEl("button", { class: "go", disabled: !(nodeMode || (src && dst)), onclick: () => nodeMode ? doNodeTake(st.selSrcNode, st.selDstNode) : doTake(src, dst) }, t("take")),
        xyEl("button", { disabled: !connected, onclick: () => doDisconnect(dst) }, t("disconnect")),
        xyEl("button", { id: "undo", disabled: !liveUndo(), onclick: doUndo }, "↶ " + t("undo")),
        xyEl("button", { disabled: !(src || dst || st.selSrcNode || st.selDstNode), onclick: () => { st.selSrc = null; st.selDst = null; st.selSrcNode = null; st.selDstNode = null; render(); }, title: t("clear") }, "✕"));
    }

    function renderDraft() {
      if (!st.draft) return null;
      const name = xyEl("input", { type: "search", placeholder: t("bouquetName"), "aria-label": t("bouquetName") });
      return xyEl("div", { class: "bar rec" },
        xyEl("div", { class: "txt" }, t("recording", { n: st.draft.length })),
        xyEl("div", { class: "items" }, st.draft.map((d, i) =>
          xyEl("div", { class: "row" }, xyEl("span", { text: `${pointName(d.from)} → ${pointName(d.to)}` }),
            xyEl("button", { "aria-label": t("delete"), onclick: () => { st.draft.splice(i, 1); render(); } }, "✕")))),
        name,
        xyEl("button", { disabled: !st.draft.length, onclick: async () => {
          const nm = name.value.trim();
          if (!nm) { name.focus(); return; }
          try {
            const b = L.routesBouquet(nm, st.draft);
            await mutateBouquets((list) => [...list, b]);
            st.draft = null; setMsg(t("saved")); render();
          } catch (e) { setMsg(t("failed", { detail: e.message }), true); }
        } }, t("saveBouquet")),
        xyEl("button", { onclick: () => { st.draft = null; render(); } }, t("cancel")));
    }

    function renderBundle() {
      if (!st.bundle) return null;
      const b = st.bundle;
      const name = xyEl("input", { type: "search", placeholder: t("bouquetName"), "aria-label": t("bouquetName") });
      name.value = b.name;
      name.addEventListener("input", () => { b.name = name.value; });
      const mode = xyEl("select", { "aria-label": t("mode") },
        xyEl("option", { value: "order", text: t("modeOrder") }), xyEl("option", { value: "tags", text: t("modeTags") }));
      mode.value = b.mode;
      mode.addEventListener("change", () => { b.mode = mode.value; });
      const move = (i, d) => { const j = i + d; if (j < 0 || j >= b.items.length) return; [b.items[i], b.items[j]] = [b.items[j], b.items[i]]; render(); };
      return xyEl("div", { class: "bar rec" },
        xyEl("div", { class: "txt" }, t("bundling", { n: b.items.length })),
        xyEl("div", { class: "items" }, b.items.map((p, i) =>
          xyEl("div", { class: "row" }, xyEl("span", { text: `${t(p.mediaType || "data")} · ${pointName(p)}` }),
            xyEl("button", { "aria-label": t("moveUp"), title: t("moveUp"), disabled: i === 0, onclick: () => move(i, -1) }, "↑"),
            xyEl("button", { "aria-label": t("moveDown"), title: t("moveDown"), disabled: i === b.items.length - 1, onclick: () => move(i, 1) }, "↓"),
            xyEl("button", { "aria-label": t("delete"), onclick: () => { b.items.splice(i, 1); render(); } }, "✕")))),
        name, mode,
        xyEl("button", { disabled: !b.items.length, onclick: async () => {
          const nm = b.name.trim();
          if (!nm) { name.focus(); return; }
          try {
            await mutateBouquets((list) => [...list, L.bundleBouquet(nm, b.items, b.mode)]);
            st.bundle = null; setMsg(t("saved")); render();
          } catch (e) { setMsg(t("failed", { detail: e.message }), true); }
        } }, t("saveBouquet")),
        xyEl("button", { onclick: () => { st.bundle = null; render(); } }, t("cancel")));
    }

    function nodeOptions(points, selected) {
      const seen = new Map();
      for (const p of points) if (!seen.has(p.nodeId)) seen.set(p.nodeId, st.names.get(p.nodeId) ?? L.stripInstanceId(p.nodeLabel));
      const sel = xyEl("select", {}, xyEl("option", { value: "", text: t("choose") }),
        [...seen.entries()].sort((a, b) => a[1].localeCompare(b[1])).map(([id, label]) => xyEl("option", { value: id, text: label })));
      sel.value = selected || "";
      return sel;
    }

    function openTagDialog() {
      const srcPt = bySrc().get(st.selSrc);
      const dstPt = byDst().get(st.selDst);
      const d = { src: srcPt ? srcPt.nodeId : "", dst: dstPt ? dstPt.nodeId : "", fallback: false };
      st.modal = () => {
        const sSel = nodeOptions(st.sources, d.src);
        const kSel = nodeOptions(st.sinks, d.dst);
        const fb = xyEl("input", { type: "checkbox" }); fb.checked = d.fallback;
        const sNode = st.sources.find((p) => p.nodeId === d.src);
        const kNode = st.sinks.find((p) => p.nodeId === d.dst);
        let plan = null;
        if (sNode && kNode) {
          plan = L.planTagRoutes(st.sources.filter((p) => p.nodeId === d.src), st.sinks.filter((p) => p.nodeId === d.dst), { fallbackOrder: d.fallback });
        }
        const nm = xyEl("input", { type: "search", placeholder: t("bouquetName"), "aria-label": t("bouquetName") });
        const rerender = () => { st.modal && showModal(); };
        sSel.addEventListener("change", () => { d.src = sSel.value; rerender(); });
        kSel.addEventListener("change", () => { d.dst = kSel.value; rerender(); });
        fb.addEventListener("change", () => { d.fallback = fb.checked; rerender(); });
        const pairs = xyEl("div", { class: "pairs" });
        if (!plan) pairs.append(xyEl("div", { text: t("needSelection") }));
        else {
          if (!plan.routes.length) pairs.append(xyEl("div", { text: t("noPairs") }));
          for (const r of plan.routes) {
            pairs.append(xyEl("div", { text: `${r.from.label} → ${r.to.label}  (${r.reason === "tag" ? t("byTag") + ": " + r.tags.join(", ") : t("byOrder")})` }));
          }
          for (const u of plan.unmatched) pairs.append(xyEl("div", { class: "un", text: `${t("unmatched")}: ${u.label}` }));
        }
        return xyEl("div", { class: "dlg", role: "dialog", "aria-label": t("tagRouting") },
          xyEl("h3", { text: t("tagRouting") }),
          xyEl("div", { class: "row" }, xyEl("label", {}, t("sourceNode"), sSel), xyEl("label", {}, t("sinkNode"), kSel)),
          xyEl("label", { class: "auto" }, fb, t("fallbackOrder")),
          xyEl("div", {}, xyEl("b", { text: t("preview") }), pairs),
          xyEl("div", { class: "row" }, nm),
          xyEl("div", { class: "row btn" },
            xyEl("button", { class: "go", disabled: !(plan && plan.routes.length), onclick: async () => {
              const res = await runRoutes(plan.routes);
              st.modal = null; showModal();
              setMsg(res.bad.length ? t("failed", { detail: res.bad.join("; ") }) : t("ranBouquet", { name: t("tagRouting"), n: res.ok }), res.bad.length > 0);
            } }, t("run")),
            xyEl("button", { disabled: !(sNode && kNode), onclick: async () => {
              const name = nm.value.trim();
              if (!name) { nm.focus(); return; }
              try {
                const b = L.tagsBouquet(name, { id: d.src, label: sNode.nodeLabel }, { id: d.dst, label: kNode.nodeLabel }, d.fallback);
                await mutateBouquets((list) => [...list, b]);
                st.modal = null; showModal(); setMsg(t("saved"));
              } catch (e) { setMsg(t("failed", { detail: e.message }), true); }
            } }, t("saveAsBouquet")),
            xyEl("button", { onclick: () => { st.modal = null; showModal(); } }, t("close"))));
      };
      showModal();
    }

    /** Bündel-Zeile: Ziel-Node + Zuordnung wählen, Vorschau, Schalten. Auswahl je Bouquet bleibt beim Neuaufbau erhalten. */
    const bundleSel = new Map();
    function bundleEntry(b) {
      const d = bundleSel.get(b.id) || { dst: "", mode: b.mode === "tags" ? "tags" : "order" };
      bundleSel.set(b.id, d);
      const kSel = nodeOptions(st.sinks, d.dst);
      kSel.setAttribute("aria-label", t("targetNode"));
      const mSel = xyEl("select", { "aria-label": t("mode") },
        xyEl("option", { value: "order", text: t("modeOrder") }), xyEl("option", { value: "tags", text: t("modeTags") }));
      mSel.value = d.mode;
      kSel.addEventListener("change", () => { d.dst = kSel.value; showModal(); });
      mSel.addEventListener("change", () => { d.mode = mSel.value; showModal(); });
      const plan = d.dst ? L.planBundle(b, st.sources, st.sinks.filter((p) => p.nodeId === d.dst), d.mode) : null;
      const pre = xyEl("div", { class: "pairs" });
      if (!plan) pre.append(xyEl("div", { text: t("pickTarget") }));
      else {
        for (const r of plan.routes) pre.append(xyEl("div", { text: `${pointName(r.from)} → ${L.shortLabel(r.to, nodeName(r.to))}${r.tags.length ? "  (" + t("byTag") + ": " + r.tags.join(", ") + ")" : ""}` }));
        for (const m of plan.missing) pre.append(xyEl("div", { class: "un", text: `${t("notMatched")}: ${m}` }));
        if (!plan.routes.length && !plan.missing.length) pre.append(xyEl("div", { text: t("nothingToRoute") }));
      }
      return xyEl("div", { class: "bq" },
        xyEl("div", { class: "nm" }, b.name, xyEl("small", { text: `${t("kindBundle")} · ${t("bundleN", { n: b.items.length })}: ${b.items.map((i) => t(i.mediaType || "data") + " " + i.label).join(", ")}` })),
        xyEl("button", { onclick: async () => {
          const done = await runRoutes(plan.routes);
          const miss = [...plan.missing, ...done.bad];
          st.modal = null; showModal();
          setMsg(t("ranBouquet", { name: b.name, n: done.ok }) + (miss.length ? " — " + t("missingN", { n: miss.length, list: miss.join(", ") }) : ""), miss.length > 0);
        }, class: "go", disabled: !(plan && plan.routes.length) }, t("run")),
        xyEl("button", { onclick: async () => {
          try { await mutateBouquets((l) => l.filter((x) => x.id !== b.id)); setMsg(t("removed")); showModal(); }
          catch (e) { setMsg(t("failed", { detail: e.message }), true); }
        } }, t("delete")),
        xyEl("div", { class: "row full" }, kSel, mSel),
        xyEl("div", { class: "full" }, pre));
    }

    function openBouquetDialog() {
      st.modal = () => {
        const list = xyEl("div", { class: "pairs" });
        if (!st.bouquets.length) list.append(xyEl("div", { text: t("noBouquets") }));
        for (const b of st.bouquets) {
          if (b.kind === "bundle") { list.append(bundleEntry(b)); continue; }
          const detail = b.kind === "routes" ? `${t("kindRoutes")} · ${t("routesN", { n: (b.routes || []).length })}` : `${t("kindTags")} · ${b.source.nodeLabel} → ${b.sink.nodeLabel}`;
          list.append(xyEl("div", { class: "bq" },
            xyEl("div", { class: "nm" }, b.name, xyEl("small", { text: detail })),
            xyEl("button", { class: "go", onclick: async () => {
              const res = L.resolveBouquet(b, st.sources, st.sinks);
              const done = await runRoutes(res.routes);
              const miss = [...res.missing, ...done.bad];
              st.modal = null; showModal();
              setMsg(t("ranBouquet", { name: b.name, n: done.ok }) + (miss.length ? " — " + t("missingN", { n: miss.length, list: miss.join(", ") }) : ""), miss.length > 0);
            } }, t("run")),
            xyEl("button", { onclick: async () => {
              try { await mutateBouquets((l) => l.filter((x) => x.id !== b.id)); setMsg(t("removed")); showModal(); }
              catch (e) { setMsg(t("failed", { detail: e.message }), true); }
            } }, t("delete"))));
        }
        return xyEl("div", { class: "dlg", role: "dialog", "aria-label": t("bouquets") },
          xyEl("h3", { text: t("bouquets") }), list,
          xyEl("div", { class: "row btn" },
            xyEl("button", { class: "go", onclick: () => { st.bundle = { items: [], name: "", mode: "order" }; st.tab = "src"; st.modal = null; showModal(); render(); } }, t("composeBundle")),
            xyEl("button", { onclick: () => { st.draft = []; st.modal = null; showModal(); render(); } }, t("recordRoutes")),
            xyEl("button", { onclick: () => { st.modal = null; showModal(); } }, t("close"))));
      };
      showModal();
    }

    let modalHost = null;
    function showModal() {
      if (modalHost) { modalHost.remove(); modalHost = null; }
      if (!st.modal) return;
      modalHost = xyEl("div", { class: "modal", onclick: (e) => { if (e.target === modalHost) { st.modal = null; showModal(); } } }, st.modal());
      shadow.append(modalHost);
    }

    function render() {
      const active = shadow.activeElement;
      const keepFocus = active && active.tagName === "INPUT" && active.getAttribute("data-side") ? active.getAttribute("data-side") : null;
      const caret = keepFocus ? active.selectionStart : 0;
      const tabs = xyEl("div", { class: "tabs" },
        xyEl("button", { class: st.tab === "src" ? "on" : "", onclick: () => { st.tab = "src"; render(); } }, `${t("sources")}${st.selSrc ? " ✓" : ""}`),
        xyEl("button", { class: st.tab === "dst" ? "on" : "", onclick: () => { st.tab = "dst"; render(); } }, `${t("sinks")}${st.selDst ? " ✓" : ""}`));
      const auto = xyEl("label", { class: "auto" }, xyEl("input", { type: "checkbox", onchange: (e) => {
        st.auto = e.target.checked; localStorage.setItem("omp-xy-auto", st.auto ? "1" : "0");
      } }), t("autoTake"));
      auto.firstChild.checked = st.auto;
      let grantUi = null;
      if (st.grant && st.grant.can) {
        const cb = xyEl("input", { type: "checkbox", onchange: async (e) => {
          try { await saveGrant(e.target.checked); st.grant.on = e.target.checked; }
          catch (err) { e.target.checked = !e.target.checked; st.msg = t("grantFailed", { detail: String(err.message || err) }); st.msgErr = true; render(); }
        } });
        cb.checked = st.grant.on;
        grantUi = xyEl("label", { class: "auto", title: t("grantHint") }, cb, t("grant"));
      }
      let domainUi = null;
      if (multiDomain()) {
        const sel = xyEl("select", { "aria-label": t("domain"), title: t("domain"), style: "width:auto", onchange: (e) => { st.domain = e.target.value; render(); } },
          xyEl("option", { value: "", text: t("domainAll") }), domains().map((d) => xyEl("option", { value: d, text: "⬡ " + domLabel(d) })));
        sel.value = domainFilter();
        domainUi = sel;
      }
      const matrix = st.view === "matrix" && !st.bundle;
      const router = st.view === "router" && !st.bundle;
      const views = xyEl("div", { class: "views" },
        xyEl("button", { class: matrix || router ? "" : "on", onclick: () => { st.view = "list"; try { localStorage.setItem("omp-xy-view", "list"); } catch {} render(); } }, "☰ " + t("viewList")),
        xyEl("button", { class: matrix ? "on" : "", onclick: () => { st.view = "matrix"; try { localStorage.setItem("omp-xy-view", "matrix"); } catch {} render(); } }, "▦ " + t("viewMatrix")),
        xyEl("button", { class: router ? "on" : "", onclick: () => { st.view = "router"; try { localStorage.setItem("omp-xy-view", "router"); } catch {} render(); } }, "▤ " + t("viewRouter")));
      const top = xyEl("div", { class: "top" },
        views,
        ...(domainUi ? [domainUi] : []),
        xyEl("div", { class: "grp" }, xyEl("button", { onclick: openBouquetDialog }, "▦ " + t("bouquets")), xyEl("button", { onclick: openTagDialog }, "# " + t("tagRouting"))),
        ...(grantUi ? [grantUi] : []), auto,
        xyEl("button", { class: "skin-toggle", type: "button", title: t("skinTip"), onclick: () => {
          const next = host.getAttribute("data-skin") === "c2" ? "classic" : "v2";
          try { localStorage.setItem(XY_SKIN_KEY, next); } catch {}
          applySkin(next); render();
        } }, host.getAttribute("data-skin") === "c2" ? t("skinClassic") : t("skinNew")));
      const msg = xyEl("div", { id: "msg", class: "msg" + (st.msgErr ? " err" : ""), role: "status", "aria-live": "polite", text: st.msg });
      root.replaceChildren(top, ...(router ? [renderRouter()] : matrix ? [renderMatrix()] : [tabs, xyEl("div", { class: "cols" }, renderSide("src"), renderSide("dst"))]), ...(st.draft ? [renderDraft()] : []), ...(st.bundle ? [renderBundle()] : router ? [] : [renderBar()]), msg);
      if (keepFocus) {
        const inp = shadow.querySelector(`input[data-side="${keepFocus}"]`);
        if (inp) { inp.focus(); try { inp.setSelectionRange(caret, caret); } catch { /* egal */ } }
      }
    }

    loadGrant().then((g) => { st.grant = g; render(); }).catch(() => {});
    render();
    this._restart = () => {
      clearInterval(this._poll);
      clearInterval(this._slow);
      clearInterval(this._undoTick);
      this._poll = setInterval(() => refresh(false), 2000);
      this._undoTick = setInterval(() => updateUndo(), 1000);
      this._slow = setInterval(() => refresh(true), 15000);
      refresh(true);
    };
    this._restart();
  }

  disconnectedCallback() {
    clearInterval(this._poll);
    clearInterval(this._slow);
    clearInterval(this._undoTick);
  }
}

if (!customElements.get("omp-xy-panel")) {
  customElements.define("omp-xy-panel", OmpXyPanel);
}
