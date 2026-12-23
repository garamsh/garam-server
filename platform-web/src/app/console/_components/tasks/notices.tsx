"use client";

import Link from "next/link";
import { useCallback, useState } from "react";
import {
  InboxInitial,
  inboxRow,
  InboxRowBody,
} from "@garam/design/components/inbox";
import { BotAvatar } from "@garam/design/components/bot-avatar";
import { Button } from "@garam/design/ui/button";

import {
  answered,
  listMyNotices,
  markNoticesRead,
  telling,
  type NoticeList,
} from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { conversationHref, coworkHref } from "../cowork/links";
import { UnreadLine } from "../unread-line";
import { merged, readEveryOrg } from "./every-org";
import { RowsLoading } from "./rows-loading";
import { usePolled } from "./use-polled";
import { When } from "./when";

type Notice = NoticeList["notices"][number];

const noticePage = (token?: string, org?: string) =>
  answered(listMyNotices(token, org));

/**
 * The person's notices, as many pages of them as were asked for, with
 * those of the organizations `asked` for again.
 */
export function useNotices(every: number, asked: Set<string>) {
  const [pages, setPages] = useState(1);
  const read = useCallback(async () => {
    const read = await readEveryOrg(noticePage, pages, asked);
    const notices = merged(
      read.pages.flatMap((page) => page.notices),
      read.alone.flatMap((part) => part.pages.flatMap((page) => page.notices)),
      (notice) => notice.id,
      (a, b) => Date.parse(b.at) - Date.parse(a.at),
      read.gapped,
    );
    const unread = read.alone.reduce(
      (sum, part) => sum + part.pages[part.pages.length - 1].unread,
      read.pages[read.pages.length - 1].unread,
    );
    const { more, missed, outside } = read;
    return { notices, unread, more, missed, outside };
  }, [pages, asked]);
  const polled = usePolled(read, every);
  // What was listed stays on screen while more of it is read.
  const [kept, setKept] = useState(polled.data);
  if (polled.data && polled.data !== kept) setKept(polled.data);
  return {
    ...polled,
    data: kept,
    more: () => setPages(pages + 1),
    retry: (org?: string) => {
      if (org !== undefined) asked.add(org);
      polled.refresh();
    },
  };
}

/**
 * The address a notice leads to: the conversation it is about, or its
 * page. None for a page the person shares from their own PC.
 */
export function noticeHref({ org, page, share, comment }: Notice) {
  if (share) {
    return comment
      ? conversationHref({ share }, comment)
      : `/console/documents/${encodeURIComponent(share)}`;
  }
  if (!org || !page) return undefined;
  return comment
    ? conversationHref({ org, page }, comment)
    : coworkHref(org, page);
}

export function Notices({
  notices,
}: {
  notices: ReturnType<typeof useNotices>;
}) {
  const t = useTranslator();
  const { data, failure } = notices;
  const read = (notice: Notice) => {
    if (notice.read) return;
    // Unmarked, it stands as unread and is marked the next time.
    telling(answered(markNoticesRead([notice.id]))).catch(() => {});
  };
  return (
    <div className="flex min-w-0 flex-col">
      {!!failure && (
        <p role="status" className="px-3 py-2 text-sm text-muted-foreground">
          {t("tasks.noticesUnread")}
        </p>
      )}
      {data?.missed.map((one) => (
        <UnreadLine
          key={one.org}
          words={t("tasks.noticesOrgUnread", { name: one.name })}
          retry={t("tasks.retry")}
          retryName={t("tasks.retryOrg", { name: one.name })}
          again={() => notices.retry(one.org)}
        />
      ))}
      {data?.outside && (
        <UnreadLine
          words={t("tasks.noticesOutsideUnread")}
          retry={t("tasks.retry")}
          again={() => notices.retry()}
        />
      )}
      {!data && !failure && <RowsLoading />}
      {data?.notices.length === 0 && (
        <p role="note" className="px-3 py-2 text-sm text-muted-foreground">
          {t("tasks.noNotices")}
        </p>
      )}
      <ul aria-label={t("tasks.notifications")} className="flex flex-col">
        {data?.notices.map((notice) => {
          const href = noticeHref(notice);
          const name = notice.by.name || t("tasks.unknownSender");
          const body = (
            <InboxRowBody
              avatar={
                notice.by.bot ? (
                  <BotAvatar
                    botId={notice.by.id}
                    size={36}
                    className="shrink-0"
                  />
                ) : (
                  <InboxInitial name={name} />
                )
              }
              title={notice.title || t("tasks.untitled")}
              unread={!notice.read}
              titleMark={
                !notice.read && (
                  <span
                    role="img"
                    aria-label={t("tasks.markUnread")}
                    className="size-2 shrink-0 rounded-full bg-primary"
                  />
                )
              }
              time={<When value={notice.at} />}
              sender={name}
              organization={notice.orgName ?? notice.org}
              reason={t(`tasks.reason.${notice.kind}`)}
            />
          );
          return (
            <li key={notice.id}>
              {href ? (
                <Link
                  href={href}
                  onClick={() => read(notice)}
                  className={inboxRow}
                >
                  {body}
                </Link>
              ) : (
                <div className={inboxRow}>{body}</div>
              )}
            </li>
          );
        })}
      </ul>
      {data?.more && (
        <Button
          variant="ghost"
          size="sm"
          onClick={notices.more}
          className="self-start touch:h-11"
        >
          {t("tasks.more")}
        </Button>
      )}
    </div>
  );
}
