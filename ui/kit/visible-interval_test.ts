import { visibleInterval } from "./visible-interval.ts";

const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));

Deno.test("visibleInterval ruht im unsichtbaren Tab und holt danach nach", async () => {
  let hidden = true, calls = 0;
  const id = visibleInterval(() => calls++, 100, () => hidden);
  await wait(350);
  if (calls !== 0) throw new Error(`unsichtbar aufgerufen: ${calls}`);
  hidden = false;
  await wait(150);
  clearInterval(id);
  if (calls < 1) throw new Error("nach dem Zurückkommen nicht nachgeholt");
});
