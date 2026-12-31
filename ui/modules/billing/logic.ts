// Reine Logik der Abrechnungs-Oberfläche (ohne DOM).
export interface Line { costCenterId: string; type: string; id: string; name: string; hours: number; coreHours: number; kWh: number; kWhEstimated: number; runs: number; share: number; amount: number; transferGB?: number; gbMonths?: number; mediaHours?: number; parts?: Record<string, number> }
export interface CostCenter { id: string; number: string; name: string; kind: string; active: boolean }

export interface Group { costCenter?: CostCenter; lines: Line[]; amount: number }

/** Zeilen je Kostenstelle, nach Nummer sortiert; „ohne Zuordnung“ zuletzt. */
export function groupByCostCenter(lines: Line[], costCenters: CostCenter[]): Group[] {
  const by = new Map<string, Group>();
  for (const l of lines) {
    const g = by.get(l.costCenterId) ?? { costCenter: costCenters.find((c) => c.id === l.costCenterId), lines: [], amount: 0 };
    g.lines.push(l);
    g.amount = Math.round((g.amount + l.amount) * 100) / 100;
    by.set(l.costCenterId, g);
  }
  return [...by.values()].sort((a, b) => Number(!a.costCenter) - Number(!b.costCenter) || (a.costCenter?.number ?? "").localeCompare(b.costCenter?.number ?? ""));
}

const iso = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;

/** Erster und letzter Tag des Monats `back` Monate vor `now`. */
export function month(now: Date, back: number): { from: string; to: string } {
  return { from: iso(new Date(now.getFullYear(), now.getMonth() - back, 1)), to: iso(new Date(now.getFullYear(), now.getMonth() - back + 1, 0)) };
}

/** Eingabe mit Komma oder Punkt; leer = 0, Unlesbares = NaN. */
export const parseAmount = (s: string): number => (s.trim() === "" ? 0 : Number(s.trim().replace(",", ".")));
