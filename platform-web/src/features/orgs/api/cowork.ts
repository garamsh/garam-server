import { garamFetchAuthenticated, garamFetchEveryPage } from "@/lib/garam";
import { lookOfAnswer, type BotLook } from "@garam/design/lib/bot-look";
import type { components } from "@garam/platform-sdk-ts/api";

import { getSession } from "@/features/auth";
import { parseGrn } from "@/lib/grn";

import {
  AgendaParser,
  PageListParser,
  PageParser,
  RoomMessageListParser,
} from "./cowork-page-shapes";
import {
  listGroupMembers,
  lookupGroups,
  lookupOrgMembers,
  orgPath,
  refusableRead,
  type RefusableRead,
} from "./orgs";
import { lookupChatBots } from "./chat";
import {
  lookupBotRegistrations,
  lookupRegisteredBots,
} from "./registered-bots";

type Schemas = components["schemas"];

/** One page of an organization's Cowork (ADR-0356, ADR-0363). */
export type CoworkPage = Schemas["CoworkPage"];
export type CoworkPageKind = Schemas["CoworkPageKind"];
export type CoworkPageList = Schemas["CoworkPageList"];
export type CoworkAgenda = Schemas["CoworkAgenda"];
export type CoworkRoomMessage = Schemas["CoworkRoomMessage"];

const base = (org: string) => `/orgs/${orgPath(org)}/cowork`;
const pagePath = (org: string, id: string) =>
  `${base(org)}/pages/${encodeURIComponent(id)}`;

/**
 * The pages outside the trash and the bots' memory that the caller may
 * read, a parent before its children, without bodies. `withoutTasks`
 * leaves out each task and what is under it, as a tree drawn beside the
 * pages does (ADR-0377).
 */
export function lookupCoworkPageTree(
  org: string,
  { withoutTasks = false } = {},
): Promise<RefusableRead<CoworkPageList>> {
  // Files are no rows of a tree, and would fill its bound (ADR-0401).
  const query = new URLSearchParams({
    withoutFiles: "true",
    ...(withoutTasks && { withoutTasks: "true" }),
  });
  return refusableRead(
    garamFetchAuthenticated(`${base(org)}/page-tree?${query}`, PageListParser),
  );
}

/** The organization's pinned pages, first pinned first. */
export function lookupCoworkPinnedPages(
  org: string,
): Promise<RefusableRead<CoworkPageList>> {
  return refusableRead(
    garamFetchAuthenticated(`${base(org)}/pinned-pages`, PageListParser),
  );
}

/**
 * The pages at the top of the Cowork that are no task, the bots' memory
 * among them.
 */
export function lookupCoworkRootPages(
  org: string,
): Promise<RefusableRead<CoworkPageList>> {
  return refusableRead(
    garamFetchEveryPage(
      `${base(org)}/pages?withoutTasks=true`,
      PageListParser,
      (found) => found.pages,
    ).then((pages) => ({ pages })),
  );
}

/**
 * The pages that changed last, the latest first, each with the title of
 * the page above where the caller may read it (ADR-0416).
 */
export function lookupCoworkRecentPages(
  org: string,
): Promise<RefusableRead<CoworkPageList>> {
  return refusableRead(
    garamFetchAuthenticated(`${base(org)}/pages?recent=true`, PageListParser),
  );
}

/**
 * The first answer of the organization's files the caller may read, the
 * latest changed first. One that carries a token is not all of them, and
 * may hold none.
 */
export function lookupCoworkFilePages(
  org: string,
): Promise<RefusableRead<CoworkPageList>> {
  return refusableRead(
    garamFetchAuthenticated(`${base(org)}/pages?files=true`, PageListParser),
  );
}

/**
 * The pages in the trash whose parent is not, the last trashed first,
 * without their bodies.
 */
export function lookupCoworkTrash(
  org: string,
): Promise<RefusableRead<CoworkPageList>> {
  return refusableRead(
    garamFetchEveryPage(
      `${base(org)}/pages?trashed=true`,
      PageListParser,
      (found) => found.pages,
    ).then((pages) => ({ pages })),
  );
}

/** One page with its body. */
export function lookupCoworkPage(
  org: string,
  id: string,
): Promise<RefusableRead<CoworkPage>> {
  return refusableRead(garamFetchAuthenticated(pagePath(org, id), PageParser));
}

/** The pages whose body links the page, without their bodies. */
export function lookupCoworkPageBacklinks(
  org: string,
  id: string,
): Promise<RefusableRead<CoworkPageList>> {
  return refusableRead(
    garamFetchAuthenticated(`${pagePath(org, id)}/backlinks`, PageListParser),
  );
}

