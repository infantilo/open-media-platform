// News Cut läuft als Dienst hinter dem Dienst-Gateway der Plattform (`/api/v1/ext/newscut/…`). <video>, <audio>, <img> und import() können
// keinen Authorization-Header senden: Sie bekommen eine signierte Adresse mit Pfadanfang („prefix“), die für eine Stunde alle Lese-Routen
// darunter öffnet (Teilabrufe laufen durch). Das Token steht nur in der Adresse dieser Medien, nie in einem Aufruf, der etwas ändert.
import { apiFetch } from "../host.ts";

export const API = "/api/v1/ext/newscut";

const TTL_S = 3600;
const prefixes: Record<string, { url: string; until: number }> = {};

async function sign(path: string): Promise<void> {
  const cur = prefixes[path];
  if (cur && Date.now() < cur.until - 5 * 60_000) return;
  const res = await apiFetch(`${API}/_media-url`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ path, prefix: true, ttlSeconds: TTL_S }),
  });
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  const d = (await res.json()) as { url: string };
  prefixes[path] = { url: d.url, until: Date.now() + TTL_S * 1000 };
}

/** Holt (oder erneuert) die signierten Adressen; vor dem ersten Abspielen und dann regelmäßig aufrufen. */
export async function ensureSigned(): Promise<void> {
  await Promise.all([sign("/media/"), sign("/graphics/templates/")]);
}

const rest = (p: string) => p.replace(/^\/+/, "");

/** Adresse einer Mediendatei des Dienstes (`key/3.mp4`, `render/<id>`, `voice/<id>.wav`); leer, solange noch nicht signiert. */
export const mediaUrl = (path: string): string => (prefixes["/media/"] ? prefixes["/media/"].url + rest(path) : "");

/** Adresse einer Datei einer Grafikvorlage (`<id>/files/<pfad>`). */
export const templateUrl = (path: string): string => (prefixes["/graphics/templates/"] ? prefixes["/graphics/templates/"].url + rest(path) : "");
