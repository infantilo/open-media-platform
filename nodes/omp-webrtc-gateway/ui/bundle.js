// i18n (de/en): Sprache aus <html lang> (setzt die Shell, ui/shell/i18n.ts),
// Fallback Deutsch. Eigenes Mini-t(), weil Node-Bundles keine Shell-Imports nutzen.
const T = (() => {
  const D = {
    de: {
        "x.retourTile": "+ Retourbild",
        "x.icTile": "+ Intercom",
        "x.icLabel": "Intercom mitsenden (optional)",
        "x.ttl": "Gültigkeit", "x.ttlNone": "bis Widerruf", "x.ttl8h": "8 Stunden", "x.ttl24h": "24 Stunden", "x.ttl7d": "7 Tage", "x.ttlUntil": "gültig bis {p0}",
        "x.icNone": "Kein Intercom",
        "x.icHint": "Stellt einen befristeten Gast-Zugang aus (12 Stunden) und hängt die Sprechstelle an den Link; die Kamera-Seite zeigt sie unter dem Bild. Beim Widerrufen der Einladung wird der Zugang mit widerrufen.",
        "x.icFail": "Intercom-Zugang konnte nicht angelegt werden: {p0}",
        "x.disconnect": "Trennen",
        "x.qrEnlarge": "Vergrößern und kopieren",
        "x.retourLbl": "{p0} (Retour)",
        "wrb.ada5c5": "Basis-URL fürs Handy\n        ",
        "wrb.36b01a": "Retourbild-Node (optional)\n          ",
        "wrb.470692": "Kein Retourbild",
        "wrb.6e77cd": "Wird mitgewählt, erzeugt \"Neue Einladung\" zusätzlich eine Einladung auf dieser Monitor-Instanz und verschmilzt beide zu EINEM Link/QR-Code fürs Handy (Kamera senden + Retourbild ansehen).",
        "wrb.028124": "Bezeichnung (optional, z. B. „Kamera Regie 1“)",
        "wrb.5c3fbe": "+ Neue Einladung",
        "x.openAccess": "Offener Zugang ist an: Jeder, der diese Adresse erreicht, kann sich ohne Einladung verbinden.",
        "wrb.7140d5": "Keine Einladungen — ohne mindestens eine aktive Einladung nimmt dieser Node keine Verbindung an.",
        "wrb.bf4a61": "Link kopieren",
        "wrb.70dfc1": "Kopiert!",
        "wrb.c59219": "Kopieren fehlgeschlagen — Link von Hand markieren: ",
        "wrb.4d2063": "Widerrufen",
        "wrb.3b20d8": "Einladungen laden fehlgeschlagen ({p0})",
        "wrb.d7227c": "Einladungen laden fehlgeschlagen: ",
        "wrb.97093f": "Einladung anlegen fehlgeschlagen ({p0})",
        "wrb.7727eb": "Retour",
        "wrb.f7c602": "Retourbild-Einladung auf \"{p0}\" fehlgeschlagen ({p1}) — Kamera-Einladung wurde trotzdem angelegt, nur ohne Retourbild.",
        "wrb.a0fe28": "Retourbild-Einladung fehlgeschlagen: ",
        "wrb.d7c468": " — Kamera-Einladung wurde trotzdem angelegt, nur ohne Retourbild.",
        "wrb.e78478": "Einladung widerrufen. Soll eine damit möglicherweise gerade aktive Verbindung sofort getrennt werden?",
        "wrb.af58b1": "Widerrufen fehlgeschlagen ({p0})"
    },
    en: {
        "x.retourTile": "+ Return feed",
        "x.icTile": "+ Intercom",
        "x.icLabel": "Include intercom (optional)",
        "x.ttl": "Validity", "x.ttlNone": "until revoked", "x.ttl8h": "8 hours", "x.ttl24h": "24 hours", "x.ttl7d": "7 days", "x.ttlUntil": "valid until {p0}",
        "x.icNone": "No intercom",
        "x.icHint": "Issues a time-limited guest access (12 hours) and attaches the station to the link; the camera page shows it below the picture. Revoking the invitation also revokes the access.",
        "x.icFail": "Intercom access could not be created: {p0}",
        "x.disconnect": "Disconnect",
        "x.qrEnlarge": "Enlarge and copy",
        "x.retourLbl": "{p0} (return)",
        "wrb.ada5c5": "Base URL for the phone\n        ",
        "wrb.36b01a": "Return-feed node (optional)\n          ",
        "wrb.470692": "No return feed",
        "wrb.6e77cd": "When selected, “New invitation” additionally creates an invitation on this monitor instance and merges both into ONE link/QR code for the phone (send camera + view return feed).",
        "wrb.028124": "Label (optional, e.g. “Camera control room 1”)",
        "wrb.5c3fbe": "+ New invitation",
        "x.openAccess": "Open access is on: anyone who can reach this address may connect, without an invitation.",
        "wrb.7140d5": "No invitations — without at least one active invitation this node accepts no connection.",
        "wrb.bf4a61": "Copy link",
        "wrb.70dfc1": "Copied!",
        "wrb.c59219": "Copying failed — select the link by hand: ",
        "wrb.4d2063": "Revoke",
        "wrb.3b20d8": "Loading invitations failed ({p0})",
        "wrb.d7227c": "Loading invitations failed: ",
        "wrb.97093f": "Creating invitation failed ({p0})",
        "wrb.7727eb": "Return",
        "wrb.f7c602": "Return-feed invitation on \"{p0}\" failed ({p1}) — camera invitation was created anyway, just without return feed.",
        "wrb.a0fe28": "Return-feed invitation failed: ",
        "wrb.d7c468": " — camera invitation was created anyway, just without return feed.",
        "wrb.e78478": "Invitation revoked. Should a connection that may be active with it be disconnected immediately?",
        "wrb.af58b1": "Revoking failed ({p0})"
    },
  };
  const lang = document.documentElement.lang === "en" ? "en" : "de";
  return (k, p) => {
    let s = (D[lang] && D[lang][k]) ?? D.de[k] ?? k;
    if (p) for (const x in p) s = s.split("{" + x + "}").join(p[x]);
    return s;
  };
})();
const LOCALE = document.documentElement.lang === "en" ? "en-GB" : "de-DE";

