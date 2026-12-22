// Dialog „Ordner“: ordnet Workflows Ordnern zu (neuer Name = neuer Ordner, leeres Feld = kein Ordner). Speichern ausdrücklich.

import { t } from "../shell/i18n.ts";

export interface FolderDialogRow {
  id: string;
  name: string;
  folder: string;
}

function el<K extends keyof HTMLElementTagNameMap>(tag: K, css = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (css) e.style.cssText = css;
  if (text) e.textContent = text;
  return e;
}

/** Liefert nur die geänderten Zuordnungen (ID → Ordner, "" = keiner) oder null bei Abbruch. */
export function openFolderDialog(rows: FolderDialogRow[], folders: string[], byCategory = false): Promise<Record<string, string> | null> {
  return new Promise((resolve) => {
    const overlay = el(
      "div",
      "position:fixed;inset:0;background:rgba(0,0,0,.55);z-index:1000;display:flex;align-items:center;justify-content:center;",
    );
    overlay.setAttribute("data-role", "folder-dialog");
    const box = el(
      "div",
      "background:var(--omp-bg);color:var(--omp-text);border:1px solid var(--omp-info);border-radius:0;padding:14px 16px;" +
        "width:min(560px,94vw);max-height:86vh;overflow:auto;font-size:13px;",
    );
    overlay.append(box);

    const close = (value: Record<string, string> | null) => {
      document.removeEventListener("keydown", onKey);
      overlay.remove();
      resolve(value);
    };
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === "Escape") close(null);
    };

    const list = el("datalist");
    list.id = "omp-folder-names";
    for (const name of folders) list.append(new Option(name, name));
    box.append(
      list,
      el("h2", "margin:0 0 4px;font-size:15px;", t(byCategory ? "category.assignTitle" : "folder.dialogTitle")),
      el("div", "font-size:11px;margin-bottom:10px;color:var(--omp-text-dim);", t(byCategory ? "category.assignHint" : "folder.dialogHint")),
    );

    const inputs: [FolderDialogRow, HTMLInputElement][] = [];
    for (const row of [...rows].sort((a, b) => a.name.localeCompare(b.name))) {
      const line = el("label", "display:flex;gap:10px;align-items:center;margin:4px 0;");
      const input = el("input", "font:inherit;padding:2px 4px;width:220px;box-sizing:border-box;");
      input.type = "text";
      input.maxLength = 60;
      input.value = row.folder;
      input.placeholder = t(byCategory ? "category.none" : "folder.none");
      input.setAttribute("list", list.id);
      input.setAttribute("data-workflow-id", row.id);
      line.append(el("span", "flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;", row.name), input);
      box.append(line);
      inputs.push([row, input]);
    }

    const actions = el("div", "display:flex;justify-content:flex-end;gap:8px;margin-top:12px;");
    const cancel = el("button", "cursor:pointer;font:inherit;", t("kit.cancel"));
    cancel.type = "button";
    cancel.addEventListener("click", () => close(null));
    const save = el("button", "cursor:pointer;font:inherit;", t("folder.save"));
    save.type = "button";
    save.className = "omp-btn-primary";
    save.setAttribute("data-role", "folder-dialog-save");
    save.addEventListener("click", () => {
      close(Object.fromEntries(inputs.filter(([r, i]) => i.value.trim() !== r.folder).map(([r, i]) => [r.id, i.value.trim()])));
    });
    actions.append(cancel, save);
    box.append(actions);

    document.addEventListener("keydown", onKey);
    document.body.append(overlay);
    inputs[0]?.[1].focus();
  });
}
