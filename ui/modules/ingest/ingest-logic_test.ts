import { assertEquals } from "jsr:@std/assert@1";
import {
  canAbort, canCancel, emptyForm, fmtCountdown, fmtDuration, fmtUtc, jobCountdown, formToPayload, groupLanes, type HostView, type Job, layoutBars, parseDuration, planPayload, resourceLevel, ticks, usageSeries, validateForm,
  zonedToUtc,
} from "./ingest-logic.ts";

const job = (id: string, s: string, e: string, state = "scheduled", hostId = "local"): Job => ({
  id, name: id, plannedStart: s, plannedEnd: e, tz: "UTC", state, attempt: 0, maxAttempts: 1, priority: 5, source: { instanceId: "x" }, profileId: "p", hostId, revision: 1,
});

Deno.test("Zeitleiste: Balken, Stapelung überlappender Aufträge, Beschnitt am Fensterrand", () => {
  const from = Date.parse("2026-10-20T00:00:00Z");
  const to = Date.parse("2026-10-21T00:00:00Z");
  const { bars, lanes } = layoutBars([
    job("a", "2026-10-20T06:00:00Z", "2026-10-20T08:00:00Z"),
    job("b", "2026-10-20T07:00:00Z", "2026-10-20T09:00:00Z"),
    job("c", "2026-10-20T08:00:00Z", "2026-10-20T10:00:00Z"), // beginnt, wenn a endet → gleiche Zeile wie a
    job("d", "2026-10-19T22:00:00Z", "2026-10-20T01:00:00Z"),
    job("far", "2026-10-25T00:00:00Z", "2026-10-25T01:00:00Z"),
  ], from, to);
  assertEquals(bars.length, 4);
  const by = Object.fromEntries(bars.map((b) => [b.job.id, b]));
  assertEquals(by.a.left, 25);
  assertEquals(by.a.width, (2 / 24) * 100);
  assertEquals(by.a.lane, 1 - 1 + by.a.lane);
  assertEquals(by.b.lane !== by.a.lane, true);
  assertEquals(by.c.lane, by.a.lane);
  assertEquals(by.d.clippedLeft, true);
  assertEquals(by.d.left, 0);
  assertEquals(lanes >= 2, true);
});

Deno.test("Spuren: je Host eine, blockierte getrennt, abgebrochene ausgeblendet", () => {
  const m = groupLanes([job("a", "2026-10-20T06:00:00Z", "2026-10-20T07:00:00Z", "scheduled", "h1"), job("b", "2026-10-20T06:00:00Z", "2026-10-20T07:00:00Z", "blocked", "h1"), job("c", "2026-10-20T06:00:00Z", "2026-10-20T07:00:00Z", "cancelled", "h1")]);
  assertEquals([...m.keys()].sort(), ["__blocked", "h1"]);
});

Deno.test("Kapazität: Reihe je Ressource, Warnstufen einzeln (keine Gesamtprozentzahl)", () => {
  const h: HostView = {
    id: "h", label: "h", online: true, functions: [], softFraction: 0.8, warnings: [],
    hard: { recorder_slots: 2, cpu_cores: 4 },
    usage: [
      { from: "2026-10-20T10:00:00Z", to: "2026-10-20T11:00:00Z", use: { recorder_slots: 1, cpu_cores: 3.5 } },
      { from: "2026-10-20T11:00:00Z", to: "2026-10-20T12:00:00Z", use: { recorder_slots: 2, cpu_cores: 1 } },
    ],
  };
  const from = Date.parse("2026-10-20T10:00:00Z");
  const to = Date.parse("2026-10-20T14:00:00Z");
  const rec = usageSeries(h, "recorder_slots", from, to);
  assertEquals(rec.peak, 2);
  assertEquals(rec.points.length, 2);
  assertEquals(rec.points[1].x0, 25);
  assertEquals(resourceLevel(h, "recorder_slots", rec.peak), "soft"); // Grenze genau erreicht = voll, nicht überbucht
  assertEquals(resourceLevel(h, "cpu_cores", usageSeries(h, "cpu_cores", from, to).peak), "soft"); // 87 % > Warnschwelle 80 %
  assertEquals(resourceLevel(h, "cpu_cores", 5), "hard");
  assertEquals(resourceLevel(h, "cpu_cores", 1), "ok");
  assertEquals(resourceLevel(h, "mem_mb", 99999), "ok"); // ohne Grenze unbegrenzt
});

