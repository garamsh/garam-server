import {
  getOrg,
  lookupStatuses,
  lookupWorkBots,
  lookupWorkWaiting,
  type WorkBot,
} from "@/features/orgs";
import { StatusDot } from "@/components/status-dot";
import { CONSOLE_METADATA } from "@/lib/console-metadata";
import { botStatus } from "@/lib/bot-status-words";
import { readLocale } from "@/lib/locale-server";
import { translator, type Translate } from "@/lib/messages";

import { reportedState } from "../../../_components/agent-status";
import { shownState } from "../../../_components/bot-states";
import { EmptyState } from "../../../_components/empty-state";
import { PageHeader } from "../../../_components/page-header";
import { Section } from "../../../_components/section";
import { availabilityState } from "../connectors/services/[app]/[instance]/_components/declared-bot-state";
import { workBot, workRead } from "./_components/work-rows";
import { BotCell, WorkTable } from "./_components/work-table";
import { WorkUnread } from "./_components/work-unread";

/** Head metadata for the work route; Next.js reads it by name. */
export const metadata = CONSOLE_METADATA;

type Params = { params: Promise<{ org: string }> };

/**
 * What the organization's bots do together (garam ADR-0490): the tasks that
 * wait for a person, and below them each bot with its state and how many
 * tasks it finished in 30 days. Every member reads both. Which task a row is
 * of is the server's to tell. The organization is read for itself, so one the
 * caller cannot read answers 404 (ADR-0011).
 */
export default async function WorkPage({ params }: Params) {
  const { org } = await params;
  const [, waiting, bots, presence, locale] = await Promise.all([
    getOrg(org),
    lookupWorkWaiting(org),
    lookupWorkBots(org),
    lookupStatuses(org),
    readLocale(),
  ]);
  const t = translator(locale);
  const read = workRead(org, waiting);
  return (
    <div className="flex flex-col gap-8">
      <PageHeader title={t("console.menu.work")} />
      <Section region title={t("orgBots.work.waiting")}>
        {read.status !== "ok" ? (
          <WorkUnread
            status={read.status}
            subject={t("orgBots.work.waitingRead")}
            t={t}
          />
        ) : read.rows.length === 0 ? (
          <p className="text-muted-foreground">{t("orgBots.work.noneWaits")}</p>
        ) : (
          <WorkTable
            key={org}
            org={org}
            rows={read.rows}
            next={read.next}
            label={t("orgBots.work.waiting")}
          />
        )}
      </Section>
      <Section region title={t("orgBots.work.bots")}>
        {bots.status !== "ok" ? (
          <WorkUnread
            status={bots.status}
            subject={t("orgBots.work.botsRead")}
            t={t}
          />
        ) : bots.data.length === 0 ? (
          <EmptyState title={t("agentPage.list.empty")} />
        ) : (
          <div data-console-panel="">
            <table data-console-table="" aria-label={t("orgBots.work.bots")}>
              <colgroup>
                <col />
                <col className="w-[34%]" />
                <col className="w-24 md:w-[24%]" />
              </colgroup>
              <thead>
                <tr>
                  <th>{t("orgBots.work.bot")}</th>
                  <th>{t("orgBots.work.state")}</th>
                  <th>{t("orgBots.work.finished")}</th>
                </tr>
              </thead>
              <tbody>
                {bots.data.map((one) => (
                  <tr key={one.bot.id}>
                    <td>
                      <BotCell bot={workBot(org, one.bot)} />
                    </td>
                    <td>
                      <StatusDot
                        {...shownState(
                          stateOf(one, t),
                          presence,
                          one.bot.id,
                          t,
                        )}
                      />
                    </td>
                    <td className="tabular-nums">{one.finished}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Section>
    </div>
  );
}

/** A bot's one state, as the bots' own list derives it. */
function stateOf(bot: WorkBot, t: Translate) {
  const { provisioningState, runtimeState, availability } = bot;
  return provisioningState !== undefined && runtimeState !== undefined
    ? botStatus(reportedState({ provisioningState, runtimeState }), t)
    : availabilityState(availability ?? "unread", "", t);
}
