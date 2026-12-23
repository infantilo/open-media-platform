// Ordner für Workflows im Flow-Editor (rein, ohne DOM, testbar). Ein Ordner ist nur ein Name am Workflow; er besteht, solange
// ihm ein Workflow angehört. Im Plan erscheint er als eine Kachel mit dem zusammengefassten Zustand seiner Workflows.

import { type WorkflowLevel, workflowLevel } from "./workflow-status-logic.ts";

export interface FolderMember {
  id: string;
  name: string;
  status: string;
  missingRoles?: string[];
  folder?: string;
}

export interface FolderCounts {
  total: number;
  running: number;
  /** Gestört oder fehlgeschlagen. */
  disturbed: number;
  /** Zustand je Workflow, dringlichste zuerst (Kästchen auf der Ordner-Kachel). */
  levels: WorkflowLevel[];
  /** Workflow-Namen in derselben Reihenfolge wie `levels` (Tooltip je Kästchen). */
  names: string[];
  /** Zustandsschlüssel je Kästchen (i18n `wf.state.<key>`; bei Übergängen der echte Status). */
  states: string[];
}

export interface FolderSummary {
  status: string;
  missingRoles: string[];
  counts: FolderCounts;
}

/** Woraus die Ordner entstehen: eigener Ordnername oder (wahlweise) die Kategorie. */
export type FolderKey<T> = (w: T) => string | undefined;

const ownFolder = (w: FolderMember) => w.folder;

export function folderNames<T extends FolderMember>(workflows: readonly T[], key: FolderKey<T> = ownFolder): string[] {
  return [...new Set(workflows.flatMap((w) => key(w) || []))].sort((a, b) => a.localeCompare(b));
}

const RANK: Record<WorkflowLevel, number> = { failed: 1, disturbed: 1, running: 2, busy: 2, paused: 3, stopped: 4 };

const level = (w: FolderMember): WorkflowLevel => workflowLevel(w.status, w.missingRoles ?? []);

/** Zustand der Ordner-Kachel: der dringlichste seiner Workflows (Störung vor Lauf vor Ruhe). */
export function folderSummary(members: readonly FolderMember[]): FolderSummary {
  const levels = members.map(level);
  const has = (l: WorkflowLevel) => levels.includes(l);
  const troubled = members.filter((w) => level(w) === "disturbed").map((w) => w.name);
  const status = has("failed")
    ? "failed"
    : has("disturbed")
    ? "started"
    : has("busy")
    ? "starting"
    : has("running")
    ? "started"
    : has("paused")
    ? "paused"
    : "stopped";
  const sorted = [...members].sort((a, b) => RANK[level(a)] - RANK[level(b)] || a.name.localeCompare(b.name));
  return {
    status,
    missingRoles: status === "failed" ? [] : troubled,
    counts: {
      total: members.length,
      running: levels.filter((l) => l === "running" || l === "disturbed").length,
      disturbed: levels.filter((l) => l === "disturbed" || l === "failed").length,
      levels: sorted.map(level),
      names: sorted.map((w) => w.name),
      states: sorted.map((w) => level(w) === "busy" ? w.status : level(w)),
    },
  };
}

/**
 * Was auf einer Ebene als Workflow-Kachel erscheint: im geöffneten Ordner seine Workflows; im Root die Workflows ohne Ordner,
 * je Ordner ein Eintrag und — falls gewünscht — zusätzlich die laufenden oder gestörten aus Ordnern.
 */
export function visibleInFolder<T extends FolderMember>(
  workflows: readonly T[],
  openFolder: string | null,
  showRunning: boolean,
  key: FolderKey<T> = ownFolder,
): { workflows: T[]; folders: { name: string; members: T[] }[] } {
  if (openFolder !== null) return { workflows: workflows.filter((w) => key(w) === openFolder), folders: [] };
  const active = (w: T) => !["stopped", "paused"].includes(level(w));
  return {
    workflows: workflows.filter((w) => !key(w) || (showRunning && active(w))),
    folders: folderNames(workflows, key).map((name) => ({ name, members: workflows.filter((w) => key(w) === name) })),
  };
}

/** Sortierschlüssel fürs Raster: Ordner (0), dann gestört, laufend, pausiert, gestoppt. */
export function arrangeRank(entry: { status: string; missingRoles?: readonly string[] }, isFolder: boolean): number {
  return isFolder ? 0 : RANK[workflowLevel(entry.status, entry.missingRoles ?? [])];
}
