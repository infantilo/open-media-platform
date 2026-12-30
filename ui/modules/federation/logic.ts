export interface Partner {
  id: string;
  name: string;
  fingerprint: string;
  level: string;
  localConfirmed: boolean;
  remoteConfirmed: boolean;
  revokedAt?: string;
  lastContact?: string;
  lastError?: string;
  verdict?: string;
  clock?: string;
  canBook?: boolean;
  offers: { id: string; name: string; media: string[]; format?: string; available: boolean }[];
}

export type PartnerState = "revoked" | "mine" | "theirs" | "stale" | "active";

/** Nach drei ausgefallenen Runden (je 10 s) gilt ein Partner als nicht erreichbar. */
export function partnerState(p: Partner, now: number): PartnerState {
  if (p.revokedAt) return "revoked";
  if (!p.localConfirmed) return "mine";
  const fresh = !!p.lastContact && now - Date.parse(p.lastContact) < 35_000;
  if (!fresh) return "stale";
  return p.remoteConfirmed ? "active" : "theirs";
}

/** Fingerabdruck in Vierergruppen: so lässt er sich vorlesen. */
export const spokenFingerprint = (fp: string): string => (fp.match(/.{1,4}/g) ?? []).join(" ").toUpperCase();
