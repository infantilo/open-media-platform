// ui/kit/fill-remaining.ts
var parentOf = (e) => e.parentElement ?? e.getRootNode().host ?? null;
function fillRemaining(el, min = 320) {
  requestAnimationFrame(() => {
    let scroller = parentOf(el);
    while (scroller && !/(auto|scroll)/.test(getComputedStyle(scroller).overflowY)) scroller = parentOf(scroller);
    if (!scroller || scroller === document.documentElement || scroller === document.body) return;
    const box = scroller;
    const observer = new ResizeObserver(() => fit());
    const fit = () => {
      if (!el.isConnected) return observer.disconnect();
      let below = parseFloat(getComputedStyle(box).paddingBottom) || 0;
      for (let n = el; n && n !== box; n = parentOf(n)) {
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

// ui/kit/guarded-frame.ts
var WAIT_MS = 6e3;
var TEXT = {
  de: {
    title: "Die Seite des Dienstes l\xE4dt nicht",
    csp: "Der Browser blockiert das Einbetten dieser Adresse (Sicherheitsregel der Oberfl\xE4che). Bitte dem Administrator die Adresse nennen.",
    cert: "Wahrscheinlich ist das selbst signierte Zertifikat noch nicht best\xE4tigt: \u201EIn neuem Tab \xF6ffnen\u201C, Warnung best\xE4tigen, dann \u201EErneut versuchen\u201C.",
    reach: "Sonst ist die Adresse von diesem Ger\xE4t aus nicht erreichbar (Firewall, anderes Netz) oder der Dienst l\xE4uft nicht.",
    mixed: "Diese Seite l\xE4uft \xFCber HTTPS, der Dienst nur \xFCber HTTP: der Browser l\xE4sst das nicht zu.",
    open: "In neuem Tab \xF6ffnen",
    retry: "Erneut versuchen",
    show: "Trotzdem anzeigen"
  },
  en: {
    title: "The service page does not load",
    csp: "The browser blocks embedding this address (security policy of the UI). Please report the address to your administrator.",
    cert: "Most likely the self-signed certificate is not accepted yet: \u201COpen in new tab\u201D, confirm the warning, then \u201CRetry\u201D.",
    reach: "Otherwise the address is not reachable from this device (firewall, other network) or the service is not running.",
    mixed: "This page uses HTTPS but the service only HTTP: the browser does not allow that.",
    open: "Open in new tab",
    retry: "Retry",
    show: "Show anyway"
  }
};
function frameProblems(url, pageProtocol, cspBlocked) {
  if (cspBlocked) return [
    "csp"
  ];
  if (url.startsWith("https:")) return [
    "cert",
    "reach"
  ];
  return pageProtocol === "https:" ? [
    "mixed"
  ] : [
    "reach"
  ];
}
function guardedFrame(url, opts) {
  const L2 = TEXT[(document.documentElement.lang || "de").startsWith("en") ? "en" : "de"];
  const box = document.createElement("div");
  box.style.cssText = "position:relative;";
  const frame = document.createElement("iframe");
  frame.title = opts.title;
  if (opts.allow) frame.setAttribute("allow", opts.allow);
  frame.style.cssText = opts.css;
  let ready = false;
  let cspBlocked = false;
  let overlay;
  let timer;
  const origin = new URL(url, location.href).origin;
  const dispose = () => {
    removeEventListener("message", onMessage);
    document.removeEventListener("securitypolicyviolation", onViolation);
    clearTimeout(timer);
  };
  const onMessage = (ev) => {
    if (!box.isConnected) return dispose();
    if (ev.source !== frame.contentWindow || ev.data?.omp !== "frame") return;
    ready = true;
    overlay?.remove();
  };
  const onViolation = (ev) => {
    if (!ev.violatedDirective.startsWith("frame-src") || !ev.blockedURI.startsWith(origin)) return;
    cspBlocked = true;
    show();
  };
  const show = () => {
    if (ready || !box.isConnected) return;
    overlay?.remove();
    overlay = document.createElement("div");
    overlay.setAttribute("role", "alert");
    overlay.dataset.role = "frame-problem";
    overlay.style.cssText = "position:absolute;inset:0;overflow:auto;padding:14px;background:var(--omp-surface,#0f1522);color:var(--omp-text,#eaf0fa);border:1px solid var(--omp-error,#e57373);font:13px/1.4 var(--omp-font,system-ui,sans-serif);";
    const h = document.createElement("strong");
    h.textContent = L2.title;
    const where = document.createElement("div");
    where.style.cssText = "margin:4px 0;opacity:.7;font-family:ui-monospace,monospace;";
    where.textContent = origin;
    const list = document.createElement("ul");
    list.style.cssText = "margin:8px 0;padding-left:18px;";
    for (const p of frameProblems(url, location.protocol, cspBlocked)) {
      const li = document.createElement("li");
      li.textContent = L2[p];
      list.append(li);
    }
    const a = document.createElement("a");
    a.href = url;
    a.target = "_blank";
    a.rel = "noopener";
    a.textContent = L2.open;
    a.style.cssText = "color:var(--omp-accent-cyan,#19d3f3);margin-right:14px;";
    const button = (text, fn) => {
      const b = document.createElement("button");
      b.type = "button";
      b.textContent = text;
      b.style.cssText = "margin-right:8px;padding:4px 10px;border:1px solid var(--omp-border,#223049);border-radius:0;background:transparent;color:inherit;cursor:pointer;";
      b.addEventListener("click", fn);
      return b;
    };
    overlay.append(h, where, list, a, button(L2.retry, load), button(L2.show, () => overlay?.remove()));
    box.append(overlay);
  };
  function load() {
    ready = false;
    cspBlocked = false;
    overlay?.remove();
    clearTimeout(timer);
    frame.src = url;
    timer = setTimeout(show, WAIT_MS);
  }
  addEventListener("message", onMessage);
  document.addEventListener("securitypolicyviolation", onViolation);
  box.append(frame);
  load();
  return box;
}

// ui/kit/visible-interval.ts
function visibleInterval(fn, ms, hidden = () => globalThis.document?.hidden === true) {
  let last = Date.now();
  return setInterval(() => {
    if (hidden() || Date.now() - last < ms - 50) return;
    last = Date.now();
    fn();
  }, Math.min(ms, 1e3));
}

// ui/modules/intercom/deck/logic.ts
function itemsFor(s, latch) {
  const items = [];
  const me = s.me;
  items.push({
    key: {
      label: me.forced ? "Gesperrt" : me.muted ? "Stumm" : "Mikro",
      sub: me.forced ? "On Air" : void 0,
      state: me.forced || me.muted ? "error" : "off",
      dim: me.forced
    },
    press: me.forced ? {} : {
      down: {
        t: "mute",
        on: !me.muted
      }
    }
  });
  items.push({
    key: {
      label: "Nicht st\xF6ren",
      state: me.dnd ? "preset" : "off"
    },
    press: {
      down: {
        t: "dnd",
        on: !me.dnd
      }
    }
  });
  items.push({
    key: {
      label: "Rasten",
      sub: latch ? "an" : "Halten",
      state: latch ? "preset" : "off"
    },
    press: {
      toggleLatch: true
    }
  });
  if (me.force) {
    items.push({
      key: {
        label: "Alle rufen",
        state: "off"
      },
      press: {
        down: {
          t: "call",
          to: "all",
          on: true
        },
        up: {
          t: "call",
          on: false
        }
      }
    });
  }
  for (const c of s.channels) {
    const others = c.speakers.filter((id) => id !== me.id);
    const sub = others.length ? s.parties.find((p) => p.id === others[0])?.name ?? "\u2026" : c.talk_allowed ? "Sprechen" : "nur H\xF6ren";
    items.push({
      key: {
        label: c.name,
        sub,
        state: c.talk ? "onair" : others.length ? "cue" : "off",
        dim: !c.talk_allowed || me.forced
      },
      press: !c.talk_allowed || me.forced ? {} : latch ? {
        down: {
          t: "talk",
          ch: c.id,
          on: !c.talk
        }
      } : {
        down: {
          t: "talk",
          ch: c.id,
          on: true
        },
        up: {
          t: "talk",
          ch: c.id,
          on: false
        }
      }
    });
  }
  for (const p of s.parties) {
    if (p.id === me.id) continue;
    items.push({
      key: {
        label: p.name,
        sub: p.dnd ? "nicht st\xF6ren" : p.online ? "rufen" : "offline",
        state: p.speaking ? "cue" : "off",
        dim: !p.online || me.forced
      },
      press: !p.online || me.forced ? {} : {
        down: {
          t: "call",
          to: [
            p.id
          ],
          on: true
        },
        up: {
          t: "call",
          on: false
        }
      }
    });
  }
  for (const c of s.channels.filter((x) => x.listen)) {
    items.push({
      key: {
        label: `H\xF6ren ${c.name}`,
        sub: `${Math.round(c.level * 100)} %`,
        state: c.listen_on ? "preset" : "off"
      },
      press: {
        down: {
          t: "listen",
          ch: c.id,
          on: !c.listen_on
        }
      }
    });
  }
  for (const c of s.channels.filter((x) => x.talk_allowed && x.kind !== "call")) {
    items.push({
      key: {
        label: `Gruppe ${c.name}`,
        sub: "rufen",
        state: "off",
        dim: me.forced
      },
      press: me.forced ? {} : {
        down: {
          t: "call",
          to: {
            ch: c.id
          },
          on: true
        },
        up: {
          t: "call",
          on: false
        }
      }
    });
  }
  return items;
}
function layoutIntercom(s, cols, rows, dialCount, page, latch) {
  const size = Math.max(1, cols * rows);
  const items = itemsFor(s, latch);
  const pages = Math.max(1, Math.ceil(items.length / size));
  const p = Math.min(Math.max(0, page), pages - 1);
  const keys = Array.from({
    length: rows
  }, () => Array(cols).fill(null));
  const act = Array.from({
    length: rows
  }, () => Array(cols).fill(null));
  items.slice(p * size, (p + 1) * size).forEach((it, i) => {
    keys[Math.floor(i / cols)][i % cols] = it.key;
    act[Math.floor(i / cols)][i % cols] = it.press;
  });
  const dials = [];
  const dialAct = [];
  s.channels.filter((c) => c.listen).slice(0, dialCount).forEach((c) => {
    dials.push({
      label: c.name,
      value: `${Math.round(c.level * 100)} %`,
      fill: Math.min(1, c.level / 2)
    });
    dialAct.push({
      ch: c.id,
      level: c.level,
      listenOn: c.listen_on
    });
  });
  return {
    keys,
    act,
    dials,
    dialAct,
    pages
  };
}
function nudgedLevel(level, delta) {
  return Math.round(Math.min(2, Math.max(0, level + delta * 0.04)) * 100) / 100;
}

// ui/modules/intercom/deck/adapter.ts
function intercomAdapter(io, getParty) {
  let st = null;
  let last = null;
  let latch = false;
  const a = {
    onChange: () => {
    },
    onError: (_e) => {
    },
    getLayout(ctx) {
      if (!st) return {
        keys: Array.from({
          length: ctx.rows
        }, () => Array(ctx.cols).fill(null))
      };
      last = layoutIntercom(st, ctx.cols, ctx.rows, ctx.dials, ctx.page, latch);
      return {
        keys: last.keys,
        dials: last.dials,
        pages: last.pages
      };
    },
    onKey(row, col, down) {
      const p = last?.act[row]?.[col];
      if (!p) return;
      if (down && p.toggleLatch) {
        latch = !latch;
        a.onChange();
        return;
      }
      const cmd = down ? p.down : p.up;
      if (cmd) void send(cmd);
    },
    onDial(i, delta) {
      const d = last?.dialAct[i];
      if (d) void send({
        t: "level",
        ch: d.ch,
        v: nudgedLevel(d.level, delta)
      });
    },
    onDialPress(i, down) {
      const d = last?.dialAct[i];
      if (down && d) void send({
        t: "listen",
        ch: d.ch,
        on: !d.listenOn
      });
    },
    async refresh() {
      const party = getParty();
      if (party == null) return;
      try {
        st = await io.state(party);
        a.onChange();
      } catch (e) {
        a.onError(e);
      }
    }
  };
  async function send(cmd) {
    const party = getParty();
    if (party == null) return;
    try {
      await io.command(party, cmd);
      await a.refresh();
    } catch (e) {
      a.onError(e);
    }
  }
  return a;
}

// ui/modules/intercom/intercom-logic.ts
function reachableFrom(base, target) {
  const loopback = (h) => h === "localhost" || h === "[::1]" || h.startsWith("127.");
  try {
    const b = new URL(base);
    const t = new URL(target);
    if (loopback(t.hostname) && !loopback(b.hostname)) t.hostname = b.hostname;
    return t.origin;
  } catch {
    return target;
  }
}
function commentaryHref(base, url) {
  try {
    const u = new URL(url);
    const hash = new URLSearchParams(u.hash.slice(1));
    for (const key of [
      "pic",
      "pic2"
    ]) {
      const v = hash.get(key);
      if (v) hash.set(key, reachableFrom(base, v));
    }
    return `${reachableFrom(base, url)}${u.pathname}#${hash}`;
  } catch {
    return url;
  }
}

// ui/modules/intercom/panel.ts
var L = (document.documentElement.lang || "de").startsWith("en") ? "en" : "de";
var D = {
  de: {
    pick: "Sprechstelle",
    newTab: "In neuem Tab \xF6ffnen",
    none: "F\xFCr Sie ist keine Sprechstelle eingerichtet (Administration \u2192 Produktion \u2192 Intercom).",
    err: "Sprechstellen laden fehlgeschlagen",
    cert: "Zeigt das Panel nichts an: einmal \u201EIn neuem Tab \xF6ffnen\u201C und das Zertifikat best\xE4tigen.",
    online: "online",
    noService: "Kein Intercom-Dienst gefunden.",
    commentary: "Kommentarplatz \xF6ffnen",
    commentaryName: "Kommentarplatz",
    expired: "Ihr Kommentarplatz \u201E{name}\u201C ist seit {date} abgelaufen. Die Administration kann ihn unter Administration \u2192 Produktion \u2192 Intercom \u2192 G\xE4ste reaktivieren.",
    commentaryInsecure: "Eingebettet geht das nur, wenn diese Oberfl\xE4che \xFCber HTTPS oder localhost ge\xF6ffnet ist (Mikrofon)."
  },
  en: {
    pick: "Station",
    newTab: "Open in new tab",
    none: "No station is set up for you (Administration \u2192 Production \u2192 Intercom).",
    err: "Loading stations failed",
    cert: "If the panel shows nothing: open it once in a new tab and accept the certificate.",
    online: "online",
    noService: "No intercom service found.",
    commentary: "Open commentary position",
    commentaryName: "Commentary position",
    expired: "Your commentary position \u201C{name}\u201D expired {date}. The administration can reactivate it under Administration \u2192 Production \u2192 Intercom \u2192 Guests.",
    commentaryInsecure: "Embedding needs this UI to be opened over HTTPS or localhost (microphone)."
  }
}[L];
function headers() {
  let tok = null;
  try {
    tok = localStorage.getItem("omp-auth-token");
  } catch {
  }
  return tok ? {
    Authorization: `Bearer ${tok}`
  } : {};
}
async function findIntercom() {
  const r = await fetch("/api/v1/ext", {
    headers: headers()
  });
  if (!r.ok) throw new Error(String(r.status));
  const all = (await r.json()).filter((s) => s.kind === "intercom");
  return all.find((s) => s.live) ?? all[0] ?? null;
}
async function call(svc, role, params = {}, body) {
  const rt = svc.roles?.[role];
  if (!rt) throw new Error(`Rolle ${role} nicht verf\xFCgbar`);
  let path = rt.path;
  for (const [k, v] of Object.entries(params)) path = path.replace(`{${k}}`, encodeURIComponent(String(v)));
  const init = {
    method: rt.method,
    headers: {
      ...headers(),
      ...body !== void 0 ? {
        "content-type": "application/json"
      } : {}
    }
  };
  if (body !== void 0) init.body = JSON.stringify(body);
  return await fetch(`/api/v1/ext/${svc.name}${path}`, init);
}
var OmpIntercomPanel = class extends HTMLElement {
  deckParty = null;
  #svc = null;
  #panels = [];
  #commentary = [];
  #expired = [];
  #current = 0;
  #timer;
  #error = "";
  #deck = null;
  #seen = "";
  /** Adapter fürs Stream Deck (Schnittstelle `streamDeck`, shell/streamdeck/adapter.ts). */
  get streamDeck() {
    this.#deck ??= intercomAdapter(this.#deckIO(), () => this.deckParty);
    return this.#deck;
  }
  #deckIO() {
    return {
      state: async (party) => {
        const svc = this.#svc ?? (this.#svc = await findIntercom());
        if (!svc) throw new Error(D.noService);
        const r = await call(svc, "deck.state", {
          party
        });
        if (!r.ok) throw new Error(String(r.status));
        return await r.json();
      },
      command: async (party, cmd) => {
        const svc = this.#svc ?? (this.#svc = await findIntercom());
        if (!svc) throw new Error(D.noService);
        const r = await call(svc, "deck.command", {
          party
        }, cmd);
        if (!r.ok) throw new Error(String(r.status));
      }
    };
  }
  connectedCallback() {
    this.style.cssText = "display:block;box-sizing:border-box;padding:8px;font:13px system-ui,sans-serif;";
    void this.#load();
    let ticks = 0;
    this.#timer = visibleInterval(() => void (++ticks % 3 === 0 ? this.#load() : this.#status()), 3e3);
  }
  disconnectedCallback() {
    clearInterval(this.#timer);
  }
  async #load() {
    try {
      this.#svc = await findIntercom();
      if (!this.#svc) throw new Error(D.noService);
      const r = await call(this.#svc, "panels");
      if (!r.ok) throw new Error(String(r.status));
      const body = await r.json();
      this.#panels = body.panels ?? [];
      this.#commentary = body.commentary ?? [];
      this.#expired = body.expired_commentary ?? [];
      this.#error = "";
    } catch (e) {
      this.#error = `${D.err} (${e.message})`;
    }
    let saved = NaN;
    try {
      saved = Number(sessionStorage.getItem("omp-intercom-party") ?? "");
    } catch {
    }
    const ids = [
      ...window.isSecureContext ? this.#commentary.map((_, i) => -1 - i) : [],
      ...this.#panels.map((p) => p.party_id)
    ];
    const idx = ids.indexOf(saved);
    this.#current = idx >= 0 ? idx : 0;
    const seen = JSON.stringify([
      this.#panels,
      this.#commentary,
      this.#expired,
      this.#error
    ]);
    if (seen === this.#seen) return void this.#status();
    this.#seen = seen;
    this.#render();
  }
  async #status() {
    const el = this.querySelector("[data-status]");
    if (!el || !this.#svc) return;
    try {
      const r = await call(this.#svc, "status");
      if (!r.ok) return;
      const st = await r.json();
      el.textContent = `${(st.parties ?? []).filter((p) => p.online).length} ${D.online}`;
    } catch {
    }
  }
  #render() {
    this.replaceChildren();
    if (this.#error) {
      const e = document.createElement("div");
      e.style.color = "var(--omp-error,#e57373)";
      e.textContent = this.#error;
      this.append(e);
    }
    for (const x of this.#expired) {
      const note = document.createElement("div");
      note.setAttribute("role", "alert");
      note.style.cssText = "margin:0 0 8px;padding:10px 12px;border:1px solid var(--omp-error,#e57373);color:var(--omp-error,#e57373);font-weight:600;";
      note.textContent = D.expired.replace("{name}", x.name).replace("{date}", new Date(x.expired).toLocaleString(L, {
        dateStyle: "short",
        timeStyle: "short"
      }));
      this.append(note);
    }
    const entries = [
      ...this.#panels
    ];
    if (window.isSecureContext) {
      entries.unshift(...this.#commentary.map((c, i) => ({
        party_id: -1 - i,
        name: `${D.commentaryName}: ${c.name}`,
        url: commentaryHref(`https://${location.host}`, c.url)
      })));
    } else {
      for (const c of this.#commentary) {
        const row = document.createElement("div");
        row.style.cssText = "display:flex;gap:10px;align-items:center;flex-wrap:wrap;margin-bottom:8px;";
        const a2 = document.createElement("a");
        a2.href = commentaryHref(`https://${location.host}`, c.url);
        a2.target = "_blank";
        a2.rel = "noopener";
        a2.dataset.role = "commentary-open";
        a2.textContent = `${D.commentary}: ${c.name}`;
        a2.style.cssText = "display:inline-block;padding:10px 16px;font-weight:700;text-decoration:none;color:#fff;background:#1565c0;";
        const hint2 = document.createElement("span");
        hint2.style.cssText = "opacity:.6;font-size:11px;";
        hint2.textContent = `${D.commentaryInsecure} ${D.cert}`;
        row.append(a2, hint2);
        this.append(row);
      }
    }
    if (!entries.length) {
      this.deckParty = null;
      if (!this.#error) {
        const n = document.createElement("div");
        n.style.opacity = "0.7";
        n.textContent = D.none;
        this.append(n);
      }
      return;
    }
    const p = entries[Math.min(this.#current, entries.length - 1)];
    const seat = p.party_id < 0;
    this.deckParty = seat ? null : p.party_id;
    const bar = document.createElement("div");
    bar.style.cssText = "display:flex;gap:10px;align-items:center;flex-wrap:wrap;margin-bottom:6px;";
    if (entries.length > 1) {
      const lab = document.createElement("span");
      lab.textContent = D.pick;
      const sel = document.createElement("select");
      entries.forEach((x, i) => sel.add(new Option(x.name, String(i))));
      sel.value = String(this.#current);
      sel.onchange = () => {
        this.#current = Number(sel.value);
        try {
          sessionStorage.setItem("omp-intercom-party", String(entries[this.#current].party_id));
        } catch {
        }
        this.#render();
      };
      bar.append(lab, sel);
    } else {
      const s = document.createElement("strong");
      s.textContent = p.name;
      bar.append(s);
    }
    const a = document.createElement("a");
    a.href = p.url;
    a.target = "_blank";
    a.rel = "noopener";
    a.textContent = D.newTab;
    const st = document.createElement("span");
    st.dataset.status = "1";
    st.style.opacity = "0.7";
    const hint = document.createElement("span");
    hint.style.cssText = "opacity:.6;font-size:11px;";
    hint.textContent = D.cert;
    bar.append(a, st, hint);
    const f = guardedFrame(p.url, {
      title: p.name,
      allow: "microphone; autoplay; fullscreen",
      css: "box-sizing:border-box;width:100%;max-width:" + (seat ? "1600px" : "980px") + ";display:block;height:calc(100vh - 80px);min-height:320px;border:1px solid var(--omp-border,#223049);border-radius:0;background:var(--omp-bg,#080c16);"
    });
    this.append(bar, f);
    fillRemaining(f.querySelector("iframe"));
    void this.#status();
  }
};
if (!customElements.get("omp-intercom-panel")) customElements.define("omp-intercom-panel", OmpIntercomPanel);
export {
  findIntercom
};
