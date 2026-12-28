import { assertEquals } from "jsr:@std/assert@1";
import { adminGroups, insertIndex, mainTabs, pickLabel, type ModuleInfo, workTiles, isServiceBundle, retryUrl, serviceOfBundle } from "./modules-logic.ts";

const tab = (id: string, extra: Record<string, unknown> = {}) => ({ id, placement: "main", label: { de: "Cloud", en: "Cloud EN" }, element: "x-" + id, bundle: "/b.js", ...extra });

Deno.test("mainTabs: nur gemountete Module, nur Placement main, ungültige Einträge übersprungen", () => {
  const mods: ModuleInfo[] = [
    { name: "cloud", state: "mounted", ui: [tab("cloud", { after: "hosts" }), tab("kaputt", { element: "" }), tab("admin-teil", { placement: "admin:playout" })] },
    { name: "off", state: "disabled", ui: [tab("x")] },
    { name: "bad", state: "failed", error: "x", ui: [tab("y")] },
    { name: "ohne-ui", state: "mounted" },
  ];
  const t = mainTabs(mods, "en");
  assertEquals(t.map((x) => x.id), ["mod:cloud:cloud"]);
  assertEquals(t[0].label, "Cloud EN");
  assertEquals(t[0].after, "hosts");
});

Deno.test("pickLabel: Sprache, dann Deutsch, dann ID", () => {
  assertEquals(pickLabel({ de: "A", en: "B" }, "en", "id"), "B");
  assertEquals(pickLabel({ de: "A" }, "en", "id"), "A");
  assertEquals(pickLabel({}, "en", "id"), "id");
  assertEquals(pickLabel(undefined, "de", "id"), "id");
});

Deno.test("insertIndex: hinter after, sonst vor Administration, sonst ans Ende", () => {
  const ids = ["flow", "workflows", "hosts", "instances", "admin"];
  assertEquals(insertIndex(ids, "hosts"), 3);
  assertEquals(insertIndex(ids, "gibtsnicht"), 4);
  assertEquals(insertIndex(ids, undefined), 4);
  assertEquals(insertIndex(["flow", "hosts"], undefined), 2);
});

Deno.test("adminGroups: nach Gruppe zusammengefasst, Beschriftung vom ersten Tab, nur gemountete Module", () => {
  const mods: ModuleInfo[] = [
    { name: "audio-rules", state: "mounted", ui: [tab("audio", { placement: "admin:playout", group: { de: "Playout", en: "Playout EN" }, label: { de: "Audio-Ausgabe", en: "Audio output" } })] },
    { name: "playout", state: "mounted", ui: [tab("channels", { placement: "admin:playout", label: { de: "Playout" } }), tab("main-tab")] },
    { name: "x", state: "disabled", ui: [tab("t", { placement: "admin:other" })] },
    { name: "y", state: "mounted", ui: [tab("t", { placement: "admin:" })] },
  ];
  const g = adminGroups(mods, "en");
  assertEquals(g.length, 1);
  assertEquals(g[0].id, "playout");
  assertEquals(g[0].label, "Playout EN");
  assertEquals(g[0].tabs.map((x) => x.id + "=" + x.label), ["mod:audio-rules:audio=Audio output", "mod:playout:channels=Playout"]);
});

Deno.test("workTiles: nur gemountete Module, nur Kacheln mit passendem Recht, Sprache mit Rückfall", () => {
  const tile = { id: "recordings", label: { de: "Aufnahmen", en: "Recordings" }, needs: ["ingest.*"], element: "omp-ingest-view", bundle: "/dist/modules/ingest.js" };
  const mods = [
    { name: "ingest", state: "mounted" as const, tiles: [tile] },
    { name: "off", state: "disabled" as const, tiles: [{ ...tile, id: "x" }] },
    { name: "review", state: "mounted" as const, tiles: [{ ...tile, id: "intake", label: { de: "File Eingangskontrolle" }, needs: ["review.*"] }, { ...tile, id: "kaputt", element: "" }] },
  ];
  const onlyIngest = (needs: string[]) => needs.includes("ingest.*");
  assertEquals(workTiles(mods, "en", onlyIngest).map((x) => [x.id, x.label]), [["ingest:recordings", "Recordings"]]);
  assertEquals(workTiles(mods, "en", () => true).map((x) => [x.id, x.label]), [["ingest:recordings", "Recordings"], ["review:intake", "File Eingangskontrolle"]]);
  assertEquals(workTiles(mods, "de", () => false), []);
});

