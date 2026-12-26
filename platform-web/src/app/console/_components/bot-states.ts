import type { StatusTone } from "@/components/status-dot";
import {
  listInstanceBots,
  lookupBotAvailability,
  lookupBotPlaces,
  lookupInstanceReport,
  slugFromGrn,
  type ChatBot,
  type FaceStatus,
  type RegisteredBot,
  type lookupStatuses,
} from "@/features/orgs";
import type { Translate } from "@/lib/messages";

import {
  availabilityState,
  declaredBotState,
} from "../orgs/[org]/connectors/services/[app]/[instance]/_components/declared-bot-state";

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
  working: "info",
} as const satisfies Record<FaceStatus, StatusTone>;

/** A bot's state as a status dot draws it; `working` turns its ring. */
export type ShownState = {
  tone: StatusTone;
  label: string;
  working?: boolean;
};

/** A bot as its presence has it. */
export function presenceState(status: FaceStatus, t: Translate): ShownState {
  return status === "working"
    ? { tone: PRESENCE_TONE[status], label: t("chat.working"), working: true }
    : { tone: PRESENCE_TONE[status], label: t(`people.presence.${status}`) };
}

/**
 * The state drawn for a cluster's bot: one that is on (`ok`) as its
 * presence has it, and any other state as it is, ahead of presence. An on
 * bot stays "On" without a presence read or without an entry in it: a bot
 * whose runtime reports no presence has none, which is not being offline.
 */
export function shownState(
  state: ShownState,
  presence: Awaited<ReturnType<typeof lookupStatuses>>,
  grn: string,
  t: Translate,
): ShownState {
  const status = presence.status === "ok" ? presence.data.get(grn) : undefined;
  if (state.tone !== "ok" || status === undefined) {
    return { tone: state.tone, label: state.label };
  }
  return presenceState(status, t);
}

/** A cluster bot's state, with what its cluster said of a setup it refused. */
export type ClusterBotState = BotState & {
  clusterMessage: string | null;
  /** Whether a message to it is waited for. */
  answers: boolean;
  /** garam's judgement as it was read. */
  availability: Awaited<ReturnType<typeof lookupBotAvailability>>;
  /** Whether the state is something known of the bot, not a read that failed. */
  told: boolean;
};

/**
 * What an organization's clusters made of the setups of its cluster
 * bots. One reader serves a whole render, so a cluster's report is read
 * once. It is null for a bot whose report says nothing of the setup now
 * declared, or where a read it needs is refused or unanswered: the bot
 * then has garam's judgement of it alone.
 */
export function reportedSetups(org: string) {
  let places: ReturnType<typeof lookupBotPlaces> | undefined;
  const reports = new Map<string, ReturnType<typeof lookupInstanceReport>>();
  const lists = new Map<string, ReturnType<typeof listInstanceBots>>();
  return async (bot: ChatBot) => {
    const read = await (places ??= lookupBotPlaces(org));
    if (read.status !== "ok") return null;
    const instance = slugFromGrn(bot.instance);
    const place = read.data.find((p) => p.instance === instance);
    if (!place) return null;
    let report = reports.get(instance);
    if (!report) {
      report = lookupInstanceReport(org, place.installation, instance);
      reports.set(instance, report);
    }
    const reported = await report;
    if (reported.status !== "ok") return null;
    const id = slugFromGrn(bot.grn);
    const outcomes = reported.data.outcomes.filter((o) => o.id === id);
    if (outcomes.length === 0) return null;
    // Only an outcome of the generation now declared says anything of it.
    let list = lists.get(instance);
    if (!list) {
      list = listInstanceBots(org, place.installation, instance);
      lists.set(instance, list);
    }
    const declared = await list;
    if (declared.status !== "ok") return null;
    const declaration = declared.data.find((d) => d.id === id);
    const outcome = outcomes.find(
      (o) => o.generation === declaration?.generation,
    );
    return declaration && outcome
      ? { declaration, outcome, running: reported.data.running }
      : null;
  };
}

/**
 * The state of a bot declared on a cluster: what its cluster made of the
 * setup now declared and garam's judgement of the bot (ADR-0197). Bots,
 * its page and the Chat profile all say it, so one bot is one state on
 * each.
 */
export async function clusterBotState(
  org: string,
  bot: ChatBot,
  t: Translate,
  reportedSetup = reportedSetups(org),
): Promise<ClusterBotState> {
  const [availability, setup] = await Promise.all([
    lookupBotAvailability(org, slugFromGrn(bot.grn)),
    reportedSetup(bot),
  ]);
  const state = setup
    ? declaredBotState(
        setup.declaration,
        [setup.outcome],
        availability,
        bot.instanceName,
        t,
        setup.running,
      )
    : availabilityState(availability, bot.instanceName, t);
  return {
    tone: state.tone,
    label: state.label,
    sentence: state.sentence,
    clusterMessage:
      (setup?.outcome.outcome !== "applied" && setup?.outcome.message) ||
      state.detail ||
      null,
    answers: state.answers,
    availability,
    // A refused setup is known whatever became of the judgement's read.
    told:
      typeof availability === "object" ||
      (setup !== null && setup.outcome.outcome !== "applied"),
  };
}

/**
 * The state of a bot a member registered from their PC: it reports only
 * whether it is online (ADR-0278), which is the state it is shown in.
 */
export function registeredBotState(
  bot: RegisteredBot,
  presence: Awaited<ReturnType<typeof lookupStatuses>>,
  t: Translate,
): BotState & ShownState {
  if (presence.status !== "ok") {
    return {
      tone: "neutral",
      label: t("console.agentStatus.notChecked"),
      sentence: null,
    };
  }
  const status = presence.data.get(bot.grn) ?? "offline";
  return { ...presenceState(status, t), sentence: null };
}

/** How a cluster's bot stands, as the mark on its face draws it. */
export type Standing = { status: FaceStatus; label: string };

/**
 * How each cluster bot of a list stands, by GRN: online, or working
 * where its presence says so, when its state is that it is on; offline
 * otherwise, labelled with why. A bot the list does not judge is not
 * checked. Only a bot that garam does not say is running has its
 * cluster's report read, as its settings page reads it.
 */
export async function clusterStandings(
  org: string,
  bots: readonly ChatBot[],
  presence: ReadonlyMap<string, FaceStatus>,
  t: Translate,
): Promise<Map<string, Standing>> {
  const reportedSetup = reportedSetups(org);
  const stand = async (bot: ChatBot): Promise<Standing> => {
    const { availability } = bot;
    if (!availability) {
      return { status: "offline", label: t("console.agentStatus.notChecked") };
    }
    const setup =
      availability.status === "True" ? null : await reportedSetup(bot);
    const state = setup
      ? declaredBotState(
          setup.declaration,
          [setup.outcome],
          availability,
          bot.instanceName,
          t,
          setup.running,
        )
      : availabilityState(availability, bot.instanceName, t);
    if (state.tone !== "ok") return { status: "offline", label: state.label };
    return presence.get(bot.grn) === "working"
      ? { status: "working", label: t("chat.working") }
      : { status: "online", label: state.label };
  };
  return new Map(
    await Promise.all(
      bots.map(async (bot) => [bot.grn, await stand(bot)] as const),
    ),
  );
}
