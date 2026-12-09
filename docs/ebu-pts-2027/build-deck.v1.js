// Vortrag EBU PTS, Januar 2027 (25-30 min, Publikum mit wenig DMF/MXL-Vorwissen). Folientext Englisch.
//
//   npm install pptxgenjs
//   node build-deck.js                       -> OMP-PTS-2027.pptx
//   PREVIEW=/pfad/preview.html node build-deck.js   zusaetzlich eine HTML-Vorschau zur Layoutpruefung
//
// Bilder kommen aus img/ (englische Oberflaeche) und ../screenshots, das Titelbild-Motiv ist reiner Text. Sprechernotizen mit Zeitmarken.
const path = require("path");
const fs = require("fs");
const pptxgen = require(process.env.PPTXGEN || "pptxgenjs");

const SHOTS = path.join(__dirname, "..", "screenshots");
const IMG = path.join(__dirname, "img");
const OUT = process.env.DECK_OUT || path.join(__dirname, "OMP-PTS-2027.pptx");

const BG = "080C16", FG = "EAF0FA", DIM = "93A1BA", SURF = "172033";
const CYAN = "19D3F3", VIOLET = "A45CFF", BLUE = "4D9BFF", TEAL = "19C3B0", ORANGE = "FB8C00", RED = "EF5350";

const pres = new pptxgen();
pres.layout = "LAYOUT_WIDE"; // 13.333 x 7.5 in
pres.theme = { headFontFace: "Calibri", bodyFontFace: "Calibri" };
pres.title = "Building an open media facility: what, why, and why open";
pres.author = "OpenMediaPlatform";

const preview = [];
let page = null, minutes = 0;

function slide(section, notes, mins) {
  const s = pres.addSlide({ sectionTitle: section });
  s.background = { color: BG };
  page = [];
  preview.push(page);
  minutes += mins;
  const at = `[${mins} min, running total ${Math.round(minutes * 10) / 10}] `;
  s.addNotes(at + notes);
  return s;
}
function text(s, t, o) {
  const opts = Object.assign({ isTextBox: true, margin: 0, color: FG, fontSize: 16, valign: "top" }, o);
  if (Array.isArray(t)) {
    const bullets = t.map((x, i) => ({ text: x, options: { bullet: true, breakLine: i < t.length - 1 } }));
    s.addText(bullets, Object.assign(opts, { paraSpaceAfter: 10 }));
  } else s.addText(t, opts);
  page.push({ kind: "text", t, ...opts });
}
function box(s, x, y, w, h, accent, fill = SURF) {
  s.addShape(pres.ShapeType.roundRect, { x, y, w, h, rectRadius: 0.12, fill: { color: fill }, line: { color: accent, width: 1.25 } });
  page.push({ kind: "box", x, y, w, h, accent, fill });
}
function arrow(s, x, y, w, color = DIM) {
  s.addShape(pres.ShapeType.rightArrow, { x, y, w, h: 0.34, fill: { color } });
  page.push({ kind: "box", x, y: y + 0.1, w, h: 0.14, accent: color, fill: color });
}
function image(s, file, x, y, w, h, alt) {
  const p = path.join(SHOTS, file);
  s.addImage({ path: p, x, y, w, h, altText: alt });
  page.push({ kind: "img", p, x, y, w, h });
}
// Tabelle aus Rahmen und Textfeldern (so zeigt sie auch die HTML-Vorschau). cols = [[Breite, Ueberschrift]].
function grid(s, cols, rows, o) {
  const { y = 1.65, rh = 0.6, size = 14 } = o || {};
  let x = 0.6;
  cols.forEach(([w, head]) => { text(s, head, { x: x + 0.12, y, w: w - 0.2, h: 0.35, fontSize: 13, bold: true, color: DIM }); x += w; });
  rows.forEach(([acc, ...cells], r) => {
    const cy = y + 0.42 + r * (rh + 0.08);
    box(s, 0.6, cy, 12.13, rh, acc);
    let cx = 0.6;
    cells.forEach((c, i) => { text(s, c, { x: cx + 0.12, y: cy, w: cols[i][0] - 0.2, h: rh, fontSize: size, bold: i === 0, color: i === 0 ? acc : FG, valign: "middle" }); cx += cols[i][0]; });
  });
}
// Bild aus img/ ins Feld einpassen (Seitenverhaeltnis aus dem PNG-Kopf).
function fit(s, file, x, y, w, h, alt) {
  const p = path.join(IMG, file), b = fs.readFileSync(p);
  const r = b.readUInt32BE(16) / b.readUInt32BE(20);
  const fw = Math.min(w, h * r), fh = fw / r;
  s.addImage({ path: p, x: x + (w - fw) / 2, y: y + (h - fh) / 2, w: fw, h: fh, altText: alt });
  page.push({ kind: "img", p, x: x + (w - fw) / 2, y: y + (h - fh) / 2, w: fw, h: fh });
}
function title(s, t, kicker, accent = CYAN) {
  if (kicker) text(s, kicker.toUpperCase(), { x: 0.6, y: 0.35, w: 12, h: 0.3, fontSize: 13, bold: true, color: accent, charSpacing: 4 });
  text(s, t, { x: 0.6, y: 0.68, w: 12.1, h: 0.75, fontSize: 34, bold: true, valign: "middle" });
}
function cards(s, items, o) {
  const { y = 1.8, h = 4.6, cols = items.length, size = 16 } = o || {};
  const gap = 0.25, w = (12.13 - gap * (cols - 1)) / cols;
  const rows = Math.ceil(items.length / cols), rh = (h - gap * (rows - 1)) / rows;
  items.forEach(([head, body, acc], i) => {
    const x = 0.6 + (i % cols) * (w + gap), cy = y + Math.floor(i / cols) * (rh + gap);
    box(s, x, cy, w, rh, acc);
    text(s, head, { x: x + 0.25, y: cy + 0.22, w: w - 0.5, h: 0.75, fontSize: 22, bold: true, color: acc });
    text(s, body, { x: x + 0.25, y: cy + 1.05, w: w - 0.5, h: rh - 1.2, fontSize: size });
  });
}
function takeaway(s, t, accent = CYAN) {
  text(s, t, { x: 0.6, y: 6.65, w: 12.13, h: 0.45, fontSize: 18, italic: true, color: accent, align: "center" });
}
function divider(section, n, head, sub, accent, notes) {
  const s = slide(section, notes, 0.3);
  text(s, n, { x: 0.8, y: 1.6, w: 3, h: 1.4, fontSize: 80, bold: true, color: accent });
  text(s, head, { x: 0.8, y: 3.2, w: 11.5, h: 1.0, fontSize: 48, bold: true });
  text(s, sub, { x: 0.8, y: 4.4, w: 10, h: 0.9, fontSize: 22, color: DIM });
}

