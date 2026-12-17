// Abschnitt „Intercom“ an Event und Vorlage (Kap. 114.3): welcher Sprechweg, wer, wie. Gespeichert wird erst mit „Übernehmen“.
import { apiFetch, t } from "../host.ts";
import { h, input, note, select } from "./mcr-dom.ts";
import { cleanLinks, type Link, type LinkMember, linkProblem, type LinkSet, newLinkId, type Ref, refOf } from "./intercom-links-logic.ts";
import { ROLES, roleKey } from "./members-editor.ts";

interface Option { id: Ref; name: string }

export function intercomLinksEditor(initial: LinkSet | null | undefined, lines: { id?: string; name: string }[]): { el: HTMLElement; read: () => LinkSet } {
  const set: LinkSet = structuredClone(initial ?? { links: [] });
  set.links ??= [];
  let channels: Option[] = [];
  let parties: Option[] = [];
  const box = h("div", { class: "mcr-form" });
  const status = h("div", {});
  const withId = lines.filter((l): l is { id: string; name: string } => !!l.id);

  void apiFetch("/api/v1/mcr/intercom/options").then(async (r) => {
    if (!r.ok) return;
    const d = await r.json();
    channels = d.channels ?? [];
    parties = d.parties ?? [];
    if (!d.available) status.replaceChildren(note(t("mcr.ic.unavailable"), "warn"));
    draw();
  }).catch(() => {});

  const choices = (list: Option[], current: Ref | undefined) => {
    const out = [{ value: "", label: "–" }, ...list.map((x) => ({ value: String(x.id), label: x.name }))];
    if (current !== undefined && current !== "" && !list.some((x) => String(x.id) === String(current))) out.push({ value: String(current), label: `#${current} ⚠` });
    return out;
  };
  const remove = (fn: () => void) => {
    const b = h("button", { type: "button", class: "mcr-btn mcr-btn-sm mcr-btn-quiet", "aria-label": t("mcr.chain.remove") }, "✕");
    b.addEventListener("click", () => {
      fn();
      draw();
    });
    return b;
  };
  const on = <T extends HTMLElement>(el: T, ev: string, fn: () => void) => (el.addEventListener(ev, fn), el);

  const memberRow = (l: Link, m: LinkMember, i: number) => {
    const type = select(["role", "user", "group", "party", "sender"].map((v) => ({ value: v, label: t(`mcr.ic.who.${v}`) })), m.type);
    on(type, "change", () => {
      l.members[i] = { type: type.value as LinkMember["type"], mode: m.mode, role: "lead" };
      draw();
    });
    let who: HTMLElement;
    if (m.type === "role") {
      const s = select(ROLES.map((r) => ({ value: r, label: t(roleKey(r)) })), m.role ?? "lead");
      who = on(s, "change", () => (m.role = s.value));
    } else if (m.type === "party") {
      const s = select(choices(parties, m.partyId), String(m.partyId ?? ""));
      who = on(s, "change", () => (m.partyId = refOf(s.value)));
    } else if (m.type === "sender") {
      who = h("span", { class: "mcr-hint" }, t("mcr.ic.senderHint"));
    } else {
      const n = input(m.name ?? "", { placeholder: t("mcr.members.who") });
      who = on(n, "input", () => (m.name = n.value));
    }
    const mode = select(["both", "talk", "listen"].map((v) => ({ value: v, label: t(`mcr.ic.mode.${v}`) })), m.mode ?? "both");
    on(mode, "change", () => (m.mode = mode.value as LinkMember["mode"]));
    return h("div", { class: "mcr-members-row" }, type, who, mode, remove(() => l.members.splice(i, 1)));
  };

  const linkBox = (l: Link, index: number) => {
    const c = l.channel;
    const kind = select(["event", "existing", "line"].map((v) => ({ value: v, label: t(`mcr.ic.kind.${v}`) })), c.type);
    on(kind, "change", () => {
      l.channel = { type: kind.value as typeof c.type, lineId: withId[0]?.id };
      draw();
    });
    const head: HTMLElement[] = [kind];
    const extra: HTMLElement[] = [];
    if (c.type === "event") {
      const n = input(c.name ?? "", { placeholder: t("mcr.ic.channelName"), maxlength: 40 });
      head.push(on(n, "input", () => (c.name = n.value)));
    } else if (c.type === "existing") {
      const s = select(choices(channels, c.channelId), String(c.channelId ?? ""));
      head.push(on(s, "change", () => (c.channelId = refOf(s.value))));
    } else {
      const s = select(withId.map((x) => ({ value: x.id, label: x.name })), c.lineId ?? "");
      head.push(on(s, "change", () => (c.lineId = s.value)));
      for (const key of ["lineAudio", "lineReturn"] as const) {
        const cb = h("input", { type: "checkbox" }) as HTMLInputElement;
        cb.checked = !!c[key];
        on(cb, "change", () => (c[key] = cb.checked));
        extra.push(h("label", { class: "mcr-sw" }, cb, t(`mcr.ic.${key}`)));
      }
      if (!withId.length) extra.push(note(t("mcr.ic.saveFirst"), "warn"));
    }
    head.push(remove(() => set.links.splice(index, 1)));
    const add = h("button", { type: "button", class: "mcr-btn mcr-btn-sm" }, `+ ${t("mcr.ic.addWho")}`);
    on(add, "click", () => {
      l.members.push({ type: "role", role: "lead", mode: "both" });
      draw();
    });
    // Kopfzeile eigenes Raster: Art in voller Breite, Name/Auswahl füllt den Rest, ✕ schmal.
    head[0].style.flex = "0 0 15em";
    head[1].style.flex = "1";
    return h("div", { class: "mcr-fieldset" }, h("div", { style: "display:flex;gap:8px;align-items:center" }, ...head), ...extra, ...l.members.map((m, i) => memberRow(l, m, i)), h("div", { class: "mcr-quick" }, add));
  };

  function draw() {
    const add = h("button", { type: "button", class: "mcr-btn mcr-btn-sm" }, `+ ${t("mcr.ic.add")}`);
    on(add, "click", () => {
      set.links.push({ id: newLinkId(set.links.map((l) => l.id)), channel: { type: "event", name: "" }, members: [{ type: "role", role: "lead", mode: "both" }] });
      draw();
    });
    const lead = input(set.leadMinutes ?? 0, { type: "number", min: 0, max: 1440 });
    on(lead, "input", () => (set.leadMinutes = Number(lead.value) || 0));
    box.replaceChildren(
      ...set.links.map(linkBox),
      h("div", { class: "mcr-quick" }, add),
      ...(set.links.length ? [h("label", { class: "mcr-sw" }, t("mcr.ic.lead"), lead)] : []),
    );
  }
  draw();
  return {
    el: h("div", { class: "mcr-form", "data-role": "mcr-intercom" }, note(t("mcr.ic.hint")), status, box),
    read: () => {
      const out = cleanLinks(set);
      const problem = linkProblem(out);
      if (problem) throw new Error(t(problem));
      return out;
    },
  };
}
