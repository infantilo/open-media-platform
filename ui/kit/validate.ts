// Eingabeprüfung für alle Felder der Oberfläche (UMSETZUNG Kap. 126).
//
// Ein Feld bekommt seine Regel als Attribut (`setRule(input, "url:rtmp,rtmps")`), dazu gelten die Grenzen des Browsers
// (type/min/max/required/pattern, unvollständiges Datum). `installValidation()` hört je Dokument und Shadow-Root in der
// Capture-Phase mit: ein ungültiger Wert wird rot markiert, begründet und erreicht die `change`-Handler der Ansichten
// nicht. Speichern-Knöpfe prüfen ihren Bereich zusätzlich mit `validateAll()`, weil sie die Werte selbst lesen.
import { t } from "../shell/i18n.ts";

export type Field = HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement;

export interface Problem {
  /** Schlüssel unter `val.*` in de.ts/en.ts. */
  key: string;
  params?: Record<string, string | number>;
}

const problem = (key: string, params?: Record<string, string | number>): Problem => ({ key, params });

// --- reine Regeln ---------------------------------------------------------------------------------------------------

export function isHost(h: string): boolean {
  if (h.startsWith("[") && h.endsWith("]")) return isIPv6(h.slice(1, -1));
  if (!h || h.length > 253) return false;
  if (/^[\d.]+$/.test(h)) return isIPv4(h);
  return h.replace(/\.$/, "").split(".").every((l) => /^[A-Za-z0-9_]([A-Za-z0-9_-]{0,61}[A-Za-z0-9_])?$/.test(l));
}

export function isIPv4(s: string): boolean {
  const parts = s.split(".");
  return parts.length === 4 && parts.every((p) => /^\d{1,3}$/.test(p) && Number(p) <= 255);
}

export function isIPv6(s: string): boolean {
  if (!/^[0-9A-Fa-f:.%]+$/.test(s.split("%")[0] ?? "") || !s.includes(":")) return false;
  try {
    new URL(`http://[${s.split("%")[0]}]/`);
    return true;
  } catch {
    return false;
  }
}

export function isPort(p: string): boolean {
  return /^\d{1,5}$/.test(p) && Number(p) >= 1 && Number(p) <= 65535;
}

/** `host:port`; mit `emptyHost` auch `:port` (Listener). */
export function isHostPort(s: string, emptyHost = false): boolean {
  const i = s.lastIndexOf(":");
  if (i < 0 || !isPort(s.slice(i + 1))) return false;
  const h = s.slice(0, i);
  return h === "" ? emptyHost : isHost(h);
}

export function isUrl(u: string, schemes: string[]): boolean {
  if (/\s/.test(u)) return false;
  const m = /^([A-Za-z][A-Za-z0-9+.-]*):\/\/([^/?#]*)/.exec(u);
  if (!m || (schemes.length && !schemes.includes(m[1].toLowerCase()))) return false;
  const hostport = m[2].slice(m[2].lastIndexOf("@") + 1);
  const v6 = /^(\[[^\]]*\])(?::(.*))?$/.exec(hostport);
  if (v6) return isHost(v6[1]) && (v6[2] === undefined || isPort(v6[2]));
  const parts = hostport.split(":");
  if (parts.length > 2 || (parts.length === 2 && !isPort(parts[1]))) return false;
  return isHost(parts[0]);
}

/** `HH:MM` oder `HH:MM:SS`, 24-Stunden-Zeit. */
export const isTimeOfDay = (s: string): boolean => /^([01]?\d|2[0-3]):[0-5]\d(:[0-5]\d)?$/.test(s);

/** `HH:MM:SS:FF` (`;` vor den Bildern bei Drop-Frame), Bilder 00…`fps`−1. */
export function isTimecode(s: string, fps = 60): boolean {
  const m = /^([01]\d|2[0-3]):[0-5]\d:[0-5]\d[:;](\d{2})$/.exec(s);
  return !!m && Number(m[2]) < fps;
}

/** `JJJJ-MM-TT`, nur Kalendertage, die es gibt. */
export function isDate(s: string): boolean {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(s);
  if (!m) return false;
  const d = new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3])));
  return d.getUTCMonth() === Number(m[2]) - 1 && d.getUTCDate() === Number(m[3]);
}