const SEC = ["Opening", "Starting point", "Why and how", "Standards and own parts", "What you can see", "Why open", "Close"];
SEC.forEach((title) => pres.addSection({ title }));

// 1 ---------------------------------------------------------------- title
{
  const s = slide(SEC[0], "Welcome. This is a story more than a product pitch: why we tried to build a software media facility from open standards, how it went, and why we think it matters that it is open. You do not need to know DMF or MXL; I will explain both in plain words. ADD: your name and role.", 0.7);
  text(s, "OPEN MEDIA PLATFORM", { x: 0.8, y: 0.8, w: 9, h: 0.4, fontSize: 14, bold: true, color: CYAN, charSpacing: 8 });
  text(s, "Can we build a media facility from open building blocks?", { x: 0.8, y: 1.9, w: 11, h: 2.0, fontSize: 48, bold: true });
  text(s, "A story about standards, software, lessons learned, and why open source matters", { x: 0.8, y: 4.3, w: 10.5, h: 0.9, fontSize: 22, color: DIM });
  text(s, "EBU PTS  ·  January 2027", { x: 0.8, y: 6.5, w: 8, h: 0.4, fontSize: 14, color: DIM });
}
// 2
{
  const s = slide(SEC[0], "The route. Five short chapters, then the live demo. Questions at the end.", 0.5);
  title(s, "Five chapters, then a demo", "The next half hour");
  cards(s, [
    ["1  The starting point", "How facilities are built today, and what the Dynamic Media Facility idea changes", CYAN],
    ["2  Why and how", "Why we started, the rules we set ourselves, what went wrong", VIOLET],
    ["3  Under the hood", "Standards used, and the parts we built ourselves", BLUE],
    ["4  What you can see", "Engineering, operator, control room, support", TEAL],
    ["5  Why open", "What openness gives, what it asks, how you can join", ORANGE],
  ], { y: 2.0, h: 3.6, size: 18 });
}

