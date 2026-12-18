import { assertEquals } from "jsr:@std/assert@1";
import { isColorProp } from "./gfx-fields.ts";

Deno.test("Farbwähler nur bei echter Farbe (EBU „Minimal“ hat Text mit color-rrggbb)", () => {
  assertEquals(isColorProp({ type: "string", gddType: "color-rrggbb", default: "Hello World!" }, undefined), false);
  assertEquals(isColorProp({ type: "string", gddType: "color-rrggbb", default: "#ff0000" }, undefined), true);
  assertEquals(isColorProp({ type: "string", gddType: "color-rrggbb" }, undefined), true);
  assertEquals(isColorProp({ type: "string", gddType: "color-rrggbb", default: "#ff0000" }, "Text"), false);
  assertEquals(isColorProp({ type: "string" }, "#ff0000"), false);
});
