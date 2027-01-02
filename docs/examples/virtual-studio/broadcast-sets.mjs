// Erzeugt vier weitere Sets für den Node „Virtual Studio“: Nachrichten, Talk, Wahl/Debatte, Kultur.
// Alles ist selbst gezeichnet (keine Fotos, keine Logos). Aufruf aus dem Projektordner:
//   deno run -A docs/examples/virtual-studio/broadcast-sets.mjs data/media/studio
// Gezeichnet wird in Koordinaten des sichtbaren Bilds (1920×1080); ringsum liegen 10 % Rand für die Kamerafahrt
// (Studio-Einstellung „scene.margin“ = 20 %). Grüne Flächen sind für „Monitorflächen → Grün“ gedacht.
const OUT = Deno.args[0] || "data/media/studio";
const [W, H, MX, MY] = [1920, 1080, 192, 108];
const [X0, Y0, XW, YH] = [-MX, -MY, W + 2 * MX, H + 2 * MY];
const GREEN = "#00d40a";

let seed = 11;
const rnd = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
const R = (x, y, w, h, fill, extra = "") => `<rect x="${x}" y="${y}" width="${w}" height="${h}" fill="${fill}" ${extra}/>`;
const P = (d, fill, extra = "") => `<path d="${d}" fill="${fill}" ${extra}/>`;
const E = (cx, cy, rx, ry, fill, extra = "") => `<ellipse cx="${cx}" cy="${cy}" rx="${rx}" ry="${ry}" fill="${fill}" ${extra}/>`;
const grad = (id, stops, x2 = 0, y2 = 1) =>
  `<linearGradient id="${id}" x1="0" y1="0" x2="${x2}" y2="${y2}">${stops.map(([o, c, a = 1]) => `<stop offset="${o}" stop-color="${c}" stop-opacity="${a}"/>`).join("")}</linearGradient>`;
const glow = (id, c, a) => `<radialGradient id="${id}"><stop offset="0" stop-color="${c}" stop-opacity="${a}"/><stop offset="1" stop-color="${c}" stop-opacity="0"/></radialGradient>`;
const blur = (id, s) => `<filter id="${id}" x="-50%" y="-50%" width="200%" height="200%"><feGaussianBlur stdDeviation="${s}"/></filter>`;
const svg = (defs, body) =>
  `<svg xmlns="http://www.w3.org/2000/svg" width="${XW}" height="${YH}" viewBox="${X0} ${Y0} ${XW} ${YH}"><defs>${defs}</defs>${body}</svg>`;

// Monitor mit dunklem Rahmen und Schein; die Fläche selbst ist einfarbig grün.
const monitor = (x, y, w, h, halo) =>
  R(x - 30, y - 26, w + 60, h + 52, halo, `filter="url(#b20)" opacity="0.55"`) + R(x - 14, y - 14, w + 28, h + 28, "#0a0c10") +
  R(x - 14, y - 14, w + 28, 2, "#6b7484") + R(x, y, w, h, GREEN);

// Gebogene Bodenfläche mit Kantenlicht und Spiegelstreifen.
function floor(top, fill, edgeColor) {
  const edge = `M${X0} ${top + 60} C300 ${top - 14} 1620 ${top - 14} ${X0 + XW} ${top + 60}`;
  let s = P(`${edge} V${Y0 + YH} H${X0}Z`, fill);
  s += P(edge, "none", `stroke="${edgeColor}" stroke-width="22" opacity="0.7" filter="url(#b8)"`) + P(edge, "none", `stroke="#f4f7ff" stroke-width="4" opacity="0.8"`);
  for (let i = 0; i < 60; i++) s += R(X0 + rnd() * XW, top + 30 + rnd() * (Y0 + YH - top - 30), 40 + rnd() * 260, 1 + rnd() * 2, "#fff", `opacity="${0.02 + rnd() * 0.06}"`);
  return s;
}

// Stadtsilhouette mit Fenstern zwischen x und x+w, Unterkante base.
function skyline(x, w, base, maxH, body, light, share) {
  let s = "", cx = x;
  while (cx < x + w) {
    const bw = Math.min(36 + rnd() * 70, x + w - cx), bh = maxH * (0.3 + rnd() * 0.7);
    s += R(cx, base - bh, bw, bh, body);
    for (let fy = base - bh + 10; fy < base - 8; fy += 16)
      for (let fx = cx + 6; fx < cx + bw - 8; fx += 13) if (rnd() < share) s += R(fx, fy, 5, 7, light, `opacity="${0.5 + rnd() * 0.5}"`);
    cx += bw + 3;
  }
  return s;
}

