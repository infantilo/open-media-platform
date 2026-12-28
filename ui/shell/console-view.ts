// <omp-console-view>: rollen-gescopte Konsolen-Ansicht (ARCHITECTURE.md
// §14, UMSETZUNG.md C13) — zeigt ausschließlich das/die UI-Bundle(s) der
// dem Nutzer zugewiesenen Node-Rolle(n), kein Graph, keine anderen Nodes
// sichtbar. Technisch dieselbe Bundle-Lade-Logik wie das Engineering-
// Panel (`ui-bundle.ts`), nur vollflächig statt im Parameter-Panel.
//
// Bei genau einem Eintrag wird direkt dessen Bundle gezeigt; bei mehreren
// eine schmale Tab-Leiste nur dieser Einträge (§14: "nie ein Graph").
import { t } from "./i18n.ts";
import "./upcoming.ts";
import { mountUIBundleEl } from "./ui-bundle.ts";
import { deckSession } from "./streamdeck/session.ts";
import { pickActiveEntry } from "./console-logic.ts";
import { hasPreviewUrl, bundleOwnsPreview, mountNodePreview, type MountedPreview } from "./node-preview.ts";

export interface ConsoleEntry {
  workflowId: string;
  workflowLabel: string;
  nodeRoleId: string;
  nodeLabel: string;
  uiBundleUrl: string;
  // hostId/hostLabel (Kapitel 13 Teil 4, Nutzerfund 2026-08-13: "im
  // Regieplatz expandiert ist nicht ersichtlich, welcher Node wo
  // gehostet ist"): reine Client-Anreicherung in shell.ts#fetchConsoles
  // (Join nodeRoleId===instanceId gegen GET /api/v1/instances/hosts,
  // gleiches Muster wie ui/graph/flow-canvas.ts §13.1) — der Orchestrator
  // selbst liefert GET /api/v1/me/consoles unverändert ohne Host-Feld.
  // Fehlt (undefined), wenn die Anreicherung fehlschlug (z. B. Rolle
  // gerade lokal ohne Host-Agent) oder noch nicht gelaufen ist.
  hostId?: string;
  hostLabel?: string;
}

async function isAudioMixer(uiBundleUrl: string): Promise<boolean> {
  try {
    const res = await fetch(`${uiBundleUrl}/ui/manifest.json`);
    return res.ok && ((await res.json()) as { tag?: string }).tag === "omp-audio-mixer-panel";
  } catch {
    return false;
  }
}

export class ConsoleView extends HTMLElement {
  #entries: ConsoleEntry[] = [];

