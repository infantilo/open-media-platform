// Erzeugt zwei Demo-Studios für den Node „Virtual Studio“: Sportstudio (Person am Tisch) und Wetterstudio (Person steht).
// Alles ist selbst gezeichnet (keine Fotos, keine Logos). Aufruf aus dem Projektordner:
//   deno run -A docs/examples/virtual-studio/demo-studios.mjs data/media/studio
// Gezeichnet wird in Koordinaten des sichtbaren Bilds (1920×1080); ringsum liegen 10 % Rand für die Kamerafahrt
// (Studio-Einstellung „scene.margin“ = 20 %).
const OUT = Deno.args[0] || "data/media/studio";
const [W, H, MX, MY] = [1920, 1080, 192, 108];

let seed = 7;
const rnd = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
const R = (x, y, w, h, fill, extra = "") => `<rect x="${x}" y="${y}" width="${w}" height="${h}" fill="${fill}" ${extra}/>`;
const P = (d, fill, extra = "") => `<path d="${d}" fill="${fill}" ${extra}/>`;
const E = (cx, cy, rx, ry, fill, extra = "") => `<ellipse cx="${cx}" cy="${cy}" rx="${rx}" ry="${ry}" fill="${fill}" ${extra}/>`;
const grad = (id, stops, x2 = 0, y2 = 1) =>
  `<linearGradient id="${id}" x1="0" y1="0" x2="${x2}" y2="${y2}">${stops.map(([o, c, a = 1]) => `<stop offset="${o}" stop-color="${c}" stop-opacity="${a}"/>`).join("")}</linearGradient>`;
const glow = (id, c, a) => `<radialGradient id="${id}"><stop offset="0" stop-color="${c}" stop-opacity="${a}"/><stop offset="1" stop-color="${c}" stop-opacity="0"/></radialGradient>`;
const blur = (id, s) => `<filter id="${id}" x="-50%" y="-50%" width="200%" height="200%"><feGaussianBlur stdDeviation="${s}"/></filter>`;

const svg = (body) =>
  `<svg xmlns="http://www.w3.org/2000/svg" width="${W + 2 * MX}" height="${H + 2 * MY}" viewBox="${-MX} ${-MY} ${W + 2 * MX} ${H + 2 * MY}">${body}</svg>`;
const [X0, Y0, XW, YH] = [-MX, -MY, W + 2 * MX, H + 2 * MY];
const GREEN = "#00d40a"; // Fläche für „Monitorflächen → Grün“