divider(SEC[1], "1", "The starting point", "What changes when a device becomes software", CYAN, "Chapter one, for everyone who does not live in IP media every day.");
// 4
{
  const s = slide(SEC[1], "The classic facility is a chain of dedicated boxes. It works very well, and that is worth saying. But each box does one thing, capacity is fixed, and a change often means buying and cabling.", 1.0);
  title(s, "A facility as we know it: one box, one job", "Today");
  ["Camera", "Mixer", "Graphics", "Audio", "Playout"].forEach((n, i) => {
    const x = 0.6 + i * 2.52;
    box(s, x, 2.2, 2.05, 1.4, DIM);
    text(s, n, { x, y: 2.2, w: 2.05, h: 1.4, fontSize: 20, bold: true, align: "center", valign: "middle" });
    if (i < 4) arrow(s, x + 2.1, 2.73, 0.37);
  });
  text(s, ["Reliable, well understood, built for exactly one purpose", "Capacity is bought for the busiest day and idles on the others", "Every product brings its own control, its own cables, its own habits", "A second box for every box you cannot afford to lose"], { x: 1.2, y: 4.2, w: 11, h: 2.2, fontSize: 20 });
}
// 5
{
  const s = slide(SEC[1], "The analogy I use: a kitchen. Today every dish has its own kitchen. The idea is one well equipped kitchen where stations are set up for tonight's menu and cleared afterwards. The functions are software; the computers are shared.", 0.8);
  title(s, "The idea: functions instead of boxes", "Tomorrow");
  cards(s, [
    ["Start when needed", "A mixer or a graphics engine is a program. Start it for the production, stop it afterwards.", CYAN],
    ["Run where there is room", "Standard computers, in the building or elsewhere. Capacity is shared between productions.", VIOLET],
    ["Mix and match", "Functions from different makers work together, because they agree on how to find, connect and feed each other.", TEAL],
  ], { y: 1.9, h: 4.1, size: 20 });
  takeaway(s, "Think of one kitchen set up for tonight's menu, not one kitchen per dish");
}
// 6
{
  const s = slide(SEC[1], "The EBU Dynamic Media Facility reference architecture is the blueprint. I will not walk through the white paper. The point for this room: it names the layers, so that different people can build different parts and still fit.", 0.9);
  title(s, "The blueprint: the EBU Dynamic Media Facility", "A shared map");
  [["Operators and applications", "What people see and use", CYAN], ["Orchestration and control", "Who runs where, who is connected to whom", VIOLET], ["Media functions", "Mix, record, convert, play out", TEAL], ["Media exchange and infrastructure", "How pictures and sound move; computers and network", BLUE]].forEach(([a, b, acc], i) => {
    const y = 1.75 + i * 1.18;
    box(s, 1.4, y, 10.5, 1.0, acc);
    text(s, a, { x: 1.7, y, w: 5.2, h: 1.0, fontSize: 22, bold: true, color: acc, valign: "middle" });
    text(s, b, { x: 7.0, y, w: 4.7, h: 1.0, fontSize: 17, valign: "middle" });
  });
  takeaway(s, "A map, not a product: it says what has to fit together");
}
// 7
{
  const s = slide(SEC[1], "MXL, the Media eXchange Layer. Functions on the same computer do not send video to each other; one writes it into shared memory and the others read it there. Like documents on a shared table instead of photocopies passed around. Uncompressed video is large, so not copying it matters.", 1.2);
  title(s, "MXL: a shared table instead of passing copies", "Media exchange in plain words");
  box(s, 0.8, 2.6, 2.7, 1.6, CYAN);
  text(s, "Camera function\nwrites a frame", { x: 0.8, y: 2.6, w: 2.7, h: 1.6, fontSize: 18, align: "center", valign: "middle" });
  arrow(s, 3.7, 3.23, 0.8, CYAN);
  box(s, 4.7, 2.0, 3.9, 2.8, VIOLET);
  text(s, "Shared memory\n\nthe frame lies here once,\nwith its time stamp", { x: 4.7, y: 2.0, w: 3.9, h: 2.8, fontSize: 20, bold: true, align: "center", valign: "middle" });
  arrow(s, 8.8, 3.23, 0.8, TEAL);
  ["Mixer reads", "Monitor reads", "Recorder reads"].forEach((n, i) => {
    const y = 1.9 + i * 1.05;
    box(s, 9.8, y, 2.7, 0.85, TEAL);
    text(s, n, { x: 9.8, y, w: 2.7, h: 0.85, fontSize: 18, align: "center", valign: "middle" });
  });
  text(s, "No copy per receiver. Between computers, the network takes over. MXL is an open source project.", { x: 1.2, y: 5.4, w: 11, h: 0.8, fontSize: 18, color: DIM, align: "center" });
}
// 8
{
  const s = slide(SEC[1], "Two more names. NMOS from AMWA is how devices announce themselves and get connected: plug and play for a facility. SMPTE ST 2110 is professional media over IP, which we use at the edges to talk to the rest of the world.", 0.9);
  title(s, "Agreements that make it fit", "Three names are enough today");
  cards(s, [
    ["MXL", "How functions hand over pictures, sound and data inside the facility", VIOLET],
    ["AMWA NMOS", "How a function says “I am here, this is what I can do” and how it gets connected", CYAN],
    ["SMPTE ST 2110", "How professional media travels over IP networks to and from the outside", TEAL],
  ], { y: 1.9, h: 3.8, size: 20 });
  takeaway(s, "If the agreement is open, anyone can build a part that fits");
}

