// Live-Vorschau (previewUrl-Snapshot-Stream) für die Operator-Konsole
// (console-board.ts/console-view.ts) — Nutzerfund 2026-08-25: ein
// Operator mit nur `operate` auf z. B. omp-multiviewer-custom bekam
// bisher ausschließlich dessen eigenes UI-Bundle gemountet (beim
// Multiviewer der PIP-Layout-Editor, KEIN Video), obwohl der
// previewUrl-Stream selbst (`GET /api/v1/nodes/{id}/stream/previewUrl`)
// für jeden authentifizierten Nutzer bereits frei zugänglich ist — "er
// muss ja das Video sehen können" ließ sich also nicht abbilden.
//
// Gleiche Technik/dieselben Nutzerfund-Fixes wie ui/graph/flow-canvas.ts'
// Kachel-Vorschau (Einzelbild-Polling statt multipart/x-mixed-replace,
// `access_token`-Query statt Authorization-Header für <img>, `img.complete`-
// Guard gegen abgebrochene Requests, "nicht verbunden" statt kaputtem
// Icon bis zum ersten Frame). Eigenes, kleines Modul statt Import aus
// flow-canvas.ts, weil dessen Vorschau an SVG-<foreignObject>-Kacheln
// hängt — hier reines HTML (die Operator-Konsole hat keinen SVG-Canvas).
import { visibleInterval } from "../kit/visible-interval.ts";
import { t } from "./i18n.ts";
import { apiFetch } from "./connection.ts";

const STREAM_TOKEN_KEY = "omp-auth-token";
const PREVIEW_POLL_INTERVAL_MS = 500;

// apiBase ist derselbe `/api/v1/nodes/<nodeId>`-Basispfad wie bei
// ui-bundle.ts#mountUIBundle (aus ConsoleEntry.uiBundleUrl).
function streamProxyUrl(apiBase: string, paramName: string): string {
  const token = localStorage.getItem(STREAM_TOKEN_KEY);
  const base = `${apiBase}/stream/${paramName}`;
  return token ? `${base}?access_token=${encodeURIComponent(token)}` : base;
}

function previewSnapshotUrl(apiBase: string): string {
  const base = streamProxyUrl(apiBase, "previewUrl");
  return `${base}${base.includes("?") ? "&" : "?"}_=${Date.now()}`;
}

// hasPreviewUrl prüft, ob der Node einen previewUrl-Parameter mit
// nicht-leerem Wert hat (Voraussetzung für eine Live-Vorschau) — gleiche
// Prüfung wie flow-canvas.ts#maybeFetchPreviewUrl.
export async function hasPreviewUrl(apiBase: string): Promise<boolean> {
  try {
    const res = await apiFetch(`${apiBase}/params/previewUrl`);
    if (!res.ok) return false;
    const body = await res.json();
    return !!(body && typeof body.value === "string" && body.value);
  } catch {
    return false;
  }
}

// bundleOwnsPreview prüft das `ownsPreview`-Manifestfeld (`ui/manifest.json`)
// — Nutzerfund 2026-09-28: omp-viewer (und ebenso omp-scope, dessen
// previewUrl-Bild bereits die eigentliche Waveform/Vektorskop-Ausgabe IST)
// rendern ihr previewUrl-Bild bereits selbst GROSS als eigentlichen
// Bundle-Inhalt — der generische Vorschau-Aufsatz oben (gedacht für Nodes
// wie omp-multiviewer-custom, deren Bundle NUR eine Konfigurations-UI ohne
// Video zeigt, s. Moduldoku) duplizierte dort das Bild sinnlos als
// zusätzliche kleine Kachel ÜBER dem bereits vollständigen eigenen Bild.
// Fehlt das Feld (alle anderen Node-Typen), bleibt das bisherige Verhalten
// unverändert.
export async function bundleOwnsPreview(apiBase: string): Promise<boolean> {
  try {
    const res = await fetch(`${apiBase}/ui/manifest.json`);
    if (!res.ok) return false;
    const manifest = (await res.json()) as { ownsPreview?: boolean };
    return !!manifest.ownsPreview;
  } catch {
    return false;
  }
}

