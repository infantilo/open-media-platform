// Vorschau einer Vorlage im Panel des Grafik-Nodes: zeichnet die Leinwand-Vorlagen mit derselben Laufzeit wie in der Sendung und
// den gerade eingegebenen Werten, ohne etwas einzublenden. Vorlagen mit eigenem Programm dürfen hier nicht laufen (Sicherheits-
// richtlinie der Oberfläche, `script-src 'self'`); für sie erscheint das Vorschaubild des Pakets oder ein Hinweis.
//   show(templateId, data) wählt die Vorlage, update(data) setzt neue Werte, reload() liest das Paket neu.
import { renderScene } from "./runtime.js";
import { parseScene, type Scene } from "./scene.ts";
import { assetDataUrl, type Files, parseManifest } from "./logic.ts";
import { messages } from "./messages.ts";

const L = (document.documentElement.lang || "de").startsWith("en") ? "en" : "de";
const tr = (k: string): string => (messages[L] as Record<string, string>)[k] ?? (messages.de as Record<string, string>)[k] ?? k;

const STYLE = `
:host { display: block; }
.cap { font-size: 11px; color: var(--omp-text-dim, #9aa0a6); margin-bottom: 3px; }
.vp { position: relative; width: 100%; max-width: 640px; aspect-ratio: 16 / 9; overflow: hidden; border: 1px solid var(--omp-border, #2e3338); box-sizing: border-box;
  background: repeating-conic-gradient(#2a2d31 0% 25%, #222529 0% 50%) 0 0 / 24px 24px; }
.vp img.thumb { width: 100%; height: 100%; object-fit: contain; }
.note { font-size: 11px; color: var(--omp-text-dim, #9aa0a6); }
`;

class OmpOgrafPreview extends HTMLElement {
  #root = this.attachShadow({ mode: "open" });
  #cap = document.createElement("div");
  #vp = document.createElement("div");
  #id = "";
  #data: Record<string, unknown> = {};
  #scene: Scene | null = null;
  #handle: ReturnType<typeof renderScene> | null = null;
  #ro = new ResizeObserver(() => this.#fit());

  constructor() {
    super();
    const style = document.createElement("style");
    style.textContent = STYLE;
    this.#cap.className = "cap";
    this.#vp.className = "vp";
    this.#vp.hidden = true;
    this.#root.append(style, this.#cap, this.#vp);
  }
  connectedCallback() {
    this.#ro.observe(this.#vp);
  }
  disconnectedCallback() {
    this.#ro.disconnect();
  }

  show(id: string, data: Record<string, unknown>) {
    this.#data = data;
    if (id === this.#id) return this.update(data);
    this.#id = id;
    void this.#load();
  }
  update(data: Record<string, unknown>) {
    this.#data = data;
    this.#handle?.update(data);
  }
  reload() {
    void this.#load();
  }

  async #load() {
    const id = this.#id;
    let files: Files | null = null;
    if (id) {
      try {
        let tok: string | null = null;
        try {
          tok = localStorage.getItem("omp-auth-token");
        } catch { /* ohne Speicher: ohne Anmeldung */ }
        const r = await fetch(`/api/v1/nodes/${this.getAttribute("node-id") ?? ""}/params/library.${id}`, { headers: tok ? { Authorization: `Bearer ${tok}` } : {} });
        if (r.ok) files = (await r.json()).value?.files ?? null;
      } catch { /* Node nicht erreichbar: das Panel meldet es selbst */ }
    }
    if (id !== this.#id) return; // inzwischen andere Vorlage gewählt
    this.#handle?.destroy();
    this.#handle = null;
    this.#vp.replaceChildren();
    this.#scene = files?.["scene.json"] ? parseScene(files["scene.json"]) : null;
    const scene = this.#scene;
    if (scene && files) {
      const f = files;
      this.#vp.style.aspectRatio = `${scene.width} / ${scene.height}`;
      this.#vp.hidden = false;
      this.#cap.textContent = tr("pvTitle");
      // Erster Schritt, wie nach dem Einblenden; Zonen gestrichelt (`editor`)
      this.#handle = renderScene(this.#vp, scene, this.#data, { editor: true, step: 0, scale: () => this.#scale(), resolveAsset: (n: string) => assetDataUrl(f, n) });
      return;
    }
    const thumb = files ? thumbnailOf(files) : "";
    this.#vp.hidden = !thumb;
    this.#cap.textContent = !files ? "" : thumb ? tr("pvThumb") : tr("pvNone");
    if (thumb) {
      const img = document.createElement("img");
      img.className = "thumb";
      img.alt = "";
      img.src = thumb;
      this.#vp.style.aspectRatio = "16 / 9";
      this.#vp.append(img);
    }
  }
  #scale(): number {
    return (this.#vp.clientWidth || 320) / (this.#scene?.width || 1920);
  }
  #fit() {
    if (this.#handle) this.#handle.stage.style.transform = `scale(${this.#scale()})`;
  }
}

/** Erstes Vorschaubild des Manifests (`thumbnails[].file`) als Data-URL, sonst leer. */
function thumbnailOf(files: Files): string {
  const list = (parseManifest(files) as { thumbnails?: { file?: string }[] } | null)?.thumbnails;
  const file = Array.isArray(list) ? list.find((t) => t?.file && files[t.file])?.file : undefined;
  return file ? assetDataUrl(files, file) : "";
}

if (!customElements.get("omp-ograf-preview")) customElements.define("omp-ograf-preview", OmpOgrafPreview);
