// Live-Bilder von Nodes per Push (docs/decisions.md 2026-12-02), global als `ompPictures`, damit auch nachgeladene Node-Bundles
// sie nutzen. Je Node+Parameter+Rate EINE WebSocket-Verbindung für beliebig viele <img>; kommt keine zustande, Einzelbild-
// Polling. Jedes <img> bekommt wie gewohnt "load" bzw. bei fehlendem Bild "error". `attach` darf beliebig oft aufgerufen
// werden; Bilder, die aus dem DOM verschwinden, werden selbst abgemeldet, im verborgenen Tab ruht alles.

export interface PictureOptions {
  /** Parameter mit der Bild-URL (Standard `previewUrl`). */
  param?: string;
  /** Höchstrate in Bildern/s; ohne Angabe jedes Bild. */
  fps?: number;
  /** Takt des Rückfall-Pollings in ms. */
  pollMs?: number;
}

const TOKEN_KEY = "omp-auth-token";
const SWEEP_MS = 1000;
const RETRY_MS = 3000;

interface Viewer {
  img: HTMLImageElement;
  seen: boolean;
  since: number;
}

interface Stream {
  viewers: Map<HTMLImageElement, Viewer>;
  base: string;
  query: string;
  pollMs: number;
  ws?: WebSocket;
  poll?: number;
  retry?: number;
  objectUrl?: string;
  /** Letzter Stand war "kein Bild". */
  empty: boolean;
}

const streams = new Map<string, Stream>();
const byImg = new Map<HTMLImageElement, string>();
let sweep: number | undefined;

function queryString(fps: number | undefined): string {
  const q = new URLSearchParams();
  try {
    const token = localStorage.getItem(TOKEN_KEY);
    if (token) q.set("access_token", token);
  } catch { /* ohne Speicher trägt das Sitzungs-Cookie */ }
  if (fps) q.set("fps", String(fps));
  return q.toString();
}

function blank(img: HTMLImageElement) {
  img.removeAttribute("src");
  img.dispatchEvent(new Event("error"));
}

function stopPolling(s: Stream) {
  clearInterval(s.poll);
  s.poll = undefined;
}

function startPolling(s: Stream) {
  stopPolling(s);
  const next = (img: HTMLImageElement) => (img.src = `${s.base}?${s.query}${s.query ? "&" : ""}_=${Date.now()}`);
  s.viewers.forEach((v) => next(v.img));
  s.poll = setInterval(() => s.viewers.forEach((v) => v.img.complete && next(v.img)), s.pollMs) as unknown as number;
}

function connect(s: Stream) {
  const scheme = location.protocol === "https:" ? "wss" : "ws";
  const ws = new WebSocket(`${scheme}://${location.host}${s.base}/ws${s.query ? `?${s.query}` : ""}`);
  s.ws = ws;
  ws.onmessage = (ev: MessageEvent) => {
    if (s.ws !== ws) return;
    stopPolling(s);
    // Quittung erst, wenn das Bild verarbeitet ist: so staut sich bei langsamen Betrachtern nichts.
    const ack = () => ws.readyState === WebSocket.OPEN && ws.send("1");
    s.empty = typeof ev.data === "string";
    if (s.empty) {
      s.viewers.forEach((v) => blank(v.img));
      return;
    }
    const previous = s.objectUrl;
    const url = (s.objectUrl = URL.createObjectURL(ev.data as Blob));
    const decoded = [...s.viewers.values()].map((v) => {
      v.img.src = url;
      return v.img.decode();
    });
    Promise.allSettled(decoded).then(() => {
      if (previous) URL.revokeObjectURL(previous);
      ack();
    });
  };
  ws.onclose = () => {
    if (s.ws !== ws) return;
    if (!s.poll) startPolling(s);
    s.retry = setTimeout(() => connect(s), RETRY_MS) as unknown as number;
  };
}

function close(s: Stream) {
  const ws = s.ws;
  s.ws = undefined;
  ws?.close();
  stopPolling(s);
  clearTimeout(s.retry);
  if (s.objectUrl) URL.revokeObjectURL(s.objectUrl);
  s.objectUrl = undefined;
}

function detach(img: HTMLImageElement) {
  const key = byImg.get(img);
  if (key === undefined) return;
  byImg.delete(img);
  const s = streams.get(key);
  if (!s) return;
  s.viewers.delete(img);
  if (!s.viewers.size) {
    close(s);
    streams.delete(key);
  }
  if (!streams.size) {
    clearInterval(sweep);
    sweep = undefined;
  }
}

function tick() {
  const now = Date.now();
  for (const s of streams.values()) {
    for (const v of s.viewers.values()) {
      if (v.img.isConnected) v.seen = true;
      // Frisch erzeugte Elemente hängen evtl. noch nicht im DOM.
      else if (v.seen || now - v.since > 5000) detach(v.img);
    }
    // Gerade abgemeldet: nicht neu verbinden (sonst bliebe eine verwaiste Verbindung offen).
    if (!s.viewers.size) continue;
    const hidden = document.hidden;
    if (hidden && (s.ws || s.poll)) close(s);
    else if (!hidden && !s.ws) connect(s);
  }
}

/** Zeigt in `img` laufend die Bilder von `nodeId`; ein erneuter Aufruf mit anderer Quelle meldet um. */
function attach(img: HTMLImageElement, nodeId: string, opts: PictureOptions = {}) {
  const base = `/api/v1/nodes/${encodeURIComponent(nodeId)}/stream/${encodeURIComponent(opts.param ?? "previewUrl")}`;
  const query = queryString(opts.fps);
  const key = `${base}?${query}`;
  if (byImg.get(img) === key) return;
  detach(img);
  let s = streams.get(key);
  const isNew = !s;
  if (!s) {
    s = { viewers: new Map(), base, query, pollMs: opts.pollMs ?? (opts.fps ? Math.round(1000 / opts.fps) : 500), empty: false };
    streams.set(key, s);
  }
  s.viewers.set(img, { img, seen: img.isConnected, since: Date.now() });
  byImg.set(img, key);
  if (isNew) connect(s);
  // Ein später Hinzugekommener sieht sofort den letzten Stand (stehende Quellen senden nichts Neues).
  else if (s.empty) queueMicrotask(() => blank(img));
  else if (s.objectUrl) img.src = s.objectUrl;
  else if (s.poll) startPolling(s);
  sweep ??= setInterval(tick, SWEEP_MS) as unknown as number;
}

/** Takt des Rückfall-Pollings für ein bereits angemeldetes Bild ändern. */
function setPollMs(img: HTMLImageElement, ms: number) {
  const s = streams.get(byImg.get(img) ?? "");
  if (!s || s.pollMs === ms) return;
  s.pollMs = ms;
  if (s.poll) startPolling(s);
}

export const ompPictures = { attach, detach, setPollMs };
export type OmpPictures = typeof ompPictures;

(globalThis as unknown as { ompPictures: OmpPictures }).ompPictures = ompPictures;
