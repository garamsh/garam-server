import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { getSession } from "@/features/auth";

import {
  lookupOrgMembers,
  orgPath,
  refusableRead,
  type RefusableRead,
} from "./orgs";
import { lookupRegisteredBots } from "./registered-bots";

/** One node of an organization's Cowork (ADR-0287). */
export type CoworkNode = components["schemas"]["CoworkNode"];
export type CoworkNodeType = components["schemas"]["CoworkNodeType"];
export type CoworkDrawer = components["schemas"]["CoworkDrawer"];
export type CoworkNodeList = components["schemas"]["CoworkNodeList"];
export type CoworkSchedule = components["schemas"]["CoworkSchedule"];
export type CoworkTodo = components["schemas"]["CoworkTodo"];
export type CoworkTodoStatus = components["schemas"]["CoworkTodoStatus"];

/** Where a to-do stands, in the order a board lays them out (ADR-0294). */
export const COWORK_STATUSES = [
  "planned",
  "doing",
  "waiting",
  "done",
] as const satisfies readonly CoworkTodoStatus[];

export const COWORK_TYPES = [
  "drawer",
  "page",
  "chat_room",
  "schedule",
  "todo",
  "file",
  "canvas",
] as const satisfies readonly CoworkNodeType[];

const Type = z.enum(COWORK_TYPES);
const Field = z.object({
  name: z.string(),
  kind: z.enum(["text", "number", "date", "person", "select", "checkbox"]),
  options: z.array(z.string()).optional(),
});
const Drawer = z.object({
  fields: z.array(Field).optional(),
  defaultType: Type.optional(),
  template: z.string().optional(),
  view: z.enum(["list", "table", "board", "calendar"]).optional(),
});

const Schedule = z.object({
  start: z.string(),
  end: z.string().optional(),
  attendees: z.array(z.string()),
  room: z.string().optional(),
});
const Todo = z.object({
  assignee: z.string().optional(),
  accountable: z.string(),
  status: z.enum(COWORK_STATUSES),
  due: z.string().optional(),
  runs: z.array(
    z.object({
      bot: z.string(),
      at: z.string(),
      outcome: z.enum(["done", "failed"]),
      note: z.string().optional(),
    }),
  ),
});

const Node = z.object({
  id: z.string(),
  path: z.string(),
  parent: z.string(),
  name: z.string(),
  type: Type,
  reserved: z.enum(["trash", "memory"]).optional(),
  body: z.string().optional(),
  properties: z.record(z.string(), z.unknown()),
  drawer: Drawer.optional(),
  schedule: Schedule.optional(),
  todo: Todo.optional(),
  trashedFrom: z.string().optional(),
  file: z.object({ mediaType: z.string(), bytes: z.number() }).optional(),
  author: z.string(),
  editor: z.string(),
  version: z.number(),
  size: z.number(),
  createdAt: z.string(),
  changedAt: z.string(),
});

const NodeParser = parserFor<CoworkNode>()(Node);
/** A page of Cowork nodes as garam answers one. */
export const CoworkListParser = parserFor<CoworkNodeList>()(
  z.object({ nodes: z.array(Node), nextPageToken: z.string().optional() }),
);

const base = (org: string) => `/orgs/${orgPath(org)}/cowork`;

/**
 * Every node of the organization's Cowork outside the trash and the
 * bots' memory, by path, without bodies (ADR-0288).
 */
export function lookupCoworkTree(
  org: string,
): Promise<RefusableRead<CoworkNodeList>> {
  return refusableRead(
    garamFetchAuthenticated(`${base(org)}/tree`, CoworkListParser),
  );
}

/** The organization's pinned nodes, first pinned first. */
export function lookupCoworkPins(
  org: string,
): Promise<RefusableRead<CoworkNodeList>> {
  return refusableRead(
    garamFetchAuthenticated(`${base(org)}/pins`, CoworkListParser),
  );
}

/**
 * What a drawer holds, by name, a page at a time; `""` is the top and
 * `pageToken` the `nextPageToken` of the page before.
 */
export function lookupCoworkChildren(
  org: string,
  parent: string,
  pageToken?: string,
): Promise<RefusableRead<CoworkNodeList>> {
  const search = new URLSearchParams({
    ...(parent ? { parent } : {}),
    ...(pageToken ? { pageToken } : {}),
  }).toString();
  const query = search ? `?${search}` : "";
  return refusableRead(
    garamFetchAuthenticated(`${base(org)}/nodes${query}`, CoworkListParser),
  );
}

/** One node with its body. */
export function lookupCoworkNode(
  org: string,
  id: string,
): Promise<RefusableRead<CoworkNode>> {
  return refusableRead(
    garamFetchAuthenticated(
      `${base(org)}/nodes/${encodeURIComponent(id)}`,
      NodeParser,
    ),
  );
}

/**
 * The nodes outside the trash and the bots' memory whose body links the
 * node, by path, without their bodies (ADR-0298).
 */
export function lookupCoworkBacklinks(
  org: string,
  id: string,
): Promise<RefusableRead<CoworkNodeList>> {
  return refusableRead(
    garamFetchAuthenticated(
      `${base(org)}/nodes/${encodeURIComponent(id)}/backlinks`,
      CoworkListParser,
    ),
  );
}

/**
 * The caller's schedules from the whole Cowork that are not over, the
 * earliest first: the ones they attend, and the ones they wrote for
 * nobody (ADR-0294).
 */
export function lookupMyCoworkSchedule(
  org: string,
): Promise<RefusableRead<CoworkNodeList>> {
  return refusableRead(
    garamFetchAuthenticated(`${base(org)}/my-schedule`, CoworkListParser),
  );
}

/**
 * The caller's to-dos from the whole Cowork that are not done, the
 * nearest due first: the ones assigned to them or that they answer for.
 */
export function lookupMyCoworkTodos(
  org: string,
): Promise<RefusableRead<CoworkNodeList>> {
  return refusableRead(
    garamFetchAuthenticated(`${base(org)}/my-todos`, CoworkListParser),
  );
}

/** One who can attend a schedule or be assigned a to-do. */
export type CoworkPerson = {
  id: string;
  name: string;
  bot: boolean;
  you: boolean;
};

/**
 * Who a schedule's attendees and a to-do's assignee are picked from:
 * the organization's members, the caller marked, then its active
 * registered bots. A list the caller may not read is left out, so the
 * names fall back to the GRNs.
 */
export async function lookupCoworkPeople(org: string): Promise<CoworkPerson[]> {
  const [members, bots, session] = await Promise.all([
    lookupOrgMembers(org),
    lookupRegisteredBots(org),
    getSession(),
  ]);
  const me = session.status === "signed-in" ? session.user.grn : "";
  return [
    ...(members.status === "ok" ? members.data : []).map((m) => ({
      id: m.userGrn,
      name: m.nickname ?? "",
      bot: false,
      you: m.userGrn === me,
    })),
    ...(bots.status === "ok" ? bots.data : []).map((b) => ({
      id: b.grn,
      name: b.name,
      bot: true,
      you: false,
    })),
  ];
}
