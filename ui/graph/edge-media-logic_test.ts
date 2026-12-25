import { assertEquals } from "jsr:@std/assert";
import { edgeMediaLabel, edgeMediaStyle, edgeMediaTitle } from "./edge-media-logic.ts";
import { de } from "../shell/i18n/de.ts";
import { en } from "../shell/i18n/en.ts";

const STATES = ["rejected", "stalled", "no-writer", "degraded", "waiting", "unmeasured", "idle"];
const t = (dict: Record<string, string>) => (key: string, params: Record<string, string | number> = {}) =>
  Object.entries(params).reduce((s, [k, v]) => s.replace(`{${k}}`, String(v)), dict[key] ?? `?${key}`);

Deno.test("jeder Zustand hat eine eigene, auch ohne Farbe unterscheidbare Strichart je Farbe", () => {
  const seen = new Set(STATES.map((state) => JSON.stringify(edgeMediaStyle({ state }))));
  assertEquals(seen.size, STATES.length);
  assertEquals(edgeMediaStyle({ state: "flowing" }), null);
  assertEquals(edgeMediaStyle(undefined), null);
});

Deno.test("Texte in beiden Sprachen vollständig, fließend bleibt unbeschriftet", () => {
  for (const dict of [de, en] as unknown as Record<string, string>[]) {
    for (const state of [...STATES, "flowing"]) {
      for (const reason of ["layout", "no-report"]) {
        const media = { state, reason, since: "2026-12-25T13:02:11Z", rate: { nominal: 25, effective: 5 } };
        const text = edgeMediaTitle(media, t(dict), "de-DE")!;
        assertEquals(text.includes("?flow."), false, `${state}: ${text}`);
      }
    }
    assertEquals(edgeMediaLabel({ state: "flowing" }, t(dict), "de-DE"), null);
    assertEquals(edgeMediaLabel({ state: "unmeasured" }, t(dict), "de-DE"), null);
  }
  assertEquals(edgeMediaLabel({ state: "degraded", rate: { nominal: 25, effective: 5 } }, t(de as unknown as Record<string, string>), "de-DE"), "5 statt 25/s");
});
