import { Bot } from "lucide-react";
import Link from "next/link";

import { Button } from "@garam/design/ui/button";
import {
  agentDisplayName,
  directoryAgents,
  getOrg,
  lookupAgents,
  lookupChatBots,
  lookupOperators,
  lookupStatuses,
  lookupRegisteredBots,
  slugFromGrn,
  type ChatBot,
  type RegisteredBot,
} from "@/features/orgs";
import { Banner } from "@garam/design/components/banner";
import { CONSOLE_METADATA } from "@/lib/console-metadata";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import {
  MAX_PERMISSION_CHECKS,
  checkPermissions,
  type PermissionMap,
} from "@/lib/permission-check";

import {
  agentHealth,
  holderOf,
  isFailingHealth,
} from "../../../_components/agent-status";
import { ApiUnreachable } from "../../../_components/api-unreachable";
import { EmptyState } from "../../../_components/empty-state";
import { InactiveButton } from "../../../_components/inactive-button";
import { readMemberChoices } from "../../../_components/member-choices";
import { MemberList, type MemberRow } from "../../../_components/member-list";
import { chatHref, orgHref } from "../../../_components/navigation";
import { RefusedRead } from "../../../_components/refused-read";
import {
  OrgSeats,
  SeatList,
  SeatMore,
} from "../../../_components/seats/seat-list";
import { ListPage } from "../../../_components/templates/list-page";
import {
  clusterBotState,
  reportedSetups,
  registeredBotState,
  shownState,
} from "../../../_components/bot-states";

/** Head metadata for the agents route; Next.js reads it by name. */
export const metadata = CONSOLE_METADATA;

type Params = {
  params: Promise<{ org: string }>;
  searchParams: Promise<{ team?: string; runs?: string }>;
};

/** The runs-on filter's value for an agent nothing holds. */
const NOWHERE = "nowhere";

/**
 * The organization's agents (ADR-0116) and the bots it declared on its
 * clusters (ADR-0303), failing ones first, filtered by team and by what
 * runs them, and added to a team several at once. A cluster's bot opens
 * its chat, as the desktop starts one, and is named by the place it
 * runs on.
 * Creating one is the page's primary action. A list garam refused is said, never shown as empty. The organization is read
 * for itself, so one the caller cannot read answers 404 (ADR-0011).
 */
