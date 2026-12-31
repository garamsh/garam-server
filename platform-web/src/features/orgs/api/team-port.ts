"use server";

import { isRedirectError } from "next/dist/client/components/redirect-error";
import { unstable_rethrow } from "next/navigation";
import { z } from "zod";

import {
  GaramApiError,
  GaramUnreachableError,
  garamFetchAuthenticated,
  parserFor,
  refusal,
} from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import type { components } from "@garam/platform-sdk-ts/api";
import { getSession } from "@/features/auth";
import { slugFromGrn } from "@/lib/grn";
import {
  checkPermissions,
  MAX_PERMISSION_CHECKS,
  type PermissionCheck,
} from "@/lib/permission-check";

import { agentDisplayName, directoryAgents } from "../agent-directory";
import {
  GroupMemberParser,
  GroupParser,
  lookupAgents,
  lookupGroups,
  lookupOrgMembers,
  orgPath,
} from "./orgs";
import { lookupChatBots } from "./chat";
import { lookupRegisteredBots } from "./registered-bots";

/**
 * An answer of a change the Teams screen makes: done, or what to say. A
 * thrown error reaches the browser with its message removed.
 */
export type Answer<T> = { ok: true; data: T } | { ok: false; message: string };

// The refusals with a reason of their own to say.
const WHY: Record<
  string,
  | "teams.w.why.busy"
  | "teams.w.why.mailTeamFull"
  | "teams.w.why.mailSenderFull"
  | "teams.w.why.mailSelf"
> = {
  "org.busy": "teams.w.why.busy",
  "mail.team_full": "teams.w.why.mailTeamFull",
  "mail.sender_full": "teams.w.why.mailSenderFull",
  "message.self": "teams.w.why.mailSelf",
};

async function write<T>(made: () => Promise<T>): Promise<Answer<T>> {
  try {
    return { ok: true, data: await made() };
  } catch (error) {
    const t = translator(await readLocale());
    if (error instanceof GaramUnreachableError) {
      return { ok: false, message: t("teams.w.why.unreachable") };
    }
    const said =
      error instanceof GaramApiError && WHY[error.reason?.code ?? ""];
    if (said) return { ok: false, message: t(said) };
    if (error instanceof GaramApiError && error.status === 403) {
      return { ok: false, message: t("teams.w.why.forbidden") };
    }
    if (error instanceof GaramApiError && error.status === 409) {
      return { ok: false, message: t("teams.w.why.conflict") };
    }
    // What garam said of it is for the log; a redirect goes on.
    unstable_rethrow(error);
    console.error(error);
    return { ok: false, message: t("teams.w.why.failed") };
  }
}

const groupPath = (org: string, team: string) =>
  `/orgs/${orgPath(org)}/groups/${orgPath(team)}`;

const json = (method: string, body: unknown) => ({
  method,
  headers: { "content-type": "application/json" },
  body: JSON.stringify(body),
});

type PresenceReports = Pick<components["schemas"]["PresenceList"], "entries">;

const ReportsParser = parserFor<PresenceReports>()(
  z.object({
    entries: z.array(
      z.object({
        who: z.string(),
        status: z.enum(["online", "away", "offline", "working"]),
        seenAt: z.string(),
        since: z.string().optional(),
        work: z.object({ page: z.string(), title: z.string() }).optional(),
      }),
    ),
  }),
);

// A part of the screen, or `instead` where its read failed: whatever
// the failure, a missing resource's `notFound()` included, it is that
// part's alone. A rejected session's redirect goes on.
async function part<T, F>(read: Promise<T>, instead: F): Promise<T | F> {
  try {
    return await read;
  } catch (error) {
    if (isRedirectError(error)) throw error;
    console.error(error);
    return instead;
  }
}

