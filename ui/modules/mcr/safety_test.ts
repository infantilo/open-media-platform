import { assert, assertEquals } from "jsr:@std/assert@1";
import { restartsInput } from "./mcr-logic.ts";
import { withoutEdited } from "./monitor-editor.ts";

Deno.test("Neustart-Rückfrage nur bei Art, Verbindungsdaten oder Rückleitung", () => {
  const l = { kind: "srt", transport: { uri: "srt://:9000", mode: "listener" } };
  assertEquals(restartsInput(l, { kind: "srt", transport: { mode: "listener", uri: "srt://:9000" } }), false);
  assert(restartsInput(l, { kind: "srt", transport: { uri: "srt://:9001", mode: "listener" } }));
  assert(restartsInput(l, { kind: "rist", transport: l.transport }));
  const ex = { kind: "mxl", transport: { existing: { nodeId: "a" } } };
  assertEquals(restartsInput(ex, { kind: "mxl", transport: { existing: { nodeId: "b" } } }), false);
  const r = { ...l, intercom: { return: { transport: { uri: "srt://x:1" } } } };
  assert(restartsInput(r, { ...r, intercom: { return: { transport: { uri: "srt://x:2" } } } }));
  assertEquals(restartsInput(l, { ...l, intercom: { return: { transport: { uri: "srt://x:2" } } } }), false);
});

Deno.test("Speichern der Überwachung behält, was die Maske nicht zeigt", () => {
  const cfg = { profile: "strict", runbook: { "input-loss": ["Gegenstelle anrufen"] }, activation: "onAir", reactions: [] };
  assertEquals(withoutEdited(cfg, true), { runbook: cfg.runbook });
  // Leitung: Regeln und Aktivierung gehören nicht zu ihrer Maske und werden nicht angefasst.
  assertEquals(withoutEdited(cfg, false), { runbook: cfg.runbook, activation: "onAir", reactions: [] });
});
