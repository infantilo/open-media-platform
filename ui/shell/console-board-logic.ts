// Reine Logik für <omp-console-board> (console-board.ts) — gleiches
// Trennungsprinzip wie console-logic.ts/ui/graph/groups.ts: DOM-freier Teil
// separat testbar, das Custom Element fasst nur noch DOM/Pointer-Events/
// localStorage an.
//
// Kachel-Board (Kapitel 12 Teil 5 Ergänzung, 2026-07-22, Nutzerwunsch):
// zeigt — anders als die Tab-Leiste in console-view.ts — ALLE einem
// Operator in einem Workflow zugewiesenen Node-UIs gleichzeitig als frei
// verschieb-/skalierbare Kacheln (z. B. Bildmischer + OGraf + Viewer
// nebeneinander, statt zwischen ihnen wegzutabben).
export interface ConsoleEntryLike {
  nodeRoleId: string;
  uiBundleUrl: string;
}

export interface TileLayout {
  x: number;
  y: number;
  width: number;
  height: number;
  // Optional, rückwärtskompatibel zu bereits gespeicherten Layouts ohne
  // diese Felder (Kapitel 24, 2026-09-28: echte Fenster-Semantik —
  // Minimieren/Vor-Reihenfolge). `minimized` bleibt über Sitzungen hinweg
  // erhalten (ein bewusst weggeklapptes Panel soll es nach Reload bleiben),
  // `zIndex` ebenso (zuletzt fokussierte Kachel bleibt vorne).
  minimized?: boolean;
  zIndex?: number;
  // Live-Vorschau in der Kachel: nur auf Wunsch (Standard aus, Nutzerwunsch 2026-10-15).
  preview?: boolean;
  // Kachel ist maximiert (wird mit dem Layout gespeichert und beim Aufruf wiederhergestellt; höchstens eine je Board).
  maximized?: boolean;
}

// Benannte Layouts (Nutzerwunsch 2026-10-15): Momentaufnahme der Kachel-Zustände
// (offen/minimiert, Position, Größe, Vorschau) je Rolle.
export type LayoutPreset = Record<string, TileLayout>;

// Überträgt ein gespeichertes Layout auf die aktuell vorhandenen Rollen;
// Rollen ohne Eintrag im Preset behalten ihren Zustand, fremde Rollen im
// Preset werden verworfen. zIndex bleibt der aktuelle (keine Vor-Reihenfolge-Sprünge).
export function applyPreset(current: Record<string, TileLayout>, preset: LayoutPreset): Record<string, TileLayout> {
  const result: Record<string, TileLayout> = {};
  for (const [roleId, cur] of Object.entries(current)) {
    const p = preset[roleId];
    result[roleId] = p ? { ...p, zIndex: cur.zIndex } : cur;
  }
  return result;
}

// Referenzgröße angelehnt an das bestehende ~280px-Parameter-Panel
// (flow-canvas.ts) — genug Platz für die meisten Node-UI-Bundles (Crosspoint-
// Buttons, kleine Formulare), ohne bei drei Kacheln nebeneinander sofort den
// sichtbaren Bereich zu sprengen.
export const DEFAULT_TILE_WIDTH = 340;
export const DEFAULT_TILE_HEIGHT = 320;
export const TILE_GAP = 12;
export const MIN_TILE_WIDTH = 260;
export const MIN_TILE_HEIGHT = 180;

// Einfaches Auto-Flow-Raster für eine Kachel ohne gespeicherte Position —
// Spaltenzahl aus der verfügbaren Container-Breite, mindestens eine Spalte
// (auch bei einem sehr schmalen/mobilen Viewport bleibt das Layout gültig).
export function computeDefaultLayout(index: number, containerWidth: number): TileLayout {
  const columns = Math.max(1, Math.floor((containerWidth + TILE_GAP) / (DEFAULT_TILE_WIDTH + TILE_GAP)));
  const col = index % columns;
  const row = Math.floor(index / columns);
  return {
    x: col * (DEFAULT_TILE_WIDTH + TILE_GAP),
    y: row * (DEFAULT_TILE_HEIGHT + TILE_GAP),
    width: DEFAULT_TILE_WIDTH,
    height: DEFAULT_TILE_HEIGHT,
  };
}

