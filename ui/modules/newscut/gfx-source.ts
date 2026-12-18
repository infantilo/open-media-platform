// Anbieter Nr. 0 des Platzes „graphics“ (Entwurf docs/contracts/CONTRACT-GRAPHICS.md): Der Orchestrator liest die Vorlagenbibliothek
// des Grafik-Nodes aus dem Verzeichnis (`/api/v1/newscut/graphics/templates`); es muss kein Grafik-Node laufen. Eine Bibliothek, nur lesend.
import { apiFetch } from "../host.ts";
import type { Schema } from "../../kit/gfx-fields.ts";

export interface Template {
  id: string;
  label: string;
  stepCount: number;
  schema: Schema | null;
  hasScene?: boolean;
  /** Vorlage mit eigenem Code: Modul (relativ zur Vorlage) und Nicht-Echtzeit-Unterstützung. */
  main?: string;
  nonRealTime?: boolean;
  version?: string;
  /** Wer zeichnet: „builtin“ (Monitor zeigt die Grafik selbst) oder „renderer“ (externer Renderdienst, Grafikfenster mit Vorschau). */
  provider?: Provider;
  providerAuto?: Provider;
  /** Festgelegter Anbieter; fehlt = automatisch. */
  providerSet?: Provider;
  /** Bräuchte den Renderdienst, der nicht eingerichtet ist. */
  needsRenderer?: boolean;
}

export type Provider = "builtin" | "renderer";

/** Ist der Renderdienst eingerichtet? (Stand der letzten Vorlagenliste) */
export let rendererAvailable = false;

export interface Scene {
  width: number;
  height: number;
  stepCount?: number;
  elements: { anim?: { out?: { ms?: number; delay?: number } } }[];
  [k: string]: unknown;
}

const scenes = new Map<string, Promise<Scene | null>>();

/** Vorlagen der Bibliothek. */
export async function listTemplates(): Promise<Template[]> {
  try {
    const r = await apiFetch("/api/v1/newscut/graphics/templates");
    if (!r.ok) return [];
    return parseList(await r.json());
  } catch {
    return [];
  }
}

function parseList(body: unknown): Template[] {
  const b = body as { templates?: Template[]; renderer?: boolean };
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
    needsRenderer: !!x.needsRenderer,
  }));
}

/** Legt den Anbieter einer Vorlage fest (leer = automatisch); Rückgabe die neue Liste, null bei Fehler (Text in `error`). */
export async function setProvider(id: string, provider: Provider | ""): Promise<{ list: Template[] | null; error?: string }> {
  try {
    const r = await apiFetch(`/api/v1/newscut/graphics/templates/${encodeURIComponent(id)}/provider`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ provider }),
    });
    if (!r.ok) return { list: null, error: ((await r.json().catch(() => ({}))) as { error?: string }).error ?? `HTTP ${r.status}` };
    infos.clear();
    return { list: parseList(await r.json()) };
  } catch (e) {
    return { list: null, error: String(e) };
  }
}

/** Standbild (PNG mit Alpha) einer Grafik des Renderdienstes im Bild `frame` ab ihrem Beginn, mit ihren Marken. */
export async function fetchPreview(projectId: string, g: unknown, frame: number, signal?: AbortSignal): Promise<Blob> {
  const r = await apiFetch(`/api/v1/newscut/projects/${encodeURIComponent(projectId)}/graphics/preview`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ graphic: g, frame }),
    signal,
  });
  if (!r.ok) throw new Error(((await r.json().catch(() => ({}))) as { error?: string }).error ?? `HTTP ${r.status}`);
  return await r.blob();
}

/** Szene einer Designer-Vorlage (`scene.json`); null bei Vorlagen mit eigenem Code, die sich nur im Sender zeigen lassen. */
export function loadScene(id: string): Promise<Scene | null> {
  let p = scenes.get(id);
  if (!p) {
    p = (async () => {
      try {
        const r = await apiFetch(`/api/v1/newscut/graphics/templates/${encodeURIComponent(id)}/scene`);
        return r.ok ? ((await r.json()) as Scene) : null;
      } catch {
        return null;
      }
    })();
    scenes.set(id, p);
  }
  return p;
}

const infos = new Map<string, Promise<Template | null>>();

/** Eintrag der Vorlage (für Vorlagen mit Code: Modul-Adresse). */
export function templateInfo(id: string): Promise<Template | null> {
  let p = infos.get(id);
  if (!p) {
    p = listTemplates().then((l) => l.find((x) => x.id === id) ?? null);
    infos.set(id, p);
  }
  return p;
}

/** Adresse einer Datei der Vorlage (dieselbe Herkunft: Anmeldung gilt, relative Importe des Moduls funktionieren). */
export const templateFileUrl = (id: string, path: string, version?: string): string =>
  `/api/v1/newscut/graphics/templates/${encodeURIComponent(id)}/files/${path.split("/").map(encodeURIComponent).join("/")}${version ? `?v=${encodeURIComponent(version)}` : ""}`;
