import type { StatusTone } from "@garam/design/lib/bot-status";

import type {
  Availability,
  DeclarationOutcome,
  DeclaredBot,
} from "@/features/orgs";
import { botStatus } from "@/lib/bot-status-words";
import type { Translate } from "@/lib/messages";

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
  t: Translate,
): DeclaredBotState {
  const refused = outcomes.some(
    (o) =>
      o.id === bot.id &&
      o.generation === bot.generation &&
      o.outcome !== "applied",
  );
  if (refused) return setupFailed(place, t);
  return availabilityState(availability, place, t);
}

/**
 * The one state of a bot on `place` from garam's judgement alone
 * (ADR-0197), for a list that does not read the place's report: the
 * Bots list's bots declared on a cluster.
 */
export function availabilityState(
  availability: Availability | "refused" | "unread",
  place: string,
  t: Translate,
): DeclaredBotState {
  if (availability === "refused" || availability === "unread") {
    return {
      tone: "neutral",
      label: t("apps.declared.notChecked"),
      sentence:
        availability === "refused"
          ? t("apps.declared.notShown")
          : t("apps.declared.unread"),
    };
  }
  const { status, reason } = availability;
  if (status === "True") {
    return {
      ...botStatus("working", t),
      sentence: t("apps.declared.reporting"),
    };
  }
  if (status === "False") {
    if (reason === "BotInvalid") return setupFailed(place, t);
    if (reason === "Stopped") {
      return {
        ...botStatus("stopped", t),
        sentence: t("apps.declared.stopped", { place }),
      };
    }
    if (reason === "DiskFull") {
      return {
        ...botStatus("stopped", t),
        sentence: t("apps.declared.diskFull", { place }),
      };
    }
    if (reason === "Queued") {
      return {
        ...botStatus("starting", t),
        sentence: t("apps.declared.queued", { place }),
      };
    }
    if (STARTING.has(reason)) {
      return {
        ...botStatus("starting", t),
        sentence: t("apps.declared.starting", { place }),
      };
    }
    return {
      ...botStatus("notResponding", t),
      sentence: t("apps.declared.cannotTake"),
    };
  }
  if (reason === "PlaceUnreachable") {
    return {
      ...botStatus("placeOffline", t),
      sentence: t("apps.declared.offline", { place }),
    };
  }
  if (reason === "NotReported") {
    return {
      ...botStatus("noReport", t),
      sentence: t("apps.declared.notReported", { place }),
    };
  }
  return {
    ...botStatus("notResponding", t),
    sentence:
      reason === "ReportStale"
        ? t("apps.declared.stale", { place })
        : t("apps.declared.unreadable", { place }),
  };
}

/** A bot whose setup its place refused. */
function setupFailed(place: string, t: Translate): DeclaredBotState {
  return {
    ...botStatus("setupFailed", t),
    sentence: t("apps.declared.setupFailed", { place }),
  };
}
