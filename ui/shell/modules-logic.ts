// Reine Logik für Modul-Tabs (UMSETZUNG.md Kapitel 36.3): Manifest von GET /api/v1/modules → Tabs der Hauptleiste.

export interface ModuleUITab {
  id: string;
  placement: string;
  after?: string;
  label: Record<string, string>;
  /** Beschriftung der Admin-Gruppe (nur bei Placement "admin:<gruppe>"). */
  group?: Record<string, string>;
  /** Untergruppe in der Admin-Gruppe „platform“: access | operations | maintenance. */
  cluster?: string;
  element: string;
  bundle: string;
}

/** Kachel des Arbeitsplatzes (Kapitel 44): erscheint, wenn die Person mindestens eines der Rechte in `needs` hat. */
export interface ModuleUITile {
  id: string;
  label: Record<string, string>;
  needs: string[];
  element: string;
  bundle: string;
  /** Platz, den ein Fachdienst mit dieser Kachel bedient (Manifest `kind`). */
  kind?: string;
}

export interface ModuleInfo {
  name: string;
  state: "registered" | "mounted" | "disabled" | "failed";
  error?: string;
  ui?: ModuleUITab[];
  tiles?: ModuleUITile[];
}

/** Eine Kachel des Arbeitsplatzes, die einem Modul gehört. */
export interface WorkTile {
  /** `<modul>:<kachel>` — steht in der Adresse (`/?tile=…`). */
  id: string;
  module: string;
  label: string;
  element: string;
  bundle: string;
  /** Platz laut Dienst-Manifest, auch wenn der Dienst gerade nicht läuft. */
  kind?: string;
  /** Platz (Typ), den die Kachel bedient, z. B. `intercom`; nur wenn der Platz bekannt und der Anbieter der wirksame ist. */
  slot?: string;
  /** Symbolname des Platzes (die Shell ordnet ihm ein Zeichen zu). */
  icon?: string;
  /** Platzhalter: der Platz hat (gerade) keinen erreichbaren Anbieter; die Kachel ist nicht bedienbar. */
  unavailable?: boolean;
}

/** Anbieter eines Platzes (GET /api/v1/slots). */
export interface SlotProviderInfo {
  kind: string;
  name: string;
  running: boolean;
}

/** Ein Platz austauschbarer Fachfunktionen (GET /api/v1/slots). */
export interface SlotInfo {
  type: string;
  kind: string;
  label?: Record<string, string>;
  icon?: string;
  home?: { section: string; order: number };
  tileNeeds?: string[];
  providers?: SlotProviderInfo[];
  binding?: { provider: string; source: string };
}

/**
 * Ordnet Kacheln ihren Plätzen zu: Beschriftung und Symbol kommen vom Platz, nicht vom Anbieter. Eine Kachel gehört zu einem Platz,
 * wenn ihr Anbieter ein Modul gleichen Namens (`tile.module`) oder ein Dienst ist (Kachel-ID `extsvc:<Dienst>`) **und** dieser Anbieter der
 * wirksame ist. Die Dienst-Kacheln werden untereinander nach `home.order` geordnet; alle anderen Kacheln behalten ihre Stelle.
 */
export function applySlots(tiles: WorkTile[], slots: SlotInfo[], lang: string): WorkTile[] {
  const out = tiles.map((tl) => {
    for (const s of slots) {
      if (s.kind !== "service" || !s.binding?.provider) continue;
      const hit = (s.providers ?? []).some((p) => p.name === s.binding!.provider && ((p.kind === "module" && p.name === tl.module) || (p.kind === "service" && tl.module === "extsvc" && (serviceOfBundle(tl.bundle) === p.name || tl.id === `extsvc:${p.name}`))));
      if (hit) return { ...tl, slot: s.type, icon: s.icon, label: pickLabel(s.label, lang, tl.label) };
    }
    return tl;
  });
  const idx = out.map((tl, i) => (tl.slot ? i : -1)).filter((i) => i >= 0);
  const order = (tl: WorkTile) => slots.find((s) => s.type === tl.slot)?.home?.order ?? 0;
  const sorted = idx.map((i) => out[i]!).sort((a, b) => order(a) - order(b));
  idx.forEach((i, k) => (out[i] = sorted[k]!));
  return out;
}