// ───────────────────────── Nachrichten ─────────────────────────
function newsBack() {
  const defs = grad("wall", [[0, "#07142e"], [0.55, "#123a72"], [1, "#0a1c3d"]]) + grad("rib", [[0, "#3d7fd6", 0], [0.5, "#6db1ff", 0.5], [1, "#3d7fd6", 0]], 1, 0) +
    grad("floor", [[0, "#2a4470"], [0.4, "#111d35"], [1, "#070b15"]]) + glow("cool", "#7fc0ff", 0.4) + blur("b8", 8) + blur("b20", 20);
  let s = R(X0, Y0, XW, YH, "url(#wall)") + E(960, 330, 1150, 520, "url(#cool)");
  for (let x = -180; x < 2100; x += 96) s += R(x, -40, 30, 830, "url(#rib)", `opacity="0.35"`);
  // Punktraster wie eine abstrahierte Weltkarte
  for (let y = 60; y < 700; y += 22) for (let x = -160; x < 2080; x += 22)
    if (Math.sin(x / 150) + Math.cos(y / 90) + Math.sin((x + y) / 210) > 1.15) s += E(x, y, 3, 3, "#9fd0ff", `opacity="0.28"`);
  s += R(X0, Y0, XW, 130, "#050a15") + R(X0, 22, XW, 6, "#d5262f") + R(X0, 30, XW, 2, "#fff", `opacity="0.5"`);
  s += monitor(110, 130, 690, 388, "#4aa0ff") + monitor(1330, 170, 480, 270, "#4aa0ff");
  s += R(X0, 700, XW, 14, "#d5262f") + R(X0, 714, XW, 120, "#0b1830") + R(X0, 760, XW, 4, "#6db1ff", `opacity="0.7"`);
  s += floor(800, "url(#floor)", "#3d9bff");
  return svg(defs, s);
}

function newsDesk() {
  const defs = grad("body", [[0, "#1d3f73"], [1, "#081428"]]) + grad("top", [[0, "#f1f5fb"], [1, "#9aa9bf"]]) + blur("b8", 8);
  let s = E(960, 1120, 1000, 80, "#000", `opacity="0.5" filter="url(#b8)"`);
  s += P("M180 942 C520 900 1400 900 1740 942 L1660 1200 H260Z", "url(#body)");
  s += P("M140 925 C500 878 1420 878 1780 925 L1760 958 C1410 915 510 915 160 958Z", "url(#top)");
  s += P("M195 985 C530 946 1390 946 1725 985", "none", `stroke="#d5262f" stroke-width="16"`);
  s += P("M225 1040 C560 1004 1360 1004 1695 1040", "none", `stroke="#6db1ff" stroke-width="4" opacity="0.8"`);
  return svg(defs, s);
}

// ───────────────────────── Talk ─────────────────────────
function talkBack() {
  const defs = grad("wall", [[0, "#2a1b17"], [1, "#4a3027"]]) + grad("sky", [[0, "#1a2250"], [0.6, "#7a4a72"], [1, "#f2a15f"]]) +
    grad("floor", [[0, "#6d4632"], [1, "#24160f"]]) + glow("lamp", "#ffd9a0", 0.75) + blur("b4", 4) + blur("b8", 8) + blur("b20", 20);
  let s = R(X0, Y0, XW, YH, "url(#wall)");
  // Fensterfront mit Abendstadt
  s += R(330, 40, 1260, 690, "url(#sky)") + skyline(330, 1260, 730, 360, "#1b1530", "#ffd27a", 0.3) + R(330, 40, 1260, 690, "#f2a15f", `opacity="0.07"`);
  for (let i = 0; i <= 5; i++) s += R(330 + i * 252 - 7, 30, 14, 710, "#17100e");
  s += R(318, 30, 1284, 18, "#17100e") + R(318, 390, 1284, 8, "#17100e") + R(318, 730, 1284, 22, "#17100e");
  // Holzlamellen seitlich
  for (const [from, to] of [[-192, 318], [1602, 2112]])
    for (let x = from; x < to; x += 46) s += R(x, -108, 30, 900, ["#7a4d31", "#85573a", "#704529"][Math.floor(rnd() * 3)]) + R(x, -108, 3, 900, "#b98658", `opacity="0.6"`);
  // Stehlampen
  for (const x of [150, 1770]) s += E(x, 330, 260, 260, "url(#lamp)") + R(x - 4, 330, 8, 470, "#1b1310") + P(`M${x - 70} 345 L${x - 45} 245 H${x + 45} L${x + 70} 345Z`, "#f3d9b0") + E(x, 800, 60, 12, "#1b1310");
  s += floor(795, "url(#floor)", "#ffb066");
  s += E(960, 985, 720, 130, "#7e2f2a", `opacity="0.75"`) + E(960, 985, 610, 100, "none", `stroke="#e0b48a" stroke-width="5" opacity="0.6"`);
  return svg(defs, s);
}

