// Vollbild-Ansicht eines Node-Bedienfelds ohne Fensterrahmen, Kopfleiste und Benutzerfeld (Kap. 142, Touch-Pult):
// Aufruf /console/<Workflow>/<Rolle>?view=desk. Die Ansicht selbst zeichnet das Node-UI (es liest `view` aus der
// Adresse bzw. dem Fragment); hier bleibt nur ein kleiner Zurück-Knopf oben links, für den das Node-UI Platz lässt.
import type { ConsoleEntry } from "./console-view.ts";
import { mountUIBundleEl } from "./ui-bundle.ts";
import { t } from "./i18n.ts";

export class DeskView extends HTMLElement {
  #url = "";
  #body = document.createElement("div");

  // Stile erst hier: ein per createElement erzeugtes Element darf im Konstruktor noch keine Attribute haben.
  connectedCallback() {
    if (this.#body.isConnected) return;
    this.style.cssText = "position:fixed;inset:0;z-index:5;background:#0b0c0d;overflow:hidden;touch-action:none;overscroll-behavior:none;";
    this.#body.style.cssText = "position:absolute;inset:0;overflow:hidden;";
    const back = document.createElement("a");
    back.dataset.role = "desk-back";
    back.href = location.pathname;
    back.textContent = "←";
    back.title = back.ariaLabel = t("desk.back");
    back.style.cssText =
      "position:absolute;left:2px;top:2px;width:40px;height:40px;display:flex;align-items:center;justify-content:center;z-index:1;" +
      "font:600 20px var(--omp-font);text-decoration:none;color:var(--omp-text);background:var(--omp-surface-raised);border:1px solid var(--omp-border);";
    this.append(this.#body, back);
  }

  async setEntries(entries: ConsoleEntry[]) {
    const entry = entries[0];
    // Nach einem Workflow-Neustart hat die Rolle eine neue Node-ID: dann neu einbinden.
    if ((entry?.uiBundleUrl ?? "") === this.#url) return;
    this.#url = entry?.uiBundleUrl ?? "";
    const holder = document.createElement("div");
    holder.style.cssText = "height:100%;";
    this.#body.replaceChildren(holder);
    if (entry && (await mountUIBundleEl(holder, entry.uiBundleUrl))) return;
    const message = document.createElement("p");
    message.style.cssText = "margin:56px 16px;color:var(--omp-error);font-family:var(--omp-font);";
    message.textContent = entry ? t("console.bundleFailed", { node: entry.nodeLabel }) : t("console.none");
    this.#body.replaceChildren(message);
  }
}

if (!customElements.get("omp-desk-view")) customElements.define("omp-desk-view", DeskView);
