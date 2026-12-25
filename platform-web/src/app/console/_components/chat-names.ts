import {
  agentDisplayName,
  personNames,
  slugFromGrn,
  type lookupAgents,
  type lookupChatBots,
  type lookupGroups,
  type lookupOrgMembers,
  type lookupRegisteredBots,
} from "@/features/orgs";
import type { Translate } from "@/lib/messages";

/** The lists a chat's names are read from; a refused one names nobody. */
export type ChatNameReads = {
  members: Awaited<ReturnType<typeof lookupOrgMembers>>;
  agents: Awaited<ReturnType<typeof lookupAgents>>;
  bots: Awaited<ReturnType<typeof lookupRegisteredBots>>;
  /** The bots the organization declared on its clusters (ADR-0303). */
  chatBots: Awaited<ReturnType<typeof lookupChatBots>>;
  groups: Awaited<ReturnType<typeof lookupGroups>>;
};

/** Someone a new chat can start with, and the place a cluster bot runs on. */
export type ChatCandidate = { grn: string; name: string; where?: string };

/**
 * Who each GRN of the chat is (ADR-0274): a name where a list gave one,
 * else what `personNames` says of a person and the GRN's own last
 * segment of a bot, so a participant whose list was refused is still
 * shown. A person and a bot are drawn alike. The page,
 * the list column and the dock all name through this, so they agree.
 */
export function chatNames(t: Translate, reads: ChatNameReads) {
  const personOr = personNames(t, reads.members);
  const names = new Map<string, string>();
  if (reads.members.status === "ok") {
    for (const member of reads.members.data) {
      names.set(member.userGrn, personOr(member.userGrn));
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
  if (reads.chatBots.status === "ok") {
    for (const bot of reads.chatBots.data) names.set(bot.grn, bot.name);
  }
  if (reads.groups.status === "ok") {
    for (const group of reads.groups.data) names.set(group.grn, group.name);
  }
  const nameOf = (grn: string) => names.get(grn) ?? personOr(grn);

  /**
   * Who a new chat can start with: the agents, the registered bots that
   * are active, which are the ones a message is accepted for, and the
   * bots declared on the organization's clusters, each with the place it
   * runs on as the desktop names it; but for `me`. One already talked
   * with is offered too: choosing it opens that chat. A chat is between
   * a person and a bot, so no member is offered (ADR-0321).
   */
  const candidates = (me: string | null): ChatCandidate[] => {
    const startable = new Map<string, ChatCandidate>();
    if (reads.agents.status === "ok") {
      for (const agent of reads.agents.data) {
        startable.set(agent.grn, { grn: agent.grn, name: nameOf(agent.grn) });
      }
    }
    if (reads.bots.status === "ok") {
      for (const bot of reads.bots.data) {
        if (bot.state === "active") {
          startable.set(bot.grn, { grn: bot.grn, name: bot.name });
        }
      }
    }
    if (reads.chatBots.status === "ok") {
      for (const bot of reads.chatBots.data) {
        startable.set(bot.grn, {
          grn: bot.grn,
          name: bot.name,
          where: bot.instanceName,
        });
      }
    }
    return [...startable.values()]
      .filter(({ grn }) => grn !== me)
      .sort((a, b) => a.name.localeCompare(b.name));
  };

  /** The name a list gave, where one did. */
  const listed = (grn: string) => names.get(grn);

  return { nameOf, listed, candidates };
}
