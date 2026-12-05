import { agentChoiceLabel, directoryAgents } from "./agent-directory";
import type { Bot } from "./api/bots";
import type { Agent, Group, Member, Project } from "./api/orgs";
import { slugFromGrn } from "@/lib/grn";

/** One thing the role form offers, under the heading of its kind. */
export type RoleLinkChoice = {
  value: string;
  label: string;
  group: "Teams" | "Agents" | "Bots" | "People" | "Projects";
};

/**
 * Who and what the role form offers, which is what the relay accepts
 * (ADR-0173): at organization scope an agent, a bot or a team as
 * principal, never a user, whose organization role is its membership's; at
 * team-or-project scope a user as principal and a team or a project as
 * resource. A list that was not read offers nothing, and each field
 * names the kinds it could not list, so a refused read is not said as
 * an empty one.
 */
export type RoleLinkChoices = {
  organizationPrincipals: RoleLinkChoice[];
  scopedPrincipals: RoleLinkChoice[];
  scopedResources: RoleLinkChoice[];
  /** Per field, the plural nouns of the lists it could not read. */
  unlisted: {
    organizationPrincipals: string[];
    scopedPrincipals: string[];
    scopedResources: string[];
  };
};

/**
 * What each list the form draws on holds, or null where it was
 * refused.
 */
export type RoleLinkSources = {
  teams: readonly Group[] | null;
  agents: readonly Agent[] | null;
  bots: readonly Bot[] | null;
  members: readonly Member[] | null;
  projects: readonly Project[] | null;
};

/** The choices the role form offers from the lists it was given. */
export function roleLinkChoices({
  teams,
  agents,
  bots,
  members,
  projects,
}: RoleLinkSources): RoleLinkChoices {
  const teamChoices = (teams ?? []).map((team): RoleLinkChoice => ({
    value: team.grn,
    label: `${team.name} (${slugFromGrn(team.grn)})`,
    group: "Teams",
  }));
  const agentChoices = directoryAgents({
    agents:
      agents === null
        ? { status: "forbidden" }
        : { status: "ok", data: agents },
  }).map((agent): RoleLinkChoice => ({
    value: agent.grn,
    label: agentChoiceLabel(agent),
    group: "Agents",
  }));
  const botChoices = (bots ?? []).map((bot): RoleLinkChoice => ({
    value: bot.grn,
    label: `${bot.name} (${slugFromGrn(bot.grn)})`,
    group: "Bots",
  }));
  const refused = (list: unknown, noun: string) =>
    list === null ? [noun] : [];
  return {
    unlisted: {
      organizationPrincipals: [
        ...refused(teams, "teams"),
        ...refused(agents, "agents"),
        ...refused(bots, "bots"),
      ],
      scopedPrincipals: refused(members, "people"),
      scopedResources: [
        ...refused(teams, "teams"),
        ...refused(projects, "projects"),
      ],
    },
    organizationPrincipals: [...teamChoices, ...agentChoices, ...botChoices],
    scopedPrincipals: (members ?? []).map((member): RoleLinkChoice => ({
      value: member.userGrn,
      label: `${member.nickname ?? "No name on record"} (${slugFromGrn(member.userGrn)})`,
      group: "People",
    })),
    scopedResources: [
      ...teamChoices,
      ...(projects ?? []).map((project): RoleLinkChoice => ({
        value: project.grn,
        label: `${project.name} (${slugFromGrn(project.grn)})`,
        group: "Projects",
      })),
    ],
  };
}
