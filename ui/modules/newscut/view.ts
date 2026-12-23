// Tab „News Cut“: Projektliste → Editor (Material, Quellplayer mit Marken, Vorschau, Zeitleiste). Die Schnittlogik liegt
// in logic.ts; gespeichert wird nur ausdrücklich.
import { apiFetch, confirmDialog, dateLocale, deckTabRegister, deckTabUnregister, showToast, t } from "../host.ts";
import type { AdapterLayout, LayoutContext, StreamDeckAdapter } from "../../shell/streamdeck/adapter.ts";
import { layoutNewsCut, type NcAct, type NcDeckState, type NcLayout } from "./deck-logic.ts";
import { clipVolume, laneAt } from "./live-logic.ts";
import { GaplessAudio, unlockAudio } from "./gapless-audio.ts";
import { buildFields, defaultsOf, type FieldEditor } from "../../kit/gfx-fields.ts";
import { addStep, changeGfx, fmtDur, type Gfx, gfxEnd, gfxRows, parseSteps, restoreGfx } from "./gfx-logic.ts";
import { GfxOverlay } from "./gfx-preview.ts";
import { API, ensureSigned, mediaUrl } from "./ext.ts";
import { fetchPreview, listTemplates, rendererAvailable, setProvider, type Template } from "./gfx-source.ts";
import "../ograf-editor/library.ts"; // <omp-ograf-library>: derselbe Vorlagen-Editor wie im Grafik-Node
import {
  change,
  type Clip,
  clipEnd,
  clipLen,
  insert,
  overwrite,
  move,
  remove,
  segmentFor,
  timecode,
  timelineLength,
  trim,
  type Track,
  TRACKS,
  unlink,
} from "./logic.ts";

interface Rate {
  num: number;
  den: number;
}
interface Source {
  ref: string;
  title: string;
  growing?: boolean;
  frames: number;
  rate: Rate;
  audioStreams: number;
}
interface Project {
  id: string;
  title: string;
  rate: Rate;
  width: number;
  height: number;
  doc: { clips: Clip[]; graphics?: Gfx[] };
  revision: number;
  updatedBy: string;
  updatedAt: string;
}
interface Job {
  id: string;
  profile: string;
  state: "queued" | "running" | "done" | "failed";
  progress?: number;
  error?: string;
  assetId?: string;
  revision: number;
}
interface ProjectData {
  project: Project;
  sources: Record<string, Source>;
  problems: string[] | null;
  directBlockers: string[] | null;
  renders: Job[];
}
interface Proxy {
  key: string;
  state: "queued" | "running" | "done" | "error";
  frames: number;
  segFrames: number;
  verified: boolean;
  error?: string;
}

import { type FocusArea, type KeyAction, keyAction, nextCut, nextRate } from "./keys-logic.ts";
const FORMATS: [string, number, number, number, number][] = [
  ["1080p25", 25, 1, 1920, 1080],
  ["1080p50", 50, 1, 1920, 1080],
  ["720p50", 50, 1, 1280, 720],
  ["1080p29.97", 30000, 1001, 1920, 1080],
  ["1080p30", 30, 1, 1920, 1080],
];

function el<K extends keyof HTMLElementTagNameMap>(tag: K, css = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (css) e.style.cssText = css;
  if (text) e.textContent = text;
  return e;
}
function btn(text: string, role: string, onClick: () => void): HTMLButtonElement {
  const b = el("button", "", text);
  b.type = "button";
  b.setAttribute("data-role", role);
  b.addEventListener("click", onClick);
  return b;
}
const DIM = "color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);";
const BOX = "border:1px solid var(--omp-border);border-radius:0;padding:8px;box-sizing:border-box;min-width:0;";
const ROW = "display:flex;gap:6px;align-items:center;flex-wrap:wrap;";
// Spalte, die ihre Höhe vom Bereich bekommt (Kinder mit flex:1 schrumpfen statt die Seite zu verlängern).
const COL = "display:flex;flex-direction:column;min-height:0;";
// Bildfläche im Seitenverhältnis 16:9, so groß wie der Platz in Breite UND Höhe hergibt (Container-Einheiten): füllt das Fenster, ohne zu scrollen.
function fitScreen(...children: HTMLElement[]): { slot: HTMLElement; screen: HTMLElement } {
  const slot = el("div", "flex:1;min-height:50px;container-type:size;display:flex;align-items:center;justify-content:center;");
  const screen = el("div", "position:relative;width:min(100cqw, calc(100cqh * 16 / 9));aspect-ratio:16/9;");
  screen.append(...children);
  slot.append(screen);
  return { slot, screen };
}
const uid = () => Math.random().toString(36).slice(2, 10) + Date.now().toString(36).slice(-4);

async function call<T>(method: string, path: string, body?: unknown): Promise<{ ok: boolean; status: number; data: T; error: string }> {
  try {
    const blob = body instanceof Blob;
    const res = await apiFetch(`${API}${path}`, {
      method,
      headers: body === undefined || blob ? undefined : { "Content-Type": "application/json" },
      body: body === undefined ? undefined : blob ? body : JSON.stringify(body),
    });
    const data = (await res.json().catch(() => ({}))) as T & { error?: string; problems?: string[] };
    return { ok: res.ok, status: res.status, data, error: data.problems?.join(" · ") || data.error || `HTTP ${res.status}` };
  } catch (e) {
    return { ok: false, status: 0, data: {} as T, error: String(e) };
  }
}
const toastError = (text: string) => showToast(t("nc.error", { p0: text }));

function download(name: string, data: unknown) {
  const a = document.createElement("a");
  a.href = URL.createObjectURL(new Blob([JSON.stringify(data, null, 2)], { type: "application/json" }));
  a.download = name.replace(/[^\w.-]+/g, "_");
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(a.href), 5000);
}

// Quellplayer: spielt die Proxy-Stücke nacheinander und rechnet in Bildern der Quelle.
class SegmentPlayer {
  video = el("video", "width:100%;aspect-ratio:16/9;background:#000;display:block;");
  frame = 0;
  #index = -1;
  #time = 0;
  #proxy: Proxy | null = null;
  #rate: Rate = { num: 25, den: 1 };
  onFrame: () => void = () => {};