// ───────────────────────── Sportstudio ─────────────────────────
function stadium(x, y, w, h) {
  const X = (f) => x + f * w, Y = (f) => y + f * h;
  let s = `<clipPath id="scr">${R(x, y, w, h, "#000")}</clipPath><g clip-path="url(#scr)">`;
  s += R(x, y, w, h * 0.42, "url(#sky)");
  for (let i = 0; i < 46; i++) s += E(X(rnd()), Y(rnd() * 0.3), 30 + rnd() * 110, 8 + rnd() * 22, rnd() < 0.35 ? "#c9a67a" : "#1f4553", `opacity="${0.25 + rnd() * 0.35}" filter="url(#b8)"`);
  // Dach und Ränge
  s += P(`M${X(0)} ${Y(0.2)} Q${X(0.5)} ${Y(0.5)} ${X(1)} ${Y(0.18)} L${X(1)} ${Y(0.62)} L${X(0)} ${Y(0.62)}Z`, "#4a5258");
  s += P(`M${X(0)} ${Y(0.24)} Q${X(0.5)} ${Y(0.53)} ${X(1)} ${Y(0.22)}`, "none", `stroke="#d9d4c4" stroke-width="7"`);
  for (let row = 0; row < 3; row++) {
    const top = 0.43 + row * 0.055;
    s += R(x, Y(top), w, h * 0.05, ["#2c343a", "#333c41", "#394347"][row]);
    for (let i = 0; i < 420; i++) s += R(X(rnd()), Y(top + rnd() * 0.043), 3, 4, ["#cfc7ba", "#8da0ad", "#b98f6e", "#e7e3da", "#5d7689"][Math.floor(rnd() * 5)], `opacity="0.75"`);
    s += R(x, Y(top + 0.048), w, 3, "#aab2b4", `opacity="0.6"`);
  }
  // Flutlicht entlang der Dachkante
  for (let i = 0; i <= 22; i++) {
    const f = i / 22, ly = 0.24 * (1 - f) ** 2 + 0.53 * 2 * f * (1 - f) + 0.22 * f * f;
    s += E(X(f), Y(ly), 34, 26, "url(#lamp)") + E(X(f), Y(ly), 6, 4, "#fffdf0");
  }
  // Rasen mit Bahnen und Linien
  s += R(x, Y(0.61), w, h * 0.39, "url(#grass)");
  for (let i = 0; i < 6; i++) s += R(x, Y(0.61 + i * i * 0.0105 + i * 0.008), w, h * (0.012 + i * 0.006), "#a6d85a", `opacity="0.18"`);
  s += `<g stroke="#eef6e6" stroke-width="4" fill="none" opacity="0.8">` +
    P(`M${X(0)} ${Y(0.665)}H${X(1)} M${X(0)} ${Y(0.82)}H${X(1)} M${X(0)} ${Y(0.86)}H${X(1)}`, "none") + E(X(0.5), Y(0.82), w * 0.09, h * 0.045, "none") + "</g>";
  s += P(`M${X(0.62)} ${Y(0.64)} L${X(0.8)} ${Y(0.8)} L${X(0.63)} ${Y(0.985)} M${X(0.62)} ${Y(0.7)} L${X(0.73)} ${Y(0.8)} L${X(0.62)} ${Y(0.92)}`, "none", `stroke="#f2dc2e" stroke-width="5" opacity="0.85"`);
  s += R(X(0.45), Y(0.585), w * 0.07, h * 0.04, "none", `stroke="#f4f6f8" stroke-width="3"`);
  return s + "</g>";
}

function sportBack(monitor) {
  const defs = "<defs>" +
    grad("wall", [[0, "#4b4a3c"], [0.45, "#8d8972"], [1, "#6c6a5b"]]) +
    grad("side", [[0, "#000", 0.45], [0.5, "#000", 0.02], [1, "#fff", 0.1]], 1, 0) +
    grad("sky", [[0, "#1c3f4c"], [0.65, "#4f7c86"], [1, "#c9b58a"]]) +
    grad("grass", [[0, "#5f9a2a"], [0.4, "#4f9226"], [1, "#2f6a17"]]) +
    grad("floor", [[0, "#b9bccb"], [0.25, "#9fa3b4"], [1, "#4e5160"]]) +
    grad("yellow", [[0, "#ffd900"], [1, "#e6b800"]]) +
    glow("lamp", "#fff6cf", 0.95) + glow("warm", "#fff2c4", 0.35) + blur("b8", 8) + blur("b20", 20) + "</defs>";
  let s = defs + R(X0, Y0, XW, YH, "url(#wall)");
  // Wandfelder
  for (const x of [-190, 20, 215, 1570, 1765, 1975]) s += R(x, -40, 150, 800, "url(#side)") + R(x + 150, -40, 6, 800, "#2f2e26", `opacity="0.5"`);
  s += E(150, 260, 340, 420, "url(#warm)") + E(1770, 260, 340, 420, "url(#warm)");
  // Decke
  s += R(X0, Y0, XW, 108 + 34, "#14161a") + R(X0, 34, XW, 8, "#6d7078", `opacity="0.7"`);
  // Schirm mit Rahmen
  s += R(392, 52, 1136, 648, "#000", `filter="url(#b20)" opacity="0.7"`) + R(398, 56, 1124, 640, "#0b0c0f");
  if (monitor) s += R(416, 70, 1088, 612, GREEN);
  else {
    s += stadium(416, 78, 1088, 588);
    s += R(416, 78, 108, 84, "url(#yellow)") + R(1426, 78, 78, 84, "url(#yellow)") + R(524, 78, 84, 84, "#1d2a30", `opacity="0.55"`);
    s += P("M546 100 L592 122 L546 144", "none", `stroke="#fff" stroke-width="12"`);
  }
  // Sockel unter dem Schirm und helles Podest
  s += R(330, 704, 1260, 52, "#2b2d35") + R(330, 704, 1260, 5, "#5b5e68");
  s += P(`M${X0} 862 C150 772 420 752 960 752 S1770 772 ${X0 + XW} 862 V${Y0 + YH} H${X0}Z`, "url(#floor)");
  s += P(`M${X0} 862 C150 772 420 752 960 752 S1770 772 ${X0 + XW} 862`, "none", `stroke="#eef0ff" stroke-width="6" opacity="0.8"`);
  return svg(s);
}

