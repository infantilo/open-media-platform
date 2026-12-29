// Zeile zum jüngsten Vorgang eines Workflows (Kapitel 156): laufend mit aktuellem Schritt, sonst nur, wenn er nicht
// gelungen ist. null = nichts zu zeigen.

export interface Operation {
  kind: string;
  state: string;
  steps: { name: string; at: string }[];
  error?: string;
}

export function operationLine(
  op: Operation | undefined,
  workflowError: string | undefined,
  tr: (key: string, params?: Record<string, string>) => string,
): { text: string; failed: boolean } | null {
  if (!op || op.state === "done") return null;
  const kind = tr(`wf.op.${op.kind}`);
  const step = op.steps.at(-1)?.name ?? "";
  if (op.state === "running") return { text: tr("wf.op.running", { p0: kind, p1: step || "…" }), failed: false };
  // Steht die Ursache schon als Fehler des Workflows da, nur den Schritt nennen.
  const cause = op.error && op.error !== workflowError ? op.error : "";
  const text = tr(op.state === "failed" ? "wf.op.failed" : "wf.op.interrupted", { p0: kind, p1: step || "–" });
  return { text: cause ? `${text} ${cause}` : text, failed: true };
}
