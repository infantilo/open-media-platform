import { assertEquals } from "jsr:@std/assert@1";
import { fileId, rt60Bands, rt60Regions } from "./logic.ts";

Deno.test("drei Regler werden zu acht Bändern und zurück", () => {
  const bands = rt60Bands(2, 1.5, 0.8);
  assertEquals(bands.length, 8);
  assertEquals(rt60Regions(bands), [2, 1.5, 0.8]);
});

Deno.test("Datei-ID enthält keine Pfadzeichen", () => {
  assertEquals(fileId("Kirche Nörd (2).WAV"), "kirche-noerd-2");
  assertEquals(fileId("../.."), "ir");
});
