import { assertEquals } from "jsr:@std/assert@1";
import { actionFor, addedPermissions, type Entry, filterEntries, PERMISSIONS, pick, preferredVersion, safeHref, sizeText, sortPermissions, type Version } from "./function-directory-logic.ts";
import { de } from "./i18n/de.ts";

const version = (v: string, extra: Partial<Version> = {}): Version => ({
  version: v,
  image: { repository: "ghcr.io/x/y", tag: v, digest: "sha256:0", arch: ["amd64"] },
  omp: { minVersion: "0.14.0" },
  run: { contract: "nmos" },
  imageRef: "",
  permissions: ["data-volume", "mxl-write"],
  fingerprint: v,
  ...extra,
});
const entry = (extra: Partial<Entry> = {}): Entry => ({
  sourceId: "s",
  id: "fn",
  name: "Function",
  summary: { en: "Colour correction", de: "Farbkorrektur" },
  author: { name: "A", url: "https://a.example" },
  project: { name: "P", url: "https://p.example" },
  licenses: { function: "MIT", image: "MIT", licenseUrl: "https://a.example", confirmedByAuthor: true },
  capabilities: ["processor"],
  versions: [version("2"), version("1")],
  installed: [],
  ...extra,
});

Deno.test("Aktion und gezeigte Version", () => {
  assertEquals(actionFor(entry()), "import");
  assertEquals(preferredVersion(entry()).version, "2");
  const withdrawn = entry({ versions: [version("2", { blocked: "withdrawn" }), version("1")] });
  assertEquals([actionFor(withdrawn), preferredVersion(withdrawn).version], ["import", "1"]);
  const upd = entry({ installed: [{ version: "1", origin: "same", permissions: ["data-volume"] }], update: "2" });
  assertEquals([actionFor(upd), preferredVersion(upd).version], ["update", "2"]);
  assertEquals(addedPermissions(upd, upd.versions[0]), ["mxl-write"]);
  const current = entry({ installed: [{ version: "2", origin: "same" }, { version: "1", origin: "same", superseded: true }] });
  assertEquals([actionFor(current), preferredVersion(current).version], ["details", "2"]);
});

Deno.test("Suche über Texte beider Sprachen, Einordnung und Zustand", () => {
  const list = [entry(), entry({ id: "b", name: "Gateway", capabilities: ["gateway"], installed: [{ version: "1", origin: "same" }], update: "2" })];
  const f = (o: object) => filterEntries(list, { query: "", capability: "", show: "all", ...o }).map((e) => e.id);
  assertEquals(f({ query: "FARB fn" }), ["fn"]);
  assertEquals(f({ capability: "gateway" }), ["b"]);
  assertEquals(f({ show: "updates" }), ["b"]);
  assertEquals(f({ query: "nichts" }), []);
});

Deno.test("Nur https wird verlinkt", () => {
  for (const bad of ["javascript:alert(1)", "http://x.example", "data:text/html,x", "https://u:p@x.example", "", undefined]) assertEquals(safeHref(bad), null);
  assertEquals(safeHref("https://x.example/a"), "https://x.example/a");
});

Deno.test("Rechte: Reihenfolge, unbekannte zuerst, jedes hat einen Text", () => {
  assertEquals(sortPermissions(["extra-port", "host-network", "neu", "mxl-write"]), ["neu", "mxl-write", "host-network", "extra-port"]);
  for (const p of PERMISSIONS) assertEquals(`fdir.perm.${p}` in de, true, p);
});

Deno.test("Sprachwahl und Größe", () => {
  assertEquals(pick({ en: "x", de: "y" }, "de"), "y");
  assertEquals(pick({ en: "x" }, "de"), "x");
  assertEquals([sizeText(34521415), sizeText(1.25e9), sizeText(undefined)], ["35 MB", "1.3 GB", ""]);
});
