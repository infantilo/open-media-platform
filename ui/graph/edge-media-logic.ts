// Darstellung des gemessenen Leitungszustands (Orchestrator-Paket flowstate). Reine Logik ohne DOM.

export interface EdgeMedia {
  state: string;
  reason?: string;
  since?: string;
  rate?: { nominal: number; effective: number; basis?: string };
  /** Vom Empfänger in der letzten Minute verlorene Bilder/Tonblöcke. */
  lost?: number;
}

export interface EdgeMediaStyle {
  color: string;
  dash: string;
}

const ERROR = "var(--omp-error)";
const WARN = "var(--omp-warning, #e8a33d)";

// Jeder Zustand ist auch ohne Farbe an der Strichart erkennbar.
const STYLES: Record<string, EdgeMediaStyle> = {
  rejected: { color: ERROR, dash: "" },
  stalled: { color: ERROR, dash: "8 5" },
  "no-writer": { color: ERROR, dash: "2 5" },
  degraded: { color: WARN, dash: "8 5" },
  waiting: { color: WARN, dash: "2 5" },
  unmeasured: { color: "#6b7590", dash: "1 6" },
  idle: { color: "#5b8def", dash: "16 6" },
};

/** null = wie bisher zeichnen (fließt oder kein Messwert vorhanden). */
export function edgeMediaStyle(media: EdgeMedia | undefined): EdgeMediaStyle | null {
  if (!media) return null;
  return STYLES[media.state] ?? (media.lost ? STYLES.degraded : null);
}

type Translate = (key: string, params?: Record<string, string | number>) => string;

/** Uhrzeit statt laufender Sekunden: der Text ändert sich nicht, solange der Zustand bleibt. */
function clock(since: string | undefined, locale: string): string {
  const d = since ? new Date(since) : null;
  return d && d.getFullYear() > 2000 ? d.toLocaleTimeString(locale) : "";
}

/** Kurztext an der Leitung, nur bei Abweichung; null = nichts anschreiben. */
export function edgeMediaLabel(media: EdgeMedia | undefined, t: Translate, locale: string): string | null {
  if (!media) return null;
  const at = clock(media.since, locale);
  switch (media.state) {
    case "stalled":
      return t("flow.media.stalled", { at });
    case "degraded":
      return media.rate
        ? t("flow.media.rate", { is: Math.round(media.rate.effective * 10) / 10, want: Math.round(media.rate.nominal * 100) / 100 })
        : t("flow.media.degraded");
    case "no-writer":
      return t("flow.media.noWriter");
    case "waiting":
      return t("flow.media.waiting");
    case "rejected":
      return `✕ ${t("flow.media.rejected")}`;
    case "idle":
      return t("flow.media.idle");
    default:
      return media.lost ? t("flow.media.lost", { n: media.lost }) : null;
  }
}

/** Kurztext für „alle Messwerte einblenden“: auch was in Ordnung ist. */
export function edgeMediaValue(media: EdgeMedia | undefined, t: Translate, locale: string): string | null {
  if (!media) return null;
  const short = edgeMediaLabel(media, t, locale);
  if (short) return short;
  if (media.state === "unmeasured") return t("flow.media.unmeasured");
  return media.rate ? t("flow.media.value", { is: Math.round(media.rate.effective * 10) / 10 }) : t("flow.media.flowing");
}

/** Tooltip mit allem, was gemessen ist; „nicht gemessen“ wird ausdrücklich gesagt. */
export function edgeMediaTitle(media: EdgeMedia | undefined, t: Translate, locale: string): string | null {
  if (!media) return null;
  const lines = [edgeMediaLabel(media, t, locale) ?? t(media.state === "flowing" ? "flow.media.flowing" : "flow.media.unmeasured")];
  if (media.lost && media.state !== "flowing") lines.push(t("flow.media.lost", { n: media.lost }));
  if (media.state === "unmeasured" && media.reason) lines.push(t(media.reason === "layout" ? "flow.media.whyLayout" : "flow.media.whyNoReport"));
  if (media.rate) lines.push(t("flow.media.rateLine", { is: Math.round(media.rate.effective * 10) / 10, want: Math.round(media.rate.nominal * 100) / 100 }));
  const at = clock(media.since, locale);
  if (at && media.state !== "stalled") lines.push(t("flow.media.since", { at }));
  return lines.join("\n");
}
