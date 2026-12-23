import { assert, assertEquals } from "jsr:@std/assert@1";
import { check, isDate, isHost, isHostPort, isTimecode, isTimeOfDay, isUrl } from "./validate.ts";

Deno.test("Adressen: der Tippfehler aus Issue #37 fällt auf", () => {
  assert(!isHostPort(":194.1.2.3:10340", true));
  assert(isHostPort(":9000", true) && !isHostPort(":9000"));
  assert(isUrl("srt://194.1.2.3:10340", ["srt"]));
  for (const bad of ["srt://:194.1.2.3:10340", "srt//h:1", "srt://h:70000", "http://h:1", "srt://194.1.2:1"]) {
    assert(!isUrl(bad, ["srt"]), bad);
  }
  assert(isUrl("http://[::1]:8000/a?b=1", ["http", "https"]));
  assert(isHost("studio-1.example.org") && !isHost("a b") && !isHost("194.1.2.300"));
});

Deno.test("Zeit, Datum, Timecode", () => {
  assert(isTimeOfDay("23:59") && isTimeOfDay("07:05:00") && !isTimeOfDay("24:00") && !isTimeOfDay("12:60"));
  assert(isDate("2028-02-29") && !isDate("2027-02-29") && !isDate("2027-13-01"));
  assert(isTimecode("10:00:00:24", 25) && !isTimecode("10:00:00:25", 25) && !isTimecode("10:00:00"));
});

Deno.test("Regeln: leer gilt, Grenzen und ffmpeg", () => {
  assertEquals(check("url:http", ""), null);
  assertEquals(check("int:1,10", "11")?.key, "val.range");
  assertEquals(check("int", "1.5")?.key, "val.int");
  assertEquals(check("number", "1,5"), null);
  assertEquals(check("json", "{"), { key: "val.json", params: undefined });
  assertEquals(check("ffmpeg", `-vf "scale=1280:-2,drawtext=text='a(b'"`), null);
  assertEquals(check("ffmpeg", `-vf "scale=1280`)?.key, "val.ffmpeg.quote");
  assertEquals(check("ffmpeg", "[0:v]scale=iw*(2:-1[v]")?.key, "val.ffmpeg.bracket");
  assertEquals(check("path", "a/../b")?.key, "val.path");
});
