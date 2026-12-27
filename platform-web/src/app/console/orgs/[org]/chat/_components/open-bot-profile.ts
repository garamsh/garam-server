import {
  agentDisplayName,
  lookupOperators,
  lookupStatuses,
  slugFromGrn,
  type lookupAgents,
  type lookupChatBots,
  type lookupRegisteredBots,
} from "@/features/orgs";
import type { translator } from "@/lib/messages";
import { BOT_STATUS } from "@garam/design/lib/bot-status";

import { agentHealth, holderOf } from "../../../../_components/agent-status";
import type { BotProfile } from "../../../../_components/bot-profile";
import {
  clusterBotState,
  presenceState,
  shownState,
} from "../../../../_components/bot-states";
import { orgHref } from "../../../../_components/navigation";

type Reads = {
  agents: Awaited<ReturnType<typeof lookupAgents>>;
  registered: Awaited<ReturnType<typeof lookupRegisteredBots>>;
  chatBots: Awaited<ReturnType<typeof lookupChatBots>>;
  t: ReturnType<typeof translator>;
};

/** The bot a chat is open with. */
export type OpenBot = {
  profile: BotProfile;
  /**
   * Whether it is waited for: it is working, on its way to, or, on a
   * cluster, nothing says why it would not answer.
   */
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
    const [state, presence] = await Promise.all([
      clusterBotState(org, cluster, t),
      lookupStatuses(org),
    ]);
    return {
      profile: {
        grn,
        name,
        state: shownState(state, presence, grn, t),
        detail: state.sentence,
        place: "cluster",
        placeName: cluster.instanceName,
        owner: null,
        look: cluster.look,
        chatHref: null,
        settingsHref: orgHref(org, `agents/${slugFromGrn(grn)}?tab=settings`),
      },
      answers: state.answers,
      read: state.availability !== "unread",
      trouble: state.told && state.tone !== "ok" ? state.sentence : null,
    };
  }
  const owned =
    registered.status === "ok"
      ? registered.data.find((bot) => bot.grn === grn)
      : undefined;
  if (owned) {
    const presence = await lookupStatuses(org);
    const status =
      presence.status === "ok" ? (presence.data.get(grn) ?? "offline") : null;
    const label =
      status === null
        ? t("console.agentStatus.notChecked")
        : presenceState(status, t).label;
    return {
      profile: {
        grn,
        name,
        state:
          status === null
            ? { tone: "neutral", label }
            : presenceState(status, t),
        detail: null,
        place: "pc",
        placeName: null,
        owner: owned.owner.name,
        look: owned.look,
        chatHref: null,
        settingsHref: null,
      },
      answers: status === "online" || status === "working",
      read: presence.status !== "unreachable",
      trouble:
        status === null || status === "online" || status === "working"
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
      state: shownState(health, await lookupStatuses(org), grn, t),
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
