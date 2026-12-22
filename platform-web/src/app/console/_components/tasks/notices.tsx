"use client";

import Link from "next/link";
import { useCallback, useState } from "react";
import { Button } from "@garam/design/ui/button";

import { LocalTime } from "@/components/local-time";
import {
  answered,
  listMyNotices,
  markNoticesRead,
  telling,
  type NoticeList,
} from "@/features/orgs/actions";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";

import { conversationHref, coworkHref } from "../cowork/links";
import { usePolled } from "./use-polled";

type Notice = NoticeList["notices"][number];

/** The person's notices, as many pages of them as were asked for. */
export function useNotices(every: number) {
  const [pages, setPages] = useState(1);
  const read = useCallback(async () => {
    const notices: Notice[] = [];
    let token: string | undefined;
    let unread = 0;
    for (let page = 0; page < pages; page++) {
      const list = await answered(listMyNotices(token));
      notices.push(...list.notices);
      unread = list.unread;
      token = list.nextPageToken;
      if (token === undefined) break;
    }
    return { notices, unread, more: token !== undefined };
  }, [pages]);
  const polled = usePolled(read, every);
  // What was listed stays on screen while more of it is read.
  const [kept, setKept] = useState(polled.data);
  if (polled.data && polled.data !== kept) setKept(polled.data);
  return { ...polled, data: kept, more: () => setPages(pages + 1) };
}

/**
 * The address a notice leads to: the conversation it is about, or its
 * page. None for a page the person shares from their own PC.
 */
export function noticeHref({ org, page, share, comment }: Notice) {
  if (share) {
    return comment
      ? conversationHref({ share }, comment)
      : `/console/shared/${encodeURIComponent(share)}`;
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
  const locale = useLocale();
  const { data, failure } = notices;
  const read = (notice: Notice) => {
    if (notice.read) return;
    // Unmarked, it stands as unread and is marked the next time.
    telling(answered(markNoticesRead([notice.id]))).catch(() => {});
  };
  return (
    <div className="flex min-w-0 flex-col gap-2">
      {!!failure && (
        <p role="status" className="text-sm text-muted-foreground">
          {t("tasks.noticesUnread")}
        </p>
      )}
      {data?.notices.length === 0 && (
        <p role="note" className="text-sm text-muted-foreground">
          {t("tasks.noNotices")}
        </p>
      )}
      <ul aria-label={t("tasks.notifications")} className="flex flex-col">
        {data?.notices.map((notice) => {
          const href = noticeHref(notice);
          const body = (
            <>
              <span
                className={
                  notice.read
                    ? "max-w-full wrap-anywhere"
                    : "max-w-full font-semibold wrap-anywhere"
                }
              >
                {notice.title || t("tasks.untitled")}
              </span>
              <span className="flex max-w-full flex-wrap gap-x-2 text-xs text-muted-foreground wrap-anywhere">
                <span>{notice.by.name || t("tasks.unknownSender")}</span>
                <span>{notice.orgName ?? notice.org}</span>
                <span>{t(`tasks.reason.${notice.kind}`)}</span>
                <LocalTime value={notice.at} locale={locale} />
                {!notice.read && <span>{t("tasks.markUnread")}</span>}
              </span>
            </>
          );
          const row =
            "flex w-full min-w-0 flex-col gap-1 rounded-md px-3 py-2 text-left";
          return (
            <li key={notice.id}>
              {href ? (
                <Link
                  href={href}
                  onClick={() => read(notice)}
                  className={`${row} outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50`}
                >
                  {body}
                </Link>
              ) : (
                <div className={row}>{body}</div>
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
          className="self-start"
        >
          {t("tasks.more")}
        </Button>
      )}
    </div>
  );
}
