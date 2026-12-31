// Auswahl der Kostenstelle/Produktionsnummer beim Starten (Modul Abrechnung). Der Abruf kommt vom Aufrufer, damit
// Shell und nachgeladene Module ihre eigene Verbindung nutzen. Ohne Modul gibt es kein Feld, ohne Nummern ein
// gesperrtes mit dem Hinweis, wo man sie anlegt.
import { t } from "../shell/i18n.ts";

export interface CostCenterOption {
  id: string;
  number: string;
  name: string;
  active: boolean;
}

export async function loadCostCenters(fetcher: (url: string) => Promise<Response>): Promise<CostCenterOption[]> {
  return (await fetchCostCenters(fetcher)) ?? [];
}

/** null = Modul Abrechnung nicht erreichbar. */
async function fetchCostCenters(fetcher: (url: string) => Promise<Response>): Promise<CostCenterOption[] | null> {
  try {
    const r = await fetcher("/api/v1/billing/cost-centers");
    return r.ok ? ((await r.json()).costCenters ?? []) : null;
  } catch {
    return null;
  }
}

/** null ohne Modul; gesperrt, wenn es nichts zu wählen gibt. `value` leer = „wie zugeordnet“. */
export async function costCenterSelect(fetcher: (url: string) => Promise<Response>, emptyText: string, current = ""): Promise<HTMLSelectElement | null> {
  const all = await fetchCostCenters(fetcher);
  if (!all) return null;
  const list = all.filter((c) => c.active || c.id === current);
  const sel = document.createElement("select");
  sel.dataset.role = "cost-center";
  for (const [value, text] of [["", list.length ? emptyText : t("kst.noneYet")], ...list.map((c) => [c.id, `${c.number} · ${c.name}`])]) {
    const o = document.createElement("option");
    o.value = value;
    o.textContent = text;
    sel.appendChild(o);
  }
  sel.value = current;
  sel.disabled = list.length === 0;
  return sel;
}
