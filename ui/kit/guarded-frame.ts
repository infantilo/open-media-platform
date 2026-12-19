// Eingebettete Seite eines Dienstes (eigener Port, oft selbst signiertes HTTPS): Schlägt das Laden fehl, zeigt der Browser
// nur eine leere oder „kaputte“ Fläche und verrät dem Elternfenster nicht warum. Deshalb meldet sich die eingebettete
// Seite selbst (`postMessage({omp:"frame",type:"ready"}, "*")`); bleibt das aus, erklärt eine Überlagerung die möglichen
// Ursachen. Für jede einbettbare Dienstseite verwendbar. „Trotzdem anzeigen“ deckt ältere Seiten ohne Meldung ab.

const WAIT_MS = 6000;

const TEXT = {
  de: {
    title: "Die Seite des Dienstes lädt nicht",
    csp: "Der Browser blockiert das Einbetten dieser Adresse (Sicherheitsregel der Oberfläche). Bitte dem Administrator die Adresse nennen.",
    cert: "Wahrscheinlich ist das selbst signierte Zertifikat noch nicht bestätigt: „In neuem Tab öffnen“, Warnung bestätigen, dann „Erneut versuchen“.",
    reach: "Sonst ist die Adresse von diesem Gerät aus nicht erreichbar (Firewall, anderes Netz) oder der Dienst läuft nicht.",
    mixed: "Diese Seite läuft über HTTPS, der Dienst nur über HTTP: der Browser lässt das nicht zu.",
    open: "In neuem Tab öffnen",
    retry: "Erneut versuchen",
    show: "Trotzdem anzeigen",
  },
  en: {
    title: "The service page does not load",
    csp: "The browser blocks embedding this address (security policy of the UI). Please report the address to your administrator.",
    cert: "Most likely the self-signed certificate is not accepted yet: “Open in new tab”, confirm the warning, then “Retry”.",
    reach: "Otherwise the address is not reachable from this device (firewall, other network) or the service is not running.",
    mixed: "This page uses HTTPS but the service only HTTP: the browser does not allow that.",
    open: "Open in new tab",
    retry: "Retry",
    show: "Show anyway",
  },
};

export type FrameProblem = "csp" | "mixed" | "cert" | "reach";

/** Erklärung zur Ursache, soweit sie sich aus Adresse und Browsermeldungen ableiten lässt. */
export function frameProblems(url: string, pageProtocol: string, cspBlocked: boolean): FrameProblem[] {
  if (cspBlocked) return ["csp"];
  if (url.startsWith("https:")) return ["cert", "reach"];
  return pageProtocol === "https:" ? ["mixed"] : ["reach"];
}

export function guardedFrame(url: string, opts: { title: string; allow?: string; css: string }): HTMLElement {
  const L = TEXT[(document.documentElement.lang || "de").startsWith("en") ? "en" : "de"];
  const box = document.createElement("div");
  box.style.cssText = "position:relative;";
  const frame = document.createElement("iframe");
  frame.title = opts.title;
  if (opts.allow) frame.setAttribute("allow", opts.allow);
  frame.style.cssText = opts.css;
  let ready = false;
  let cspBlocked = false;
  let overlay: HTMLElement | undefined;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const origin = new URL(url, location.href).origin;

  const dispose = () => {
    removeEventListener("message", onMessage);
    document.removeEventListener("securitypolicyviolation", onViolation);
    clearTimeout(timer);
  };
  const onMessage = (ev: MessageEvent) => {
    if (!box.isConnected) return dispose();
    if (ev.source !== frame.contentWindow || (ev.data as { omp?: string })?.omp !== "frame") return;
    ready = true;
    overlay?.remove();
  };
  const onViolation = (ev: SecurityPolicyViolationEvent) => {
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
    overlay.style.cssText =
      "position:absolute;inset:0;overflow:auto;padding:14px;background:var(--omp-surface,#0f1522);color:var(--omp-text,#eaf0fa);" +
      "border:1px solid var(--omp-error,#e57373);font:13px/1.4 var(--omp-font,system-ui,sans-serif);";
    const h = document.createElement("strong");
    h.textContent = L.title;
    // Nur Ursprung zeigen: die Adresse trägt ein Zugangstoken.
    const where = document.createElement("div");
    where.style.cssText = "margin:4px 0;opacity:.7;font-family:ui-monospace,monospace;";
    where.textContent = origin;
    const list = document.createElement("ul");
    list.style.cssText = "margin:8px 0;padding-left:18px;";
    for (const p of frameProblems(url, location.protocol, cspBlocked)) {
      const li = document.createElement("li");
      li.textContent = L[p];
      list.append(li);
    }
    const a = document.createElement("a");
    a.href = url;
    a.target = "_blank";
    a.rel = "noopener";
    a.textContent = L.open;
    a.style.cssText = "color:var(--omp-accent-cyan,#19d3f3);margin-right:14px;";
    const button = (text: string, fn: () => void) => {
      const b = document.createElement("button");
      b.type = "button";
      b.textContent = text;
      b.style.cssText = "margin-right:8px;padding:4px 10px;border:1px solid var(--omp-border,#223049);border-radius:0;background:transparent;color:inherit;cursor:pointer;";
      b.addEventListener("click", fn);
      return b;
    };
    overlay.append(h, where, list, a, button(L.retry, load), button(L.show, () => overlay?.remove()));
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
