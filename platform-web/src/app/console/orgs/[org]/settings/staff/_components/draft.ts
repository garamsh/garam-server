import type { StaffGrant, StaffGrantOpens } from "@/features/orgs";
import type { ReadableTask, StaffGrantRequest } from "@/features/orgs/actions";
import { parseGrn } from "@/lib/grn";

/** A team or a project whose documents and bots are opened. */
export type Thing = {
  kind: "group" | "project";
  id: string;
  name?: string;
  opens: StaffGrantOpens[];
};

/** How long access may last, in days. */
export const DAYS = [1, 3, 7] as const;

/** What an owner is choosing, before garam is asked. */
export type Draft = {
  /** The grant it takes the place of. */
  changes?: string;
  things: Thing[];
  tasks: ReadableTask[];
  reason: string;
  /** Absent until one is chosen: no access is without an end. */
  days?: (typeof DAYS)[number];
};

export const EMPTY: Draft = { things: [], tasks: [], reason: "" };

/** What a team or a project opens where nothing else was chosen of it. */
export const OPENS: StaffGrantOpens[] = ["documents", "bots"];

/** `grant` as a draft that changes it. Its end is chosen anew. */
export function draftOf(grant: StaffGrant): Draft {
  return {
    changes: grant.id,
    things: thingsOf(grant),
    tasks: grant.tasks ?? [],
    reason: grant.reason ?? "",
  };
}

/** The teams, and then the projects, that `grant` opens. */
export function thingsOf(grant: StaffGrant): Thing[] {
  return [
    ...(grant.groups ?? []).map(({ group, name, opens }) => ({
      kind: "group" as const,
      id: group,
      name,
      opens,
    })),
    ...(grant.projects ?? []).map(({ project, name, opens }) => ({
      kind: "project" as const,
      id: project,
      name,
      opens,
    })),
  ];
}

/** What garam is asked, or null while something of it is not chosen. */
export function requestOf(draft: Draft): StaffGrantRequest | null {
  const { things, tasks, days } = draft;
  const reason = draft.reason.trim();
  if (days === undefined || reason === "") return null;
  if (things.length + tasks.length === 0) return null;
  const of = (kind: Thing["kind"]) => things.filter((one) => one.kind === kind);
  return {
    reason,
    days,
    groups: of("group").map(({ id, opens }) => ({ group: id, opens })),
    projects: of("project").map(({ id, opens }) => ({ project: id, opens })),
    tasks: tasks.map(({ id }) => id),
  };
}

const UUID = "[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}";
const ALONE = new RegExp(`^${UUID}$`, "i");
const IN_ADDRESS = new RegExp(`/(?:task|tasks)/(${UUID})(?:[/?#]|$)`, "i");

/**
 * The task of `org` that what was typed links, by its ID. A link is
 * garam's own name of the task, an address that holds it, or the ID.
 */
export function linkedTask(org: string, typed: string): string | undefined {
  const text = typed.trim();
  const name = parseGrn(text);
  if (name !== null) {
    return name.organization === org && name.serviceType === "task"
      ? name.identifier.toLowerCase()
      : undefined;
  }
  const id = ALONE.test(text) ? text : IN_ADDRESS.exec(text)?.[1];
  return id?.toLowerCase();
}

// This tab's own store, which another site cannot write.
const KEY = "garam-staff-access-draft";

/** Keeps what was chosen over a new sign-in, for `who` alone. */
export function rememberDraft(org: string, who: string, draft: Draft): void {
  try {
    window.sessionStorage.setItem(KEY, JSON.stringify({ org, who, draft }));
  } catch {
    // Without the store the person chooses again after signing in.
  }
}

/** Forgets the draft that is kept, and answers it where it is theirs. */
export function takeDraft(org: string, who: string): Draft | undefined {
  try {
    const held = window.sessionStorage.getItem(KEY);
    window.sessionStorage.removeItem(KEY);
    if (held === null) return undefined;
    const kept = JSON.parse(held) as { org: string; who: string; draft: Draft };
    return kept.org === org && kept.who === who ? kept.draft : undefined;
  } catch {
    return undefined;
  }
}
