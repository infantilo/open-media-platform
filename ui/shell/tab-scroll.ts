// Blätterknöpfe links und rechts einer waagrecht rollenden Leiste — sichtbar nur, wenn nicht alles hineinpasst.

const WIDTH = 24;

export function withScrollButtons(strip: HTMLElement, labels: { left: string; right: string }): HTMLElement {
  const wrap = document.createElement("div");
  wrap.style.cssText = "display:flex;align-items:center;gap:2px;min-width:0;";
  const button = (text: string, label: string, dir: -1 | 1) => {
    const b = document.createElement("button");
    b.type = "button";
    b.textContent = text;
    b.title = label;
    b.setAttribute("aria-label", label);
    b.setAttribute("data-role", dir < 0 ? "tabs-left" : "tabs-right");
    b.style.cssText =
      `flex:0 0 ${WIDTH}px;height:26px;padding:0;border:1px solid var(--omp-border);border-radius:0;` +
      "background:var(--omp-surface-raised);color:var(--omp-text);cursor:pointer;font-size:14px;line-height:1;";
    b.addEventListener("click", () => strip.scrollBy({ left: dir * Math.max(80, strip.clientWidth * 0.7), behavior: "smooth" }));
    return b;
  };
  const left = button("‹", labels.left, -1);
  const right = button("›", labels.right, 1);
  wrap.append(left, strip, right);

  const update = () => {
    // Mit der Breite ohne Knöpfe vergleichen, sonst schaltet die Anzeige an der Grenze hin und her.
    const own = left.hidden ? 0 : 2 * (WIDTH + 2);
    const needed = strip.scrollWidth > strip.clientWidth + own + 1;
    left.hidden = right.hidden = !needed;
    // Am Ende nur abschwächen (nicht ausblenden), damit nichts springt.
    const atStart = strip.scrollLeft <= 1;
    const atEnd = strip.scrollLeft + strip.clientWidth >= strip.scrollWidth - 1;
    for (const [b, off] of [[left, atStart], [right, atEnd]] as const) {
      b.disabled = off;
      b.style.opacity = off ? "0.35" : "1";
      b.style.display = b.hidden ? "none" : "";
    }
  };
  left.hidden = right.hidden = true;
  left.style.display = right.style.display = "none";
  strip.addEventListener("scroll", update, { passive: true });
  new ResizeObserver(update).observe(wrap);
  new ResizeObserver(update).observe(strip);
  // Reiter kommen nachträglich dazu (Admin, Module).
  new MutationObserver(update).observe(strip, { childList: true, subtree: true, characterData: true });
  return wrap;
}
