package httpapi

import (
	"encoding/json"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	"net/http"
	"strconv"
	"time"
)

// Fremdfunktionen (Katalogfeld foreign, z. B. aus mxl-stack) haben kein ui/bundle.js. Ihre Weboberfläche liefert aber einbettbare
// Widgets (`GET /widgets`, `GET /widget/<id>?…`, Fenster-Nachrichten widget-ready/widget-size). Der Orchestrator erzeugt für solche
// Nodes Manifest und Bundle selbst: ein Custom Element, das die Widgets als eingebettete Fenster zeigt. So landen sie wie jedes
// Node-UI in Flow Editor und Bedienplatz.

// foreignInstance liefert die Instanz der Fremdfunktion hinter dem Node (false: kein Fremd-Node).
func foreignInstance(nodes NodeLister, ls LauncherService, nodeID string) (launcher.Instance, bool) {
	ng, ok := nodes.(nodeGetter)
	if !ok || ls == nil {
		return launcher.Instance{}, false
	}
	n, found := ng.Get(nodeID)
	if !found || n.InstanceID == "" {
		return launcher.Instance{}, false
	}
	inst, ok := ls.Get(n.InstanceID)
	return inst, ok && inst.WebPort > 0
}

// foreignWebOrigins: "host:port" der laufenden Fremdfunktionen für frame-src der Shell-CSP; leerer Host = Orchestrator-Rechner,
// dort gilt der Name, unter dem der Browser die Shell aufruft.
func foreignWebOrigins(ls LauncherService) []string {
	if ls == nil {
		return nil
	}
	var out []string
	for _, i := range ls.List() {
		if i.WebPort > 0 {
			out = append(out, i.WebHost+":"+strconv.Itoa(i.WebPort))
		}
	}
	return out
}

