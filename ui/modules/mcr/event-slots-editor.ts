// Abschnitt „Funktionen dieses Events“: je Funktion (Normalizer, Converter, …) einen Node-Typ aus dem Katalog wählen oder die globale
// Einstellung behalten. Gespeichert wird erst mit „Übernehmen“ des Events.
import { apiFetch, t } from "../host.ts";
import { h, note, select } from "./mcr-dom.ts";
import { buildEventSlots, choiceOf, type EventSlots, SLOT_KEYS, type SlotKey } from "./event-slots-logic.ts";

export function eventSlotsEditor(initial: EventSlots | null | undefined, level: "event" | "line" = "event"): { el: HTMLElement; read: () => EventSlots } {
  const choice = choiceOf(initial);
  const options: Partial<Record<SlotKey, string[]>> = {};
  const box = h("div", { class: "mcr-form", "data-role": "mcr-event-slots" });
  const draw = () => {
    box.replaceChildren(note(t(level === "line" ? "mcr.lnslots.hint" : "mcr.evslots.hint")));
    for (const k of SLOT_KEYS) {
      if (level === "line" && k === "multiviewer") continue; // die Wand gehört dem Event
      const names = [...(options[k] ?? [])];
      const cur = choice[k] ?? "";
      if (cur && !names.includes(cur)) names.push(cur);
      const sel = select([{ value: "", label: t(level === "line" ? "mcr.lnslots.global" : "mcr.evslots.global") }, ...names.map((n) => ({ value: n, label: n }))], cur);
      sel.addEventListener("change", () => (choice[k] = sel.value));
      box.append(h("div", { class: "mcr-chain-head" }, h("span", { style: "flex:0 0 300px" }, t(`mcr.slots.${k}` as "mcr.slots.normalizer")), sel));
    }
  };
  draw();
  void apiFetch("/api/v1/slots").then((r) => (r.ok ? r.json() : null)).then((d: { slots?: { type: string; kind: string; providers: { kind: string; name: string }[] }[] } | null) => {
    for (const s of d?.slots ?? []) {
      if (s.kind === "node" && (SLOT_KEYS as string[]).includes(s.type)) options[s.type as SlotKey] = s.providers.filter((p) => p.kind === "node-type").map((p) => p.name);
    }
    draw();
  }).catch(() => {});
  return { el: box, read: () => buildEventSlots(choice) };
}
