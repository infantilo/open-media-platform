// Quellenwahl der Aufnahme mit demselben hierarchischen Picker wie im Videomischer (<omp-source-selector>: Workflow → Node,
// durchsuchbar). Die Shell registriert das Element; dieses Bundle erzeugt es nur (keine zweite Kopie).
import type { MediaType, SourceEntry } from "../../kit/source-selector-logic.ts";
import type { SourceInfo } from "./audio-plan-editor.ts";

export interface SelectorElement extends HTMLElement {
  value: string;
  entries: SourceEntry[];
  currentWorkflowId: string | null;
  emptyLabel: string;
}
interface Catalog {
  entries: SourceEntry[];
}

export interface PickTexts {
  offline: string;
  allStreams: string;
}

export interface PickOption {
  /** Schlüssel `instanceId|senderLabel` (leeres senderLabel = alle Ströme des Nodes). */
  key: string;
  /** Beschriftung, die mit dem Auftrag gespeichert wird. */
  label: string;
  entry: SourceEntry;
}

const mediaOf = (format: string): MediaType | undefined => format.includes("video") ? "video" : format.includes("audio") ? "audio" : format.includes("data") ? "data" : undefined;

/** Je Node ein Eintrag für alle Ströme; mit `perSender` bei mehr als zwei Sendern zusätzlich je Sender. */
export function pickOptions(sources: SourceInfo[], catalog: SourceEntry[], texts: PickTexts, perSender: boolean): PickOption[] {
  const workflowOf = new Map<string, SourceEntry>();
  for (const e of catalog) if (e.nodeId && e.workflowId) workflowOf.set(e.nodeId, e);
  const out: PickOption[] = [];
  for (const s of sources) {
    const wf = s.nodeId ? workflowOf.get(s.nodeId) : undefined;
    const base = { nodeId: s.nodeId || s.instanceId, nodeName: s.nodeLabel, workflowId: wf?.workflowId, workflowName: wf?.workflowName };
    const many = perSender && s.senders.length > 2;
    const off = s.online ? "" : ` (${texts.offline})`;
    const media = s.senders.map((x) => mediaOf(x.format));
    const add = (key: string, label: string, shown: string, mediaType?: MediaType) => out.push({ key, label, entry: { ...base, id: key, label: shown + off, mediaType } });
    add(`${s.instanceId}|`, s.nodeLabel, many ? `${s.nodeLabel} — ${texts.allStreams}` : s.nodeLabel, media.includes("video") ? "video" : media[0]);
    if (many) for (const sn of s.senders) add(`${s.instanceId}|${sn.label}`, `${s.nodeLabel} · ${sn.label}`, `${s.nodeLabel} · ${sn.label}`, mediaOf(sn.format));
  }
  return out;
}

/** Erzeugt den Picker; `onChange` liefert Schlüssel und zu speichernde Beschriftung. */
export function sourceSelector(
  sources: SourceInfo[],
  texts: PickTexts & { empty: string },
  current: { key: string; label: string },
  perSender: boolean,
  onChange: (key: string, label: string) => void,
): SelectorElement {
  const sel = document.createElement("omp-source-selector") as SelectorElement;
  let options: PickOption[] = [];
  const fill = (catalog: SourceEntry[]) => {
    options = pickOptions(sources, catalog, texts, perSender);
    const entries = options.map((o) => o.entry);
    // Gespeicherte Quelle, deren Node nicht (mehr) läuft: behalten und mit ihrem Namen zeigen.
    if (current.key && !options.some((o) => o.key === current.key)) entries.push({ id: current.key, label: current.label || current.key });
    sel.entries = entries;
  };
  sel.emptyLabel = texts.empty;
  sel.style.cssText = "display:block;width:100%;";
  fill([]);
  sel.value = current.key;
  sel.addEventListener("change", () => {
    current = { key: sel.value, label: options.find((o) => o.key === sel.value)?.label ?? (sel.value ? current.label : "") };
    onChange(current.key, current.label);
  });
  // Workflow-Zuordnung nachladen; ohne Antwort bleiben die Quellen unter „ohne Zuordnung“ wählbar.
  const loader = customElements.get("omp-source-selector") as unknown as { loadCatalog?: () => Promise<Catalog> } | undefined;
  void loader?.loadCatalog?.().then((c) => fill(c.entries)).catch(() => {});
  return sel;
}