/** Dauer: `90`, `90s`, `5m`, `1h30m`, `MM:SS` oder `HH:MM:SS`. */
export const isDuration = (s: string): boolean =>
  /^\d+([.,]\d+)?$/.test(s) || /^(?=\d)(\d+h)?(\d+m)?(\d+(\.\d+)?s)?$/.test(s) || /^(\d+:)?[0-5]?\d:[0-5]\d([.,]\d+)?$/.test(s);

/**
 * Argumente für ffmpeg: Anführungszeichen müssen paarig sein, Klammern in Filtern aufgehen, keine Zeilenumbrüche
 * und keine Steuerzeichen. ffmpeg selbst prüft die Bedeutung erst beim Lauf.
 */
export function ffmpegProblem(s: string): Problem | null {
  // deno-lint-ignore no-control-regex
  if (/[\u0000-\u0008\u000a-\u001f]/.test(s)) return problem("val.control");
  let quote = "";
  const stack: string[] = [];
  for (let i = 0; i < s.length; i++) {
    const c = s[i];
    if (c === "\\" && quote !== "'") {
      if (i === s.length - 1) return problem("val.ffmpeg.backslash");
      i++;
    } else if (quote) {
      if (c === quote) quote = "";
    } else if (c === '"' || c === "'") quote = c;
    else if (c === "(" || c === "[") stack.push(c === "(" ? ")" : "]");
    else if ((c === ")" || c === "]") && stack.pop() !== c) return problem("val.ffmpeg.bracket");
  }
  if (quote) return problem("val.ffmpeg.quote");
  return stack.length ? problem("val.ffmpeg.bracket") : null;
}

const name0 = (rule: string): string => rule.split(":")[0];

/**
 * Wert gegen eine Regel prüfen; leer ist immer gültig (dafür `required` am Feld). Regeln:
 * `url[:schema,…]`, `host`, `hostport`, `listen` (auch `:port`), `port`, `int[:min,max]`, `number[:min,max]`,
 * `time`, `timecode[:fps]`, `date`, `duration`, `json`, `regex`, `ffmpeg`, `color`, `path`, `ident`.
 */
