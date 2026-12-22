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
import { BOT_STATUS } from "@garam/design/lib/bot-status";

import { agentHealth, holderOf } from "../../../../_components/agent-status";
import type { BotProfile } from "../../../../_components/bot-profile";
import { orgHref } from "../../../../_components/navigation";
import { availabilityState } from "../../apps/[app]/[instance]/_components/declared-bot-state";

const PRESENCE = {
  online: "ok",
  away: "warn",
  offline: "neutral",
} as const;

type Reads = {
  agents: Awaited<ReturnType<typeof lookupAgents>>;
  registered: Awaited<ReturnType<typeof lookupRegisteredBots>>;
  chatBots: Awaited<ReturnType<typeof lookupChatBots>>;
  t: ReturnType<typeof translator>;
};

/** The bot a chat is open with. */
export type OpenBot = {
  profile: BotProfile;
  /** Whether it is working, or on its way to: it is waited for. */
  answers: boolean;
  /** Whether what its state is told from was answered. */
  read: boolean;
  /**
   * What its state says of why it would not answer; null for a bot that
   * is working, and for one whose state was not read.
   */
  trouble: string | null;
};

/** The tones of a bot that is working and of one that is starting. */
const ANSWERS: ReadonlySet<string> = new Set([
  BOT_STATUS.working.tone,
  BOT_STATUS.starting.tone,
]);

/**
 * The bot a chat is open with, from the lists the Chat page already
 * read, its profile as Bots draws it. It reads only what that bot's
 * state needs; a bot none of the lists names has no profile.
 */
export async function openBot(
  org: string,
  grn: string,
  name: string,
  { agents, registered, chatBots, t }: Reads,
): Promise<OpenBot | null> {
  const cluster =
    chatBots.status === "ok"
      ? chatBots.data.find((bot) => bot.grn === grn)
      : undefined;
  if (cluster) {
    const availability = await lookupBotAvailability(org, slugFromGrn(grn));
    const state = availabilityState(availability, cluster.instanceName, t);
    const told = availability !== "refused" && availability !== "unread";
    return {
      profile: {
        grn,
        name,
        state: { tone: state.tone, label: state.label },
        detail: state.sentence,
        place: "cluster",
        placeName: cluster.instanceName,
        owner: null,
        chatHref: null,
        settingsHref: null,
      },
      answers: ANSWERS.has(state.tone),
      read: availability !== "unread",
      trouble: told && state.tone !== "ok" ? state.sentence : null,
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
    const label =
      status === null
        ? t("console.agentStatus.notChecked")
        : t(`people.presence.${status}`);
    return {
      profile: {
        grn,
        name,
        state: { tone: status === null ? "neutral" : PRESENCE[status], label },
        detail: null,
        place: "pc",
        placeName: null,
        owner: owned.owner.name,
        chatHref: null,
        settingsHref: null,
      },
      answers: status === "online",
      read: presence.status !== "unreachable",
      trouble:
        status === null || status === "online"
          ? null
          : t("chat.botState", { state: label }),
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
    profile: {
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
    },
    answers: ANSWERS.has(health.tone),
    read: operators.status !== "unreachable",
    trouble: health.tone === "ok" ? null : health.detail,
  };
}