// Node-UI-Bundle für omp-webrtc-gateway (Nutzerwunsch 2026-09-23):
// Einladungslinks/QR-Codes fürs Handy verwalten — ohne gültige
// Einladung lehnt der Node seit demselben Nutzerauftrag jede /whip-
// bzw. /whep-Verbindung ab (invite.rs, "security!"). Identisches Panel
// für Kamera- UND Monitor-Richtung (dieselben Routen, gleiche Semantik
// auf beiden Seiten).
//
// Die Basis-URL fürs Handy ist NICHT der Orchestrator (dieser Proxy
// hier läuft nur für die Bedienoberfläche selbst) — das Handy lädt
// camera.html/monitor.html weiterhin DIREKT vom Node (eigener Port,
// s. main.rs-Moduldoku). Vorbefüllt aus `api_base_url` (GET
// /api/v1/nodes, dieselbe Adresse, mit der sich der Node bei der
// Registry angemeldet hat), aber bewusst EDITIERBAR — bei NAT/
// Portweiterleitung (s. docs/decisions.md Nachtrag 240 ff.,
// `OMP_PUBLIC_HOST`) kennt nur der Bediener die tatsächlich von
// außen erreichbare Adresse.
//
// Retourbild-Pairing (Nutzerwunsch 2026-09-24, "Handy-Kamera hat kein
// Retourbild/Monitor mehr"): eine per Einladungslink invite-token-
// Sicherheit (2026-09-23) hat `omp-webrtc-gateway` in zwei unabhängige
// Node-Instanzen aufgeteilt (Kamera-/Monitor-Richtung, je eigene
// `InviteStore`, je eigenes Panel). Auf einer KAMERA-Instanz zeigt
// dieses Panel deshalb zusätzlich einen "Retourbild-Node"-Auswähler:
// beim Anlegen einer neuen Einladung wird — falls gewählt — ZUSÄTZLICH
// eine Einladung auf der ausgewählten Monitor-Instanz erzeugt und mit
// der Kamera-Einladung zu EINEM gemeinsamen Link/QR-Code verschmolzen
// (`?token=<cam>&monitorBase=<url>&monitorToken=<mon>`), den
// `camera.html` dann für eine zweite, direkte WHEP-Verbindung zur
// Monitor-Instanz nutzt (deren Node-HTTP-Server sendet immer
// `Access-Control-Allow-Origin: *`, s. omp-node-sdk/src/server.rs
// Nachtrag 197 — kein Backend-Änderungsbedarf für die eigentliche
// Retour-Verbindung, nur für die Einladungs-Erzeugung/-Paarung hier).
//
// Die Paarung (welcher Kamera-Token gehört zu welchem Monitor-Token)
// existiert serverseitig NICHT (jede InviteStore kennt nur ihre eigenen
// Tokens) — sie wird bewusst NUR clientseitig in `localStorage` dieses
// Browsers gehalten (gleiche Kategorie wie der Stream-Token unten:
// reine Bedienoberflächen-Bequemlichkeit, kein Sicherheitsmerkmal). Ein
// anderer Browser/Bediener sieht die Kamera-Einladung dann als
// unpaarte, retourbild-lose Einladung — funktional noch korrekt (WHIP
// tut weiterhin was es soll), nur ohne den zusammengesetzten Link.
// Die Zwischenablage-API gibt es nur über HTTPS und auf localhost; über plain http kopiert der Browser über ein
// verstecktes Textfeld (neben dem Knopf, damit es auch im Shadow-DOM markierbar ist). Vorbild: ui/kit/insecure-context.ts.
async function copyText(text, near) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    const area = document.createElement("textarea");
    area.value = text;
    area.style.cssText = "position:fixed;opacity:0;";
    near.parentElement.appendChild(area);
    area.select();
    const ok = document.execCommand("copy");
    area.remove();
    return ok;
  }
}