divider(SEC[2], "2", "Why and how", "From a question to a running system", VIOLET, "Chapter two: the story.");
// 10
{
  const s = slide(SEC[2], "REPLACE WITH YOUR OWN STORY. Tell where the question came from: what you saw in your daily work, why reading specifications was not enough for you, why you wanted something you could touch. The three cards are a proposal; change them so they are true for you. Keep it personal, this is what people remember.", 1.4);
  title(s, "Why we started", "The question", VIOLET);
  cards(s, [
    ["Reading is not enough", "Standards and white papers describe the pieces. Do they carry a whole working facility when put together?", CYAN],
    ["Learn by building", "The fastest way to find a gap is to run into it with a real signal on a real screen.", VIOLET],
    ["Show, do not claim", "Something others can start, look into, test and disagree with.", TEAL],
  ], { y: 1.9, h: 4.0, size: 20 });
}
// 11
{
  const s = slide(SEC[2], "Our first rule. Where a standard exists we use it and name the version. We read the text itself. Only where no standard covers a need do we build our own part, and we say so.", 0.8);
  title(s, "Rule one: do not invent what is already agreed", "How we worked", VIOLET);
  cards(s, [
    ["Use the standard", "Discovery, connection, media exchange, time, loudness: take what exists and name the version", CYAN],
    ["Fill the gap, openly", "Orchestration, operator screens and hosting are not standardised. Those are our own parts.", ORANGE],
    ["Prove each step", "Every step has a check written down before it counts as done", TEAL],
  ], { y: 1.9, h: 3.8, size: 20 });
}
// 12
{
  const s = slide(SEC[2], "Be open about this: the code was written with an AI assistant, under written rules. A person decides what is built and why; the assistant implements; each step must be verified. This changes what a very small team can try. It does not remove the need to check: the next slide shows why.", 1.1);
  title(s, "Rule two: small steps, with an AI assistant", "How we worked", VIOLET);
  ["Decide\nwhat and why", "Write down\nthe check", "Build\none step", "Verify\non a running system", "Document\nand commit"].forEach((n, i) => {
    const x = 0.6 + i * 2.52, acc = [CYAN, VIOLET, BLUE, TEAL, ORANGE][i];
    box(s, x, 2.3, 2.05, 1.7, acc);
    text(s, n, { x: x + 0.05, y: 2.3, w: 1.95, h: 1.7, fontSize: 17, bold: true, align: "center", valign: "middle" });
    if (i < 4) arrow(s, x + 2.1, 2.98, 0.37);
  });
  text(s, ["The person owns the goals, the priorities and the decisions", "The assistant writes code, tests and documentation", "“It compiles” and “the tests pass” are not the same as “it works”"], { x: 1.2, y: 4.5, w: 11, h: 1.9, fontSize: 20 });
}
// 13
{
  const s = slide(SEC[2], "Dates are from the repository history: first commit 3 July 2026. Update the last box before the talk.", 0.7);
  title(s, "Half a year, step by step", "The road so far", VIOLET);
  [["July", "Foundations: first sources, video and audio mixer, playout, first ST 2110 gateway, several hosts", CYAN],
    ["Aug – Sep", "Operating it: supervision and restart, processes for file work", VIOLET],
    ["October", "People: intercom, hardware control surfaces, offline installation", BLUE],
    ["November", "Depth: time-addressable media, synchronisation, isolation per production", TEAL],
    ["Dec – Jan", "Trying it on other machines, finding what breaks", ORANGE]].forEach(([w, t, acc], i) => {
    const x = 0.6 + i * 2.46;
    box(s, x, 2.1, 2.28, 3.7, acc);
    text(s, w, { x: x + 0.18, y: 2.35, w: 1.95, h: 0.5, fontSize: 21, bold: true, color: acc });
    text(s, t, { x: x + 0.18, y: 3.1, w: 1.95, h: 2.5, fontSize: 16 });
  });
  takeaway(s, "It started on 3 July 2026", VIOLET);
}
// 14
{
  const s = slide(SEC[2], "The best slide of the story: failures. All three are real. The update one happened in December 2026: the package was built and signed, all automated tests were green, and the first real second machine refused it, because it contained a function that machine did not know. And the error message hid the reason. The cause was found within the hour and the fix written the same day. The repeated test on 3 December 2026 passed: the second machine now skips the function it does not know and says so.", 1.5);
  title(s, "What went wrong, and what it taught us", "Honest part", VIOLET);
  cards(s, [
    ["All green, and it failed", "The first update package for a second machine was refused. Every automated test had passed.\n\nLesson: test on a machine you did not build on.", RED],
    ["Time is the hard part", "Picture, sound and data from many sources must agree on what “now” means.\n\nLesson: one time base, planned from the start.", ORANGE],
    ["A black screen, no reason", "A video mixer sometimes stayed black after a cold start. A watchdog and better logs came before an explanation.\n\nLesson: make failures visible.", VIOLET],
  ], { y: 1.8, h: 4.7, size: 18 });
}

