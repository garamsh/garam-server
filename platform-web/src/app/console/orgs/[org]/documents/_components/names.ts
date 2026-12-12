import {
  agentDisplayName,
  lookupAgents,
  lookupOrgMembers,
  lookupRegisteredBots,
  slugFromGrn,
} from "@/features/orgs";

/**
 * Who each GRN is: a name where one was read, else the GRN's own
 * identifier, so an author whose list was refused is still shown. A
 * person and a bot are named alike (ADR-0265).
 */
export async function lookupNames(
  org: string,
): Promise<(grn: string) => string> {
  const [members, agents, bots] = await Promise.all([
    lookupOrgMembers(org),
    lookupAgents(org),
    lookupRegisteredBots(org),
  ]);
  const names = new Map<string, string>();
  if (members.status === "ok") {
    for (const member of members.data) {
      names.set(member.userGrn, member.nickname ?? slugFromGrn(member.userGrn));
    }
  }
  if (agents.status === "ok") {
    for (const agent of agents.data) {
      names.set(
        agent.grn,
        agentDisplayName({
          identifier: slugFromGrn(agent.grn),
          name: agent.name ?? null,
        }),
      );
    }
  }
  if (bots.status === "ok") {
    for (const bot of bots.data) names.set(bot.grn, bot.name);
  }
  return (grn) => names.get(grn) ?? slugFromGrn(grn);
}