function sportDesk() {
  let s = "<defs>" + grad("desk", [[0, "#34363c"], [0.12, "#1d1f23"], [1, "#0d0e10"]]) + blur("b6", 6) + "</defs>";
  s += R(X0, 994, XW, 30, "#000", `opacity="0.35" filter="url(#b6)"`);
  s += R(X0, 1012, XW, Y0 + YH - 1012, "url(#desk)") + R(X0, 1012, XW, 4, "#7b7f89");
  const paper = (x, y, w, rot) => {
    let p = `<g transform="rotate(${rot} ${x + w / 2} ${y + 30})">` + R(x, y, w, 90, "#e9e7e0");
    for (let i = 0; i < 5; i++) p += R(x + 18, y + 14 + i * 14, w * (0.45 + rnd() * 0.45), 3, "#8c8a84");
    return p + "</g>";
  };
  s += paper(130, 1030, 330, -3) + paper(720, 1036, 300, 2) + paper(1230, 1040, 260, -2);
  s += P("M1755 1046 L1800 955 L1960 940 L1920 1046Z", "#8d929c") + P("M1770 1038 L1808 964 L1945 951 L1912 1038Z", "#22252c");
  s += R(650, 1022, 90, 12, "#111215", `transform="rotate(-18 690 1028)"`);
  return svg(s);
}

// ───────────────────────── Wetterstudio ─────────────────────────
// Eigener, stark vereinfachter Umriss (Koordinaten in einem Feld 0…1000 × 0…520).
const LAND = "M10 318 L52 296 L96 302 L112 330 L160 345 L214 330 L262 342 L300 318 L352 322 L372 296 L360 268 L392 250 L430 262 L462 240 L470 196 L522 186 L548 160 L590 172 L622 138 L612 104 L650 92 L668 118 L712 108 L742 72 L790 80 L836 60 L884 76 L930 70 L968 98 L958 150 L990 178 L972 216 L930 222 L942 262 L908 290 L920 330 L872 352 L862 392 L812 410 L772 448 L706 456 L652 488 L590 474 L540 486 L486 452 L430 446 L396 414 L338 424 L292 396 L232 410 L170 396 L134 420 L82 404 L70 368 L24 356Z";
const BORDERS = "M112 330 L118 372 L134 420 M372 296 L402 322 L396 368 L430 392 L396 414 M470 196 L512 236 L560 232 L584 272 L640 282 L668 318 L652 366 L706 390 L706 456 M668 118 L690 176 L752 196 L760 246 L816 262 L840 306 L920 330 M560 232 L548 290 L486 318 L430 392 M760 246 L720 300 L668 318";

const cloud = (x, y, k, sun = false, extra = "") => {
  let s = `<g transform="translate(${x} ${y}) scale(${k})">`;
  if (sun) s += E(40, -26, 40, 40, "#ffc46b") + E(40, -26, 52, 52, "#ffd28c", `opacity="0.45"`);
  s += P("M-52 30 C-80 30 -84 -8 -52 -10 C-52 -44 -6 -50 8 -24 C34 -40 62 -18 52 4 C82 6 78 30 52 30Z", "#fbfdff");
  if (extra === "rain") for (let i = 0; i < 12; i++) s += R(-40 + (i % 6) * 16 - (i > 5 ? 6 : 0), 38 + (i > 5 ? 18 : 0), 6, 13, "#fff", `transform="skewX(-10)"`);
  if (extra === "fog") for (let i = 0; i < 3; i++) s += R(-56 + i * 8, 40 + i * 14, 112 - i * 16, 6, "#eef6ff");
  return s + "</g>";
};