class OmpWebrtcGatewayPanel extends HTMLElement {
  connectedCallback() {
    const nodeId = this.getAttribute("node-id");
    const shadow = this.attachShadow({ mode: "open" });

    const style = document.createElement("style");
    style.textContent = `
      :host { display: block; font-family: sans-serif; color: #eee; font-size: 13px; }
      label { display: block; margin-bottom: 8px; }
      input[type="text"], select {
        width: 100%; box-sizing: border-box; padding: 4px 6px; margin-top: 2px;
        background: #222; color: #eee; border: 1px solid #555; border-radius: 0; font: inherit;
      }
      button {
        cursor: pointer; padding: 5px 10px; border: 1px solid #555;
        background: #222; color: #eee; border-radius: 0; font-size: 12px;
      }
      button:hover { background: #333; }
      button.danger:hover { background: #5c1a1a; border-color: #a33; }
      .retour-row { margin: 0 0 10px; }
      .retour-row .hint { color: #888; font-size: 11px; margin-top: 2px; }
      .add-row { display: flex; gap: 6px; margin: 8px 0 10px; }
      .add-row input { flex: 1; margin-top: 0; }
      ul { list-style: none; margin: 0; padding: 0; }
      li {
        display: flex; align-items: center; gap: 8px; padding: 6px 0;
        border-top: 1px solid #333;
      }
      .qr { width: 128px; height: 128px; padding: 0; border: 0; background: #fff; border-radius: 0; flex: none; cursor: zoom-in; }
      button.qr:hover { background: #fff; }
      .qr img { width: 100%; height: 100%; display: block; }
      .meta { flex: 1; min-width: 0; }
      .meta .label { font-weight: 600; }
      .meta .label:empty::before { content: "(ohne Bezeichnung)"; color: #888; font-weight: normal; }
      .meta .time { color: #888; font-size: 11px; }
      .meta .retour { color: #4c8dff; font-size: 11px; }
      .actions { display: flex; gap: 4px; flex: none; }
      p.empty { color: #888; margin: 8px 0; }
      p.error { color: #e57373; margin: 6px 0; }
    `;

    const root = document.createElement("div");
    root.innerHTML = `
      <label>${T("wrb.ada5c5")}
        <input type="text" id="base-url" placeholder="https://192.168.1.5:9441">
      </label>
      <div class="retour-row" id="retour-row" hidden>
        <label>${T("wrb.36b01a")}
          <select id="retour-node"><option value="">${T("wrb.470692")}</option></select>
        </label>
        <div class="hint">${T("wrb.6e77cd")}</div>
      </div>
      <div class="retour-row" id="ic-row" hidden>
        <label>${T("x.icLabel")}
          <select id="ic-channels" multiple size="3"></select>
        </label>
        <div class="hint">${T("x.icHint")}</div>
      </div>
      <div class="add-row">
        <input type="text" id="new-label" placeholder="${T("wrb.028124")}">
        <select id="new-ttl" title="${T("x.ttl")}" aria-label="${T("x.ttl")}">
          <option value="0">${T("x.ttlNone")}</option><option value="480">${T("x.ttl8h")}</option><option value="1440">${T("x.ttl24h")}</option><option value="10080">${T("x.ttl7d")}</option>
        </select>
        <button id="add">${T("wrb.5c3fbe")}</button>
      </div>
      <div id="error"></div>
      <div id="open-access" class="hint" hidden></div>
      <ul id="list"></ul>
    `;
    shadow.append(style, root);

    const baseUrlInput = root.querySelector("#base-url");
    baseUrlInput.addEventListener("input", () => { baseUrlInput.dataset.edited = "1"; });
    const newLabelInput = root.querySelector("#new-label");
    const errorEl = root.querySelector("#error");
    const listEl = root.querySelector("#list");
    const retourRow = root.querySelector("#retour-row");
    const retourSelect = root.querySelector("#retour-node");
    const icRow = root.querySelector("#ic-row");
    const icChannels = root.querySelector("#ic-channels");

    const api = (path, opts) => fetch(`/api/v1/nodes/${nodeId}${path}`, opts);

    // <img>-Tags können keinen Authorization-Header setzen (native
    // Browser-API, kein `fetch()` — der globale, patchende fetch()-
    // Wrapper aus ui/shell/auth.ts greift hier nicht). Der QR-Code lief
    // deshalb live als "kaputtes Bild" — derselbe, bereits bekannte
    // Fall wie die MJPEG-Vorschau (`ui/shell/node-preview.ts`), Fix
    // ebenso: Token separat aus demselben localStorage-Schlüssel lesen
    // und als `?access_token=` anhängen (Orchestrator akzeptiert das
    // nur für eine explizite Allowlist inkl. `/invites/qr`, s.
    // auth_middleware.go).
    const STREAM_TOKEN_KEY = "omp-auth-token";
    const qrImageUrl = (data) => {
      const token = localStorage.getItem(STREAM_TOKEN_KEY);
      const base = `/api/v1/nodes/${nodeId}/invites/qr?data=${encodeURIComponent(data)}`;
      return token ? `${base}&access_token=${encodeURIComponent(token)}` : base;
    };

    // Kamera<->Monitor-Paarung rein clientseitig (s. Kommentar oben am
    // Custom Element) — Schlüssel ist der Kamera-Token, global
    // eindeutig genug (128-Bit-UUID), daher EIN gemeinsamer
    // localStorage-Schlüssel für alle Panel-Instanzen dieses Browsers.
    const PAIR_STORE_KEY = "omp-webrtc-retour-pairs";
    const loadPairs = () => {
      try {
        const raw = JSON.parse(localStorage.getItem(PAIR_STORE_KEY) || "[]");
        return Array.isArray(raw) ? raw : [];
      } catch {
        return [];
      }
    };
    const savePairs = (pairs) => {
      try {
        localStorage.setItem(PAIR_STORE_KEY, JSON.stringify(pairs));
      } catch {
        // localStorage kann fehlen/blockiert sein (privater Modus u. ä.)
        // — die Paarung ist reine Bedienbequemlichkeit, kein Grund das
        // Panel zu blockieren.
      }
    };
    const findPair = (token) => loadPairs().find((p) => p.token === token);
    const addPair = (pair) => savePairs([...loadPairs(), pair]);
    const removePair = (token) => savePairs(loadPairs().filter((p) => p.token !== token));

    const showError = (msg) => {
      errorEl.textContent = msg || "";
      errorEl.className = msg ? "error" : "";
    };

    // Basis-URL genau EINMAL aus `api_base_url` vorbefüllen, danach nie
    // wieder überschreiben — sonst würde jeder Poll eine Bediener-
    // Korrektur (NAT-Adresse) stillschweigend zurücksetzen.
    let baseUrlSeeded = false;
    const seedBaseUrl = async (nodes) => {
      if (baseUrlSeeded) return;
      const self = nodes.find((n) => n.id === nodeId);
      if (self && self.api_base_url) {
        baseUrlInput.value = self.api_base_url;
        baseUrlSeeded = true;
        // Handy-Browser erlauben Kamera/Mikrofon nur über HTTPS: hat der Node einen TLS-Listener
        // (OMP_HTTPS=1, GET /https-info), dessen Adresse statt der Klartext-Adresse vorbelegen.
        try {
          const res = await api("/https-info");
          if (res.ok) {
            const info = await res.json();
            if (info && info.enabled && info.url && !baseUrlInput.dataset.edited) baseUrlInput.value = info.url;
          }
        } catch (_) {
          // älterer Node ohne /https-info — bei der Klartext-Adresse bleiben
        }
      }
    };

    // Eigenen Instanz-Typ + online Monitor-Kandidaten auflösen (nur
    // relevant für die Retourbild-Paarung, s. Modul-Kommentar): GET
    // /api/v1/nodes liefert je Node dessen `instance_id`
    // (urn:x-omp:instance-Tag), GET /api/v1/instances dazu den
    // Katalog-`type` ("omp-webrtc-gateway-camera"/"-monitor",
    // deploy/catalog.json) — erst die Kreuzreferenz beider sagt, ob
    // DIESE Node-Instanz eine Kamera ist und welche Monitor-Instanzen
    // gerade online sind.
    let monitorCandidates = [];
    const updateRetourPicker = (nodes, instances) => {
      const self = nodes.find((n) => n.id === nodeId);
      const selfInstance = self && self.instance_id ? instances.find((i) => i.id === self.instance_id) : null;
      const isCamera = selfInstance && selfInstance.type === "omp-webrtc-gateway-camera";
      if (retourRow.hidden === !!isCamera) retourRow.hidden = !isCamera;
      if (!isCamera) {
        monitorCandidates = [];
        void updateIntercomPicker(false);
        return;
      }
      monitorCandidates = instances
        .filter((i) => i.type === "omp-webrtc-gateway-monitor")
        .map((i) => {
          const node = nodes.find((n) => n.instance_id === i.id && n.online && n.api_base_url);
          return node ? { nodeId: node.id, label: i.label || node.label || node.id, baseUrl: node.api_base_url } : null;
        })
        .filter(Boolean);

      void updateIntercomPicker(true);
      // Nur bei geänderter Liste neu aufbauen: ein Neuaufbau alle 5 s schloss ein geöffnetes Auswahlfeld und verlor die Auswahl.
      const retourSig = JSON.stringify(monitorCandidates.map((c) => [c.nodeId, c.label]));
      if (retourSig !== retourSelect.dataset.sig) {
        retourSelect.dataset.sig = retourSig;
        const prevValue = retourSelect.value;
        retourSelect.innerHTML = "";
        retourSelect.add(new Option(T("wrb.470692"), ""));
        for (const c of monitorCandidates) retourSelect.add(new Option(c.label, c.nodeId));
        if (monitorCandidates.some((c) => c.nodeId === prevValue)) retourSelect.value = prevValue;
      }
    };

    // Intercom-Paarung (Kapitel 50): den Intercom-Dienst über Typ und Rolle finden (nie über einen Produktnamen,
    // docs/contracts/CONTRACT-INTERCOM.md) — nur auf einer KAMERA-Instanz und nur, wenn die Person Gäste einladen darf.
    let intercom = null; // { name, roles }
    const icCall = (role, params, body) => {
      const rt = intercom.roles[role];
      let path = rt.path;
      for (const [k, v] of Object.entries(params || {})) path = path.replace(`{${k}}`, encodeURIComponent(String(v)));
      return fetch(`/api/v1/ext/${intercom.name}${path}`, {
        method: rt.method,
        headers: body === undefined ? {} : { "Content-Type": "application/json" },
        body: body === undefined ? undefined : JSON.stringify(body),
      });
    };
    const updateIntercomPicker = async (isCamera) => {
      // Sichtbarkeit nur einmal am Ende setzen (erst verstecken, dann zeigen ließ die Zeile bei jedem Poll flackern).
      let show = false;
      intercom = null;
      try {
        if (isCamera) {
          const r = await fetch("/api/v1/ext");
          const found = r.ok
            ? (await r.json()).find((s) => s.kind === "intercom" && s.live && s.roles && s.roles["guest.create"] && s.roles.channels)
            : null;
          if (found) {
            intercom = found;
            const cr = await icCall("channels");
            if (cr.ok) {
              const channels = ((await cr.json()).channels || []).filter((c) => c.kind !== "ifb"); // IFB: Programmton mit Unterbrechung, kein Sprechkanal für Gäste
              const sig = JSON.stringify(channels.map((c) => [c.id, c.name]));
              if (sig !== icChannels.dataset.sig) { // nur bei geänderter Liste neu aufbauen (Auswahl bleibt)
                icChannels.dataset.sig = sig;
                const keep = new Set([...icChannels.selectedOptions].map((o) => o.value));
                icChannels.innerHTML = "";
                for (const c of channels) {
                  const o = new Option(c.name, String(c.id));
                  o.selected = keep.has(String(c.id));
                  icChannels.add(o);
                }
              }
              show = true;
            } else {
              intercom = null;
            }
          }
        }
      } catch (_) {
        intercom = null; // ohne Intercom-Dienst läuft das Panel unverändert
      }
      if (icRow.hidden === show) icRow.hidden = !show;
    };

    // Der Intercom-Dienst kennt nur den Namen, unter dem der Bediener den Orchestrator erreicht. Arbeitet er über `localhost`,
    // wäre das für das Handy das Handy selbst: dann gilt der Rechnername aus der Basis-URL des Einladungslinks.
    const isLoopback = (h) => h === "localhost" || h === "[::1]" || h.startsWith("127.");
    const reachableFrom = (base, target) => {
      try {
        const b = new URL(base);
        const t = new URL(target);
        if (!isLoopback(t.hostname) || isLoopback(b.hostname)) return target;
        t.hostname = b.hostname;
        return t.toString();
      } catch {
        return target;
      }
    };

    const inviteLink = (token) => {
      const base = baseUrlInput.value.trim().replace(/\/+$/, "");
      let url = `${base}/?token=${encodeURIComponent(token)}`;
      const pair = findPair(token);
      if (pair) {
        if (pair.monitorBase) url += `&monitorBase=${encodeURIComponent(pair.monitorBase)}&monitorToken=${encodeURIComponent(pair.monitorToken)}`;
        if (pair.icUrl) url += `&icUrl=${encodeURIComponent(reachableFrom(base, pair.icUrl))}`;
      }
      return url;
    };

    // Klick vergrößert (mit Bild/Link kopieren): <omp-qr-dialog> der Shell.
    const qrButton = (link) => {
      const button = document.createElement("button");
      button.type = "button";
      button.className = "qr";
      button.title = T("x.qrEnlarge");
      const img = document.createElement("img");
      img.src = qrImageUrl(link);
      img.alt = "QR-Code";
      button.append(img);
      button.addEventListener("click", () => {
        const dialog = document.createElement("omp-qr-dialog");
        dialog.setAttribute("qr-src", img.src);
        dialog.setAttribute("link", link);
        document.body.appendChild(dialog);
      });
      return button;
    };

    // Die Liste wird alle 5 s abgefragt, aber nur neu gezeichnet, wenn sich etwas geändert hat (sonst flackern die QR-Codes
    // und die Seite „refresht“ ständig).
    let lastRenderSig = "";
    const render = (invites) => {
      const sig = JSON.stringify([invites, loadPairs(), baseUrlInput.value]);
      if (sig === lastRenderSig) return;
      lastRenderSig = sig;
      listEl.innerHTML = "";
      if (invites.length === 0) {
        const p = document.createElement("p");
        p.className = "empty";
        p.textContent = T("wrb.7140d5");
        listEl.append(p);
        return;
      }
      for (const invite of invites) {
        const link = inviteLink(invite.token);
        const pair = findPair(invite.token);
        const li = document.createElement("li");

        const qr = qrButton(link);
        const img = document.createElement("img");
        const meta = document.createElement("div");
        meta.className = "meta";
        const labelDiv = document.createElement("div");
        labelDiv.className = "label";
        labelDiv.textContent = invite.label || "";
        const timeDiv = document.createElement("div");
        timeDiv.className = "time";
        timeDiv.textContent = new Date(invite.createdAtMs).toLocaleString() + (invite.expiresAtMs ? ` · ${T("x.ttlUntil", { p0: new Date(invite.expiresAtMs).toLocaleString() })}` : "");
        meta.append(labelDiv, timeDiv);
        if (pair) {
          const retourDiv = document.createElement("div");
          retourDiv.className = "retour";
          retourDiv.textContent = [pair.monitorBase ? T("x.retourTile") : "", pair.icUrl ? T("x.icTile") : ""].filter(Boolean).join(" ");
          meta.append(retourDiv);
        }

        const actions = document.createElement("div");
        actions.className = "actions";
        const copyBtn = document.createElement("button");
        copyBtn.textContent = T("wrb.bf4a61");
        copyBtn.addEventListener("click", async () => {
          if (await copyText(link, copyBtn)) {
            copyBtn.textContent = T("wrb.70dfc1");
            setTimeout(() => (copyBtn.textContent = T("wrb.bf4a61")), 1500);
          } else {
            showError(T("wrb.c59219") + link);
          }
        });
        const revokeBtn = document.createElement("button");
        revokeBtn.className = "danger";
        revokeBtn.textContent = T("wrb.4d2063");
        revokeBtn.addEventListener("click", () => void revoke(invite.token));
        actions.append(copyBtn, revokeBtn);

        li.append(qr, meta, actions);
        listEl.append(li);
      }
    };

    // Offener Zugang (Instanz-Option): deutlich anzeigen, mit Adresse und QR-Code ohne Token.
    let openShown = null;
    const renderOpenAccess = async () => {
      const r = await fetch(`/api/v1/nodes/${nodeId}/params/openAccess`);
      const open = r.ok && String((await r.json()).value) === "true";
      const link = `${baseUrlInput.value.trim().replace(/\/+$/, "")}/`;
      const sig = `${open} ${link}`;
      if (sig === openShown) return;
      openShown = sig;
      const box = root.querySelector("#open-access");
      box.hidden = !open;
      box.innerHTML = "";
      if (!open) return;
      const text = document.createElement("div");
      text.style.cssText = "color:var(--omp-warn,#d9a441);";
      text.textContent = T("x.openAccess");
      const address = document.createElement("div");
      address.textContent = link;
      const img = qrButton(link);
      const copy = document.createElement("button");
      copy.textContent = T("wrb.bf4a61");
      copy.addEventListener("click", async () => {
        if (!(await copyText(link, copy))) showError(T("wrb.c59219") + link);
      });
      box.append(text, address, img, copy);
    };

    const refresh = async () => {
      try {
        const [invitesRes, nodesRes, instancesRes] = await Promise.all([
          api("/invites"),
          fetch("/api/v1/nodes"),
          fetch("/api/v1/instances"),
        ]);
        if (!invitesRes.ok) {
          showError(T("wrb.3b20d8", { p0: invitesRes.status }));
          return;
        }
        if (nodesRes.ok && instancesRes.ok) {
          const nodes = await nodesRes.json();
          const instances = await instancesRes.json();
          await seedBaseUrl(nodes);
          updateRetourPicker(nodes, instances);
        }
        showError("");
        render(await invitesRes.json());
        await renderOpenAccess();
      } catch (e) {
        showError(T("wrb.d7227c") + e);
      }
    };

    const create = async () => {
      const label = newLabelInput.value.trim();
      const res = await api("/invites", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ label, ttlMinutes: Number(root.querySelector("#new-ttl").value) }),
      });
      if (!res.ok) {
        showError(T("wrb.97093f", { p0: res.status }));
        return;
      }
      const invite = await res.json();

      const retourNodeId = retourSelect.value;
      if (retourNodeId) {
        const candidate = monitorCandidates.find((c) => c.nodeId === retourNodeId);
        if (candidate) {
          try {
            const monRes = await fetch(`/api/v1/nodes/${retourNodeId}/invites`, {
              method: "POST",
              headers: { "Content-Type": "application/json" },
              body: JSON.stringify({ label: label ? T("x.retourLbl", { p0: label }) : T("wrb.7727eb") }),
            });
            if (monRes.ok) {
              const monInvite = await monRes.json();
              // Die Kamera-Seite läuft (bei HTTPS-Basis-URL) über https — der Monitor muss dann
              // ebenfalls per https erreichbar sein (sonst blockt der Browser "mixed content").
              let monitorBase = candidate.baseUrl;
              try {
                const hi = await fetch(`/api/v1/nodes/${retourNodeId}/https-info`);
                if (hi.ok) {
                  const info = await hi.json();
                  if (info && info.enabled && info.url && /^https:/i.test(baseUrlInput.value.trim())) monitorBase = info.url;
                }
              } catch (_) {
                // ältere Monitor-Node-Version ohne /https-info
              }
              addPair({
                token: invite.token,
                monitorNodeId: retourNodeId,
                monitorBase,
                monitorToken: monInvite.token,
              });
            } else {
              showError(
                T("wrb.f7c602", { p0: candidate.label, p1: monRes.status })
              );
            }
          } catch (e) {
            showError(T("wrb.a0fe28") + e + T("wrb.d7c468"));
          }
        }
      }

      // Intercom: Gast-Zugang ausstellen (Rolle guest.create) und die Sprechstelle an den Link hängen.
      const icIds = intercom ? [...icChannels.selectedOptions].map((o) => Number(o.value)) : [];
      if (intercom && icIds.length > 0) {
        try {
          const gr = await icCall("guest.create", {}, {
            name: label || "Kamera",
            ttl_minutes: 12 * 60,
            routes: icIds.map((ch) => ({ ch, talk: true, listen: true })),
          });
          if (gr.ok) {
            const guest = await gr.json();
            let pair = findPair(invite.token);
            if (!pair) pair = { token: invite.token };
            else removePair(invite.token);
            addPair({ ...pair, icService: intercom.name, icGuestId: guest.id, icUrl: guest.url });
          } else {
            showError(T("x.icFail", { p0: gr.status }));
          }
        } catch (e) {
          showError(T("x.icFail", { p0: String(e) }));
        }
      }

      newLabelInput.value = "";
      await refresh();
    };

    // Bugliste 2026-09-25 #1 ("bei 'widerrufen' muss (optional durch
    // Abfrage) die bestehende Verbindung getrennt werden können"): Widerruf
    // selbst bleibt ein Klick ohne Rückfrage (jederzeit reversibel — eine
    // neue Einladung ist sofort wieder angelegt), NUR das zusätzliche,
    // schwerer rückgängig zu machende Trennen einer eventuell aktiven
    // Verbindung wird per `window.confirm()` erfragt — gleiches Muster wie
    // `nodes/omp-audio-mixer`/`omp-mxf-player`/`omp-playout-automation`s
    // eigenständige UI-Bundles (kein `ui/kit`-Zugriff hier, s. `omp-video-
    // mixer-me/ui/bundle.js`s `openModal`-Kommentar dazu). Server-seitig
    // (`invite::route`) ist `disconnect=true` ohnehin ein No-Op, falls der
    // Token gar nicht (mehr) zur aktiven Sitzung gehört.
    const revoke = async (token) => {
      // „Trennen“ = Verbindung sofort beenden; Abbrechen/Esc = nur den Token widerrufen (wie bisher „Abbrechen“).
      const alsoDisconnect = await confirmDialog(T("wrb.e78478"), T("x.disconnect"));
      const disconnectQuery = alsoDisconnect ? "&disconnect=true" : "";
      const res = await api(`/invites?token=${encodeURIComponent(token)}${disconnectQuery}`, { method: "DELETE" });
      if (!res.ok) {
        showError(T("wrb.af58b1", { p0: res.status }));
        return;
      }
      const pair = findPair(token);
      if (pair && pair.icGuestId && intercom) {
        try {
          await icCall("guest.revoke", { id: pair.icGuestId });
        } catch {
          // Best effort: ein verwaister Gast-Zugang läuft nach 12 Stunden von selbst ab.
        }
      }
      if (pair) {
        try {
          if (pair.monitorNodeId) await fetch(
            `/api/v1/nodes/${pair.monitorNodeId}/invites?token=${encodeURIComponent(pair.monitorToken)}${disconnectQuery}`,
            { method: "DELETE" }
          );
        } catch {
          // Best effort — eine verwaiste Retour-Einladung auf der
          // Monitor-Instanz ist kein Grund, den Widerruf der
          // Kamera-Seite zu blockieren (sie läuft ohnehin nur bis zum
          // nächsten Node-Neustart, s. invite.rs-Moduldoku).
        }
        removePair(token);
      }
      await refresh();
    };

    root.querySelector("#add").addEventListener("click", () => void create());
    newLabelInput.addEventListener("keydown", (ev) => {
      if (ev.key === "Enter") void create();
    });
    // Ein geänderter Basiswert wirkt sich auf JEDEN QR-Code/Link aus
    // (die URL wird erst beim Rendern zusammengesetzt) — einfach neu
    // rendern, kein erneuter Server-Roundtrip nötig.
    baseUrlInput.addEventListener("input", () => {
      baseUrlSeeded = true; // Bediener hat selbst eingegriffen, nicht mehr überschreiben.
      refresh();
    });

    refresh();
    const poll = setInterval(refresh, 5000);
    this._cleanup = () => clearInterval(poll);
  }

  disconnectedCallback() {
    if (this._cleanup) this._cleanup();
  }
}

