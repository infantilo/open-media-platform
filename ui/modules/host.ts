// Zugriff der Modul-Oberflächen auf die Shell (UMSETZUNG.md Kapitel 36.3). Bewusst dünne Funktionen, die erst beim
// Aufruf auf `globalThis.__omp` zugreifen (die Shell setzt es vor dem Laden der Bundles, s. shell/host-api.ts) — so
// bündelt kein Modul eine zweite Kopie von Sprache, Verbindungsüberwachung oder Anmeldung.
import type { Directory, FeatureSet } from "../kit/features.ts";

type Params = Record<string, unknown>;
type ToastOptions = { variant?: "error" | "info"; durationMs?: number; sticky?: boolean };

interface Host {
  t(key: string, params?: Params): string;
  addMessages(lang: "de" | "en", dict: Record<string, string>): void;
  apiFetch(input: RequestInfo | URL, init?: RequestInit): Promise<Response>;
  whoami(): Promise<{ authRequired: boolean; authenticated: boolean; isAdmin?: boolean; canConfigure?: boolean; username?: string }>;
  showToast(message: string, opts?: ToastOptions): void;
  dateLocale(): string;
  getLang(): "de" | "en";
  confirmDialog(message: string, opts?: { confirmLabel?: string; cancelLabel?: string }): Promise<boolean>;
  authToken(): string | null;
  features(force?: boolean): Promise<FeatureSet | null>;
  directory(force?: boolean): Promise<Directory | null>;
  deckTab?: { register(id: string, label: string, el: HTMLElement): void; unregister(id: string): void };
}

function host(): Host {
  const h = (globalThis as unknown as { __omp?: Host }).__omp;
  if (!h) throw new Error("Host-Schnittstelle der Shell fehlt (globalThis.__omp)");
  return h;
}

export const t = (key: string, params?: Params): string => host().t(key, params);
export const addMessages = (lang: "de" | "en", dict: Record<string, string>): void => host().addMessages(lang, dict);
export const apiFetch = (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => host().apiFetch(input, init);
export const whoami = () => host().whoami();
export const showToast = (message: string, opts?: ToastOptions): void => host().showToast(message, opts);
export const dateLocale = (): string => host().dateLocale();
export const getLang = (): "de" | "en" => host().getLang();
export const authToken = (): string | null => host().authToken();
export const confirmDialog = (message: string, opts?: { confirmLabel?: string; cancelLabel?: string }): Promise<boolean> => host().confirmDialog(message, opts);

/** Funktionsrechte der angemeldeten Person (null, wenn nicht abrufbar). */
export const features = (force?: boolean): Promise<FeatureSet | null> => host().features(force);

/** Nutzer und Gruppen zum Auswählen von Verantwortlichen (null, wenn die Person sie nicht sehen darf). */
export const directory = (force?: boolean): Promise<Directory | null> => host().directory(force);

/** Stream Deck: Ansicht als Tab am Gerät anmelden/abmelden (ohne Shell-Unterstützung stiller Leerlauf). */
export const deckTabRegister = (id: string, label: string, el: HTMLElement): void => host().deckTab?.register(id, label, el);
export const deckTabUnregister = (id: string): void => host().deckTab?.unregister(id);
