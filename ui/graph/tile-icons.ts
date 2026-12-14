// Knöpfe im Kachelkopf als SVG-Pfade statt Schriftzeichen: Emoji/Symbole fehlen auf Rechnern ohne passende Schrift.

const SVG_NS = "http://www.w3.org/2000/svg";
const SIZE = 12;

// Zeichenfläche je 24 × 24, gezeichnet als Linien (stop: gefüllt).
const PATHS = {
  migrate: "M4 8h16M15 3l5 5-5 5M20 16H4M9 11l-5 5 5 5",
  tag: "M3 3h8l10 10-8 8L3 11ZM7.5 7.5h.01",
  diagnosis: "M2 12h4l3-8 5 16 3-8h5",
  alarm: "M12 3 22 21H2ZM12 10v5M12 18h.01",
  stop: "M5 5h14v14H5Z",
} as const;

export type TileIcon = keyof typeof PATHS;

/** Knopf mit rechter Kante `right`, senkrecht um `centerY` zentriert. Die ganze Fläche ist klickbar. */
export function tileIcon(name: TileIcon, right: number, centerY: number, color: string): SVGGElement {
  const g = document.createElementNS(SVG_NS, "g");
  g.setAttribute("transform", `translate(${right - SIZE} ${centerY - SIZE / 2})`);
  g.style.cursor = "pointer";

  const hit = document.createElementNS(SVG_NS, "rect");
  hit.setAttribute("x", "-2");
  hit.setAttribute("y", "-2");
  hit.setAttribute("width", String(SIZE + 4));
  hit.setAttribute("height", String(SIZE + 4));
  hit.setAttribute("fill", "transparent");

  const path = document.createElementNS(SVG_NS, "path");
  path.setAttribute("d", PATHS[name]);
  path.setAttribute("transform", `scale(${SIZE / 24})`);
  path.setAttribute("fill", name === "stop" ? color : "none");
  path.setAttribute("stroke", color);
  path.setAttribute("stroke-width", "2.2");
  path.setAttribute("stroke-linecap", "round");
  path.setAttribute("stroke-linejoin", "round");

  g.append(hit, path);
  return g;
}
