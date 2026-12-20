import { BOT_STATUS } from "@garam/design/lib/bot-status";

import type { StatusTone } from "@/components/status-dot";
import type { MessageKey, Translate } from "@/lib/messages";

/** The word of each state `BOT_STATUS` names, as its catalogue key. */
const WORD = {
  working: "botStatus.working",
  starting: "botStatus.starting",
  notResponding: "botStatus.notResponding",
  setupFailed: "botStatus.setupFailed",
  placeOffline: "botStatus.placeOffline",
  notPlaced: "botStatus.notPlaced",
  stopped: "botStatus.stopped",
  noReport: "botStatus.noReport",
} as const satisfies Record<keyof typeof BOT_STATUS, MessageKey>;

/** A bot's state as a status dot draws it: the tone of `BOT_STATUS` with the word in the reader's language. */
export function botStatus(
  state: keyof typeof BOT_STATUS,
  t: Translate,
): { tone: StatusTone; label: string } {
  return { tone: BOT_STATUS[state].tone, label: t(WORD[state]) };
}
