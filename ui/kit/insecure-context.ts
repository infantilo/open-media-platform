// OMP wird im Netz oft über http://<Rechner>:8000 aufgerufen. Das ist für den Browser kein „sicherer Kontext“: crypto.randomUUID
// und navigator.clipboard fehlen dort (auf localhost und über HTTPS nicht). Deshalb beides nur über diese Funktionen nutzen.

/** Zufällige UUID (Version 4). */
export function randomId(): string {
  if (typeof crypto.randomUUID === "function") return crypto.randomUUID();
  const b = crypto.getRandomValues(new Uint8Array(16)); // getRandomValues gibt es auch ohne sicheren Kontext
  b[6] = (b[6] & 0x0f) | 0x40;
  b[8] = (b[8] & 0x3f) | 0x80;
  const h = Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`;
}

/** Kopiert in die Zwischenablage; false, wenn der Browser beides verweigert. */
export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    // Feld neben dem Knopf anlegen: in einem modalen Dialog wäre ein Feld an document.body nicht markierbar.
    const host = document.activeElement?.parentElement ?? document.body;
    const area = document.createElement("textarea");
    area.value = text;
    area.style.cssText = "position:fixed;opacity:0;";
    host.appendChild(area);
    area.select();
    const ok = document.execCommand("copy");
    area.remove();
    return ok;
  }
}

/** Bild in die Zwischenablage. Ohne sicheren Kontext (http) gibt es das nur als HTML-Bild: einfügbar in Mail und Office. */
export async function copyImage(png: { blob: Blob; dataUrl: string }): Promise<boolean> {
  try {
    await navigator.clipboard.write([new ClipboardItem({ "image/png": png.blob })]);
    return true;
  } catch {
    let done = false;
    const put = (ev: ClipboardEvent) => {
      ev.clipboardData?.setData("text/html", `<img src="${png.dataUrl}" alt="QR">`);
      ev.preventDefault();
      done = true;
    };
    document.addEventListener("copy", put);
    const ok = document.execCommand("copy");
    document.removeEventListener("copy", put);
    return ok && done;
  }
}