  disconnectedCallback() {
    for (const e of this.#entries) deckSession.unregisterTab(e.nodeRoleId);
  }
  #activeNodeRoleId: string | null = null;
  #tabs!: HTMLDivElement;
  #panel!: HTMLDivElement;
  #previewHandle?: MountedPreview;

  connectedCallback() {
    // Nutzerauftrag 2026-09-02 ("Console nach demselben Muster"): eigene
    // Farben durch Design-Tokens ersetzt — die "beleuchtete Hardware-
    // Taste" der eigentlichen Operator-UI-Bundles bleibt davon
    // unberührt (design-tokens.css-Doku, bewusst getrennt gehalten),
    // hier geht es nur um die SCHALE (Tab-Leiste/Hintergrund) dieser
    // View selbst.
    this.style.cssText =
      "display:flex;flex-direction:column;width:100%;height:100%;" +
      "background:var(--omp-bg);color:var(--omp-text);font-family:var(--omp-font);";

    this.#tabs = document.createElement("div");
    this.#tabs.style.cssText =
      "display:flex;gap:var(--omp-space-1);padding:6px;border-bottom:1px solid var(--omp-border);flex-shrink:0;";

    this.#panel = document.createElement("div");
    this.#panel.style.cssText = "flex:1;min-height:0;overflow:auto;padding:12px;display:flex;flex-direction:column;gap:12px;";

    this.style.position = "relative";
    this.append(this.#tabs, this.#panel);
    deckSession.focusRequest = (id) => {
      if (id !== null && id !== this.#activeNodeRoleId && this.#entries.some((e) => e.nodeRoleId === id)) void this.#activate(id);
    };
  }

  // Setzt die Konsolen-Liste dieses Nutzers (aus /api/v1/me/consoles) und
  // wählt — falls noch keine Auswahl besteht oder die bisherige Auswahl
  // weggefallen ist — einen Eintrag zum Anzeigen. Aufrufbar auch
  // wiederholt mit einer frisch aufgelösten Liste (§7.6, Kapitel-10-
  // Ergänzung 2026-07-17: "Operator-UI muss der Übernahme unmerklich
  // folgen") — shell.ts pollt/lauscht dafür live, s. dort.
  async setEntries(entries: ConsoleEntry[], preselectNodeRoleId?: string) {
    const previousUrl = this.#activeNodeRoleId
      ? this.#entries.find((e) => e.nodeRoleId === this.#activeNodeRoleId)?.uiBundleUrl
      : undefined;

    this.#entries = entries;
    this.#renderTabs();

    if (entries.length === 0) {
      this.#activeNodeRoleId = null;
      this.#previewHandle?.dispose();
      this.#previewHandle = undefined;
      this.#panel.replaceChildren();
      const p = document.createElement("p");
      p.className = "omp-empty";
      p.textContent = t("console.none");
      this.#panel.append(p, document.createElement("omp-upcoming-start"));
      return;
    }

    const toActivate = pickActiveEntry(entries, this.#activeNodeRoleId, previousUrl, preselectNodeRoleId);
    if (toActivate) await this.#activate(toActivate);
  }

  #renderTabs() {
    this.#tabs.replaceChildren();
    this.#tabs.style.display = this.#entries.length > 1 ? "flex" : "none";
    for (const entry of this.#entries) {
      const tab = document.createElement("button");
      tab.textContent = entry.hostLabel ? `${entry.nodeLabel} · ${entry.hostLabel}` : entry.nodeLabel;
      // Gleiche Formel wie app-shell.ts' TAB_BUTTON_BASE/#styleTabButton
      // und admin-view.ts' SUB_TAB_BUTTON_BASE (bewusste kleine
      // Dopplung, gleiches Prinzip wie dort — kein gemeinsames Modul
      // zwischen unabhängigen View-Dateien in diesem Projekt).
      const isActive = entry.nodeRoleId === this.#activeNodeRoleId;
      tab.style.cssText =
        "border:1px solid transparent;border-radius:0;" +
        "padding:6px 12px;font-size:var(--omp-font-size-sm);font-family:var(--omp-font);cursor:pointer;" +
        (isActive
          ? "background:var(--omp-surface-raised);color:var(--omp-text);border-color:var(--omp-border);"
          : "background:transparent;color:var(--omp-text-dim);");
      tab.addEventListener("click", () => this.#activate(entry.nodeRoleId));
      this.#tabs.appendChild(tab);
    }
  }

  async #activate(nodeRoleId: string) {
    this.#activeNodeRoleId = nodeRoleId;
    this.#renderTabs();
    this.#previewHandle?.dispose();
    this.#previewHandle = undefined;
    const entry = this.#entries.find((e) => e.nodeRoleId === nodeRoleId);
    this.#panel.replaceChildren();
    if (!entry) return;

    // Kurzer Platzhalter statt einer leeren Fläche während des
    // await mountUIBundle() unten — v. a. bei einem durch §7.6 neu
    // ausgelösten Remount (Rolle jetzt auf anderer Node-ID) macht das
    // sichtbar, dass gerade übernommen wird, statt kommentarlos zu
    // flackern.
    const loading = document.createElement("p");
    loading.textContent = t("console.loading");
    loading.style.cssText = "color:var(--omp-text-dim);";
    this.#panel.appendChild(loading);

    // Live-Vorschau (previewUrl-Stream) ÜBER dem UI-Bundle, sofern der
    // Node einen previewUrl-Parameter hat — Nutzerfund 2026-08-25: ein
    // reiner Operator sah bisher nur das node-eigene Bundle (z. B. beim
    // Multiviewer nur dessen PIP-Layout-Editor), nie das Video selbst.
    // Ausnahme (Nutzerfund 2026-09-28, `ownsPreview`-Manifestfeld): Nodes
    // wie omp-viewer/omp-scope zeigen ihr previewUrl-Bild bereits selbst
    // groß als eigentlichen Bundle-Inhalt — der Aufsatz hier würde es nur
    // sinnlos doppeln (ein reiner Operator sah dann zusätzlich zum echten
    // PGM-Bild eine kleine, redundante zweite Kachel; ein Admin über den
    // Engineering-Flow-Editor nie, weil der eine andere Vorschau-Kachel-
    // Logik nutzt — s. `node-preview.ts#bundleOwnsPreview`-Doku).
    const [showsPreview, ownsPreview] = await Promise.all([
      hasPreviewUrl(entry.uiBundleUrl),
      bundleOwnsPreview(entry.uiBundleUrl),
    ]);
    if (this.#activeNodeRoleId !== nodeRoleId) return; // zwischenzeitlich weitergeklickt
    this.#panel.replaceChildren();

    if (showsPreview && !ownsPreview) {
      this.#previewHandle = mountNodePreview(entry.uiBundleUrl);
      this.#panel.appendChild(this.#previewHandle.element);
    }

    const bundleContainer = document.createElement("div");
    bundleContainer.style.cssText = "flex:1;min-height:0;";
    this.#panel.appendChild(bundleContainer);

    const mountedEl = await mountUIBundleEl(bundleContainer, entry.uiBundleUrl);
    // Stream Deck: nur der aktive Node ist eingebunden → ein Tab; frühere abmelden.
    for (const e of this.#entries) if (e.nodeRoleId !== entry.nodeRoleId) deckSession.unregisterTab(e.nodeRoleId);
    if (mountedEl) deckSession.registerTab(entry.nodeRoleId, entry.nodeLabel, mountedEl, entry.uiBundleUrl.split("/").pop() ?? "");
    else deckSession.unregisterTab(entry.nodeRoleId);
    // Touch-Pult (Kap. 142): beim Audiomischer ein Link auf die Vollbild-Ansicht (Adresse zum Speichern am Tablet).
    if (mountedEl && (mountedEl.localName === "omp-audio-mixer-panel" || mountedEl.localName === "iframe") && (await isAudioMixer(entry.uiBundleUrl))) {
      const desk = document.createElement("a");
      desk.dataset.role = "open-desk";
      desk.href = `/console/${encodeURIComponent(entry.workflowId)}/${encodeURIComponent(entry.nodeRoleId)}?view=desk`;
      desk.textContent = t("desk.open");
      desk.style.cssText =
        "align-self:flex-start;margin:0 0 4px;padding:4px 12px;text-decoration:none;font-size:var(--omp-font-size-sm);font-family:var(--omp-font);" +
        "color:var(--omp-text);border:1px solid var(--omp-border);background:var(--omp-surface-raised);";
      this.#panel.insertBefore(desk, bundleContainer);
    }
    const mounted = mountedEl !== null;
    if (!mounted) {
      bundleContainer.replaceChildren();
      const p = document.createElement("p");
      p.style.cssText = "color:var(--omp-error);";
      p.textContent = t("console.bundleFailed", { node: entry.nodeLabel });
      bundleContainer.appendChild(p);
    }
  }
}

if (!customElements.get("omp-console-view")) {
  customElements.define("omp-console-view", ConsoleView);
}
