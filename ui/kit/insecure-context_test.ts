import { randomId } from "./insecure-context.ts";

const V4 = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;

Deno.test("randomId: UUID v4 auch ohne crypto.randomUUID", () => {
  const original = crypto.randomUUID;
  Object.defineProperty(crypto, "randomUUID", { value: undefined, configurable: true, writable: true });
  try {
    const a = randomId();
    const b = randomId();
    if (!V4.test(a) || !V4.test(b) || a === b) throw new Error(`keine eindeutigen UUIDs: ${a} ${b}`);
  } finally {
    Object.defineProperty(crypto, "randomUUID", { value: original, configurable: true, writable: true });
  }
});

Deno.test("UI ruft randomUUID und Zwischenablage nur über insecure-context.ts auf", async () => {
  const bad: string[] = [];
  async function walk(dir: URL) {
    for await (const e of Deno.readDir(dir)) {
      if (e.name === "dist") continue;
      const url = new URL(e.name + (e.isDirectory ? "/" : ""), dir);
      if (e.isDirectory) await walk(url);
      else if (e.name.endsWith(".ts") && !e.name.endsWith("_test.ts") && e.name !== "insecure-context.ts") {
        if (/crypto\.randomUUID\(\)\s*[,;}]|clipboard\??\.writeText/.test(await Deno.readTextFile(url))) bad.push(e.name);
      }
    }
  }
  await walk(new URL("../", import.meta.url));
  if (bad.length) throw new Error(`fehlt ohne HTTPS, randomId()/copyText() verwenden: ${bad.join(", ")}`);
});