// The reports, none where they can't be read.
async function reports(org: string) {
  try {
    const { entries } = await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/presence?states=working`,
      ReportsParser,
    );
    return entries.map((e) => ({
      who: e.who,
      status: e.status,
      doing: e.work?.title,
    }));
  } catch (error) {
    refusal(error);
    return [];
  }
}

async function people(org: string) {
  const [found, session, locale] = await Promise.all([
    lookupOrgMembers(org),
    getSession(),
    readLocale(),
  ]);
  const t = translator(locale);
  if (found.status !== "ok") return null;
  const me = session.status === "signed-in" ? session.user.grn : null;
  return found.data.map((person) => ({
    id: person.userGrn,
    name: person.nickname ?? t("people.noName"),
    role: person.role,
    you: person.userGrn === me,
  }));
}

/** A bot a team may hold; `listed` opens in the list of bots. */
export type ScreenBot = {
  id: string;
  name: string;
  owner?: string;
  listed: boolean;
};

// Each source that answers gives its bots; one that doesn't is said.
async function teamBots(org: string) {
  const unread = { status: "unread" } as const;
  const [agents, registered, cluster] = await Promise.all([
    part(lookupAgents(org), unread),
    part(lookupRegisteredBots(org), unread),
    part(lookupChatBots(org), unread),
  ]);
  const sources = [agents, registered, cluster];
  const listed: ScreenBot[] = directoryAgents({
    agents: agents.status === "ok" ? agents : { status: "forbidden" },
    registered:
      registered.status === "ok" ? registered : { status: "forbidden" },
  }).map((bot) => ({
    id: bot.grn,
    name: agentDisplayName(bot),
    // As People links them: a registered bot and a cluster's open in
    // the list, an operator's agent on its own page.
    owner: bot.owner ?? undefined,
    listed: bot.owner !== null,
    look: bot.look,
  }));
  const declared = (cluster.status === "ok" ? cluster.data : [])
    .filter((bot) => !listed.some((one) => one.id === bot.grn))
    .map((bot) => ({
      id: bot.grn,
      name: bot.name,
      listed: true,
      look: bot.look,
    }));
  return {
    bots: sources.every((one) => one.status !== "ok")
      ? null
      : [...listed, ...declared],
    partly: sources.some((one) => one.status !== "ok"),
  };
}

const TEAM_ACTS = [
  ["rename", "iam:group.update"],
  ["move", "iam:group.update"],
  ["add", "iam:group.member-add"],
  ["remove", "iam:group.member-remove"],
  ["delete", "iam:group.delete"],
] as const;

// Who a team holds, or null where that read failed.
async function held(org: string, team: string) {
  const members = await part(
    garamFetchAuthenticated(
      `${groupPath(org, team)}/members`,
      z.array(GroupMemberParser),
    ),
    null,
  );
  return members && members.map((member) => member.memberGrn);
}

// What the account may not do, as the screen names it.
async function denied(org: string, teams: string[]) {
  const asked: [string, PermissionCheck][] = [
    ["create", { action: "iam:group.create" }],
    ...teams.flatMap((id) =>
      TEAM_ACTS.map(([act, action]): [string, PermissionCheck] => [
        `${act}:${id}`,
        { action, resource: { type: "group", id } },
      ]),
    ),
  ];
  const parts = [];
  for (let at = 0; at < asked.length; at += MAX_PERMISSION_CHECKS) {
    parts.push(asked.slice(at, at + MAX_PERMISSION_CHECKS));
  }
  const answered = await Promise.all(
    parts.map(async (part) => {
      const may = await checkPermissions(org, Object.fromEntries(part));
      return part
        .map(([key]) => key)
        .filter((key) => may.get(key) === "denied");
    }),
  );
  return answered.flat();
}

/**
 * Everything the Teams screen reads, in one request: the console's
 * server asks for the parts together, where a request each from the
 * browser would wait for the one before it. A part that can't be read
 * is null and leaves the rest.
 */
export async function readTeamsScreen(org: string) {
  const bots = teamBots(org);
  const found = Promise.all([
    part(people(org), null),
    bots,
    part(reports(org), []),
  ]);
  const listed = await lookupGroups(org);
  if (listed.status !== "ok") {
    await found;
    const t = translator(await readLocale());
    return { ok: false as const, message: t(`teams.w.why.${listed.status}`) };
  }
  const teams = listed.data.map((group) => ({
    id: slugFromGrn(group.grn),
    grn: group.grn,
    name: group.name,
    parent: group.parent ?? "",
    about: group.about ?? "",
    contact: group.contact?.id ?? "",
  }));
  const ids = teams.map((team) => team.id);
  const [[members, theirs, presence], holds, refused] = await Promise.all([
    found,
    Promise.all(ids.map(async (id) => [id, await held(org, id)] as const)),
    denied(org, ids),
  ]);
  return {
    ok: true as const,
    data: {
      teams,
      members,
      bots: theirs.bots,
      botsPartly: theirs.partly,
      presence,
      held: Object.fromEntries(holds),
      denied: refused,
    },
  };
}

export async function makeTeam(org: string, name: string, parent: string) {
  return write(async () => {
    await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/groups`,
      GroupParser,
      json("POST", {
        name,
        ...(parent && { parent }),
      } satisfies components["schemas"]["GroupCreate"]),
    );
  });
}

