import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { ControlNotice, NO_FIX } from "@/components/control-notice";
import { CopyField } from "@/components/copy-field";
import {
  agentDisplayName,
  getOrg,
  hostedFor,
  listHostedOperators,
  lookupAgentEvents,
  lookupAgents,
  lookupOperators,
  lookupPresence,
  readBotModelUsage,
  readBotPlugins,
  slugFromGrn,
  type BotPlugins as BotPluginsData,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { orgHref } from "../../../../_components/navigation";
import { PageHeader } from "../../../../_components/page-header";
import { PresenceDot } from "../../../../_components/presence-dot";
import { RefusedRead } from "../../../../_components/refused-read";
import { Section } from "../../../../_components/section";
import {
  DetailPage,
  type DetailTab,
} from "../../../../_components/templates/detail-page";
import { holderOf, type Holder } from "../../../../_components/agent-status";
import {
  YourAccess,
  accessDecisions,
  readAccess,
} from "../../../../_components/your-access";
import { ExecutionPanel } from "../_components/execution-panel";
import { BotEventsCard } from "./_components/bot-events-card";
import { BotModelUsageCard } from "./_components/bot-model-usage-card";
import { BotMenu } from "./_components/bot-menu";
import { BotPlugins } from "./_components/bot-plugins";
import { BotPorts } from "./_components/bot-ports";
import { BotScreen } from "./_components/bot-screen";
import { BotStatusCard } from "./_components/bot-status-card";

/** Head metadata for an agent's route; Next.js reads it by name. */
export const metadata: Metadata = { title: "Agent — garam" };

type Params = { params: Promise<{ org: string; agent: string }> };

/**
 * One bot: its one state with the two reports folded into it, beside it
 * its details with the generation garam last activated where the read
 * answers one (#1576), and the execution its hosted operator's control service
 * holds (#1170). garam holds no definition of an agent (ADR-0118), so
 * the agents list is where one is found, and an identifier it does not
 * name answers 404. The organization is read for itself, so one the
 * caller cannot read answers 404 (ADR-0011); inside it, a refused
 * agents list says so. A control service that is missing or unavailable
 * disables only the Execution tab.
 */
export default async function AgentPage({ params }: Params) {
  const { org, agent } = await params;
  const self = { type: "bot", id: agent } as const;
  // Started before the page's own reads, so it runs beside them.
  const access = readAccess(org, [
    {
      key: "rename",
      label: "Rename it",
      check: { action: "iam:bot.rename", resource: self },
    },
  ]);
  const [
    organization,
    agents,
    operators,
    hosted,
    events,
    presence,
    readings,
    plugins,
    modelUsage,
  ] = await Promise.all([
    getOrg(org),
    lookupAgents(org),
    lookupOperators(org),
    listHostedOperators(org),
    lookupAgentEvents(org, agent),
    lookupPresence(org),
    access,
    readBotPlugins(org, agent),
    readBotModelUsage(org),
  ]);

  const locale = await readLocale();
  const t = translator(locale);
  const fallback = <PageHeader title="Agent" />;
  if (
    organization.status === "unreachable" ||
    agents.status === "unreachable" ||
    operators.status === "unreachable"
  ) {
    return (
      <>
        {fallback}
        <ApiUnreachable subject="this agent" />
      </>
    );
  }
  if (agents.status === "forbidden") {
    return (
      <>
        {fallback}
        <RefusedRead subject="this agent" />
      </>
    );
  }

  const reported = agents.data.find(
    (candidate) => slugFromGrn(candidate.grn) === agent,
  );
  if (reported === undefined) notFound();
  const agentGrn = reported.grn;
  // What the organization calls it, or its identifier where it calls
  // it nothing (ADR-0119).
  const name = agentDisplayName({
    name: reported.name ?? null,
    identifier: agent,
  });
  const decisions = accessDecisions(readings);
  const listed = operators.status === "ok" ? operators.data : [];
  const holder = holderOf(
    reported,
    new Map(listed.map((operator) => [operator.grn, operator.name])),
  );
  // Its place has a page only where it is a cluster the caller can list.
  const place = listed.find(
    (operator) => operator.grn === reported.assignment?.assigneeGrn,
  );

  const tabs: DetailTab[] = [
    {
      value: "overview",
      label: "Overview",
      content: (
        <div className="flex flex-col gap-4">
          <p className="text-muted-foreground">{origin(holder)}</p>
          <BotEventsCard events={events.status === "ok" ? events.data : null} />
          {plugins.status === "ok" && (
            <BotModelUsageCard
              usage={modelUsage}
              bot={agentGrn}
              t={t}
              locale={locale}
            />
          )}
        </div>
      ),
    },
    {
      value: "execution",
      label: "Execution",
      content: (
        <Section className="rounded-xl border bg-card p-4" title="Execution">
          {hosted.status === "ok" ? (
            <ExecutionPanel
              org={org}
              agentGrn={agentGrn}
              hosted={hostedFor(
                hosted.data,
                "iam:bot.execution-read",
                reported.assignment?.assigneeGrn,
              )}
            />
          ) : (
            <ControlNotice
              operatorsHref={orgHref(org, "places")}
              reason={hosted.reason}
              fix={NO_FIX}
            />
          )}
        </Section>
      ),
    },
  ];
  // An organization's bot declared on a cluster carries plugins
  // (garam-bot ADR 0098); a bot with no declaration has no such tab.
  if (plugins.status === "ok") {
    tabs.push({
      value: "plugins",
      label: t("botPlugins.title"),
      content: (
        <Section
          className="rounded-xl border bg-card p-4"
          title={t("botPlugins.title")}
        >
          <BotPlugins
            org={org}
            bot={agent}
            initial={plugins.data}
            catalog={plugins.catalog}
          />
        </Section>
      ),
    });
    // Its workspaces' guest ports and their preview (garam root
    // ADR-0343), in the workspaces its cluster reported a plugin state
    // of; another is typed.
    tabs.push({
      value: "ports",
      label: t("botPorts.title"),
      content: (
        <Section
          className="rounded-xl border bg-card p-4"
          title={t("botPorts.title")}
        >
          <BotPorts
            org={org}
            bot={agent}
            workspaces={workspacesOf(plugins.data)}
          />
        </Section>
      ),
    });
    // Its screen (garam#2995, mvmd ADR 0122): only where the display
    // plugin is on in a workspace and the bot is running.
    const screens = screenWorkspacesOf(plugins.data);
    const running =
      presence.status === "ok" &&
      (presence.data.get(agentGrn) ?? "offline") !== "offline";
    if (screens.length > 0 && running) {
      tabs.push({
        value: "screen",
        label: t("botScreen.title"),
        content: (
          <Section
            className="rounded-xl border bg-card p-4"
            title={t("botScreen.title")}
          >
            <BotScreen org={org} bot={agent} workspaces={screens} />
          </Section>
        ),
      });
    }
  }
  return (
    <>
      <DetailPage
        name={name}
        status={
          presence.status === "ok" ? (
            <PresenceDot
              status={presence.data.get(agentGrn) ?? "offline"}
              label={t(
                `people.presence.${presence.data.get(agentGrn) ?? "offline"}`,
              )}
            />
          ) : undefined
        }
        actions={
          <>
            <BotMenu
              org={org}
              agent={agent}
              botName={name}
              name={reported.name ?? null}
              renameDenied={
                decisions.get("rename") === "denied"
                  ? "No policy lets you rename this bot."
                  : null
              }
            />
          </>
        }
        summary={
          <BotStatusCard
            agent={reported}
            holder={holder}
            placeHref={
              place && orgHref(org, `places/${slugFromGrn(place.grn)}`)
            }
            t={t}
          />
        }
        tabs={tabs}
        aside={
          <Section className="rounded-xl border bg-card p-4" title="Details">
            <dl className="flex flex-col gap-3">
              <div>
                <dt className="text-xs text-muted-foreground">Runs on</dt>
                <dd className="wrap-anywhere">
                  {holder === null ? "Nowhere yet" : holder.name}
                </dd>
              </div>
              {reported.generation !== undefined && (
                <div>
                  <dt className="text-xs text-muted-foreground">Generation</dt>
                  <dd>{reported.generation}</dd>
                </div>
              )}
              <div>
                <dt className="text-xs text-muted-foreground">ID</dt>
                <dd>
                  <CopyField label="Identifier" value={agent} hideLabel />
                </dd>
              </div>
            </dl>
          </Section>
        }
      />
      <YourAccess readings={readings} />
    </>
  );
}

/** The workspaces a bot's cluster reported a plugin state of, by name. */
function workspacesOf(plugins: BotPluginsData): string[] {
  const names = plugins.plugins.flatMap((p) =>
    p.states.map((state) => state.attachment),
  );
  return [...new Set(names)].sort();
}

/** The workspaces where the display plugin is applied, by name. */
function screenWorkspacesOf(plugins: BotPluginsData): string[] {
  const names = plugins.plugins
    .filter((p) => p.name === "display" && p.enabled)
    .flatMap((p) =>
      p.states
        .filter((st) => st.state === "Applied")
        .map((st) => st.attachment),
    );
  return [...new Set(names)].sort();
}

/** Where a bot garam holds a report of came from, said by what holds it. */
function origin(holder: Holder | null): string {
  if (holder === null) return "Nothing holds it yet.";
  return `Created by ${holder.name}'s control service.`;
}
