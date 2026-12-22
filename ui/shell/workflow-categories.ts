// Workflow-Kategorien: Bezeichnungen, Laden, Speichern und der Pflege-Dialog (Workflows-Ansicht und Flow-Editor).

import { apiFetch } from "./connection.ts";
import { t } from "./i18n.ts";
import { type CategoryPlan, type CategoryRow, planCategoryChange } from "./workflow-categories-logic.ts";

// Die mitgelieferten Werte haben übersetzte Namen; alle anderen heißen, wie sie eingegeben wurden.
const BUILTIN: Record<string, Parameters<typeof t>[0]> = {
  regieplatz: "wf.dd4edc",
  input: "wf.324118",
  output: "wf.29c2c0",
  audio: "wf.b22f04",
  video: "wf.34e2d1",
  graphics: "wf.e64b29",
  data: "wf.81c1cc",
  control: "wf.9090e4",
};

export function categoryLabel(value: string): string {
  return BUILTIN[value] ? t(BUILTIN[value]) : value;
}

export async function fetchCategories(): Promise<string[]> {
  try {
    const res = await apiFetch("/api/v1/workflow-categories");
    return res.ok ? ((await res.json()) as { categories: string[] }).categories : [];
  } catch {
    return [];
  }
}

/** Wirft bei Ablehnung mit der Meldung des Servers. */
export async function saveCategories(change: Partial<CategoryPlan> & { assignments?: Record<string, string> }): Promise<void> {
  const res = await apiFetch("/api/v1/workflow-categories", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(change),
  });
  if (!res.ok) throw new Error(`${res.status} ${await res.text()}`);
}

function el<K extends keyof HTMLElementTagNameMap>(tag: K, css = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (css) e.style.cssText = css;
  if (text) e.textContent = text;
  return e;
}

/** `count` = Workflows je Kategorie. Liefert die Änderung oder null bei Abbruch. */
export function openCategoryDialog(categories: string[], count: (value: string) => number): Promise<CategoryPlan | null> {
  return new Promise((resolve) => {
    const overlay = el(
      "div",
      "position:fixed;inset:0;background:rgba(0,0,0,.55);z-index:1000;display:flex;align-items:center;justify-content:center;",
    );
    overlay.setAttribute("data-role", "category-dialog");
    const box = el(
      "div",
      "background:var(--omp-bg);color:var(--omp-text);border:1px solid var(--omp-info);border-radius:0;padding:14px 16px;" +
        "width:min(520px,94vw);max-height:86vh;overflow:auto;font-size:13px;",
    );
    overlay.append(box);
    const close = (value: CategoryPlan | null) => {
      document.removeEventListener("keydown", onKey);
      overlay.remove();
      resolve(value);
    };
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === "Escape") close(null);
    };

    const rows: { value: string; input: HTMLInputElement; removed: boolean }[] = [];
    const list = el("div");
    const addRow = (value: string) => {
      const line = el("div", "display:flex;gap:8px;align-items:center;margin:4px 0;");
      const input = el("input", "font:inherit;padding:2px 4px;flex:1;box-sizing:border-box;");
      input.type = "text";
      input.maxLength = 60;
      input.value = value ? categoryLabel(value) : "";
      input.placeholder = t("category.newPlaceholder");
      input.setAttribute("data-category", value);
      const row = { value, input, removed: false };
      const del = el("button", "cursor:pointer;font:inherit;", "×");
      del.type = "button";
      del.title = t("category.remove");
      del.addEventListener("click", () => {
        row.removed = true;
        line.remove();
      });
      line.append(input, el("span", "width:90px;font-size:11px;color:var(--omp-text-dim);", value ? t("folder.count", { p0: count(value) }) : ""), del);
      list.append(line);
      rows.push(row);
      return input;
    };
    for (const c of categories) addRow(c);

    const add = el("button", "cursor:pointer;font:inherit;margin-top:4px;", t("category.add"));
    add.type = "button";
    add.setAttribute("data-role", "category-add");
    add.addEventListener("click", () => addRow("").focus());

    const actions = el("div", "display:flex;justify-content:flex-end;gap:8px;margin-top:12px;");
    const cancel = el("button", "cursor:pointer;font:inherit;", t("kit.cancel"));
    cancel.type = "button";
    cancel.addEventListener("click", () => close(null));
    const save = el("button", "cursor:pointer;font:inherit;", t("folder.save"));
    save.type = "button";
    save.className = "omp-btn-primary";
    save.setAttribute("data-role", "category-dialog-save");
    save.addEventListener("click", () => {
      const out: CategoryRow[] = rows.map((r) => {
        const typed = r.input.value.trim();
        // Unverändert angezeigter Name eines mitgelieferten Werts bleibt dieser Wert.
        const next = r.removed ? "" : r.value && typed === categoryLabel(r.value) ? r.value : typed;
        return { value: r.value, next };
      });
      close(planCategoryChange(out));
    });
    actions.append(cancel, save);
    box.append(
      el("h2", "margin:0 0 4px;font-size:15px;", t("category.title")),
      el("div", "font-size:11px;margin-bottom:10px;color:var(--omp-text-dim);", t("category.hint")),
      list,
      add,
      actions,
    );
    document.addEventListener("keydown", onKey);
    document.body.append(overlay);
    cancel.focus();
  });
}