export default async function AgentsPage({ params, searchParams }: Params) {
  const [{ org }, query] = await Promise.all([params, searchParams]);
  const [
    organization,
    agents,
    chatBots,
    registered,
    presence,
    operators,
    choices,
    locale,
  ] = await Promise.all([
    getOrg(org),
    lookupAgents(org),
    lookupChatBots(org),
    lookupRegisteredBots(org),
    lookupStatuses(org),
    lookupOperators(org),
    readMemberChoices(org, query.team, {
      create: { action: "iam:bot.create" },
      post: { action: "iam:chat.post" },
    }),
    readLocale(),
  ]);
  const t = translator(locale);
  const reportedSetup = reportedSetups(org);
  // Where the server denies posting, no row leads to a conversation.
  const mayPost = choices.may.get("post") !== "denied";

  const create =
    choices.may.get("create") === "denied" ? (
      <InactiveButton variant="outline" reason={t("agentPage.list.noCreate")}>
        {t("agentPage.list.create")}
      </InactiveButton>
    ) : (
      // One button (ADR-0354): New bot asks what the organization's
      // setup leaves open.
      <Button asChild>
        <Link href={orgHref(org, "agents/new")}>
          {t("agentPage.list.create")}
        </Link>
      </Button>
    );

  if (
    organization.status === "unreachable" ||
    agents.status === "unreachable"
  ) {
    return (
      <ListPage title={t("agentPage.list.title")} primaryAction={create}>
        <ApiUnreachable subject={t("agentPage.list.subject")} />
      </ListPage>
    );
  }
  if (agents.status === "forbidden") {
    return (
      <ListPage title={t("agentPage.list.title")} primaryAction={create}>
        <RefusedRead subject={t("agentPage.list.subject")} />
      </ListPage>
    );
  }

  const operatorList = operators.status === "ok" ? operators.data : [];
  const operatorNames = new Map(
    operatorList.map((operator) => [operator.grn, operator.name]),
  );
  const reported = new Map(agents.data.map((agent) => [agent.grn, agent]));
  const records: MemberRow[] = directoryAgents({ agents }).map((entry) => {
    const agent = reported.get(entry.grn);
    const holder = holderOf(agent, operatorNames);
    const assignee = agent?.assignment?.assigneeGrn ?? "";
    const place = holder?.name ?? null;
    const health = agentHealth(entry.reported, agent, place, t);
    const shown = shownState(health, presence, entry.grn, t);
    return {
      kind: "agent",
      grn: entry.grn,
      identifier: entry.identifier,
      name: agentDisplayName(entry),
      href: orgHref(org, `agents/${entry.identifier}`),
      status: shown,
      runsOn:
        holder === null
          ? { key: NOWHERE, label: t("agentPage.list.nowhere") }
          : { key: slugFromGrn(assignee), label: holder.name },
      profile: {
        grn: entry.grn,
        name: agentDisplayName(entry),
        state: shown,
        detail: health.detail,
        place: "cluster",
        placeName: holder?.name ?? null,
        owner: null,
        chatHref: mayPost ? chatHref(org, entry.grn) : null,
        settingsHref: orgHref(org, `agents/${entry.identifier}`),
      },
    };
  });
  const placing = await mayPlaceOn(
    org,
    chatBots.status === "ok" ? chatBots.data : [],
  );
  // A cluster's bots are listed where the read answered; a refused or
  // unanswered one leaves the records' list as it is.
  const declared = chatBots.status === "ok" ? chatBots.data : [];
  const owned = registered.status === "ok" ? registered.data : [];
  const all = [
    ...records.filter((row) => !owned.some((bot) => bot.grn === row.grn)),
    ...(await Promise.all(
      declared.map((bot) =>
        clusterBotRow(org, bot, presence, mayPost, placing, t, reportedSetup),
      ),
    )),
    ...owned
      .filter((bot) => bot.state === "active")
      .map((bot) => registeredBotRow(org, bot, presence, t)),
  ];
  // What a read could not give is said, never left looking like no bot.
  // A refusal (403) is told from a source that did not answer.
  const missing = [
    { read: chatBots, what: t("botProfile.missing.cluster") },
    { read: registered, what: t("botProfile.missing.registered") },
  ].filter(({ read }) => read.status !== "ok");
  // Failing agents lead, each group in the lists' order.
  const ordered = [
    ...all.filter((row) => isFailingHealth(row.status)),
    ...all.filter((row) => !isFailingHealth(row.status)),
  ];
  const rows = ordered.filter(
    (row) =>
      (choices.inTeam === null || choices.inTeam.has(row.grn)) &&
      (!query.runs || row.runsOn?.key === query.runs),
  );

  // With every bot on one place, a place filter narrows nothing.
  const places = new Set(all.map((row) => row.runsOn?.key)).size;

  // An organization with no bot keeps its action where one with bots has
  // it, and shows no filters with nothing to narrow.
  return (
    <OrgSeats org={org}>
      <ListPage
        title={t("agentPage.list.title")}
        count={all.length}
        primaryAction={
          <>
            <SeatMore />
            {create}
          </>
        }
      >
        {missing.map(({ read, what }) => (
          <Banner
            key={what}
            tone={read.status === "unreachable" ? "warn" : "info"}
            title={t(
              read.status === "unreachable"
                ? "botProfile.unreadable"
                : "botProfile.refused",
              { what },
            )}
          />
        ))}
        {choices.teamUnread && (
          <RefusedRead subject={t("agentPage.list.groupSubject")}>
            {t("agentPage.list.filterOff")}
          </RefusedRead>
        )}
        <SeatList />
        <div data-console-panel="" data-console-bots="">
          <MemberList
            key={org}
            org={org}
            rows={rows}
            filters={{
              team: query.team ?? "",
              runs: query.runs ?? "",
              teams: choices.teams,
              runsOn:
                places > 1 || query.runs
                  ? [
                      ...operatorList.map((operator) => ({
                        value: slugFromGrn(operator.grn),
                        label: operator.name,
                      })),
                      ...placesOf(declared),
                      ...(owned.some((bot) => bot.state === "active")
                        ? [
                            {
                              value: "owner-pc",
                              label: t("botProfile.place.pc"),
                            },
                          ]
                        : []),
                      { value: NOWHERE, label: t("agentPage.list.nowhere") },
                    ]
                  : [],
            }}
            teamChoices={choices.teamChoices}
            empty={
              <EmptyState
                icon={Bot}
                title={
                  all.length === 0
                    ? t("agentPage.list.empty")
                    : t("agentPage.list.noMatch")
                }
              />
            }
          />
        </div>
      </ListPage>
    </OrgSeats>
  );
}