// 16
{
  const s = slide(SEC[2], "Numbers measured from the repository in early December 2026. Re-measure before the talk. Lines of code include tests. A number of tests is not a quality seal, as the previous slide showed.", 0.5);
  title(s, "In numbers", "December 2026", TEAL);
  [["58", "entries in the function catalogue", CYAN], ["500k", "lines of code, including tests", VIOLET], ["4,600", "automated tests", TEAL], ["1,650", "commits since July", ORANGE]].forEach(([n, l, acc], i) => {
    const x = 0.6 + i * 3.07;
    box(s, x, 2.3, 2.9, 3.0, acc);
    text(s, n, { x, y: 2.7, w: 2.9, h: 1.2, fontSize: 54, bold: true, color: acc, align: "center" });
    text(s, l, { x: x + 0.2, y: 4.1, w: 2.5, h: 0.9, fontSize: 17, align: "center" });
  });
  takeaway(s, "A proof of concept, not a product", TEAL);
}
divider(SEC[3], "3", "Under the hood", "Which standards we used, where, and what we had to build ourselves", BLUE, "Chapter three, the more technical part. Keep a finger on the time: do not read the tables aloud, pick two rows per slide.");
{
  const s = slide(SEC[3], "One picture of the whole system. Control and media are separate. Control: the orchestrator talks to the functions over NMOS and HTTP, events go over a message bus. Media: on one machine through MXL shared memory, between machines and to the outside through gateways. Blue boxes are standards, orange boxes are our own parts.", 1.2);
  title(s, "Where the standards sit", "Architecture", BLUE);
  const row = (y, label, parts) => {
    text(s, label, { x: 0.6, y, w: 2.3, h: 1.05, fontSize: 17, bold: true, color: DIM, valign: "middle" });
    const w = (9.8 - 0.15 * (parts.length - 1)) / parts.length;
    parts.forEach(([t, acc], i) => { const x = 2.93 + i * (w + 0.15); box(s, x, y, w, 1.05, acc); text(s, t, { x: x + 0.08, y, w: w - 0.16, h: 1.05, fontSize: 15, align: "center", valign: "middle" }); });
  };
  row(1.7, "Operate", [["Browser consoles\n(own)", ORANGE], ["Flow editor, workflows\n(own)", ORANGE], ["EBU OGraf\ngraphics templates", BLUE]]);
  row(2.9, "Control", [["NMOS IS-04\nregistry", BLUE], ["NMOS IS-05\nconnect", BLUE], ["Orchestrator: place, supervise,\nmove (own)", ORANGE], ["Rights and audit\n(own)", ORANGE]]);
  row(4.1, "Media", [["MXL\nshared memory", BLUE], ["ST 2110-20/30, AES67\nfacility network", BLUE], ["SRT, RIST\ncontribution", BLUE], ["Gateways between them\n(own)", ORANGE]]);
  row(5.3, "Host", [["PTP (IEEE 1588)\ntime", BLUE], ["Linux, containers, GStreamer\n(open source)", BLUE], ["Host agent: start, stop,\nreport load (own)", ORANGE]]);
  takeaway(s, "Blue: agreed elsewhere  ·  Orange: built here", BLUE);
}
{
  const s = slide(SEC[3], "How to read the last column: it says how it was checked, not that it is certified. Only IS-04 and IS-05 run against the official AMWA test tool. Everything else is our own test or a live check, and I say that openly.", 1.3);
  title(s, "Control and media exchange: what we took", "Standards 1 of 2", BLUE);
  grid(s, [[3.3, "Standard"], [5.4, "Used here for"], [3.43, "How checked"]], [
    [BLUE, "NMOS IS-04 v1.3", "Every function registers itself and its senders and receivers", "AMWA test tool, in CI"],
    [BLUE, "NMOS IS-05 v1.1 / v1.2", "Every connection: a click in the editor is an IS-05 request", "AMWA test tool, in CI"],
    [BLUE, "BCP-007-03", "MXL as a normal NMOS transport", "own schema check"],
    [BLUE, "NMOS IS-12 / IS-14, IS-08", "Functions describe their controls; audio channel mapping", "own and live tests"],
    [BLUE, "BCP-008-01/02, BCP-003-01", "Health of receivers and senders; TLS to the registry", "live tests"],
    [VIOLET, "MXL v1.1.0", "Video, audio and data between functions on one host", "MXL's reference tools"],
    [TEAL, "ST 2110-20/30, AES67, PTP", "Edges to the facility network and a common time", "live, no third-party test"],
  ], { rh: 0.56 });
}
{
  const s = slide(SEC[3], "The second half is about the content and the neighbours: loudness, lip sync, signal limits, metadata, security, time-addressable storage. R 143 is a self-assessment: 8 met, 18 partly, 1 open of 28.", 1.1);
  title(s, "Quality, content and contribution: what we took", "Standards 2 of 2", BLUE);
  grid(s, [[3.3, "Standard"], [5.4, "Used here for"], [3.43, "How checked"]], [
    [BLUE, "EBU R 128 / BS.1770", "Loudness and true peak in the measurement function", "live verdict"],
    [BLUE, "EBU R 37, R 103", "Lip-sync window; video signal limits, live and in file checks", "test vectors, live"],
    [BLUE, "EBU OGraf", "Graphics templates, also following picture-in-picture", "live tests"],
    [BLUE, "EBUCore (Tech 3293)", "Metadata export and import for assets", "official XML schema"],
    [BLUE, "EBU R 143", "Cybersecurity requirements", "self-assessment only"],
    [VIOLET, "TAMS API 8.2", "Record and replay by time (client side)", "mock server, no production store"],
    [TEAL, "SRT, RIST, ST 377-4/-41", "Contribution lines; audio channel labels in MXF", "software tests"],
  ], { rh: 0.56 });
}
{
  const s = slide(SEC[3], "This is the most useful slide for a standards audience. Careful wording: these are places where we did not find or did not adopt a standard that covers the need. If someone knows one, I want to hear it. Examples: NMOS registers and connects functions that already run; it does not start them. MXL moves media on a host; it does not decide who runs where.", 2.0);
  title(s, "What we had to build ourselves", "The gaps", ORANGE);
  grid(s, [[3.3, "Need"], [4.9, "What the standards we use give"], [3.93, "Our own part"]], [
    [ORANGE, "Start and place functions", "NMOS sees a function once it runs, not before", "orchestrator, host agent, function catalogue"],
    [ORANGE, "A production as one thing", "Connections one by one (IS-05)", "workflows: roles, wiring, settings, schedule"],
    [ORANGE, "Move or replace on air", "Switching a connection, not carrying state", "state export and import, media-ready signal"],
    [ORANGE, "Screens for operators", "Control parameters (IS-12), no operating surface", "each function brings its own web panel"],
    [ORANGE, "Keep productions apart", "MXL domains separate memory", "domain per workflow, rules, bridges"],
    [ORANGE, "Route by name and level", "Group hint tag in NMOS", "X/Y panel with video, audio and data levels"],
    [ORANGE, "Run it day to day", "Health status (BCP-008)", "alarms, timeline, support package, signed updates"],
  ], { rh: 0.56 });
  takeaway(s, "These are candidates for the next shared agreements, not claims to be the answer", ORANGE);
}
{
  const s = slide(SEC[3], "Also say what is missing. NMOS IS-10 authorisation is planned and not built: users and rights are our own model today. No company single sign-on, no Kubernetes, hardware fast paths only tested in software.", 0.9);
  title(s, "And what is not there", "Honest list", ORANGE);
  cards(s, [
    ["Identity", "NMOS IS-10 and company single sign-on are not implemented. Rights are an own model today.", ORANGE],
    ["Hardware", "RDMA and capture cards: several paths are verified in software only", VIOLET],
    ["Conformance", "Apart from IS-04 and IS-05 no official test tool run, and no certification at all", RED],
    ["Time-based data", "Data travels with the media, but is not yet a described, searchable layer", TEAL],
  ], { y: 1.8, h: 4.7, cols: 2, size: 18 });
}

