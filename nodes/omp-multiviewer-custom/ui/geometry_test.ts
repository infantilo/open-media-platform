// Prüft die Geometrie-Nachbildung im Editor gegen die Fälle des Rust-Codes (`geometry_fixture` in src/main.rs).
import { assertEquals } from "jsr:@std/assert@1";
import cases from "./geometry_cases.json" with { type: "json" };

Deno.test("Editor-Geometrie entspricht src/layout.rs", async () => {
  // Das Bundle ist für den Browser: nur so viel Umgebung, dass der Import durchläuft.
  Object.assign(globalThis, {
    document: { documentElement: { lang: "de" } },
    HTMLElement: class {},
    customElements: { get: () => true, define: () => {} },
  });
  const { computeGeometry } = await import("./bundle.js");
  for (const [i, c] of cases.entries()) {
    assertEquals(computeGeometry(c.layout), c.geometry, `Fall ${i}`);
  }
});
