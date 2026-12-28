// <omp-toast> + showToast() — Ersatz für alert() bei Fehlermeldungen/
// Statushinweisen (S10, docs/berichte/REVIEW-2026-07-17-SKALIERUNG-24-7.md):
// Stil 1:1 aus dem bisherigen `#showToast()` in `ui/graph/flow-canvas.ts`
// extrahiert (fixed unten mittig, Fehlerfarbe, 4s Auto-Dismiss), hier als
// wiederverwendbarer ui/kit-Baustein statt einer pro-View duplizierten
// Methode. flow-canvas.ts selbst bleibt unverändert (kein Teil dieses
// Schritts, s. docs/decisions.md) — nur workflows-view.ts/admin-view.ts
// (die bisher `alert()` nutzten) wechseln auf `showToast()`.
//
// Kein Framework/State-Management: `showToast()` erzeugt bei jedem Aufruf
// ein neues `<omp-toast>`-Element, hängt es an `host` (Default
// `document.body`) und entfernt es nach `durationMs` selbst wieder — der
// Aufrufer muss sich um nichts kümmern (kein manuelles Cleanup, kein
// gehaltenes Element-Handle).
const TEMPLATE = document.createElement("template");
TEMPLATE.innerHTML = `
  <style>
    /* Die Lage bestimmt der gemeinsame Stapel (s. showToast), nicht der einzelne Toast. */
    :host {
      display: block;
      pointer-events: auto;
    }
    div {
      background: var(--omp-error, #e53935);
      color: #fff;
      padding: var(--omp-space-2, 8px) var(--omp-space-4, 16px);
      border-radius: 0;
      font-family: var(--omp-font, system-ui, sans-serif);
      font-size: var(--omp-font-size-md, 14px);
      opacity: 0.95;
      white-space: pre-wrap;
      max-width: 60vw;
    }
    button {
      margin-left: 12px;
      border: 1px solid rgba(255,255,255,.6);
      border-radius: 0;
      background: transparent;
      color: inherit;
      font: inherit;
      cursor: pointer;
    }
    button[hidden] {
      display: none;
    }
    :host([variant="info"]) div {
      background: var(--omp-info, #4285f4);
    }
  </style>
  <div part="message"><slot></slot><button type="button" part="close" aria-label="×" hidden>×</button></div>
`;

const DEFAULT_DURATION_MS = 4000;

export class OmpToast extends HTMLElement {
  constructor() {
    super();
    const shadow = this.attachShadow({ mode: "open" });
    shadow.append(TEMPLATE.content.cloneNode(true));
    const close = shadow.querySelector("button") as HTMLButtonElement;
    close.addEventListener("click", () => this.remove());
  }

  connectedCallback() {
    (this.shadowRoot!.querySelector("button") as HTMLButtonElement).hidden = !this.hasAttribute("sticky");
  }
}

if (!customElements.get("omp-toast")) {
  customElements.define("omp-toast", OmpToast);
}

export interface ShowToastOptions {
  /** "error" (Default, rot) oder "info" (blau) — s. flow-canvas.ts-Vorbild, das nur den Fehlerfall kannte. */
  variant?: "error" | "info";
  /** Wohin gehängt wird — Default document.body (view-unabhängig, immer sichtbar). */
  host?: ParentNode;
  durationMs?: number;
  /** Bleibt stehen, bis die Meldung geschlossen wird (für Fehler, die niemand verpassen darf). */
  sticky?: boolean;
}

/** Höchstens so viele stehenbleibende Meldungen; die älteste weicht. */
const MAX_STICKY = 5;

/** Ein Stapel je Ziel: Meldungen liegen untereinander statt übereinander. z-index: über Vollbild-Overlays (2000), unter omp-confirm (3000). */
function stack(host: ParentNode): HTMLElement {
  let box = host.querySelector(":scope > [data-role=toast-stack]") as HTMLElement | null;
  if (!box) {
    box = document.createElement("div");
    box.setAttribute("data-role", "toast-stack");
    box.style.cssText = "position:fixed;bottom:16px;left:50%;transform:translateX(-50%);z-index:2500;display:flex;flex-direction:column;align-items:center;gap:6px;pointer-events:none";
    host.appendChild(box);
  }
  return box;
}

let enhancer: ((message: string) => string | undefined) | undefined;

/** Die Shell hängt hier die Fehlercode-Zuordnung ein: Fehler-Toasts bekommen „(OMP-nnnn)“ angehängt (UMSETZUNG.md Kap. 72.8). */
export function setToastEnhancer(fn: ((message: string) => string | undefined) | undefined): void {
  enhancer = fn;
}

export function showToast(message: string, opts: ShowToastOptions = {}): void {
  const toast = document.createElement("omp-toast");
  toast.setAttribute("data-role", "toast");
  const code = (opts.variant ?? "error") === "error" ? enhancer?.(message) : undefined;
  toast.textContent = code && !message.includes(code) ? `${message} (${code})` : message;
  if (opts.variant) toast.setAttribute("variant", opts.variant);
  const box = stack(opts.host ?? document.body);
  if (opts.sticky) {
    toast.setAttribute("sticky", "");
    // dieselbe Meldung nicht mehrfach stehen lassen
    const same = [...box.querySelectorAll("omp-toast[sticky]")];
    for (const old of same) if (old.textContent === toast.textContent) old.remove();
    const rest = [...box.querySelectorAll("omp-toast[sticky]")];
    if (rest.length >= MAX_STICKY) rest[0].remove();
    box.appendChild(toast);
    return;
  }
  box.appendChild(toast);
  setTimeout(() => toast.remove(), opts.durationMs ?? DEFAULT_DURATION_MS);
}