divider(SEC[4], "4", "What you can see", "Engineering, operators, control room, support", TEAL, "Chapter four. Short: the live demo follows after the talk.");
const shot = (secs, kicker, head, notes, mins, file, alt, line) => {
  const s = slide(secs, notes, mins);
  title(s, head, kicker, TEAL);
  fit(s, file, 0.6, 1.65, 12.13, 4.85, alt);
  takeaway(s, line, TEAL);
};
shot(SEC[4], "Engineering view", "The facility as a picture", "Inside one running workflow: vision mixer, sound desk, two test cameras, a viewer. The line is a real IS-05 connection. Dots are video, audio and data ports.", 0.7, "flow-editor.png", "Flow editor with five functions and one connection", "A line on this canvas is an NMOS IS-05 connection");
shot(SEC[4], "MXL domains", "Productions kept apart", "Each zone is an MXL domain, a separate shared memory area. The workflow on the right is marked isolated and gets its own. The two demo zones are empty.", 0.7, "flow-domains.png", "Flow editor domain view with four MXL domain zones", "An isolated production gets its own shared memory domain");
{
  const s = slide(SEC[4], "Operators do not see graphs. They sign in, choose one of the productions assigned to them and get only the panels they may operate.", 0.9);
  title(s, "For operators: choose a job, get a console", "Operator view", TEAL);
  fit(s, "operator-landing.png", 0.6, 2.4, 4.3, 3.2, "Operator start page with three workflows to choose from");
  fit(s, "operator-console.png", 5.1, 1.65, 7.63, 4.85, "Operator console with sound desk and vision mixer");
  takeaway(s, "A browser is the control panel", TEAL);
}
shot(SEC[4], "Playout", "Several channels on one desk", "One overview for several playout channels, with common transport commands. The channels here are empty demo channels.", 0.5, "multichannel.png", "Multi-channel playout overview with two channels", "One operator, several channels");
shot(SEC[4], "Main control room", "Contribution lines as events", "A planned event with its lines: SRT and RIST, the house format they are converted to, and the A/V offset measurement. It goes from planned to test, on air and teardown. Demo data.", 0.8, "mcr-event.png", "MCR event with three contribution lines", "Plan, test, on air, tear down");
{
  const s = slide(SEC[4], "Running it. A self-test with an error code and what to do, and one time line of faults, changes and operations to answer the question what changed at two o'clock. The notices on this picture are real ones from my development machine.", 0.9);
  title(s, "When someone has to find the fault", "Support and timeline", TEAL);
  fit(s, "support.png", 0.6, 1.7, 5.95, 4.7, "Support self-test with notices and error codes");
  fit(s, "timeline.png", 6.75, 1.7, 5.98, 4.7, "Timeline of faults, changes and operations");
  takeaway(s, "Say what is wrong, what to do, and what changed before it", TEAL);
}
// 21
{
  const s = slide(SEC[4], "Resilience in plain words. Software fails; the question is what happens next. Also mention the limit: this has been shown on a small scale, not in a long on-air operation.", 0.8);
  title(s, "When something breaks", "Resilience", TEAL);
  cards(s, [
    ["Restart", "A function that stops is started again and gets its settings back", CYAN],
    ["Stand by", "A second instance waits and takes over", VIOLET],
    ["Move", "Start the new one first, switch when it is ready, stop the old one last", TEAL],
    ["Tell", "Say what is wrong and what to do, in words an operator understands", ORANGE],
  ], { y: 1.9, h: 3.8, size: 20 });
  takeaway(s, "Shown on a small scale, not yet proven in long on-air operation", TEAL);
}

