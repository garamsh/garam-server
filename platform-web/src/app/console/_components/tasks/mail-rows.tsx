"use client";

import { SoleOrg } from "./sole-org";
import { InboxInitial } from "@garam/design/components/inbox";
import { NoticeList } from "@garam/design/inbox/notice-list.tsx";
import { InboxListRow } from "@garam/design/inbox/row.tsx";
import { useContext, useEffect, use } from "react";

import { useTranslator } from "@/lib/messages/locale-context";

import { InboxContext, type Letter } from "./inbox-context";
import { When } from "./when";

/**
 * The organizations' mail in the Inbox: a row each among the earlier
 * notices, that opens beside the list.
 */
export function MailRows({ mail }: { mail: readonly Letter[] }) {
  const sole = use(SoleOrg);
  const t = useTranslator();
  const { only, noticed, opened, open, found } = useContext(InboxContext);
  useEffect(() => {
    const named = mail.find((one) => one.id === opened);
    if (named) found(named);
  }, [mail, opened, found]);
  return (
    <NoticeList
      label={t("orgMail.title")}
      headings={
        noticed ? undefined : { needsYou: "", earlier: t("tasks.earlier") }
      }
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
              organization={sole ? undefined : one.orgName}
              reason={t("orgMail.section")}
            />
          ),
        }))}
    />
  );
}
