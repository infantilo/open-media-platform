// Gemeinsame Bausteine der KI-Zugang-Oberflächen (Dialog in der Kopfzeile und Administration).
import { confirmDialog } from "../kit/omp-confirm.ts";
import { showToast } from "../kit/omp-toast.ts";
import { apiFetch } from "./connection.ts";
import { type I18nKey, t } from "./i18n.ts";
import { type AgentAccess, visibleText } from "./agent-logic.ts";

export const DIM = "color:var(--omp-text-dim);font-size:var(--omp-font-size-xs);";
export const CARD = "border:1px solid var(--omp-border);border-radius:8px;padding:10px 12px;margin-bottom:8px;background:var(--omp-surface-raised);";

export function el<K extends keyof HTMLElementTagNameMap>(tag: K, css = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (css) e.style.cssText = css;
  if (text) e.textContent = text;
  return e;
}

export function button(label: string, onClick: () => unknown, cls = "omp-btn"): HTMLButtonElement {
  const b = el("button", "", label);
  b.type = "button";
  b.className = cls;
  b.addEventListener("click", () => void onClick());
  return b;
}

export async function getJSON<T>(url: string): Promise<T | null> {
  try {
    const res = await apiFetch(url);
    return res.ok ? (await res.json()) as T : null;
  } catch {
    return null;
  }
}

/** Sendet eine Änderung; meldet Fehler als Hinweis und liefert die Antwort nur bei Erfolg. */
export async function send(method: string, url: string, body?: unknown): Promise<Response | null> {
  try {
    const res = await apiFetch(url, { method, headers: { "Content-Type": "application/json" }, body: body === undefined ? undefined : JSON.stringify(body) });
    if (res.ok) return res;
    showToast(t("agent.failed", { p0: (await res.text()).trim() || String(res.status) }));
  } catch (err) {
    showToast(t("agent.failed", { p0: String(err) }));
  }
  return null;
}

export const when = (iso?: string) => (iso ? new Date(iso).toLocaleString() : "—");

export function accessCard(a: AgentAccess, soon: boolean, revokeUrl: string, after: () => unknown): HTMLElement {
  const card = el("div", CARD + (soon ? "border-color:var(--omp-warn,#d9a441);" : ""));
  card.setAttribute("data-role", "agent-access");
  const limit = [...(a.scope.workflows ?? []), ...(a.scope.nodes ?? [])].length;
  const head = el("div", "display:flex;justify-content:space-between;gap:8px;align-items:center;");
  head.append(
    el("b", "overflow-wrap:anywhere;", `${visibleText(a.note || a.id)} — ${t(`agent.stage.${a.stage}` as I18nKey)}`),
    button(t("agent.revoke"), async () => {
      if (!(await confirmDialog(t("agent.revokeAsk"), { confirmLabel: t("agent.revoke") }))) return;
      if (await send("DELETE", revokeUrl)) await after();
    }),
  );
  card.append(
    head,
    el("div", DIM, `${a.id} · ${a.username} · ${a.expiresAt ? t("agent.until", { p0: when(a.expiresAt) }) : t("agent.unlimited")}${soon ? " ⚠" : ""}`),
    el("div", DIM, `${t("agent.used", { p0: a.useCount, p1: when(a.lastUsedAt) })}${a.lastUsedIp ? ` · ${a.lastUsedIp}` : ""}${a.cidr ? ` · ${a.cidr}` : ""}${limit ? ` · ${t("agent.limited", { p0: limit })}` : ""}`),
  );
  return card;
}
