import { notFound } from "next/navigation";

import {
  listConnectionProviders,
  listConnections,
  listSlackChannels,
  lookupBots,
  lookupRegisteredBots,
  slugFromGrn,
  type Connection,
} from "@/features/orgs";
import { CONSOLE_METADATA } from "@/lib/console-metadata";
import { readLocale } from "@/lib/locale-server";
import { translator, type Translate } from "@/lib/messages";
import {
  checkPermissions,
  MAX_PERMISSION_CHECKS,
} from "@/lib/permission-check";

import { ApiUnreachable } from "../../../../../_components/api-unreachable";
import { CrumbLeaf } from "../../../../../_components/frame/crumb-leaf";
import { orgHref } from "../../../../../_components/navigation";
import { RefusedRead } from "../../../../../_components/refused-read";
import {
  SettingsEmpty,
  SettingsPage,
  SettingsSection,
} from "../../../../../_components/settings/frame";
import { SettingsScreen } from "../../../../../_components/settings/screen";
import { ChannelList, type GivenBot } from "./_components/channel-list";

/** Head metadata for a connection's route; Next.js reads it by name. */
export const metadata = CONSOLE_METADATA;

type Params = { params: Promise<{ org: string; connection: string }> };

/**
 * A connection with more to set than its row in Connectors holds, which
 * is garam's own Slack app alone (garam ADR-0485): the channels it was
 * invited to, and the bots that can be called in each.
 */
export default async function ConnectionPage({ params }: Params) {
  const { org, connection: name } = await params;
  const [connections, providers, locale] = await Promise.all([
    listConnections(org),
    listConnectionProviders(org),
    readLocale(),
  ]);
  const t = translator(locale);
  if (connections.status !== "ok") {
    const subject = t("connections.subject");
    return (
      <SettingsScreen>
        <SettingsPage title={t("connections.title")}>
          {connections.status === "unreachable" ? (
            <ApiUnreachable subject={subject} />
          ) : (
            <RefusedRead subject={subject} />
          )}
        </SettingsPage>
      </SettingsScreen>
    );
  }
  const connection = connections.data.find((each) => each.name === name);
  if (!connection?.slackApp) notFound();
  const service =
    (providers.status === "ok" &&
      providers.data.find((each) => each.id === connection.provider)
        ?.displayName) ||
    connection.provider;
  const channels = await Channels({ t, org, connection });
  return (
    <SettingsScreen>
      <CrumbLeaf
        href={orgHref(org, `connectors/connections/${connection.name}`)}
        name={service}
      />
      <SettingsPage title={service}>
        <div className="flex flex-col gap-1 text-sm text-muted-foreground">
          {connection.account && (
            <p className="text-foreground wrap-anywhere">
              {connection.account}
            </p>
          )}
          <p>{t("slackChannels.app")}</p>
          <p>{t("slackChannels.sends")}</p>
        </div>
        <SettingsSection title={t("slackChannels.title")}>
          {channels}
        </SettingsSection>
      </SettingsPage>
    </SettingsScreen>
  );
}

async function Channels({
  t,
  org,
  connection,
}: {
  t: Translate;
  org: string;
  connection: Connection;
}) {
  const [channels, given] = await Promise.all([
    listSlackChannels(org),
    botsToGive(org, connection),
  ]);
  const subject = t("slackChannels.subject");
  if (channels.status === "unreachable") {
    return <ApiUnreachable subject={subject} />;
  }
  if (channels.status === "forbidden") return <RefusedRead subject={subject} />;
  if (channels.status === "unconnected") {
    return <SettingsEmpty>{t("slackChannels.unconnected")}</SettingsEmpty>;
  }
  if (channels.data.length === 0) {
    return <SettingsEmpty>{t("slackChannels.empty")}</SettingsEmpty>;
  }
  return <ChannelList org={org} channels={channels.data} given={given} />;
}

/**
 * The bots a channel may be given to: those that have the connection,
 * save the ones the server says the caller may not configure and those
 * on their owner's computer, which cannot be called from Slack yet. One
 * whose name was not read goes by its slug.
 */
async function botsToGive(
  org: string,
  { givenBots = [] }: Connection,
): Promise<GivenBot[]> {
  const ids = givenBots.map(({ bot }) => bot);
  if (ids.length === 0) return [];
  const chunks = Array.from(
    { length: Math.ceil(ids.length / MAX_PERMISSION_CHECKS) },
    (_, at) =>
      ids.slice(at * MAX_PERMISSION_CHECKS, (at + 1) * MAX_PERMISSION_CHECKS),
  );
  const [declared, registered, ...permissions] = await Promise.all([
    lookupBots(org),
    lookupRegisteredBots(org),
    ...chunks.map((chunk) =>
      checkPermissions(
        org,
        Object.fromEntries(
          chunk.map((bot) => [
            bot,
            {
              action: "iam:bot.configure",
              resource: { type: "bot" as const, id: slugFromGrn(bot) },
            },
          ]),
        ),
      ),
    ),
  ]);
  const names = new Map(
    declared.status === "ok"
      ? declared.data.map(({ grn, name }) => [grn, name])
      : [],
  );
  const onComputers = new Set(
    registered.status === "ok" ? registered.data.map(({ grn }) => grn) : [],
  );
  return ids
    .filter((id, at) => {
      const of = permissions[Math.floor(at / MAX_PERMISSION_CHECKS)];
      return of.get(id) !== "denied" && !onComputers.has(id);
    })
    .map((id) => ({ id, name: names.get(id) ?? slugFromGrn(id) }))
    .sort((a, b) => a.name.localeCompare(b.name));
}
