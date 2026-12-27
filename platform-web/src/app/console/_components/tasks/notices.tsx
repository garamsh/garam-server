"use client";

import { SoleOrg } from "./sole-org";
import { useRouter } from "next/navigation";
import { useCallback, useState, use } from "react";
import { InboxInitial } from "@garam/design/components/inbox";
import { NoticeList as ListedNotices } from "@garam/design/inbox/notice-list.tsx";
import { InboxListRow } from "@garam/design/inbox/row.tsx";
import { BotAvatar } from "@garam/design/components/bot-avatar";
import { lookOfAnswer } from "@garam/design/lib/bot-look";
import { Button } from "@garam/design/ui/button";
import { Check, ExternalLink } from "lucide-react";

import {
  answered,
  listMyNotices,
  markNoticesRead,
  telling,
  type NoticeList,
} from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { conversationHref, coworkHref } from "../cowork/links";
import { notifyFailure } from "../cowork/toasts";
import { UnreadLine } from "../unread-line";
import { useStatuses } from "../use-statuses";
import { merged, readEveryOrg } from "./every-org";
import { PartyFace } from "./party-face";
import { RowsLoading } from "./rows-loading";
import { usePolled } from "./use-polled";
import { When } from "./when";
import { IntentLink } from "../intent-link";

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
  // Read by the person and not yet said so by the server.
  const [marked, setMarked] = useState<ReadonlySet<string>>(new Set());
  const taken =
    kept?.notices.filter((one) => !one.read && marked.has(one.id)).length ?? 0;
  const data =
    kept && taken > 0
      ? {
          ...kept,
          notices: kept.notices.map((one) =>
            marked.has(one.id) ? { ...one, read: true } : one,
          ),
          unread: Math.max(0, kept.unread - taken),
        }
      : kept;
  return {
    ...polled,
    data,
    /** Marks it read at once, and takes that back where it fails. */
    markRead: (id: string, failed: () => void) => {
      setMarked((was) => new Set(was).add(id));
      telling(answered(markNoticesRead([id]))).then(
        () => polled.refresh(),
        () => {
          setMarked((was) => new Set([...was].filter((one) => one !== id)));
          failed();
        },
      );
    },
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
  only,
  mailed,
}: {
  notices: ReturnType<typeof useNotices>;
  /** The one organization to list, by its slug. */
  only?: string;
  /** Whether mail is listed under them, so the list is not empty. */
  mailed?: boolean;
}) {
  const sole = use(SoleOrg);
  const t = useTranslator();
  const router = useRouter();
  const { data, failure } = notices;
  const statusOf = useStatuses(
    data?.notices.flatMap((one) => (one.org ? [one.org] : [])) ?? [],
  );
  const read = (notice: Notice) => {
    if (notice.read) return;
    notices.markRead(notice.id, () => notifyFailure(t("tasks.markReadFailed")));
  };
  const row = (notice: Notice) => {
    const href = noticeHref(notice);
    const name = notice.by.name || t("tasks.unknownSender");
    return (
      <InboxListRow
        id={notice.id}
        href={href}
        link={IntentLink}
        open={href ? () => read(notice) : undefined}
        more={t("tasks.more.row")}
        actions={[
          ...(href
            ? [
                {
                  key: "cowork",
                  label: t("tasks.openInCowork"),
                  icon: ExternalLink,
                  quick: true,
                  run: () => {
                    read(notice);
                    router.push(href);
                  },
                },
              ]
            : []),
          ...(notice.read
            ? []
            : [
                {
                  key: "read",
                  label: t("tasks.markRead"),
                  icon: Check,
                  quick: true,
                  run: () => read(notice),
                },
              ]),
        ]}
        avatar={
          <PartyFace
            status={notice.org ? statusOf(notice.org, notice.by.id) : undefined}
            bot={notice.by.bot}
          >
            {notice.by.bot ? (
              <BotAvatar
                botId={notice.by.id}
                look={
                  notice.by.look
                    ? lookOfAnswer(notice.by.look, notice.by.id)
                    : undefined
                }
                size={36}
                className="shrink-0"
              />
            ) : (
              <InboxInitial name={name} />
            )}
          </PartyFace>
        }
        title={notice.title || t("tasks.untitled")}
        mark={notice.read ? undefined : t("tasks.markUnread")}
        time={<When value={notice.at} />}
        sender={name}
        organization={sole ? undefined : (notice.orgName ?? notice.org)}
        reason={t(`tasks.reason.${notice.kind}`)}
      />
    );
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
      <ListedNotices
        label={t("tasks.notifications")}
        loading={!failure && <RowsLoading />}
        empty={mailed ? undefined : t("tasks.noNotices")}
        // None of them waits for the person: a task that does is listed
        // with the tasks.
        headings={{ needsYou: "", earlier: t("tasks.earlier") }}
        rows={data?.notices
          .filter((one) => !only || one.org === only)
          .map((notice) => ({ key: notice.id, row: row(notice) }))}
      />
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
