// Rückfrage beim Starten mit optionaler Kostenstelle; ohne Modul verhält sie sich wie bisher.
import { costCenterSelect } from "../kit/cost-center-select.ts";
import { confirmDialog } from "../kit/omp-confirm.ts";
import { apiFetch } from "./connection.ts";
import { buttonRow, showDialog } from "./dialog-kit.ts";
import { t } from "./i18n.ts";

/** null = abgebrochen. Ohne `message` wird ohne wählbare Nummern gar nicht gefragt. */
export async function startWithCostCenter(title: string, message: string | null, confirmLabel: string): Promise<{ costCenterId?: string } | null> {
  const sel = await costCenterSelect(apiFetch, t("kst.asAssigned"));
  if (!sel || (message === null && sel.disabled)) return message === null || (await confirmDialog(message, { confirmLabel })) ? {} : null;
  return showDialog(title, (body, done) => {
    if (message) {
      const p = document.createElement("div");
      p.style.cssText = "margin-bottom:var(--omp-space-3);";
      p.textContent = message;
      body.appendChild(p);
    }
    const label = document.createElement("label");
    label.style.cssText = "display:flex;flex-direction:column;gap:4px;font-size:12px;";
    label.append(t("kst.label"), sel);
    body.append(label, buttonRow(confirmLabel, () => done({ costCenterId: sel.value || undefined }), () => done(null)));
  });
}
