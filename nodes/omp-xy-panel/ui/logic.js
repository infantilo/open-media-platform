// Reine Logik des X/Y-Panels (Kapitel 38): Navigationsbaum aus Workflows,
// Gruppen und nicht zugewiesenen Nodes, Kompatibilität, tag-basierte Paarung,
// Bouquets. Kein DOM, kein fetch — wird in `uibundle.rs` vor `panel.js` in das
// Bundle gehängt und von `ui/xy-panel_test.ts` per `deno test` geprüft.
(() => {
  const ROOT = "";

  /** Quelle/Senke → einheitlicher Punkt. `kind` unterscheidet die Seite. */
  function normSources(list) {
    return (list || []).map((s) => ({
      kind: "source",
      id: s.senderId,
      label: s.label || s.senderId,
      nodeId: s.nodeId,
      nodeLabel: s.nodeLabel || s.nodeId,
      mediaType: s.mediaType || "",
      tags: (s.tags || []).map((t) => t.tag),
      online: s.online !== false,
      domain: s.domain || "",
    }));
  }
  /**
   * Senken mit dem Tag `group.<name>` (z. B. die Kacheln eines Multiviewers: Bild- und Ton-Receiver) bilden eine
   * eigene Ziel-Einheit "Node · Name", damit eine Quelle mit Bild und Ton in einem Zug darauf geschaltet wird.
   */
  function normSinks(list) {
    return (list || []).map((s) => {
      const tags = (s.tags || []).map((t) => t.tag);
      const group = tags.find((t) => t.startsWith("group."))?.slice("group.".length);
      const nodeLabel = s.nodeLabel || s.nodeId;
      return {
        kind: "sink",
        id: s.receiverId,
        label: s.label || s.receiverId,
        nodeId: group ? `${s.nodeId}#${group}` : s.nodeId,
        nodeLabel: group ? `${nodeLabel} · ${group.replace(/^pip-/, "PiP ")}` : nodeLabel,
        ...(group ? { parentNodeId: s.nodeId } : {}),
        mediaType: s.mediaType || "",
        tags,
        online: s.online !== false,
        domain: s.domain || "",
      };
    });
  }

  /**
   * Der Launcher hängt an Standard-Labels die Instanz-Kurz-ID an ("Source (3f2a1b9c)").
   * Für den Operator nebensächlich → nur in der Anzeige weglassen.
   */
  function stripInstanceId(s) {
    return String(s ?? "").replace(/\s*\([0-9a-f]{8}\)/g, "");
  }

  /** nodeId → Anzeigename; gleichnamige Nodes behalten die Kurz-ID (sonst nicht unterscheidbar). */
  function nodeNames(points) {
    const raw = new Map();
    for (const p of points) raw.set(p.nodeId, p.nodeLabel);
    const count = new Map();
    for (const l of raw.values()) { const k = stripInstanceId(l); count.set(k, (count.get(k) || 0) + 1); }
    const out = new Map();
    for (const [id, l] of raw) out.set(id, count.get(stripInstanceId(l)) > 1 ? l : stripInstanceId(l));
    return out;
  }

  /** Punktname für Buttons: Node-Präfix entfällt, wenn das Label ihn ohnehin enthält. */
  function shortLabel(p, nodeName) {
    const l = stripInstanceId(p.label);
    const n = stripInstanceId(nodeName);
    if (n && l.startsWith(n) && l.length > n.length) return l.slice(n.length).trim() || l;
    return l;
  }

  /** Voller Anzeigename "Node · Punkt" (Meldungen, Zielzeile). */
  function fullName(p, nodeName) {
    const n = nodeName === undefined ? stripInstanceId(p.nodeLabel) : nodeName;
    // Behält der Node-Name seine Kurz-ID (gleichnamige Nodes), muss sie auch im Punktnamen bleiben.
    const l = n && stripInstanceId(n) !== n ? String(p.label ?? "") : stripInstanceId(p.label);
    return n && l.startsWith(n) ? l : n && l.startsWith(stripInstanceId(n)) ? l : `${n} · ${l}`;
  }

  function groupPointsByNode(points) {
    const m = new Map();
    for (const p of points) {
      if (!m.has(p.nodeId)) m.set(p.nodeId, []);
      m.get(p.nodeId).push(p);
    }
    return m;
  }

  /** Alle Node-IDs unterhalb einer Gruppe (rekursiv, zyklensicher). */
  function flattenGroup(groups, groupId, seen = new Set()) {
    const g = groups[groupId];
    if (!g || seen.has(groupId)) return [];
    seen.add(groupId);
    const out = [...(g.nodeIds || [])];
    for (const c of g.groupIds || []) out.push(...flattenGroup(groups, c, seen));
    return out;
  }

  /**
   * Baut den Ordnerbaum. Ordner-IDs: `wf:<id>`, `grp:<id>`, `unassigned`.
   * Ein Workflow, den eine Gruppe per `workflowId` referenziert, übernimmt deren
   * Untergruppen und Nodes (die Gruppe erscheint dann nicht zusätzlich).
   */
  function buildModel({ nodes, groupTree, workflows, virtual, sinks }) {
    const groups = (groupTree && groupTree.groups) || {};
    const known = new Set([...(nodes || []).map((n) => n.id), ...(virtual || []).map((v) => v.id)]);
    const nodeLabel = new Map((nodes || []).map((n) => [n.id, n.label || n.id]));
    // Ziel-Einheiten innerhalb eines Nodes (s. normSinks) liegen im selben Ordner wie ihr Node.
    const parts = new Map();
    for (const p of sinks || []) {
      if (!p.parentNodeId || !known.has(p.parentNodeId)) continue;
      if (!parts.has(p.parentNodeId)) parts.set(p.parentNodeId, new Set());
      parts.get(p.parentNodeId).add(p.nodeId);
      nodeLabel.set(p.nodeId, p.nodeLabel);
    }
    const expand = (ids) => ids.flatMap((id) => [id, ...[...(parts.get(id) || [])].sort((a, b) => a.localeCompare(b, undefined, { numeric: true }))]);
    for (const ids of parts.values()) for (const id of ids) known.add(id);
    const folders = new Map();
    const rootIds = [];
    const assigned = new Set();

    const keep = (ids) => [...new Set(expand(ids))].filter((id) => known.has(id));

    const groupByWf = new Map();
    for (const g of Object.values(groups)) if (g.workflowId) groupByWf.set(g.workflowId, g);
    const hiddenGroups = new Set();

    for (const wf of workflows || []) {
      const label = (wf.definition && wf.definition.title) || wf.name || wf.id;
      const wfNodes = [
        ...(virtual || []).filter((v) => v.workflowId === wf.id).map((v) => v.id),
        ...Object.values(wf.runtime || {}).map((r) => r && r.nodeId).filter(Boolean),
      ];
      const linked = groupByWf.get(wf.id);
      let nodeIds = wfNodes;
      let folderIds = [];
      if (linked) {
        hiddenGroups.add(linked.id);
        nodeIds = [...(linked.nodeIds || []), ...wfNodes];
        folderIds = (linked.groupIds || []).filter((id) => groups[id]).map((id) => "grp:" + id);
      }
      nodeIds = keep(nodeIds);
      nodeIds.forEach((id) => assigned.add(id));
      folders.set("wf:" + wf.id, { id: "wf:" + wf.id, label, kind: "workflow", folderIds, nodeIds });
      rootIds.push("wf:" + wf.id);
    }

    for (const g of Object.values(groups)) {
      folders.set("grp:" + g.id, {
        id: "grp:" + g.id,
        label: g.label || g.id,
        kind: "group",
        folderIds: (g.groupIds || []).filter((id) => groups[id]).map((id) => "grp:" + id),
        nodeIds: keep(g.nodeIds || []),
      });
    }
    for (const g of Object.values(groups)) {
      for (const id of keep(flattenGroup(groups, g.id))) assigned.add(id);
      if (g.parentId === null || g.parentId === undefined) {
        if (!hiddenGroups.has(g.id)) rootIds.push("grp:" + g.id);
      }
    }

    const unassignedIds = [...known].filter((id) => !assigned.has(id));
    folders.set("unassigned", { id: "unassigned", label: "", kind: "unassigned", folderIds: [], nodeIds: unassignedIds });
    rootIds.push("unassigned");
    return { folders, rootIds, nodeLabel };
  }


  /**
   * Workflow-Schnittstellen (Kapitel 88) als zusätzliche Punkte. `resolved` = Antworten von
   * GET /api/v1/workflows/{id}/interface. Jeder Ausgang wird ein virtueller Node (id `ifc-out:<wf>:<name>`) mit
   * Kopien seiner Sender; jeder Eingang ein virtueller Node mit EINER Senke (id `ifc-in:<wf>:<name>`, `ifc` gesetzt),
   * die Quellen beliebiger Medienart annimmt (der Orchestrator verteilt sie nach Format auf die Mitglieder).
   */
  function interfacePoints(resolved, sources, labels) {
    const bySender = new Map((sources || []).map((s) => [s.id, s]));
    const outSources = [];
    const inSinks = [];
    const virtual = [];
    for (const ifc of resolved || []) {
      if (!ifc || !ifc.workflowId) continue;
      for (const o of ifc.outputs || []) {
        const nodeId = `ifc-out:${ifc.workflowId}:${o.name}`;
        const nodeLabel = `${(labels && labels.out) || "Output"}: ${o.label || o.name}`;
        let any = false;
        for (const m of o.members || []) {
          const orig = bySender.get(m.portId);
          if (!orig) continue;
          outSources.push({ ...orig, nodeId, nodeLabel });
          any = true;
        }
        if (any) virtual.push({ id: nodeId, workflowId: ifc.workflowId });
      }
      for (const i of ifc.inputs || []) {
        const nodeId = `ifc-in:${ifc.workflowId}:${i.name}`;
        const nodeLabel = `${(labels && labels.in) || "Input"}: ${i.label || i.name}`;
        inSinks.push({
          kind: "sink", id: nodeId, label: nodeLabel, nodeId, nodeLabel, mediaType: "", tags: [],
          online: i.available !== false, ifc: { workflowId: ifc.workflowId, name: i.name },
          feedSenderIds: i.feedSenderIds || [],
        });
        virtual.push({ id: nodeId, workflowId: ifc.workflowId });
      }
    }
    return { sources: outSources, sinks: inSinks, virtual };
  }

  /** Nodes unterhalb eines Ordners (rekursiv), ohne Doppelte. */
  function folderNodeIds(model, folderId, seen = new Set()) {
    const f = model.folders.get(folderId);
    if (!f || seen.has(folderId)) return [];
    seen.add(folderId);
    const out = [...f.nodeIds];
    for (const c of f.folderIds) out.push(...folderNodeIds(model, c, seen));
    return [...new Set(out)];
  }

  /**
   * Inhalt einer Ebene. `path` = Liste von Ordner-IDs ab Home (leer = Home).
   * Ordner ohne passende Punkte werden ausgeblendet, `count` zählt Punkte
   * rekursiv; Nodes ohne Punkte erscheinen nicht.
   */
  function levelContents(model, path, pointsByNode) {
    const countOf = (fid) => folderNodeIds(model, fid).reduce((n, id) => n + (pointsByNode.get(id) || []).length, 0);
    const folderEntry = (fid) => {
      const f = model.folders.get(fid);
      return { id: fid, label: f.label, kind: f.kind, count: countOf(fid) };
    };
    const crumbs = path.map((fid) => ({ id: fid, label: (model.folders.get(fid) || {}).label || fid, kind: (model.folders.get(fid) || {}).kind }));
    if (path.length === 0) {
      return {
        crumbs,
        folders: model.rootIds.map(folderEntry).filter((f) => f.count > 0),
        nodes: [],
      };
    }
    const f = model.folders.get(path[path.length - 1]);
    if (!f) return { crumbs, folders: [], nodes: [] };
    return {
      crumbs,
      folders: f.folderIds.map(folderEntry).filter((e) => e.count > 0),
      nodes: f.nodeIds
        .filter((id) => (pointsByNode.get(id) || []).length > 0)
        .map((id) => ({ id, label: model.nodeLabel.get(id) || id, points: pointsByNode.get(id) })),
    };
  }

  /** Beschriftung eines Ordners (die Sammelgruppe heißt je Sprache anders). */
  function folderLabel(folder, t) {
    return folder.kind === "unassigned" ? t("unassigned") : folder.label;
  }

  function matchesQuery(p, q) {
    q = (q || "").trim().toLowerCase();
    if (!q) return true;
    return [p.label, p.nodeLabel, ...p.tags].some((s) => String(s).toLowerCase().includes(q));
  }

  function filterPoints(points, { media, query }) {
    return points.filter((p) => (!media || p.mediaType === media) && matchesQuery(p, query));
  }

  /** Format unbekannt (leer) gilt wie im Flow-Editor als kompatibel. */
  /** Verschiedene MXL-Domains lassen sich nicht direkt schalten (Workflow-Eingänge prüft der Orchestrator selbst). */
  function domainConflict(source, sink) {
    if (!source || !sink || sink.ifc) return false;
    return (source.domain || "default") !== (sink.domain || "default");
  }

  function compatible(source, sink) {
    if (!source || !sink || domainConflict(source, sink)) return false;
    if (!source.mediaType || !sink.mediaType) return true;
    return source.mediaType === sink.mediaType;
  }

  /** Receiver-ID → Sender-ID aus den Graph-Kanten. */
  function routeMap(edges) {
    const m = new Map();
    for (const e of edges || []) m.set(e.toReceiver, e.fromSender);
    return m;
  }

  /** Gemeinsame Tags ohne die allgemeinen `media.*`-Tags (die gelten für alles). */
  function sharedTags(a, b) {
    const set = new Set(b.tags);
    return a.tags.filter((t) => !t.startsWith("media.") && set.has(t));
  }

  /**
   * Tag-basierte Paarung: je Senke die Quelle gleichen Medientyps mit den
   * meisten gemeinsamen Tags (mindestens 1). Mit `fallbackOrder` werden
   * unpaarige Senken der Reihe nach mit noch unbenutzten Quellen gleichen
   * Medientyps verbunden. Mit `byTags: false` wird nur nach Reihenfolge
   * gepaart (1:1). Offline-Quellen werden nie gewählt.
   */
  function planTagRoutes(sources, sinks, { fallbackOrder = false, byTags = true } = {}) {
    const routes = [];
    const unmatched = [];
    const used = new Set();
    const live = sources.filter((s) => s.online);
    for (const sink of sinks) {
      let best = null;
      let bestScore = 0;
      for (const s of byTags ? live : []) {
        if (!s.mediaType || s.mediaType !== sink.mediaType || domainConflict(s, sink)) continue;
        const n = sharedTags(s, sink).length;
        if (n === 0) continue;
        if (!best || n > bestScore || (n === bestScore && used.has(best.id) && !used.has(s.id))) {
          best = s;
          bestScore = n;
        }
      }
      if (best && bestScore > 0) {
        used.add(best.id);
        routes.push({ from: best, to: sink, reason: "tag", tags: sharedTags(best, sink) });
      } else {
        unmatched.push(sink);
      }
    }
    if (!fallbackOrder && byTags) return { routes, unmatched };
    const stillUnmatched = [];
    for (const sink of unmatched) {
      const cand = live.find((s) => !used.has(s.id) && s.mediaType && s.mediaType === sink.mediaType && !domainConflict(s, sink));
      if (cand) {
        used.add(cand.id);
        routes.push({ from: cand, to: sink, reason: "order", tags: [] });
      } else stillUnmatched.push(sink);
    }
    return { routes, unmatched: stillUnmatched };
  }

  // ---- Ebenen (Router-Ansicht) ------------------------------------------------

  /**
   * Ebenen zwischen Quell- und Ziel-Node. Mit Zielen: eine Ebene je Senke (`from` = geplante Quelle), sonst eine je Sender.
   * `off` (Port-IDs) nimmt Ebenen aus der Schaltung; die Paarung selbst bleibt dabei unverändert (Audio 2 rutscht nicht auf
   * Audio 1). `mode`: "tags" (sonst 1:1) | "tagsOnly" | "order".
   */
  function levelPlan(sources, sinks, { mode = "tags", off = new Set() } = {}) {
    const plan = sources.length && sinks.length
      ? planTagRoutes(sources, sinks, { fallbackOrder: mode === "tags", byTags: mode !== "order" }).routes
      : [];
    const bySink = new Map(plan.map((r) => [r.to.id, r.from]));
    const rows = (sinks.length ? sinks : sources).map((port) => ({
      port,
      media: port.mediaType || "data",
      from: sinks.length ? bySink.get(port.id) || null : null,
      off: off.has(port.id),
    }));
    return { rows, routes: plan.filter((r) => !off.has(r.to.id) && !off.has(r.from.id)) };
  }

  // ---- Bouquets --------------------------------------------------------------

  const BOUQUET_LAYOUT = "xy-bouquets";

  function refFor(p) {
    return { nodeId: p.nodeId, nodeLabel: p.nodeLabel, label: p.label };
  }

  /** IDs wechseln bei jedem Node-Neustart; stabil sind Node-ID/-Label + Portname. */
  function resolveRef(ref, points) {
    if (!ref) return null;
    return (
      points.find((p) => p.nodeId === ref.nodeId && p.label === ref.label) ||
      points.find((p) => p.nodeLabel === ref.nodeLabel && p.label === ref.label) ||
      null
    );
  }

  function describeRef(ref) {
    const l = String(ref.label ?? "");
    return l.startsWith(ref.nodeLabel) ? l : `${ref.nodeLabel} · ${l}`;
  }

  function parseBouquets(blob) {
    const list = blob && Array.isArray(blob.bouquets) ? blob.bouquets : [];
    return list.filter((b) => b && typeof b.id === "string" && typeof b.name === "string" && (b.kind === "routes" || b.kind === "tags" || (b.kind === "bundle" && Array.isArray(b.items))));
  }

  function newId() {
    return "b" + Date.now().toString(36) + Math.random().toString(36).slice(2, 6);
  }

  function routesBouquet(name, pairs) {
    return { id: newId(), name, kind: "routes", routes: pairs.map(({ from, to }) => ({ from: refFor(from), to: refFor(to) })) };
  }

  function tagsBouquet(name, sourceNode, sinkNode, fallbackOrder) {
    return { id: newId(), name, kind: "tags", source: { nodeId: sourceNode.id, nodeLabel: sourceNode.label }, sink: { nodeId: sinkNode.id, nodeLabel: sinkNode.label }, fallbackOrder: !!fallbackOrder };
  }

  /** Bouquet → konkrete Schaltliste gegen den aktuellen Katalog; nicht auffindbare Teile in `missing`. */
  function resolveBouquet(b, sources, sinks) {
    const routes = [];
    const missing = [];
    if (b.kind === "routes") {
      for (const r of b.routes || []) {
        const from = resolveRef(r.from, sources);
        const to = resolveRef(r.to, sinks);
        if (!from) missing.push(describeRef(r.from));
        else if (!to) missing.push(describeRef(r.to));
        else if (!compatible(from, to)) missing.push(describeRef(r.to));
        else routes.push({ from, to, reason: "bouquet", tags: [] });
      }
    } else {
      const src = sources.filter((s) => s.nodeId === b.source.nodeId || s.nodeLabel === b.source.nodeLabel);
      const snk = sinks.filter((s) => s.nodeId === b.sink.nodeId || s.nodeLabel === b.sink.nodeLabel);
      if (!src.length) missing.push(b.source.nodeLabel);
      if (!snk.length) missing.push(b.sink.nodeLabel);
      if (src.length && snk.length) {
        const plan = planTagRoutes(src, snk, { fallbackOrder: b.fallbackOrder });
        routes.push(...plan.routes);
        for (const u of plan.unmatched) missing.push(fullName(u));
      }
    }
    return { routes, missing };
  }

  /**
   * Bündel: Quellen nach Medientyp (Video von X, Audio von Y, Daten von Z), die
   * erst beim Schalten auf einen Ziel-Node verteilt werden. `mode` ist die
   * Vorgabe ("order" = 1:1, "tags" = per Tag), beim Schalten überschreibbar.
   */
  function bundleBouquet(name, points, mode) {
    return {
      id: newId(), name, kind: "bundle", mode: mode === "tags" ? "tags" : "order",
      items: points.map((p) => ({ ...refFor(p), mediaType: p.mediaType })),
    };
  }

  /**
   * Bündel → Schaltliste für die Senken EINES Ziel-Nodes (`sinks` schon gefiltert).
   * "order": n-tes Element eines Medientyps → n-te Senke dieses Typs (Video→Video,
   * erstes Audio→erstes Audio …). Der Platz zählt auch für nicht auffindbare Quellen,
   * damit Audio 2 nicht auf Audio 1 rutscht. "tags": Senke gleichen Medientyps mit den
   * meisten gemeinsamen Tags (ohne `media.*`), jede Senke höchstens einmal.
   */
  function planBundle(b, sources, sinks, mode) {
    const how = (mode || b.mode) === "tags" ? "tags" : "order";
    const routes = [];
    const missing = [];
    const slot = new Map();
    const used = new Set();
    for (const item of b.items || []) {
      const from = resolveRef(item, sources);
      const media = item.mediaType || (from && from.mediaType) || "";
      const n = slot.get(media) || 0;
      slot.set(media, n + 1);
      if (!from) { missing.push(describeRef(item)); continue; }
      if (!from.online) { missing.push(describeRef(item) + " (offline)"); continue; }
      const cands = sinks.filter((s) => s.mediaType === media && !domainConflict(from, s));
      let to = null;
      let tags = [];
      if (how === "order") {
        to = cands[n] || null;
      } else {
        let score = 0;
        for (const s of cands) {
          if (used.has(s.id)) continue;
          const sh = sharedTags(from, s);
          if (sh.length > score) { to = s; score = sh.length; tags = sh; }
        }
      }
      if (!to || used.has(to.id)) { missing.push(describeRef(item)); continue; }
      used.add(to.id);
      routes.push({ from, to, reason: how === "tags" ? "tag" : "order", tags });
    }
    return { routes, missing };
  }

  globalThis.OmpXyLogic = {
    ROOT,
    BOUQUET_LAYOUT,
    normSources,
    normSinks,
    stripInstanceId,
    nodeNames,
    shortLabel,
    fullName,
    groupPointsByNode,
    flattenGroup,
    buildModel,
    interfacePoints,
    folderNodeIds,
    levelContents,
    folderLabel,
    matchesQuery,
    filterPoints,
    compatible,
    domainConflict,
    levelPlan,
    routeMap,
    sharedTags,
    planTagRoutes,
    refFor,
    resolveRef,
    parseBouquets,
    routesBouquet,
    tagsBouquet,
    bundleBouquet,
    planBundle,
    resolveBouquet,
  };
})();