// "Alle anordnen" (Kapitel 24, 2026-09-28, Nutzerwunsch "auto-arrange/
// tile"): anders als computeDefaultLayout (feste Komfort-Größe, nur für
// neu erscheinende Einzelkacheln) packt diese Funktion ALLE Kacheln in
// ein möglichst quadratisches Raster, das den sichtbaren Board-Bereich
// ausfüllt — klassisches Tiling-WM-Verhalten statt einer Spalte fester
// Breite. Wird nur bei explizitem Klick auf "Alle anordnen" aufgerufen,
// überschreibt bestehende Positionen bewusst.
export function computeTileGridLayout(count: number, containerWidth: number, containerHeight: number): TileLayout[] {
  if (count === 0) return [];
  const columns = Math.max(1, Math.ceil(Math.sqrt(count)));
  const rows = Math.ceil(count / columns);
  const width = Math.max(MIN_TILE_WIDTH, Math.floor((containerWidth - TILE_GAP * (columns + 1)) / columns));
  const height = Math.max(MIN_TILE_HEIGHT, Math.floor((containerHeight - TILE_GAP * (rows + 1)) / rows));
  const layouts: TileLayout[] = [];
  for (let i = 0; i < count; i++) {
    const col = i % columns;
    const row = Math.floor(i / columns);
    layouts.push({
      x: TILE_GAP + col * (width + TILE_GAP),
      y: TILE_GAP + row * (height + TILE_GAP),
      width,
      height,
    });
  }
  return layouts;
}

// Baut die Layout-Map für den aktuellen Eintrags-Satz: gespeicherte
// Positionen bleiben für weiterhin vorhandene Rollen erhalten, neue Rollen
// bekommen eine Default-Position (fortlaufender Index NACH den bereits
// platzierten, gleicher Grund wie flow-canvas.ts#assignMissingPositions:
// sonst würden mehrere gleichzeitig neu erscheinende Kacheln sich alle auf
// denselben Default-Platz stapeln). Verwaiste Einträge (Rolle nicht mehr in
// `entries`) fehlen im Ergebnis — kein unbegrenztes Wachstum über viele
// Sitzungen hinweg (gleiches Prinzip wie
// flow-canvas.ts#pruneStalePositions).
export function reconcileLayouts<T extends ConsoleEntryLike>(
  entries: T[],
  stored: Record<string, TileLayout>,
  containerWidth: number,
): Record<string, TileLayout> {
  const result: Record<string, TileLayout> = {};
  let nextDefaultIndex = entries.filter((e) => stored[e.nodeRoleId]).length;
  for (const entry of entries) {
    const existing = stored[entry.nodeRoleId];
    result[entry.nodeRoleId] = existing ?? computeDefaultLayout(nextDefaultIndex++, containerWidth);
  }
  return result;
}

export interface EntriesDiff<T> {
  toMount: T[];
  toRemount: T[];
  toUnmount: string[];
}

// Ersetzt console-logic.ts#pickActiveEntry's Ein-Auswahl-Prinzip durch eine
// Mehrfach-Diff: alle gleichzeitig sichtbaren Kacheln müssen einzeln
// verglichen werden, nicht nur "welche EINE Rolle ist jetzt aktiv". Gleicher
// Neustart/Failover-Grund wie dort (s. pickActiveEntry-Doku): eine Rolle
// bleibt über einen Prozess-Neustart hinweg stabil (nodeRoleId), aber die
// dahinterliegende NMOS-Node-ID (Teil der uiBundleUrl) nicht — das muss als
// Remount erkannt werden, nicht als "unverändert".
export function diffEntries<T extends ConsoleEntryLike>(previous: T[], next: T[]): EntriesDiff<T> {
  const previousById = new Map(previous.map((e) => [e.nodeRoleId, e]));
  const nextIds = new Set(next.map((e) => e.nodeRoleId));

  const toMount: T[] = [];
  const toRemount: T[] = [];
  for (const entry of next) {
    const prior = previousById.get(entry.nodeRoleId);
    if (!prior) {
      toMount.push(entry);
    } else if (prior.uiBundleUrl !== entry.uiBundleUrl) {
      toRemount.push(entry);
    }
  }

  const toUnmount = previous.filter((e) => !nextIds.has(e.nodeRoleId)).map((e) => e.nodeRoleId);

  return { toMount, toRemount, toUnmount };
}

// ---- Regieplatz-Anordnung und Einrasten ----

/** Funktion eines Fensters für die Anordnung: Bild oben, Bedienpulte unten, Werkzeuge in der Seitenspalte. */
export type TileKind = "rundown" | "picture" | "switcher" | "audio" | "tool" | "none";

export interface Rect {
  x: number;
  y: number;
  width: number;
  height: number;
}

export function tileKind(tag: string | undefined): TileKind {
  if (!tag) return "none";
  // Sendeablauf (Radio-Automation): das Hauptwerkzeug des Platzes, gehört groß nach oben.
  if (tag.includes("radio-automation") || tag.includes("channel-desk")) return "rundown";
  if (tag.includes("audio-mixer") || tag.includes("lowlat-mixer")) return "audio";
  if (tag.includes("video-mixer") || tag.includes("switcher")) return "switcher";
  if (tag.includes("multiviewer") || tag.includes("viewer") || tag.includes("scope")) return "picture";
  return "tool";
}

