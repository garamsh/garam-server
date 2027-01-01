import type { Translate } from "@/lib/messages";

import { Section } from "../../../../../_components/section";
import type { WorkRead } from "../../../work/_components/work-rows";
import { WorkUnread } from "../../../work/_components/work-unread";
import { WorkTable } from "../../../work/_components/work-table";

/** What the bot finished in 30 days, each with what it finished it with. */
export function FinishedTasks({
  org,
  bot,
  read,
  t,
}: {
  org: string;
  bot: string;
  read: WorkRead;
  t: Translate;
}) {
  return (
    <Section region title={t("orgBots.work.finishedTitle")}>
      {read.status !== "ok" ? (
        <WorkUnread
          status={read.status}
          subject={t("orgBots.work.finishedRead")}
          t={t}
        />
      ) : read.rows.length === 0 ? (
        <p className="text-muted-foreground">
          {t("orgBots.work.noneFinished")}
        </p>
      ) : (
        <WorkTable
          org={org}
          bot={bot}
          rows={read.rows}
          next={read.next}
          label={t("orgBots.work.finishedTitle")}
        />
      )}
    </Section>
  );
}
