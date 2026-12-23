// Funktionsverzeichnis (Kap. 111): Datenformen von GET /api/v1/function-directory und reine Logik. Alle Texte stammen von Dritten:
// sie werden nur über textContent angezeigt, Adressen nur nach safeHref verlinkt.

export type Text = Record<string, string>;

export interface Source {
  id: string;
  kind: "url" | "dir" | "file";
  name: string;
  location?: string;
  internal: boolean;
  fixed: boolean;
  fetchedAt?: string;
  error?: string;
  functions: number;
  problems: { where: string; error: string }[];
}

export interface Version {
  version: string;
  released?: string;
  withdrawn?: Text;
  changes?: Text;
  image: { repository: string; tag: string; digest: string; sizeBytes?: number; arch: string[] };
  omp: { minVersion: string; testedWith?: string; tested?: string };
  requirements?: { cpu?: string; memoryMB?: number; notes?: Text };
  ports?: { port: string; protocol: string; purpose: Text }[];
  run: { contract: string; command?: string[]; env?: Record<string, string>; expectedResources?: Text };
  imageRef: string;
  permissions: string[];
  fingerprint: string;
  blocked?: "withdrawn" | "arch" | "static" | "active";
  needsNewer?: boolean;
}

export interface Installed {
  version: string;
  superseded?: boolean;
  origin: "same" | "other" | "manual";
  permissions?: string[];
  changed?: boolean;
  withdrawn?: Text;
}

export interface Entry {
  sourceId: string;
  id: string;
  name: string;
  summary: Text;
  description?: Text;
  author: { name: string; url: string };
  project: { name: string; url: string; sourceRepo?: string };
  licenses: { function: string; image: string; licenseUrl: string; notes?: Text; confirmedByAuthor: boolean };
  capabilities?: string[];
  versions: Version[];
  installed: Installed[];
  update?: string;
  duplicate?: boolean;
}

export interface Job {
  id: string;
  function: string;
  name: string;
  version: string;
  state: "image" | "check" | "done" | "failed";
  error?: string;
  note?: string;
  finished?: string;
}

export interface Directory {
  sources: Source[];
  entries: Entry[];
  jobs: Job[];
  arch: string;
}

export const PERMISSIONS = ["source-change", "mxl-write", "host-network", "node-contract", "media-read", "gpu-nvidia", "gpu-dri", "keep-id", "data-volume", "extra-port"] as const;
export type Permission = (typeof PERMISSIONS)[number];
/** Rechte, die über den eigenen Container hinauswirken. */
const STRONG = new Set<string>(["source-change", "mxl-write", "host-network", "node-contract", "media-read", "gpu-nvidia", "gpu-dri"]);

export const isStrong = (p: string): boolean => STRONG.has(p);
export const isKnownPermission = (p: string): p is Permission => (PERMISSIONS as readonly string[]).includes(p);

/** Wichtige Rechte zuerst; unbekannte ganz nach vorn, damit sie auffallen. */
export function sortPermissions(list: string[]): string[] {
  return [...list].sort((a, b) => (PERMISSIONS as readonly string[]).indexOf(a) - (PERMISSIONS as readonly string[]).indexOf(b));
}

export function pick(text: Text | undefined, lang: string): string {
  return text?.[lang] || text?.en || "";
}

/** Nur https-Adressen werden zu Links. */
export function safeHref(url: string | undefined): string | null {
  try {
    const u = new URL(url ?? "");
    return u.protocol === "https:" && !u.username && !u.password ? u.href : null;
  } catch {
    return null;
  }
}

export const activeVersion = (e: Entry): Installed | undefined => e.installed.find((i) => !i.superseded);

/** Version, die der Dialog zuerst zeigt: Update, sonst die neueste importierbare, sonst die geltende bzw. oberste. */
export function preferredVersion(e: Entry): Version {
  const by = (v?: string) => e.versions.find((x) => x.version === v);
  const active = activeVersion(e);
  return (e.update && by(e.update)) || (active && by(active.version)) || e.versions.find((v) => !v.blocked) || e.versions[0];
}

export type Action = "import" | "update" | "details";

export function actionFor(e: Entry): Action {
  if (e.update) return "update";
  return !activeVersion(e) && e.versions.some((v) => !v.blocked) ? "import" : "details";
}

/** Rechte, die die geltende Version noch nicht hat (nur, wenn sie aus einem Verzeichnis stammt). */
export function addedPermissions(e: Entry, v: Version): string[] {
  const had = activeVersion(e)?.permissions;
  return had ? v.permissions.filter((p) => !had.includes(p)) : [];
}

export interface Filter {
  query: string;
  capability: string;
  show: "all" | "installed" | "updates";
}

export function filterEntries(entries: Entry[], f: Filter): Entry[] {
  const words = f.query.toLowerCase().split(/\s+/).filter(Boolean);
  return entries.filter((e) => {
    if (f.capability && !e.capabilities?.includes(f.capability)) return false;
    if (f.show === "installed" && e.installed.length === 0) return false;
    if (f.show === "updates" && !e.update) return false;
    const hay = [e.id, e.name, e.author.name, e.project.name, e.licenses.function, ...(e.capabilities ?? []), ...Object.values(e.summary), ...Object.values(e.description ?? {})]
      .join(" ").toLowerCase();
    return words.every((w) => hay.includes(w));
  });
}

export const capabilitiesOf = (entries: Entry[]): string[] => [...new Set(entries.flatMap((e) => e.capabilities ?? []))].sort();

export const isBusy = (jobs: Job[]): boolean => jobs.some((j) => !j.finished);

export function sizeText(bytes?: number): string {
  if (!bytes) return "";
  return bytes >= 1e9 ? `${(bytes / 1e9).toFixed(1)} GB` : `${Math.max(1, Math.round(bytes / 1e6))} MB`;
}
