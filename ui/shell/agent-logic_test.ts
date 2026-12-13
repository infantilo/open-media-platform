import { assertEquals } from "jsr:@std/assert@1";
import { type AgentAccess, type AgentAction, describeAction, expiringSoon, playlistRows, visibleText, waitingCount } from "./agent-logic.ts";

const action = (over: Partial<AgentAction>): AgentAction => ({
  id: "act-1", username: "a", accessId: "x", nodeId: "n", nodeLabel: "L", kind: "param", name: "gain", unit: "dB",
  canonical: '{"access":"x","nodeId":"n","kind":"param","name":"gain","value":-6}', hash: "h", class: "onair", reason: "",
  oldValue: 3, status: "wartet", createdAt: "2026-12-13T10:00:00Z", expiresAt: "2026-12-13T10:10:00Z", canApprove: true, ...over,
});

Deno.test("Steuer- und Richtungszeichen werden sichtbar", () => {
  assertEquals(visibleText("a\u202eb\nc\u200b"), "a⟨U+202E⟩b⟨U+000A⟩c⟨U+200B⟩");
});

Deno.test("Anzeige kommt aus der kanonischen Anfrage, nicht aus den Nebenfeldern", () => {
  const d = describeAction(action({ name: "harmlos" }))!;
  assertEquals([d.name, d.before, d.after], ["gain", "3 dB", "-6 dB"]);
  assertEquals(describeAction(action({ canonical: "kaputt" })), null);
  const m = describeAction(action({ canonical: '{"nodeId":"n","kind":"method","name":"reset","args":{"t":"x\u202e"}}' }))!;
  assertEquals(m.after, '{"t":"x⟨U+202E⟩"}');
});

Deno.test("Zähler und Ablaufwarnung", () => {
  const now = Date.parse("2026-12-13T10:05:00Z");
  assertEquals(waitingCount([action({}), action({ canApprove: false }), action({ expiresAt: "2026-12-13T10:00:00Z" })], now), 1);
  const acc = (expiresAt: string | undefined, status: AgentAccess["status"] = "active") => ({ expiresAt, status } as AgentAccess);
  assertEquals(expiringSoon([acc("2026-12-13T12:00:00Z"), acc("2026-12-20T12:00:00Z"), acc(undefined), acc("2026-12-13T11:00:00Z", "revoked")], 24, now).length, 1);
});

Deno.test("Playlisten-Vorschau", () => {
  assertEquals(playlistRows({ items: [{ meta: { label: "Halt", media: { kind: "hold" } } }] }), ["1. Halt — 0:00 (hold)"]);
  assertEquals(playlistRows(null), []);
});
