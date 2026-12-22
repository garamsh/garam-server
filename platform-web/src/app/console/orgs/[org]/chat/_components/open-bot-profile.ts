import {
  agentDisplayName,
  lookupBotAvailability,
  lookupOperators,
  lookupPresence,
  slugFromGrn,
  type lookupAgents,
  type lookupChatBots,
  type lookupRegisteredBots,
} from "@/features/orgs";
import type { translator } from "@/lib/messages";

import { agentHealth, holderOf } from "../../../../_components/agent-status";
import type { BotProfile } from "../../../../_components/bot-profile";
import { orgHref } from "../../../../_components/navigation";
import { availabilityState } from "../../apps/[app]/[instance]/_components/declared-bot-state";

type Reads = {
  agents: Awaited<ReturnType<typeof lookupAgents>>;
  registered: Awaited<ReturnType<typeof lookupRegisteredBots>>;
  chatBots: Awaited<ReturnType<typeof lookupChatBots>>;
  t: ReturnType<typeof translator>;
};

/**
 * The profile of the bot a chat is open with, from the lists the Chat
 * page already read, as Bots draws it. It reads only what that bot's
 * state needs; a bot none of the lists names has no profile.
 */
export async function openBotProfile(
  org: string,
  grn: string,
  name: string,
  { agents, registered, chatBots, t }: Reads,
): Promise<BotProfile | null> {
  const cluster =
    chatBots.status === "ok"
      ? chatBots.data.find((bot) => bot.grn === grn)
      : undefined;
  if (cluster) {
    const state = availabilityState(
      await lookupBotAvailability(org, slugFromGrn(grn)),
      cluster.instanceName,
      t,
    );
    return {
      grn,
      name,
      state: { tone: state.tone, label: state.label },
      detail: state.sentence,
      place: "cluster",
      placeName: cluster.instanceName,
      owner: null,
      chatHref: null,
      settingsHref: orgHref(org, `agents/${slugFromGrn(grn)}?tab=settings`),
    };
  }
  const owned =
    registered.status === "ok"
      ? registered.data.find((bot) => bot.grn === grn)
      : undefined;
  if (owned) {
    const presence = await lookupPresence(org);
    const status =
      presence.status === "ok" ? (presence.data.get(grn) ?? "offline") : null;
    return {
      grn,
      name,
      state:
        status === null
          ? { tone: "neutral", label: t("console.agentStatus.notChecked") }
          : {
              tone: { online: "ok", away: "warn", offline: "neutral" }[
                status
              ] as BotProfile["state"]["tone"],
              label: t(`people.presence.${status}`),
            },
      detail: null,
      place: "pc",
      placeName: null,
      owner: owned.owner.name,
      chatHref: null,
      settingsHref: null,
    };
  }
  const agent =
    agents.status === "ok"
      ? agents.data.find((bot) => bot.grn === grn)
      : undefined;
  if (!agent) return null;
  const operators = await lookupOperators(org);
  const names = new Map(
    (operators.status === "ok" ? operators.data : []).map((operator) => [
      operator.grn,
      operator.name,
    ]),
  );
  const holder = holderOf(agent, names);
  const health = agentHealth("reported", agent, holder?.name ?? null, t);
  return {
    grn,
    name: agentDisplayName({
      identifier: slugFromGrn(grn),
      name: agent.name ?? null,
    }),
    state: { tone: health.tone, label: health.label },
    detail: health.detail,
    place: "cluster",
    placeName: holder?.name ?? null,
    owner: null,
    chatHref: null,
    settingsHref: orgHref(org, `agents/${slugFromGrn(grn)}`),
  };
}
