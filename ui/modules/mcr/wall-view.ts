// Multiview-Wand (106.13f): alle laufenden und nächsten Events dynamisch. Events mit Fehlern/Alarmen erscheinen automatisch und
// zuerst, mit Bild; ein Klick auf eine Leitung routet sie zum Abhören oder auf das Messgerät. Aktualisiert Kacheln in ihren Werten
// (kein Neuaufbau), der Takt läuft nur, solange die Wand sichtbar ist.
import { mountUIBundleEl } from "../../shell/ui-bundle.ts";
import { apiFetch, confirmDialog, dateLocale, t } from "../host.ts";
import { ackAlarms } from "./alarm-ack.ts";
import { elapsed, recState } from "./mcr-logic.ts";
import { StationBar } from "./station-bar.ts";
import { fail, h, info, modal } from "./mcr-dom.ts";
import { hotspot, LEVEL_COLOR, MAX_PICTURES, lineAck, openAlarms, pictureIds, type WallEvent, type WallLine, diagnoses, hiddenState, isLive, pruneHidden, checkLabel, type Hidden, STAGE_GAP, stageColumns, leadLayout } from "./wall-logic.ts";

const POLL_MS = 3000;
/** Ein Abruf, der länger braucht, gilt als gescheitert (sonst bliebe ein hängender Server unbemerkt). */
const TIMEOUT_MS = 8000;
/** Ab so vielen gescheiterten Abrufen hintereinander gilt der Stand als veraltet. */
const STALE_AFTER = 2;
const PICTURE_FPS = 10;

// Aus ui/kit/pictures.ts, global registriert (Push per WebSocket, Rückfall auf Polling).
const pictures = () => (globalThis as unknown as { ompPictures: { attach(img: HTMLImageElement, nodeId: string, o?: { fps?: number }): void; detach(img: HTMLImageElement): void } }).ompPictures;

type Obj = Record<string, any>;

interface Tile {
  root: HTMLElement;
  lamp: HTMLElement;
  sub: HTMLElement;
  state: HTMLElement;
  pic: HTMLElement;
  img: HTMLImageElement;
  chips: HTMLElement;
  pin: HTMLButtonElement;
  pipbar: HTMLElement; diag: HTMLElement; returns: HTMLElement; alarms: HTMLElement; recs: HTMLElement }

export class Wall {
  readonly el = h("div", { class: "mcr-wall" });
  #grid = h("div", { class: "mcr-wall-grid" });
  #head = h("div", { class: "mcr-wall-head" });
  #station = new StationBar();
  #more = 0;
  // Bühne: die Events mit Bild, sie füllen die Fläche; daneben (schmal, eigener Rollbalken) alle anderen.
  #stage = h("div", { class: "mcr-wall-stage" });
  #body = h("div", { class: "mcr-wall-body" }, this.#stage, this.#grid);
  #resize = new ResizeObserver(() => this.#layoutStage());
  #tiles = new Map<string, Tile>();
  #events: WallEvent[] = [];
  #pinned = new Set<string>();
  #hidden = new Map<string, Hidden>();
  #onData: (events: WallEvent[]) => void;
  #failed = 0;
  #okAt = Date.now();
  #seq = 0;
  #timer = 0;
  #canRoute: boolean;
  #openEvent: (id: string) => void;