/**
 * Whether the caller may place bots on each cluster these run on, the
 * right that stops and starts them, by the cluster's GRN. One past the
 * most a check asks is unknown, and the server answers the write.
 */
function mayPlaceOn(org: string, bots: readonly ChatBot[]) {
  const places = [...new Set(bots.map((bot) => bot.instance))];
  return checkPermissions(
    org,
    Object.fromEntries(
      places.slice(0, MAX_PERMISSION_CHECKS).map((place) => [
        place,
        {
          action: "iam:bot.place",
          resource: { type: "instance" as const, id: slugFromGrn(place) },
        },
      ]),
    ),
  );
}

/** A bot declared on a cluster, as a row: its state is garam's judgement. */
async function clusterBotRow(
  org: string,
  bot: ChatBot,
  presence: Awaited<ReturnType<typeof lookupStatuses>>,
  mayPost: boolean,
  placing: PermissionMap<string>,
  t: ReturnType<typeof translator>,
  reportedSetup: ReturnType<typeof reportedSetups>,
): Promise<MemberRow> {
  const state = await clusterBotState(org, bot, t, reportedSetup);
  const shown = shownState(state, presence, bot.grn, t);
  // Its page, on the settings tab where the caller has one.
  const settingsHref = orgHref(
    org,
    `agents/${slugFromGrn(bot.grn)}?tab=settings`,
  );
  return {
    kind: "agent",
    grn: bot.grn,
    identifier: slugFromGrn(bot.grn),
    name: bot.name,
    href: chatHref(org, bot.grn),
    status: shown,
    runsOn: { key: slugFromGrn(bot.instance), label: bot.instanceName },
    declaredSettingsHref: settingsHref,
    run: placing.get(bot.instance) === "denied" ? "denied" : "offered",
    profile: {
      grn: bot.grn,
      name: bot.name,
      state: shown,
      detail: state.sentence,
      place: "cluster",
      placeName: bot.instanceName,
      owner: null,
      look: bot.look,
      chatHref: mayPost ? chatHref(org, bot.grn) : null,
      settingsHref,
    },
  };
}

/**
 * A bot a member registered from their PC, as a row: it reports only
 * whether it is online (ADR-0278), which is the state it is shown in.
 */
function registeredBotRow(
  org: string,
  bot: RegisteredBot,
  presence: Awaited<ReturnType<typeof lookupStatuses>>,
  t: ReturnType<typeof translator>,
): MemberRow {
  const { tone, label, working } = registeredBotState(bot, presence, t);
  // It does not chat: it is written to at its seat (ADR-0394).
  const writeHref = bot.seat
    ? orgHref(org, `teams?write=${encodeURIComponent(bot.seat)}`)
    : undefined;
  return {
    kind: "agent",
    grn: bot.grn,
    identifier: slugFromGrn(bot.grn),
    name: bot.name,
    // Not drawn: the row opens its profile.
    href: writeHref ?? orgHref(org, "teams"),
    status: { tone, label, working },
    runsOn: { key: "owner-pc", label: t("botProfile.place.pc") },
    profile: {
      grn: bot.grn,
      name: bot.name,
      state: { tone, label, working },
      detail: null,
      place: "pc",
      placeName: null,
      owner: bot.owner.name,
      look: bot.look,
      chatHref: null,
      writeHref,
      settingsHref: null,
    },
  };
}

/** The places the cluster's bots run on, once each, for the filter. */
function placesOf(bots: readonly ChatBot[]) {
  return [
    ...new Map(
      bots.map((bot) => [
        slugFromGrn(bot.instance),
        { value: slugFromGrn(bot.instance), label: bot.instanceName },
      ]),
    ).values(),
  ];
}