export function check(rule: string, raw: string): Problem | null {
  const value = raw.trim();
  if (value === "") return null;
  // Prozessschritte erlauben `${…}`-Variablen; ihr Wert steht erst beim Lauf fest.
  if (value.includes("${") && name0(rule) !== "ffmpeg") return /\$\{[^{}]*(\}|$)/g.test(value) && value.replace(/\$\{[^{}]+\}/g, "").includes("${") ? problem("val.template") : null;
  const colon = rule.indexOf(":");
  const name = colon < 0 ? rule : rule.slice(0, colon);
  const args = colon < 0 ? [] : rule.slice(colon + 1).split(",");
  const unless = (ok: boolean, key: string, params?: Record<string, string | number>) => (ok ? null : problem(key, params));
  switch (name) {
    case "url":
      return unless(isUrl(value, args), args.length ? "val.urlScheme" : "val.url", { schemes: args.map((s) => `${s}://`).join(", ") });
    case "srt":
      // wie `omp-contribution`: srt://host:port oder srt://:port (Listener), Parameter nach „?“
      return unless(/^srt:\/\//i.test(value) && isHostPort(value.slice(6).split("?")[0], true), "val.srt");
    case "rist":
      return unless(/^rist:\/\//i.test(value) && value.slice(7).split(",").every((s) => isHostPort(s.trim(), true) && Number(s.slice(s.lastIndexOf(":") + 1)) % 2 === 0), "val.rist");
    case "host":
      return unless(isHost(value) || isIPv6(value), "val.host");
    case "hostport":
      return unless(isHostPort(value), "val.hostport");
    case "listen":
      return unless(isHostPort(value, true), "val.hostport");
    case "port":
      return unless(isPort(value), "val.port");
    case "int":
    case "number": {
      const n = Number(value.replace(",", "."));
      if (!Number.isFinite(n) || (name === "int" && !Number.isInteger(n))) return problem(name === "int" ? "val.int" : "val.number");
      const min = args[0] ? Number(args[0]) : -Infinity;
      const max = args[1] ? Number(args[1]) : Infinity;
      return unless(n >= min && n <= max, "val.range", { min: args[0] || "−∞", max: args[1] || "∞" });
    }
    case "time":
      return unless(isTimeOfDay(value), "val.time");
    case "timecode":
      return unless(isTimecode(value, args[0] ? Number(args[0]) : undefined), "val.timecode");
    case "date":
      return unless(isDate(value), "val.date");
    case "hmm": {
      const m = /^(\d{1,3}):([0-5]?\d)(?::([0-5]?\d))?$/.exec(value);
      return unless(!!m && Number(m[1]) * 3600 + Number(m[2]) * 60 + Number(m[3] ?? 0) > 0, "val.hmm");
    }
    case "duration":
      return unless(isDuration(value), "val.duration");
    case "json":
      try {
        JSON.parse(value);
        return null;
      } catch {
        return problem("val.json");
      }
    case "regex":
      try {
        new RegExp(value);
        return null;
      } catch {
        return problem("val.regex");
      }
    case "ffmpeg":
      return ffmpegProblem(value);
    case "color":
      return unless(/^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$/.test(value), "val.color");
    case "path":
      // deno-lint-ignore no-control-regex
      return unless(!/[\u0000-\u001f]/.test(value) && !value.split("/").includes(".."), "val.path");
    case "emails":
      return unless(value.split(/[,;]/).map((s) => s.trim()).filter(Boolean).every((s) => /^([^<>]*<)?[^@\s<>]+@[^@\s<>]+>?$/.test(s) && isHost(s.slice(s.lastIndexOf("@") + 1).replace(/>$/, ""))), "val.email");
    case "cidr": {
      const [ip = "", bits = "", more] = value.split("/");
      const max = isIPv4(ip) ? 32 : isIPv6(ip) ? 128 : -1;
      return unless(more === undefined && /^\d{1,3}$/.test(bits) && Number(bits) <= max, "val.cidr");
    }
    case "urls":
      return unless(value.split("\n").map((s) => s.trim()).filter(Boolean).every((s) => isUrl(s, args)), "val.urlScheme", { schemes: args.map((s) => `${s}://`).join(", ") });
    case "endpoint":
      return unless(value.includes("://") ? isUrl(value, ["http", "https"]) : isHost(value) || isHostPort(value), "val.hostport");
    case "filename":
      // deno-lint-ignore no-control-regex
      return unless(!/[\\/\u0000-\u001f]/.test(value) && value !== "." && value !== "..", "val.filename");
    case "abspath":
      return check("path", value) ?? unless(value.startsWith("/"), "val.abspath");
    case "rate":
      return unless(/^[1-9]\d*(\.\d+)?(\/[1-9]\d*)?$/.test(value), "val.rate");
    case "pids":
      return unless(value.split(/[,\s]+/).filter(Boolean).every((s) => /^(0x[0-9a-fA-F]{1,4}|\d{1,5})$/.test(s) && Number(s) <= 8191), "val.pids");
    case "ints":
      return unless(value.split(/[,\s]+/).filter(Boolean).every((s) => /^\d+(-\d+)?$/.test(s)), "val.ints");
    case "multicast":
      return unless(isIPv4(value) && Number(value.split(".")[0]) >= 224 && Number(value.split(".")[0]) <= 239, "val.multicast");
    case "object":
    case "array": {
      try {
        const v = JSON.parse(value);
        return unless(name === "array" ? Array.isArray(v) : !!v && typeof v === "object" && !Array.isArray(v), name === "array" ? "val.array" : "val.object");
      } catch {
        return problem("val.json");
      }
    }
    case "bool":
      return unless(value === "true" || value === "false", "val.bool");
    case "ident":
      return unless(/^[A-Za-z0-9_.-]+$/.test(value), "val.ident");
    default:
      return null;
  }
}

// --- DOM -------------------------------------------------------------------------------------------------------------

const RULE = "data-omp-rule";
const SERVER = "data-omp-rejected";

export function setRule(field: Field, rule: string): void {
  field.setAttribute(RULE, rule);
}

export function message(p: Problem): string {
  return t(p.key as Parameters<typeof t>[0], p.params);
}

/** Was an diesem Feld falsch ist (Meldung in der Sprache der Oberfläche), sonst `null`. */
export function fieldError(field: Field): string | null {
  const v = field.validity;
  if (v) {
    if (v.badInput) return message(problem("val.incomplete"));
    if (v.rangeUnderflow) return message(problem("val.min", { min: (field as HTMLInputElement).min }));
    if (v.rangeOverflow) return message(problem("val.max", { max: (field as HTMLInputElement).max }));
    if (v.valueMissing) return message(problem("val.required"));
    if (v.typeMismatch) return message(problem((field as HTMLInputElement).type === "email" ? "val.email" : "val.url"));
    if (v.patternMismatch) return field.title || message(problem("val.format"));
  }
  const rule = field.getAttribute(RULE);
  const p = rule ? check(rule, field.value) : null;
  return p ? message(p) : null;
}

let bubble: HTMLElement | null = null;
let bubbleFor: Element | null = null;

function hideBubble(): void {
  bubble?.remove();
  bubble = bubbleFor = null;
}

// Als Popover über allem: verschiebt kein Layout und wird von keinem Panel abgeschnitten.
function showBubble(field: Field, text: string): void {
  hideBubble();
  const root = field.getRootNode() as Document | ShadowRoot;
  const host = root instanceof Document ? root.body : root;
  const el = document.createElement("div");
  el.setAttribute("role", "alert");
  el.textContent = text;
  const r = field.getBoundingClientRect();
  el.style.cssText = `position:fixed;inset:auto;margin:0;left:${Math.max(4, r.left)}px;top:${r.bottom + 2}px;max-width:320px;` +
    "padding:4px 8px;background:var(--omp-surface-raised,#172033);color:var(--omp-text,#eaf0fa);" +
    "border:1px solid var(--omp-error,#ef5350);font:12px var(--omp-font,system-ui);pointer-events:none;z-index:4000;";
  host.appendChild(el);
  if (typeof el.showPopover === "function") {
    el.popover = "manual";
    el.showPopover();
  }
  bubble = el;
  bubbleFor = field;
}

export function markInvalid(field: Field, text: string): void {
  field.setAttribute("aria-invalid", "true");
  field.dataset.ompError = text;
  showBubble(field, text);
}

export function clearInvalid(field: Field): void {
  field.removeAttribute("aria-invalid");
  field.removeAttribute(SERVER);
  delete field.dataset.ompError;
  if (bubbleFor === field) hideBubble();
}

/** Ablehnung durch den Server am Feld zeigen; bleibt stehen, bis der Wert geändert wird. */
export function markRejected(field: Field, text: string): void {
  field.setAttribute(SERVER, "");
  markInvalid(field, text);
}

/** Alle Felder eines Bereichs prüfen (vor dem Speichern). `false` = mindestens eines ist falsch; es bekommt den Fokus. */
export function validateAll(scope: ParentNode): boolean {
  let first: Field | null = null;
  let firstText = "";
  for (const f of scope.querySelectorAll<Field>("input, textarea, select")) {
    if (f.disabled || (f as HTMLInputElement).readOnly) continue;
    const text = fieldError(f);
    if (text) {
      markInvalid(f, text);
      if (!first) [first, firstText] = [f, text];
    } else if (!f.hasAttribute(SERVER)) clearInvalid(f);
  }
  if (first) {
    first.focus();
    showBubble(first, firstText);
  }
  return !first;
}

const isField = (t: EventTarget | null): t is Field => t instanceof HTMLInputElement || t instanceof HTMLTextAreaElement || t instanceof HTMLSelectElement;

function onChange(ev: Event): void {
  const f = ev.target;
  if (!isField(f)) return;
  const text = fieldError(f);
  if (text) {
    markInvalid(f, text);
    ev.stopImmediatePropagation();
  } else clearInvalid(f);
}

function onInput(ev: Event): void {
  const f = ev.target;
  // Während des Tippens nichts neu anmeckern, aber eine Markierung sofort lösen, sobald der Wert stimmt.
  if (isField(f) && f.getAttribute("aria-invalid") === "true" && !fieldError(f)) clearInvalid(f);
}

function onFocus(ev: Event): void {
  const f = ev.target;
  if (!isField(f)) return;
  if (ev.type === "focusout") {
    // Unvollständiges Datum oder „1e“ im Zahlenfeld löst kein `change` aus.
    const text = fieldError(f);
    if (text && (f.validity?.badInput || f.value !== "")) markInvalid(f, text);
    if (bubbleFor === f) hideBubble();
  } else if (f.dataset.ompError) showBubble(f, f.dataset.ompError);
}

// Speichern/Ausführen: Hauptknöpfe (und `data-omp-submit`) lösen erst aus, wenn die Felder ihres Bereichs stimmen.
// Viele Ansichten lesen die Werte beim Klick selbst, ein geblocktes `change` reicht dafür nicht.
const SUBMIT = "button.omp-btn-primary, button.mcr-btn-primary, button.primary, button[data-omp-submit], button[data-role$=save], button[data-role$=-run]";

function submitScope(button: Element): ParentNode | null {
  const explicit = button.closest("[data-omp-scope], form, .omp-modal");
  if (explicit) return explicit;
  // Sonst der nächste Vorfahr, der überhaupt Eingabefelder enthält (eine Zeile, eine Karte).
  for (let el = button.parentElement, depth = 0; el && depth < 8; el = el.parentElement, depth++) {
    if (el.querySelector("input, textarea, select")) return el;
  }
  return null;
}

function onClick(ev: Event): void {
  const button = ev.target instanceof Element ? ev.target.closest(SUBMIT) : null;
  const scope = button && submitScope(button);
  if (scope && !validateAll(scope)) {
    ev.preventDefault();
    ev.stopImmediatePropagation();
  }
}

const STYLE = '[aria-invalid="true"]{border-color:var(--omp-error,#ef5350)!important;outline:1px solid var(--omp-error,#ef5350)!important;outline-offset:-1px}';

const installed = new WeakSet<Document | ShadowRoot>();

function install(root: Document | ShadowRoot): void {
  if (installed.has(root)) return;
  installed.add(root);
  root.addEventListener("click", onClick, true);
  root.addEventListener("change", onChange, true);
  root.addEventListener("input", onInput, true);
  root.addEventListener("focusin", onFocus, true);
  root.addEventListener("focusout", onFocus, true);
  const sheet = new CSSStyleSheet();
  sheet.replaceSync(STYLE);
  root.adoptedStyleSheets = [...root.adoptedStyleSheets, sheet];
}

/** Einmal je Fenster: das Dokument und jeden danach angelegten Shadow-Root überwachen (`change` verlässt keinen Root). */
export function installValidation(): void {
  if (installed.has(document)) return;
  install(document);
  const attach = Element.prototype.attachShadow;
  Element.prototype.attachShadow = function (init: ShadowRootInit): ShadowRoot {
    const root = attach.call(this, init);
    install(root);
    return root;
  };
  addEventListener("scroll", hideBubble, true);
}
