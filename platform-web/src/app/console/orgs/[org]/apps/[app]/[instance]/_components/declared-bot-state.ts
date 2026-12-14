import { BOT_STATUS, type StatusTone } from "@garam/design/lib/bot-status";

import type {
  Availability,
  DeclarationOutcome,
  DeclaredBot,
} from "@/features/orgs";

/** A bot's one state: the dot and word, and the sentence beside them. */
export type DeclaredBotState = {
  tone: StatusTone;
  label: string;
  sentence: string;
};

/** The reasons of a bot that cannot take a message yet but is on its way. */
const STARTING = new Set([
  "Starting",
  "WaitingForWorkspace",
  "WaitingForGateway",
  "NotReady",
]);

/**
 * The one state of a bot declared on `place`. A setup the place refused
 * at the generation now declared leads, since nothing it reports of the
 * bot is of that declaration; otherwise it is garam's judgement
 * (ADR-0197), its reason read and never shown.
 */
export function declaredBotState(
  bot: DeclaredBot,
  outcomes: readonly DeclarationOutcome[],
  availability: Availability | "refused" | "unread",
  place: string,
): DeclaredBotState {
  const setupFailed = {
    ...BOT_STATUS.setupFailed,
    sentence: `${place} could not set up this bot.`,
  };
  const refused = outcomes.some(
    (o) =>
      o.id === bot.id &&
      o.generation === bot.generation &&
      o.outcome !== "applied",
  );
  // The place refused it past its plan's cap of concurrent bots, which
  // garam judges from that refusal (interface 4 REP-11, release 0.7.0).
  if (
    typeof availability === "object" &&
    availability.status === "False" &&
    availability.reason === "ConcurrentBotCap"
  ) {
    return {
      ...BOT_STATUS.notPlaced,
      sentence: `The organization's plan admits no more concurrent bots on ${place}.`,
    };
  }
  if (refused) return setupFailed;
  if (availability === "refused" || availability === "unread") {
    return {
      tone: "neutral",
      label: "Not checked",
      sentence:
        availability === "refused"
          ? "You are not shown its state."
          : "Its state could not be read.",
    };
  }
  const { status, reason } = availability;
  if (status === "True") {
    return { ...BOT_STATUS.working, sentence: "Reporting normally." };
  }
  if (status === "False") {
    if (reason === "BotInvalid") return setupFailed;
    if (reason === "Stopped") {
      return { ...BOT_STATUS.stopped, sentence: `Stopped on ${place}.` };
    }
    if (reason === "DiskFull") {
      return {
        ...BOT_STATUS.stopped,
        sentence: `Stopped on ${place}: it filled the disk its plan gives it.`,
      };
    }
    if (reason === "Queued") {
      return {
        ...BOT_STATUS.starting,
        sentence: `Waiting in ${place}'s queue for a machine.`,
      };
    }
    if (STARTING.has(reason)) {
      return { ...BOT_STATUS.starting, sentence: `${place} is starting it.` };
    }
    return {
      ...BOT_STATUS.notResponding,
      sentence: "It cannot take a message.",
    };
  }
  if (reason === "PlaceUnreachable") {
    return {
      ...BOT_STATUS.placeOffline,
      sentence: `${place} has stopped contacting garam.`,
    };
  }
  if (reason === "NotReported") {
    return {
      ...BOT_STATUS.noReport,
      sentence: `${place} has not reported on it.`,
    };
  }
  return {
    ...BOT_STATUS.notResponding,
    sentence:
      reason === "ReportStale"
        ? `No recent report from ${place}.`
        : `garam cannot read what ${place} reported.`,
  };
}
