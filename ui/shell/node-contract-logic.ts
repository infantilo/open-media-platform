// Vertragsstufe eines Nodes aus seinem Descriptor (docs/contracts/CONTRACT-NODE.md). Ohne Angabe: Basis.

export type ContractLevel = "basic" | "controlled" | "stateful";

export function contractLevel(d: { contractVersion?: string; capabilities?: string[] }): ContractLevel {
  if (!d.contractVersion || d.contractVersion.split(".")[0] !== "1") return "basic";
  const has = (c: string) => (d.capabilities ?? []).includes(c);
  if (!has("params") || !has("readiness")) return "basic";
  return has("state") ? "stateful" : "controlled";
}
