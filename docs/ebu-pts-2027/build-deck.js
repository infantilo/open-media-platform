// Tutorial EBU PTS, 27.01.2027 16:00-17:00 (60 min: ~38 Vortrag, 14 Demo, 8 Fragen). Folientext Englisch.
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
pres.title = "Open Media Platform: an open proof of concept for the EBU Dynamic Media Facility";
pres.author = "Peter Kindl (ORF)";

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

const shot = (secs, kicker, head, notes, mins, file, alt, line) => {
  const s = slide(secs, notes, mins);
  title(s, head, kicker, TEAL);
  fit(s, file, 0.6, 1.65, 12.13, 4.85, alt);
  takeaway(s, line, TEAL);
};
const SEC = ["Opening", "Story", "Building blocks", "What it does", "DMF v2", "How it was built", "Together", "Close"];
SEC.forEach((title) => pres.addSection({ title }));
const small = (s, t) => text(s, t, { x: 0.6, y: 7.05, w: 12.13, h: 0.3, fontSize: 10, color: DIM });
const todo = (s, t, y = 6.0) => { box(s, 0.6, y, 12.13, 0.55, "FFD54F", "3A3010"); text(s, t, { x: 0.8, y, w: 11.8, h: 0.55, fontSize: 14, bold: true, color: "FFD54F", valign: "middle" }); };
const std = (secs, kicker, head, accent, notes, mins) => { const s = slide(secs, notes, mins); title(s, head, kicker, accent); return s; };

