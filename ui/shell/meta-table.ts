// Editor für Tabellenfelder der Asset-Metadaten (z. B. Musikliste): je Zeile ein Eintrag, je Spalte ein Textfeld.
export type TableRow = Record<string, string>;

export function parseTableValue(text: string): TableRow[] {
  try {
    const v: unknown = JSON.parse(text);
    return Array.isArray(v) ? v.filter((r): r is TableRow => !!r && typeof r === "object" && !Array.isArray(r)) : [];
  } catch {
    return [];
  }
}

/** Leere Zellen und leere Zeilen entfallen. */
export function tableValue(rows: TableRow[]): string {
  const clean = rows.map((r) => Object.fromEntries(Object.entries(r).filter(([, v]) => String(v).trim() !== ""))).filter((r) => Object.keys(r).length > 0);
  return JSON.stringify(clean);
}

export function tableEditor(columns: string[], value: string, labels: { add: string; remove: string }, onChange: (value: string) => void): HTMLElement {
  const rows = parseTableValue(value);
  const box = document.createElement("div");
  box.dataset.role = "meta-table";
  box.style.cssText = "display:flex;flex-direction:column;gap:2px;min-width:0;";
  const grid = `display:grid;grid-template-columns:repeat(${columns.length},minmax(0,1fr)) auto;gap:2px;`;
  const emit = () => onChange(tableValue(rows));
  const render = () => {
    box.replaceChildren();
    const head = document.createElement("div");
    head.style.cssText = grid + "color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);";
    for (const c of columns) head.appendChild(Object.assign(document.createElement("span"), { textContent: c }));
    box.appendChild(head);
    rows.forEach((row, i) => {
      const line = document.createElement("div");
      line.style.cssText = grid;
      for (const c of columns) {
        const input = document.createElement("input");
        input.value = String(row[c] ?? "");
        input.setAttribute("aria-label", c);
        input.style.minWidth = "0";
        input.addEventListener("input", () => {
          row[c] = input.value;
          emit();
        });
        line.appendChild(input);
      }
      const rm = document.createElement("button");
      rm.textContent = "✕";
      rm.title = labels.remove;
      rm.addEventListener("click", () => {
        rows.splice(i, 1);
        emit();
        render();
      });
      line.appendChild(rm);
      box.appendChild(line);
    });
    const add = document.createElement("button");
    add.textContent = labels.add;
    add.style.alignSelf = "flex-start";
    add.addEventListener("click", () => {
      rows.push({});
      render();
      (box.querySelectorAll("input")[(rows.length - 1) * columns.length] as HTMLInputElement | undefined)?.focus();
    });
    box.appendChild(add);
  };
  render();
  return box;
}