function weatherMap(x, y, w, h) {
  const k = w / 1100;
  let s = `<g transform="translate(${x} ${y})">` + R(0, 0, w, h, "url(#map)");
  s += `<g transform="translate(${w * 0.08} ${h * 0.13}) scale(${k * 1.02})">` + P(LAND, "#6fc0f2", `stroke="#a9dcfa" stroke-width="3"`) + P(BORDERS, "none", `stroke="#d4eefc" stroke-width="3" stroke-linejoin="round" opacity="0.85"`) + "</g>";
  for (let i = 0; i <= w; i += 9) s += R(i, 0, 1, h, "#fff", `opacity="0.045"`);
  for (let j = 0; j <= h; j += 9) s += R(0, j, w, 1, "#fff", `opacity="0.045"`);
  s += R(w * 0.045, h * 0.11, w * 0.205, h * 0.092, "#0d52ad");
  s += `<text x="${w * 0.147}" y="${h * 0.18}" font-family="Arimo, Liberation Sans, sans-serif" font-weight="700" font-size="${h * 0.065}" letter-spacing="3" fill="#fff" text-anchor="middle">MORGEN</text>`;
  const at = (fx, fy, sun, extra) => cloud(fx * w, fy * h, k * 1.02, sun, extra);
  s += at(0.105, 0.56, false) + at(0.29, 0.59, true, "rain") + at(0.47, 0.42, false) + at(0.325, 0.83, true) + at(0.575, 0.77, true) + at(0.645, 0.5, true) + at(0.69, 0.22, true, "fog") + at(0.84, 0.35, true, "fog");
  const arrow = (fx, fy, r) => P("M-30 -26 L36 0 L-30 26 L-16 0Z", "#e3242b", `transform="translate(${fx * w} ${fy * h}) rotate(${r}) scale(${k * 1.1})"`);
  return s + arrow(0.335, 0.29, -8) + arrow(0.905, 0.095, -20) + "</g>";
}

const MAPDEFS = grad("map", [[0, "#1b86e0"], [0.5, "#2a97ea"], [1, "#1d7fd9"]]);

function weatherBack(monitor) {
  const defs = "<defs>" + MAPDEFS +
    grad("ceil", [[0, "#8fa0b8"], [0.5, "#e9eef6"], [1, "#c3d0e4"]]) +
    grad("blue", [[0, "#2f8fe6"], [0.5, "#4aa8f4"], [1, "#2a86dc"]]) +
    grad("pillar", [[0, "#0a1e8c"], [0.4, "#1f63e0"], [0.6, "#0c2fa8"], [1, "#06145c"]], 1, 0) +
    grad("frame", [[0, "#dfe8f4"], [0.5, "#8b9bb4"], [1, "#55647e"]], 1, 1) +
    grad("floor", [[0, "#16325c"], [0.25, "#101d34"], [1, "#0a0f1a"]]) +
    glow("spot", "#8fc4ff", 0.28) + glow("led", "#3aa0ff", 0.9) + blur("b14", 14) + blur("b4", 4) + "</defs>";
  let s = defs + R(X0, Y0, XW, 990 + MY, "url(#ceil)");
  s += P(`M${X0} 40 C300 -20 1620 -20 ${X0 + XW} 40`, "none", `stroke="#fff" stroke-width="26" filter="url(#b4)"`);
  // Blaue Rückwand mit Fugen
  s += R(X0, 150, XW, 420, "url(#blue)");
  for (const x of [-40, 170, 1500, 1690]) s += R(x, 150, 5, 420, "#bfe0ff", `opacity="0.45"`);
  // Sockelband mit Lichtleisten
  s += R(X0, 570, XW, 260, "#c9d2e0") + R(X0, 570, XW, 12, "#fff") + R(X0, 640, XW, 26, "#39445a") + R(X0, 666, XW, 8, "#f2f6ff") + R(X0, 688, XW, 34, "#1b2436") + R(X0, 722, XW, 7, "#e4edff");
  // Videowand
  s += R(418, 66, 1084, 630, "#0a3a78", `filter="url(#b14)" opacity="0.6"`) + R(420, 68, 1080, 612, "#d8ecff");
  s += monitor ? R(424, 72, 1072, 603, GREEN) : weatherMap(424, 72, 1072, 603);
  // Lichtsäule links
  s += R(-70, 70, 222, 590, "#c7d3e6") + R(-60, 78, 204, 574, "url(#pillar)");
  for (let i = 0; i < 26; i++) s += R(-58 + rnd() * 196, 78, 1 + rnd() * 4, 574, "#7fc0ff", `opacity="${0.15 + rnd() * 0.4}"`);
  for (let i = 0; i < 16; i++) s += E(-20 + rnd() * 140, 500 + rnd() * 130, 26 + rnd() * 40, 3, "#e58cd8", `opacity="0.5" filter="url(#b4)"`);
  // Gerundeter Rahmen rechts
  s += `<rect x="1700" y="0" width="330" height="728" rx="110" fill="#1457c4" stroke="url(#frame)" stroke-width="30"/>`;
  s += `<rect x="1700" y="0" width="330" height="728" rx="110" fill="none" stroke="#1c2c4c" stroke-width="5"/>`;
  s += R(1810, 100, 260, 530, "#0d2a86", `stroke="#8fa3c4" stroke-width="12"`);
  for (const y of [140, 586]) s += R(1716, y, 94, 8, "#9fb4d6");
  // Boden mit blauer Kante und Spiegelungen
  const edge = `M${X0} 800 C300 730 1620 730 ${X0 + XW} 800`;
  s += P(`${edge} V${Y0 + YH} H${X0}Z`, "url(#floor)");
  s += P(edge, "none", `stroke="url(#led)" stroke-width="46"`) + P(edge, "none", `stroke="#1673ff" stroke-width="20" filter="url(#b14)"`) + P(edge, "none", `stroke="#7fc4ff" stroke-width="5"`);
  s += R(420, 775, 980, 340, "#5aa2ff", `opacity="0.07" filter="url(#b14)"`) + E(960, 960, 760, 190, "url(#spot)");
  for (let i = 0; i < 70; i++) s += R(X0 + rnd() * XW, 780 + rnd() * 390, 40 + rnd() * 240, 1 + rnd() * 2, "#9cc4ff", `opacity="${0.03 + rnd() * 0.07}"`);
  // Kleines Podest am linken Rand
  s += E(-60, 1010, 190, 46, "#c8d6ea") + R(-250, 1010, 380, 78, "#3c4a66") + E(-60, 1088, 190, 46, "#3c4a66") + E(-60, 1006, 165, 36, "#1b59c9");
  return svg(s);
}

