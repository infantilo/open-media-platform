// Gerät um 180° gedreht (Issue #23): Drehung, Tasten-/Dial-/Streifen-Abbildung.
import { assertEquals } from "jsr:@std/assert";
import { flippedModel, modelForPid, rotatedSize, rotationMatrix, unrotationMatrix } from "./models.ts";
import { flipEvent } from "./transport.ts";

const xlp = modelForPid(0x00c6)!; // „+ XL“: 9×4 Tasten, 6 Dials, Streifen 1200×100
const xl = modelForPid(0x006c)!;

Deno.test("flippedModel: Drehung +180°", () => {
  assertEquals(flippedModel(xl).rotation, 0);
  assertEquals(flippedModel(xlp).rotation, 270);
  assertEquals(flippedModel(modelForPid(0x0084)!).rotation, 180);
});

Deno.test("270°: Matrix und Umkehrung heben sich auf, Größe getauscht", () => {
  assertEquals(rotatedSize(270, 112, 100), [100, 112]);
  const [a, b, c, d, e, f] = rotationMatrix(270, 112, 100);
  const [ia, ib, ic, id, ie, iff] = unrotationMatrix(270, 112, 100);
  for (const [x, y] of [[0, 0], [10, 20], [111, 99]]) {
    const rx = a * x + c * y + e, ry = b * x + d * y + f;
    assertEquals([ia * rx + ic * ry + ie, ib * rx + id * ry + iff], [x, y]);
  }
});

Deno.test("flipEvent: Taste, Dial, Touch, Flick gespiegelt", () => {
  assertEquals(flipEvent(xlp, { kind: "key", index: 0, down: true }), { kind: "key", index: 35, down: true });
  assertEquals(flipEvent(xlp, { kind: "dialTurn", index: 1, delta: 3 }), { kind: "dialTurn", index: 4, delta: 3 });
  assertEquals(flipEvent(xlp, { kind: "dialPress", index: 5, down: false }), { kind: "dialPress", index: 0, down: false });
  assertEquals(flipEvent(xlp, { kind: "touch", type: "tap", x: 0, y: 0 }), { kind: "touch", type: "tap", x: 1199, y: 99 });
  assertEquals(flipEvent(xlp, { kind: "flick", x: 100, y: 10, x2: 300, y2: 10 }), { kind: "flick", x: 1099, y: 89, x2: 899, y2: 89 });
  // Zweimal angewandt = Ausgangslage
  assertEquals(flipEvent(xl, flipEvent(xl, { kind: "key", index: 7, down: true })), { kind: "key", index: 7, down: true });
});
