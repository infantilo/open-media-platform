import { assertEquals } from "jsr:@std/assert@1";
import { guardNodeFetch, PER_NODE } from "./node-fetch-guard.ts";

function hanging() {
  const open: { url: string; answer: () => void }[] = [];
  const inner = (input: RequestInfo | URL) =>
    new Promise<Response>((resolve) => open.push({ url: String(input), answer: () => resolve(new Response('{"value":1}')) }));
  return { open, fetch: guardNodeFetch(inner) };
}
const tick = () => new Promise((r) => setTimeout(r, 0));

Deno.test("hängender Node: je Node höchstens PER_NODE offen, gleiche Abfrage nur einmal", async () => {
  const h = hanging();
  const all: Promise<Response>[] = [];
  for (let round = 0; round < 50; round++) for (let p = 0; p < 40; p++) all.push(h.fetch(`/api/v1/nodes/a/params/p${p}`));
  await tick();
  assertEquals(h.open.length, PER_NODE);
  h.fetch("/api/v1/nodes/b/params/x");
  h.fetch("/api/v1/workflows");
  await tick();
  assertEquals(h.open.length, PER_NODE + 2); // andere Nodes und Pfade warten nicht
  // Antworten: es folgen genau die 40 verschiedenen Abfragen, jeder Aufrufer bekommt seinen eigenen Rumpf
  for (let i = 0; i < h.open.length; i++) {
    h.open[i].answer();
    await tick();
  }
  assertEquals(h.open.length, 40 + 2);
  const bodies = await Promise.all(all.map((r) => r.then((x) => x.json())));
  assertEquals(bodies.length, 2000);
});

Deno.test("nach einem Schreibzugriff nie eine ältere Antwort", async () => {
  const h = hanging();
  h.fetch("/api/v1/nodes/a/params/mode");
  h.fetch("/api/v1/nodes/a/params/mode", { method: "PATCH" });
  h.fetch("/api/v1/nodes/a/params/mode");
  await tick();
  assertEquals(h.open.length, 3);
});
