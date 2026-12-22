"use server";

import { garamFetchAuthenticated } from "@/lib/garam";
import { isGrnSegment, slugFromGrn } from "@/lib/grn";
import { checkPermissions } from "@/lib/permission-check";

import { readBotModelUsage, type BotModelUsageMonth } from "./bot-model-usage";
import {
  readBotPlugins,
  type BotPlugins,
  type PluginCatalogEntry,
} from "./bot-plugins";
import { lookupChatBots } from "./chat";
import { PageListParser } from "./cowork-page-shapes";
import {
  readBotDeclaration,
  readDeclarationOn,
  type BotDeclaration,
} from "./declaration";
import {
  hostedFor,
  listHostedOperators,
  type HostedOperator,
} from "./delegation";
import { listModelRoutes, type ModelRoute } from "./model-routes";
import {
  getOrg,
  lookupAgentEvents,
  lookupAgents,
  lookupOperators,
  orgPath,
  refusableRead,
  type Agent,
  type AgentEvent,
  type RefusableRead,
} from "./orgs";
import { lookupPresence } from "./presence";
import { lookupRegisteredBots } from "./registered-bots";

/** What the profile panel shows of one bot beyond its row (ADR-0390). */
export type BotPanel = {
  /** The bot's own words for what it is for. */
  role: string | null;
  /** The titles of its memory's pages; null where there is none to show. */
  memory: { titles: string[] } | null;
  plugins: { data: BotPlugins; catalog: PluginCatalogEntry[] } | null;
  workspace: {
    space: string;
    folders: string[];
    engine: string | null;
  } | null;
  since: string | null;
  /** Whether the settings screen holds something for this bot. */
  settings: boolean;
  /**
   * What the bot signs in with and the routes its cluster reported, for
   * saying it has no model; null for a subscription or unread routes.
   */
  modelAccess: {
    harness: string;
    instance: string;
    routes: ModelRoute[];
  } | null;
  /** Present on a bot garam holds a report of: its record can change. */
  record: {
    agent: Agent;
    holder: { grn: string; name: string } | null;
    /** The name the organization gave it, and whether renaming is denied. */
    renameDenied: boolean;
    events: AgentEvent[] | null;
    execution: { hosted: HostedOperator | null } | { reason: string };
  } | null;
  usage: RefusableRead<BotModelUsageMonth> | null;
  /** The workspaces its ports are opened in. */
  ports: string[] | null;
  /** The workspaces whose screen can be watched now. */
  screens: string[];
};

export type ReadBotPanelResult =
  { status: "ok"; panel: BotPanel } | { status: "unreachable" };

