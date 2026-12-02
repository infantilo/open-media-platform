import { assertEquals } from "jsr:@std/assert";
import { hotspot, leadLayout, MAX_PICTURES, pictureIds, stageColumns, type WallEvent, wallSignature } from "./wall-logic.ts";

const ev = (id: string, level: string, state = "live"): WallEvent => ({ id, name: id, state, level, canvasW: 1280, canvasH: 720, lines: [], alarmCount: 0 });

Deno.test("Events mit Fehler oder Warnung bekommen automatisch ein Bild, ruhige nicht", () => {
  const got = pictureIds([ev("a", "ok"), ev("b", "bad"), ev("c", "warn"), ev("d", "")], new Set());
  assertEquals(got, ["b", "c"]);
});

Deno.test("angeheftete Events zählen dazu; geplante nie; höchstens MAX_PICTURES", () => {
  assertEquals(pictureIds([ev("a", "ok"), ev("p", "bad", "planned")], new Set(["a", "p"])), ["a"]);
  const many = ["1", "2", "3", "4", "5"].map((i) => ev(i, "bad"));
  assertEquals(pictureIds(many, new Set()).length, MAX_PICTURES);
});

Deno.test("Klickfläche in Prozent; ohne Maße keine", () => {
  const l = { id: "l", name: "A", level: "ok", umd: "", alarms: [], x: 640, y: 360, w: 320, h: 180 };
  assertEquals(hotspot(l, 1280, 720), { left: 50, top: 50, width: 25, height: 25 });
  assertEquals(hotspot({ ...l, w: 0 }, 1280, 720), null);
  assertEquals(hotspot(l, 0, 0), null);
});

Deno.test("Signatur ändert sich nur bei sichtbarer Änderung", () => {
  assertEquals(wallSignature([ev("a", "ok")]), wallSignature([ev("a", "ok")]));
  assertEquals(wallSignature([ev("a", "ok")]) === wallSignature([ev("a", "bad")]), false);
});

Deno.test("Hinweise werden je Alarm genau einmal gemeldet", async () => {
  const { newNotices } = await import("./wall-logic.ts");
  const a = { id: "x1", lineId: "l", lineName: "A", kind: "signal-black", severity: "critical", text: "", since: "" };
  const e = { ...ev("e1", "bad"), notices: [a] };
  const seen = new Set<string>();
  assertEquals(newNotices([e], seen).length, 1);
  seen.add("x1");
  assertEquals(newNotices([e], seen).length, 0);
  assertEquals(newNotices([ev("e2", "ok")], seen).length, 0);
});

Deno.test("diagnoses: Fehler vor Warnungen, längste Störung zuerst", async () => {
  const { diagnoses } = await import("./wall-logic.ts");
  const d = (headline: string, severity: string, since?: string) => ({ rule: "r", severity, headline, cause: "c", confidence: "probable" as const, evidence: [], steps: [], since });
  const line = (id: string, diagnosis?: ReturnType<typeof d>) => ({ id, name: id, level: "bad", umd: "", alarms: [], x: 0, y: 0, w: 0, h: 0, diagnosis });
  const e = { id: "e", name: "E", state: "live", level: "bad", canvasW: 0, canvasH: 0, alarmCount: 3, lines: [line("a", d("warn", "warning", "2026-01-01T10:00:00Z")), line("b"), line("c", d("neu", "error", "2026-01-01T10:05:00Z")), line("d", d("alt", "error", "2026-01-01T10:01:00Z"))] };
  const got = diagnoses(e).map((x) => x.d.headline).join(",");
  if (got !== "alt,neu,warn") throw new Error(got);
});


Deno.test("Bühne: so viele Spalten, dass die Bilder am größten werden", () => {
  assertEquals(stageColumns(1, 1500, 900), 1);
  assertEquals(stageColumns(2, 1500, 900), 2); // breit: nebeneinander
  assertEquals(stageColumns(2, 900, 1300), 1); // hoch: untereinander
  assertEquals(stageColumns(3, 2100, 1250), 2);
});

Deno.test("Bühne: drei Bilder breit = eines groß, sonst gleich verteilt", () => {
  assertEquals([leadLayout(3, 1500, 900), leadLayout(2, 1500, 900), leadLayout(3, 900, 1200)], [true, false, false]);
});

Deno.test("ausgeblendetes Bild bleibt weg, bis ein neuer Alarm kommt oder es schlimmer wird", async () => {
  const { hiddenState, pruneHidden } = await import("./wall-logic.ts");
  const alarm = (id: string) => ({ id: "l", name: "A", level: "warn", umd: "", alarms: [], x: 0, y: 0, w: 0, h: 0, alarmItems: [{ id, lineId: "l", lineName: "A", kind: "k", severity: "s", text: "", since: "" }] });
  const e = { ...ev("e", "warn"), lines: [alarm("1")] };
  const hidden = new Map([["e", hiddenState(e)]]);
  pruneHidden([e], hidden);
  assertEquals(pictureIds([e], new Set(), hidden), []);
  pruneHidden([{ ...e, lines: [alarm("2")] }], hidden);
  assertEquals(hidden.size, 0);
  hidden.set("e", hiddenState(e));
  pruneHidden([{ ...e, level: "bad" }], hidden);
  assertEquals(hidden.size, 0);
  hidden.set("e", hiddenState(e));
  pruneHidden([{ ...e, level: "ok", lines: [] }], hidden);
  assertEquals(hidden.size, 0);
});

Deno.test("Prüfarten bekommen Namen, unbekannte bleiben", async () => {
  const { checkLabel } = await import("./wall-logic.ts");
  const t = (k: string) => `<${k}>`;
  assertEquals(checkLabel("signal-black", t), "<mcr.check.black>");
  assertEquals(checkLabel("signalLoss", t), "<mcr.check.signalLoss>");
  assertEquals(checkLabel("input-weird", t), "input-weird");
});
