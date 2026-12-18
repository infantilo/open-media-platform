import { assertEquals } from "jsr:@std/assert@1";
import { layoutAlarms, layoutHealth, layoutOverview } from "./status-logic.ts";
import type { AlarmState } from "../../alarms.ts";

const ctx = (cols = 8, rows = 3, page = 0) => ({ cols, rows, dials: 0, page });
const al = (key: string, severity: "critical" | "warning", ack = false): AlarmState =>
  ({ key, fingerprint: `f${key}`, severity, source: "Host", title: `T${key}`, detail: "", ...(ack ? { ack: { key, fingerprint: `f${key}`, mode: "ack" as const, username: "u", createdAt: "" } } : {}) });

Deno.test("Alarme: Kopf, kritische zuerst, Druck quittiert", () => {
  const r = layoutAlarms([al("a", "warning"), al("b", "critical"), al("c", "warning", true)], ctx());
  assertEquals(r.layout.keys[0][0]?.state, "error");
  assertEquals(r.layout.keys[0][0]?.sub, "2 offen");
  assertEquals(r.actions[0][1], { t: "ackAll" });
  assertEquals(r.layout.keys[0][2]?.label, "Tb"); // kritisch vor Warnung
  assertEquals(r.actions[0][2], { t: "ack", key: "b", fingerprint: "fb" });
  assertEquals(r.actions[0][3], { t: "ack", key: "a", fingerprint: "fa" });
  assertEquals(r.layout.keys[0][4]?.dim, true); // quittiert: gedimmt, ohne Aktion
  assertEquals(r.actions[0][4], null);
});

Deno.test("Alarme: ohne Alarme ruhig, ohne Sammelaktion", () => {
  const r = layoutAlarms([], ctx());
  assertEquals(r.layout.keys[0][0]?.sub, "keine");
  assertEquals(r.actions[0][1], null);
  assertEquals(r.layout.pages, 1);
});

Deno.test("Seiten: viele Einträge → mehrere Seiten, letzte Taste bleibt frei", () => {
  const many = Array.from({ length: 40 }, (_, i) => al(String(i), "warning"));
  const p0 = layoutAlarms(many, ctx(5, 2, 0));
  assertEquals(p0.layout.pages! > 1, true);
  assertEquals(p0.layout.keys[1][4], null);
  const last = layoutAlarms(many, ctx(5, 2, p0.layout.pages! - 1));
  assertEquals(last.layout.keys[0][2] !== null, true);
});

Deno.test("Health: Kranke zuerst, Zusammenfassung, Druck setzt Zähler zurück", () => {
  const r = layoutHealth([
    { nodeId: "n1", label: "Mixer", overallStatus: "Healthy" },
    { nodeId: "n2", label: "Gateway", overallStatus: "Unhealthy" },
    { nodeId: "n3", label: "Quelle", overallStatus: "PartiallyHealthy" },
  ], ctx());
  assertEquals(r.layout.keys[0][0]?.sub, "1 gestört");
  assertEquals(r.layout.keys[0][2]?.label, "Gateway");
  assertEquals(r.layout.keys[0][2]?.state, "error");
  assertEquals(r.layout.keys[0][3]?.state, "cue");
  assertEquals(r.layout.keys[0][4]?.state, "onair");
  assertEquals(r.actions[0][2], { t: "reset", nodeId: "n2" });
  assertEquals(r.actions[0][1], { t: "resetAll" });
});

Deno.test("Übersicht: Kopf = schlechtester Zustand, Kacheln öffnen Ansichten, Probleme folgen", () => {
  const r = layoutOverview({
    alarms: [{ severity: "critical", title: "Host weg", source: "hosts" }, { severity: "warning", title: "CPU", source: "h2", ack: {} }],
    hosts: [{ label: "h1", online: false }, { label: "h2", online: true }],
    workflows: [{ name: "Show", status: "started" }],
    instances: [{ label: "mixer", crashed: true }],
    nodesBad: [], storage: [{ name: "/data", level: "warn" }], flows: { bad: 0, degraded: 1 }, selftest: "ok", mcrLive: 1,
  }, ctx(8, 4));
  assertEquals(r.layout.keys[0][0]?.label, "STÖRUNG");
  assertEquals(r.layout.keys[0][0]?.sub, "1 Alarme");
  assertEquals(r.actions[0][1], { t: "open", tab: "alarms", adminTab: undefined });
  assertEquals(r.layout.keys[0][2]?.label, "HOSTS");
  assertEquals(r.layout.keys[0][2]?.state, "error");
  assertEquals(r.actions[0][3]?.t, "open");
  // Probleme nach den 8 Kacheln: Alarm, Host offline, Instanz, Speicher
  const flat = r.layout.keys.flat().map((k) => k?.label);
  assertEquals(flat.includes("Host weg") && flat.includes("h1") && flat.includes("mixer") && flat.includes("/data"), true);
});

Deno.test("Übersicht: unbekannte Daten täuschen kein Grün vor", () => {
  const r = layoutOverview({ alarms: null, hosts: null, workflows: null, instances: null, nodesBad: null, storage: [], flows: null, selftest: null, mcrLive: null }, ctx(8, 4));
  assertEquals(r.layout.keys[0][0]?.sub, "unbekannt");
  assertEquals(r.layout.keys[0][2]?.dim, true);
});