  constructor() {
    this.video.preload = "auto";
    this.video.setAttribute("data-role", "nc-source-video");
    this.video.addEventListener("timeupdate", () => {
      if (!this.#proxy || this.video.paused) return;
      this.frame = this.#index * this.#proxy.segFrames + Math.floor(this.video.currentTime * this.#fps() + 0.001);
      this.onFrame();
    });
    this.video.addEventListener("ended", () => {
      if (!this.#proxy) return;
      const next = (this.#index + 1) * this.#proxy.segFrames;
      if (next < this.#proxy.frames) {
        this.seek(next);
        void this.video.play().catch(() => {}); // sofort wieder angehalten: kein Fehler
      }
    });
  }
  #fps = () => this.#rate.num / this.#rate.den;
  load(proxy: Proxy, rate: Rate) {
    const other = this.#proxy?.key !== proxy.key;
    this.#proxy = proxy;
    this.#rate = rate;
    if (other) {
      this.#index = -1;
      this.frame = 0;
    }
    if (this.#index < 0 && proxy.frames > 0) this.seek(this.frame);
  }
  clear() {
    this.#proxy = null;
    this.#index = -1;
    this.frame = 0;
    this.video.removeAttribute("src");
    this.video.load();
  }
  seek(frame: number) {
    const p = this.#proxy;
    if (!p || p.frames === 0) return;
    this.frame = Math.max(0, Math.min(p.frames - 1, Math.round(frame)));
    const { index, local } = segmentFor(this.frame, p.segFrames);
    this.#time = (local + 0.5) / this.#fps(); // Bildmitte
    if (index !== this.#index) {
      if (this.#index >= 0) this.#holdLastFrame();
      this.#index = index;
      this.video.src = mediaUrl(`${p.key}/${index}.mp4`);
      this.video.addEventListener("loadedmetadata", () => (this.video.currentTime = this.#time), { once: true });
    } else {
      this.video.currentTime = this.#time;
    }
    this.onFrame();
  }
  // Beim Stückwechsel zeigt das Video kurz Schwarz, bis das neue Stück ein Bild hat: das letzte Bild als Platzhalter (poster) halten.
  #holdLastFrame() {
    const v = this.video;
    if (v.readyState < 2 || !v.videoWidth) return;
    try {
      this.#canvas ??= document.createElement("canvas");
      this.#canvas.width = v.videoWidth;
      this.#canvas.height = v.videoHeight;
      this.#canvas.getContext("2d")!.drawImage(v, 0, 0);
      v.poster = this.#canvas.toDataURL("image/jpeg", 0.8);
    } catch { /* Platzhalter ist nur Schönheit */ }
  }
  #canvas: HTMLCanvasElement | null = null;
  toggle() {
    if (this.video.paused) void this.video.play().catch(() => {});
    else this.video.pause();
  }
}

// Eine Tonspur der Live-Vorschau: Proxy-Ton (Material) oder Voice-over-Datei.
class LiveLane {
  seg = new SegmentPlayer();
  audio = new Audio();
  // Material-Ton: zwei Elemente im Wechsel, damit an den Stückgrenzen des Proxys keine Lücke entsteht
  mat = new GaplessAudio((key, seg) => mediaUrl(`${key}/${seg}.mp4`));
  constructor() {
    this.audio.preload = "auto";
  }
  stop() {
    this.seg.video.pause();
    this.audio.pause();
    this.mat.pause();
  }
  clear() {
    this.stop();
    this.seg.clear();
    this.mat.clear();
    this.audio.removeAttribute("src");
  }
}

// Pegelanzeige fürs Mikrofon: Spitzenwert in dBFS (−60 … 0), Farbe grün / gelb ab −12 / rot ab −3, Anzeige mit Haltezeit.
function startMeter(stream: MediaStream, bar: HTMLElement, text: HTMLElement): () => void {
  const ctx = new AudioContext();
  const an = ctx.createAnalyser();
  an.fftSize = 2048;
  ctx.createMediaStreamSource(stream).connect(an);
  const buf = new Float32Array(an.fftSize);
  let raf = 0, hold = -Infinity, holdAt = 0;
  const tick = () => {
    an.getFloatTimeDomainData(buf);
    let peak = 0;
    for (const v of buf) peak = Math.max(peak, Math.abs(v));
    const db = peak > 0 ? 20 * Math.log10(peak) : -Infinity;
    const now = performance.now();
    if (db >= hold || now - holdAt > 1500) {
      hold = db;
      holdAt = now;
    }
    bar.style.width = `${Math.max(0, Math.min(100, (db + 60) / 60 * 100))}%`;
    bar.style.background = db >= -3 ? "#ef5350" : db >= -12 ? "#fdd835" : "#43a047";
    text.textContent = Number.isFinite(hold) ? `${hold.toFixed(1)} dB` : "−∞ dB";
    raf = requestAnimationFrame(tick);
  };
  tick();
  return () => {
    cancelAnimationFrame(raf);
    void ctx.close();
    bar.style.width = "0";
    text.textContent = "";
  };
}

class NewsCutView extends HTMLElement {
  #data: ProjectData | null = null;
  #sources = new Map<string, Source>();
  #dirty = false;
  #selected = "";
  // Rückgängig/Wiederholen: Stände der Zeitleiste (je Änderung einer, auch über Speichern hinweg)
  #undo: Clip[][] = [];
  #redo: Clip[][] = [];
  #lastClips: Clip[] = [];
  // Bereich, auf den die Tastatur wirkt (zuletzt angeklickt, im Kopf des Bereichs markiert)
  #focus: FocusArea = "source";
  #focusBoxes: Partial<Record<FocusArea, HTMLElement>> = {};
  #playButton: HTMLButtonElement | null = null;
  #playingBoxes: { source?: HTMLElement; output?: HTMLElement; live?: HTMLElement } = {};
  #cursor = 0;
  #current: Source | null = null;
  #markIn = 0;
  #markOut = 0;
  #player = new SegmentPlayer();
  #proxyTimer: ReturnType<typeof setTimeout> | undefined;
  #jobTimer: ReturnType<typeof setTimeout> | undefined;
  #recorder: MediaRecorder | null = null;
  // Live-Vorschau der Zeitleiste (ohne Rendern): Bildspur im Monitor, Tonspuren in eigenen Playern.
  #live: { raf: number; t0: number; f0: number; f: number; muted: boolean; cur: Record<string, string>; synced: Record<string, number>; a1: LiveLane; a2: LiveLane } | null = null;
  #liveButton: HTMLButtonElement | null = null;
  #scale = 1;
  // Pegelanzeige der Voice-over-Aufnahme (feste Größe, springt nicht)
  #meterBar = el("div", "height:100%;width:0;background:#43a047;");
  #meterText = el("span", DIM + "display:inline-block;width:5.5em;text-align:right;font-family:ui-monospace,monospace;");
  #meterStop: (() => void) | null = null;
  #previewShown = "";
  #previewRev = -1;
  // Überlagerung der Ausgabe, wenn die gerenderte Vorschau nicht (mehr) zur Zeitleiste passt (Overlay: kein Layoutsprung)
  #outStale = el("div", "position:absolute;left:0;right:0;top:0;padding:6px 8px;display:none;gap:8px;align-items:center;flex-wrap:wrap;background:rgba(0,0,0,0.72);color:#fff;font-size:12px;");
  // Laufendes Ziehen in der Zeitleiste: Vorschau der Clips bei eingefrorenem Maßstab.
  #drag: { scale: number; clips: Clip[] } | null = null;
  // Bild an der gezogenen Kante: schwebt über der Oberfläche (verschiebt nichts), eigener Player.
  #trimPlayer = new SegmentPlayer();
  #trimBox: HTMLElement | null = null;
  #trimProxies = new Map<string, Proxy>();
  // Vorschaubilder in der Zeitleiste: je Quelle einmal den Proxy-Stand holen (Schlüssel für /media/<key>/thumb/<frame>).
  #thumbAsked = new Set<string>();
  #trimWanted: { ref: string; frame: number; rate: Rate } | null = null;
  // Bild an der Einfügemarke (rote Linie): fester Monitor neben der Zeitleiste.
  #cursorPlayer = new SegmentPlayer();
  #cursorWanted: { ref: string; frame: number; rate: Rate } | null = null;
  #gfx = Object.assign(new GfxOverlay(), { rendererNote: t("nc.gfxRendererMark") });
  #templates: Template[] = [];
  #selectedGfx = "";
  #gfxForm: FieldEditor | null = null;
  #cursorLabel = el("div", DIM + "min-height:2.6em;font-family:ui-monospace,monospace;");

  // Teile des Editors, die einzeln neu gezeichnet werden
  #state = el("span", DIM + "min-width:110px;");
  #sourceList = el("div", "overflow-y:auto;flex:1;min-height:0;");
  #sourceInfo = el("div", DIM + "min-height:2.6em;");
  #marks = el("div", "font-family:ui-monospace,monospace;font-size:var(--omp-font-size-sm);min-height:1.4em;");
  #scrub = el("input", "width:100%;margin:4px 0;box-sizing:border-box;min-width:0;");
  #timeline = el("div", "overflow-x:auto;");
  #inspector = el("div", BOX + "width:100%;flex:0 1 110px;min-height:50px;overflow:auto;");
  #preview = el("video", "width:100%;aspect-ratio:16/9;background:#000;display:block;");
  #previewFollow = false;
  #previewRaf = 0;
  #jobs = el("div", DIM + "min-height:3em;");
  #direct = el("div", DIM + "min-height:1.4em;");

  #signTimer = 0;
  connectedCallback() {
    document.addEventListener("keydown", this.#onKey, true);
    // signierte Adressen für Medien und Vorlagendateien; Erneuerung vor Ablauf
    const sign = () => void ensureSigned().catch(() => undefined);
    sign();
    this.#signTimer = window.setInterval(sign, 20 * 60_000);
    if (!this.#previewFollow) this.#followPreview();
    deckTabRegister("newscut", "News Cut", this); // Stream Deck: Tab für diese Ansicht (Belegung: deck-logic.ts)
    this.style.cssText = "display:flex;flex-direction:column;gap:8px;box-sizing:border-box;width:100%;height:100%;overflow:auto;padding:12px 16px 56px;";
    this.tabIndex = -1;
    if (this.#data) void this.#pollJobs();
    else void this.#showList();
  }
  disconnectedCallback() {
    clearInterval(this.#signTimer);
    document.removeEventListener("keydown", this.#onKey, true);
    this.#closeGfxDialog("keep"); // Tab-Wechsel: nichts verwerfen, das Projekt bleibt „ungespeichert“
    this.#stopLive();
    this.#preview.pause();
    deckTabUnregister("newscut");
    clearTimeout(this.#deckTimer);
    clearTimeout(this.#proxyTimer);
    clearTimeout(this.#jobTimer);
    this.#player.video.pause();
    this.#preview.pause();
    this.#recorder?.stop();
    this.#hideTrimFrame();
  }

  #showTrimFrame(ref: string, frame: number, label: string, x: number, y: number) {
    const rate = this.#sources.get(ref)?.rate ?? this.#data!.project.rate;
    if (!this.#trimBox) {
      const box = el("div", "position:fixed;z-index:50;width:320px;pointer-events:none;background:#000;border:1px solid var(--omp-border);border-radius:0;box-shadow:0 8px 24px rgba(0,0,0,.6);");
      box.setAttribute("data-role", "nc-trim-frame");
      this.#trimPlayer.video.setAttribute("data-role", "nc-trim-video");
      this.#trimPlayer.video.muted = true;
      box.append(this.#trimPlayer.video, el("div", "color:#fff;font-family:ui-monospace,monospace;font-size:var(--omp-font-size-xs);padding:2px 6px;"));
      document.body.append(box);
      this.#trimBox = box;
    }
    this.#trimBox.lastElementChild!.textContent = `${label} ${timecode(frame, rate.num, rate.den)}`;
    this.#trimBox.style.left = `${Math.max(4, Math.min(innerWidth - 330, x - 160))}px`;
    this.#trimBox.style.top = `${Math.max(4, y - 220)}px`; // über der Maus, die Zeitleiste bleibt sichtbar
    const asked = this.#trimWanted?.ref === ref;
    this.#trimWanted = { ref, frame, rate };
    this.#loadFrame(this.#trimPlayer, () => this.#trimWanted, asked);
  }

  // Zeigt das verlangte Einzelbild; die Vorschau der Quelle wird bei Bedarf geholt (`asked`: Anfrage läuft schon).
  #loadFrame(player: SegmentPlayer, wanted: () => { ref: string; frame: number; rate: Rate } | null, asked: boolean) {
    const now = wanted()!;
    const known = this.#trimProxies.get(now.ref);
    if (known) {
      player.load(known, now.rate);
      player.seek(now.frame);
      return;
    }
    if (asked) return;
    player.clear();
    void call<{ proxy: Proxy }>("POST", "/proxy", { ref: now.ref }).then((r) => {
      const later = wanted();
      if (!r.ok || !later || later.ref !== now.ref) return;
      // Nur fertige Vorschauen merken; unfertige werden beim nächsten Mal neu gefragt.
      if (r.data.proxy.state === "done") this.#trimProxies.set(now.ref, r.data.proxy);
      player.load(r.data.proxy, later.rate);
      player.seek(later.frame);
    });
  }

  // Bild der Bildspur an der Einfügemarke; in einer Lücke oder am Ende schwarz.
  #showCursorFrame() {
    const p = this.#data!.project;
    const c = p.doc.clips.find((x) => x.track === "v" && this.#cursor >= x.at && this.#cursor < clipEnd(x));
    const at = `${t("nc.cursor")} ${timecode(this.#cursor, p.rate.num, p.rate.den)}`;
    if (!c) {
      this.#cursorWanted = null;
      this.#cursorPlayer.clear();
      this.#cursorLabel.textContent = `${at} · ${t("nc.noPicture")}`;
      return;
    }
    const rate = this.#sources.get(c.ref)?.rate ?? p.rate;
    const frame = c.in + (this.#cursor - c.at);
    const before = this.#cursorWanted;
    if (before?.ref === c.ref && before.frame === frame) return;
    this.#cursorWanted = { ref: c.ref, frame, rate };
    this.#cursorLabel.textContent = `${at} · ${this.#sources.get(c.ref)?.title ?? c.ref}`;
    this.#loadFrame(this.#cursorPlayer, () => this.#cursorWanted, before?.ref === c.ref && !this.#trimProxies.has(c.ref));
  }
  #hideTrimFrame() {
    this.#trimBox?.remove();
    this.#trimBox = null;
    this.#trimWanted = null;
    this.#trimPlayer.clear();
  }

  // ---- Projektliste --------------------------------------------------------

  async #showList() {
    this.#stopLive();
    this.#deckChanged();
    this.#data = null;
    clearTimeout(this.#proxyTimer);
    clearTimeout(this.#jobTimer);
    const r = await call<{ projects: Project[] }>("GET", "/projects");
    this.replaceChildren(el("h2", "margin:0 0 8px;", t("nc.title")));
    if (!r.ok) {
      this.append(el("div", "color:var(--omp-error);", t("nc.error", { p0: r.error })));
      return;
    }
    const name = el("input", "min-width:260px;");
    name.placeholder = t("nc.name");
    name.setAttribute("data-role", "nc-new-title");
    const format = el("select");
    FORMATS.forEach((f, i) => format.appendChild(new Option(f[0], String(i))));
    const create = btn(t("nc.create"), "nc-create", async () => {
      const [, num, den, width, height] = FORMATS[Number(format.value)];
      const res = await call<Project>("POST", "/projects", { title: name.value, rate: { num, den }, width, height });
      if (res.ok) void this.#openProject(res.data.id);
      else toastError(res.error);
    });
    create.className = "omp-btn-primary";
    const form = el("div", ROW + "margin-bottom:12px;");
    form.append(el("span", "", t("nc.new")), name, format, create);
    this.append(form);
    if (r.data.projects.length === 0) this.append(el("div", DIM, t("nc.noProjects")));
    for (const p of r.data.projects) {
      const row = el("div", ROW + "padding:6px 0;border-bottom:1px solid var(--omp-border);");
      row.append(
        el("span", "flex:1;min-width:200px;", p.title),
        el("span", DIM, `${timecode(timelineLength(p.doc.clips), p.rate.num, p.rate.den)} · ${t("nc.updated")}: ${new Date(p.updatedAt).toLocaleString(dateLocale())} ${p.updatedBy}`),
        btn(t("nc.open"), "nc-open", () => void this.#openProject(p.id)),
        btn(t("nc.delete"), "nc-delete", async () => {
          if (!(await confirmDialog(t("nc.deleteAsk", { p0: p.title })))) return;
          const res = await call("DELETE", `/projects/${p.id}`);
          if (!res.ok) toastError(res.error);
          void this.#showList();
        }),
      );
      this.append(row);
    }
  }

  // ---- Editor --------------------------------------------------------------

  async #openProject(id: string) {
    const r = await call<ProjectData>("GET", `/projects/${id}`);
    if (!r.ok) return toastError(r.error);
    this.#data = r.data;
    this.#sources = new Map(Object.entries(r.data.sources));
    this.#dirty = false;
    this.#selected = "";
    this.#undo = [];
    this.#redo = [];
    this.#lastClips = structuredClone(r.data.project.doc.clips);
    this.#selectedGfx = "";
    this.#gfx.clear();
    void listTemplates().then((tp) => {
      this.#templates = tp;
      this.#gfxFill();
      if (this.#data) this.#renderTimeline();
    });
    this.#current = null;
    this.#cursor = timelineLength(r.data.project.doc.clips);
    this.#previewShown = "";
    this.#preview.removeAttribute("src");
    this.#player.clear();
    this.#buildEditor();
    this.#renderAll();
    void this.#loadSources("");
    void this.#pollJobs();
  }

  #buildEditor() {
    const p = this.#data!.project;
    const head = el("div", ROW + "flex-shrink:0;");
    const title = el("input", "min-width:280px;font-weight:600;");
    title.value = p.title;
    title.setAttribute("data-role", "nc-title");
    title.addEventListener("input", () => {
      p.title = title.value;
      this.#touch();
    });
    const save = btn(t("nc.save"), "nc-save", () => void this.#save());
    save.className = "omp-btn-primary";
    head.append(
      btn(t("nc.back"), "nc-back", async () => {
        if (this.#dirty && !(await confirmDialog(t("nc.unsaved")))) return;
        void this.#showList();
      }),
      title,
      save,
      this.#state,
    );

    // Material
    const search = el("input", "width:100%;box-sizing:border-box;margin-bottom:4px;");
    search.placeholder = t("nc.search");
    search.addEventListener("input", () => void this.#loadSources(search.value));
    const material = el("div", BOX + COL + "width:clamp(180px,14vw,260px);flex-shrink:0;");
    material.append(el("div", "font-weight:600;margin-bottom:4px;", t("nc.sources")), search, this.#sourceList);

    // Quellplayer
    this.#scrub.type = "range";
    this.#scrub.min = "0";
    this.#scrub.max = "0";
    this.#scrub.setAttribute("data-role", "nc-scrub");
    this.#scrub.addEventListener("input", () => {
      this.#player.video.pause();
      this.#player.seek(Number(this.#scrub.value));
    });
    this.#player.onFrame = () => this.#renderMarks();
    this.#player.video.addEventListener("play", () => this.#onlyPlay("source"));
    for (const ev of ["play", "pause"]) {
      this.#player.video.addEventListener(ev, () => {
        this.#showPlaying();
        this.#deckChanged();
      });
    }
    const transport = el("div", ROW);
    transport.append(
      btn("−1", "nc-step-back", () => this.#step(-1)),
      this.#playButton = btn(t("nc.play"), "nc-play", () => this.#player.toggle()),
      btn("+1", "nc-step", () => this.#step(1)),
      btn(t("nc.markIn"), "nc-mark-in", () => this.#mark("in")),
      btn(t("nc.markOut"), "nc-mark-out", () => this.#mark("out")),
    );
    const actions = el("div", ROW + "margin-top:6px;");
    actions.append(
      btn(t("nc.insertAV"), "nc-insert", () => this.#add("insert", ["v", "a1"])),
      btn(t("nc.overAV"), "nc-overwrite", () => this.#add("over", ["v", "a1"])),
      btn(t("nc.overV"), "nc-broll", () => this.#add("over", ["v"])),
      btn(t("nc.addAtmo"), "nc-atmo", () => this.#add("over", ["a2"])),
    );
    const source = el("div", BOX + COL + "flex:1;min-width:280px;");
    source.append(el("div", "font-weight:600;margin-bottom:4px;", t("nc.source")), fitScreen(this.#player.video).slot, this.#scrub, this.#marks, this.#sourceInfo, transport, actions);

    // Vorschau und Ausgabe
    this.#preview.controls = true;
    this.#preview.setAttribute("data-role", "nc-preview-video");
    const outputs = el("div", ROW);
    outputs.append(
      btn(t("nc.preview"), "nc-preview", () => void this.#render("preview")),
      btn(t("nc.renderMxf"), "nc-render-mxf", () => void this.#render("mxf")),
      btn(t("nc.renderMp4"), "nc-render-mp4", () => void this.#render("mp4")),
      btn(t("nc.otio"), "nc-otio", () => void this.#export("otio", "otio")),
      btn(t("nc.playout"), "nc-playout", () => void this.#export("playout", "playout.json")),
      btn(t("nc.toPlayout"), "nc-to-playout", () => void this.#toPlayout()),
    );
    const out = el("div", BOX + COL + "flex:1;min-width:280px;");
    this.#outStale.setAttribute("data-role", "nc-out-stale");
    const outScreen = fitScreen(this.#preview, this.#outStale);
    out.append(el("div", "font-weight:600;margin-bottom:4px;", t("nc.output")), outScreen.slot, outputs, this.#jobs, this.#direct);


    const top = el("div", "display:flex;gap:8px;align-items:stretch;flex:5 1 0;min-height:280px;");
    top.append(material, source, out);

    // Zeitleiste
    const tools = el("div", ROW + "margin-bottom:4px;");
    const latency = el("input", "width:70px;");
    latency.type = "number";
    latency.value = localStorage.getItem("omp-newscut-latency") ?? "0";
    latency.addEventListener("change", () => localStorage.setItem("omp-newscut-latency", latency.value));
    const record = btn(t("nc.record"), "nc-record", () => void this.#toggleRecording(record, Number(latency.value) || 0));
    const live = btn(t("nc.livePlay"), "nc-live", () => (this.#live ? this.#stopLive() : void this.#startLive(false)));
    live.style.minWidth = "190px"; // fester Platz: „▶ Zeitleiste abspielen“ ↔ „■ Stopp“
    live.title = t("nc.liveHint");
    this.#liveButton = live;
    record.style.minWidth = "220px";
    const meter = el("div", "display:inline-block;width:140px;height:10px;background:rgba(128,128,128,0.25);border-radius:0;overflow:hidden;vertical-align:middle;");
    meter.setAttribute("data-role", "nc-vo-meter");
    meter.title = t("nc.meterHint");
    meter.append(this.#meterBar);
    this.#meterText.textContent = "";
    tools.append(
      el("span", "font-weight:600;", t("nc.timeline")),
      live,
      this.#gfxAddControl(),
      this.#rmBtn,
      btn(t("nc.toEnd"), "nc-cursor-end", () => {
        this.#cursor = timelineLength(p.doc.clips);
        this.#renderTimeline();
      }),
      record,
      meter,
      this.#meterText,
      el("span", DIM, t("nc.latency")),
      latency,
    );
    const line = el("div", BOX + "flex:1;min-width:0;min-height:0;overflow:auto;");
    line.append(tools, this.#timeline);
    const bottom = el("div", "display:flex;gap:8px;align-items:stretch;flex:4 1 0;min-height:270px;");
    this.#cursorPlayer.video.setAttribute("data-role", "nc-cursor-video");
    this.#cursorPlayer.video.muted = true;
    this.#cursorWanted = null;
    this.#cursorPlayer.clear();
    // Der Monitor der Zeitleiste ist das Bild, das beim Abspielen mitläuft (mit Grafiken) — er ist so groß wie die Ausgabe oben
    const side = el("div", "display:flex;flex-direction:column;gap:8px;min-height:0;width:clamp(300px,28vw,560px);flex-shrink:0;");
    const monitor = el("div", BOX + COL + "flex:1 1 0;min-height:130px;overflow:hidden;");
    const mon = fitScreen(this.#cursorPlayer.video, this.#gfx.el);
    const monScreen = mon.screen;
    monScreen.addEventListener("click", () => this.#stopLive()); // Klick ins laufende Bild stoppt
    monitor.append(el("div", "font-weight:600;margin-bottom:4px;", t("nc.monitor")), mon.slot, this.#cursorLabel);
    side.append(monitor, this.#inspector);
    bottom.append(line, side);
    this.replaceChildren(head, top, bottom);
    this.#playingBoxes = { source, output: out, live: monitor };
    this.#showPlaying();

    this.#focusBoxes = { source, output: out, timeline: line };
    for (const [area, box, title] of [["source", source, source.firstElementChild], ["output", out, out.firstElementChild], ["timeline", line, tools.firstElementChild]] as const) {
      box.addEventListener("pointerdown", () => this.#setFocusArea(area), { capture: true });
      // Fester Platz (nur sichtbar/unsichtbar), damit beim Fokuswechsel nichts springt.
      const badge = el("span", "margin-left:8px;padding:0 6px;font-size:var(--omp-font-size-xs);background:var(--omp-accent-cyan);color:var(--omp-bg);", `⌨ ${t("nc.focus")}`);
      badge.dataset.role = "nc-focus";
      badge.title = t("nc.keysHint");
      title!.append(badge);
    }
    monitor.addEventListener("pointerdown", () => this.#setFocusArea("timeline"), { capture: true });
    this.#setFocusArea(this.#focus);
  }

  // ---- Fokus und Tastatur ------------------------------------------------------

  #setFocusArea(area: FocusArea) {
    this.#focus = area;
    for (const [name, box] of Object.entries(this.#focusBoxes)) {
      const on = name === area;
      box.style.borderColor = on ? "var(--omp-accent-cyan)" : "var(--omp-border)";
      box.style.boxShadow = on ? "inset 0 0 0 1px var(--omp-accent-cyan)" : "";
      box.toggleAttribute("data-focus", on);
      const badge = box.querySelector<HTMLElement>("[data-role=nc-focus]");
      if (badge) badge.style.visibility = on ? "visible" : "hidden";
    }
  }

  // Auf dem Dokument statt auf dem Element: nach dem Neuzeichnen der Zeitleiste liegt der Browser-Fokus oft auf <body>.
  #onKey = (e: KeyboardEvent) => {
    const target = e.composedPath()[0] as HTMLElement;
    const inside = target === document.body || this.contains(target);
    if (!inside || !this.#data || !this.contains(this.#timeline) || !this.getClientRects().length || e.defaultPrevented) return;
    // Texteingaben behalten ihre Tasten; Schieberegler und Häkchen nicht (sonst wäre die Tastatur nach dem Spulen tot).
    if (target.matches?.("textarea,select,[contenteditable]") || (target.matches?.("input") && !/^(range|checkbox|radio|button)$/.test((target as HTMLInputElement).type))) return;
    const action = keyAction(e);
    if (!action) return;
    e.preventDefault(); // sonst rollt die Seite bzw. der fokussierte Knopf löst zusätzlich aus
    e.stopPropagation(); // und das <video> mit Bedienelementen schaltet nicht ein zweites Mal
    this.#runKey(action);
  };

  #runKey(a: KeyAction) {
    const p = this.#data!.project;
    const fps = p.rate.num / p.rate.den;
    const focus = this.#focus;
    const media = focus === "output" ? this.#preview : this.#player.video;
    switch (a.kind) {
      case "playPause":
        // Läuft etwas, hält die Taste es an; sonst startet sie den Bereich mit Fokus.
        if (this.#stopPlaying()) return;
        return this.#playFocused(1);
      case "play": {
        const running = focus === "timeline" ? !!this.#live : !media.paused;
        if (focus === "timeline") return running ? undefined : void this.#startLive(false);
        return this.#playFocused(running ? nextRate(media.playbackRate) : 1);
      }
      case "stop":
        return void this.#stopPlaying();
      case "live":
        return this.#live ? this.#stopLive() : void this.#startLive(false);
      case "markIn":
        return this.#mark("in");
      case "markOut":
        return this.#mark("out");
      case "step":
        return this.#moveBy(a.frames);
      case "second":
        return this.#moveBy(a.dir * Math.round(fps));
      case "cut": {
        if (focus !== "timeline") return this.#moveBy(a.dir * Math.round(fps));
        this.#stopLive();
        return this.#setCursor(nextCut(p.doc.clips.flatMap((c) => [c.at, clipEnd(c)]), this.#cursor, a.dir), 1e9);
      }
      case "jump": {
        this.#stopPlaying();
        const toEnd = a.to === "end";
        if (focus === "timeline") return this.#setCursor(toEnd ? timelineLength(p.doc.clips) : 0, 1e9);
        if (focus === "output") {
          if (this.#preview.src) this.#preview.currentTime = toEnd ? this.#preview.duration || 0 : 0;
          return;
        }
        return this.#player.seek(toEnd ? Number.MAX_SAFE_INTEGER : 0);
      }
      case "delete":
      case "deleteRipple":
        return this.#selected ? this.#removeSelected(a.kind === "deleteRipple") : undefined;
      case "undo":
      case "redo":
        return this.#undoRedo(a.kind === "redo");
      case "save":
        return this.#dirty ? void this.#save() : undefined;
    }
  }

  #playFocused(rate: number) {
    if (this.#focus === "timeline") return void this.#startLive(false);
    const media = this.#focus === "output" ? this.#preview : this.#player.video;
    if (this.#focus === "output" && !this.#preview.src) return;
    media.defaultPlaybackRate = rate; // bleibt beim Stückwechsel des Quellplayers erhalten
    media.playbackRate = rate;
    void media.play().catch(() => {});
  }

  #moveBy(frames: number) {
    const p = this.#data!.project;
    if (this.#focus === "timeline") {
      this.#stopLive();
      return this.#setCursor(this.#cursor + frames, 1e9);
    }
    if (this.#focus === "output") {
      this.#preview.pause();
      if (this.#preview.src) this.#preview.currentTime = Math.max(0, this.#preview.currentTime + frames * p.rate.den / p.rate.num);
      return;
    }
    this.#step(frames);
  }

  // ---- Wiedergabe: es läuft immer nur ein Player ------------------------------

  // Wer startet, hält die anderen an. Während der Voice-over-Aufnahme läuft die Zeitleiste stumm weiter: Quelle und Ausgabe
  // lassen sich dann nicht starten (sie würden die Aufnahme abbrechen oder ins Mikrofon klingen).
  #onlyPlay(who: "source" | "output" | "live") {
    if (who !== "live" && this.#recorder) {
      (who === "source" ? this.#player.video : this.#preview).pause();
      return;
    }
    if (who !== "source") this.#player.video.pause();
    if (who !== "output") this.#preview.pause();
    if (who !== "live") this.#stopLive();
  }

  // Hält an, was läuft; false = es lief nichts.
  #stopPlaying(): boolean {
    const running = !!this.#live || !this.#player.video.paused || !this.#preview.paused;
    this.#stopLive();
    for (const v of [this.#player.video, this.#preview]) v.defaultPlaybackRate = v.playbackRate = 1;
    this.#player.video.pause();
    this.#preview.pause();
    return running;
  }

  // Der laufende Player ist am Rahmen seines Feldes zu erkennen.
  #showPlaying() {
    const on = { source: !this.#player.video.paused, output: !this.#preview.paused, live: !!this.#live };
    for (const k of ["source", "output", "live"] as const) {
      const box = this.#playingBoxes[k];
      if (!box) continue;
      box.style.outline = on[k] ? "2px solid var(--omp-accent-cyan)" : "";
      box.style.outlineOffset = "-2px";
      box.toggleAttribute("data-playing", on[k]);
    }
    if (this.#playButton) this.#playButton.textContent = on.source ? "❚❚" : "▶";
  }

  // ---- Stream Deck ----------------------------------------------------------

  #deck: (StreamDeckAdapter & { onChange: () => void; onError: (e: unknown) => void }) | null = null;
  #deckGrid: NcLayout | null = null;
  #deckTimer: ReturnType<typeof setTimeout> | undefined;

  /** Belegung fürs Stream Deck (vom Broker über adapterOf gefunden). */
  get streamDeck(): StreamDeckAdapter {
    this.#deck ??= {
      onChange: () => {},
      onError: (_e: unknown) => {},
      getLayout: (ctx: LayoutContext): AdapterLayout => (this.#deckGrid = layoutNewsCut(this.#deckState(), ctx, t)),
      onKey: (row: number, col: number, down: boolean) => {
        const act = this.#deckGrid?.acts[row]?.[col];
        if (down && act) this.#deckAct(act);
      },
      onDial: (i: number, delta: number) => {
        const a = this.#deckGrid?.dialActs[i];
        if (!this.#data || !a) return;
        if (a === "jog" && this.#current) this.#step(delta);
        if (a === "cursor") {
          this.#cursor = Math.max(0, this.#cursor + delta);
          this.#renderTimeline();
        }
      },
      onDialPress: (i: number, down: boolean) => {
        if (down && this.#deckGrid?.dialActs[i] === "jog" && this.#current) this.#player.toggle();
      },
    };
    return this.#deck;
  }

  // Gerät neu zeichnen, gebündelt (beim Abspielen kommt jedes Bild hier an)
  #deckChanged() {
    if (!this.#deck || this.#deckTimer !== undefined) return;
    this.#deckTimer = setTimeout(() => {
      this.#deckTimer = undefined;
      this.#deck?.onChange();
    }, 150);
  }

  #deckState(): NcDeckState {
    const d = this.#data;
    const s = this.#current;
    const tc = (f: number) => (s ? timecode(f, s.rate.num, s.rate.den) : "");
    const jobs: NcDeckState["jobs"] = {};
    for (const j of d?.renders ?? []) {
      const k = j.profile as "preview" | "mxf" | "mp4";
      if (!jobs[k]) jobs[k] = { state: j.state, progress: j.progress };
    }
    return {
      open: !!d && this.contains(this.#timeline),
      source: !!s,
      playing: !!s && !this.#player.video.paused,
      frameTc: tc(this.#player.frame),
      inTc: tc(this.#markIn),
      outTc: tc(this.#markOut),
      cursorTc: d ? timecode(this.#cursor, d.project.rate.num, d.project.rate.den) : "",
      range: !!s && this.#markOut > this.#markIn,
      dirty: this.#dirty,
      live: !!this.#live,
      jobs,
    };
  }

  #deckAct(a: NcAct) {
    if (!this.#data || !this.contains(this.#timeline)) return;
    switch (a) {
      case "step-1": return this.#step(-1);
      case "step+1": return this.#step(1);
      case "step-10": return this.#step(-10);
      case "step+10": return this.#step(10);
      case "play": return this.#current ? this.#player.toggle() : undefined;
      case "in": return this.#mark("in");
      case "out": return this.#mark("out");
      case "insert": return this.#add("insert", ["v", "a1"]);
      case "over": return this.#add("over", ["v", "a1"]);
      case "broll": return this.#add("over", ["v"]);
      case "atmo": return this.#add("over", ["a2"]);
      case "end":
        this.#cursor = timelineLength(this.#data.project.doc.clips);
        return this.#renderTimeline();
      case "save": return this.#dirty ? void this.#save() : undefined;
      case "preview":
      case "mxf":
      case "mp4":
        return void this.#render(a);
      case "live":
        return this.#live ? this.#stopLive() : void this.#startLive(false);
    }
  }

  #renderAll() {
    this.#state.textContent = this.#dirty ? t("nc.dirty") : t("nc.saved");
    this.#renderTimeline();
    this.#renderInspector();
    this.#renderMarks();
    const why = this.#data!.directBlockers ?? [];
    this.#direct.textContent = this.#dirty ? "" : why.length ? t("nc.notDirect", { p0: why.join(", ") }) : t("nc.direct");
    if (!this.#dirty && this.#data!.problems?.length) this.#direct.textContent = this.#data!.problems.join(" · ");
  }

  #touch() {
    const now = this.#data!.project.doc.clips;
    if (JSON.stringify(now) !== JSON.stringify(this.#lastClips)) {
      this.#undo.push(this.#lastClips);
      if (this.#undo.length > 100) this.#undo.shift();
      this.#redo = [];
      this.#lastClips = structuredClone(now);
    }
    this.#dirty = true;
    this.#renderAll();
    this.#showOutStale();
  }

  // Ausgabe veraltet: nach Schnittänderungen (gespeichert oder nicht) zeigt die gerenderte Vorschau noch den alten Stand.
  #outIsStale(): boolean {
    return !!this.#previewShown && !!this.#data && (this.#dirty || this.#previewRev !== this.#data.project.revision);
  }
  #showOutStale() {
    const stale = this.#outIsStale();
    this.#outStale.style.display = stale ? "flex" : "none";
    if (!stale) return;
    const again = btn(t("nc.renderAgain"), "nc-out-rerender", () => void this.#render("preview"));
    again.disabled = this.#dirty;
    again.title = this.#dirty ? t("nc.saveFirst") : "";
    this.#outStale.replaceChildren(el("span", "", this.#dirty ? t("nc.staleUnsaved") : t("nc.stale")), again);
  }

  async #save() {
    const p = this.#data!.project;
    const r = await call<ProjectData>("PUT", `/projects/${p.id}`, { title: p.title, doc: p.doc, revision: p.revision });
    if (!r.ok) return toastError(r.status === 409 ? t("nc.conflict") : r.error);
    // dasselbe Projektobjekt weiterverwenden (das Titelfeld schreibt hinein)
    p.revision = r.data.project.revision;
    p.doc = r.data.project.doc;
    this.#data = { ...r.data, project: p };
    this.#dirty = false;
    // gespeichert, während das Grafikfenster offen ist: „Abbrechen“ führt jetzt nur noch auf diesen Stand zurück
    if (this.#gfxDraft) {
      const id = this.#gfxDraft.id;
      this.#gfxDraft = { id, before: structuredClone((p.doc.graphics ?? []).find((x) => x.id === id) ?? null), doc: JSON.stringify(p.doc), dirty: false };
    }
    this.#renderAll();
    this.#showOutStale();
  }

  // ---- Material und Quellplayer ---------------------------------------------

  async #loadSources(query: string) {
    const r = await call<{ sources: Source[] }>("GET", `/sources?q=${encodeURIComponent(query)}`);
    this.#sourceList.replaceChildren();
    if (!r.ok) return void this.#sourceList.append(el("div", DIM, r.error));
    if (r.data.sources.length === 0) this.#sourceList.append(el("div", DIM, t("nc.noSources")));
    for (const s of r.data.sources) {
      const b = btn(s.title + (s.growing ? ` ${t("nc.recording")}` : ""), "nc-source", () => void this.#select(s.ref));
      b.style.cssText = "display:block;width:100%;text-align:left;margin-bottom:3px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;";
      b.title = s.title;
      this.#sourceList.append(b);
    }
  }

  async #select(ref: string, retry = false) {
    clearTimeout(this.#proxyTimer);
    if (this.#current?.ref !== ref) {
      this.#player.clear();
      this.#current = null;
      this.#markIn = 0;
      this.#markOut = 0;
    }
    this.#sourceInfo.textContent = t("nc.preparing");
    const poll = async (first: boolean) => {
      const r = await call<{ proxy: Proxy; source: Source }>("POST", "/proxy", { ref, retry: first && retry });
      if (!this.isConnected || !this.#data) return;
      if (!r.ok) {
        this.#sourceInfo.textContent = t("nc.error", { p0: r.error });
        if (r.status === 409) this.#proxyTimer = setTimeout(() => void poll(false), 3000);
        return;
      }
      const { proxy, source } = r.data;
      const full = this.#markOut === 0 || this.#markOut === this.#current?.frames;
      this.#current = source;
      this.#sources.set(ref, source);
      if (full) this.#markOut = source.frames;
      this.#scrub.max = String(Math.max(0, source.frames - 1));
      this.#player.load(proxy, source.rate);
      this.#sourceInfo.textContent = proxy.state === "error"
        ? t("nc.proxyError", { p0: proxy.error ?? "" })
        : `${source.title} · ${t("nc.available", { p0: timecode(proxy.frames, source.rate.num, source.rate.den) })}${source.growing ? ` · ${t("nc.stillGrowing")}` : ""}`;
      if (proxy.state === "done" && !proxy.verified && !source.growing) this.#sourceInfo.textContent = t("nc.unverified");
      if (proxy.state === "error" || (proxy.state === "done" && !proxy.verified && !source.growing)) {
        this.#sourceInfo.append(" ", btn(t("nc.retry"), "nc-retry", () => void this.#select(ref, true)));
      }
      this.#renderMarks();
      if (proxy.state !== "error" && (proxy.state !== "done" || source.growing)) this.#proxyTimer = setTimeout(() => void poll(false), 2000);
    };
    await poll(true);
  }

  #step(n: number) {
    this.#player.video.pause();
    this.#player.seek(this.#player.frame + n);
  }

  #mark(which: "in" | "out") {
    if (!this.#current) return;
    if (which === "in") {
      this.#markIn = this.#player.frame;
      if (this.#markOut <= this.#markIn) this.#markOut = this.#current.frames;
    } else {
      this.#markOut = this.#player.frame + 1; // das angezeigte Bild gehört dazu
      if (this.#markIn >= this.#markOut) this.#markIn = 0;
    }
    this.#renderMarks();
  }

  #renderMarks() {
    const s = this.#current;
    this.#scrub.value = String(this.#player.frame);
    if (!s) {
      this.#marks.textContent = t("nc.pickSource");
      return;
    }
    const tc = (f: number) => timecode(f, s.rate.num, s.rate.den);
    this.#marks.textContent = `${tc(this.#player.frame)}  [ ${tc(this.#markIn)} – ${tc(this.#markOut)} )  ${tc(Math.max(0, this.#markOut - this.#markIn))}`;
    this.#deckChanged();
  }

  #add(mode: "insert" | "over", tracks: Track[]) {
    const s = this.#current;
    const p = this.#data!.project;
    if (!s || this.#markOut <= this.#markIn) return toastError(t("nc.pickSource"));
    if (s.rate.num * p.rate.den !== p.rate.num * s.rate.den) return toastError(`${s.rate.num}/${s.rate.den} ≠ ${p.rate.num}/${p.rate.den}`);
    const use = s.audioStreams > 0 ? tracks : tracks.filter((x) => x === "v");
    if (use.length === 0) return toastError(t("nc.impossible"));
    const sel = { ref: s.ref, in: this.#markIn, out: this.#markOut };
    p.doc.clips = (mode === "insert" ? insert : overwrite)(p.doc.clips, sel, use, this.#cursor, uid);
    this.#cursor += sel.out - sel.in;
    this.#touch();
  }

  // ---- Zeitleiste ------------------------------------------------------------

  #renderTimeline() {
    const p = this.#data!.project;
    const total = Math.max(timelineLength(p.doc.clips), this.#cursor, Math.round(p.rate.num / p.rate.den) * 30, ...(p.doc.graphics ?? []).map(gfxEnd));
    const scale = this.#drag?.scale ?? Math.max(600, this.#timeline.clientWidth - 110) / total;
    this.#scale = scale;
    const clips = this.#drag?.clips ?? p.doc.clips;
    const width = Math.max(600, this.#timeline.clientWidth - 110, Math.max(total, timelineLength(clips)) * scale);
    const rows = TRACKS.map((track) => {
      const row = el("div", "display:flex;align-items:center;gap:4px;margin-bottom:3px;");
      const label = el("span", DIM + "width:100px;flex-shrink:0;", t(track === "v" ? "nc.trackV" : track === "a1" ? "nc.trackA1" : "nc.trackA2"));
      const lane = el("div", `position:relative;height:34px;width:${width}px;flex-shrink:0;background:rgba(128,128,128,0.12);cursor:text;`);
      lane.setAttribute("data-role", `nc-lane-${track}`);
      lane.addEventListener("click", (e) => this.#setCursor((e.clientX - lane.getBoundingClientRect().left) / scale, scale));
      for (const c of clips.filter((x) => x.track === track)) {
        const title = this.#sources.get(c.ref)?.title ?? c.ref;
        const box = el(
          "div",
          `position:absolute;top:1px;bottom:1px;left:${c.at * scale}px;width:${Math.max(2, clipLen(c) * scale)}px;overflow:hidden;white-space:nowrap;` +
            `font-size:var(--omp-font-size-xs);padding:0 8px;box-sizing:border-box;cursor:grab;border-radius:0;color:#fff;` +
            `background:${track === "v" ? "#3a5a7d" : track === "a1" ? "#4a7d4a" : "#7d5a3a"};border:2px solid ${c.id === this.#selected ? "#fff" : "transparent"};`,
          title,
        );
        box.title = title;
        box.setAttribute("data-role", "nc-clip");
        box.style.touchAction = "none";
        box.style.userSelect = "none";
        box.addEventListener("pointerdown", (e) => this.#startDrag(e, c, "move", scale));
        if (track === "v") {
          box.textContent = "";
          box.append(el("span", "position:relative;z-index:1;text-shadow:0 0 3px #000,0 0 2px #000;", title));
          this.#clipThumbs(box, c);
        }
        for (const side of ["in", "out"] as const) {
          const grip = el("div", `position:absolute;top:0;bottom:0;${side === "in" ? "left" : "right"}:0;width:7px;max-width:40%;cursor:ew-resize;background:rgba(255,255,255,0.35);`);
          grip.setAttribute("data-role", `nc-trim-${side}`);
          grip.title = t("nc.dragHint");
          grip.addEventListener("pointerdown", (e) => {
            e.stopPropagation();
            this.#startDrag(e, c, side, scale);
          });
          box.append(grip);
        }
        box.addEventListener("click", (e) => e.stopPropagation());
        lane.append(box);
      }
      const line = el("div", `position:absolute;top:0;bottom:0;left:${this.#cursor * scale}px;width:2px;background:var(--omp-error);pointer-events:none;`);
      line.dataset.cursorOffset = "0";
      lane.append(line);
      row.append(label, lane);
      return row;
    });
    rows.unshift(this.#gfxRow(width, scale)); // Grafikspur oben: sie liegt im Bild über allem anderen
    const info = el("div", DIM, `${t("nc.cursor")} ${timecode(this.#cursor, p.rate.num, p.rate.den)} · Σ ${timecode(timelineLength(p.doc.clips), p.rate.num, p.rate.den)}`);
    info.append(el("span", "margin-left:12px;", t("nc.dragHint")));
    // Lineal: Einfügemarke setzen und ziehen, auch wenn darunter Clips liegen.
    const ruler = el("div", "display:flex;align-items:center;gap:4px;margin-bottom:3px;");
    const bar = el("div", `position:relative;height:16px;width:${width}px;flex-shrink:0;background:rgba(128,128,128,0.28);cursor:col-resize;touch-action:none;user-select:none;`);
    bar.setAttribute("data-role", "nc-ruler");
    bar.title = t("nc.rulerHint");
    const handle = el("div", `position:absolute;top:0;bottom:0;left:${this.#cursor * scale - 4}px;width:10px;background:var(--omp-error);pointer-events:none;border-radius:0;`);
    handle.dataset.cursorOffset = "-4";
    bar.append(handle);
    bar.addEventListener("pointerdown", (down) => {
      if (down.button !== 0) return;
      down.preventDefault();
      const left = bar.getBoundingClientRect().left;
      const at = (e: PointerEvent) => this.#setCursor((e.clientX - left) / scale, scale);
      const end = () => {
        removeEventListener("pointermove", at);
        removeEventListener("pointerup", end);
        removeEventListener("pointercancel", end);
      };
      addEventListener("pointermove", at);
      addEventListener("pointerup", end);
      addEventListener("pointercancel", end);
      at(down);
    });
    ruler.append(el("span", "width:100px;flex-shrink:0;"), bar);
    this.#timeline.replaceChildren(ruler, ...rows, info);
    this.#rmBtn.disabled = !(this.#selected || this.#selectedGfx);
    this.#deckChanged();
    if (!this.#drag && !this.#live) {
      this.#showCursorFrame(); // live: der Monitor zeigt die laufende Bildspur
      this.#gfx.show(p.doc.graphics ?? [], this.#cursor, p.rate.num / p.rate.den);
    }
  }

  // Vorschaubilder an In und Out eines Video-Clips (feste Größe, unter Titel und Griffen; bei schmalen Clips nur In).
  #clipThumbs(box: HTMLElement, c: Clip) {
    const proxy = this.#trimProxies.get(c.ref);
    if (!proxy) {
      if (!this.#thumbAsked.has(c.ref)) {
        this.#thumbAsked.add(c.ref);
        void call<{ proxy: Proxy }>("POST", "/proxy", { ref: c.ref }).then((r) => {
          if (r.ok && r.data.proxy.state === "done") {
            this.#trimProxies.set(c.ref, r.data.proxy);
            if (!this.#drag && this.#data) this.#renderTimeline();
          } else {
            this.#thumbAsked.delete(c.ref); // Proxy entsteht noch: beim nächsten Zeichnen erneut fragen
          }
        });
      }
      return;
    }
    const w = parseFloat(box.style.width); // Box hängt beim Zeichnen noch nicht im Dokument
    const frames = [c.in, ...(w >= 130 ? [c.out - 1] : [])].filter((f) => f >= 0 && f < proxy.frames);
    frames.forEach((f, i) => {
      const img = el("img", `position:absolute;top:0;bottom:0;height:100%;width:auto;max-width:45%;object-fit:cover;${i === 0 ? "left:0" : "right:0"};pointer-events:none;opacity:.85;`) as HTMLImageElement;
      img.alt = "";
      img.loading = "lazy";
      img.draggable = false;
      img.dataset.role = i === 0 ? "nc-thumb-in" : "nc-thumb-out";
      img.addEventListener("error", () => img.remove(), { once: true });
      img.src = mediaUrl(`${proxy.key}/thumb/${f}.jpg`);
      box.prepend(img);
    });
  }

  // Die Wiedergabeposition der gerenderten Vorschau führt die Einfügemarke mit: beim Abspielen flüssig (nur die Marke
  // wandert), bei Pause oder Sprung wird sie gesetzt und die Zeitleiste neu gezeichnet. Bild f liegt bei (f+0.5)/fps.
  #followPreview() {
    this.#previewFollow = true;
    const v = this.#preview;
    const frameNow = () => {
      const p = this.#data?.project;
      if (!p) return null;
      const total = timelineLength(p.doc.clips);
      return Math.max(0, Math.min(Math.max(0, total - 1), Math.floor(v.currentTime * p.rate.num / p.rate.den)));
    };
    const tick = () => {
      const f = frameNow();
      if (f !== null && !this.#live && !this.#drag && !this.#outIsStale()) {
        const exact = v.currentTime * this.#data!.project.rate.num / this.#data!.project.rate.den;
        for (const m of this.#timeline.querySelectorAll<HTMLElement>("[data-cursor-offset]")) m.style.left = `${exact * this.#scale + Number(m.dataset.cursorOffset)}px`;
        this.#cursor = f;
        const p = this.#data!.project;
        this.#cursorLabel.textContent = `${t("nc.output")} ▶ ${timecode(f, p.rate.num, p.rate.den)}`;
      }
      this.#previewRaf = v.paused ? 0 : requestAnimationFrame(tick);
    };
    v.addEventListener("play", () => {
      cancelAnimationFrame(this.#previewRaf);
      this.#onlyPlay("output");
      this.#showPlaying();
      if (this.#recorder) return; // nicht während der Voice-over-Aufnahme
      this.#previewRaf = requestAnimationFrame(tick);
    });
    const settle = () => {
      if (!v.paused || this.#live || this.#drag || this.#outIsStale()) return; // alter Stand: Zeiten passen nicht
      const f = frameNow();
      if (f === null) return;
      cancelAnimationFrame(this.#previewRaf);
      this.#previewRaf = 0;
      this.#cursor = f;
      this.#deckChanged();
      this.#renderTimeline(); // zeichnet Marke und Bild an der Einfügemarke
    };
    v.addEventListener("pause", () => {
      this.#showPlaying();
      settle();
    });
    v.addEventListener("seeked", () => {
      if (!v.paused) return; // beim Abspielen übernimmt tick
      const f = frameNow();
      if (f !== null && f !== this.#cursor) settle(); // eigener Sprung aus #setCursor: nichts zu tun
    });
  }

  // Setzt die Einfügemarke; nahe Schnittkanten rastet sie ein.
  #setCursor(position: number, scale: number) {
    const p = this.#data!.project;
    let f = Math.max(0, Math.round(position));
    for (const edge of [0, ...p.doc.clips.flatMap((c) => [c.at, clipEnd(c)])]) if (Math.abs(edge - f) * scale < 8) f = edge;
    this.#cursor = f;
    if (this.#preview.src) this.#preview.currentTime = (f + 0.5) * p.rate.den / p.rate.num;
    this.#renderTimeline();
  }

  // Kante ziehen = trimmen, Clip ziehen = umsortieren; Shift: ohne Nachrücken bzw. frei platzieren.
  #startDrag(down: PointerEvent, c: Clip, kind: "move" | "in" | "out", scale: number) {
    if (down.button !== 0) return;
    down.preventDefault();
    const p = this.#data!.project;
    const original = p.doc.clips;
    const grab = down.clientX;
    const grabFrame = c.at + (down.clientX - (down.target as HTMLElement).getBoundingClientRect().left) / scale;
    // Neue Kennungen während des Ziehens stabil halten.
    const ids: string[] = [];
    let moved = false;
    const onMove = (e: PointerEvent) => {
      if (!moved && Math.abs(e.clientX - grab) < 4) return;
      moved = true;
      const delta = Math.round((e.clientX - grab) / scale);
      let n = 0;
      const next = kind === "move"
        ? move(original, c.id, c.at + delta, grabFrame + delta, e.shiftKey, () => ids[n++] ??= uid())
        : trim(original, c.id, kind, delta, !e.shiftKey, this.#sources.get(c.ref)?.frames);
      this.#selected = c.id;
      this.#selectedGfx = "";
      if (next) this.#drag = { scale, clips: next };
      else this.#drag ??= { scale, clips: original };
      this.#renderTimeline();
      const now = kind === "move" ? undefined : this.#drag!.clips.find((x) => x.id === c.id);
      // Beim Out das letzte Bild, das noch dazugehört.
      if (now) this.#showTrimFrame(now.ref, kind === "in" ? now.in : now.out - 1, t(kind === "in" ? "nc.in" : "nc.out"), e.clientX, e.clientY);
    };
    const finish = (apply: boolean) => {
      removeEventListener("pointermove", onMove);
      removeEventListener("pointerup", onUp);
      removeEventListener("pointercancel", onCancel);
      this.#hideTrimFrame();
      const result = this.#drag?.clips;
      this.#drag = null;
      if (this.#data?.project !== p) return;
      if (!moved) {
        this.#selected = c.id;
        this.#selectedGfx = "";
        this.#renderTimeline();
        return this.#renderInspector();
      }
      if (apply && result && result !== original) {
        p.doc.clips = result;
        this.#touch();
      } else {
        this.#renderTimeline();
        this.#renderInspector();
      }
    };
    const onUp = () => finish(true);
    const onCancel = () => finish(false);
    addEventListener("pointermove", onMove);
    addEventListener("pointerup", onUp);
    addEventListener("pointercancel", onCancel);
  }

  #removeSelected(ripple: boolean) {
    const p = this.#data!.project;
    if (this.#selectedGfx) {
      p.doc.graphics = (p.doc.graphics ?? []).filter((g) => g.id !== this.#selectedGfx);
      this.#selectedGfx = "";
      return this.#touch();
    }
    if (!p.doc.clips.some((x) => x.id === this.#selected)) return;
    p.doc.clips = remove(p.doc.clips, this.#selected, ripple);
    this.#selected = "";
    this.#touch();
  }

  #undoRedo(redo: boolean) {
    if (!this.#data || this.#drag) return;
    const from = redo ? this.#redo : this.#undo, to = redo ? this.#undo : this.#redo;
    const next = from.pop();
    if (!next) return showToast(t(redo ? "nc.nothingToRedo" : "nc.nothingToUndo"));
    to.push(this.#lastClips);
    this.#data.project.doc.clips = structuredClone(next);
    this.#lastClips = next;
    if (!next.some((c) => c.id === this.#selected)) this.#selected = "";
    this.#dirty = true;
    this.#renderAll();
    this.#showOutStale();
  }

  #renderInspector() {
    const p = this.#data!.project;
    const gsel = (p.doc.graphics ?? []).find((x) => x.id === this.#selectedGfx);
    if (this.#gfxDialog && this.#gfxDialog.dataset.gfx !== (gsel?.id ?? "")) this.#closeGfxDialog("keep");
    if (gsel) return this.#renderGfxInspector(gsel);
    const c = p.doc.clips.find((x) => x.id === this.#selected);
    this.#inspector.replaceChildren(el("div", "font-weight:600;margin-bottom:4px;", t("nc.clip")));
    if (!c) return void this.#inspector.append(el("div", DIM, t("nc.noClip")));
    this.#inspector.append(el("div", DIM, `${this.#sources.get(c.ref)?.title ?? c.ref} · ${c.track.toUpperCase()}`));
    const field = (key: "in" | "out" | "at" | "gainDb" | "fadeIn" | "fadeOut", label: string) => {
      const row = el("label", "display:flex;justify-content:space-between;gap:6px;margin-top:4px;align-items:center;");
      const i = el("input", "width:90px;");
      i.type = "number";
      i.setAttribute("data-role", `nc-field-${key}`);
      i.required = true;
      i.value = String(c[key] ?? 0);
      i.addEventListener("change", () => {
        const v = Number(i.value);
        const next = Number.isFinite(v) ? change(p.doc.clips, c.id, { [key]: key === "gainDb" ? v : Math.round(v) }) : null;
        const limit = this.#sources.get(c.ref)?.frames;
        if (!next || (limit && next.some((x) => x.ref === c.ref && x.out > limit))) {
          toastError(t("nc.impossible"));
          return this.#renderInspector();
        }
        p.doc.clips = next;
        this.#touch();
      });
      row.append(el("span", "", label), i);
      this.#inspector.append(row);
    };
    field("in", t("nc.in"));
    field("out", t("nc.out"));
    field("at", t("nc.at"));
    if (c.track !== "v") {
      field("gainDb", t("nc.gain"));
      field("fadeIn", t("nc.fadeIn"));
      field("fadeOut", t("nc.fadeOut"));
    }
    const act = el("div", ROW + "margin-top:8px;");
    const drop = (ripple: boolean) => this.#removeSelected(ripple);
    if (c.link) {
      act.append(btn(t("nc.unlink"), "nc-unlink", () => {
        p.doc.clips = unlink(p.doc.clips, c.id);
        this.#touch();
      }));
    }
    act.append(btn(t("nc.remove"), "nc-remove", () => drop(false)), btn(t("nc.removeRipple"), "nc-remove-ripple", () => drop(true)));
    this.#inspector.append(act);
  }

  // ---- Grafikspur (Platz „graphics“, Entwurf CONTRACT-GRAPHICS.md) ----------------

  #gfxRow(width: number, scale: number): HTMLDivElement {
    const p = this.#data!.project;
    const row = el("div", "display:flex;align-items:center;gap:4px;margin-bottom:3px;");
    const label = el("span", DIM + "width:100px;flex-shrink:0;", t("nc.trackG1"));
    // Überlagerte Grafiken (erlaubt, die spätere liegt oben) bekommen eigene Zeilen, damit jede sichtbar und anklickbar bleibt.
    const rowOf = gfxRows(p.doc.graphics ?? []);
    const rows = Math.max(1, ...[...rowOf.values()].map((r) => r + 1));
    const lane = el("div", `position:relative;height:${rows * 30}px;width:${width}px;flex-shrink:0;background:rgba(128,128,128,0.12);cursor:text;`);
    lane.setAttribute("data-role", "nc-lane-g1");
    lane.addEventListener("click", (e) => this.#setCursor((e.clientX - lane.getBoundingClientRect().left) / scale, scale));
    for (const g of p.doc.graphics ?? []) {
      const top = (rowOf.get(g.id) ?? 0) * 30;
      const empty = !g.ref; // Platzhalter: Vorlage noch nicht gewählt
      const name = empty ? t("nc.gfxPlaceholder") : g.label || this.#templates.find((x) => x.id === g.ref)?.label || g.ref;
      const sel = g.id === this.#selectedGfx;
      const box = el(
        "div",
        `position:absolute;top:${top + 1}px;height:28px;line-height:24px;left:${g.at * scale}px;width:${Math.max(4, g.len * scale)}px;overflow:hidden;white-space:nowrap;` +
          `font-size:var(--omp-font-size-xs);padding:0 8px;box-sizing:border-box;cursor:grab;color:#fff;background:${empty ? "rgba(125,58,106,.35)" : "#7d3a6a"};` +
          `border:2px ${empty ? "dashed" : "solid"} ${sel ? "#fff" : empty ? "rgba(255,255,255,.5)" : "transparent"};touch-action:none;user-select:none;`,
        name,
      );
      if (empty) box.setAttribute("data-placeholder", "1");
      box.title = name;
      box.setAttribute("data-role", "nc-gfx");
      for (const m of g.steps ?? []) box.append(el("span", `position:absolute;top:0;bottom:0;left:${m * scale}px;width:1px;background:rgba(255,255,255,.8);`));
      if (g.out) {
        const o = el("span", `position:absolute;top:0;bottom:0;left:${g.out * scale}px;width:2px;background:#f2c14e;`);
        o.setAttribute("data-role", "nc-gfx-outmark");
        box.append(o);
      }
      // Kanten ziehen: links = Beginn (Ende bleibt), rechts = Länge
      for (const side of ["in", "out"] as const) {
        const grip = el("div", `position:absolute;top:0;bottom:0;${side === "in" ? "left" : "right"}:0;width:7px;max-width:40%;cursor:ew-resize;background:rgba(255,255,255,0.35);`);
        grip.setAttribute("data-role", `nc-gfx-trim-${side}`);
        grip.title = t("nc.dragHint");
        grip.addEventListener("pointerdown", (down) => {
          if (down.button !== 0) return;
          down.preventDefault();
          down.stopPropagation();
          this.#selectedGfx = g.id;
          this.#selected = "";
          const start = down.clientX, at0 = g.at, len0 = g.len, end0 = g.at + g.len;
          let moved = false;
          const move = (e: PointerEvent) => {
            moved = true;
            const d = Math.round((e.clientX - start) / scale);
            const patch = side === "out" ? { len: len0 + d } : { at: Math.min(at0 + d, end0 - 1), len: end0 - Math.min(Math.max(0, at0 + d), end0 - 1) };
            p.doc.graphics = changeGfx(p.doc.graphics ?? [], g.id, patch);
            const n = (p.doc.graphics ?? []).find((x) => x.id === g.id)!;
            box.style.left = `${n.at * scale}px`;
            box.style.width = `${Math.max(4, n.len * scale)}px`;
          };
          const end = () => {
            removeEventListener("pointermove", move);
            removeEventListener("pointerup", end);
            removeEventListener("pointercancel", end);
            if (moved) this.#touch();
            else {
              this.#renderTimeline();
              this.#renderInspector();
            }
          };
          addEventListener("pointermove", move);
          addEventListener("pointerup", end);
          addEventListener("pointercancel", end);
        });
        box.append(grip);
      }
      box.addEventListener("click", (e) => e.stopPropagation());
      box.addEventListener("pointerdown", (down) => {
        if (down.button !== 0) return;
        down.preventDefault();
        down.stopPropagation();
        // Doppelklick selbst erkennen: der erste Klick baut die Zeitleiste neu auf, das Element für `dblclick` wäre schon ersetzt
        const now = performance.now();
        const twice = this.#gfxDown.id === g.id && now - this.#gfxDown.t < 450;
        this.#gfxDown = { id: g.id, t: now };
        this.#selectedGfx = g.id;
        this.#selected = "";
        if (twice) {
          this.#renderInspector();
          if (this.#gfxDialog?.dataset.gfx !== g.id) this.#openGfxDialog(g.id);
          return;
        }
        const start = down.clientX, at0 = g.at;
        let moved = false;
        const move = (e: PointerEvent) => {
          if (!moved && Math.abs(e.clientX - start) < 3) return;
          moved = true;
          const d = Math.round((e.clientX - start) / scale);
          p.doc.graphics = changeGfx(p.doc.graphics ?? [], g.id, { at: at0 + d });
          box.style.left = `${Math.max(0, at0 + d) * scale}px`;
        };
        const end = () => {
          removeEventListener("pointermove", move);
          removeEventListener("pointerup", end);
          removeEventListener("pointercancel", end);
          if (moved) this.#touch();
          else {
            // Klick ohne Ziehen: auswählen und das Grafikfenster öffnen (Vorlage wählen, Felder, Vorschau)
            this.#renderTimeline();
            this.#renderInspector();
            if (this.#gfxDialog?.dataset.gfx !== g.id) this.#openGfxDialog(g.id);
          }
        };
        addEventListener("pointermove", move);
        addEventListener("pointerup", end);
        addEventListener("pointercancel", end);
      });
      lane.append(box);
    }
    const line = el("div", `position:absolute;top:0;bottom:0;left:${this.#cursor * scale}px;width:2px;background:var(--omp-error);pointer-events:none;`);
    line.dataset.cursorOffset = "0";
    lane.append(line);
    row.append(label, lane);
    return row;
  }

  // „＋ Grafik“ legt an der Einfügemarke einen Platzhalter auf G1 an und öffnet das Grafikfenster; dort wird die Vorlage gewählt.
  #gfxAddControl(): HTMLElement {
    const box = el("span", ROW);
    const add = btn(t("nc.gfxAdd"), "nc-gfx-add", () => this.#addGfx());
    add.title = t("nc.gfxAddHint");
    box.append(add, btn(t("nc.tplEdit"), "nc-tpl-edit", () => void this.#openTemplateEditor()));
    return box;
  }

  /** Auswahl der Vorlage (oben im Grafikfenster): gruppiert nach Anbieter, erster Eintrag „— Grafik wählen —“. */
  #templateSelect(current: string): HTMLSelectElement {
    const sel = el("select", "min-width:0;flex:1;max-width:320px;font-weight:normal;");
    sel.setAttribute("data-role", "nc-gfx-template");
    const head = el("option", "", this.#templates.length ? t("nc.gfxPickPlaceholder") : t("nc.gfxNone"));
    head.value = "";
    sel.append(head);
    for (const prov of ["builtin", "renderer"] as const) {
      const list = this.#templates.filter((x) => (x.provider ?? "builtin") === prov);
      if (!list.length) continue;
      const g = el("optgroup");
      g.label = prov === "renderer" ? t("nc.gfxGroupRenderer") : t("nc.gfxGroupBuiltin");
      g.append(...list.map((x) => {
        const o = el("option", "", x.needsRenderer ? `${x.label} ⚠` : x.label);
        o.value = x.id;
        return o;
      }));
      sel.append(g);
    }
    if (current && !this.#templates.some((x) => x.id === current)) {
      const o = el("option", "", current); // Vorlage nicht (mehr) in der Bibliothek: trotzdem anzeigen
      o.value = current;
      sel.append(o);
    }
    sel.value = current;
    return sel;
  }

  /** Setzt die Vorlage einer Grafik: Felder auf die Vorgaben der neuen Vorlage, gleichnamige Werte bleiben; Marken bleiben, wenn sie passen. */
  #setTemplate(id: string, templateId: string) {
    const p = this.#data!.project;
    const g = (p.doc.graphics ?? []).find((x) => x.id === id);
    const tp = this.#templates.find((x) => x.id === templateId);
    if (!g || !tp) return;
    const data: Record<string, unknown> = defaultsOf(tp.schema) as Record<string, unknown>;
    for (const k of Object.keys(data)) if (g.data && k in g.data) data[k] = g.data[k];
    p.doc.graphics = changeGfx(p.doc.graphics ?? [], id, { ref: tp.id, label: tp.label, version: tp.version, data, steps: (tp.stepCount ?? 1) > 1 ? g.steps : [] });
    this.#touch();
    this.#openGfxDialog(id); // Fenster neu aufbauen: Felder und Vorschau der neuen Vorlage
  }
  /** Nach neu gelesener Vorlagenliste: ein offenes Grafikfenster mit der neuen Auswahl neu aufbauen. */
  #gfxFill: () => void = () => {
    const id = this.#gfxDialog?.dataset.gfx;
    if (id && this.#data) this.#openGfxDialog(id);
  };
  // Vorlagen-Editor (derselbe wie im Panel des Grafik-Nodes) als großes Fenster; er arbeitet über einen laufenden Grafik-Node
  // auf der einen Bibliothek. Beim Schließen wird die Vorlagenliste neu gelesen.
  #tplEditor: HTMLDialogElement | null = null;
  async #openTemplateEditor() {
    if (this.#tplEditor) return;
    const [instances, nodes] = await Promise.all([apiFetch("/api/v1/instances"), apiFetch("/api/v1/nodes")]);
    if (!instances.ok || !nodes.ok) return void showToast(t("nc.playoutDenied"));
    const ids = new Set(((await instances.json()) as { id: string; type: string }[]).filter((x) => x.type === "omp-ograf" || x.type === "omp-ograf-pkg").map((x) => x.id));
    const node = ((await nodes.json()) as { id: string; online: boolean; instance_id?: string }[]).find((n) => n.online && n.instance_id && ids.has(n.instance_id));
    if (!node) return void showToast(t("nc.gfxEditNoNode"));
    const dlg = document.createElement("dialog");
    dlg.setAttribute("data-role", "nc-tpl-editor");
    dlg.style.cssText = "position:fixed;z-index:1500;inset:24px;margin:0;width:calc(100vw - 48px);height:calc(100vh - 48px);max-width:none;max-height:none;display:flex;flex-direction:column;" +
      "padding:0;border:1px solid var(--omp-border);border-radius:0;background:var(--omp-bg,#14171a);color:var(--omp-text,#e8eaed);box-shadow:none;";
    const head = el("div", "display:flex;align-items:center;justify-content:space-between;gap:8px;padding:8px 10px;border-bottom:1px solid var(--omp-border);font-weight:600;");
    const close = btn("✕", "nc-tpl-editor-close", () => dlg.close());
    close.title = t("nc.close");
    head.append(el("span", "", t("nc.tplEdit")), close);
    const ed = document.createElement("omp-ograf-library");
    ed.setAttribute("node-id", node.id);
    ed.style.cssText = "flex:1;min-height:0;overflow:auto;display:block;";
    dlg.append(head, ed);
    dlg.addEventListener("keydown", (e) => e.stopPropagation()); // Tasten gehören dem Editor, nicht der Zeitleiste
    dlg.addEventListener("close", () => {
      dlg.remove();
      this.#tplEditor = null;
      void listTemplates().then((tp) => {
        this.#templates = tp;
        this.#gfxFill();
        if (this.#data) this.#renderTimeline();
      });
    });
    this.append(dlg);
    dlg.show(); // nicht modal: Rückfragen des Editors (omp-confirm, z-index 3000) müssen darüber erscheinen
    this.#tplEditor = dlg;
  }
  // Entfernen-Knopf der Zeitleiste: löscht den gewählten Clip bzw. die gewählte Grafik (wie Entf-Taste)
  #rmBtn = (() => {
    const b = btn(t("nc.remove"), "nc-remove-timeline", () => this.#removeSelected(false));
    b.disabled = true;
    b.title = t("nc.removeHint");
    return b;
  })();

  // Platzhalter (noch ohne Vorlage, 5 s) an der Einfügemarke; das Grafikfenster öffnet sich gleich zum Wählen der Vorlage.
  #addGfx() {
    const p = this.#data!.project;
    const fps = p.rate.num / p.rate.den;
    const g: Gfx = { id: uid(), ref: "", at: this.#cursor, len: Math.round(fps * 5) };
    this.#closeGfxDialog("keep");
    // Stand vor dem Anlegen: „Abbrechen“ im Grafikfenster nimmt die neue Grafik wieder weg
    this.#gfxDraft = { id: g.id, before: null, doc: JSON.stringify(p.doc), dirty: this.#dirty };
    p.doc.graphics = [...(p.doc.graphics ?? []), g];
    this.#selectedGfx = g.id;
    this.#selected = "";
    this.#touch();
    this.#openGfxDialog(g.id);
    if (!this.#templates.length) {
      // Liste noch leer (z. B. Vorlagen eben erst importiert): neu laden und das Fenster mit der Auswahl neu aufbauen
      void listTemplates().then((tp) => {
        this.#templates = tp;
        if (this.#gfxDialog?.dataset.gfx === g.id) this.#openGfxDialog(g.id);
      });
    }
  }

  // Grafikfenster: frei stehendes, nicht-modales Fenster rechts oben (Monitor und Zeitleiste bleiben bedienbar, Eingaben wirken
  // sofort in Monitor/Vorschau). „Speichern“ speichert das Projekt, „Speichern und Vorschau rendern“ startet danach die Vorschau im
  // Hintergrund. ✕, „Abbrechen“ oder Esc verwerfen die Änderungen an dieser Grafik seit dem Öffnen (eine eben mit „＋ Grafik“
  // angelegte Grafik verschwindet dann wieder). Die Auswahl eines anderen Elements schließt das Fenster und behält die Änderungen.
  #gfxDown = { id: "", t: 0 };
  #gfxDialog: HTMLDialogElement | null = null;
  /** Stand beim Öffnen des Grafikfensters zum Verwerfen: die Grafik selbst, dazu Dokument und „ungespeichert“. */
  #gfxDraft: { id: string; before: Gfx | null; doc: string; dirty: boolean } | null = null;
  #closeGfxDialog(how: "cancel" | "keep" | "rebuild" = "cancel") {
    this.#gfxDialog?.close();
    this.#gfxDialog?.remove();
    this.#gfxDialog = null;
    this.#gfxForm = null;
    this.#gfxDialogSync = null;
    if (how === "rebuild") return;
    const d = this.#gfxDraft;
    this.#gfxDraft = null;
    const p = this.#data?.project;
    // verwerfen, solange die Grafik noch da ist (entfernt = nichts wiederherzustellen)
    if (how !== "cancel" || !d || !p || !(p.doc.graphics ?? []).some((g) => g.id === d.id)) return;
    const restored = restoreGfx(p.doc.graphics ?? [], d.id, d.before);
    if (JSON.stringify(p.doc.graphics ?? []) === JSON.stringify(restored)) return;
    p.doc.graphics = restored;
    // wurde sonst nichts geändert, gilt wieder der Stand von vorher („gespeichert“)
    this.#dirty = JSON.stringify(p.doc) === d.doc ? d.dirty : true;
    if (this.#selectedGfx === d.id && !d.before) this.#selectedGfx = "";
    this.#renderAll();
    this.#gfx.show(p.doc.graphics, this.#cursor, p.rate.num / p.rate.den);
    this.#showOutStale();
  }
  /** Übernimmt die Änderungen des Grafikfensters und speichert das Projekt; mit render danach Vorschau rendern (im Hintergrund). */
  async #saveGfxDialog(render: boolean) {
    this.#closeGfxDialog("keep");
    if (this.#dirty) await this.#save();
    if (render && !this.#dirty) await this.#render("preview");
  }
  /** Gleicht das Grafikfenster mit dem Dokument ab (Länge, Marken, Vorschau), nachdem Zeitleiste oder Inspektor etwas geändert haben. */
  #gfxDialogSync: (() => void) | null = null;

  // Vorschau einer Grafik des Renderdienstes im Grafikfenster: Standbild genau des Bildes, das gerendert wird, Scrubben über die
  // Bilder der Grafik, „Fortsetzen“- (C) und Aus-Marke (O) am gezeigten Bild setzen. Der Monitor zeigt diese Grafiken nicht.
  #rendererPreview(id: string, tp: Template) {
    const p = this.#data!.project;
    const fps = p.rate.num / p.rate.den;
    const cur = () => (this.#data?.project.doc.graphics ?? []).find((x) => x.id === id);
    const g0 = cur()!;
    // Startbild: die Einfügemarke, wenn sie in der Grafik steht; sonst (oder ganz am Anfang, wo noch nichts eingeblendet ist) nach 1 s
    let frame = this.#cursor > g0.at && this.#cursor < gfxEnd(g0) ? this.#cursor - g0.at : Math.min(g0.len - 1, Math.round(fps));
    const patch = (x: Partial<Gfx>) => {
      p.doc.graphics = changeGfx(p.doc.graphics ?? [], id, x);
      this.#touch();
    };

    const box = el("div", "display:flex;flex-direction:column;gap:6px;");
    box.setAttribute("data-role", "nc-gfx-preview");
    const screen = el("div", "position:relative;height:290px;display:flex;justify-content:center;align-items:center;background:#000;");
    const frameBox = el("div", `position:relative;height:100%;max-width:100%;aspect-ratio:${p.width}/${p.height};` +
      "background:repeating-conic-gradient(#3a3d40 0% 25%,#2a2d30 0% 50%) 0 0/16px 16px;");
    const img = el("img", "position:absolute;inset:0;width:100%;height:100%;object-fit:contain;");
    img.alt = "";
    img.setAttribute("data-role", "nc-gfx-preview-img");
    const status = el("div", "position:absolute;left:6px;top:6px;padding:2px 6px;background:rgba(0,0,0,.65);color:#fff;font-size:var(--omp-font-size-xs);max-width:calc(100% - 24px);");
    status.setAttribute("data-role", "nc-gfx-preview-status");
    frameBox.append(img, status);
    screen.append(frameBox);

    const slider = el("input", "width:100%;min-width:0;margin:0;padding:0;box-sizing:border-box;");
    slider.type = "range";
    slider.min = "0";
    slider.step = "1";
    slider.setAttribute("data-role", "nc-gfx-scrub");
    slider.title = t("nc.gfxScrubHint");
    const marks = el("div", "position:relative;height:14px;margin:0 8px;font-size:10px;line-height:14px;");
    const readout = el("span", "font-variant-numeric:tabular-nums;");
    readout.setAttribute("data-role", "nc-gfx-frame");

    const setC = btn(t("nc.gfxSetContinue"), "nc-gfx-set-c", () => {
      const g = cur();
      if (g) patch(addStep(g, frame));
    });
    setC.title = t("nc.gfxSetContinueHint");
    const setO = btn(t("nc.gfxSetOut"), "nc-gfx-set-o", () => {
      const g = cur();
      if (!g) return;
      const last = g.steps?.length ? g.steps[g.steps.length - 1] : 0;
      if (frame <= last || frame <= 0) return void showToast(t("nc.gfxOutHint"));
      patch({ out: frame });
    });
    setO.title = t("nc.gfxSetOutHint");
    const clear = btn(t("nc.gfxClearMarks"), "nc-gfx-clear-marks", () => patch({ steps: [], out: undefined }));
    const tools = el("div", ROW + "justify-content:space-between;flex-wrap:wrap;");
    const btns = el("span", ROW);
    btns.append(...((tp.stepCount ?? 1) > 1 ? [setC] : []), setO, clear);
    tools.append(readout, btns);

    // Länge in Bildern, daneben mm:ss
    const lenRow = el("label", ROW);
    const len = el("input", "width:80px;");
    len.type = "number";
    len.min = "1";
    len.setAttribute("data-role", "nc-gfx-dialog-len");
    const lenText = el("span", DIM);
    len.addEventListener("change", () => Number(len.value) >= 1 && patch({ len: Number(len.value) }));
    lenRow.append(el("span", "", t("nc.gfxLen")), len, lenText);
    box.append(screen, slider, marks, tools, lenRow);

    // Standbilder: immer nur eine Anfrage unterwegs; danach gleich die neueste Stellung (beim Ziehen folgt das Bild so schnell,
    // wie der Dienst rendert). Gleiche Stellung wird nicht erneut angefragt.
    let busy = false, have = "";
    let timer: ReturnType<typeof setTimeout> | undefined;
    const sig = (g: Gfx) => JSON.stringify([g.ref, g.data, g.steps, g.out, g.len, frame]);
    const load = async () => {
      const g = cur();
      if (busy || !g || !box.isConnected || sig(g) === have) return;
      busy = true;
      const s = sig(g);
      status.textContent = t("nc.gfxPreviewWait");
      status.style.color = "#fff";
      status.style.display = "";
      try {
        const b = await fetchPreview(p.id, g, frame);
        const old = img.src;
        img.src = URL.createObjectURL(b);
        if (old.startsWith("blob:")) URL.revokeObjectURL(old);
        status.style.display = "none";
      } catch (e) {
        status.textContent = e instanceof Error ? e.message : String(e);
        status.style.color = "var(--omp-error)";
      } finally {
        have = s;
        busy = false;
      }
      void load();
    };
    const request = (delay = 0) => {
      clearTimeout(timer);
      timer = setTimeout(() => void load(), delay);
    };

    const show = () => {
      const g = cur();
      if (!g) return;
      frame = Math.min(Math.max(0, frame), g.len - 1);
      slider.max = String(g.len - 1);
      slider.value = String(frame);
      readout.textContent = t("nc.gfxFrame", { p0: String(frame), p1: String(g.len), p2: fmtDur(frame, fps) });
      if (document.activeElement !== len) len.value = String(g.len);
      lenText.textContent = `(${fmtDur(g.len, fps)})`;
      const pos = (f: number) => `${(f / Math.max(1, g.len - 1)) * 100}%`;
      const mark = (f: number, text: string, color: string, role: string) => {
        const m = el("span", `position:absolute;top:0;left:${pos(f)};transform:translateX(-50%);padding:0 3px;cursor:pointer;color:#000;background:${color};`, text);
        m.setAttribute("data-role", role);
        m.title = `${text} · ${f} (${fmtDur(f, fps)})`;
        m.addEventListener("click", () => {
          frame = f;
          show();
          request();
        });
        return m;
      };
      marks.replaceChildren(...(g.steps ?? []).map((s) => mark(s, "C", "#fff", "nc-gfx-mark-c")), ...(g.out ? [mark(g.out, "O", "#f2c14e", "nc-gfx-mark-o")] : []));
    };
    slider.addEventListener("input", () => {
      frame = Number(slider.value);
      show();
      request();
    });
    const key = (e: KeyboardEvent): boolean => {
      const tg = e.target as HTMLElement;
      if (tg !== slider && tg.closest("input,textarea,select,[contenteditable=true]")) return false; // Tippen in Feldern
      const k = e.key.toLowerCase();
      if (k === "c" && (tp.stepCount ?? 1) > 1) setC.click();
      else if (k === "o") setO.click();
      else if ((k === "arrowleft" || k === "arrowright") && tg !== slider) {
        frame += (k === "arrowleft" ? -1 : 1) * (e.shiftKey ? 10 : 1);
        show();
        request();
      } else return false;
      return true;
    };
    show();
    return {
      el: box,
      key,
      /** nach Änderungen am Dokument (Felder: verzögert, damit nicht jeder Tastendruck rendert) */
      sync: (typing = false) => {
        show();
        request(typing ? 300 : 0);
      },
      dispose: () => {
        clearTimeout(timer);
        if (img.src.startsWith("blob:")) URL.revokeObjectURL(img.src);
      },
    };
  }
  #openGfxDialog(id: string) {
    const p = this.#data!.project;
    const g = (p.doc.graphics ?? []).find((x) => x.id === id);
    if (!g) return;
    const tp = this.#templates.find((x) => x.id === g.ref);
    // gleiche Grafik: Fenster nur neu aufbauen (andere Vorlage, neue Liste), der Entwurf bleibt; sonst den alten verwerfen
    this.#closeGfxDialog(this.#gfxDraft?.id === id ? "rebuild" : "keep");
    if (this.#gfxDraft?.id !== id) this.#gfxDraft = { id, before: structuredClone(g), doc: JSON.stringify(p.doc), dirty: this.#dirty };
    const dlg = document.createElement("dialog");
    dlg.setAttribute("data-role", "nc-gfx-dialog");
    dlg.dataset.gfx = id;
    dlg.style.cssText = "position:fixed;inset:56px 16px auto auto;margin:0;width:560px;max-width:calc(100vw - 32px);min-height:min(420px,calc(100vh - 100px));max-height:calc(100vh - 80px);display:flex;flex-direction:column;" +
      "padding:0;border:1px solid var(--omp-border);border-radius:0;background:var(--omp-bg-2,#1c1f22);color:var(--omp-text,#e8eaed);box-shadow:none;";
    const head = el("div", "display:flex;align-items:center;justify-content:space-between;gap:8px;padding:8px 10px;border-bottom:1px solid var(--omp-border);font-weight:600;");
    const close = btn("✕", "nc-gfx-dialog-close", () => this.#closeGfxDialog("cancel"));
    close.title = t("nc.gfxCancelHint");
    // oben: Auswahl der Vorlage (bei einem Platzhalter der erste Schritt)
    const pick = this.#templateSelect(g.ref);
    pick.addEventListener("change", () => pick.value && this.#setTemplate(id, pick.value));
    const title = el("span", "display:flex;align-items:center;gap:8px;min-width:0;flex:1;");
    title.append(el("span", "flex-shrink:0;", `${t("nc.gfx")}:`), pick);
    head.append(title, close);
    const body = el("div", "overflow-y:auto;padding:14px;display:flex;flex-direction:column;gap:12px;flex:1;");
    // unten: Abbrechen (verwirft alles seit dem Öffnen) · Speichern · Speichern und Vorschau rendern
    const foot = el("div", "display:flex;justify-content:flex-end;gap:8px;flex-wrap:wrap;padding:8px 10px;border-top:1px solid var(--omp-border);");
    const cancel = btn(t("nc.gfxCancel"), "nc-gfx-cancel", () => this.#closeGfxDialog("cancel"));
    cancel.title = t("nc.gfxCancelHint");
    const save = btn(t("nc.save"), "nc-gfx-save", () => void this.#saveGfxDialog(false));
    save.className = "omp-btn-primary";
    const saveRender = btn(t("nc.gfxSaveRender"), "nc-gfx-save-render", () => void this.#saveGfxDialog(true));
    saveRender.title = t("nc.gfxSaveRenderHint");
    foot.append(cancel, save, saveRender);
    dlg.append(head, body, foot);
    dlg.addEventListener("keydown", (e) => {
      e.stopPropagation(); // Tasten gehören dem Fenster, nicht der Zeitleiste
      if (e.key === "Escape") {
        e.preventDefault();
        this.#closeGfxDialog("cancel");
      }
    });
    if (!tp) {
      const hint = el("div", DIM + "font-size:inherit;", g.ref ? t("nc.gfxMissing", { p0: g.ref }) : t("nc.gfxChooseHint"));
      hint.setAttribute("data-role", "nc-gfx-choose-hint");
      body.append(hint);
      this.append(dlg);
      dlg.show();
      this.#gfxDialog = dlg;
      dlg.addEventListener("close", () => {
        if (this.#gfxDialog === dlg) this.#gfxDialog = null;
      });
      pick.focus();
      return;
    }
    const pv = tp.provider === "renderer" ? this.#rendererPreview(id, tp) : null;
    if (pv) body.append(pv.el);
    this.#gfxForm = buildFields(tp.schema, g.data ?? {}, () => {
      // Eingaben sofort in der Vorschau zeigen; Zeitleiste und Inspektor bleiben stehen (Tippen nicht unterbrechen)
      p.doc.graphics = changeGfx(p.doc.graphics ?? [], g.id, { data: this.#gfxForm!.get() as Record<string, unknown> });
      this.#dirty = true;
      this.#state.textContent = t("nc.dirty");
      this.#gfx.show(p.doc.graphics, this.#cursor, p.rate.num / p.rate.den);
      this.#showOutStale();
      pv?.sync(true);
    }, { add: t("nc.gfxAddItem"), remove: t("nc.remove") });
    body.append(this.#gfxForm.el);
    this.#gfxDialogSync = pv ? () => pv.sync() : null;
    dlg.addEventListener("close", () => {
      pv?.dispose();
      if (this.#gfxDialog === dlg) this.#gfxDialog = null;
    });
    // C/O und Pfeile fürs Scrubben (Weitergabe an die Zeitleiste ist oben schon gesperrt)
    dlg.addEventListener("keydown", (e) => {
      if (e.target !== pick && pv?.key(e)) e.preventDefault();
    });
    this.append(dlg);
    dlg.show();
    this.#gfxDialog = dlg;
    if (pv) {
      pv.sync();
      dlg.querySelector<HTMLElement>("[data-role=nc-gfx-scrub]")?.focus();
    } else dlg.querySelector<HTMLElement>("input,select,textarea")?.focus();
  }

  #renderGfxInspector(g: Gfx) {
    const p = this.#data!.project;
    const tp = this.#templates.find((x) => x.id === g.ref);
    this.#inspector.replaceChildren(el("div", "font-weight:600;margin-bottom:4px;", t("nc.gfx")), el("div", DIM, g.ref ? tp?.label ?? g.ref : t("nc.gfxPlaceholder")));
    const patch = (x: Partial<Gfx>) => {
      p.doc.graphics = changeGfx(p.doc.graphics ?? [], g.id, x);
      this.#touch();
    };
    const num = (key: "at" | "len", label: string) => {
      const row = el("label", "display:flex;justify-content:space-between;gap:6px;margin-top:4px;align-items:center;");
      const i = el("input", "width:90px;");
      i.type = "number";
      i.setAttribute("data-role", `nc-gfx-${key}`);
      i.required = true;
      i.min = "0";
      i.value = String(g[key]);
      i.addEventListener("change", () => Number.isFinite(Number(i.value)) && patch({ [key]: Number(i.value) }));
      row.append(el("span", "", label), i);
      this.#inspector.append(row);
    };
    num("at", t("nc.at"));
    num("len", t("nc.gfxLen"));
    const fps = p.rate.num / p.rate.den;
    const dur = el("div", DIM + "text-align:right;", t("nc.gfxDur", { p0: String(g.len), p1: fmtDur(g.len, fps) }));
    dur.setAttribute("data-role", "nc-gfx-dur");
    this.#inspector.append(dur);
    if ((tp?.stepCount ?? 1) > 1 || g.steps?.length) {
      const row = el("label", "display:flex;justify-content:space-between;gap:6px;margin-top:4px;align-items:center;");
      const i = el("input", "width:110px;");
      i.setAttribute("data-role", "nc-gfx-steps");
      i.title = t("nc.gfxStepsHint");
      i.value = (g.steps ?? []).join(", ");
      i.addEventListener("change", () => patch({ steps: parseSteps(i.value, g.len) }));
      row.append(el("span", "", t("nc.gfxSteps")), i);
      this.#inspector.append(row);
    }
    {
      // Aus-Marke: Beginn der Ausblendung; leer = automatisch
      const row = el("label", "display:flex;justify-content:space-between;gap:6px;margin-top:4px;align-items:center;");
      const i = el("input", "width:90px;");
      i.type = "number";
      i.min = "1";
      i.placeholder = "auto";
      i.setAttribute("data-role", "nc-gfx-out");
      i.title = t("nc.gfxOutHint");
      i.value = g.out ? String(g.out) : "";
      i.addEventListener("change", () => {
        const v = i.value.trim() === "" ? undefined : Number(i.value);
        if (v !== undefined && !Number.isFinite(v)) return;
        patch({ out: v });
        if (v !== undefined && !(p.doc.graphics ?? []).find((x) => x.id === g.id)?.out) showToast(t("nc.gfxOutHint"));
      });
      row.append(el("span", "", t("nc.gfxOut")), i);
      this.#inspector.append(row);
    }
    if (tp && (rendererAvailable || tp.needsRenderer)) {
      // Anbieter je Vorlage (gilt für die Vorlage, nicht nur diese Grafik)
      const row = el("label", "display:flex;justify-content:space-between;gap:6px;margin-top:4px;align-items:center;");
      const s = el("select", "max-width:150px;");
      s.setAttribute("data-role", "nc-gfx-provider");
      const name = (v?: string) => v === "renderer" ? t("nc.gfxProviderRenderer") : t("nc.gfxProviderBuiltin");
      for (const [v, label] of [["", t("nc.gfxProviderAuto", { p0: name(tp.providerAuto) })], ["builtin", name("builtin")], ["renderer", name("renderer")]]) {
        const o = el("option", "", label);
        o.value = v;
        s.append(o);
      }
      s.value = tp.providerSet ?? "";
      s.disabled = !rendererAvailable;
      s.addEventListener("change", async () => {
        const r = await setProvider(tp.id, s.value as "" | "builtin" | "renderer");
        if (!r.list) return toastError(r.error ?? "");
        this.#templates = r.list;
        this.#gfx.clear();
        this.#renderAll();
        const open = this.#gfxDialog?.dataset.gfx;
        if (open) this.#openGfxDialog(open); // neu aufbauen (andere Vorschau), Entwurf bleibt
      });
      row.append(el("span", "", t("nc.gfxProvider")), s);
      this.#inspector.append(row);
      if (tp.needsRenderer) this.#inspector.append(el("div", "color:var(--omp-warning,#f2c14e);font-size:var(--omp-font-size-xs);margin-top:4px;", t("nc.gfxNeedsRenderer")));
    }
    // Grafikfenster: Vorlage wählen bzw. Felder/Vorschau
    const edit = btn(tp ? t("nc.gfxEdit") : t("nc.gfxChoose"), "nc-gfx-edit", () => this.#openGfxDialog(g.id));
    edit.className = "omp-btn-primary";
    edit.style.marginTop = "8px";
    this.#inspector.append(edit);
    if (!this.#templates.length) this.#inspector.append(el("div", DIM + "margin-top:6px;", t("nc.gfxNoNode")));
    const act = el("div", ROW + "margin-top:8px;");
    act.append(btn(t("nc.remove"), "nc-gfx-remove", () => this.#removeSelected(false)));
    this.#inspector.append(act);
    if (this.#gfxDialog?.dataset.gfx === g.id) this.#gfxDialogSync?.();
  }

  // ---- Voice-over ------------------------------------------------------------

  async #toggleRecording(button: HTMLButtonElement, latencyMs: number) {
    if (this.#recorder) return this.#recorder.stop();
    let stream: MediaStream;
    try {
      stream = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: false, noiseSuppression: false, autoGainControl: false } });
    } catch {
      return toastError(t("nc.noMic"));
    }
    const project = this.#data!.project;
    const at = this.#cursor;
    const chunks: Blob[] = [];
    const rec = new MediaRecorder(stream);
    this.#recorder = rec;
    rec.ondataavailable = (e) => chunks.push(e.data);
    this.#meterStop = startMeter(stream, this.#meterBar, this.#meterText);
    rec.onstop = async () => {
      this.#recorder = null;
      this.#meterStop?.();
      this.#meterStop = null;
      this.#stopLive();
      button.textContent = t("nc.record");
      this.#preview.pause();
      this.#preview.muted = false;
      stream.getTracks().forEach((x) => x.stop());
      if (this.#data?.project !== project) return;
      const r = await call<Source>("POST", `/projects/${project.id}/voice`, new Blob(chunks, { type: rec.mimeType }));
      if (!r.ok) return toastError(r.error);
      this.#sources.set(r.data.ref, r.data);
      // Die Verzögerung von Mikrofon und Browser liegt am Anfang der Aufnahme: dort abschneiden.
      const skip = Math.max(0, Math.round(latencyMs * project.rate.num / (1000 * project.rate.den)));
      if (skip >= r.data.frames) return;
      project.doc.clips = overwrite(project.doc.clips, { ref: r.data.ref, in: skip, out: r.data.frames }, ["a2"], at, uid);
      this.#touch();
    };
    rec.start();
    button.textContent = t("nc.stop");
    // Zeitleiste stumm live mitlaufen lassen (ohne vorher zu rendern), damit auf das Bild gesprochen werden kann
    void this.#startLive(true);
  }

  // ---- Live-Vorschau der Zeitleiste --------------------------------------------

  // Startet an der Einfügemarke (am Ende: von vorn). muted: nur Bild (Voice-over-Aufnahme).
  async #startLive(muted: boolean) {
    unlockAudio(); // noch im Klick: der Browser lässt Ton nur nach einer Nutzeraktion zu
    if (!this.#data || this.#live) return;
    const p = this.#data.project;
    const total = timelineLength(p.doc.clips);
    if (total === 0) return;
    // Proxys aller Materialquellen (Voice-over braucht keinen)
    const refs = [...new Set(p.doc.clips.map((c) => c.ref).filter((r) => !r.startsWith("vo:") && !this.#trimProxies.has(r)))];
    const got = await Promise.all(refs.map((ref) => call<{ proxy: Proxy }>("POST", "/proxy", { ref })));
    let missing = 0;
    got.forEach((r, i) => {
      if (r.ok && r.data.proxy.state === "done") this.#trimProxies.set(refs[i], r.data.proxy);
      else missing++;
    });
    if (missing) showToast(t("nc.liveNoProxy", { p0: missing }));
    if (this.#live || !this.isConnected || this.#data?.project !== p) return;
    const f0 = this.#cursor >= total ? 0 : this.#cursor;
    this.#cursorPlayer.video.muted = true;
    // Töne vorladen, bevor die Uhr läuft: sonst setzt der Ton in den ersten Sekunden mehrfach aus (Stück lädt noch, Nachsetzen unterbricht erneut).
    const lanes = { a1: new LiveLane(), a2: new LiveLane() };
    if (!muted) {
      await Promise.all((["a1", "a2"] as const).map((tr) => {
        const a = laneAt(p.doc.clips, tr, f0);
        const px = a && !a.clip.ref.startsWith("vo:") ? this.#trimProxies.get(a.clip.ref) : undefined;
        const r = a ? this.#sources.get(a.clip.ref)?.rate ?? p.rate : p.rate;
        return px ? lanes[tr].mat.prime(px, r.num / r.den, a!.srcFrame) : Promise.resolve();
      }));
      if (this.#live || !this.isConnected || this.#data?.project !== p) return;
    }
    for (const ln of Object.values(lanes)) ln.mat.onBlocked = () => this.#audioBlocked();
    this.#onlyPlay("live");
    this.#live = { raf: 0, t0: performance.now(), f0, f: f0, muted, cur: {}, synced: {}, a1: lanes.a1, a2: lanes.a2 };
    if (this.#liveButton) this.#liveButton.textContent = t("nc.liveStop");
    this.#showPlaying();
    this.#deckChanged();
    this.#liveTick();
  }

  #blockedShown = false;
  // Der Browser lässt Ton erst nach einer Nutzeraktion zu: einmal darauf hinweisen, danach reicht ein Klick in die Seite.
  #audioBlocked() {
    if (this.#blockedShown) return;
    this.#blockedShown = true;
    unlockAudio();
    toastError(t("nc.audioBlocked"));
    addEventListener("pointerdown", () => {
      this.#blockedShown = false;
    }, { once: true });
  }

  #stopLive() {
    const l = this.#live;
    if (!l) return;
    cancelAnimationFrame(l.raf);
    this.#live = null;
    this.#cursorPlayer.video.pause();
    l.a1.clear();
    l.a2.clear();
    if (this.#liveButton) this.#liveButton.textContent = t("nc.livePlay");
    this.#showPlaying();
    this.#deckChanged();
    this.#cursor = Math.round(l.f);
    this.#cursorWanted = null;
    if (this.#data) this.#renderTimeline();
  }

  #liveTick() {
    const l = this.#live, d = this.#data;
    if (!l || !d) return;
    const p = d.project, fps = p.rate.num / p.rate.den;
    const f = l.f0 + (performance.now() - l.t0) / 1000 * fps;
    l.f = f;
    if (f >= timelineLength(p.doc.clips)) return this.#stopLive();
    const fi = Math.floor(f);
    // Bildspur im Monitor
    const v = laneAt(p.doc.clips, "v", fi);
    this.#liveFollow("v", v?.clip ?? null, v?.srcFrame ?? 0, this.#cursorPlayer, null, 0);
    // Tonspuren
    for (const tr of ["a1", "a2"] as const) {
      const a = laneAt(p.doc.clips, tr, fi);
      const vol = a && !l.muted ? clipVolume(p.doc.clips, a.clip, fi, p.rate) : 0;
      this.#liveFollow(tr, a?.clip ?? null, a?.srcFrame ?? 0, l[tr].seg, l[tr], vol);
    }
    this.#gfx.show(p.doc.graphics ?? [], fi, fps);
    // Einfügemarke mitführen, ohne die Zeitleiste neu aufzubauen
    for (const m of this.#timeline.querySelectorAll<HTMLElement>("[data-cursor-offset]")) m.style.left = `${f * this.#scale + Number(m.dataset.cursorOffset)}px`;
    this.#cursorLabel.textContent = `▶ ${timecode(fi, p.rate.num, p.rate.den)}`;
    l.raf = requestAnimationFrame(() => this.#liveTick());
  }

  // Hält einen Spur-Player beim gewünschten Clip und Quellbild: Wechsel → neu laden; Abweichung > 12 Bilder → nachsetzen,
  // höchstens einmal je Sekunde (die Bildposition des Players kommt nur mit timeupdate, ein Stück lädt erst).
  #liveFollow(track: string, c: Clip | null, srcFrame: number, seg: SegmentPlayer, lane: LiveLane | null, volume: number) {
    const l = this.#live!;
    const changed = (c?.id ?? "") !== (l.cur[track] ?? "");
    l.cur[track] = c?.id ?? "";
    if (!c) {
      if (changed) lane ? lane.stop() : seg.clear();
      return;
    }
    const rate = this.#sources.get(c.ref)?.rate ?? this.#data!.project.rate;
    if (c.ref.startsWith("vo:") && lane) {
      const want = srcFrame * rate.den / rate.num;
      if (changed) {
        lane.seg.video.pause();
        lane.mat.pause();
        lane.audio.src = mediaUrl(`voice/${c.ref.slice(3)}.wav`);
        lane.audio.addEventListener("error", () => toastError(t("nc.voiceUnavailable")), { once: true });
        lane.audio.currentTime = want;
        void lane.audio.play().catch(() => {});
      } else if (Math.abs(lane.audio.currentTime - want) > 0.25) lane.audio.currentTime = want;
      lane.audio.volume = volume;
      return;
    }
    const proxy = this.#trimProxies.get(c.ref);
    if (!proxy) return; // Proxy noch nicht fertig: diese Spur bleibt stumm bzw. schwarz
    if (lane) { // Tonspur: lückenlos über zwei Audio-Elemente (kein Bild nötig)
      lane.audio.pause();
      lane.seg.video.pause();
      lane.mat.follow(proxy, rate.num / rate.den, srcFrame, volume, performance.now());
      return;
    }
    if (changed) {
      l.synced[track] = performance.now();
      seg.load(proxy, rate);
      seg.seek(srcFrame);
      void seg.video.play().catch(() => {});
    } else if (Math.abs(seg.frame - srcFrame) > 12 && performance.now() - (l.synced[track] ?? 0) > 1000) {
      l.synced[track] = performance.now();
      seg.seek(srcFrame);
      void seg.video.play().catch(() => {});
    }
  }

  // ---- Ausgabe ---------------------------------------------------------------

  async #render(profile: string) {
    if (this.#dirty) return toastError(t("nc.saveFirst"));
    const id = this.#data!.project.id;
    const r = await call("POST", `/projects/${id}/${profile === "preview" ? "preview" : `render/${profile}`}`);
    if (!r.ok) return toastError(r.error);
    showToast(t("nc.renderStarted"));
    void this.#pollJobs();
  }

  async #export(path: string, suffix: string) {
    if (this.#dirty) return toastError(t("nc.saveFirst"));
    const p = this.#data!.project;
    const r = await call("GET", `/projects/${p.id}/${path}`);
    if (!r.ok) return toastError(r.error);
    download(`${p.title}.${suffix}`, r.data);
  }

  // Direkt sendbare Schnittliste an eine Playout-Automation ANHÄNGEN (nie ersetzen: die Liste kann auf Sendung sein).
  async #toPlayout() {
    if (this.#dirty) return toastError(t("nc.saveFirst"));
    const p = this.#data!.project;
    const r = await call<{ document: string; documentProblems?: string[] | null; events: unknown[] }>("GET", `/projects/${p.id}/playout`);
    if (!r.ok) return toastError(r.error);
    if (!r.data.document) return toastError((r.data.documentProblems ?? []).join(" · "));
    const [instances, nodes] = await Promise.all([apiFetch("/api/v1/instances"), apiFetch("/api/v1/nodes")]);
    if (!instances.ok || !nodes.ok) return toastError(t("nc.playoutDenied"));
    const types = new Set(((await instances.json()) as { id: string; type: string }[]).filter((x) => x.type === "omp-playout-automation").map((x) => x.id));
    const targets = ((await nodes.json()) as { id: string; label: string; online: boolean; instance_id?: string }[])
      .filter((n) => n.online && n.instance_id && types.has(n.instance_id));
    if (targets.length === 0) return toastError(t("nc.noAutomation"));
    this.#direct.replaceChildren(el("span", "", t("nc.pickAutomation")), ...targets.map((n) =>
      btn(n.label, "nc-automation", async () => {
        if (!(await confirmDialog(t("nc.appendAsk", { p0: r.data.events.length, p1: n.label })))) return;
        const res = await apiFetch(`/api/v1/nodes/${n.id}/methods/playlist.import`, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ documentJson: r.data.document, mode: "append" }),
        });
        if (!res.ok) return toastError(t("nc.error", { p0: `HTTP ${res.status} ${await res.text()}` }));
        this.#direct.textContent = t("nc.appended", { p0: n.label });
      })
    ));
  }

  async #pollJobs() {
    clearTimeout(this.#jobTimer);
    const data = this.#data;
    if (!data) return;
    const r = await call<ProjectData>("GET", `/projects/${data.project.id}`);
    if (!r.ok || !this.isConnected || this.#data?.project !== data.project) return;
    const jobs = r.data.renders;
    this.#jobs.replaceChildren(...jobs.slice(0, 4).map((j) => {
      const state = j.state === "done" && j.assetId ? t("nc.inReview") : j.state === "running" ? t("nc.runningPct", { p0: j.progress ?? 0 }) : t(`nc.${j.state}`);
      const row = el("div", j.state === "failed" ? "color:var(--omp-error);" : "", t("nc.job", { p0: j.profile, p1: state }) + (j.error ? ` — ${j.error}` : ""));
      if (j.state === "running" || j.state === "queued") {
        // Fortschrittsbalken fester Höhe (kein Layout-Sprung beim Wechsel wartet → läuft)
        row.dataset.role = "nc-job-progress";
        const bar = el("div", "height:4px;background:var(--omp-surface-raised);border-radius:0;overflow:hidden;margin:2px 0 4px;");
        bar.setAttribute("role", "progressbar");
        bar.setAttribute("aria-valuenow", String(j.progress ?? 0));
        bar.append(el("div", `height:100%;width:${j.state === "running" ? j.progress ?? 0 : 0}%;background:var(--omp-info);transition:width .4s;`));
        row.append(bar);
      }
      return row;
    }));
    const preview = jobs.find((j) => j.profile === "preview" && j.state === "done");
    if (preview) {
      if (preview.id !== this.#previewShown) {
        this.#previewShown = preview.id;
        this.#preview.src = mediaUrl(`render/${preview.id}`);
      }
      this.#previewRev = preview.revision;
    }
    this.#showOutStale();
    this.#deckChanged();
    if (jobs.some((j) => j.state === "queued" || j.state === "running")) this.#jobTimer = setTimeout(() => void this.#pollJobs(), 1500);
  }
}

customElements.define("omp-newscut-view", NewsCutView);
