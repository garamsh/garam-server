import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath, refusableRead, type RefusableRead } from "./orgs";

/** Whether a member or bot is online, away or offline (ADR-0278). */
export type PresenceStatus = components["schemas"]["PresenceStatus"];
export type PresenceList = components["schemas"]["PresenceList"];
/** One thing a member or bot has been given to do. */
export type WorkItem = components["schemas"]["WorkItem"];
export type WorkState = components["schemas"]["WorkState"];

const StatusParser = z.enum(["online", "away", "offline"]);
const StateParser = z.enum(["working", "waiting", "done"]);

const PresenceListParser = parserFor<PresenceList>()(
  z.object({
    entries: z.array(
      z.object({ who: z.string(), status: StatusParser, seenAt: z.string() }),
    ),
  }),
);

/** A status as a face draws it: a bot at work is said as that. */
export type FaceStatus = PresenceStatus | "working";

// The pinned SDK's entry has no `working` yet; the contract's has.
type Statuses = { entries: { who: string; status: FaceStatus }[] };

const StatusesParser = parserFor<Statuses>()(
  z.object({
    entries: z.array(
      z.object({
        who: z.string(),
        status: z.enum(["online", "away", "offline", "working"]),
      }),
    ),
  }),
);

/**
 * `lookupPresence` asking also who is at work (`states=working`), which
 * a garam that does not serve it answers as `online`.
 * `signal` bounds how long it is waited for.
 */
export async function lookupStatuses(
  org: string,
  signal?: AbortSignal,
): Promise<RefusableRead<ReadonlyMap<string, FaceStatus>>> {
  const read = await refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/presence?states=working`,
      StatusesParser,
      { signal },
    ),
  );
  if (read.status !== "ok") return read;
  return {
    status: "ok",
    data: new Map(read.data.entries.map((e) => [e.who, e.status])),
  };
}

const WorkItemListParser = parserFor<components["schemas"]["WorkItemList"]>()(
  z.object({
    items: z.array(
      z.object({
        id: z.string(),
        assignee: z.string(),
        givenBy: z.string(),
        title: z.string(),
        context: z.string().optional(),
        state: StateParser,
        createdAt: z.string(),
        updatedAt: z.string(),
      }),
    ),
  }),
);

/**
 * The status that holds now of each participant who has reported one
 * (`iam:presence.read`), by GRN. One who is not listed is offline. A
 * refusal is said as one, and an unanswered read is not an empty list.
 */
export async function lookupPresence(
  org: string,
): Promise<RefusableRead<ReadonlyMap<string, PresenceStatus>>> {
  const read = await refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/presence`,
      PresenceListParser,
    ),
  );
  if (read.status !== "ok") return read;
  return {
    status: "ok",
    data: new Map(read.data.entries.map((e) => [e.who, e.status])),
  };
}

/**
 * When each participant who has reported last did (`iam:presence.read`),
 * by GRN, as the server recorded it. One who is not listed has not.
 */
export async function lookupLastActive(
  org: string,
): Promise<RefusableRead<ReadonlyMap<string, string>>> {
  const read = await refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/presence`,
      PresenceListParser,
    ),
  );
  if (read.status !== "ok") return read;
  return {
    status: "ok",
    data: new Map(read.data.entries.map((e) => [e.who, e.seenAt])),
  };
}

/**
 * What one member or bot has been given (`iam:work.read`): the open
 * items first, each group newest first.
 */
export async function lookupWorkItems(
  org: string,
  assignee: string,
): Promise<RefusableRead<WorkItem[]>> {
  const read = await refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/work-items?assignee=${encodeURIComponent(assignee)}`,
      WorkItemListParser,
    ),
  );
  if (read.status !== "ok") return read;
  return { status: "ok", data: read.data.items };
}
