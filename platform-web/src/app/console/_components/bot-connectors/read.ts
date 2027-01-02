import "server-only";

import {
  getBotAnswerer,
  listBotConnections,
  listConnectionProviders,
  listConnections,
  listSlackChannels,
  lookupOrgMembers,
  type BotAnswerer,
  type BotConnection,
} from "@/features/orgs";
import { formatGrn } from "@/lib/grn";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

export type BotConnectorsRead =
  | { status: "unreachable" }
  | {
      status: "ok";
      connections: BotConnection[];
      /** The services' names, by provider id. */
      services: Record<string, string>;
      answerer: BotAnswerer | null;
      members: { grn: string; name: string }[];
      /**
       * The connection that is garam's own Slack app, and how many of its
       * channels the bot was given; absent where the bot does not have it
       * or its channels were not read.
       */
      slack?: { connection: string; channels: number };
    };

/**
 * What a bot's connectors are drawn from, or null where there is
 * nothing to show: a caller who may not configure the bot is refused
 * the read and is offered no choice (ADR-0477), and a deployment with
 * no service to connect has none.
 */
export async function readBotConnectors(
  org: string,
  bot: string,
): Promise<BotConnectorsRead | null> {
  const providers = await listConnectionProviders(org);
  if (providers.status === "ok" && providers.data.length === 0) return null;
  const [connections, answerer, members] = await Promise.all([
    listBotConnections(org, bot),
    getBotAnswerer(org, bot),
    lookupOrgMembers(org),
  ]);
  if (connections.status === "forbidden" || connections.status === "absent") {
    return null;
  }
  if (connections.status === "unreachable") return { status: "unreachable" };
  const t = translator(await readLocale());
  const slack = await readSlack(org, bot, connections.data);
  return {
    status: "ok",
    connections: connections.data,
    services: Object.fromEntries(
      providers.status === "ok"
        ? providers.data.map((p) => [p.id, p.displayName])
        : [],
    ),
    answerer: answerer.status === "ok" ? answerer.data : null,
    members:
      members.status === "ok"
        ? members.data
            .filter((member) => member.suspendedAt === undefined)
            .map((member) => ({
              grn: member.userGrn,
              name: member.nickname ?? t("people.noName"),
            }))
        : [],
    ...(slack && { slack }),
  };
}

async function readSlack(org: string, bot: string, has: BotConnection[]) {
  const given = has.filter((one) => one.given).map((one) => one.connection);
  if (given.length === 0) return undefined;
  const all = await listConnections(org);
  const app =
    all.status === "ok" &&
    all.data.find((one) => one.slackApp && given.includes(one.name));
  if (!app) return undefined;
  const read = await listSlackChannels(org, formatGrn(org, "iam", "bot", bot));
  return read.status === "ok"
    ? { connection: app.name, channels: read.data.length }
    : undefined;
}
