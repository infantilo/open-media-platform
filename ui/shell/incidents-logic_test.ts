import { assertEquals } from "jsr:@std/assert@1";
import { type Incident, splitIncidents } from "./incidents-logic.ts";

Deno.test("geschlossene Fälle nur für einen Tag", () => {
  const i = (id: number, state: Incident["state"], lastSeenAt: string) => ({ id, state, lastSeenAt }) as Incident;
  const r = splitIncidents(
    [i(1, "open", "2026-01-01T00:00:00Z"), i(2, "closed", "2026-01-02T00:00:00Z"), i(3, "closed", "2025-12-01T00:00:00Z")],
    Date.parse("2026-01-02T01:00:00Z"),
  );
  assertEquals([r.current.map((x) => x.id), r.closed.map((x) => x.id)], [[1], [2]]);
});