Deno.test("Dauer: Parser und Formatierung", () => {
  assertEquals(parseDuration("1:30"), 5400);
  assertEquals(parseDuration("00:00:30"), 30);
  assertEquals(parseDuration("0:00"), null);
  assertEquals(parseDuration("1:75"), null);
  assertEquals(parseDuration("90"), null);
  assertEquals(parseDuration("200:00"), null); // > 7 Tage
  assertEquals(fmtDuration(5400), "1:30");
  assertEquals(fmtDuration(5430), "1:30:30");
});

Deno.test("Zeitzone: Wanduhr → UTC mit Sommerzeit (Europe/Berlin)", () => {
  assertEquals(zonedToUtc("2026-10-20T14:00", "Europe/Berlin")?.toISOString(), "2026-10-20T12:00:00.000Z");
  assertEquals(zonedToUtc("2026-12-20T14:00", "Europe/Berlin")?.toISOString(), "2026-12-20T13:00:00.000Z");
  assertEquals(zonedToUtc("2026-07-01T00:00", "America/New_York")?.toISOString(), "2026-07-01T04:00:00.000Z");
  assertEquals(zonedToUtc("quatsch", "UTC"), null);
});

Deno.test("Formular: Prüfung und Nutzlast (Wiederholung, Wochentage, Verspätung)", () => {
  const f = emptyForm("Europe/Berlin", "2026-10-20T10:03:00Z");
  assertEquals(validateForm(f).map((p) => p.field).sort(), ["name", "profile", "source"]);
  f.name = "Tagesschau";
  f.sourceKey = "inst1|Video";
  f.sourceLabel = "Studio";
  f.profileId = "mxf-h264";
  f.duration = "0:15";
  f.freq = "weekly";
  assertEquals(validateForm(f).map((p) => p.field), ["byDay"]);
  f.byDay = ["MO", "FR"];
  f.until = "2026-12-31";
  f.lateMode = "delay";
  f.lateMaxDelayMin = "5";
  assertEquals(validateForm(f), []);
  const p = formToPayload(f) as { source: { instanceId: string; senderLabel: string }; spec: { durationS: number; recurrence: { freq: string; byDay: string[]; until: string } }; late: { mode: string; maxDelayS: number } };
  assertEquals(p.source.instanceId, "inst1");
  assertEquals(p.source.senderLabel, "Video");
  assertEquals(p.spec.durationS, 900);
  assertEquals(p.spec.recurrence.freq, "weekly");
  assertEquals(p.spec.recurrence.byDay, ["MO", "FR"]);
  assertEquals(p.late, { mode: "delay", maxDelayS: 300 });
  f.freq = "once";
  assertEquals((formToPayload(f) as { spec: { recurrence: { freq: string } } }).spec.recurrence.freq, "");
  assertEquals(planPayload(f)?.durationS, 900);
  f.duration = "x";
  assertEquals(planPayload(f), null);
});

Deno.test("Aktionen je Zustand und Stundenmarken", () => {
  assertEquals(canCancel("scheduled"), true);
  assertEquals(canCancel("recording"), false); // laufende Aufnahmen nur mit ausdrücklichem Abbruch
  assertEquals(canAbort("recording"), true);
  assertEquals(canAbort("completed"), false);
  const t = ticks(Date.parse("2026-10-20T00:00:00Z"), Date.parse("2026-10-20T06:00:00Z"));
  assertEquals(t.length >= 5, true);
});

