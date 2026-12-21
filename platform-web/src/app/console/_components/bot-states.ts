import type { StatusTone } from "@/components/status-dot";
import {
  lookupBotAvailability,
  slugFromGrn,
  type ChatBot,
  type PresenceStatus,
  type RegisteredBot,
  type lookupPresence,
} from "@/features/orgs";
import type { Translate } from "@/lib/messages";

import { availabilityState } from "../orgs/[org]/apps/[app]/[instance]/_components/declared-bot-state";

/** A bot's one state as a dot and its word, and the sentence behind it. */
export type BotState = {
  tone: StatusTone;
  label: string;
  /** What makes the state so; none where the state says all. */
  sentence: string | null;
};

const PRESENCE_TONE = {
  online: "ok",
  away: "warn",
  offline: "neutral",
} as const satisfies Record<PresenceStatus, StatusTone>;

/**
 * The state of a bot declared on a cluster: garam's judgement of it
 * (ADR-0197). Bots and People both say it, so one bot is one state on
 * both lists.
 */
export async function clusterBotState(
  org: string,
  bot: ChatBot,
  t: Translate,
): Promise<BotState> {
  const state = availabilityState(
    await lookupBotAvailability(org, slugFromGrn(bot.grn)),
    bot.instanceName,
    t,
  );
  return { tone: state.tone, label: state.label, sentence: state.sentence };
}

/**
 * The state of a bot a member registered from their PC: it reports only
 * whether it is online (ADR-0278), which is the state it is shown in.
 */
export function registeredBotState(
  bot: RegisteredBot,
  presence: Awaited<ReturnType<typeof lookupPresence>>,
  t: Translate,
): BotState {
  if (presence.status !== "ok") {
    return {
      tone: "neutral",
      label: t("console.agentStatus.notChecked"),
      sentence: null,
    };
  }
  const status = presence.data.get(bot.grn) ?? "offline";
  return {
    tone: PRESENCE_TONE[status],
    label: t(`people.presence.${status}`),
    sentence: null,
  };
}