/**
 * Füllt die Fläche lückenlos: oben die Bilder, unten Bild- und Tonmischer, Werkzeuge rechts in einer schmalen Spalte.
 * Fehlt eine Gruppe, bekommen die übrigen ihren Platz. Ergebnis in der Reihenfolge von `kinds`; "none" bleibt null.
 */
export function computeStudioLayout(kinds: TileKind[], width: number, height: number, gap = 2): (Rect | null)[] {
  const result: (Rect | null)[] = kinds.map(() => null);
  const of = (k: TileKind) => kinds.flatMap((v, i) => (v === k ? [i] : []));
  const rundown = of("rundown");
  const pictures = [...rundown, ...of("picture")];
  const desks = [...of("switcher"), ...of("audio")];
  const tools = of("tool");

  const row = (ids: number[], x: number, y: number, w: number, h: number, weights: number[]) => {
    const total = weights.reduce((a, b) => a + b, 0);
    let left = x;
    ids.forEach((id, n) => {
      const last = n === ids.length - 1;
      const cell = last ? x + w - left : Math.floor(((w - gap * (ids.length - 1)) * weights[n]) / total);
      result[id] = { x: left, y, width: cell, height: h };
      left += cell + gap;
    });
  };

  const main = pictures.length + desks.length > 0;
  const side = !main ? 0 : tools.length > 0 ? Math.min(360, Math.max(MIN_TILE_WIDTH, Math.floor(width * 0.2))) : 0;
  const mainWidth = width - (side ? side + gap : 0);
  if (rundown.length > 0 && pictures.length === rundown.length && desks.length === 1) {
    // Radio-Platz: Sendeablauf links, Tonpult rechts, beide über die volle Höhe (sonst sind die Fader abgeschnitten).
    row([...rundown, ...desks], 0, 0, mainWidth, height, [...rundown.map(() => 3), ...desks.map(() => 2)]);
  } else if (pictures.length > 0 && desks.length > 0) {
    const top = Math.floor(height * (rundown.length > 0 ? 0.56 : 0.44));
    row(pictures, 0, 0, mainWidth, top, pictures.map(() => 1));
    row(desks, 0, top + gap, mainWidth, height - top - gap, desks.map(() => 1));
  } else {
    const only = pictures.length > 0 ? pictures : desks;
    if (only.length > 0) row(only, 0, 0, mainWidth, height, only.map(() => 1));
  }
  if (tools.length > 0) {
    if (side) {
      const cell = Math.floor((height - gap * (tools.length - 1)) / tools.length);
      tools.forEach((id, n) => {
        const y = n * (cell + gap);
        result[id] = { x: width - side, y, width: side, height: n === tools.length - 1 ? height - y : cell };
      });
    } else {
      computeTileGridLayout(tools.length, width, height).forEach((r, n) => (result[tools[n]] = r));
    }
  }
  return result;
}

/** Nächste Kante innerhalb der Toleranz, sonst der Wert selbst. */
function snapValue(value: number, edges: number[], tolerance: number): number {
  let best = value;
  let dist = tolerance + 1;
  for (const e of edges) {
    const d = Math.abs(e - value);
    if (d < dist) [best, dist] = [e, d];
  }
  return best;
}

/** Verschieben: linke/rechte und obere/untere Kante rasten an Nachbarfenstern und am Rand ein. */
export function snapMove(rect: Rect, others: Rect[], width: number, height: number, tolerance = 12, gap = 2): Rect {
  const xs = [0, width - rect.width, ...others.flatMap((o) => [o.x, o.x + o.width + gap, o.x - rect.width - gap, o.x + o.width - rect.width])];
  const ys = [0, height - rect.height, ...others.flatMap((o) => [o.y, o.y + o.height + gap, o.y - rect.height - gap, o.y + o.height - rect.height])];
  return { ...rect, x: Math.max(0, snapValue(rect.x, xs, tolerance)), y: Math.max(0, snapValue(rect.y, ys, tolerance)) };
}

/** Größe ändern: rechte und untere Kante rasten ein. */
export function snapResize(rect: Rect, others: Rect[], width: number, height: number, tolerance = 12, gap = 2): Rect {
  const rights = [width, ...others.flatMap((o) => [o.x - gap, o.x + o.width])];
  const bottoms = [height, ...others.flatMap((o) => [o.y - gap, o.y + o.height])];
  return {
    ...rect,
    width: snapValue(rect.x + rect.width, rights, tolerance) - rect.x,
    height: snapValue(rect.y + rect.height, bottoms, tolerance) - rect.y,
  };
}