export async function changeTeam(
  org: string,
  team: string,
  change: components["schemas"]["GroupPatch"],
) {
  return write(async () => {
    await garamFetchAuthenticated(
      groupPath(org, team),
      GroupParser,
      json("PATCH", change),
    );
  });
}

export async function endTeam(org: string, team: string) {
  return write(async () => {
    await garamFetchAuthenticated(groupPath(org, team), z.unknown(), {
      method: "DELETE",
    });
  });
}

export async function joinTeam(org: string, team: string, member: string) {
  return write(async () => {
    await garamFetchAuthenticated(
      `${groupPath(org, team)}/members`,
      z.unknown(),
      json("POST", {
        memberGrn: member,
      } satisfies components["schemas"]["MemberRef"]),
    );
  });
}

export async function leaveTeam(org: string, team: string, member: string) {
  return write(async () => {
    await garamFetchAuthenticated(
      `${groupPath(org, team)}/members/${orgPath(member)}`,
      z.unknown(),
      { method: "DELETE" },
    );
  });
}

export async function mailTeam(org: string, team: string, body: string) {
  return write(async () => {
    await garamFetchAuthenticated(
      `${groupPath(org, team)}/mail`,
      z.unknown(),
      json("POST", {
        body,
      } satisfies components["schemas"]["TeamMailBody"]),
    );
  });
}

// The most addresses one lookup of contacts takes.
const LOOKED_AT_ONCE = 50;

const ContactsAtParser = z.object({
  entries: z.array(
    z.object({
      id: z.string(),
      contact: z.object({ about: z.string().optional() }),
    }),
  ),
});

/**
 * The one line each of these says of themselves (ADR-0394), by ID; who
 * has written none, or may not be read, is absent.
 */
export async function readAbouts(org: string, ids: string[]) {
  return write(async () => {
    const parts = [];
    for (let at = 0; at < ids.length; at += LOOKED_AT_ONCE) {
      parts.push(ids.slice(at, at + LOOKED_AT_ONCE));
    }
    const found = await Promise.all(
      parts.map((part) =>
        garamFetchAuthenticated(
          `/orgs/${orgPath(org)}/contacts/lookup?${new URLSearchParams(
            part.map((id) => ["id", id]),
          )}`,
          ContactsAtParser,
        ),
      ),
    );
    return Object.fromEntries(
      found
        .flatMap(({ entries }) => entries)
        .flatMap(({ id, contact }) =>
          contact.about ? [[id, contact.about]] : [],
        ),
    ) as Record<string, string>;
  });
}