// Die Videowand der Hintergründe ist eine Grünfläche: dort setzt das Studio die Quelle am Eingang „Monitor 1“ ein
// („Monitorflächen → Erkennen: Grün“). Stadion und Karte sind nur Beispielinhalte für diese Quelle.
const single = (body) => `<svg xmlns="http://www.w3.org/2000/svg" width="${W}" height="${H}"><defs>${body}</svg>`;
const FILES = {
  "demo-sport-hintergrund.png": [sportBack(true)],
  "demo-sport-tisch.png": [sportDesk()],
  "demo-wetter-hintergrund.png": [weatherBack(true)],
  "demo-inhalt-wetterkarte.png": [single(`${MAPDEFS}</defs>${weatherMap(0, 0, W, H)}`), W, H],
  "demo-inhalt-stadion.png": [single(`${grad("sky", [[0, "#1c3f4c"], [0.65, "#4f7c86"], [1, "#c9b58a"]])}${grad("grass", [[0, "#5f9a2a"], [0.4, "#4f9226"], [1, "#2f6a17"]])}${glow("lamp", "#fff6cf", 0.95)}${blur("b8", 8)}</defs>${stadium(0, 0, W, H)}`), W, H],
};

await Deno.mkdir(OUT, { recursive: true });
const tmp = await Deno.makeTempDir();
for (const [name, [markup, w = W + 2 * MX, h = H + 2 * MY]] of Object.entries(FILES)) {
  await Deno.writeTextFile(`${tmp}/a.svg`, markup);
  const { success } = await new Deno.Command("chromium", {
    args: ["--headless=new", "--hide-scrollbars", "--force-device-scale-factor=1", "--default-background-color=00000000", `--user-data-dir=${tmp}/profile`, `--window-size=${w},${h}`, `--screenshot=${await Deno.realPath(OUT)}/${name}`, `file://${tmp}/a.svg`],
    stdout: "null",
    stderr: "null",
  }).output();
  console.log(success ? "ok    " : "FEHLER", name);
}
await Deno.remove(tmp, { recursive: true });
