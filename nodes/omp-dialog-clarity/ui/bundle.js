// ui/kit/omp-toast.ts
var TEMPLATE = document.createElement("template");
TEMPLATE.innerHTML = `
  <style>
    /* Die Lage bestimmt der gemeinsame Stapel (s. showToast), nicht der einzelne Toast. */
    :host {
      display: block;
      pointer-events: auto;
    }
    div {
      background: var(--omp-error, #e53935);
      color: #fff;
      padding: var(--omp-space-2, 8px) var(--omp-space-4, 16px);
      border-radius: 0;
      font-family: var(--omp-font, system-ui, sans-serif);
      font-size: var(--omp-font-size-md, 14px);
      opacity: 0.95;
      white-space: pre-wrap;
      max-width: 60vw;
    }
    button {
      margin-left: 12px;
      border: 1px solid rgba(255,255,255,.6);
      border-radius: 0;
      background: transparent;
      color: inherit;
      font: inherit;
      cursor: pointer;
    }
    button[hidden] {
      display: none;
    }
    :host([variant="info"]) div {
      background: var(--omp-info, #4285f4);
    }
  </style>
  <div part="message"><slot></slot><button type="button" part="close" aria-label="\xD7" hidden>\xD7</button></div>
`;
var DEFAULT_DURATION_MS = 4e3;
var OmpToast = class extends HTMLElement {
  constructor() {
    super();
    const shadow = this.attachShadow({
      mode: "open"
    });
    shadow.append(TEMPLATE.content.cloneNode(true));
    const close = shadow.querySelector("button");
    close.addEventListener("click", () => this.remove());
  }
  connectedCallback() {
    this.shadowRoot.querySelector("button").hidden = !this.hasAttribute("sticky");
  }
};
if (!customElements.get("omp-toast")) {
  customElements.define("omp-toast", OmpToast);
}
var MAX_STICKY = 5;
function stack(host) {
  let box = host.querySelector(":scope > [data-role=toast-stack]");
  if (!box) {
    box = document.createElement("div");
    box.setAttribute("data-role", "toast-stack");
    box.style.cssText = "position:fixed;bottom:16px;left:50%;transform:translateX(-50%);z-index:2500;display:flex;flex-direction:column;align-items:center;gap:6px;pointer-events:none";
    host.appendChild(box);
  }
  return box;
}
var enhancer;
function showToast(message, opts = {}) {
  const toast = document.createElement("omp-toast");
  toast.setAttribute("data-role", "toast");
  const code = (opts.variant ?? "error") === "error" ? enhancer?.(message) : void 0;
  toast.textContent = code && !message.includes(code) ? `${message} (${code})` : message;
  if (opts.variant) toast.setAttribute("variant", opts.variant);
  const box = stack(opts.host ?? document.body);
  if (opts.sticky) {
    toast.setAttribute("sticky", "");
    const same = [
      ...box.querySelectorAll("omp-toast[sticky]")
    ];
    for (const old of same) if (old.textContent === toast.textContent) old.remove();
    const rest = [
      ...box.querySelectorAll("omp-toast[sticky]")
    ];
    if (rest.length >= MAX_STICKY) rest[0].remove();
    box.appendChild(toast);
    return;
  }
  box.appendChild(toast);
  setTimeout(() => toast.remove(), opts.durationMs ?? DEFAULT_DURATION_MS);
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

// ui/modules/dialog-clarity/panel.ts
var D = {
  de: {
    stems: "Klare Sprache aktiv (getrennte Spuren)",
    model: "Klare Sprache aktiv (Sprachmodell)",
    classic: "Klare Sprache aktiv (einfacher Filterweg)",
    bypass: "Original (nicht bearbeitet)",
    noInput: "Kein Signal am Eingang",
    error: "Fehler",
    unreachable: "Node nicht erreichbar",
    strength: "Stufe",
    light: "Leicht",
    clear: "Klar",
    strong: "Stark",
    custom: "Eigene Werte",
    off: "Bypass",
    levels: "Messwerte",
    ld: "Abstand Sprache \u2013 Hintergrund",
    before: "vorher",
    after: "nachher",
    reduction: "Absenkung Hintergrund",
    speech: "Sprache erkannt",
    yes: "ja",
    no: "nein",
    loudIn: "Lautheit Programm",
    loudOut: "Lautheit Klare Sprache",
    ldr: "Abstand Programm \u2013 Sprache (LDR)",
    peak: "Spitzenpegel",
    latency: "Bereitstellung",
    load: "Last",
    sources: "Quellen",
    programme: "Programm",
    speechIn: "Sprache",
    background: "Hintergrund",
    live: "Signal",
    silent: "kein Signal",
    mode: "Weg",
    auto: "Automatisch",
    mStems: "Nur getrennte Spuren",
    mModel: "Nur Sprachmodell",
    modelState: "Sprachmodell",
    missing: "nicht installiert",
    loading: "l\xE4dt",
    ready: "bereit",
    recovering: "Neustart, Filterweg",
    mClassic: "Einfacher Filterweg",
    mBypass: "Original",
    stemUse: "Spuren",
    sb: "Sprache + Hintergrund",
    sp: "Sprache + Programm (nur addieren)",
    layout: "Programm-Format",
    outputLayout: "Ausgabe",
    same: "wie Programm",
    loudnessMatch: "Lautheit an Programm angleichen",
    language: "Sprachkennung (z. B. de)",
    values: "Eigene Werte",
    targetLd: "Ziel-Abstand",
    maxReductionDb: "Gr\xF6\xDFte Absenkung",
    maxSpeechBoostDb: "Gr\xF6\xDFte Anhebung Sprache",
    presenceDb: "Pr\xE4senz (2,5 kHz)",
    pauseReductionDb: "Absenkung in Pausen",
    presets: "Presets",
    presetName: "Name",
    save: "Speichern",
    recall: "Abrufen",
    remove: "L\xF6schen",
    noPreset: "Noch keine Presets.",
    failed: "Abgelehnt: {d}",
    late: "zu sp\xE4t",
    hint: "Ohne getrennte Spuren und ohne Sprachmodell wird bei Stereo nur die Mitte betont; das trennt nicht. Am besten: Sprache und Hintergrund als zwei Busse aus dem Tonmischer anschlie\xDFen."
  },
  en: {
    stems: "Clear speech active (separate tracks)",
    model: "Clear speech active (speech model)",
    classic: "Clear speech active (simple filter path)",
    bypass: "Original (unprocessed)",
    noInput: "No signal at the input",
    error: "Error",
    unreachable: "Node unreachable",
    strength: "Strength",
    light: "Light",
    clear: "Clear",
    strong: "Strong",
    custom: "Own values",
    off: "Bypass",
    levels: "Measurements",
    ld: "Speech to background",
    before: "before",
    after: "after",
    reduction: "Background lowered by",
    speech: "Speech detected",
    yes: "yes",
    no: "no",
    loudIn: "Programme loudness",
    loudOut: "Clear speech loudness",
    ldr: "Programme to speech (LDR)",
    peak: "Peak level",
    latency: "Ready after",
    load: "Load",
    sources: "Sources",
    programme: "Programme",
    speechIn: "Speech",
    background: "Background",
    live: "signal",
    silent: "no signal",
    mode: "Path",
    auto: "Automatic",
    mStems: "Separate tracks only",
    mModel: "Speech model only",
    modelState: "Speech model",
    missing: "not installed",
    loading: "loading",
    ready: "ready",
    recovering: "restarting, filter path",
    mClassic: "Simple filter path",
    mBypass: "Original",
    stemUse: "Tracks",
    sb: "Speech + background",
    sp: "Speech + programme (add only)",
    layout: "Programme layout",
    outputLayout: "Output",
    same: "as programme",
    loudnessMatch: "Match programme loudness",
    language: "Language tag (e.g. de)",
    values: "Own values",
    targetLd: "Target distance",
    maxReductionDb: "Largest reduction",
    maxSpeechBoostDb: "Largest speech boost",
    presenceDb: "Presence (2.5 kHz)",
    pauseReductionDb: "Reduction in pauses",
    presets: "Presets",
    presetName: "Name",
    save: "Save",
    recall: "Recall",
    remove: "Delete",
    noPreset: "No presets yet.",
    failed: "Rejected: {d}",
    late: "late",
    hint: "Without separate tracks and without the speech model a stereo mix only gets its middle emphasised; that does not separate. Best: connect speech and background as two buses from the audio mixer."
  }
};
var lang = document.documentElement.lang === "en" ? "en" : "de";
var T = (k, p) => {
  let s = D[lang][k] ?? D.de[k] ?? k;
  for (const x in p ?? {}) s = s.split("{" + x + "}").join(p[x]);
  return s;
};
function h(tag, attrs, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs ?? {})) {
    if (v === void 0 || v === null || v === false) continue;
    if (k === "class") el.className = v;
    else if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
    else if (k === "value") el.value = v;
    else el.setAttribute(k, v === true ? "" : String(v));
  }
  for (const kid of kids.flat()) {
    if (kid === null || kid === void 0 || kid === false) continue;
    el.append(kid instanceof Node ? kid : document.createTextNode(String(kid)));
  }
  return el;
}
var STYLE = `
  :host { display: block; font-family: system-ui, sans-serif; color: var(--t, #e6e6e6); font-size: 12px;
    --bg: #1b1b1d; --bg2: #232326; --bg3: #2c2c30; --bd: #3a3a40; --mut: #8a8a92; --acc: #4a90d9; --ok: #3fae4b; --err: #e05050; --warn: #d9a02b; }
  * { box-sizing: border-box; }
  button, input, select { font: inherit; color: inherit; border-radius: 0; }
  button { cursor: pointer; background: var(--bg3); border: 1px solid var(--bd); padding: 6px 14px; }
  button:hover { border-color: var(--acc); }
  button.sel { background: var(--acc); border-color: var(--acc); color: #fff; }
  input, select { background: var(--bg); border: 1px solid var(--bd); padding: 3px 5px; min-width: 0; max-width: 100%; }
  input[type=range] { padding: 0; width: 100%; }
  .state { font-size: 15px; font-weight: 600; text-align: center; padding: 10px; margin-bottom: 8px; background: var(--bg2); color: var(--t, #e6e6e6); min-height: 40px; }
  .state.stems, .state.model, .state.classic { background: var(--ok); color: #fff; } .state.bypass { background: var(--warn); color: #111; } .state.error { background: var(--err); color: #fff; }
  .bar { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; margin-bottom: 6px; }
  .msg { height: 20px; line-height: 20px; margin-bottom: 6px; padding: 0 8px; background: var(--bg2); color: var(--warn); overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .cols { display: grid; grid-template-columns: repeat(auto-fit, minmax(290px, 1fr)); gap: 8px; align-items: start; }
  .box { border: 1px solid var(--bd); background: var(--bg2); color: var(--t, #e6e6e6); padding: 6px 8px; }
  .box h4 { margin: 0 0 6px; font-size: 10px; text-transform: uppercase; letter-spacing: .05em; color: var(--mut); font-weight: 600; }
  .row { display: grid; grid-template-columns: 170px 1fr; gap: 8px; align-items: center; min-height: 26px; }
  .row.slider { grid-template-columns: 170px 1fr 60px; }
  .val { font-variant-numeric: tabular-nums; }
  .note { color: var(--mut); font-size: 11px; margin-top: 6px; }
  .item { display: flex; gap: 6px; align-items: center; justify-content: space-between; min-height: 30px; }
`;
var SLIDERS = [
  [
    "targetLd",
    5,
    25,
    1,
    "LU"
  ],
  [
    "maxReductionDb",
    0,
    24,
    1,
    "dB"
  ],
  [
    "maxSpeechBoostDb",
    0,
    6,
    0.5,
    "dB"
  ],
  [
    "presenceDb",
    0,
    6,
    0.5,
    "dB"
  ],
  [
    "pauseReductionDb",
    0,
    12,
    1,
    "dB"
  ]
];
var SELECTS = [
  [
    "mode",
    "mode",
    [
      [
        "auto",
        "auto"
      ],
      [
        "stems",
        "mStems"
      ],
      [
        "model",
        "mModel"
      ],
      [
        "classic",
        "mClassic"
      ],
      [
        "bypass",
        "mBypass"
      ]
    ]
  ],
  [
    "stemUse",
    "stemUse",
    [
      [
        "speechAndBackground",
        "sb"
      ],
      [
        "speechPlusProgramme",
        "sp"
      ]
    ]
  ],
  [
    "layout",
    "layout",
    [
      [
        "mono",
        "Mono"
      ],
      [
        "stereo",
        "Stereo"
      ],
      [
        "5.1",
        "5.1"
      ]
    ]
  ],
  [
    "outputLayout",
    "outputLayout",
    [
      [
        "same",
        "same"
      ],
      [
        "stereo",
        "Stereo"
      ]
    ]
  ]
];
var OmpDialogClarityPanel = class extends HTMLElement {
  #base = "";
  #root;
  #timer = 0;
  #view;
  #presetKey = "?";
  #dragging = "";
  connectedCallback() {
    this.#base = `/api/v1/nodes/${this.getAttribute("node-id")}`;
    this.#root = this.shadowRoot ?? this.attachShadow({
      mode: "open"
    });
    this.#build();
    void this.#poll();
    this.#timer = visibleInterval(() => void this.#poll(), 500);
  }
  disconnectedCallback() {
    clearInterval(this.#timer);
  }
  async #send(method, path, body) {
    try {
      const r = await fetch(`${this.#base}/${path}`, {
        method,
        headers: {
          "Content-Type": "application/json"
        },
        body: JSON.stringify(body)
      });
      if (!r.ok) {
        const e = await r.json().catch(() => ({}));
        showToast(T("failed", {
          d: e.error ?? e.message ?? String(r.status)
        }));
      }
      return r.ok;
    } catch (e) {
      showToast(T("failed", {
        d: String(e)
      }));
      return false;
    } finally {
      void this.#poll();
    }
  }
  #patch = (name, value) => this.#send("PATCH", `params/${name}`, {
    value
  });
  #call = (name, args) => this.#send("POST", `methods/${name}`, args);
  #el = (id) => this.#root.getElementById(id);
  #build() {
    const value = (id, label) => h("div", {
      class: "row"
    }, h("span", {}, T(label)), h("span", {
      class: "val",
      id
    }, "\u2013"));
    const select = ([name, label, options]) => h("div", {
      class: "row"
    }, h("span", {}, T(label)), h("select", {
      id: name,
      onchange: (e) => void this.#patch(name, e.target.value)
    }, ...options.map(([v, text]) => h("option", {
      value: v
    }, T(text)))));
    const slider = ([name, min, max, step, unit]) => h("div", {
      class: "row slider"
    }, h("span", {}, T(name)), h("input", {
      id: name,
      type: "range",
      min,
      max,
      step,
      oninput: (e) => {
        this.#dragging = name;
        this.#el(`${name}-v`).textContent = `${e.target.value} ${unit}`;
      },
      onchange: (e) => {
        this.#dragging = "";
        void this.#patch(name, Number(e.target.value));
      }
    }), h("span", {
      class: "val",
      id: `${name}-v`
    }, ""));
    this.#root.replaceChildren(h("style", {}, STYLE), h("div", {
      class: "state",
      id: "state"
    }, "\u2026"), h("div", {
      class: "bar"
    }, h("span", {}, T("strength")), ...[
      "light",
      "clear",
      "strong",
      "custom"
    ].map((s) => h("button", {
      "data-strength": s,
      onclick: () => void this.#call("setStrength", {
        name: s
      })
    }, T(s))), h("button", {
      id: "off",
      onclick: () => void this.#call("setBypass", {
        on: this.#view?.settings.mode !== "bypass"
      })
    }, T("off"))), h("div", {
      class: "msg",
      id: "msg"
    }, ""), h("div", {
      class: "cols"
    }, h("div", {
      class: "box"
    }, h("h4", {}, T("levels")), value("ld", "ld"), value("reduction", "reduction"), value("speechSeen", "speech"), value("loudIn", "loudIn"), value("loudOut", "loudOut"), value("ldr", "ldr"), value("peak", "peak"), value("latency", "latency"), value("load", "load")), h("div", {
      class: "box"
    }, h("h4", {}, T("sources")), value("in0", "programme"), value("in1", "speechIn"), value("in2", "background"), value("modelState", "modelState"), ...SELECTS.map(select), h("div", {
      class: "row"
    }, h("span", {}, T("loudnessMatch")), h("input", {
      id: "loudnessMatch",
      type: "checkbox",
      onchange: (e) => void this.#patch("loudnessMatch", e.target.checked)
    })), h("div", {
      class: "row"
    }, h("span", {}, T("language")), h("input", {
      id: "language",
      maxlength: 35,
      onchange: (e) => void this.#patch("language", e.target.value.trim())
    })), h("div", {
      class: "note"
    }, T("hint"))), h("div", {
      class: "box"
    }, h("h4", {}, T("values")), ...SLIDERS.map(slider), h("h4", {}, T("presets")), h("div", {
      id: "presets"
    }), h("div", {
      class: "item"
    }, h("input", {
      id: "presetName",
      placeholder: T("presetName"),
      maxlength: 64
    }), h("button", {
      onclick: () => void this.#savePreset()
    }, T("save"))))));
  }
  async #poll() {
    let view;
    try {
      const r = await fetch(`${this.#base}/params/view`);
      if (!r.ok) throw new Error();
      view = JSON.parse((await r.json()).value);
    } catch {
      this.#el("state").textContent = T("unreachable");
      this.#el("state").className = "state error";
      return;
    }
    this.#view = view;
    const s = view.settings;
    const state = view.state === "ready" ? view.activeMode : view.state;
    this.#el("state").textContent = T(state);
    this.#el("state").className = `state ${state}`;
    this.#el("msg").textContent = view.lastError;
    this.#root.querySelectorAll("[data-strength]").forEach((b) => b.classList.toggle("sel", b.dataset.strength === s.strength));
    this.#el("off").classList.toggle("sel", s.mode === "bypass");
    const set = (id, text) => this.#el(id).textContent = text;
    const n = (v, unit) => v <= -119 ? "\u2013" : `${v.toFixed(1)} ${unit}`;
    const measuring = view.state === "ready";
    set("ld", measuring && view.speechActive ? `${T("before")} ${view.ldIn.toFixed(0)} LU \u2192 ${T("after")} ${view.ldOut.toFixed(0)} LU` : "\u2013");
    set("reduction", measuring ? n(view.reductionDb, "dB") : "\u2013");
    set("speechSeen", T(measuring && view.speechActive ? "yes" : "no"));
    set("loudIn", measuring ? n(view.loudnessIn, "LUFS") : "\u2013");
    set("loudOut", measuring ? n(view.loudnessOut, "LUFS") : "\u2013");
    set("ldr", measuring && view.speechActive ? n(view.ldr, "LU") : "\u2013");
    set("peak", measuring ? n(view.peakDb, "dBFS") : "\u2013");
    set("latency", `${view.latencyMs.toFixed(0)} ms`);
    set("load", `${view.loadPercent.toFixed(0)} %`);
    set("modelState", T(view.modelState) + (view.modelLate ? ` (${view.modelLate}\xD7 ${T("late")})` : ""));
    view.inputs.forEach((live, i) => set(`in${i}`, T(live ? "live" : "silent")));
    const active = this.#root.activeElement?.id;
    for (const [name] of SELECTS) if (active !== name) this.#el(name).value = String(s[name]);
    this.#el("loudnessMatch").checked = s.loudnessMatch;
    if (active !== "language") this.#el("language").value = s.language;
    for (const [name, , , , unit] of SLIDERS) {
      if (this.#dragging === name) continue;
      this.#el(name).value = String(s[name]);
      set(`${name}-v`, `${s[name]} ${unit}`);
    }
    if (view.presets !== this.#presetKey) {
      this.#presetKey = view.presets;
      const names = JSON.parse(view.presets);
      this.#el("presets").replaceChildren(...names.length ? names.map((name) => h("div", {
        class: "item"
      }, h("span", {}, name), h("span", {}, h("button", {
        onclick: () => void this.#call("recallPreset", {
          name
        })
      }, T("recall")), " ", h("button", {
        onclick: () => void this.#call("deletePreset", {
          name
        })
      }, T("remove"))))) : [
        h("div", {
          class: "note"
        }, T("noPreset"))
      ]);
    }
  }
  async #savePreset() {
    const input = this.#el("presetName");
    const name = input.value.trim();
    if (name && await this.#call("savePreset", {
      name
    })) input.value = "";
  }
};
if (!customElements.get("omp-dialog-clarity-panel")) customElements.define("omp-dialog-clarity-panel", OmpDialogClarityPanel);
