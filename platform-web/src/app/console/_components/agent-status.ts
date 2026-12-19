import { BOT_STATUS } from "@garam/design/lib/bot-status";

import type { StatusTone } from "@/components/status-dot";
import type { Agent, Reported } from "@/features/orgs";
import { parseGrn, slugFromGrn } from "@/lib/grn";
import type { MessageKey, Translate } from "@/lib/messages";

/** A state as a status dot draws it: what it means and what it says. */
export type AgentDot = { tone: StatusTone; label: string };

/** A state before its words: a tone and the catalogue key naming it. */
type AgentDotKey = { tone: StatusTone; label: MessageKey };

/**
 * What the operator reports about the pod, in ui-words.md's words. Only
 * a state that needs attention is drawn as danger.
 */
const SETUP: Record<Agent["provisioningState"], AgentDotKey> = {
  pending: { tone: "info", label: "console.agentStatus.settingUp" },
  provisioned: { tone: "info", label: "console.agentStatus.settingUp" },
  ready: { tone: "ok", label: "console.agentStatus.done" },
  failed: { tone: "danger", label: "console.agentStatus.failed" },
};

/**
 * What the agent reports about itself. `unknown` is an agent that has
 * not reported since it was created.
 */
const CONNECTION: Record<Agent["runtimeState"], AgentDotKey> = {
  unknown: { tone: "neutral", label: "console.agentStatus.noReportYet" },
  connected: { tone: "ok", label: "console.agentStatus.connected" },
  disconnected: { tone: "danger", label: "console.agentStatus.lost" },
};

const NOT_CHECKED: AgentDotKey = {
  tone: "neutral",
  label: "console.agentStatus.notChecked",
};

/** A state drawn with the words of `t`. */
function dot(state: AgentDotKey, t: Translate): AgentDot {
  return { tone: state.tone, label: t(state.label) };
}

/**
 * The two states the operator and the agent itself reported, kept apart
 * and neither summarized into the other (ADR-0053).
 */
export function reportedDots(
  agent: Agent,
  t: Translate,
): {
  setup: AgentDot;
  connection: AgentDot;
} {
  return {
    setup: dot(SETUP[agent.provisioningState], t),
    connection: dot(CONNECTION[agent.runtimeState], t),
  };
}

/** The states the two reports of an agent can derive. */
export type ReportedState =
  "working" | "starting" | "notResponding" | "setupFailed";

/** The one state of a reported agent. A failure in either report leads. */
export function reportedState(agent: Agent): ReportedState {
  if (agent.provisioningState === "failed") return "setupFailed";
  if (agent.runtimeState === "disconnected") return "notResponding";
  if (
    agent.provisioningState === "ready" &&
    agent.runtimeState === "connected"
  ) {
    return "working";
  }
  return "starting";
}

/**
 * When the agent entered the state `reportedState` derives: a failed
 * setup began with the provisioning report, anything else with the
 * runtime one (#2206).
 */
export function reportedSince(agent: Agent): string {
  return reportedState(agent) === "setupFailed"
    ? agent.provisioningSince
    : agent.runtimeSince;
}

/**
 * The one sentence for a reported state, on the bot's card and under its
 * state in the list. It names the place and never the bot.
 */
export function botSentence(
  state: ReportedState,
  place: string | null,
  t: Translate,
) {
  if (place === null) return t("console.agentStatus.nothingRuns");
  switch (state) {
    case "working":
      return t("console.agentStatus.reportingNormally", { place });
    case "starting":
      return t("console.agentStatus.stillStarting", { place });
    case "notResponding":
      return t("console.agentStatus.noReportOn", { place });
    case "setupFailed":
      return t("console.agentStatus.setupFailed", { place });
  }
}

/** An agent's one derived state, and the line saying what makes it so. */
export type AgentHealth = AgentDot & { detail: string };

/**
 * One state per agent, in the words of `BOT_STATUS`, derived from the
 * two reports without replacing either (ADR-0053): the agent's own page
 * shows it and both. `place` is what holds it, by name.
 */
export function agentHealth(
  reported: Reported,
  agent: Agent | undefined,
  place: string | null,
  t: Translate,
): AgentHealth {
  if (reported === "unchecked") {
    return {
      ...dot(NOT_CHECKED, t),
      detail: t("console.agentStatus.reportsHidden"),
    };
  }
  if (agent === undefined) {
    return {
      ...BOT_STATUS.notPlaced,
      detail: t("console.agentStatus.nothingRunsYet"),
    };
  }
  const state = reportedState(agent);
  return { ...BOT_STATUS[state], detail: botSentence(state, place, t) };
}

/** What holds an agent, as its header and the list name it. */
export type Holder = {
  kind: "operator" | "host";
  /** The operator's name, or the host's identifier. */
  name: string;
  since: string;
};

/**
 * What holds the agent at its current epoch, read from the assignee's
 * GRN: an operator, named as the organization calls it where its list
 * was read, or the supervisor a PC held it under, which garam keeps no
 * more (garam ADR-0337) and which leaves the bot fenced until it is
 * deleted. Null where nothing holds it.
 */
export function holderOf(
  agent: Agent | undefined,
  operatorNames: ReadonlyMap<string, string>,
): Holder | null {
  const assignment = agent?.assignment;
  if (assignment === undefined) return null;
  const { assigneeGrn, since } = assignment;
  return parseGrn(assigneeGrn)?.serviceType === "operator"
    ? {
        kind: "operator",
        name: operatorNames.get(assigneeGrn) ?? slugFromGrn(assigneeGrn),
        since,
      }
    : { kind: "host", name: slugFromGrn(assigneeGrn), since };
}

/** Whether a derived state is one a reader has to act on. */
export function isFailingHealth(state: AgentDot): boolean {
  return state.tone === "danger";
}
