"use server";

import { z } from "zod";

import {
  GaramApiError,
  garamFetchAuthenticated,
  parserFor,
  refusal,
} from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import type { components } from "@garam/platform-sdk-ts/api";
import { getSession } from "@/features/auth";
import { slugFromGrn } from "@/lib/grn";

import { agentDisplayName, directoryAgents } from "../agent-directory";
import {
  GroupParser,
  lookupAgents,
  lookupGroups,
  lookupOrgMembers,
  listGroupMembers,
  orgPath,
  type Group,
  type RefusableRead,
} from "./orgs";
import { lookupRegisteredBots } from "./registered-bots";

/**
 * An answer of the Teams screen's port: what was read, or what to say.
 * A thrown error reaches the browser with its message removed.
 */
export type Answer<T> = { ok: true; data: T } | { ok: false; message: string };

async function read<T>(found: Promise<RefusableRead<T>>): Promise<Answer<T>> {
  const answer = await found;
  if (answer.status === "ok") return { ok: true, data: answer.data };
  const t = translator(await readLocale());
  return { ok: false, message: t(`teams.w.why.${answer.status}`) };
}

async function write<T>(made: () => Promise<T>): Promise<Answer<T>> {
  try {
    return { ok: true, data: await made() };
  } catch (error) {
    // A refusal of permission is said in words, with no status in them.
    if (error instanceof GaramApiError && error.status === 403) {
      const t = translator(await readLocale());
      return { ok: false, message: t("teams.w.why.forbidden") };
    }
    return { ok: false, message: refusal(error).message };
  }
}

const groupPath = (org: string, team: string) =>
  `/orgs/${orgPath(org)}/groups/${orgPath(team)}`;

const json = (method: string, body: unknown) => ({
  method,
  headers: { "content-type": "application/json" },
  body: JSON.stringify(body),
});

const teamOf = (group: Group) => ({
  id: slugFromGrn(group.grn),
  grn: group.grn,
  name: group.name,
  parent: group.parent ?? "",
});

export async function readTeams(org: string) {
  const answer = await read(lookupGroups(org));
  return answer.ok ? { ...answer, data: answer.data.map(teamOf) } : answer;
}

export async function readTeamMembers(org: string, team: string) {
  const answer = await read(listGroupMembers(org, team));
  return answer.ok
    ? { ...answer, data: answer.data.map((m) => m.memberGrn) }
    : answer;
}

export async function readPeople(org: string) {
  const [answer, session] = await Promise.all([
    read(lookupOrgMembers(org)),
    getSession(),
  ]);
  if (!answer.ok) return answer;
  const me = session.status === "signed-in" ? session.user.grn : null;
  return {
    ...answer,
    data: answer.data.map((person) => ({
      id: person.userGrn,
      name: person.nickname ?? slugFromGrn(person.userGrn),
      role: person.role,
      you: person.userGrn === me,
    })),
  };
}

export async function readTeamBots(
  org: string,
): Promise<Answer<{ id: string; name: string }[]>> {
  const [agents, registered] = await Promise.all([
    read(lookupAgents(org)),
    read(lookupRegisteredBots(org)),
  ]);
  if (!agents.ok) return agents;
  if (!registered.ok) return registered;
  return {
    ok: true,
    data: directoryAgents({
      agents: { status: "ok", data: agents.data },
      registered: { status: "ok", data: registered.data },
    }).map((bot) => ({ id: bot.grn, name: agentDisplayName(bot) })),
  };
}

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

/** Each status reported, with what each person is on. */
export async function readReports(org: string) {
  return write(async () => {
    const { entries } = await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/presence?states=working`,
      ReportsParser,
    );
    return entries.map((e) => ({
      who: e.who,
      status: e.status,
      doing: e.work?.title,
    }));
  });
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
