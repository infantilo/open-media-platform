import { buildEventSlots, choiceOf } from "./event-slots-logic.ts";

Deno.test("buildEventSlots: nur gesetzte Funktionen, mit Arten", () => {
  const s = buildEventSlots({ normalizer: "omp-x", converter: "", splitter: " omp-split " });
  if (Object.keys(s).join() !== "normalizer,splitter") throw new Error(JSON.stringify(s));
  if (!s.normalizer?.video || !s.normalizer?.audio || s.splitter?.nodeType !== "omp-split" || s.splitter.video) throw new Error(JSON.stringify(s));
  if (Object.keys(buildEventSlots({})).length !== 0) throw new Error("leer");
});

Deno.test("choiceOf: Rundlauf", () => {
  const c = choiceOf(buildEventSlots({ avdelay: "omp-avdelay" }));
  if (c.avdelay !== "omp-avdelay" || Object.keys(c).length !== 1) throw new Error(JSON.stringify(c));
  if (Object.keys(choiceOf(null)).length !== 0) throw new Error("null");
});
