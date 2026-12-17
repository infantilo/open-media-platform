// Reine Logik der Intercom-Verknüpfungen eines Events (Kap. 114.3, Datenform s. orchestrator/internal/modules/mcr/links.go).

/** Kennung bei einem Dienst: Zahl oder Text (die Plattform wertet sie nicht aus). */
export type Ref = number | string;

/** Aus einem Formularwert: rein dezimal → Zahl (wie alte Daten), sonst Text; leer → undefined. */
export function refOf(v: string): Ref | undefined {
  return v === "" ? undefined : /^(0|[1-9][0-9]*)$/.test(v) ? Number(v) : v;
}

export interface LinkMember { type: "role" | "user" | "group" | "party" | "sender"; role?: string; name?: string; partyId?: Ref; mode?: "both" | "talk" | "listen" }
export interface LinkTarget { type: "existing" | "event" | "line"; channelId?: Ref; name?: string; lineId?: string; lineAudio?: boolean; lineReturn?: boolean }
export interface Link { id: string; channel: LinkTarget; members: LinkMember[] }
export interface LinkSet { leadMinutes?: number; links: Link[] }

export function newLinkId(used: string[]): string {
  for (let n = 1;; n++) if (!used.includes(`k${n}`)) return `k${n}`;
}

/** Nur die Felder, die zur Art gehören; leere Teilnehmer fallen weg. */
export function cleanLinks(set: LinkSet): LinkSet {
  const links = set.links.map((l): Link => {
    const c = l.channel;
    const channel: LinkTarget = c.type === "existing"
      ? { type: "existing", channelId: c.channelId }
      : c.type === "event"
      ? { type: "event", name: (c.name ?? "").trim() }
      : { type: "line", lineId: c.lineId, lineAudio: !!c.lineAudio, lineReturn: !!c.lineReturn };
    const members = l.members.flatMap((m): LinkMember[] => {
      const mode = m.mode ?? "both";
      if (m.type === "role") return [{ type: "role", role: m.role, mode }];
      if (m.type === "sender") return [{ type: "sender", mode }];
      if (m.type === "party") return m.partyId ? [{ type: "party", partyId: m.partyId, mode }] : [];
      const name = (m.name ?? "").trim();
      return name ? [{ type: m.type, name, mode }] : [];
    });
    return { id: l.id, channel, members };
  });
  const lead = Math.max(0, Math.min(1440, Math.round(set.leadMinutes ?? 0) || 0));
  return lead ? { leadMinutes: lead, links } : { links };
}

/** Erster Fehler als Übersetzungsschlüssel ("" = in Ordnung). */
export function linkProblem(set: LinkSet): string {
  for (const l of set.links) {
    if (l.channel.type === "existing" && !l.channel.channelId) return "mcr.ic.err.channel";
    if (l.channel.type === "event" && !(l.channel.name ?? "").trim()) return "mcr.ic.err.name";
    if (l.channel.type === "line" && !l.channel.lineId) return "mcr.ic.err.line";
  }
  return "";
}