divider(SEC[5], "5", "Why open", "And what it asks of us", ORANGE, "Chapter five: the message I want people to take home.");
// 23
{
  const s = slide(SEC[5], "Why open source matters here. Interoperability is proven in running code, not in a brochure. People can learn from it. A broadcaster can see what a requirement really costs before writing it into a tender. A vendor can test against it.", 1.5);
  title(s, "Why it matters that this is open", "The core message", ORANGE);
  cards(s, [
    ["See inside", "When something does not fit, you can find out why instead of waiting for an answer", CYAN],
    ["Learn", "Students, engineers and colleagues can try a whole facility on modest hardware", VIOLET],
    ["Test the standards", "Running code finds unclear wording and missing pieces, and that feedback improves the standards", TEAL],
    ["Ask better questions", "Broadcasters can try an idea before they write it into a requirement", ORANGE],
  ], { y: 1.8, h: 4.7, cols: 2, size: 18 });
}
// 24
{
  const s = slide(SEC[5], "Openness is not free. Licences of other components must be respected. Patents on some codecs are not covered by a software licence. And an open project without support is not something to put on air without your own checks. Said plainly.", 0.8);
  title(s, "Open does not mean free of effort", "The other side", ORANGE);
  cards(s, [
    ["Duties", "Licences of every component must be honoured. Codec patents are a separate matter.", ORANGE],
    ["No promises", "No sales, no support, no certification. Whoever uses it must test it.", RED],
    ["Care", "Security, updates and documentation are work that does not end", VIOLET],
  ], { y: 1.9, h: 3.8, size: 20 });
  takeaway(s, "It is not meant to replace professional products", ORANGE);
}
// 25
{
  const s = slide(SEC[5], "What is open: real hardware for fast network transfer and capture cards, interoperability with other implementations, company logins, structured time-based data. Then the invitation.", 0.9);
  title(s, "Where you can join in", "Invitation", ORANGE);
  cards(s, [
    ["Try", "Install it, break it, tell us where the explanation fails you", CYAN],
    ["Test together", "Connect your implementation of MXL or NMOS to ours", VIOLET],
    ["Bring hardware", "Fast networks and capture cards: several paths are verified in software only", TEAL],
    ["Shape", "Which open points should the community solve together?", ORANGE],
  ], { y: 1.8, h: 4.7, cols: 2, size: 18 });
}
// 26
{
  const s = slide(SEC[6], "Three sentences to close: open building blocks can carry a facility, with gaps we can name. Building it taught us more than reading. And it is more useful the more people look into it. ADD: repository address and contact.", 0.8);
  title(s, "Three things to take home", "Close");
  [["The open building blocks fit together, and the gaps can be named", CYAN], ["Building teaches what reading does not, especially where it fails", VIOLET], ["Open work gets better when others look into it", TEAL]].forEach(([t, acc], i) => {
    const y = 1.85 + i * 1.35;
    box(s, 1.2, y, 10.9, 1.1, acc);
    text(s, t, { x: 1.6, y, w: 10.2, h: 1.1, fontSize: 24, bold: true, valign: "middle" });
  });
  text(s, "Next: live demo", { x: 0.6, y: 6.2, w: 12.1, h: 0.7, fontSize: 32, bold: true, color: CYAN, align: "center" });
}

