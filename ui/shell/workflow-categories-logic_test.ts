import { assertEquals } from "jsr:@std/assert@1";
import { allCategories, planCategoryChange } from "./workflow-categories-logic.ts";

Deno.test("planCategoryChange: umbenennen, löschen, zusammenführen, neu", () => {
  const plan = planCategoryChange([
    { value: "Demo", next: "Demo" },
    { value: "demo", next: "Demo" },
    { value: "audio", next: "" },
    { value: "video", next: "Bild " },
    { value: "", next: "Radio" },
    { value: "", next: "  " },
  ]);
  assertEquals(plan.categories, ["Demo", "Bild", "Radio"]);
  assertEquals(plan.renames, { demo: "Demo", audio: "", video: "Bild" });
});

Deno.test("allCategories: vorkommende Werte ergänzen die Liste", () => {
  assertEquals(allCategories(["a", "b"], ["b", "z", undefined, "c", "z"]), ["a", "b", "c", "z"]);
});
