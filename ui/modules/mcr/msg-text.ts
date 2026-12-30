// Hinweise des Servers (Schlüssel + Werte) in der Sprache der Oberfläche; unbekannte zeigen den Text des Servers.
import { t } from "../host.ts";

export interface Message { key?: string; params?: Record<string, string>; text: string }

export function msgText(m: Message, translate: (key: string, params?: Record<string, unknown>) => string = t): string {
  if (!m.key) return m.text;
  const key = `mcr.msg.${m.key}`;
  const s = translate(key, m.params);
  if (s === key) return m.text;
  return m.text.startsWith("Intercom: ") && !m.key.startsWith("ic.") ? translate("mcr.msg.prefixIntercom") + s : s;
}

/** Hinweise eines Events; ältere Antworten ohne `messages` liefern nur den Text. */
export const eventMessages = (ev: { messages?: Message[]; warnings?: string[] }): Message[] => ev.messages ?? (ev.warnings ?? []).map((text) => ({ text }));
