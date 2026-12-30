import { assertEquals } from "jsr:@std/assert";
import { type Partner, partnerState, spokenFingerprint } from "./logic.ts";

Deno.test("Partnerzustand", () => {
  const now = Date.parse("2026-12-30T12:00:00Z");
  const p: Partner = { id: "p", name: "P", fingerprint: "", level: "read", localConfirmed: true, remoteConfirmed: true, lastContact: "2026-12-30T11:59:50Z", offers: [] };
  assertEquals(partnerState(p, now), "active");
  assertEquals(partnerState({ ...p, remoteConfirmed: false }, now), "theirs");
  assertEquals(partnerState({ ...p, localConfirmed: false }, now), "mine");
  assertEquals(partnerState({ ...p, lastContact: "2026-12-30T11:00:00Z" }, now), "stale");
  assertEquals(partnerState({ ...p, revokedAt: "2026-12-30T11:00:00Z" }, now), "revoked");
  assertEquals(spokenFingerprint("ab12cd"), "AB12 CD");
});
