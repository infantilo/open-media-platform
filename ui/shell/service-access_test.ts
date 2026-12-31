import { assertEquals } from "jsr:@std/assert@1";
import { serviceState } from "./agent-logic.ts";

Deno.test("serviceState", () => {
  const now = Date.parse("2027-01-01T00:00:00Z");
  assertEquals(serviceState({ expiresAt: "2027-06-01T00:00:00Z" }, now), "active");
  assertEquals(serviceState({ expiresAt: "2027-01-20T00:00:00Z" }, now), "soon");
  assertEquals(serviceState({ expiresAt: "2026-12-01T00:00:00Z" }, now), "expired");
  assertEquals(serviceState({ expiresAt: "2027-06-01T00:00:00Z", revokedAt: "2027-01-01T00:00:00Z" }, now), "revoked");
});