if (!customElements.get("omp-webrtc-gateway-panel")) {
  customElements.define("omp-webrtc-gateway-panel", OmpWebrtcGatewayPanel);
}

// Bestätigung/Texteingabe über die Kit-Elemente <omp-confirm>/<omp-prompt> der Shell (nie window.confirm/prompt/alert).
// Ohne die Elemente (Bundle außerhalb der Shell): ablehnen bzw. abbrechen.
function confirmDialog(message, confirmLabel) {
  return new Promise((resolve) => {
    if (!customElements.get("omp-confirm")) return resolve(false);
    const el = document.createElement("omp-confirm");
    el.textContent = message;
    if (confirmLabel) el.setAttribute("confirm-label", confirmLabel);
    el.addEventListener("resolve", (ev) => { resolve(ev.detail); el.remove(); }, { once: true });
    document.body.appendChild(el);
  });
}
function promptDialog(message, initial) {
  return new Promise((resolve) => {
    if (!customElements.get("omp-prompt")) return resolve(null);
    const el = document.createElement("omp-prompt");
    el.textContent = message;
    if (initial) el.setAttribute("value", initial);
    el.addEventListener("resolve", (ev) => { resolve(ev.detail); el.remove(); }, { once: true });
    document.body.appendChild(el);
  });
}
