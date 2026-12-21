import { listGroupMembers, lookupGroups, slugFromGrn } from "@/features/orgs";
import {
  MAX_PERMISSION_CHECKS,
  checkPermissions,
  type PermissionCheck,
} from "@/lib/permission-check";

import type { Choice } from "./member-list";

/**
 * What the People and Agents lists both read beside their rows: the
 * teams to filter by, the members of the team filtered on, and the
 * teams a bulk action may name. One permission check asks the page's
 * own `header` actions and every team together; past the operation's
 * limit the rest are offered and left to the server, as an unanswered
 * check is.
 */
export async function readMemberChoices(
  org: string,
  team: string | undefined,
  header: Record<string, PermissionCheck>,
) {
  const [groups, members] = await Promise.all([
    lookupGroups(org),
    team ? listGroupMembers(org, team) : null,
  ]);
  const teams = (groups.status === "ok" ? groups.data : []).map((group) => ({
    value: slugFromGrn(group.grn),
    label: group.name,
  }));
  const pairs: [string, PermissionCheck][] = [
    ...Object.entries(header),
    ...teams.map((choice): [string, PermissionCheck] => [
      `team:${choice.value}`,
      {
        action: "iam:group.member-add",
        resource: { type: "group", id: choice.value },
      },
    ]),
  ];
  const may = await checkPermissions(
    org,
    Object.fromEntries(pairs.slice(0, MAX_PERMISSION_CHECKS)),
  );
  const offered = (prefix: string, choices: Choice[]) =>
    choices.filter(
      (choice) => may.get(`${prefix}:${choice.value}`) !== "denied",
    );
  return {
    may,
    teams,
    teamChoices: offered("team", teams),
    /** Who is in the filtered team; null where none is filtered or unread. */
    inTeam:
      members?.status === "ok"
        ? new Set(members.data.map((member) => member.memberGrn))
        : null,
    /** Whether a team filter was asked and its members could not be read. */
    teamUnread: members !== null && members.status !== "ok",
  };
}

/**
 * The names of the teams each member is in, by member GRN: one read per
 * team, which the members table shows beside each row. A team whose
 * members cannot be read leaves them out, and `unread` says so.
 */
export async function readTeamsOfMembers(
  org: string,
  teams: readonly Choice[],
): Promise<{ byMember: Map<string, string[]>; unread: boolean }> {
  const reads = await Promise.all(
    teams.map(async (team) => ({
      team,
      members: await listGroupMembers(org, team.value),
    })),
  );
  const byMember = new Map<string, string[]>();
  let unread = false;
  for (const { team, members } of reads) {
    if (members.status !== "ok") {
      unread = true;
      continue;
    }
    for (const member of members.data) {
      byMember.set(member.memberGrn, [
        ...(byMember.get(member.memberGrn) ?? []),
        team.label,
      ]);
    }
  }
  return { byMember, unread };
}
