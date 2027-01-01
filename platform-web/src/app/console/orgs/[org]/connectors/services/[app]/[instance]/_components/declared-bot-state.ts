import type { StatusTone } from "@garam/design/lib/bot-status";

import type {
  Availability,
  DeclarationOutcome,
  DeclaredBot,
  RunningCondition,
} from "@/features/orgs";
import { botStatus } from "@/lib/bot-status-words";
import type { Translate } from "@/lib/messages";

/** A bot's one state: the dot and word, and the sentence beside them. */
export type DeclaredBotState = {
  tone: StatusTone;
  label: string;
  sentence: string;
  /**
   * Whether a message to it is waited for: it is working, on its way, or
   * nothing is known of why it would not answer.
   */
  answers: boolean;
  /** The cluster's own words of why it is not running. */
  detail?: string;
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
 * (ADR-0197), its reason read and never shown. Where the judgement has
 * no word of a setup the place applied, the `Running` condition the place
 * reported says what it is doing (REP-9).
 */
export function declaredBotState(
  bot: DeclaredBot,
  outcomes: readonly DeclarationOutcome[],
  availability: Availability | "refused" | "unread",
  place: string,
  t: Translate,
  running: readonly RunningCondition[] = [],
): DeclaredBotState {
  const current = outcomes.filter(
    (o) => o.id === bot.id && o.generation === bot.generation,
  );
  if (current.some((o) => o.outcome !== "applied")) {
    return setupFailed(place, t);
  }
  if (
    current.length > 0 &&
    typeof availability === "object" &&
    availability.reason === "NotReported"
  ) {
    const condition = running.find((r) => r.id === bot.id);
    if (condition) return runningState(condition, place, t);
    // All that is known of it is that the place applied the setup.
    return {
      tone: "neutral",
      label: t("apps.declared.applied"),
      sentence: t("apps.declared.appliedOn", { place }),
      answers: true,
    };
  }
  return availabilityState(availability, place, t);
}

/** The state of a bot whose place reported whether it runs. */
function runningState(
  { status, reason, message }: RunningCondition,
  place: string,
  t: Translate,
): DeclaredBotState {
  if (status === "True") {
    return {
      ...botStatus("working", t),
      sentence: t("apps.declared.runningOn", { place }),
      answers: true,
    };
  }
  const detail = message ? `${reason}: ${message}` : reason;
  if (reason === "BotInvalid") return { ...setupFailed(place, t), detail };
  if (reason === "NotFromGaram") return { ...notFromGaram(t), detail };
  if (reason === "Starting" || reason === "WaitingForControllerTrust") {
    return {
      ...botStatus("starting", t),
      sentence: t("apps.declared.starting", { place }),
      answers: true,
      detail,
    };
  }
  return {
    ...botStatus("notResponding", t),
    sentence: t("apps.declared.cannotTake"),
    answers: false,
    detail,
  };
}

/**
 * The one state of a bot on `place` from garam's judgement alone
 * (ADR-0197), for a bot whose place's report says nothing of the setup
 * now declared, or could not be read.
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
      answers: true,
    };
  }
  const { status, reason } = availability;
  if (status === "True") {
    return {
      ...botStatus("working", t),
      sentence: t("apps.declared.reporting"),
      answers: true,
    };
  }
  if (status === "False") {
    if (reason === "BotInvalid") return setupFailed(place, t);
    if (reason === "NotFromGaram") return notFromGaram(t);
    if (reason === "Stopped") {
      return {
        ...botStatus("stopped", t),
        sentence: t("apps.declared.stopped", { place }),
        answers: false,
      };
    }
    if (reason === "Paused") {
      return {
        ...botStatus("stopped", t),
        sentence: t("apps.declared.paused"),
        answers: false,
      };
    }
    if (reason === "DiskFull") {
      return {
        ...botStatus("stopped", t),
        sentence: t("apps.declared.diskFull", { place }),
        answers: false,
      };
    }
    if (reason === "Queued") {
      return {
        ...botStatus("starting", t),
        sentence: t("apps.declared.queued", { place }),
        answers: true,
      };
    }
    if (STARTING.has(reason)) {
      return {
        ...botStatus("starting", t),
        sentence: t("apps.declared.starting", { place }),
        answers: true,
      };
    }
    return {
      ...botStatus("notResponding", t),
      sentence: t("apps.declared.cannotTake"),
      answers: false,
    };
  }
  if (reason === "PlaceUnreachable") {
    return {
      ...botStatus("placeOffline", t),
      sentence: t("apps.declared.offline", { place }),
      answers: false,
    };
  }
  if (reason === "NotReported") {
    return {
      ...botStatus("noReport", t),
      sentence: t("apps.declared.notReported", { place }),
      answers: true,
    };
  }
  return {
    ...botStatus("notResponding", t),
    sentence:
      reason === "ReportStale"
        ? t("apps.declared.stale", { place })
        : t("apps.declared.unreadable", { place }),
    // A stale report says nothing of why the bot would not answer.
    answers: reason === "ReportStale",
  };
}

/** A bot its cluster runs none of, garam not having made it (STA-2). */
function notFromGaram(t: Translate): DeclaredBotState {
  return {
    ...botStatus("stopped", t),
    sentence: t("apps.declared.notFromGaram"),
    answers: false,
  };
}

/** A bot whose setup its place refused. */
function setupFailed(place: string, t: Translate): DeclaredBotState {
  return {
    ...botStatus("setupFailed", t),
    sentence: t("apps.declared.setupFailed", { place }),
    answers: false,
  };
}
