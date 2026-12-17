import { BOT_STATUS } from "@garam/design/lib/bot-status";

import type { StatusTone } from "@/components/status-dot";
import type { Agent, Reported } from "@/features/orgs";
import { parseGrn, slugFromGrn } from "@/lib/grn";

/** A state as a status dot draws it: what it means and what it says. */
export type AgentDot = { tone: StatusTone; label: string };

/**
 * What the operator reports about the pod, in ui-words.md's words. Only
 * a state that needs attention is drawn as danger.
 */
const SETUP: Record<Agent["provisioningState"], AgentDot> = {
  pending: { tone: "info", label: "Setting up" },
  provisioned: { tone: "info", label: "Setting up" },
  ready: { tone: "ok", label: "Done" },
  failed: { tone: "danger", label: "Failed" },
};

/**
 * What the agent reports about itself. `unknown` is an agent that has
 * not reported since it was created.
 */
const CONNECTION: Record<Agent["runtimeState"], AgentDot> = {
  unknown: { tone: "neutral", label: "No report yet" },
  connected: { tone: "ok", label: "Connected" },
  disconnected: { tone: "danger", label: "Lost" },
};

const NOT_CHECKED: AgentDot = { tone: "neutral", label: "Not checked" };

/**
 * The two states the operator and the agent itself reported, kept apart
 * and neither summarized into the other (ADR-0053).
 */
export function reportedDots(agent: Agent): {
  setup: AgentDot;
  connection: AgentDot;
} {
  return {
    setup: SETUP[agent.provisioningState],
    connection: CONNECTION[agent.runtimeState],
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
export function botSentence(state: ReportedState, place: string | null) {
  if (place === null) return "Nothing runs it now.";
  switch (state) {
    case "working":
      return `Reporting normally on ${place}.`;
    case "starting":
      return `Still starting on ${place}.`;
    case "notResponding":
      return `No report from it, on ${place}.`;
    case "setupFailed":
      return `${place} could not set up this bot.`;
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
): AgentHealth {
  if (reported === "unchecked") {
    return { ...NOT_CHECKED, detail: "Reports are not shown to you." };
  }
  if (agent === undefined) {
    return {
      ...BOT_STATUS.notPlaced,
      detail: "Nothing runs it yet.",
    };
  }
  const state = reportedState(agent);
  return { ...BOT_STATUS[state], detail: botSentence(state, place) };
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
