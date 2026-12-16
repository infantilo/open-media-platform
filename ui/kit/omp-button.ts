// <omp-button> — beleuchtete Hardware-Taste (ARCHITECTURE.md §22.2,
// docs/END-GOAL-FEATURES.md §3.3 "Hardware-Look ... 3D-Haptik rein per
// CSS"). Optionaler ui/kit-Baustein (§4.5: kein Framework-Zwang) — ein
// Node-UI-Bundle bindet ihn per reinem `<script type="module">`-
// Seitenimport ein (customElements ist dokumentweit, durchdringt
// Shadow-DOM-Grenzen der einzelnen Bundles) und schreibt danach einfach
// `<omp-button variant="take">Take</omp-button>` in sein eigenes
// Shadow-DOM-Template — kein Import in jedem Bundle nötig, solange
// `ui/kit` einmal von der Shell geladen wurde.
//
// `click` bubbled per Spezifikation composed durch Shadow-DOM-Grenzen —
// bestehender Aufrufcode (`el.addEventListener("click", ...)`) funktioniert
// dadurch unverändert, kein Sonder-Event nötig.

const TEMPLATE = document.createElement("template");
TEMPLATE.innerHTML = `
  <style>
    :host {
      display: inline-block;
    }
    button {
      all: unset;
      box-sizing: border-box;
      position: relative;
      display: flex;
      align-items: center;
      justify-content: center;
      gap: 6px;
      cursor: pointer;
      font-family: var(--omp-font, system-ui, sans-serif);
      font-size: var(--omp-font-size-sm, 12px);
      font-weight: 600;
      color: var(--omp-text, #e8eaed);
      /* Flache Pulttaste: matt, eckig, ohne Glanz; Zustände zeigt allein die Vollfarbe. */
      background: var(--omp-metal-mid, #2b2f34);
      border: 1px solid var(--omp-metal-dark, #1a1c1f);
      border-radius: 0;
      padding: 8px 14px;
      box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.07);
      width: 100%;
      height: 100%;
      overflow: hidden;
    }
    button:hover {
      border-color: var(--omp-text-dim, #9aa0a6);
      filter: brightness(1.15);
    }
    button:active,
    :host([pressed]) button {
      box-shadow: inset 0 2px 3px rgba(0, 0, 0, 0.55);
    }
    button:disabled {
      cursor: default;
      opacity: 0.4;
    }
    :host([variant="take"]) button {
      font-size: var(--omp-font-size-lg, 15px);
      padding: 10px 20px;
      letter-spacing: 0.04em;
      text-transform: uppercase;
    }
    :host([active][color="onair"]) button {
      background: var(--omp-onair, #e53935);
      border-color: var(--omp-onair, #e53935);
      color: #fff;
      box-shadow: none;
    }
    :host([active][color="preset"]) button {
      background: var(--omp-preset, #43a047);
      border-color: var(--omp-preset, #43a047);
      color: #fff;
      box-shadow: none;
    }
    :host([active][color="cue"]) button {
      background: var(--omp-cue, #fb8c00);
      border-color: var(--omp-cue, #fb8c00);
      color: #1a1200;
      box-shadow: none;
    }
    :host([active]:not([color])) button {
      background: var(--omp-info, #2f8cff);
      border-color: var(--omp-info, #4285f4);
      color: #fff;
    }
  </style>
  <button part="button"><slot></slot></button>
`;

export class OmpButton extends HTMLElement {
  static get observedAttributes() {
    return ["disabled"];
  }

  #button: HTMLButtonElement;

  constructor() {
    super();
    const shadow = this.attachShadow({ mode: "open" });
    shadow.append(TEMPLATE.content.cloneNode(true));
    this.#button = shadow.querySelector("button")!;
  }

  attributeChangedCallback(name: string, _old: string | null, value: string | null) {
    if (name === "disabled") {
      this.#button.disabled = value !== null;
    }
  }

  get active(): boolean {
    return this.hasAttribute("active");
  }

  set active(value: boolean) {
    this.toggleAttribute("active", value);
  }
}

if (!customElements.get("omp-button")) {
  customElements.define("omp-button", OmpButton);
}
