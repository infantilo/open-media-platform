// ui/pcm-worklet.js muss dem WORKLET_SOURCE in ui/shell/listen.ts entsprechen (die CSP verbietet blob:-Worklets, die Datei ist der Hauptweg).
import { assertEquals } from "jsr:@std/assert";

Deno.test("pcm-worklet.js == WORKLET_SOURCE", async () => {
  const ts = await Deno.readTextFile(new URL("./shell/listen.ts", import.meta.url));
  const m = ts.match(/const WORKLET_SOURCE = `\n([\s\S]*?)`;\n/);
  assertEquals(m?.[1], await Deno.readTextFile(new URL("./pcm-worklet.js", import.meta.url)));
});
