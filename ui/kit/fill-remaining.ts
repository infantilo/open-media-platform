// Gibt einem Element genau die Höhe, die im umgebenden Scrollbereich darunter noch frei ist (Kopf- und Fußzeilen der Shell
// eingerechnet): kein zweiter Rollbalken. Ohne Scrollbereich (abgeschottete Node-Oberfläche im iframe, dort richtet sich der
// Rahmen nach dem Inhalt) bleibt die Höhe aus dem CSS.

const parentOf = (e: Element): Element | null => e.parentElement ?? ((e.getRootNode() as ShadowRoot).host ?? null);

export function fillRemaining(el: HTMLElement, min = 320): void {
  requestAnimationFrame(() => {
    let scroller: Element | null = parentOf(el);
    while (scroller && !/(auto|scroll)/.test(getComputedStyle(scroller).overflowY)) scroller = parentOf(scroller);
    if (!scroller || scroller === document.documentElement || scroller === document.body) return;
    const box = scroller as HTMLElement;
    const observer = new ResizeObserver(() => fit());
    const fit = () => {
      if (!el.isConnected) return observer.disconnect();
      // Abstände unter dem Element bis einschließlich Scrollbereich.
      let below = parseFloat(getComputedStyle(box).paddingBottom) || 0;
      for (let n: Element | null = el; n && n !== box; n = parentOf(n)) {
        const s = getComputedStyle(n);
        below += parseFloat(s.marginBottom) || 0;
        if (n !== el) below += (parseFloat(s.paddingBottom) || 0) + (parseFloat(s.borderBottomWidth) || 0);
      }
      const top = el.getBoundingClientRect().top - box.getBoundingClientRect().top - box.clientTop + box.scrollTop;
      el.style.height = `${Math.max(min, Math.floor(box.clientHeight - top - below))}px`;
    };
    observer.observe(box);
    if (el.parentElement?.parentElement) observer.observe(el.parentElement.parentElement);
    fit();
  });
}