// foreignUIOr beantwortet ui/manifest.json und ui/bundle.js für Fremd-Nodes selbst, sonst next.
func foreignUIOr(next http.HandlerFunc, kind string, nodes NodeLister, ls LauncherService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := foreignInstance(nodes, ls, r.PathValue("id")); !ok {
			next(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if kind == "manifest" {
			writeJSON(w, http.StatusOK, map[string]string{"tag": "omp-foreign-widgets"})
			return
		}
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write([]byte(foreignWidgetsBundle))
	}
}

// handleForeignUI liefert {"webPort": n, "webHost": h} für den Fremd-Node (404, wenn es keiner ist).
func handleForeignUI(nodes NodeLister, ls LauncherService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		inst, ok := foreignInstance(nodes, ls, r.PathValue("id"))
		if !ok {
			http.Error(w, "not a foreign function", http.StatusNotFound)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		// Die Widget-Liste holt der Orchestrator selbst: der Browser braucht dafür weder CORS-Erlaubnis
		// noch den richtigen Ursprung. Eingebettet wird erst danach (frame-ancestors der Funktion).
		out := map[string]any{"webPort": inst.WebPort, "webHost": inst.WebHost, "widgets": []any{}}
		c := &http.Client{Timeout: 3 * time.Second}
		if resp, err := c.Get("http://" + inst.WebTarget() + "/widgets"); err == nil {
			defer resp.Body.Close()
			var ws []any
			if resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(&ws) == nil {
				out["widgets"] = ws
			}
		}
		writeJSON(w, http.StatusOK, out)
	}
}

// foreignWidgetsBundle: Custom Element <omp-foreign-widgets node-id="…">. Holt den Web-Port, liest /widgets der Funktion und
// bettet je Widget (und je Kanal/Ausgang 1..max, höchstens 8) ein Fenster ein. Die Höhe folgt widget-size.
const foreignWidgetsBundle = `
const TXT = {
  de: { down: "Fremdfunktion nicht erreichbar: ", noitems: "Zurzeit gibt es nichts anzuzeigen (z. B. noch keine Kanäle angelegt). Lege sie in der eigenen Oberfläche an.", nowidgets: "Diese Funktion bietet keine einbettbaren Widgets, oder die Seite darf hier nicht eingebettet werden (WIDGET_FRAME_ANCESTORS).", open: "Eigene Oberfläche öffnen ↗", blocked: "Der Browser blockiert diese Funktion noch: die Seite wurde geladen, bevor sie gestartet wurde. Seite neu laden.", reload: "Seite neu laden" },
  en: { down: "Third-party function not reachable: ", noitems: "Nothing to show yet (e.g. no channels created). Create them in the function's own UI.", nowidgets: "This function offers no embeddable widgets, or its page may not be embedded here (WIDGET_FRAME_ANCESTORS).", open: "Open its own UI ↗", blocked: "The browser still blocks this function: the page was loaded before it was started. Reload the page.", reload: "Reload page" },
};
const tx = (k) => (TXT[(document.documentElement.lang || navigator.language || "de").slice(0, 2)] || TXT.de)[k];
class OmpForeignWidgets extends HTMLElement {
  connectedCallback() {
    this.style.display = "block";
    this.load();
  }
  note(text) {
    const p = document.createElement("p");
    p.style.cssText = "margin:8px 0;font:13px sans-serif;opacity:.8;";
    p.textContent = text;
    this.replaceChildren(p);
  }
  async load() {
    const id = this.getAttribute("node-id");
    let port = 0;
    let widgets = [];
    let host = "";
    try {
      const r = await fetch("/api/v1/nodes/" + encodeURIComponent(id) + "/foreign-ui");
      if (!r.ok) throw new Error(String(r.status));
      const j = await r.json();
      port = j.webPort;
      host = j.webHost || location.hostname;
      widgets = j.widgets || [];
    } catch (e) {
      this.note(tx("down") + e);
      return;
    }
    const base = location.protocol + "//" + host + ":" + port;
    if (!widgets.length) {
      this.note(tx("nowidgets"));
      this.appendLink(base);
      return;
    }
    // Farbschema der Oberfläche übernehmen: Helligkeit des Seitenhintergrunds (die Shell ist dunkel), sonst die Systemeinstellung.
    const m = (getComputedStyle(document.body).backgroundColor || "").match(/\d+/g);
    const lum = m && m.length >= 3 ? (0.2126 * m[0] + 0.7152 * m[1] + 0.0722 * m[2]) / 255 : null;
    const theme = lum !== null && !(m.length === 4 && +m[3] === 0) ? (lum > 0.5 ? "light" : "dark") : (matchMedia("(prefers-color-scheme: light)").matches ? "light" : "dark");
    const box = document.createElement("div");
    box.style.cssText = "display:flex;flex-direction:column;gap:12px;overflow-x:auto;";
    const frames = new Map();
    for (const w of widgets) {
      const props = (w.params && w.params.properties) || {};
      const req = (w.params && w.params.required) || [];
      // Pflichtparameter: Ganzzahl (1..maximum, höchstens 8) oder Liste erlaubter Werte (enum; leer = nichts anzuzeigen).
      // Andere Pflichtparameter kennen wir nicht: das Widget wird dann übersprungen.
      const key = req.find((k) => props[k] && (props[k].type === "integer" || Array.isArray(props[k].enum)));
      if (req.length && !key) continue;
      let values = [null];
      if (key) {
        values = Array.isArray(props[key].enum)
          ? props[key].enum.slice(0, 8)
          : Array.from({ length: Math.min(props[key].maximum || 1, 8) }, (_, i) => i + 1);
      }
      for (const n of values) {
        const q = new URLSearchParams({ theme });
        if (key) q.set(key, String(n));
        const f = document.createElement("iframe");
        f.src = base + "/widget/" + encodeURIComponent(w.id) + "?" + q;
        f.title = w.title + (key ? " " + n : "");
        f.setAttribute("sandbox", "allow-scripts allow-same-origin allow-forms");
        f.style.cssText = "border:0;position:absolute;left:0;top:0;transform-origin:0 0;width:" + w.min_size.w + "px;height:" + w.min_size.h + "px;background:transparent;";
        // Das Widget ist für mindestens min_size.w Pixel gebaut: bei schmalerem Platz (Eigenschaften-Leiste) verkleinert statt abgeschnitten.
        const wrap = document.createElement("div");
        wrap.style.cssText = "position:relative;width:100%;overflow:hidden;";
        wrap.appendChild(f);
        frames.set(f, { wrap, w: w.min_size.w, h: w.min_size.h });
        box.appendChild(wrap);
      }
    }
    const fit = () => {
      for (const [f, m] of frames) {
        const sc = Math.min(1, (m.wrap.clientWidth || m.w) / m.w);
        f.style.transform = "scale(" + sc + ")";
        m.wrap.style.height = Math.ceil(m.h * sc) + "px";
      }
    };
    if (!frames.size) {
      this.note(tx("noitems"));
      this.appendLink(base);
      return;
    }
    this.onMsg = (ev) => {
      for (const [f, m] of frames) {
        if (ev.source === f.contentWindow && ev.data && ev.data.type === "widget-size" && ev.data.h > 0) {
          m.h = Math.ceil(ev.data.h);
          f.style.height = m.h + "px";
          fit();
        }
      }
    };
    addEventListener("message", this.onMsg);
    // Die Content-Security-Policy der Shell erlaubt nur die Web-Ports, die beim Laden der Seite liefen. Ein später gestarteter
    // Port wird blockiert, bis die Seite neu geladen wird: das erkennen wir am Verstoß-Ereignis und sagen es dazu.
    this.onViolation = (ev) => {
      if (ev.violatedDirective && ev.violatedDirective.indexOf("frame-src") === 0 && String(ev.blockedURI).indexOf(":" + port) >= 0 && !this.querySelector("[data-reload]")) {
        const b = document.createElement("button");
        b.dataset.reload = "1";
        b.textContent = tx("reload");
        b.style.cssText = "margin:8px 0;font:13px sans-serif;";
        b.onclick = () => location.reload();
        const p = document.createElement("p");
        p.style.cssText = "margin:8px 0;font:13px sans-serif;";
        p.textContent = tx("blocked");
        p.appendChild(document.createElement("br"));
        p.appendChild(b);
        p.dataset.reload = "1";
        this.prepend(p);
      }
    };
    document.addEventListener("securitypolicyviolation", this.onViolation);
    this.replaceChildren(box);
    this.ro = new ResizeObserver(fit);
    this.ro.observe(box);
    fit();
    this.appendLink(base);
  }
  appendLink(base) {
    const a = document.createElement("a");
    a.href = base + "/";
    a.target = "_blank";
    a.rel = "noopener";
    a.textContent = tx("open");
    a.style.cssText = "display:inline-block;margin-top:8px;font:13px sans-serif;color:var(--omp-link, #6cb6ff);";
    this.appendChild(a);
  }
  disconnectedCallback() {
    if (this.onMsg) removeEventListener("message", this.onMsg);
    if (this.ro) this.ro.disconnect();
    if (this.onViolation) document.removeEventListener("securitypolicyviolation", this.onViolation);
  }
}
if (!customElements.get("omp-foreign-widgets")) customElements.define("omp-foreign-widgets", OmpForeignWidgets);
`