/**
 * Entfernt Kacheln nicht laufender Fachdienste: der Orchestrator kennt ihr Manifest weiter, ihr Platz bekommt aber schon den Platzhalter
 * aus `missingSlotTiles` — sonst stünde die Funktion doppelt da. Ohne Platzhalter (kein `home`, kein Recht) bleibt die Kachel.
 */
export function dropStoppedServiceTiles(tiles: WorkTile[], slots: SlotInfo[], has: (needs: string[]) => boolean): WorkTile[] {
  return tiles.filter((tl) => {
    const s = slots.find((x) => x.kind === "service" && x.type === tl.kind);
    if (!s || !s.home || !has(s.tileNeeds ?? [])) return true;
    const service = serviceOfBundle(tl.bundle) ?? tl.id.slice(tl.id.indexOf(":") + 1);
    return (s.providers ?? []).some((p) => p.kind === "service" && p.name === service && p.running);
  });
}

/**
 * Platzhalter für Dienst-Plätze, deren Kachel fehlt (kein Anbieter gewählt, Modul/Dienst nicht erreichbar), wenn die Person das Recht dazu hat:
 * so bleibt sichtbar, dass die Funktion existiert, statt dass die Kachel verschwindet. Nicht bedienbar (`unavailable`).
 */
export function missingSlotTiles(tiles: WorkTile[], slots: SlotInfo[], lang: string, has: (needs: string[]) => boolean): WorkTile[] {
  const out: WorkTile[] = [];
  for (const s of slots) {
    if (s.kind !== "service" || !s.home || !(s.tileNeeds ?? []).length || tiles.some((x) => x.slot === s.type) || !has(s.tileNeeds!)) continue;
    out.push({ id: `slot:${s.type}`, module: s.type, label: pickLabel(s.label, lang, s.type), element: "", bundle: "", slot: s.type, icon: s.icon, unavailable: true });
  }
  return out.sort((a, b) => (slots.find((s) => s.type === a.slot)?.home?.order ?? 0) - (slots.find((s) => s.type === b.slot)?.home?.order ?? 0));
}

/** Findet die Kachel zur Adresse: `slot:<typ>` bedeutet die Kachel des Platzes, sonst die Kachel-ID (alte Adressen gelten weiter). */
export function resolveTile(tiles: WorkTile[], id: string): WorkTile | undefined {
  if (id.startsWith("slot:")) return tiles.find((x) => x.slot === id.slice(5));
  return tiles.find((x) => x.id === id);
}

/**
 * Kacheln des Arbeitsplatzes aus dem Manifest: nur gemountete Module, nur Kacheln, für die die Person ein Recht hat
 * (`has` entscheidet über die Muster in `needs`). Ungültige Einträge werden übersprungen.
 */
export function workTiles(modules: ModuleInfo[], lang: string, has: (needs: string[]) => boolean): WorkTile[] {
  const out: WorkTile[] = [];
  for (const m of modules) {
    if (m.state !== "mounted") continue;
    for (const x of m.tiles ?? []) {
      if (!x.element || !x.bundle || !has(x.needs ?? [])) continue;
      out.push({ id: `${m.name}:${x.id}`, module: m.name, label: pickLabel(x.label, lang, x.id), element: x.element, bundle: x.bundle, ...(x.kind ? { kind: x.kind } : {}) });
    }
  }
  return out;
}

/** Ein Tab der Hauptleiste, der aus einem Modul stammt. */
export interface ModuleTab {
  /** Eindeutige Tab-ID: `mod:<modul>:<tab>` (kollidiert nie mit Kern-Tabs). */
  id: string;
  module: string;
  label: string;
  element: string;
  bundle: string;
  after?: string;
}

/** Beschriftung in der Sprache; fehlt sie: Deutsch, dann die Tab-ID. */
export function pickLabel(label: Record<string, string> | undefined, lang: string, fallback: string): string {
  return label?.[lang] || label?.de || fallback;
}

