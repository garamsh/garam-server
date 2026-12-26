"use client";

import { InboxInitial } from "@garam/design/components/inbox";
import { NoticeList } from "@garam/design/inbox/notice-list.tsx";
import { InboxListRow } from "@garam/design/inbox/row.tsx";
import { SkillsProvider } from "@garam/design/skills/env.tsx";
import { SkillsWaitingRow } from "@garam/design/skills/waiting-row.tsx";
import { useContext } from "react";

import { useTranslator } from "@/lib/messages/locale-context";

import { useSkillsEnv } from "../skills/skills-port";
import { InboxContext, type Letter } from "./inbox-context";
import { When } from "./when";

/**
 * The organizations' requests for the person's bot, and members'
 * applications for the seats the person keeps, above everything else of
 * the notifications for as long as they wait for an answer.
 */
export function SeatRows({ letters }: { letters: readonly Letter[] }) {
  const t = useTranslator();
  const { opened, open } = useContext(InboxContext);
  const env = useSkillsEnv();
  if (letters.length === 0) return null;
  return (
    <NoticeList
      label={t("seat.title")}
      headings={{ needsYou: t("seat.inbox.needs"), earlier: "" }}
      rows={letters.map((one) => ({
        key: one.id,
        needsYou: true,
        row: one.skills ? (
          <SkillsProvider env={env}>
            <SkillsWaitingRow
              id={one.id}
              current={opened === one.id}
              open={(byPointer) => open(one, byPointer)}
              more={t("tasks.more.row")}
              bot={one.skills.bot}
              count={one.skills.count}
              organization={one.orgName}
              reason={t("seat.title")}
            />
          </SkillsProvider>
        ) : (
          <InboxListRow
            id={one.id}
            current={opened === one.id}
            open={(byPointer) => open(one, byPointer)}
            more={t("tasks.more.row")}
            avatar={<InboxInitial name={one.senderName} />}
            title={one.subject}
            time={one.sentAt ? <When value={one.sentAt} /> : undefined}
            sender={one.senderName}
            organization={one.orgName}
            reason={t("seat.title")}
          />
        ),
      }))}
    />
  );
}