function talkTable() {
  const defs = grad("wood", [[0, "#a86f45"], [1, "#5a3520"]]) + blur("b8", 8);
  let s = E(1350, 1095, 330, 40, "#000", `opacity="0.45" filter="url(#b8)"`);
  s += P("M1180 1010 L1210 1180 H1240 L1225 1010Z M1520 1010 L1490 1180 H1460 L1475 1010Z", "#1d120c");
  s += E(1350, 1010, 320, 58, "url(#wood)") + E(1350, 998, 320, 54, "#b57b4e") + E(1350, 998, 290, 44, "none", `stroke="#d9a677" stroke-width="3"`);
  for (const [x, y] of [[1250, 950], [1430, 968]]) s += R(x, y, 44, 48, "#dbe8f2", `opacity="0.75"`) + E(x + 22, y, 22, 7, "#f4f9ff") + R(x + 3, y + 22, 38, 23, "#8fc4e8", `opacity="0.7"`);
  s += R(1330, 975, 90, 14, "#e8e2d6", `transform="rotate(-7 1375 982)"`);
  return svg(defs, s);
}

// ───────────────────────── Wahl / Debatte ─────────────────────────
function electionBack() {
  const defs = grad("wall", [[0, "#15102e"], [0.5, "#31246b"], [1, "#160f33"]]) + grad("column", [[0, "#1a1244"], [0.5, "#8d6bff"], [1, "#1a1244"]], 1, 0) +
    grad("floor", [[0, "#2c2458"], [0.4, "#130f2b"], [1, "#070512"]]) + glow("spot", "#b69cff", 0.4) + blur("b8", 8) + blur("b20", 20);
  let s = R(X0, Y0, XW, YH, "url(#wall)") + E(960, 260, 1000, 480, "url(#spot)");
  // Halbrunde Lichtbögen
  for (let r = 520; r <= 1240; r += 180) s += `<circle cx="960" cy="930" r="${r}" fill="none" stroke="#a98bff" stroke-width="${r % 360 === 160 ? 10 : 4}" opacity="0.28"/>`;
  for (const x of [-120, 60, 1790, 1970]) s += R(x, -80, 70, 880, "url(#column)") + R(x + 32, -80, 6, 880, "#f0e9ff", `opacity="0.7"`);
  s += monitor(390, 90, 1140, 470, "#9a7bff");
  // Balken als Diagramm-Schmuck ohne Werte
  const colors = ["#e4572e", "#2e86de", "#3bb273", "#f3a712", "#8f5fd7"];
  for (const side of [150, 1590]) colors.forEach((c, i) => { const h = 60 + rnd() * 190; s += R(side + i * 38, 690 - h, 28, h, c, `opacity="0.85"`); });
  s += R(X0, 700, XW, 90, "#0d0922") + R(X0, 700, XW, 6, "#c9b6ff") + R(X0, 780, XW, 4, "#8d6bff");
  s += floor(795, "url(#floor)", "#8d6bff");
  for (const r of [260, 470, 700]) s += E(960, 1010, r, r * 0.17, "none", `stroke="#bda8ff" stroke-width="5" opacity="0.4"`);
  return svg(defs, s);
}

function lectern() {
  const defs = grad("body", [[0, "#3a2c85"], [1, "#150f38"]]) + blur("b8", 8);
  // Pult links der Bildmitte versetzt wäre für zwei Kameras unpraktisch: es steht mittig, die Person dahinter.
  let s = E(960, 1150, 420, 60, "#000", `opacity="0.5" filter="url(#b8)"`);
  s += P("M705 900 H1215 L1160 1200 H760Z", "url(#body)") + P("M660 862 H1260 L1240 905 H680Z", "#d9d3f2") + R(680, 905, 560, 8, "#8d6bff");
  s += `<circle cx="960" cy="1010" r="52" fill="none" stroke="#c9b6ff" stroke-width="8"/>` + `<circle cx="960" cy="1010" r="18" fill="#c9b6ff"/>`;
  s += P("M885 866 C880 830 905 815 925 800", "none", `stroke="#17181d" stroke-width="7"`) + E(930, 796, 16, 11, "#17181d");
  return svg(defs, s);
}

