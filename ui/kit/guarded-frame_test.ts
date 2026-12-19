import { assertEquals } from "jsr:@std/assert@1";
import { frameProblems } from "./guarded-frame.ts";

Deno.test("Ursache einer nicht ladenden Dienstseite", () => {
  assertEquals(frameProblems("https://a:9443/panel", "http:", false), ["cert", "reach"]);
  assertEquals(frameProblems("http://a:1/panel", "http:", false), ["reach"]);
  assertEquals(frameProblems("http://a:1/panel", "https:", false), ["mixed"]);
  assertEquals(frameProblems("https://a:1/panel", "http:", true), ["csp"]);
});
