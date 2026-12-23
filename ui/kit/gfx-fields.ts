import { setRule } from "./validate.ts";
// Formular für die Felder einer Grafik-Vorlage, gebaut aus deren JSON-Schema (OGraf-Manifest `schema`): Text, Zahl, Ja/Nein,
// Auswahl, Farbe (`gddType: "color-rrggbb"`), Listen und Objekte. Der Vorlagen-Node hat dafür einen eigenen Editor
// (`nodes/omp-ograf/ui/bundle.js`, `makeEditor`) in seiner isolierten Oberfläche; dies ist die gemeinsame Fassung für Module der Shell
// (News Cut). Beide folgen demselben Schema-Vokabular. Werte leben in den Feldern selbst, `get()` liest sie.

export interface Schema {
  type?: string;
  title?: string;
  description?: string;
  default?: unknown;
  enum?: unknown[];
  enumNames?: string[];
  properties?: Record<string, Schema>;
  items?: Schema;
  minimum?: number;
  maximum?: number;
  gddType?: string;
}

export interface FieldEditor {
  el: HTMLElement;
  get(): unknown;
  set(v: unknown): void;
}

export interface FieldLabels {
  add: string;
  remove: string;
}

/** Standardwerte einer Objekt-Schema (Felder ohne Vorgabe entfallen). */
export function defaultsOf(schema: Schema | null | undefined): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const [k, p] of Object.entries(schema?.properties ?? {})) {
    if (p.default !== undefined) out[k] = p.default;
    else if (p.type === "object" && p.properties) out[k] = defaultsOf(p);
  }
  return out;
}

const INPUT = "min-width:0;box-sizing:border-box;";

function small(label: string, title: string, on: () => void): HTMLButtonElement {
  const b = document.createElement("button");
  b.type = "button";
  b.textContent = label;
  b.title = title;
  b.addEventListener("click", on);
  return b;
}

