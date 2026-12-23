// Herkunft eines Katalog-Eintrags, überall gleich dargestellt: nativ oder Drittanbieter, dazu Anbieter, Version und Lizenz.
// Fehlende Angaben stehen ausdrücklich als "unbekannt" da.
import { t } from "../shell/i18n.ts";

export interface CatalogOrigin {
  origin?: string;
  vendor?: string;
  softwareVersion?: string;
  license?: string;
  /** Durch eine andere Version abgelöst, aber noch in Benutzung (Funktionsverzeichnis). */
  superseded?: boolean;
}

export function originBadge(entry: CatalogOrigin): HTMLElement {
  const native = entry.origin === "native";
  const badge = document.createElement("span");
  badge.className = `omp-badge ${native ? "omp-badge-builtin" : "omp-badge-imported"}`;
  badge.style.whiteSpace = "nowrap";
  badge.textContent = t(native ? "origin.native" : "origin.thirdParty");
  return badge;
}

export function originDetails(entry: CatalogOrigin): HTMLElement {
  const line = document.createElement("div");
  line.style.cssText = "font-size:var(--omp-font-size-xs);color:var(--omp-text-dim);overflow-wrap:anywhere;";
  const fields = [
    ["origin.vendor", entry.vendor],
    ["origin.version", entry.softwareVersion],
    ["origin.license", entry.license],
  ] as const;
  fields.forEach(([key, value], i) => {
    const part = document.createElement("span");
    part.textContent = `${t(key)}: ${value || t("origin.unknown")}`;
    if (!value) part.style.color = "var(--omp-error)";
    if (i > 0) line.append(" · ");
    line.appendChild(part);
  });
  if (entry.superseded) line.append(` · ${t("origin.superseded")}`);
  return line;
}