/**
 * Tabs der Hauptleiste aus dem Manifest. Nur gemountete Module zählen (deaktivierte/fehlgeschlagene tragen keine
 * Oberfläche bei); Placements außer "main" werden ignoriert (Admin-Untertabs kommen mit 36.7). Ungültige Einträge
 * (ohne Element oder Bundle) werden übersprungen statt die Leiste zu stören.
 */
export function mainTabs(modules: ModuleInfo[], lang: string): ModuleTab[] {
  const out: ModuleTab[] = [];
  for (const m of modules) {
    if (m.state !== "mounted") continue;
    for (const u of m.ui ?? []) {
      if (u.placement !== "main" || !u.element || !u.bundle) continue;
      out.push({ id: `mod:${m.name}:${u.id}`, module: m.name, label: pickLabel(u.label, lang, u.id), element: u.element, bundle: u.bundle, after: u.after });
    }
  }
  return out;
}

/**
 * Einfügeposition in die vorhandene Tab-Reihenfolge: hinter `after`, sonst ans Ende — aber **vor** dem Administration-Tab.
 * Gibt den Index zurück, vor dem eingefügt wird.
 */
export function insertIndex(existingIds: string[], after: string | undefined): number {
  if (after) {
    const i = existingIds.indexOf(after);
    if (i >= 0) return i + 1;
  }
  const admin = existingIds.indexOf("admin");
  return admin >= 0 ? admin : existingIds.length;
}

/** Ein Untertab der Administration, der aus einem Modul stammt. */
export interface AdminModuleTab {
  id: string;
  module: string;
  label: string;
  element: string;
  bundle: string;
  cluster?: string;
}

export interface AdminModuleGroup {
  id: string;
  label: string;
  tabs: AdminModuleTab[];
}

/**
 * Admin-Untertabs aus dem Manifest, nach Gruppe zusammengefasst (Placement `admin:<gruppe>`). Nur gemountete Module zählen; die
 * Gruppenbeschriftung stammt vom ersten Tab, der eine liefert (sonst die Gruppen-ID). Reihenfolge = Reihenfolge im Manifest.
 */
export function adminGroups(modules: ModuleInfo[], lang: string): AdminModuleGroup[] {
  const groups = new Map<string, AdminModuleGroup>();
  for (const m of modules) {
    if (m.state !== "mounted") continue;
    for (const u of m.ui ?? []) {
      if (!u.placement.startsWith("admin:") || !u.element || !u.bundle) continue;
      const gid = u.placement.slice("admin:".length);
      if (!gid) continue;
      let g = groups.get(gid);
      if (!g) {
        g = { id: gid, label: gid, tabs: [] };
        groups.set(gid, g);
      }
      if (u.group && g.label === gid) g.label = pickLabel(u.group, lang, gid);
      g.tabs.push({ id: `mod:${m.name}:${u.id}`, module: m.name, label: pickLabel(u.label, lang, u.id), element: u.element, bundle: u.bundle, cluster: u.cluster });
    }
  }
  return [...groups.values()];
}

/** Bundle eines Fachdienstes: es wird vom laufenden Node geliefert und fehlt, solange keine Instanz läuft. */
export function isServiceBundle(url: string): boolean {
  return url.startsWith("/api/v1/ext/");
}

/** Adresse für den n-ten erneuten Ladeversuch: der Browser merkt sich einen gescheiterten `import()` je Adresse. */
export function retryUrl(url: string, attempt: number): string {
  return attempt > 0 ? `${url}${url.includes("?") ? "&" : "?"}r=${attempt}` : url;
}

/** Name des Dienst-Nodes, aus dessen Oberfläche ein Bundle stammt (`/api/v1/ext/<dienst>/_ui/…`), sonst null. */
export function serviceOfBundle(url: string | undefined): string | null {
  return /\/api\/v1\/ext\/([^/]+)\/_ui\//.exec(url ?? "")?.[1] ?? null;
}
