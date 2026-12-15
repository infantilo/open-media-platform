// Anzeige des Verbindungszustands, gemeinsam für die Engineering-Ansicht (omp-app-shell) und die Operator-Seiten
// (Arbeitsplatz, Kacheln, Konsolen, Workflow-Auswahl): Pill in drei Zuständen, Banner mit Countdown nur bei "disconnected".
import { connectionMonitor, type ConnectionState } from "./connection.ts";
import { type I18nKey, t } from "./i18n.ts";

const PILL_LABEL: Record<ConnectionState, I18nKey> = {
  connected: "app.conn.connected",
  degraded: "app.conn.degraded",
  disconnected: "app.conn.disconnected",
};

const PILL_COLOR: Record<ConnectionState, string> = {
  connected: "var(--omp-preset)",
  degraded: "var(--omp-cue)",
  disconnected: "var(--omp-error)",
};

export function paintConnectionPill(pill: HTMLElement, state: ConnectionState) {
  pill.textContent = t(PILL_LABEL[state]);
  pill.style.color = PILL_COLOR[state];
}

/** Sperrt die Bedienung, solange keine Verbindung besteht (Befehle kämen nicht an). */
export function setConnectionLock(el: HTMLElement, locked: boolean) {
  if (locked) el.setAttribute("aria-disabled", "true");
  else el.removeAttribute("aria-disabled");
  el.style.pointerEvents = locked ? "none" : "";
  el.style.opacity = locked ? "0.5" : "";
}

const BANNER_CSS =
  "display:flex;align-items:center;justify-content:center;gap:var(--omp-space-3);flex:0 0 auto;" +
  "padding:6px var(--omp-space-3);box-sizing:border-box;background:rgba(239,83,80,0.15);" +
  "border-bottom:1px solid var(--omp-error);color:var(--omp-error);font-family:var(--omp-font);" +
  "font-size:var(--omp-font-size-sm);animation:omp-pulse 2s ease-in-out infinite;";

const countdowns = new WeakMap<HTMLElement, ReturnType<typeof setInterval>>();

export function stopConnectionBanner(banner: HTMLElement) {
  clearInterval(countdowns.get(banner));
  countdowns.delete(banner);
}

export function renderConnectionBanner(banner: HTMLElement, state: ConnectionState, nextRetryAt: number | null, extraCss = "") {
  stopConnectionBanner(banner);
  if (state !== "disconnected") {
    banner.style.display = "none";
    return;
  }
  banner.style.cssText = BANNER_CSS + extraCss;

  const label = document.createElement("span");
  const retryBtn = document.createElement("button");
  retryBtn.type = "button";
  retryBtn.textContent = t("app.conn.retryNow");
  retryBtn.style.cssText = "font-size:var(--omp-font-size-xs);padding:2px var(--omp-space-2);";
  retryBtn.addEventListener("click", () => connectionMonitor.reconnectNow());
  banner.replaceChildren(label, retryBtn);

  const tick = () => {
    const secs = nextRetryAt ? Math.max(0, Math.ceil((nextRetryAt - Date.now()) / 1000)) : 0;
    label.textContent = t("app.conn.lost", { secs });
  };
  tick();
  countdowns.set(banner, setInterval(tick, 1000));
}

// Operator-Seiten haben keine App-Leiste: Banner als Überlagerung (kein Layout-Sprung), Pill im Benutzer-Widget.
let pill: HTMLElement | undefined;

/** Pill für das Benutzer-Widget der Operator-Seiten. */
export function operatorConnectionPill(): HTMLElement {
  pill = document.createElement("span");
  pill.setAttribute("data-role", "connection-pill");
  pill.style.whiteSpace = "nowrap";
  paintConnectionPill(pill, connectionMonitor.state);
  return pill;
}

let watching = false;
export function watchOperatorConnection(root: HTMLElement) {
  if (watching) return;
  watching = true;
  const banner = document.createElement("div");
  banner.setAttribute("data-role", "disconnected-banner");
  banner.style.display = "none";
  document.body.appendChild(banner);
  const apply = () => {
    const { state, nextRetryAt } = connectionMonitor;
    if (pill) paintConnectionPill(pill, state);
    setConnectionLock(root, state === "disconnected");
    // Deckender Grund unter dem durchscheinenden Rot, weil das Banner über dem Seiteninhalt liegt.
    renderConnectionBanner(banner, state, nextRetryAt, "position:fixed;top:0;left:0;right:0;z-index:4000;background:linear-gradient(rgba(239,83,80,0.15),rgba(239,83,80,0.15)),var(--omp-bg);");
  };
  connectionMonitor.addEventListener("statechange", apply);
  connectionMonitor.addEventListener("retry-scheduled", apply);
  // Ohne "sse-message"-Weitergabe: Operator-Seiten hören nur auf "sse-raw" (s. connection.ts).
  connectionMonitor.start({ forwardMessages: false });
}
