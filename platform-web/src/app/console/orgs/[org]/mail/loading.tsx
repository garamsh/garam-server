"use client";

import { InboxTabs } from "@garam/design/inbox/heading.tsx";

import { useTranslator } from "@/lib/messages/locale-context";

import { RowsLoading } from "../../../_components/tasks/rows-loading";

/** The Inbox's name and rows to come, drawn as soon as it is opened. */
export default function InboxLoading() {
  const t = useTranslator();
  return (
    <div className="flex flex-col px-2 md:w-105">
      <InboxTabs
        title={t("tasks.title")}
        label={t("tasks.tabs")}
        tabs={[
          { key: "tasks", label: t("tasks.tasks") },
          { key: "notices", label: t("tasks.notifications") },
        ]}
        shown="tasks"
        show={() => {}}
      />
      <RowsLoading />
    </div>
  );
}
