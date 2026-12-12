import {
  agentDisplayName,
  slugFromGrn,
  type lookupAgents,
  type lookupGroups,
  type lookupOrgMembers,
  type lookupRegisteredBots,
} from "@/features/orgs";

/** The lists a chat's names are read from; a refused one names nobody. */
export type ChatNameReads = {
  members: Awaited<ReturnType<typeof lookupOrgMembers>>;
  agents: Awaited<ReturnType<typeof lookupAgents>>;
  bots: Awaited<ReturnType<typeof lookupRegisteredBots>>;
  groups: Awaited<ReturnType<typeof lookupGroups>>;
};

/**
 * Who each GRN of the chat is (ADR-0274): a name where a list gave one,
 * else the GRN's own last segment, so a participant whose list was
 * refused is still shown. A person and a bot are drawn alike. The page,
 * the list column and the dock all name through this, so they agree.
 */
export function chatNames(reads: ChatNameReads) {
  const names = new Map<string, string>();
  if (reads.members.status === "ok") {
    for (const member of reads.members.data) {
      names.set(member.userGrn, member.nickname ?? slugFromGrn(member.userGrn));
    }
  }
  if (reads.agents.status === "ok") {
    for (const agent of reads.agents.data) {
      names.set(
        agent.grn,
        agentDisplayName({
          identifier: slugFromGrn(agent.grn),
          name: agent.name ?? null,
        }),
      );
    }
  }
  if (reads.bots.status === "ok") {
    for (const bot of reads.bots.data) names.set(bot.grn, bot.name);
  }
  if (reads.groups.status === "ok") {
    for (const group of reads.groups.data) names.set(group.grn, group.name);
  }
  const nameOf = (grn: string) => names.get(grn) ?? slugFromGrn(grn);

  /**
   * Who a new chat can start with: the other members, the agents and the
   * registered bots that are active, which are the ones a message is
   * accepted for, but for `me` and the chats already `started`.
   */
  const candidates = (me: string | null, started: ReadonlySet<string>) => {
    const startable = new Map<string, string>();
    if (reads.members.status === "ok") {
      for (const member of reads.members.data) {
        startable.set(member.userGrn, nameOf(member.userGrn));
      }
    }
    if (reads.agents.status === "ok") {
      for (const agent of reads.agents.data) {
        startable.set(agent.grn, nameOf(agent.grn));
      }
    }
    if (reads.bots.status === "ok") {
      for (const bot of reads.bots.data) {
        if (bot.state === "active") startable.set(bot.grn, bot.name);
      }
    }
    return [...startable.entries()]
      .filter(([grn]) => grn !== me && !started.has(grn))
      .sort((a, b) => a[1].localeCompare(b[1]));
  };

  return { nameOf, candidates };
}