  constructor(canRoute: boolean, openEvent: (id: string) => void, onData: (events: WallEvent[]) => void) {
    this.#onData = onData;
    this.#canRoute = canRoute;
    this.#openEvent = openEvent;
    this.el.append(this.#head, this.#body);
    this.#resize.observe(this.#stage);
  }

  start() {
    this.stop();
    this.#resize.observe(this.#stage);
    void this.#poll();
    this.#timer = setInterval(() => void this.#poll(), POLL_MS) as unknown as number;
  }

  stop() {
    clearInterval(this.#timer);
    for (const tile of this.#tiles.values()) pictures().detach(tile.img);
    this.#resize.disconnect();
  }

  async #poll() {
    // Bilder nur anfordern, wenn sie zu sehen sind: jede Anforderung hält einen Multiviewer am Laufen.
    const want = document.hidden || !this.el.getClientRects().length ? [] : pictureIds(this.#events, this.#pinned, this.#hidden);
    const seq = ++this.#seq;
    let events: WallEvent[];
    try {
      const res = await apiFetch(`/api/v1/mcr/monitor${want.length ? `?watch=${want.join(",")}` : ""}`, { signal: AbortSignal.timeout(TIMEOUT_MS) });
      if (!res.ok) throw new Error(String(res.status));
      const reply = (await res.json()) as { events: WallEvent[]; morePlanned?: number };
      events = reply.events ?? [];
      this.#more = reply.morePlanned ?? 0;
    } catch {
      if (seq === this.#seq && ++this.#failed >= STALE_AFTER) this.#showStale();
      return;
    }
    if (seq !== this.#seq) return; // eine ältere Antwort überschreibt keine neuere
    this.#events = events;
    this.#failed = 0;
    this.#okAt = Date.now();
    this.el.dataset.stale = "false";
    this.#onData(events);
    void this.#station.refresh();
    pruneHidden(this.#events, this.#hidden);
    this.#render();
  }

  #showStale() {
    this.el.dataset.stale = "true";
    this.#head.textContent = t("mcr.stale.since", { time: new Date(this.#okAt).toLocaleTimeString(dateLocale()) });
  }

  #render() {
    const pics = new Set(pictureIds(this.#events, this.#pinned, this.#hidden));
    const alarms = this.#events.filter((e) => e.level === "bad" || e.level === "warn").length;
    if (this.el.dataset.stale !== "true") this.#head.textContent = this.#events.length ? [t("mcr.wall.summary", { n: this.#events.length, a: alarms }), this.#more ? t("mcr.wall.more", { n: this.#more }) : ""].filter(Boolean).join(" · ") : "";
    const seen = new Set<string>();
    const last = new Map<Element, Element>(); // letzte einsortierte Kachel je Behälter
    for (const e of this.#events) {
      seen.add(e.id);
      let tile = this.#tiles.get(e.id);
      if (!tile) {
        tile = this.#build(e);
        this.#tiles.set(e.id, tile);
      }
      const big = pics.has(e.id);
      // Reihenfolge nachführen, nur wenn sie abweicht (kein Flackern)
      // Von Hand ausgeblendete bleiben auf ihrem Platz: sonst rückt das Nachbarbild unter den Mauszeiger.
      const box = big || this.#hidden.has(e.id) ? this.#stage : this.#grid;
      const prev = last.get(box);
      const at: Element | null = prev ? prev.nextElementSibling : box.firstElementChild;
      if (at !== tile.root) box.insertBefore(tile.root, at);
      last.set(box, tile.root);
      this.#update(tile, e, big);
    }
    for (const [id, tile] of this.#tiles) {
      if (!seen.has(id)) {
        pictures().detach(tile.img);
        tile.root.remove();
        this.#tiles.delete(id);
      }
    }
    if (!this.#events.length && !this.#grid.querySelector(".mcr-empty")) this.#grid.replaceChildren(h("div", { class: "mcr-empty" }, h("h3", {}, t("mcr.wall.none")), h("p", {}, t("mcr.wall.noneHint"))));
    else if (this.#events.length) this.#grid.querySelector(".mcr-empty")?.remove();
    this.#body.classList.toggle("has-stage", !!this.#stage.firstElementChild);
    this.#layoutStage();
  }

  #layoutStage() {
    const tiles = [...this.#stage.children] as HTMLElement[];
    if (!tiles.length) return;
    const first = this.#events.find((e) => e.id === tiles[0].dataset.id);
    const lead = leadLayout(tiles.length, this.#stage.clientWidth, this.#stage.clientHeight);
    this.#stage.classList.toggle("lead", lead);
    const cols = lead ? 2 : stageColumns(tiles.length, this.#stage.clientWidth, this.#stage.clientHeight, first?.canvasW && first.canvasH ? first.canvasW / first.canvasH : 16 / 9);
    this.#stage.style.gap = `${STAGE_GAP}px`;
    const template = `repeat(${cols}, minmax(0, 1fr))`;
    if (this.#stage.style.gridTemplateColumns !== template) this.#stage.style.gridTemplateColumns = template;
  }

  #build(e: WallEvent): Tile {
    const lamp = h("span", { class: "mcr-wall-lamp" });
    const sub = h("div", { class: "mcr-wall-sub" });
    const state = h("span", { class: "mcr-state" });
    const pin = h("button", { type: "button", class: "mcr-btn mcr-btn-sm mcr-btn-quiet" }, `▣ ${t("mcr.wall.picBtn")}`) as HTMLButtonElement;
    pin.addEventListener("click", () => this.#togglePicture(e.id));
    const open = h("button", { type: "button", class: "mcr-btn mcr-btn-sm mcr-btn-quiet", title: t("mcr.wall.open") }, `↗ ${t("mcr.wall.openBtn")}`);
    open.addEventListener("click", () => this.#openEvent(e.id));
    const img = h("img", { alt: "", class: "mcr-wall-img" }) as HTMLImageElement;
    const pic = h("div", { class: "mcr-wall-pic" }, img);
    const chips = h("div", { class: "mcr-wall-chips" });
    const pipbar = h("div", { class: "mcr-wall-pipbar" });
    // Befunde stehen ganz unten, damit sich beim Erscheinen keine Bedienelemente verschieben.
    const diag = h("div", { class: "mcr-wall-diag", role: "status" });
    const returns = h("div", { class: "mcr-wall-ret" });
    const alarms = h("div", { class: "mcr-wall-alarms" });
    const recs = h("div", { class: "mcr-wall-rec" });
    const root = h("article", { class: "mcr-wall-tile", "data-id": e.id }, h("header", {}, lamp, h("b", {}, e.name), state, sub, h("span", { class: "mcr-wall-spacer" }), pin, open),
      h("div", { class: "mcr-wall-main" }, h("div", { class: "mcr-wall-area" }, pic), h("div", { class: "mcr-wall-info" }, pipbar, chips, recs, returns, alarms, diag)));
    return { root, lamp, sub, state, pic, img, chips, pin, pipbar, diag, returns, alarms, recs };
  }

  /** Bild ein- oder ausblenden, auch ein automatisch erschienenes; sofort sichtbar, nicht erst beim nächsten Takt. */
  #togglePicture(id: string) {
    const e = this.#events.find((x) => x.id === id);
    if (!e) return;
    if (pictureIds(this.#events, this.#pinned, this.#hidden).includes(id)) {
      this.#pinned.delete(id);
      this.#hidden.set(id, hiddenState(e));
    } else {
      this.#hidden.delete(id);
      this.#pinned.add(id);
      if (!pictureIds(this.#events, this.#pinned, this.#hidden).includes(id)) {
        this.#pinned.delete(id);
        info(t("mcr.wall.picFull", { n: MAX_PICTURES }));
      }
    }
    this.#render();
    void this.#poll();
  }

  #update(tile: Tile, e: WallEvent, big: boolean) {
    tile.root.style.setProperty("--lv", LEVEL_COLOR[e.level] ?? LEVEL_COLOR[""]);
    tile.root.dataset.level = e.level || "none";
    tile.root.classList.toggle("big", big);
    const now = Date.now();
    tile.recs.replaceChildren(...e.lines.filter((l) => l.record).map((l) => {
      const rs = recState(true, l.record);
      return h("span", { class: "mcr-rec", "data-s": rs, title: l.record?.error ?? "" }, `${l.name}: ${t(`mcr.rec.${rs}`, { time: elapsed(l.record?.since, now) })}`);
    }));
    tile.state.dataset.state = e.state;
    tile.state.textContent = t(`mcr.state.${e.state}`);
    // Gesundheit zusätzlich als Zeichen (nicht nur Farbe).
    tile.lamp.textContent = ({ bad: "✕", warn: "!", ok: "✓" } as Record<string, string>)[e.level] ?? "";
    tile.sub.textContent = [e.alarmCount ? t("mcr.wall.alarms", { n: e.alarmCount }) : "", e.detection ? t(`mcr.mon.${e.detection}`) : "", e.intercom?.length ? t("mcr.wall.intercom", { names: e.intercom.join(", ") }) : ""].filter(Boolean).join(" · ");
    tile.pin.style.display = isLive(e) ? "" : "none";
    tile.pin.setAttribute("aria-pressed", String(big));
    tile.pin.title = t(big ? "mcr.wall.picHide" : "mcr.wall.picShow");
    tile.pic.style.display = big ? "" : "none";
    // Das Bildfeld hat genau das Seitenverhältnis der Leinwand (sonst säßen die Klickflächen daneben), s. Stylesheet.
    tile.root.style.setProperty("--ar", String(e.canvasW && e.canvasH ? e.canvasW / e.canvasH : 16 / 9));
    tile.pic.dataset.node = big ? (e.previewNodeId ?? "") : "";
    if (tile.pic.dataset.node) pictures().attach(tile.img, tile.pic.dataset.node, { fps: PICTURE_FPS });
    else {
      pictures().detach(tile.img);
      tile.img.removeAttribute("src");
    }
    // Klickflächen über dem Bild
    const focused = document.activeElement?.closest(".mcr-wall-hot") === document.activeElement && tile.pic.contains(document.activeElement) ? (document.activeElement as HTMLElement).dataset.line : "";
    tile.pic.querySelectorAll(".mcr-wall-hot").forEach((n) => n.remove());
    if (big) {
      for (const l of e.lines) {
        const r = hotspot(l, e.canvasW, e.canvasH);
        if (!r) continue;
        const b = h("button", { type: "button", class: "mcr-wall-hot", "data-level": l.level || "none", title: `${l.name}${l.alarms.length ? " — " + l.alarms.map((k) => checkLabel(k, t)).join(", ") : ""}`, style: `left:${r.left}%;top:${r.top}%;width:${r.width}%;height:${r.height}%` });
        b.dataset.line = l.id;
        b.addEventListener("click", (ev) => this.#menu(e, l, b, ev));
        b.addEventListener("keydown", (ev) => {
          const action = ev.key.toLowerCase() === "a" ? "listen" : ev.key.toLowerCase() === "m" ? "meter" : "";
          if (!action || !e.access?.test || !isLive(e)) return;
          ev.preventDefault();
          void this.#route(e, l, action);
        });
        tile.pic.append(b);
        if (focused === l.id) b.focus();
      }
    }
    // Alarm-PiP: wer wird gezeigt, ist es festgehalten
    const shown = e.lines.find((l) => l.id === e.pipLine);
    tile.pipbar.style.display = e.hasPip ? "" : "none";
    if (e.hasPip) tile.pipbar.replaceChildren(h("span", {}, "◉"), h("span", {}, shown ? t("mcr.wall.pipShows", { name: shown.name }) : t("mcr.wall.pipShows", { name: "–" })), ...(e.pipLock ? [h("b", {}, t("mcr.wall.pipLocked"))] : []));
    // Leitungs-Chips (immer, kompakt)
    const sig = e.lines.map((l) => `${l.id}${l.level}${l.alarms.join()}${l.umd}${(l.alarmItems ?? []).map((a) => a.id + (a.ackedBy ?? "")).join()}${l.name}`).join("|");
    if (tile.chips.dataset.sig !== sig) {
      tile.chips.dataset.sig = sig;
      tile.chips.replaceChildren(...e.lines.map((l) => this.#chip(e, l)));
    }
    this.#updateReturns(tile, e);
    this.#updateAlarms(tile, e);
    this.#updateDiagnoses(tile, e);
  }

  /** Offene Alarme mit Quittierung: neue kräftig, quittierte ruhig mit Namen. */
  #updateAlarms(tile: Tile, e: WallEvent) {
    const list = openAlarms(e);
    const may = e.access ? e.access.test : this.#canRoute;
    const sig = JSON.stringify([may, list.map((a) => [a.id, a.ackedBy, a.severity])]);
    if (tile.alarms.dataset.sig === sig) return;
    tile.alarms.dataset.sig = sig;
    tile.alarms.style.display = list.length ? "" : "none";
    const button = (label: string, ids: string[]) => {
      const b = h("button", { type: "button", class: "mcr-btn mcr-btn-sm" }, label) as HTMLButtonElement;
      b.addEventListener("click", () => void this.#ack(e, ids, b));
      return b;
    };
    const fresh = list.filter((a) => !a.ackedBy);
    const rows = list.map((a) =>
      h("div", { class: "mcr-al", "data-ack": a.ackedBy ? "acked" : "new", "data-sev": a.severity, title: a.text },
        h("span", {}, `${a.lineName} · ${checkLabel(a.kind, t)} · ${t("mcr.diag.since", { time: new Date(a.since).toLocaleTimeString(dateLocale()) })}`),
        a.ackedBy ? h("em", {}, t("mcr.ack.by", { by: a.ackedBy })) : may ? button(t("mcr.ack.btn"), [a.id]) : null));
    const all: HTMLElement[] = [];
    if (may) {
      for (const l of e.lines) {
        const ids = (l.alarmItems ?? []).filter((a) => !a.ackedBy).map((a) => a.id);
        if (ids.length > 1) all.push(button(t("mcr.ack.line", { name: l.name }), ids));
      }
      if (fresh.length > 1) all.push(button(t("mcr.ack.event"), fresh.map((a) => a.id)));
    }
    tile.alarms.replaceChildren(...rows, ...(all.length ? [h("div", { class: "mcr-al-all" }, ...all)] : []));
  }

  /** Wer speist gerade den Rückweg jeder Leitung, seit wann und warum. */
  #updateReturns(tile: Tile, e: WallEvent) {
    const lines = e.lines.filter((l) => l.return);
    const sig = JSON.stringify(lines.map((l) => [l.id, l.return]));
    if (tile.returns.dataset.sig === sig) return;
    tile.returns.dataset.sig = sig;
    tile.returns.style.display = lines.length ? "" : "none";
    tile.returns.replaceChildren(...lines.map((l) => {
      const r = l.return!;
      const bits = [
        r.reason === "unknown" ? "" : r.since && r.key ? t("mcr.diag.since", { time: new Date(r.since).toLocaleTimeString(dateLocale()) }) : "",
        r.reason === "none" ? "" : t(`mcr.retst.${r.reason}`),
        r.onAirCount > 1 ? t("mcr.retst.senders", { n: r.onAirCount }) : "",
        r.video ? t("mcr.retst.video") : "",
        r.warn ?? "",
      ].filter(Boolean).join(" · ");
      return h("div", { class: "mcr-retst", "data-reason": r.reason }, h("b", {}, `${l.name} — ${r.key ? t("mcr.retst.now", { name: r.name || r.key }) : t("mcr.retst.none")}`), h("span", { class: "mcr-diag-meta" }, bits));
    }));
  }

  /** Was ist passiert, warum, was tun — je Leitung mit Befund; nur bei Änderung neu aufgebaut (aufgeklappt bleibt aufgeklappt). */
  #updateDiagnoses(tile: Tile, e: WallEvent) {
    const list = diagnoses(e);
    const sig = JSON.stringify(list.map(({ d }) => [d.rule, d.headline, d.cause, d.evidence, d.steps, d.also, d.since]));
    if (tile.diag.dataset.sig === sig) return;
    tile.diag.dataset.sig = sig;
    tile.diag.style.display = list.length ? "" : "none";
    const part = (title: string, items: string[], ordered = false) =>
      items.length ? h("div", { class: "mcr-diag-part" }, h("em", {}, title), h(ordered ? "ol" : "ul", {}, ...items.map((x) => h("li", {}, x)))) : null;
    tile.diag.replaceChildren(...list.map(({ d }, i) => {
      const since = d.since ? t("mcr.diag.since", { time: new Date(d.since).toLocaleTimeString() }) : "";
      const box = h("details", { class: "mcr-diag", "data-severity": d.severity },
        h("summary", {}, h("b", {}, d.headline), h("span", { class: "mcr-diag-meta" }, [since, t(`mcr.diag.${d.confidence}`)].filter(Boolean).join(" · "))),
        h("div", { class: "mcr-diag-cause" }, h("em", {}, t("mcr.diag.why")), h("p", {}, d.cause)),
        part(t("mcr.diag.todo"), d.steps, true),
        part(t("mcr.diag.evidence"), d.evidence),
        part(t("mcr.diag.also"), d.also ?? []),
      ) as HTMLDetailsElement;
      // Die dringendsten zwei sind gleich offen.
      box.open = i < 2;
      return box;
    }));
  }

  #chip(e: WallEvent, l: WallLine): HTMLElement {
    const c = h("button", { type: "button", class: "mcr-wall-chip", "data-level": l.level || "none", "data-ack": lineAck(l), title: l.umd || l.name }, h("i", {}), h("span", {}, l.name), l.alarms.length ? h("em", {}, l.alarms.map((k) => checkLabel(k, t)).join(", ")) : null);
    c.addEventListener("click", (ev) => this.#menu(e, l, c, ev));
    return c;
  }

  #menu(e: WallEvent, l: WallLine, anchor: HTMLElement, ev: Event) {
    ev.stopPropagation();
    document.querySelectorAll(".mcr-menu").forEach((m) => m.remove());
    const r = anchor.getBoundingClientRect();
    const menu = h("div", { class: "mcr-menu", style: `position:fixed;z-index:2400;top:${Math.min(r.bottom + 4, innerHeight - 150)}px;left:${Math.max(8, Math.min(r.left, innerWidth - 220))}px;width:210px;background:var(--omp-surface-raised);border:1px solid var(--omp-border);border-radius:0;padding:4px;box-shadow:0 10px 30px rgba(0,0,0,.5)` });
    const item = (label: string, fn: () => void, disabled = false) => {
      const b = h("button", { type: "button", style: "display:block;width:100%;text-align:left;background:none;border:0;padding:8px 10px;border-radius:0;color:var(--omp-text);font:inherit;cursor:pointer" }, label) as HTMLButtonElement;
      b.disabled = disabled;
      if (disabled) b.style.opacity = ".45";
      b.addEventListener("click", () => {
        menu.remove();
        fn();
      });
      return b;
    };
    const live = e.state === "testing" || e.state === "live";
    const may = e.access ? e.access.test : this.#canRoute; // Rechte am Event, sonst die globalen
    menu.append(
      h("div", { class: "mcr-hint", style: "padding:6px 10px 4px" }, l.name),
      ...(l.alarmItems ?? []).map((a) => item(a.ackedBy ? t("mcr.wall.acked", { by: a.ackedBy }) : `${t("mcr.wall.ack")}: ${checkLabel(a.kind, t)}`, () => void this.#ack(e, [a.id]), !!a.ackedBy || !may)),
      ...(e.hasPip ? [item(e.pipLock === l.id ? t("mcr.wall.pipUnlock") : t("mcr.wall.pipLock"), () => void this.#lock(e, e.pipLock === l.id ? "" : l.id), !may || !live)] : []),
      item(t("mcr.wall.listen"), () => void this.#route(e, l, "listen"), !may || !live),
      item(t("mcr.wall.meter"), () => void this.#route(e, l, "meter"), !may || !live),
      item(t("mcr.wall.openEvent"), () => this.#openEvent(e.id)),
    );
    document.body.append(menu);
    const off = (x: MouseEvent) => {
      if (!menu.contains(x.target as Node)) {
        menu.remove();
        document.removeEventListener("mousedown", off, true);
      }
    };
    setTimeout(() => document.addEventListener("mousedown", off, true), 0);
  }

  async #ack(e: WallEvent, ids: string[], button?: HTMLButtonElement) {
    if (button) button.disabled = true;
    const ok = await ackAlarms(ids.map((id) => ({ eventId: e.id, id })));
    if (!ok && button) button.disabled = false;
    void this.#poll();
  }

  async #lock(e: WallEvent, lineId: string) {
    try {
      const res = await apiFetch(`/api/v1/mcr/events/${e.id}/alarm-pip`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ lock: lineId }) });
      if (!res.ok) fail(String(((await res.json().catch(() => ({}))) as Obj).error ?? t("mcr.err.generic")));
    } catch (x) {
      fail(String(x));
    }
    void this.#poll();
  }

  async #route(e: WallEvent, l: WallLine, action: "listen" | "meter", takeover = false): Promise<void> {
    info(t("mcr.wall.routing"));
    let data: Obj = {};
    let ok = false;
    try {
      const res = await apiFetch(`/api/v1/mcr/events/${e.id}/lines/${l.id}/monitor`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ action, takeover }) });
      ok = res.ok;
      data = await res.json().catch(() => ({}));
    } catch (x) {
      data = { error: String(x) };
    }
    if (!ok && data.code === "station_busy") {
      const d = (data.data ?? {}) as Obj;
      if (await confirmDialog(t("mcr.station.take", { line: d.lineName, event: d.eventName, by: d.by }), { confirmLabel: t("mcr.station.takeBtn") })) return this.#route(e, l, action, true);
      return;
    }
    if (!ok) {
      const key = `mcr.op.${data.code}`;
      return fail(data.code && t(key) !== key ? t(key) : String(data.error ?? t("mcr.err.generic")));
    }
    void this.#station.refresh();
    if (action === "listen") return info(t("mcr.wall.listening", { name: l.name }));
    info(t("mcr.wall.metering", { name: l.name }));
    void this.#meterDialog(l, String(data.nodeId ?? ""));
  }

  /**
   * Messgerät zur Leitung: genau die Oberfläche der Scope-Instanz (Bild, Ton, Zeitverhalten, Fluss, ANC, SCTE), kein Nachbau.
   * Lässt sie sich nicht laden (kein Recht auf den Node o. Ä.), bleibt das Waveform-/Vektorskop-Bild wie bisher.
   */
  async #meterDialog(l: WallLine, nodeId: string) {
    if (!nodeId) return;
    const host = h("div", { class: "mcr-meter" }, h("div", { class: "mcr-hint" }, t("mcr.wall.meterLoading")));
    const body = h("div", { class: "mcr-form" }, h("div", { class: "mcr-hint" }, t("mcr.wall.meterHint")), host);
    const closed = modal(t("mcr.wall.meterTitle", { name: l.name }), body, { save: t("mcr.wall.close"), wide: true, onSave: () => true });
    const stopKeepalive = StationBar.keepalive();
    let img: HTMLImageElement | undefined;
    if (!(await mountUIBundleEl(host, `/api/v1/nodes/${nodeId}`)) && host.isConnected) {
      img = h("img", { alt: "", style: "width:100%;background:#000;border-radius:0;display:block;min-height:240px" }) as HTMLImageElement;
      host.replaceChildren(h("div", { class: "mcr-hint" }, t("mcr.wall.meterOnlyPicture")), img);
      pictures().attach(img, nodeId, { fps: PICTURE_FPS });
    }
    await closed;
    stopKeepalive();
    // Entfernt das Panel auch, wenn es erst nach dem Schließen geladen war (es beendet dann seine Abfragen).
    host.replaceChildren();
    if (img) pictures().detach(img);
  }
}

export { MAX_PICTURES };