/**
 * What was said in a chat room, the oldest first. The server answers the
 * latest page first and each page oldest first.
 */
export function lookupCoworkRoomMessages(
  org: string,
  id: string,
): Promise<RefusableRead<CoworkRoomMessage[]>> {
  return refusableRead(
    garamFetchEveryPage(
      `${base(org)}/nodes/${encodeURIComponent(id)}/room/messages`,
      RoomMessageListParser,
      (found) => found.messages,
    ).then((messages) =>
      messages.sort((a, b) => Date.parse(a.sentAt) - Date.parse(b.sentAt)),
    ),
  );
}

/**
 * The pages the caller is to attend that meet the span from `from` to
 * `to`, the earliest start first. The span is at most 92 days.
 */
export function lookupMyCoworkSchedule(
  org: string,
  from: Date,
  to: Date,
): Promise<RefusableRead<CoworkAgenda>> {
  const span = new URLSearchParams({
    from: from.toISOString(),
    to: to.toISOString(),
  });
  return refusableRead(
    garamFetchAuthenticated(
      `${base(org)}/agenda/scheduled?${span}`,
      AgendaParser,
    ),
  );
}

/** The pages the caller is to do and has not, the nearest due first. */
export function lookupMyCoworkTodos(
  org: string,
): Promise<RefusableRead<CoworkAgenda>> {
  return refusableRead(
    garamFetchAuthenticated(`${base(org)}/agenda/assigned`, AgendaParser),
  );
}

/** One who can attend a schedule or be assigned a to-do. */
export type CoworkPerson = {
  id: string;
  name: string;
  bot: boolean;
  you: boolean;
  /** Whether they own the organization, and so manage every page. */
  owner: boolean;
  /** A bot named where a page holds it, and never offered. */
  unlisted?: boolean;
  /** What a registered bot's owner chose for it to look like. */
  look?: BotLook;
};

/**
 * Who a schedule's attendees and a to-do's assignee are picked from:
 * the organization's members, the caller marked, then its active
 * registered bots. The bots declared on its clusters and every other
 * registration follow as `unlisted`: a page may hold one. A list the
 * caller may not read is left out.
 */
export async function lookupCoworkPeople(org: string): Promise<CoworkPerson[]> {
  const [members, bots, declared, registrations, session] = await Promise.all([
    lookupOrgMembers(org),
    lookupRegisteredBots(org),
    lookupChatBots(org),
    lookupBotRegistrations(org),
    getSession(),
  ]);
  const me = session.status === "signed-in" ? session.user.grn : "";
  const listed = new Set(
    (bots.status === "ok" ? bots.data : []).map((b) => b.grn),
  );
  const unlisted = new Map(
    [
      ...(registrations.status === "ok" ? registrations.data : []),
      ...(declared.status === "ok" ? declared.data : []),
    ]
      .filter((b) => !listed.has(b.grn))
      .map((b) => [b.grn, b]),
  );
  return [
    ...(members.status === "ok" ? members.data : []).map((m) => ({
      id: m.userGrn,
      name: m.nickname ?? "",
      bot: false,
      you: m.userGrn === me,
      owner: m.role === "owner",
    })),
    ...(bots.status === "ok" ? bots.data : []).map((b) => ({
      id: b.grn,
      name: b.name,
      bot: true,
      you: false,
      owner: false,
      look: b.look ? lookOfAnswer(b.look, b.grn) : undefined,
    })),
    ...[...unlisted].map(([id, b]) => ({
      id,
      name: b.name,
      bot: true,
      you: false,
      owner: false,
      unlisted: true,
      look: "look" in b && b.look ? lookOfAnswer(b.look, id) : undefined,
    })),
  ];
}

/** A team a page may be shared with, and who is in it. */
export interface CoworkTeam {
  id: string;
  name: string;
  members: string[];
}

/** The organization's teams, none where they may not be read. */
export async function lookupCoworkTeams(org: string): Promise<CoworkTeam[]> {
  const groups = await lookupGroups(org);
  if (groups.status !== "ok") return [];
  return Promise.all(
    groups.data.map(async ({ grn, name }) => {
      const members = await listGroupMembers(org, parseGrn(grn)!.identifier);
      return {
        id: grn,
        name,
        members:
          members.status === "ok" ? members.data.map((m) => m.memberGrn) : [],
      };
    }),
  );
}
