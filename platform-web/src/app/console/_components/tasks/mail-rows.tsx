"use client";

import { InboxInitial } from "@garam/design/components/inbox";
import { NoticeList } from "@garam/design/inbox/notice-list.tsx";
import { InboxListRow } from "@garam/design/inbox/row.tsx";
import { useContext } from "react";

import { useTranslator } from "@/lib/messages/locale-context";

import { InboxContext, type Letter } from "./inbox-context";
import { When } from "./when";

/**
 * The organizations' mail in the Inbox: a row each, drawn as the other
 * rows are, that opens beside the list.
 */
export function MailRows({ mail }: { mail: readonly Letter[] }) {
  const t = useTranslator();
  const { only, opened, open } = useContext(InboxContext);
  return (
    <NoticeList
      label={t("orgMail.title")}
      rows={mail
        .filter((one) => !only || one.org.split("/").pop() === only)
        .map((one) => ({
          key: one.id,
          row: (
            <InboxListRow
              id={one.id}
              current={opened === one.id}
              open={(byPointer) => open(one, byPointer)}
              more={t("tasks.more.row")}
              avatar={<InboxInitial name={one.senderName} />}
              title={one.subject}
              time={<When value={one.sentAt} />}
              sender={one.senderName}
              organization={one.orgName}
            />
          ),
        }))}
    />
  );
}
