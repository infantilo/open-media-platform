// Auswahl der Kostenstelle/Produktionsnummer beim Starten (Modul Abrechnung). Der Abruf kommt vom Aufrufer, damit
// Shell und nachgeladene Module ihre eigene Verbindung nutzen. Ohne Modul oder ohne Nummern gibt es kein Feld.

export interface CostCenterOption {
  id: string;
  number: string;
  name: string;
  active: boolean;
}

export async function loadCostCenters(fetcher: (url: string) => Promise<Response>): Promise<CostCenterOption[]> {
  try {
    const r = await fetcher("/api/v1/billing/cost-centers");
    return r.ok ? ((await r.json()).costCenters ?? []) : [];
  } catch {
    return [];
  }
}

/** null, wenn nichts zu wählen ist. `value` leer = „wie zugeordnet“. */
export async function costCenterSelect(fetcher: (url: string) => Promise<Response>, emptyText: string, current = ""): Promise<HTMLSelectElement | null> {
  const list = (await loadCostCenters(fetcher)).filter((c) => c.active || c.id === current);
  if (list.length === 0) return null;
  const sel = document.createElement("select");
  sel.dataset.role = "cost-center";
  for (const [value, text] of [["", emptyText], ...list.map((c) => [c.id, `${c.number} · ${c.name}`])]) {
    const o = document.createElement("option");
    o.value = value;
    o.textContent = text;
    sel.appendChild(o);
  }
  sel.value = current;
  return sel;
}
