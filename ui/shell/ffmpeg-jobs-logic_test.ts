import { assertEquals } from "jsr:@std/assert";
import { activeJobs, byHost, type FfJob, progressText, since } from "./ffmpeg-jobs-logic.ts";

const j = (id: string, state: string, host?: string, created = "2026-12-07T10:00:00Z"): FfJob => ({ id, state, host, created, spec: { caller: "qc", tool: "ffmpeg" } });

Deno.test("aktive Jobs: laufend vor wartend, erledigte fehlen", () => {
  const out = activeJobs([j("a", "done"), j("b", "queued"), j("c", "running", "local", "2026-12-07T10:00:05Z"), j("d", "running", "h1")]);
  assertEquals(out.map((x) => x.id), ["d", "c", "b"]);
});

Deno.test("je Host: nur laufende, Orchestrator-Rechner zuerst, Beschriftung aus der Hostliste", () => {
  const g = byHost([j("a", "running", "h1"), j("b", "running", "local"), j("c", "queued"), j("d", "running", "h1")], [{ ID: "h1", Label: "Regie A" }]);
  assertEquals(g.map((x) => [x.host, x.label, x.jobs.length]), [["local", "local", 1], ["h1", "Regie A", 2]]);
});

Deno.test("Laufzeit und Fortschritt", () => {
  const now = new Date("2026-12-07T10:03:05Z").getTime();
  assertEquals(since({ ...j("a", "running"), started: "2026-12-07T10:00:00Z" }, now), "3:05 min");
  assertEquals(since(j("a", "queued", undefined, "2026-12-07T10:03:00Z"), now), "5 s");
  assertEquals(progressText("out_time=00:01:02.500000"), "00:01:02");
  assertEquals(progressText("frame=  10 fps=0.0 q=28.0 size= 0kB time=00:00:04.00 bitrate"), "00:00:04");
  assertEquals(progressText("progress=continue"), "");
  assertEquals(progressText("frame=613", "Frame"), "Frame 613");
});