function writePreview(file) {
  const px = (v) => Math.round(v * 96);
  const pos = (e) => `position:absolute;left:${px(e.x)}px;top:${px(e.y)}px;width:${px(e.w)}px;height:${px(e.h)}px;`;
  const esc = (t) => String(t).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/\n/g, "<br>");
  const html = preview.map((els) => `<div class="s">` + els.map((e) => {
    if (e.kind === "box") return `<div style="${pos(e)}box-sizing:border-box;border:2px solid #${e.accent};border-radius:10px;background:#${e.fill}"></div>`;
    if (e.kind === "img") return `<img src="file://${e.p}" style="${pos(e)}">`;
    const body = Array.isArray(e.t) ? `<ul>${e.t.map((x) => `<li>${esc(x)}</li>`).join("")}</ul>` : esc(e.t);
    const v = e.valign === "middle" ? "center" : "flex-start";
    return `<div class="t" style="${pos(e)}justify-content:${v};color:#${e.color};font-size:${e.fontSize * 96 / 72}px;font-weight:${e.bold ? 700 : 400};font-style:${e.italic ? "italic" : "normal"};text-align:${e.align || "left"};letter-spacing:${e.charSpacing || 0}px"><div>${body}</div></div>`;
  }).join("") + "</div>").join("");
  fs.writeFileSync(file, `<meta charset="utf-8"><style>body{margin:0;background:#000;font-family:Carlito,Calibri,sans-serif;line-height:1.2}.s{position:relative;width:1280px;height:720px;overflow:hidden;background:#${BG};margin-bottom:8px}.t{display:flex;flex-direction:column}ul{margin:0;padding-left:24px}li{margin-bottom:13px}</style>${html}`);
}

(async () => {
  await pres.writeFile({ fileName: OUT });
  if (process.env.PREVIEW) writePreview(process.env.PREVIEW);
  console.log("written", OUT, "slides", preview.length, "planned minutes", Math.round(minutes * 10) / 10);
})();
