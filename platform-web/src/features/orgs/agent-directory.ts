import type { Agent } from "./api/orgs";
import type { RegisteredBot } from "./api/registered-bots";
import { slugFromGrn } from "@/lib/grn";
import type { Catalog, Lookup } from "./subject";

/**
 * The list an agent is known by: the agents the organization holds.
 * garam keeps no agent definition (ADR-0118), so every agent it knows
 * is one an operator stood up, carrying the name the organization gave
 * it, if any (ADR-0119).
 */
export type AgentDirectory = {
  agents: Catalog<Agent>;
  /**
   * The personal bots registered with the organization and active,
   * where the page read them. Each is a principal of the organization
   * of its own and is shown with its owner (ADR-0309).
   */
  registered?: Catalog<RegisteredBot>;
};

/**
 * Whether the agent is known from the agents list: yes, or unknown
 * because that list was refused.
 */
export type Reported = "reported" | "unchecked";

/** One agent as the directory knows it. */
export type DirectoryAgent = {
  grn: string;
  identifier: string;
  /** What the organization calls it, null where it calls it nothing. */
  name: string | null;
  reported: Reported;
  /** The owner's name for a registered bot, null for the organization's own. */
  owner: string | null;
  /** What a registered bot's owner chose for it to look like. */
  look?: RegisteredBot["look"];
};

/**
 * Every agent the list holds, in the order it came, then every active
 * registered bot the directory read, each with its owner.
 */
export function directoryAgents(directory: AgentDirectory): DirectoryAgent[] {
  const registered = directory.registered;
  return [
    ...(directory.agents.status === "ok" ? directory.agents.data : []).map(
      (agent) => ({
        grn: agent.grn,
        identifier: slugFromGrn(agent.grn),
        name: agent.name ?? null,
        reported: "reported" as const,
        owner: null,
      }),
    ),
    ...(registered?.status === "ok" ? registered.data : [])
      .filter((bot) => bot.state === "active")
      .map((bot) => ({
        grn: bot.grn,
        identifier: slugFromGrn(bot.grn),
        name: bot.name,
        reported: "reported" as const,
        owner: bot.owner.name,
        look: bot.look,
      })),
  ];
}

/**
 * Looks an agent up by GRN. Not in the lists is missing where every
 * list was read, and refused otherwise.
 */
export function lookUpAgent(
  directory: AgentDirectory,
  grn: string,
): { lookup: Lookup; agent?: DirectoryAgent } {
  const agent = directoryAgents(directory).find(
    (candidate) => candidate.grn === grn,
  );
  if (agent !== undefined) return { lookup: "found", agent };
  const refused =
    directory.agents.status === "forbidden" ||
    directory.registered?.status === "forbidden";
  return { lookup: refused ? "refused" : "missing" };
}

/**
 * What an agent is shown as: its name, or its identifier where the
 * organization calls it nothing (ADR-0119).
 */
export function agentDisplayName(agent: {
  name: string | null;
  identifier: string;
}): string {
  return agent.name ?? agent.identifier;
}

/**
 * How an agent is offered in a selector: its name with the identifier
 * beside it, since names repeat and a selector offers nothing else to
 * tell two apart, or the identifier alone where it has no name.
 */
export function agentChoiceLabel(agent: DirectoryAgent): string {
  return agent.name === null
    ? agent.identifier
    : `${agent.name} (${agent.identifier})`;
}

/** Whether what was reported needs someone's attention. */
export function isFailing(agent: Agent | undefined): boolean {
  return (
    agent?.provisioningState === "failed" ||
    agent?.runtimeState === "disconnected"
  );
}
