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
  lookupAgentSupervisors,
  lookupAgents,
  lookupOperators,
  lookupPresence,
  slugFromGrn,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import type { Replaces } from "../../../../_components/approve-host-dialog";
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
import { BotMenu } from "./_components/bot-menu";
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
  const self = { type: "agent", id: agent } as const;
  // Started before the page's own reads, so it runs beside them.
  const access = readAccess(org, [
    {
      key: "enroll",
      label: "Move it to another PC or stop it there",
      check: { action: "iam:bot.enroll", resource: self },
    },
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
    supervisors,
    events,
    presence,
    readings,
  ] = await Promise.all([
    getOrg(org),
    lookupAgents(org),
    lookupOperators(org),
    listHostedOperators(org),
    lookupAgentSupervisors(org),
    lookupAgentEvents(org, agent),
    lookupPresence(org),
    access,
  ]);

  const t = translator(await readLocale());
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
  const held = holderOf(
    reported,
    new Map(listed.map((operator) => [operator.grn, operator.name])),
  );
  // Its place has a page only where it is a cluster the caller can list.
  const place = listed.find(
    (operator) => operator.grn === reported.assignment?.assigneeGrn,
  );

  // The PC holding it, where one does and the list of PCs was read.
  const pc =
    held?.kind === "host" && supervisors.status === "ok"
      ? supervisors.data.find(
          (supervisor) => supervisor.grn === reported.assignment?.assigneeGrn,
        )
      : undefined;
  // A PC is named as it joined, here and in the menu.
  const holder = held && pc ? { ...held, name: pc.hostName } : held;

  const denied = decisions.get("enroll") === "denied";

  const tabs: DetailTab[] = [
    {
      value: "overview",
      label: "Overview",
      content: (
        <div className="flex flex-col gap-4">
          <p className="text-muted-foreground">{origin(holder)}</p>
          <BotEventsCard events={events.status === "ok" ? events.data : null} />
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
              move={moveOf(
                agentGrn,
                name,
                holder,
                reported.assignment?.assigneeGrn,
                denied,
              )}
              stop={
                pc?.state === "active"
                  ? {
                      supervisor: slugFromGrn(pc.grn),
                      hostName: pc.hostName,
                      denied: denied ? "No policy lets you manage PCs." : null,
                    }
                  : undefined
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
          />
        }
        tabs={tabs}
        aside={
          <Section className="rounded-xl border bg-card p-4" title="Details">
            <dl className="flex flex-col gap-3">
              <div>
                <dt className="text-xs text-muted-foreground">Runs on</dt>
                <dd className="wrap-anywhere">
                  {holder === null
                    ? "Nowhere yet"
                    : pc?.state === "revoked"
                      ? `${holder.name} (stopped)`
                      : holder.name}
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

/**
 * Moving a bot to another PC (ADR-0082): for one a PC holds, an approval
 * for a new PC naming the assignment this page read, so garam refuses it
 * if the bot has moved since. One an operator holds is moved through its
 * control service (ADR-0107), which the console does not reach, so the
 * item stays, inactive, with that reason (ADR-0113), as it does where
 * nothing holds it or the server denies it.
 */
function moveOf(
  agentGrn: string,
  agentName: string,
  holder: Holder | null,
  assigneeGrn: string | undefined,
  denied: boolean,
): { replaces: Replaces } | { reason: string } {
  if (holder === null || assigneeGrn === undefined) {
    return { reason: "Nothing runs it yet." };
  }
  if (holder.kind === "operator") {
    return { reason: `${holder.name}'s control service moves this bot.` };
  }
  if (denied) return { reason: "No policy lets you move this bot." };
  return {
    replaces: {
      agentGrn,
      assigneeGrn,
      epoch: holder.epoch,
      agentName,
      hostName: holder.name,
    },
  };
}

/** Where a bot garam holds a report of came from, said by what holds it. */
function origin(holder: Holder | null): string {
  if (holder === null) return "Nothing holds it yet.";
  return holder.kind === "operator"
    ? `Created by ${holder.name}'s control service.`
    : `Joined from the PC ${holder.name}.`;
}
