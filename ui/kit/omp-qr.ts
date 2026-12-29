// <omp-qr-dialog qr-src="…/invites/qr?data=…" link="…"> — QR-Code groß zum Abscannen, als Bild oder Link kopieren, als
// Datei speichern. Node-Oberflächen erzeugen das Element nur (wie <omp-confirm>), registriert wird es von der Shell.
import { t } from "../shell/i18n.ts";
import { copyImage, copyText } from "./insecure-context.ts";

const PIXELS = 1024;

/** Das SVG des Gateways hat nur eine viewBox: mit fester Größe auf eine Zeichenfläche, als PNG zurück. */
async function toPng(src: string): Promise<{ blob: Blob; dataUrl: string }> {
  const res = await fetch(src);
  if (!res.ok) throw new Error(String(res.status));
  const svg = (await res.text()).replace("<svg ", `<svg width="${PIXELS}" height="${PIXELS}" `);
  const img = new Image();
  const url = URL.createObjectURL(new Blob([svg], { type: "image/svg+xml" }));
  try {
    img.src = url;
    await img.decode();
    const canvas = document.createElement("canvas");
    canvas.width = canvas.height = PIXELS;
    canvas.getContext("2d")!.drawImage(img, 0, 0, PIXELS, PIXELS);
    const blob = await new Promise<Blob | null>((ok) => canvas.toBlob(ok, "image/png"));
    if (!blob) throw new Error("png");
    return { blob, dataUrl: canvas.toDataURL("image/png") };
  } finally {
    URL.revokeObjectURL(url);
  }
}

export class OmpQrDialog extends HTMLElement {
  #png?: { blob: Blob; dataUrl: string };

  connectedCallback() {
    const src = this.getAttribute("qr-src") ?? "";
    const link = this.getAttribute("link") ?? "";
    const root = this.shadowRoot ?? this.attachShadow({ mode: "open" });
    root.innerHTML = `<style>
      :host { position:fixed; inset:0; z-index:3000; display:flex; align-items:center; justify-content:center;
        background:rgba(0,0,0,.7); font-family:var(--omp-font,system-ui,sans-serif); font-size:13px; }
      .box { background:var(--omp-surface,#24272b); color:var(--omp-text,#e8eaed); border:1px solid var(--omp-border,#3a3f45);
        padding:16px; display:flex; flex-direction:column; gap:10px; align-items:center; max-height:96vh; box-sizing:border-box; }
      img { width:min(80vmin,560px); height:min(80vmin,560px); max-height:calc(96vh - 110px); object-fit:contain; background:#fff; display:block; }
      .row { display:flex; gap:8px; flex-wrap:wrap; justify-content:center; }
      button, a { font:inherit; color:inherit; background:var(--omp-surface-raised,#2f3339); border:1px solid var(--omp-border,#3a3f45);
        padding:6px 14px; cursor:pointer; text-decoration:none; }
      .status { min-height:1.2em; color:var(--omp-text-dim,#9aa0a6); max-width:min(80vmin,560px); overflow-wrap:anywhere; user-select:all; }
    </style>
    <div class="box" role="dialog" aria-label="QR"><img alt="QR"><div class="row">
      <button data-a="image" type="button" disabled></button><button data-a="link" type="button"></button>
      <a data-a="save" hidden></a><button data-a="close" type="button"></button></div><div class="status" role="status"></div></div>`;
    const $ = <T extends HTMLElement>(a: string) => root.querySelector<T>(`[data-a=${a}]`)!;
    const status = root.querySelector<HTMLElement>(".status")!;
    const [image, linkBtn, save, close] = [$<HTMLButtonElement>("image"), $("link"), $<HTMLAnchorElement>("save"), $("close")];
    image.textContent = t("kit.qr.copyImage");
    linkBtn.textContent = t("kit.qr.copyLink");
    save.textContent = t("kit.qr.save");
    close.textContent = t("kit.close");
    root.querySelector("img")!.src = src;
    this.addEventListener("click", (ev) => {
      if (ev.composedPath()[0] === this) this.remove();
    });
    close.addEventListener("click", () => this.remove());
    linkBtn.addEventListener("click", async () => {
      status.textContent = await copyText(link) ? t("kit.qr.linkCopied") : t("kit.qr.copyFailed", { p0: link });
    });
    image.addEventListener("click", async () => {
      status.textContent = this.#png && await copyImage(this.#png) ? t("kit.qr.imageCopied") : t("kit.qr.imageFailed");
    });
    // Vorab umwandeln: das Kopieren muss ohne Warten auf den Klick folgen.
    toPng(src).then((png) => {
      this.#png = png;
      image.disabled = false;
      save.href = png.dataUrl;
      save.download = "qr-code.png";
      save.hidden = false;
    }).catch(() => status.textContent = t("kit.qr.imageFailed"));
    document.addEventListener("keydown", this.#onKey);
    close.focus();
  }

  disconnectedCallback() {
    document.removeEventListener("keydown", this.#onKey);
  }

  #onKey = (ev: KeyboardEvent) => {
    if (ev.key === "Escape") this.remove();
  };
}

if (!customElements.get("omp-qr-dialog")) customElements.define("omp-qr-dialog", OmpQrDialog);

export function showQr(qrSrc: string, link: string): void {
  const el = document.createElement("omp-qr-dialog");
  el.setAttribute("qr-src", qrSrc);
  el.setAttribute("link", link);
  document.body.appendChild(el);
}
