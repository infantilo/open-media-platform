// Gemeinsamer Zugriff der Shell auf das Modul-Manifest und die Modul-Bundles (UMSETZUNG.md Kapitel 36.3/36.7): das Manifest wird
// einmal geladen, jedes Bundle höchstens einmal importiert (Hauptleiste und Administration teilen sich beides).
import { apiFetch } from "./connection.ts";
import { exposeHostApi } from "./host-api.ts";
import { type ModuleInfo, retryUrl, type SlotInfo } from "./modules-logic.ts";

let manifest: Promise<ModuleInfo[]> | null = null;
const bundles = new Map<string, Promise<string | null>>();

/** Manifest von GET /api/v1/modules (leer, wenn nicht erreichbar). `force` lädt neu. */
export function getModules(force = false): Promise<ModuleInfo[]> {
  if (!manifest || force) {
    exposeHostApi();
    manifest = (async () => {
      try {
        const res = await apiFetch("/api/v1/modules");
        return res.ok ? ((await res.json()) as ModuleInfo[]) : [];
      } catch {
        return [];
      }
    })();
  }
  return manifest;
}

let slotsCache: Promise<SlotInfo[]> | null = null;

/** Plätze von GET /api/v1/slots (leer, wenn nicht erreichbar). `force` lädt neu. */
export function getSlots(force = false): Promise<SlotInfo[]> {
  if (!slotsCache || force) {
    slotsCache = (async () => {
      try {
        const res = await apiFetch("/api/v1/slots");
        return res.ok ? (((await res.json()) as { slots?: SlotInfo[] }).slots ?? []) : [];
      } catch {
        return [];
      }
    })();
  }
  return slotsCache;
}

const failures = new Map<string, number>();

/** Lädt ein Modul-Bundle (erfolgreich nur einmal; nach einem Fehlschlag versucht der nächste Aufruf es erneut). Rückgabe: Fehlermeldung oder null bei Erfolg. */
export function ensureBundle(url: string): Promise<string | null> {
  let p = bundles.get(url);
  if (!p) {
    exposeHostApi();
    const attempt = failures.get(url) ?? 0;
    p = import(/* webpackIgnore: true */ retryUrl(url, attempt)).then(
      () => null,
      (e) => {
        console.warn(`module bundle ${url} failed to load`, e);
        failures.set(url, attempt + 1);
        bundles.delete(url);
        return String(e);
      },
    );
    bundles.set(url, p);
  }
  return p;
}