/** A registered bot's memory, which only it and its owner may read. */
async function lookupMemory(
  org: string,
  bot: string,
): Promise<RefusableRead<{ titles: string[] }>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/cowork/memory-pages/${encodeURIComponent(bot)}`,
      PageListParser,
    ).then(({ pages }) => ({ titles: pages.map((page) => page.title) })),
  );
}

/**
 * What the profile panel reads of one bot once it opens. Every read is
 * the caller's own, so garam refuses what they may not see, and a part
 * that was refused is left out rather than shown empty. `bot` is the
 * bot's identifier. The answer is `unreachable` only where garam did
 * not say which kind of bot this is.
 */
export async function readBotPanel(
  org: string,
  bot: string,
): Promise<ReadBotPanelResult> {
  // An action's arguments arrive from the network.
  if (!isGrnSegment(org) || !isGrnSegment(bot))
    return { status: "unreachable" };

  const [agents, registered, chatBots] = await Promise.all([
    lookupAgents(org),
    lookupRegisteredBots(org),
    lookupChatBots(org),
  ]);
  const named = <T extends { grn: string }>(list: T[]) =>
    list.find((entry) => slugFromGrn(entry.grn) === bot);

  const owned = registered.status === "ok" ? named(registered.data) : undefined;
  const reported = agents.status === "ok" ? named(agents.data) : undefined;
  const declared = chatBots.status === "ok" ? named(chatBots.data) : undefined;
  if (!owned && !reported && !declared) return { status: "unreachable" };

  const grn = (owned ?? reported ?? declared)!.grn;
  const empty: BotPanel = {
    role: null,
    memory: null,
    plugins: null,
    workspace: null,
    since: owned?.createdAt ?? null,
    settings: false,
    modelAccess: null,
    record: null,
    usage: null,
    ports: null,
    screens: [],
  };
  if (owned) {
    const memory = await lookupMemory(org, bot);
    return {
      status: "ok",
      panel: {
        ...empty,
        memory: memory.status === "ok" ? memory.data : null,
      },
    };
  }

  const [organization, plugins, presence, usage, declaration] =
    await Promise.all([
      getOrg(org),
      readBotPlugins(org, bot),
      lookupPresence(org),
      readBotModelUsage(org),
      readDeclaration(org, bot, declared?.instance),
    ]);
  const [settings, modelAccess, record] = await Promise.all([
    mayEdit(org, declaration),
    readModelAccess(org, declaration),
    reported ? readRecord(org, bot, reported) : null,
  ]);

  const data = plugins.status === "ok" ? plugins.data : null;
  const running =
    presence.status === "ok" &&
    (presence.data.get(grn) ?? "offline") !== "offline";
  return {
    status: "ok",
    panel: {
      ...empty,
      role: declaration?.role ?? null,
      plugins:
        plugins.status === "ok"
          ? { data: plugins.data, catalog: plugins.catalog }
          : null,
      workspace: declaration
        ? {
            space: organization.status === "ok" ? organization.data.name : org,
            folders: declaration.workspaces ?? [],
            engine: engineText(declaration),
          }
        : null,
      since: declaration?.createdAt ?? null,
      settings: settings || data !== null,
      modelAccess,
      record,
      usage: data ? usage : null,
      ports: data ? workspacesOf(data) : null,
      screens: data && running ? screenWorkspacesOf(data) : [],
    },
  };
}

/** The declaration to show: the instance's, or whichever place holds it. */
async function readDeclaration(
  org: string,
  bot: string,
  instanceGrn: string | undefined,
): Promise<BotDeclaration | null> {
  if (instanceGrn === undefined) return readBotDeclaration(org, bot);
  const read = await readDeclarationOn(org, instanceGrn, bot);
  return read.status === "ok" ? read.data : null;
}

/** Writing a declaration takes `iam:bot.place` on its instance. */
async function mayEdit(
  org: string,
  declaration: BotDeclaration | null,
): Promise<boolean> {
  if (!declaration) return false;
  const decided = await checkPermissions(org, {
    edit: {
      action: "iam:bot.place",
      resource: { type: "instance", id: declaration.instance },
    },
  });
  return decided.get("edit") !== "denied";
}

/** A cluster takes an absent `auth` as an API key (garam-bot AUTH-1). */
async function readModelAccess(
  org: string,
  declaration: BotDeclaration | null,
): Promise<BotPanel["modelAccess"]> {
  if (!declaration || declaration.auth === "subscription") return null;
  const routes = await listModelRoutes(org);
  if (routes.status !== "ok") return null;
  return {
    harness: declaration.harness ?? "claude-code",
    instance: declaration.instance,
    routes: routes.data,
  };
}

async function readRecord(
  org: string,
  bot: string,
  agent: Agent,
): Promise<BotPanel["record"]> {
  const [events, operators, hosted, decided] = await Promise.all([
    lookupAgentEvents(org, bot),
    lookupOperators(org),
    listHostedOperators(org),
    checkPermissions(org, {
      rename: {
        action: "iam:bot.rename",
        resource: { type: "bot", id: bot },
      },
    }),
  ]);
  const assignee = agent.assignment?.assigneeGrn;
  const held =
    operators.status === "ok"
      ? operators.data.find((operator) => operator.grn === assignee)
      : undefined;
  return {
    agent,
    holder: held ? { grn: held.grn, name: held.name } : null,
    renameDenied: decided.get("rename") === "denied",
    events: events.status === "ok" ? events.data : null,
    execution:
      hosted.status === "ok"
        ? {
            hosted: hostedFor(hosted.data, "iam:bot.execution-read", assignee),
          }
        : { reason: hosted.reason },
  };
}

function engineText(declaration: BotDeclaration): string | null {
  const harness = declaration.harness ?? "claude-code";
  return declaration.model ? `${harness} · ${declaration.model}` : harness;
}

/** The workspaces a bot's cluster reported a plugin state of, by name. */
function workspacesOf(plugins: BotPlugins): string[] {
  const names = plugins.plugins.flatMap((p) =>
    p.states.map((state) => state.attachment),
  );
  return [...new Set(names)].sort();
}

/** The workspaces where the display plugin is applied, by name. */
function screenWorkspacesOf(plugins: BotPlugins): string[] {
  const names = plugins.plugins
    .filter((p) => p.name === "display" && p.enabled)
    .flatMap((p) =>
      p.states
        .filter((st) => st.state === "Applied")
        .map((st) => st.attachment),
    );
  return [...new Set(names)].sort();
}