// ───────────────────────── Kultur / Magazin ─────────────────────────
function cultureBack() {
  const defs = grad("wall", [[0, "#123a3a"], [1, "#1e5a55"]]) + grad("floor", [[0, "#3a2a22"], [1, "#120c09"]]) + glow("warm", "#ffe0a8", 0.55) + blur("b4", 4) + blur("b8", 8) + blur("b20", 20);
  let s = R(X0, Y0, XW, YH, "url(#wall)") + E(400, 240, 560, 420, "url(#warm)") + E(1580, 260, 520, 420, "url(#warm)");
  // Regale mit Büchern und Gegenständen
  const books = ["#b5462f", "#d9a441", "#2f6c8f", "#e7dcc3", "#5d3b6e", "#3d7a54", "#8c2f39", "#c97b4a"];
  const shelf = (x0, x1) => {
    let t = R(x0 - 16, -20, x1 - x0 + 32, 800, "#33231a");
    for (let y = 150; y <= 750; y += 150) {
      t += R(x0, y - 138, x1 - x0, 132, "#1c130e");
      for (let x = x0 + 8; x < x1 - 30;) {
        if (rnd() < 0.08) { t += E(x + 30, y - 36, 26, 30, "#d8c9a8") + R(x + 18, y - 14, 24, 8, "#d8c9a8"); x += 78; continue; }
        const bw = 12 + rnd() * 20, bh = 70 + rnd() * 52;
        t += R(x, y - 6 - bh, bw, bh, books[Math.floor(rnd() * books.length)]) + R(x, y - 6 - bh + 14, bw, 4, "#f3e7c8", `opacity="0.5"`);
        x += bw + 2;
      }
      t += R(x0 - 16, y - 6, x1 - x0 + 32, 14, "#6b4a33") + R(x0, y - 138, x1 - x0, 8, "#ffdca0", `opacity="0.35" filter="url(#b4)"`);
    }
    return t;
  };
  s += shelf(-176, 470) + shelf(1450, 2096);
  // Monitor in der Mitte, darunter Sideboard
  s += monitor(610, 130, 700, 394, "#ffd59a");
  s += R(560, 640, 800, 140, "#4a3224") + R(560, 640, 800, 10, "#a47850");
  for (let i = 0; i < 4; i++) s += R(576 + i * 194, 666, 182, 96, "#3a271c") + E(667 + i * 194, 714, 6, 6, "#d9b072");
  // Pflanzen
  for (const x of [520, 1400]) {
    s += P(`M${x - 42} 700 H${x + 42} L${x + 30} 800 H${x - 30}Z`, "#c97b4a");
    for (let i = 0; i < 26; i++) { const a = -Math.PI * (0.08 + rnd() * 0.84), l = 60 + rnd() * 130; s += E(x + Math.cos(a) * l * 0.55, 700 + Math.sin(a) * l, 34, 13, ["#2f7d46", "#3f9a58", "#25633a"][Math.floor(rnd() * 3)], `transform="rotate(${(a * 180) / Math.PI} ${x + Math.cos(a) * l * 0.55} ${700 + Math.sin(a) * l})"`); }
  }
  s += floor(800, "url(#floor)", "#e8a55c");
  return svg(defs, s);
}

const FILES = {
  "news-hintergrund.png": newsBack(),
  "news-tisch.png": newsDesk(),
  "talk-hintergrund.png": talkBack(),
  "talk-tisch.png": talkTable(),
  "wahl-hintergrund.png": electionBack(),
  "wahl-pult.png": lectern(),
  "kultur-hintergrund.png": cultureBack(),
};

await Deno.mkdir(OUT, { recursive: true });
const tmp = await Deno.makeTempDir();
for (const [name, markup] of Object.entries(FILES)) {
  await Deno.writeTextFile(`${tmp}/a.svg`, markup);
  const { success } = await new Deno.Command("chromium", {
    args: ["--headless=new", "--hide-scrollbars", "--force-device-scale-factor=1", "--default-background-color=00000000", `--user-data-dir=${tmp}/profile`, `--window-size=${XW},${YH}`, `--screenshot=${await Deno.realPath(OUT)}/${name}`, `file://${tmp}/a.svg`],
    stdout: "null",
    stderr: "null",
  }).output();
  console.log(success ? "ok    " : "FEHLER", name);
}
await Deno.remove(tmp, { recursive: true });