Deno.test("adminGroups: Untergruppe (cluster) wird durchgereicht", () => {
  const g = adminGroups([{ name: "jobs", state: "mounted", ui: [{ id: "jobs", placement: "admin:platform", label: { de: "Jobs" }, cluster: "operations", element: "x-y", bundle: "/b.js" }] }] as never, "de");
  assertEquals(g[0].tabs[0].cluster, "operations");
});

Deno.test("Dienst-Bundles: erkannt, erneuter Versuch mit neuer Adresse", () => {
  assertEquals(isServiceBundle("/api/v1/ext/intercom/_ui/admin.js"), true);
  assertEquals(isServiceBundle("/modules/mcr.js"), false);
  assertEquals(retryUrl("/a.js", 0), "/a.js");
  assertEquals(retryUrl("/a.js", 2), "/a.js?r=2");
  assertEquals(retryUrl("/a.js?v=1", 1), "/a.js?v=1&r=1");
});

import { applySlots, dropStoppedServiceTiles, resolveTile, missingSlotTiles, type SlotInfo, type WorkTile } from "./modules-logic.ts";

const mk = (id: string, module: string, label = id): WorkTile => ({ id, module, label, element: "x", bundle: "/b.js" });
const SLOTS: SlotInfo[] = [
  { type: "intercom", kind: "service", label: { de: "Intercom", en: "Intercom" }, icon: "headset", home: { section: "tools", order: 10 }, providers: [{ kind: "service", name: "intercom", running: true }], binding: { provider: "intercom", source: "derived" } },
  { type: "mcr", kind: "service", label: { de: "Hauptkontrollraum", en: "Master control room" }, icon: "control-room", home: { section: "tools", order: 20 }, providers: [{ kind: "module", name: "mcr", running: true }], binding: { provider: "mcr", source: "derived" } },
  { type: "newscut", kind: "service", label: { de: "News Cut", en: "News Cut" }, icon: "scissors", home: { section: "tools", order: 30 }, providers: [{ kind: "module", name: "newscut", running: true }], binding: { provider: "newscut", source: "derived" } },
  { type: "normalizer", kind: "node", label: { de: "Normalizer" }, providers: [], binding: { provider: "omp-normalizer", source: "derived" } },
];

Deno.test("applySlots: Platz liefert Beschriftung und Symbol, Kachel-ID bleibt", () => {
  const out = applySlots([mk("extsvc:intercom", "extsvc", "Intercom (Dienst)"), mk("mcr:control-room", "mcr")], SLOTS, "en");
  if (out[0]!.slot !== "intercom" || out[0]!.icon !== "headset" || out[0]!.id !== "extsvc:intercom" || out[0]!.label !== "Intercom") throw new Error(JSON.stringify(out[0]));
  if (out[1]!.slot !== "mcr" || out[1]!.label !== "Master control room") throw new Error(JSON.stringify(out[1]));
});

Deno.test("applySlots: Dienst-Kacheln folgen home.order, andere Kacheln behalten ihre Stelle", () => {
  const tiles = [mk("newscut:cut", "newscut"), mk("review:qc", "review"), mk("extsvc:intercom", "extsvc"), mk("ingest:in", "ingest"), mk("mcr:control-room", "mcr")];
  const ids = applySlots(tiles, SLOTS, "de").map((x) => x.id);
  const want = ["extsvc:intercom", "review:qc", "mcr:control-room", "ingest:in", "newscut:cut"];
  if (ids.join() !== want.join()) throw new Error(ids.join());
});