export interface MountedPreview {
  element: HTMLDivElement;
  dispose(): void;
}

// mountNodePreview baut Bild + "nicht verbunden"-Fallback und startet das
// Polling — Aufrufer hängt `element` irgendwo ein und MUSS `dispose()`
// beim Entfernen der Kachel/beim Tab-Wechsel aufrufen, sonst läuft der
// Poll-Timer über die restliche Sitzungsdauer leer weiter (gleiches Leck
// wie in flow-canvas.ts#cleanupStalePreviewState begründet).
export function mountNodePreview(apiBase: string): MountedPreview {
  const wrapper = document.createElement("div");
  wrapper.style.cssText = "position:relative;width:100%;flex-shrink:0;";

  const img = document.createElement("img");
  img.alt = t("nprev.a50d91");
  img.style.cssText =
    "display:none;width:100%;aspect-ratio:16/9;object-fit:contain;background:var(--omp-bg,#101214);" +
    "border:1px solid var(--omp-border,#444);border-radius:4px;";

  const notConnected = document.createElement("div");
  notConnected.textContent = t("nprev.08fd3e");
  notConnected.style.cssText =
    "display:flex;align-items:center;justify-content:center;width:100%;aspect-ratio:16/9;" +
    "background:var(--omp-bg,#101214);border:1px solid var(--omp-border,#444);border-radius:4px;" +
    "color:var(--omp-text-dim,#888);font-size:12px;";

  img.addEventListener("load", () => {
    img.style.display = "block";
    notConnected.style.display = "none";
  });
  img.addEventListener("error", () => {
    img.style.display = "none";
    notConnected.style.display = "flex";
  });

  // Untertitel (Aux-Eingang „Untertitel“ von Viewer/Multiviewer): HTML-Overlay über der Vorschau, nicht ins Bild gerendert.
  // Nodes ohne `subtitle`-Parameter beantworten die Anfrage mit einem Fehler — dann wird nicht weiter gefragt.
  wrapper.style.containerType = "inline-size";
  const subtitle = document.createElement("div");
  subtitle.style.cssText =
    "position:absolute;left:4%;right:4%;bottom:12%;text-align:center;color:#fff;font-weight:600;" +
    "font-size:4.4cqw;line-height:1.25;white-space:pre-line;pointer-events:none;" +
    "text-shadow:0 0 3px #000,0 0 3px #000,1px 1px 2px #000;";
  let subtitleSupported = true;
  const refreshSubtitle = async (): Promise<void> => {
    if (!subtitleSupported) return;
    try {
      const res = await apiFetch(`${apiBase}/params/subtitle`);
      if (!res.ok) {
        subtitleSupported = false;
        subtitle.textContent = "";
        return;
      }
      const body = await res.json();
      subtitle.textContent = typeof body?.value === "string" ? body.value : "";
    } catch {
      /* nächster Tick */
    }
  };

  wrapper.append(img, notConnected, subtitle);
  img.src = previewSnapshotUrl(apiBase);
  void refreshSubtitle();
  const subtitleTimer = visibleInterval(() => void refreshSubtitle(), 300);

  const timer = visibleInterval(() => {
    // Nur neu anfragen, wenn der vorherige Request fertig ist — sonst
    // reißt ein blindes Neusetzen von `src` einen noch laufenden Request
    // ab, was `error` auslöst wie ein echter Verbindungsabbruch
    // (identischer Fund wie flow-canvas.ts#ensurePreviewPolling).
    if (!img.complete) return;
    img.src = previewSnapshotUrl(apiBase);
  }, PREVIEW_POLL_INTERVAL_MS);

  return {
    element: wrapper,
    dispose() {
      clearInterval(timer);
      clearInterval(subtitleTimer);
    },
  };
}