/** Baut den Editor zu `schema`. `onChange` kommt bei jeder Änderung (Eingabe, Hinzufügen, Entfernen). */
export function buildFields(schema: Schema | null | undefined, initial: unknown, onChange: () => void, labels: FieldLabels): FieldEditor {
  const sc = schema ?? {};
  const type = sc.type ?? (sc.properties ? "object" : sc.items ? "array" : "string");
  const wrap = document.createElement("div");
  wrap.style.cssText = "display:flex;flex-direction:column;gap:3px;flex:1;min-width:0;";
  const val = initial !== undefined ? initial : sc.default;

  if (Array.isArray(sc.enum) && sc.enum.length) {
    const sel = document.createElement("select");
    sc.enum.forEach((v, i) => {
      const o = document.createElement("option");
      o.value = String(v);
      o.textContent = sc.enumNames?.[i] ?? String(v);
      sel.append(o);
    });
    sel.value = String(val ?? sc.enum[0]);
    sel.style.cssText = INPUT;
    sel.addEventListener("change", onChange);
    wrap.append(sel);
    const num = type === "integer" || type === "number";
    return { el: wrap, get: () => (num ? Number(sel.value) : sel.value), set: (v) => void (sel.value = String(v ?? sc.enum![0])) };
  }
  if (type === "boolean") {
    const c = document.createElement("input");
    c.type = "checkbox";
    c.checked = !!val;
    c.addEventListener("change", onChange);
    wrap.append(c);
    return { el: wrap, get: () => c.checked, set: (v) => void (c.checked = !!v) };
  }
  if (type === "integer" || type === "number") {
    const n = document.createElement("input");
    n.type = "number";
    n.step = type === "integer" ? "1" : "any";
    if (type === "integer") setRule(n, "int");
    if (typeof sc.minimum === "number") n.min = String(sc.minimum);
    if (typeof sc.maximum === "number") n.max = String(sc.maximum);
    n.value = val === undefined || val === null ? "" : String(val);
    n.style.cssText = INPUT;
    n.addEventListener("input", onChange);
    wrap.append(n);
    return { el: wrap, get: () => (n.value === "" ? 0 : Number(n.value)), set: (v) => void (n.value = v === undefined || v === null ? "" : String(v)) };
  }
  if (type === "array") {
    const rows: { row: HTMLElement; ed: FieldEditor }[] = [];
    const list = document.createElement("div");
    list.style.cssText = "display:flex;flex-direction:column;gap:3px;";
    const add = (v: unknown) => {
      const row = document.createElement("div");
      row.style.cssText = "display:flex;gap:4px;align-items:flex-start;";
      const ed = buildFields(sc.items ?? { type: "string" }, v, onChange, labels);
      const rec = { row, ed };
      row.append(ed.el, small("✕", labels.remove, () => {
        rows.splice(rows.indexOf(rec), 1);
        row.remove();
        onChange();
      }));
      rows.push(rec);
      list.append(row);
    };
    const set = (arr: unknown) => {
      rows.length = 0;
      list.replaceChildren();
      (Array.isArray(arr) ? arr : []).forEach(add);
    };
    wrap.append(list, small(labels.add, "", () => {
      add(undefined);
      onChange();
    }));
    set(val ?? []);
    return { el: wrap, get: () => rows.map((r) => r.ed.get()), set };
  }
  if (type === "object" && sc.properties) {
    const parts: [string, FieldEditor][] = [];
    const box = document.createElement("div");
    box.style.cssText = "display:flex;flex-direction:column;gap:6px;";
    const init = (val && typeof val === "object" ? val : {}) as Record<string, unknown>;
    for (const [k, p] of Object.entries(sc.properties)) {
      const row = document.createElement("label");
      row.style.cssText = "display:flex;flex-direction:column;gap:2px;";
      const lab = document.createElement("span");
      lab.textContent = p.title ?? k;
      lab.title = p.description ?? k;
      lab.style.cssText = "font-size:var(--omp-font-size-xs);color:var(--omp-text-dim);";
      const ed = isColorProp(p, init[k]) ? colorField(p, init[k], onChange) : buildFields(p, init[k], onChange, labels);
      row.append(lab, ed.el);
      box.append(row);
      parts.push([k, ed]);
    }
    wrap.append(box);
    return { el: wrap, get: () => Object.fromEntries(parts.map(([k, ed]) => [k, ed.get()])), set: (v) => parts.forEach(([k, ed]) => ed.set(v && typeof v === "object" ? (v as Record<string, unknown>)[k] : undefined)) };
  }
  const t = document.createElement("input");
  t.type = "text";
  t.value = val === undefined || val === null ? "" : String(val);
  t.style.cssText = INPUT;
  t.addEventListener("input", onChange);
  wrap.append(t);
  return { el: wrap, get: () => t.value, set: (v) => void (t.value = v === undefined || v === null ? "" : String(v)) };
}

/** Farbwähler nur, wenn der Wert wirklich eine Farbe ist: Das Manifest „Minimal“ der EBU-Beispiele kennzeichnet ein Textfeld
 * („Hello World!“) fälschlich als `color-rrggbb`; mit Farbwähler würde `#000000` statt des Textes gespeichert. */
export function isColorProp(p: Schema, initial: unknown): boolean {
  if (p.gddType !== "color-rrggbb") return false;
  const v = initial ?? p.default;
  return v === undefined || v === null || v === "" || (typeof v === "string" && /^#[0-9a-fA-F]{6}$/.test(v));
}

function colorField(sc: Schema, initial: unknown, onChange: () => void): FieldEditor {
  const wrap = document.createElement("div");
  wrap.style.cssText = "display:flex;gap:6px;align-items:center;";
  const c = document.createElement("input");
  c.type = "color";
  const cur = (v: unknown) => (typeof v === "string" && /^#[0-9a-fA-F]{6}$/.test(v) ? v : "#000000");
  c.value = cur(initial ?? sc.default);
  c.addEventListener("input", onChange);
  wrap.append(c);
  return { el: wrap, get: () => c.value, set: (v) => void (c.value = cur(v)) };
}