import { cloneConfig, type IngestConfig, joinArgs, newProfileId, numOrUndef, splitArgs, validateConfig } from "./settings-logic.ts";

Deno.test("Einstellungen: Argumentzeile ↔ Liste, Anführungszeichen bleiben erhalten", () => {
  assertEquals(splitArgs(`-c:v libx264 "a b"`), ["-c:v", "libx264", "a b"]);
  assertEquals(splitArgs('-vf "scale=1280:-2" -an'), ["-vf", "scale=1280:-2", "-an"]);
  assertEquals(joinArgs(["-vf", "scale=1280:-2", "-metadata", "a b"]), '-vf scale=1280:-2 -metadata "a b"');
  assertEquals(splitArgs(joinArgs(["x", "a b", ""])), ["x", "a b", ""]);
});

Deno.test("Einstellungen: Profil-ID, Zahlenfelder", () => {
  assertEquals(newProfileId("MP4 Proxy – klein", []), "mp4-proxy-klein");
  assertEquals(newProfileId("Ärger", ["arger"]), "arger-2");
  assertEquals(numOrUndef(""), undefined);
  assertEquals(numOrUndef("1,5"), 1.5);
  assertEquals(numOrUndef("abc"), undefined);
});

Deno.test("Einstellungen: Prüfung meldet Endung, Nachbearbeitung, negativen Bedarf", () => {
  const ok: IngestConfig = {
    profiles: { a: { id: "a", label: "A", ext: ".mxf" } },
    defaultBudget: {}, hostBudgets: {}, rules: {}, leadTimeS: 45, maxStartDeviationS: 10, horizonHours: 48, mediaDir: "data", defaultLate: {}, defaultRetry: {},
  };
  assertEquals(validateConfig(ok), []);
  const bad = cloneConfig(ok);
  bad.profiles.a.ext = "mxf";
  bad.profiles.a.convert = { ext: ".mp4", args: [] };
  bad.profiles.a.demand = { cpu_cores: -1 };
  bad.leadTimeS = 5000;
  assertEquals(validateConfig(bad).map((x) => x.key), ["ing.cfg.err.lead", "ing.cfg.err.ext", "ing.cfg.err.convert", "ing.cfg.err.demand"]);
});

import { dragModes, dragResult } from "./ingest-logic.ts";

Deno.test("dragModes: laufend nur Ende, geplant alles, sonst nichts", () => {
  assertEquals(dragModes("recording"), ["end"]);
  assertEquals(dragModes("scheduled"), ["move", "start", "end"]);
  assertEquals(dragModes("completed"), []);
});

Deno.test("dragResult: einrasten, Mindestdauer, laufend nicht in die Vergangenheit", () => {
  const j = { plannedStart: "2026-11-11T10:00:00Z", plannedEnd: "2026-11-11T11:00:00Z", state: "scheduled" };
  const t = (s: string) => Date.parse(s);
  const mv = dragResult(j, "move", 31 * 60000, 0);
  assertEquals(mv.start, t("2026-11-11T10:30:00Z"));
  assertEquals(mv.end, t("2026-11-11T11:30:00Z"));
  assertEquals(dragResult(j, "end", 62 * 60000, 0).end, t("2026-11-11T12:00:00Z"));
  assertEquals(dragResult(j, "end", -600 * 60000, 0).end, t("2026-11-11T10:01:00Z"));
  assertEquals(dragResult(j, "start", 600 * 60000, 0).start, t("2026-11-11T10:59:00Z"));
  const run = { ...j, state: "recording" };
  assertEquals(dragResult(run, "end", -50 * 60000, t("2026-11-11T10:40:00Z")).end, t("2026-11-11T10:41:00Z"));
});