// ---- Opening
{
  const s = slide(SEC[0], "Welcome to the tutorial. 60 minutes: about 38 minutes talk, 14 minutes demo, 8 minutes questions. Hard stop at the end. This is a proof of concept, not a product, and not a sales pitch.", 0.7);
  text(s, "EBU PTS 2027  ·  TUTORIAL", { x: 0.8, y: 0.8, w: 9, h: 0.4, fontSize: 14, bold: true, color: CYAN, charSpacing: 8 });
  text(s, "Open Media Platform: an open proof of concept for the EBU Dynamic Media Facility", { x: 0.8, y: 1.8, w: 11.5, h: 2.4, fontSize: 40, bold: true });
  text(s, "Peter Kindl  ·  ORF", { x: 0.8, y: 4.7, w: 10, h: 0.5, fontSize: 24, color: DIM });
  text(s, "github.com/infantilo/open-media-platform", { x: 0.8, y: 6.5, w: 10, h: 0.4, fontSize: 14, color: DIM });
}
{
  const s = std(SEC[0], "This hour", "What you get", CYAN, "Point out: interrupting is fine for understanding questions, discussion at the end.", 0.5);
  grid(s, [[2.2, "Part"], [7.5, "Content"], [2.43, "Minutes"]], [
    [CYAN, "Story", "Why OMP exists", "9"], [BLUE, "Building blocks", "Standards and open software, MXL, self describing functions", "8"],
    [TEAL, "What it does", "Functions, operation, monitoring and analysis", "6"], [VIOLET, "DMF v2", "What is covered, lifecycle, what is missing", "6"],
    [ORANGE, "Lessons, together", "AI assisted development, open source, appeal, ORF outlook", "9"], [CYAN, "Demo and questions", "Short live demo, then discussion", "14 + 8"],
  ]);
}
// ---- Story
divider(SEC[1], "1", "A short story", "From soldering to software, and back to building our own", CYAN, "Move briskly.");
{
  const s = std(SEC[1], "Where I come from", "A family of engineers", CYAN, "Personal opening: father sound engineer (Tonmeister), brother in IT, programming since age six, then Tonmeister studies at the music university, and many programs written along the way: sound and development have always belonged together for me.", 1.5);
  cards(s, [["At home", "Father: Tonmeister.\nBrother: IT.", CYAN], ["Age 6", "First programs.", VIOLET], ["Studies", "Tonmeister at the music university, writing many programs on the side.", TEAL], ["Since then", "Developer and sound engineer: both, never only one.", ORANGE]], { y: 2.0, h: 3.6, size: 20 });
}
{
  const s = std(SEC[1], "33 years", "Build it ourselves, buy it, and back?", CYAN, "When I started working, 33 years ago, analogue was turning digital. Before that it was normal to build your own hardware for your own needs. With digital there was suddenly a large market to choose from. That worked well for many years. My experience of recent years: products miss what daily operation needs, less engineering together with users, pressure to ship fast. This is my view, say it as such.", 2.0);
  [["Analogue", "Build the hardware to your own needs", CYAN], ["Digital", "A large market: choose what fits. Good for many years", TEAL], ["Recent years (my experience)", "Products drift from daily needs. Less development together with users. Ship fast.", ORANGE]].forEach(([h, b, a], i) => {
    const x = 0.6 + i * 4.15; box(s, x, 2.3, 3.7, 3.2, a);
    text(s, h, { x: x + 0.2, y: 2.55, w: 3.3, h: 0.9, fontSize: 22, bold: true, color: a }); text(s, b, { x: x + 0.2, y: 3.6, w: 3.3, h: 1.8, fontSize: 18 });
    if (i < 2) arrow(s, x + 3.75, 3.7, 0.35);
  });
}
{
  const s = std(SEC[1], "Why this matters now", "Budgets shrink, dependencies stay", ORANGE, "Evidence, not opinion. Funding cuts are public EBU statements from October 2026. The dependency theme is on this seminar's own agenda, and the DMF white paper names the risk of vendor lock-in as a reason for its layered model. I have no industry-wide figure for licence and support cost development: say so. Ask the room who sees it.", 2.0);
  cards(s, [
    ["Money", "Ireland: agreed RTÉ funding to be cut by EUR 20 million.\nFlanders: proposed VRT cuts of up to EUR 10 million by 2029; VRT already receives 31.5% less than 20 years ago.", RED],
    ["Dependency", "“Every time we rely on third-party IP solutions, we strengthen the big-tech model.” (J. Sánchez Pérez, RTVE, opinion piece)", ORANGE],
    ["Named in the architecture", "DMF v2: interoperable interfaces across six layers “to reduce the risk of vendor lock-in and stimulate a multi-vendor economy.”", CYAN],
  ], { y: 1.8, h: 4.3, size: 18 });
  takeaway(s, "Licences and service agreements are fixed costs. Under savings pressure they bite first (my experience).", ORANGE);
  small(s, "Sources: ebu.ch/news 8 Oct 2026 (RTÉ), 1 Oct 2026 (VRT); tech.ebu.ch/news 8 Oct 2026 (RTVE); EBU DMF Reference Architecture v2.0, April 2026.");
}
{
  const s = std(SEC[1], "The facility question", "Renew SDI, or move to IP?", VIOLET, "Many broadcasters stood here around five years ago: renew an SDI installation or move to IP. ST 2110 was young. Many chose a bridge solution. ST 2110 is very good for long distance and point to point; for a whole facility it still leaves us pooling dedicated hardware. DMF with MXL addresses that: share compute, exchange media in memory. Phrase it as our situation and view, not as a verdict on ST 2110.", 1.5);
  cards(s, [
    ["Then", "SDI at end of life, ST 2110 still young. Many of us chose a transition solution.", DIM],
    ["ST 2110", "Strong at the edges: long distance, point to point. Inside a facility, hardware is still bought and pooled per function.", CYAN],
    ["DMF + MXL", "Functions are software on shared hosts and exchange media in shared memory. ST 2110 stays at the boundary.", TEAL],
  ], { y: 1.9, h: 3.8, size: 20 });
}
{
  const s = std(SEC[1], "What changed", "Creative people can be dev-ops again", VIOLET, "Often creative people had an idea and no development resources, so the project did not happen. AI coding tools change that. They do not replace knowing the job and verifying the result.", 1.0);
  cards(s, [["Before", "Good idea, no development capacity: the project is not done.", DIM], ["Today", "AI assisted development: the person who knows the job can build, if they can verify.", CYAN]], { y: 2.0, h: 3.4, size: 22 });
}
{
  const s = std(SEC[1], "The question", "Can open source meet my daily needs?", CYAN, "The question and the four rules I set. 100 percent standards is the aim: where no standard covers a need, I built my own part and say so (see the gaps later).", 1.0);
  cards(s, [["Reinvent nothing", "The wheel is already round.", CYAN], ["No licences needed", "Runs without paying for a key.", VIOLET], ["100% open source", "And it stays that way.", TEAL], ["Standards first", "Compatibility before cleverness. Own parts only where nothing covers the need.", ORANGE]], { y: 2.0, h: 3.6, size: 19 });
}
{
  const s = std(SEC[1], "The development machine", "An 8 year old Acer Chromebook", TEAL, "All of it was developed on this machine, in the Linux environment of ChromeOS (Crostini, Debian 12), about 6 GB of memory. If it runs here, it runs almost anywhere. Be fair: this says nothing about production performance, 1080p50 workloads need real servers.", 0.8);
  cards(s, [["8 years old", "A consumer Chromebook, ~6 GB RAM, Linux (Crostini)", TEAL], ["The effect", "Forced to be economical. If it runs here, it runs almost anywhere.", CYAN], ["The limit", "Proof of function, not of performance. Real workloads need real hosts.", ORANGE]], { y: 2.0, h: 3.4, size: 20 });
}
// ---- Building blocks
divider(SEC[2], "2", "Building blocks", "Planning felt like a child with a box of toy bricks", BLUE, "EBU, SMPTE and AMWA offer a great many bricks. The work is putting them together.");
{
  const s = std(SEC[2], "Standards bricks", "What each one is used for", BLUE, "Pick three or four rows, do not read the table. Only IS-04 and IS-05 are run against the official AMWA test tool. No certification anywhere.", 2.0);
  grid(s, [[3.6, "Brick"], [5.6, "Used for"], [2.93, "How checked"]], [
    [BLUE, "NMOS IS-04 / IS-05", "Functions announce themselves; every connection", "AMWA test tool, CI"],
    [BLUE, "NMOS IS-08, BCP-002", "Audio channel mapping, grouping", "own tests"],
    [BLUE, "BCP-007-03, BCP-008, BCP-003-01", "MXL as NMOS transport, health status, TLS", "schema, live"],
    [VIOLET, "MXL v1.1.0", "Video, audio, data on one host", "MXL reference tools"],
    [TEAL, "ST 2110-20/30, AES67, PTP", "Edges and common time", "live only"],
    [TEAL, "SRT, RIST", "Contribution lines", "software tests"],
    [ORANGE, "EBU R 128, R 37, R 103, OGraf", "Loudness, lip sync, signal limits, graphics", "vectors, live"],
    [ORANGE, "EBUCore, R 143, TAMS 8.2", "Metadata, security, time addressable store", "schema, self check, mock"],
  ], { rh: 0.5, size: 14 });
}
{
  const s = std(SEC[2], "Software bricks", "Open source, nothing to license", BLUE, "Mention: codec patents are separate from software licences.", 1.0);
  grid(s, [[3.6, "Component"], [8.53, "Job in OMP"]], [
    [VIOLET, "MXL SDK", "Media exchange in shared memory"], [CYAN, "GStreamer, FFmpeg", "Media processing in the functions and for files"],
    [TEAL, "Rust, Go, TypeScript", "Media functions, orchestrator, browser UI"], [BLUE, "nmos-cpp registry, NATS", "NMOS registration and query, events"],
    [ORANGE, "PostgreSQL, etcd", "State and configuration, redundant"], [CYAN, "Podman, Linux", "Containers and processes on ordinary hosts"],
  ], { rh: 0.56, size: 16 });
}
{
  const s = std(SEC[2], "Architecture", "Where the bricks sit", BLUE, "Control and media are separate. Blue: agreed elsewhere. Orange: built here.", 1.5);
  const row = (y, label, parts) => {
    text(s, label, { x: 0.6, y, w: 2.3, h: 1.05, fontSize: 17, bold: true, color: DIM, valign: "middle" });
    const w = (9.8 - 0.15 * (parts.length - 1)) / parts.length;
    parts.forEach(([t, acc], i) => { const x = 2.93 + i * (w + 0.15); box(s, x, y, w, 1.05, acc); text(s, t, { x: x + 0.08, y, w: w - 0.16, h: 1.05, fontSize: 15, align: "center", valign: "middle" }); });
  };
  row(1.7, "Operate", [["Browser consoles\n(own)", ORANGE], ["Flow editor, workflows\n(own)", ORANGE], ["EBU OGraf\ntemplates", BLUE]]);
  row(2.9, "Control", [["NMOS IS-04\nregistry", BLUE], ["NMOS IS-05\nconnect", BLUE], ["Orchestrator: place,\nsupervise, move (own)", ORANGE], ["Rights and audit\n(own)", ORANGE]]);
  row(4.1, "Media", [["MXL\nshared memory", BLUE], ["ST 2110, AES67", BLUE], ["SRT, RIST", BLUE], ["Gateways\n(own)", ORANGE]]);
  row(5.3, "Host", [["PTP time", BLUE], ["Linux, containers", BLUE], ["Host agent\n(own)", ORANGE]]);
  takeaway(s, "Blue: agreed elsewhere  ·  Orange: built here", BLUE);
}
{
  const s = std(SEC[2], "MXL", "A shared table instead of passing copies", VIOLET, "One writes a grain with its time stamp into shared memory, any number read it. Between hosts the network takes over.", 1.0);
  box(s, 0.8, 2.6, 2.7, 1.6, CYAN); text(s, "Function\nwrites a grain", { x: 0.8, y: 2.6, w: 2.7, h: 1.6, fontSize: 18, align: "center", valign: "middle" });
  arrow(s, 3.7, 3.23, 0.8, CYAN); box(s, 4.7, 2.0, 3.9, 2.8, VIOLET); text(s, "Shared memory\n\nthe grain lies here once,\nwith its time stamp", { x: 4.7, y: 2.0, w: 3.9, h: 2.8, fontSize: 20, bold: true, align: "center", valign: "middle" });
  arrow(s, 8.8, 3.23, 0.8, TEAL); ["Mixer reads", "Monitor reads", "Recorder reads"].forEach((n, i) => { const y = 1.9 + i * 1.05; box(s, 9.8, y, 2.7, 0.85, TEAL); text(s, n, { x: 9.8, y, w: 2.7, h: 0.85, fontSize: 18, align: "center", valign: "middle" }); });
  takeaway(s, "Asynchronous exchange, time travels with the media", VIOLET);
}
{
  const s = std(SEC[2], "Self describing", "The orchestrator can stay “dumb”", CYAN, "Key design point. A function says what it is, which inputs and outputs it has, which parameters and methods, and brings its own panel. The orchestrator has no code for a particular function type to show or control it. Honest: IS-12/14 are the model for this, they are not implemented; our descriptor is our own.", 1.5);
  cards(s, [["Who am I", "NMOS IS-04: node, senders, receivers, formats", CYAN], ["What can I do", "Own descriptor: parameters and methods (modelled on the idea of IS-12/14, not an implementation of them)", VIOLET], ["How to operate me", "The function brings its own web panel", TEAL]], { y: 1.9, h: 3.8, size: 20 });
  takeaway(s, "Add a function: the orchestrator does not need to learn it", CYAN);
}
// ---- What it does
divider(SEC[3], "3", "What it can do today", "58 entries in the function catalogue", TEAL, "Numbers measured early December 2026. Re-measure before the talk.");
{
  const s = std(SEC[3], "Functions", "From camera to playout", TEAL, "Do not list everything.", 1.0);
  cards(s, [["In and out", "ST 2110, AES67, SRT, RIST, WebRTC phone camera, HLS, capture card, RDMA gateway", CYAN], ["Live production", "Video mixer, audio mixer, low latency studio mixer, multiviewer, graphics (OGraf), intercom, PTZ, GPIO, MIDI", VIOLET], ["Playout and radio", "Channel player, playout automation, radio automation, SCTE-35", TEAL], ["Files and time", "Recorder, TAMS, file intake and QC, process engine, rough cut", ORANGE]], { y: 1.8, h: 4.7, cols: 2, size: 18 });
}
shot(SEC[3], "Engineering", "A production as a graph", "A line is an IS-05 connection.", 0.7, "flow-editor.png", "Flow editor", "Save it as a workflow: roles, wiring, settings, schedule");
{
  const s = std(SEC[3], "Operation", "Operators get consoles, not graphs", TEAL, "Rights decide what appears.", 0.7);
  fit(s, "operator-landing.png", 0.6, 2.4, 4.3, 3.2, "Operator start page"); fit(s, "operator-console.png", 5.1, 1.65, 7.63, 4.85, "Operator console");
  takeaway(s, "A browser is the control panel", TEAL);
}
shot(SEC[3], "Main control room", "Contribution lines as events", "Plan, test, on air, tear down. Demo data.", 0.6, "mcr-event.png", "MCR event", "Plan, test, on air, tear down");
{
  const s = std(SEC[3], "First and second level support", "Monitoring and analysis are part of the platform", TEAL, "Not an add on. First level: what is wrong and what to do, in plain words with an error code. Second level: what changed before it, flow inspection, measurement, support package.", 1.5);
  grid(s, [[3.0, "Level"], [9.13, "Built in"]], [
    [CYAN, "1st: operator", "Alarms with cause and action, health per function (BCP-008), self test with error codes, viewer and multiviewer"],
    [VIOLET, "2nd: engineering", "Time line of faults, changes and operations; MXL flow view; scope, loudness and lip sync; host and network monitoring; support package"],
    [TEAL, "Resilience", "Restart with settings, standby instance, move before stop. Shown at small scale only."],
  ], { rh: 1.05, size: 16 });
  fit(s, "timeline.png", 0.6, 5.35, 6.0, 1.7, "Timeline"); fit(s, "support.png", 6.75, 5.35, 5.98, 1.7, "Support self test");
}
// ---- DMF v2
divider(SEC[4], "4", "DMF Reference Architecture v2.0", "April 2026: what we implemented, honestly", VIOLET, "This is a self assessment, not a conformance statement. The white paper is a reference architecture, there is no certification for it.");
{
  const s = std(SEC[4], "Six layers", "Coverage by layer (self assessment)", VIOLET, "Container platform: DMF gives Kubernetes as an example; we use Podman and our own orchestration. Media functions: DMF says stateless; our functions hold state which the orchestrator saves and restores. That is a real difference, say it.", 1.8);
  grid(s, [[3.1, "DMF layer"], [1.5, "State"], [7.53, "In OMP"]], [
    [BLUE, "Infrastructure", "partly", "Ordinary hosts, PTP and host sensors monitored; no energy accounting, no hardware provisioning"],
    [BLUE, "Host platform", "partly", "Installer (also offline), host agent; no infrastructure as code"],
    [BLUE, "Container platform", "partly", "Podman and own orchestration; no Kubernetes"],
    [TEAL, "Media exchange", "mostly", "MXL, domains per production; between hosts RDMA tested in software only"],
    [TEAL, "Media functions", "mostly", "58 catalogue entries, NMOS; not stateless in the DMF sense, no licence management"],
    [TEAL, "Application and UI", "mostly", "Browser consoles, role based rights; no single sign-on"],
  ], { rh: 0.65, size: 14 });
}
{
  const s = std(SEC[4], "Media workload lifecycle", "A workflow is our media workload", VIOLET, "DMF stages: design, plan, provision, configure, operate, finalise and review, with monitor and update at the centre.", 1.8);
  grid(s, [[3.1, "DMF stage"], [5.7, "In OMP"], [3.33, "Open"]], [
    [CYAN, "Design", "Flow editor, workflow with roles and templates", ""], [CYAN, "Plan", "Schedule, host selection by load", "no capacity or licence reservation"],
    [CYAN, "Provision", "Host agents start containers and processes", "no OS or cluster provisioning"], [CYAN, "Configure", "Parameters and IS-05 wiring from the workflow", ""],
    [CYAN, "Operate", "Consoles, rights, change on air, move, standby", "small scale only"], [CYAN, "Finalise & review", "Stop keeps settings; time line and as-run", "no guided review step"],
    [ORANGE, "Monitor & update", "Alarms, health, signed update packages", "no CI/CD of a facility"],
  ], { rh: 0.5, size: 14 });
}
{
  const s = std(SEC[4], "Four verticals and the gaps", "Orchestration, control, monitoring, security", ORANGE, "DMF suggests TLS 1.3 and OAuth2/JWT or at least as secure. We have TLS/mTLS and own JWT based sign in; no OAuth2, no NMOS IS-10, no SSO. Then the gaps that no standard we use covers: these are candidates for common work.", 1.8);
  cards(s, [["Covered by own parts", "Orchestration (start, place, move), monitoring, audit, isolation of productions", TEAL], ["Security: partial", "TLS and mTLS, token sign in, roles. No OAuth2 / IS-10, no SSO, no zero trust claim.", ORANGE], ["No agreement found yet", "Starting and placing functions; a production as one object; state hand over when moving; operator panels", RED]], { y: 1.9, h: 3.9, size: 19 });
  takeaway(s, "The DMF paper itself lists open topics: multi cluster, resilience, dynamic connections", ORANGE);
}
// ---- How it was built
divider(SEC[5], "5", "How it was built, and what I learned", "Development with AI", ORANGE, "");
{
  const s = std(SEC[5], "The method", "Plan, work packages, end to end proof", ORANGE, "First AI as a code assistant, then more trust, now almost only AI coding. I make the plan; a large model (Opus) works it out into packages of one to two hours. A package is done only when verified; compiling and unit tests are not enough: the function must start, stop and be controlled, video must go through with checked quality and timing, inside the complete OMP stack.", 2.0);
  ["I plan\nwhat and why", "Large model:\npackages of 1-2 h", "Implement\none package", "Verify end to end\nin the full stack", "Only then\nthe next one"].forEach((n, i) => { const x = 0.6 + i * 2.52, a = [CYAN, VIOLET, BLUE, TEAL, ORANGE][i]; box(s, x, 2.2, 2.05, 1.7, a); text(s, n, { x: x + 0.05, y: 2.2, w: 1.95, h: 1.7, fontSize: 16, bold: true, align: "center", valign: "middle" }); if (i < 4) arrow(s, x + 2.1, 2.88, 0.37); });
  text(s, ["Starts, stops and can be controlled", "Media passes; picture, sound and timing are measured", "Honest status: what was not verified is written down"], { x: 1.2, y: 4.4, w: 11, h: 2.0, fontSize: 20 });
  takeaway(s, "Since 3 July 2026: ~1,700 commits, ~490,000 lines, ~4,700 automated tests. A number is not a quality seal.", ORANGE);
}
{
  const s = std(SEC[5], "Lessons", "What went wrong, and what it taught", ORANGE, "All real. The fourth was measured in December 2026: reloading a clip on one player channel gives 160 to 240 ms without new picture; two channels with preload and a timed start were frame accurate.", 2.0);
  cards(s, [["All green, and it failed", "The first update for a second machine was refused although every test passed.\nTest on a machine you did not build on.", RED], ["Time is the hard part", "Reloading one player: 160-240 ms gap. Preload on a second one and start at a set time: frame accurate.\nMeasure, do not assume.", ORANGE], ["Black, no reason", "A mixer sometimes stayed black after a cold start. Watchdog and logs came before the explanation.\nMake failures visible.", VIOLET], ["AI needs a referee", "It can be confidently wrong. Written checks and real signals decide, not the explanation.", CYAN]], { y: 1.8, h: 4.9, cols: 2, size: 17 });
}
// ---- Together
divider(SEC[6], "6", "Open, and together", "Why open source, and an appeal", CYAN, "");
{
  const s = std(SEC[6], "Why open source", "See inside, learn, test the standards", CYAN, "And the duties: licences of all components, codec patents, no support, no certification, test yourself.", 1.2);
  cards(s, [["See inside", "Find out why something does not fit", CYAN], ["Learn", "A whole facility on modest hardware", VIOLET], ["Test the standards", "Running code finds unclear wording and gaps", TEAL], ["Not free of effort", "Licences, codec patents, security, updates. No sales, no support, no certification.", ORANGE]], { y: 1.8, h: 4.7, cols: 2, size: 19 });
}
{
  const s = std(SEC[6], "An appeal to this room", "Build together, not each for ourselves", ORANGE, "The central message. Many of us solve the same problems with the same budgets. EBU has started: MXL, DMF, the Open Live Production Cloud group (announced October 2026). Proposal: exchange media functions and microservices. Present these four as proposals for discussion, not as an agreed plan.", 2.0);
  grid(s, [[4.2, "Proposal"], [7.93, "What it would mean"]], [
    [CYAN, "A common media function contract", "How a function describes, starts, reports health and keeps state"],
    [VIOLET, "A shared catalogue", "Members publish functions and microservices others can run"],
    [TEAL, "Interop days with real signals", "Connect our implementations, publish what failed"],
    [ORANGE, "Write down the gaps together", "Turn missing agreements into input for DMF, JT-DMF and AMWA"],
  ], { rh: 0.8, size: 16 });
  takeaway(s, "One member's function should run in another member's facility", ORANGE);
}
{
  const s = std(SEC[6], "Outlook", "Proof of concept at ORF", TEAL, "TO BE FILLED by the speaker: scope, use case, time frame, what will be measured. Do not announce anything that is not approved at ORF.", 1.0);
  cards(s, [["Scope", "[which production / use case]", TEAL], ["Questions to answer", "[e.g. operation, timing on real hosts, 1st/2nd level support, security]", CYAN], ["Time frame", "[when, and what we will report back to the EBU community]", VIOLET]], { y: 1.9, h: 3.6, size: 20 });
  todo(s, "TO DO before the talk: fill in and get ORF approval.");
}
// ---- Close
{
  const s = std(SEC[7], "Live demo, 14 minutes", "Watch for these four things", CYAN, "Plan: 1) start a workflow (3 min), 2) functions announce themselves, connect by drag, mix (4 min), 3) operator console (3 min), 4) stop a function and watch alarm and recovery (3 min), 1 min buffer. Have a recorded video as fallback. Start the demo no later than minute 38.", 14);
  ["Start a production from a workflow", "Functions appear by themselves and get connected", "The operator's view of the same production", "Break something: alarm, cause, recovery"].forEach((t, i) => { const y = 1.8 + i * 1.12; box(s, 1.2, y, 10.9, 0.95, [CYAN, VIOLET, TEAL, ORANGE][i]); text(s, `${i + 1}.  ${t}`, { x: 1.6, y, w: 10.2, h: 0.95, fontSize: 22, valign: "middle" }); });
}
{
  const s = std(SEC[7], "Close", "Three things to take home", CYAN, "Then questions, 8 minutes. Hard stop at 60.", 8);
  [["The open bricks fit together, and the gaps can be named", CYAN], ["Those who know the job can build again, if they verify", VIOLET], ["Let's build and share it together", TEAL]].forEach(([t, acc], i) => { const y = 1.85 + i * 1.3; box(s, 1.2, y, 10.9, 1.05, acc); text(s, t, { x: 1.6, y, w: 10.2, h: 1.05, fontSize: 24, bold: true, valign: "middle" }); });
  text(s, "github.com/infantilo/open-media-platform  ·  Questions?", { x: 0.6, y: 6.1, w: 12.1, h: 0.7, fontSize: 26, bold: true, color: CYAN, align: "center" });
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
