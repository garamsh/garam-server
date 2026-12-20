import { Bot } from "lucide-react";
import type { Metadata } from "next";
import Link from "next/link";

import { Button } from "@garam/design/ui/button";
import {
  agentDisplayName,
  directoryAgents,
  getOrg,
  lookupAgents,
  lookupBotAvailability,
  lookupChatBots,
  lookupOperators,
  slugFromGrn,
  type ChatBot,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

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
import { ListPage } from "../../../_components/templates/list-page";
import { availabilityState } from "../apps/[app]/[instance]/_components/declared-bot-state";

/** Head metadata for the agents route; Next.js reads it by name. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("agentPage.list.pageTitle") };
}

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
  const [organization, agents, chatBots, operators, choices, locale] =
    await Promise.all([
      getOrg(org),
      lookupAgents(org),
      lookupChatBots(org),
      lookupOperators(org),
      readMemberChoices(org, query.team, {
        create: { action: "iam:bot.create" },
      }),
      readLocale(),
    ]);
  const t = translator(locale);

  const create =
    choices.may.get("create") === "denied" ? (
      <InactiveButton variant="default" reason={t("agentPage.list.noCreate")}>
        {t("agentPage.list.newBot")}
      </InactiveButton>
    ) : (
      // One button (ADR-0354): New bot asks what the organization's
      // setup leaves open.
      <Button asChild>
        <Link href={orgHref(org, "agents/new")}>
          {t("agentPage.list.newBot")}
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
    return {
      kind: "agent",
      grn: entry.grn,
      identifier: entry.identifier,
      name: agentDisplayName(entry),
      href: orgHref(org, `agents/${entry.identifier}`),
      status: { tone: health.tone, label: health.label },
      detail: health.detail,
      runsOn:
        holder === null
          ? { key: NOWHERE, label: t("agentPage.list.nowhere") }
          : { key: slugFromGrn(assignee), label: holder.name },
      lastSeen: agent?.updatedAt ?? null,
    };
  });
  // A cluster's bots are listed where the read answered; a refused or
  // unanswered one leaves the records' list as it is.
  const declared = chatBots.status === "ok" ? chatBots.data : [];
  const all = [
    ...records,
    ...(await Promise.all(declared.map((bot) => clusterBotRow(org, bot, t)))),
  ];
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

  // An organization with no bot shows its actions once, in the empty
  // state, and no filters with nothing to narrow.
  return (
    <ListPage
      title={t("agentPage.list.title")}
      count={all.length}
      primaryAction={all.length === 0 ? undefined : create}
    >
      {choices.teamUnread && (
        <RefusedRead subject={t("agentPage.list.groupSubject")}>
          {t("agentPage.list.filterOff")}
        </RefusedRead>
      )}
      <MemberList
        org={org}
        kind="agent"
        rows={rows}
        filters={{
          team: query.team ?? "",
          runs: query.runs ?? "",
          teams: choices.teams,
          runsOn: [
            ...operatorList.map((operator) => ({
              value: slugFromGrn(operator.grn),
              label: operator.name,
            })),
            ...placesOf(declared),
            { value: NOWHERE, label: t("agentPage.list.nowhere") },
          ],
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
            action={all.length === 0 ? create : undefined}
          />
        }
      />
    </ListPage>
  );
}

/** A bot declared on a cluster, as a row: its state is garam's judgement. */
async function clusterBotRow(
  org: string,
  bot: ChatBot,
  t: ReturnType<typeof translator>,
): Promise<MemberRow> {
  const identifier = slugFromGrn(bot.grn);
  const state = availabilityState(
    await lookupBotAvailability(org, identifier),
    bot.instanceName,
    t,
  );
  return {
    kind: "agent",
    grn: bot.grn,
    identifier,
    name: bot.name,
    href: chatHref(org, bot.grn),
    status: { tone: state.tone, label: state.label },
    detail: state.sentence,
    runsOn: { key: slugFromGrn(bot.instance), label: bot.instanceName },
    lastSeen: null,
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
