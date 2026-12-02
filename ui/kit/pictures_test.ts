import { assertEquals } from "jsr:@std/assert";

// Fund 2026-12-02: das Aufräumen verband einen gerade abgemeldeten Strom sofort neu — die Verbindung blieb für immer offen.
Deno.test("aus dem DOM entfernte Bilder schließen ihre Verbindung endgültig", async () => {
  const sockets: { closed: boolean }[] = [];
  const g = globalThis as unknown as Record<string, unknown>;
  const saved = { WebSocket: g.WebSocket, document: g.document, location: g.location, setInterval: g.setInterval, clearInterval: g.clearInterval };
  let tick = () => {};
  g.WebSocket = class {
    static OPEN = 1;
    closed = false;
    constructor() {
      sockets.push(this);
    }
    close() {
      this.closed = true;
    }
  };
  g.document = { hidden: false };
  g.location = { protocol: "http:", host: "x" };
  g.setInterval = (fn: () => void) => ((tick = fn), 1);
  g.clearInterval = () => {};
  try {
    const { ompPictures } = await import("./pictures.ts");
    const img = { isConnected: true, removeAttribute() {}, dispatchEvent() {} } as unknown as HTMLImageElement & { isConnected: boolean };
    ompPictures.attach(img, "n1", { fps: 10 });
    ompPictures.attach(img, "n1", { fps: 10 }); // wiederholt: keine zweite Verbindung
    tick();
    assertEquals(sockets.length, 1);
    (img as { isConnected: boolean }).isConnected = false;
    tick();
    assertEquals([sockets.length, sockets[0].closed], [1, true]);
  } finally {
    Object.assign(g, saved);
  }
});
