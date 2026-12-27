"use client";

import { InboxTabs } from "@garam/design/inbox/heading.tsx";
import { useSearchParams } from "next/navigation";

import { useTranslator } from "@/lib/messages/locale-context";

import { OpenMenu } from "../../../_components/tasks/open-menu";
import { RowsLoading } from "../../../_components/tasks/rows-loading";

/** The Inbox's name and rows to come, drawn as soon as it is opened. */
export default function InboxLoading() {
  const t = useTranslator();
  const asked = useSearchParams();
  // The same lists the page opens on.
  const notices = asked.has("page") || asked.get("tab") === "notices";
  return (
    <div
      data-fill
      data-own-bar
      data-pinned
      className="flex h-dvh flex-col px-2 md:w-105 md:border-r"
    >
      <InboxTabs
        title={t("tasks.title")}
        label={t("tasks.tabs")}
        tabs={[
          { key: "tasks", label: t("tasks.tasks") },
          { key: "notices", label: t("tasks.notifications") },
        ]}
        lead={<OpenMenu />}
        shown={notices ? "notices" : "tasks"}
        show={() => {}}
      />
      <RowsLoading />
    </div>
  );
}