Deno.test("applySlots: nicht wirksamer Anbieter und fremde Module bleiben unverändert", () => {
  const other: SlotInfo[] = [{ ...SLOTS[0]!, binding: { provider: "anderer", source: "derived" } }];
  const t = mk("extsvc:intercom", "extsvc");
  if (applySlots([t], other, "de")[0]!.slot !== undefined) throw new Error("nicht wirksam, darf nicht zugeordnet werden");
  if (applySlots([mk("review:qc", "review")], SLOTS, "de")[0]!.slot !== undefined) throw new Error("fremdes Modul");
  if (applySlots([t], [], "de")[0] !== t) throw new Error("ohne Plätze unverändert");
});

Deno.test("resolveTile: slot:<typ> und alte Kachel-ID", () => {
  const tiles = applySlots([mk("extsvc:intercom", "extsvc"), mk("review:qc", "review")], SLOTS, "de");
  if (resolveTile(tiles, "slot:intercom")?.id !== "extsvc:intercom") throw new Error("slot:");
  if (resolveTile(tiles, "extsvc:intercom")?.id !== "extsvc:intercom") throw new Error("alt");
  if (resolveTile(tiles, "slot:nope") !== undefined) throw new Error("unbekannt");
});

Deno.test("missingSlotTiles: Platzhalter für Dienst-Plätze ohne Kachel, nur mit Recht", () => {
  const slots: SlotInfo[] = [
    { type: "intercom", kind: "service", label: { de: "Intercom" }, home: { section: "tools", order: 10 }, tileNeeds: ["intercom.use"] },
    { type: "newscut", kind: "service", label: { de: "News Cut" }, home: { section: "tools", order: 30 }, tileNeeds: ["newscut.*"] },
    { type: "normalizer", kind: "node" },
  ];
  const have: WorkTile[] = [{ id: "newscut:cut", module: "newscut", label: "News Cut", element: "x", bundle: "y", slot: "newscut" }];
  const got = missingSlotTiles(have, slots, "de", (n) => n.includes("intercom.use"));
  assertEquals(got.map((x) => x.slot), ["intercom"]);
  assertEquals(got[0]!.unavailable, true);
  assertEquals(missingSlotTiles(have, slots, "de", () => false), []);
});

Deno.test("serviceOfBundle erkennt Bundles von Dienst-Nodes", () => {
  if (serviceOfBundle("/api/v1/ext/newscut/_ui/newscut.js?v=1") !== "newscut") throw new Error("Dienst nicht erkannt");
  if (serviceOfBundle("/dist/modules/slots.js") !== null) throw new Error("Modul-Bundle ist kein Dienst");
});

Deno.test("Kachel eines Dienstes mit eigener Kachel-ID belegt den Platz (kein zweiter, ausgegrauter Eintrag)", () => {
  const slots: SlotInfo[] = [
    { type: "newscut", kind: "service", label: { de: "News Cut" }, home: { section: "tools", order: 30 }, tileNeeds: ["newscut.*"], providers: [{ kind: "service", name: "newscut", running: true }], binding: { provider: "newscut", source: "derived" } },
  ];
  const tile: WorkTile = { id: "extsvc:cut", module: "extsvc", label: "News Cut", element: "omp-newscut-view", bundle: "/api/v1/ext/newscut/_ui/newscut.js" };
  const out = applySlots([tile], slots, "de");
  if (out[0]!.slot !== "newscut") throw new Error("Platz nicht erkannt");
  if (missingSlotTiles(out, slots, "de", () => true).length !== 0) throw new Error("doppelte Kachel");
});

Deno.test("dropStoppedServiceTiles: gestoppter Dienst hinterlässt nur den Platzhalter", () => {
  const slot = (providers: SlotInfo["providers"]): SlotInfo[] => [
    { type: "newscut", kind: "service", label: { de: "News Cut" }, home: { section: "tools", order: 30 }, tileNeeds: ["newscut.*"], providers },
  ];
  const tile: WorkTile = { id: "extsvc:cut", module: "extsvc", label: "News Cut", element: "x", bundle: "/api/v1/ext/newscut/_ui/newscut.js", kind: "newscut" };
  assertEquals(dropStoppedServiceTiles([tile], slot([]), () => true), []);
  assertEquals(dropStoppedServiceTiles([tile], slot([{ kind: "service", name: "newscut", running: true }]), () => true), [tile]);
  assertEquals(dropStoppedServiceTiles([tile], slot([]), () => false), [tile]);
});