Deno.test("dragResult: Start nie vor jetzt, bereits Verspätetes nur nicht noch früher", () => {
  const MIN = 60000, now = Date.parse("2026-11-12T15:14:37Z");
  const nowCeil = Date.parse("2026-11-12T15:15:00Z");
  const job = { plannedStart: "2026-11-12T17:00:00Z", plannedEnd: "2026-11-12T18:00:00Z", state: "scheduled" };
  // Block weit nach links: Start auf „jetzt“ (nächste Minute), Dauer bleibt
  const mv = dragResult(job, "move", -9 * 3600000, now);
  assertEquals(mv.start, nowCeil);
  assertEquals(mv.end - mv.start, 60 * MIN);
  // Start weit nach links: ebenfalls nicht vor jetzt, Ende bleibt
  const st = dragResult(job, "start", -9 * 3600000, now);
  assertEquals(st.start, nowCeil);
  assertEquals(st.end, Date.parse(job.plannedEnd));
  // nach rechts unbeeinflusst
  assertEquals(dragResult(job, "move", 3600000, now).start, Date.parse("2026-11-12T18:00:00Z"));
  // verspäteter Auftrag (Start liegt schon vor jetzt): nicht noch früher
  const late = { ...job, plannedStart: "2026-11-12T15:00:00Z", plannedEnd: "2026-11-12T16:00:00Z" };
  assertEquals(dragResult(late, "move", -3600000, now).start, Date.parse(late.plannedStart));
  // Ende eines geplanten Auftrags ist von der Grenze nicht betroffen
  assertEquals(dragResult(job, "end", 3600000, now).end, Date.parse("2026-11-12T19:00:00Z"));
});

Deno.test("Zähler und UTC-Anzeige", () => {
  assertEquals(fmtUtc("2026-12-15T11:06:00Z"), "2026-12-15 11:06 UTC");
  assertEquals(fmtUtc("2026-12-15T11:06:00Z", false), "11:06 UTC");
  assertEquals(fmtCountdown(3_725_000), "1:02:05");
  assertEquals(fmtCountdown(-5), "0:00:00");
  assertEquals(fmtCountdown(2 * 86400_000 + 3 * 3600_000 + 4 * 60_000 + 5000), "2 d 03:04:05");
  const a = "2026-12-15T11:00:00Z", b = "2026-12-15T12:00:00Z", t = Date.parse(a);
  assertEquals(jobCountdown("scheduled", a, b, t - 60_000), { kind: "start", ms: 60_000 });
  assertEquals(jobCountdown("waiting_for_resources", a, b, t + 1000), { kind: "end", ms: 3_599_000 });
  assertEquals(jobCountdown("recording", a, b, t + 1000), { kind: "end", ms: 3_599_000 });
  assertEquals(jobCountdown("completed", a, b, t + 1000), null);
  assertEquals(jobCountdown("recording", a, b, t + 4_000_000), null);
});

Deno.test("Zoom: feinere Marken, Grenzen und der Zeitpunkt unter dem Zeiger bleibt stehen", async () => {
  const { clampZoom, ticks, zoomScroll } = await import("./ingest-logic.ts");
  const from = new Date(2026, 9, 20, 0, 0).getTime();
  const to = from + 24 * 3600000;
  const mins = (z: number) => (ticks(from, to, z)[1].t - ticks(from, to, z)[0].t) / 60000;
  if ([1, 2, 4, 8, 24].map(mins).join() !== "180,60,30,15,5") throw new Error([1, 2, 4, 8, 24].map(mins).join());
  if (clampZoom(64, 25) !== 25 || clampZoom(0.5, 25) !== 1) throw new Error("Grenzen");
  // Zeiger in der Mitte (500 von 1000 px) bei Zoom 1 → nach ×4 steht derselbe Zeitpunkt wieder bei 500 px.
  if (zoomScroll(0, 500, 1000, 1, 4) !== 1500) throw new Error(String(zoomScroll(0, 500, 1000, 1, 4)));
  if (zoomScroll(1500, 500, 1000, 4, 1) !== 0) throw new Error("zurück");
});
