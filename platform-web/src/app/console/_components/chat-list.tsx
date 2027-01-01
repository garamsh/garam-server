"use client";

import { useRouter, useSearchParams } from "next/navigation";
import { useRef, useState, useTransition } from "react";

import { ChatList as SharedChatList } from "@garam/design/chat/list.tsx";
import { deleteChat, setChatSettings } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";
import { orElse } from "@/lib/unsent-action";

import { UnreadLine } from "./unread-line";
import { chatKind, chatTitle, onOwnPc } from "./chat-kind";
import { useChatStars } from "./chat-stars";
import { ChatFace, ChatPreviewRow, ChatSecondLine, When } from "./chat-rows";
import { IntentLink } from "./intent-link";
import { moreChats } from "./load-more-chats";
import { chatHref, orgHref } from "./navigation";
import type { ShellChat, ShellChats } from "./org-shell";
import { useStatuses } from "./use-statuses";

/**
 * The caller's chats, the latest first, with an unread count on each
 * (ADR-0276): under Chat in the sidebar's menu, the one on screen
 * marked, and given `preview` as the page's own list, with each chat's
 * last message. The first page is what the server read; "More chats"
 * reads the next by its cursor and adds it below. What was added stays
 * through a new read of the first page, whose rows lead: a chat both
 * hold is shown once, as the newer read has it. A row's menu names,
 * archives and deletes the chat, and the archived ones are listed in
 * their place while asked for (ADR-0413). The starred are listed first.
 */
export function ChatList({
  org,
  me,
  chats,
  preview = false,
  onNavigate,
}: {
  /** The organization on screen. */
  org: string;
  /** Whose stars these are; with none read, no chat is starred. */
  me: string | null;
  chats: ShellChats | null | undefined;
  /** Draws the page's list. */
  preview?: boolean;
  onNavigate?: () => void;
}) {
  const t = useTranslator();
  const open = useSearchParams().get("with");
  const current = open === null ? null : `${org}/${open}`;
  const [added, setAdded] = useState<{
    /** The first page these were added to. */
    after: ShellChats;
    /** Every row on show when the last page was added, and that page's. */
    rows: readonly ShellChat[];
    next: string | null;
    /** Where an organization read alone goes on. */
    alone: readonly { org: string; token: string }[];
    missed: ShellChats["missed"];
  } | null>(null);
  const router = useRouter();
  const stars = useChatStars(me ?? "");
  const [pending, start] = useTransition();
  const [failed, setFailed] = useState(false);
  const list = useRef<HTMLElement>(null);
  // Where focus goes once the dialog closes over deleted rows: the row
  // beside them, or with none, the list.
  const afterDelete = useRef<{ href: string | null }>(undefined);
  // An organization the newest read does not name, or whose chat the
  // caller may no longer read, leaves nothing behind.
  const member = (id: string) =>
    !chats?.denied.includes(id) &&
    (!chats?.orgs.length || chats.orgs.some((one) => one.org === id));
  const rows = joined(
    chats?.rows ?? [],
    (added?.rows ?? []).filter((chat) => member(chat.org)),
  );
  const statusOf = useStatuses(rows.map((chat) => chat.org));

  // Not read yet is not a read that failed.
  if (chats === undefined) return null;
  if (chats === null) {
    return (
      <p className="px-2 py-1.5 text-sm text-muted-foreground">
        {t("chat.listUnavailable")}
      </p>
    );
  }
  // A row that was added is read no more, so opening its chat, which
  // marks it read, is counted here.
  if (added?.rows.some((c) => keyOf(c) === current && c.unread > 0)) {
    setAdded({
      ...added,
      rows: added.rows.map((c) =>
        keyOf(c) === current ? { ...c, unread: 0 } : c,
      ),
    });
  }
  const next = added ? added.next : chats.next;
  const alone = (added?.alone ?? []).filter((one) => member(one.org));
  // What the pages added were without, and, once the first page is read
  // again, what that read is without: it answers for the first page only.
  const missed = !added
    ? chats.missed
    : added.after === chats
      ? added.missed
      : firstOfEach([
          ...chats.missed,
          ...added.missed.filter(
            (one) => one.token !== null && member(one.org),
          ),
        ]);

  const readPage = (token: string | null, of?: string) => {
    setFailed(false);
    start(async () => {
      const page = await orElse(moreChats(token, of), null);
      if (!page) {
        setFailed(true);
        return;
      }
      setAdded({
        after: chats,
        rows: joined(rows, page.rows),
        next: of ? next : page.next,
        alone: of
          ? [
              ...alone.filter((one) => one.org !== of),
              ...(page.next ? [{ org: of, token: page.next }] : []),
            ]
          : alone,
        missed: firstOfEach([
          ...missed.filter((one) => one.org !== of),
          ...page.missed,
        ]),
      });
    });
  };
  const more = next
    ? () => readPage(next)
    : alone.length > 0
      ? () => readPage(alone[0].token, alone[0].org)
      : null;

  // Every organization the person has is read or was denied.
  const sole = chats.orgs.length + chats.denied.length === 1;
  const orgs = new Map([
    ...chats.orgs.map((one) => [one.org, one.name] as const),
    ...rows.map((c) => [c.org, c.orgName] as const),
  ]);
  // A new read carries what was done to the first page's rows; the rows
  // added under it are read no more, so theirs is kept here.
  const amend = (chat: ShellChat, to: Partial<ShellChat> | null) =>
    setAdded(
      (was) =>
        was && {
          ...was,
          rows: was.rows.flatMap((c) =>
            keyOf(c) !== keyOf(chat) ? [c] : to ? [{ ...c, ...to }] : [],
          ),
        },
    );
  // The chat on screen leaves it once it is put away or deleted.
  const leave = (chats: readonly ShellChat[]) => {
    if (chats.some((c) => keyOf(c) === current))
      router.push(orgHref(org, "chat"));
  };
  const archiveThese = async (ones: ShellChat[], archived: boolean) => {
    let refused: string | undefined;
    const done: ShellChat[] = [];
    for (const one of ones) {
      const answer = await setChatSettings(one, { archived });
      if (answer.status === "error") {
        refused = answer.message;
        continue;
      }
      amend(one, { archived });
      done.push(one);
    }
    if (archived) leave(done);
    return refused;
  };
  const removeThese = async (ones: ShellChat[], shown: ShellChat[]) => {
    const left: ShellChat[] = [];
    let reason = "";
    for (const one of ones) {
      const answer = await deleteChat(one);
      if (answer.status === "error") {
        left.push(one);
        reason = answer.message;
      } else amend(one, null);
    }
    const gone = ones.filter((one) => !left.includes(one));
    if (gone.length > 0) {
      const went = new Set(gone.map(keyOf));
      const first = shown.findIndex((c) => went.has(keyOf(c)));
      const stays = (c: ShellChat) => !went.has(keyOf(c));
      const beside =
        shown.slice(first + 1).find(stays) ??
        shown.slice(0, first).findLast(stays);
      afterDelete.current = {
        href: beside ? chatHref(beside.org, beside.with) : null,
      };
    }
    leave(gone);
    return { left, reason };
  };

  // The first starred first, then the others as they stand.
  const rank = (chat: ShellChat) => {
    const at = me ? stars.all.indexOf(chat.with) : -1;
    return at < 0 ? stars.all.length : at;
  };
  const listed = [...rows]
    .sort((x, y) => rank(x) - rank(y))
    .map((chat) => {
      const title = chatTitle(chat, t);
      const status = statusOf(chat.org, chat.with);
      return {
        chat,
        id: keyOf(chat),
        name: title,
        face: (
          <ChatFace grn={chat.with} name={title} size={28} status={status} />
        ),
        when: chat.at && <When at={chat.at} read={chats.read} />,
        unread: chat.unread,
        org: { id: chat.org, name: chat.orgName },
        under: () => <ChatSecondLine chat={chat} sole={sole} />,
        off: status === "offline",
        archived: !!chat.archived,
        // Only a chat with a bot is deleted: one between members is the
        // other's too.
        deletable: chatKind(chat.with) === "agent",
        named: chat.named,
        own: chatTitle({ ...chat, named: undefined }, t),
        favorite: !!me && stars.all.includes(chat.with),
        star: me
          ? {
              on: stars.all.includes(chat.with),
              label: t(
                stars.all.includes(chat.with) ? "chat.unstar" : "chat.star",
              ),
              toggle: () => stars.toggle(chat.with),
            }
          : undefined,
      };
    });

  return (
    <SharedChatList
      chats={listed}
      listRef={list}
      open={current ?? undefined}
      openOrg={open === null ? undefined : org}
      orgs={[...orgs].map(([id, name]) => ({ id, name }))}
      filterAsMenu={!preview}
      draw={
        preview
          ? (row) => (
              <ChatPreviewRow
                chat={row.chat}
                status={statusOf(row.chat.org, row.chat.with)}
                read={chats.read}
                sole={sole}
              />
            )
          : undefined
      }
      row={(row, { className, current, children }) => (
        <IntentLink
          href={chatHref(row.chat.org, row.chat.with)}
          onClick={onNavigate}
          aria-current={current ? "page" : undefined}
          className={className}
        >
          {children}
        </IntentLink>
      )}
      notices={missed.map((one) => (
        <UnreadLine
          key={one.org}
          className={preview ? "mx-4 mb-1" : "mx-2 mb-1"}
          words={t("chat.orgUnread", { name: one.name })}
          retry={t("chat.orgRetry")}
          retryName={t("chat.orgRetryNamed", { name: one.name })}
          disabled={pending}
          again={() => readPage(one.token, one.org)}
        />
      ))}
      orgNone={t("chat.orgNone")}
      more={{
        load: more ?? undefined,
        pending,
        failed,
        words: { more: t("chat.moreChats"), failed: t("chat.moreFailed") },
      }}
      onDeleteClosed={() => {
        const to = afterDelete.current;
        if (!to) return;
        afterDelete.current = undefined;
        // After the dialog's own return of focus, to a button now gone.
        setTimeout(() => {
          const row =
            to.href &&
            list.current?.querySelector<HTMLElement>(`a[href="${to.href}"]`);
          (row || list.current)?.focus();
        });
      }}
      port={{
        rename: async (row, name) => {
          const answer = await setChatSettings(row.chat, { name });
          if (answer.status === "error") return answer.message;
          amend(row.chat, { named: name || undefined });
          return undefined;
        },
        archive: (these, archived) =>
          archiveThese(
            these.map((row) => row.chat),
            archived,
          ),
        removeLine: (these) =>
          these.some((row) => onOwnPc(row.chat.with))
            ? t("chat.deleteLinePc")
            : t("chat.deleteLine"),
        remove: async (these, shown) => {
          const { left, reason } = await removeThese(
            these.map((row) => row.chat),
            shown.map((row) => row.chat),
          );
          const stayed = these.filter((row) => left.includes(row.chat));
          if (stayed.length === 0) return { left: stayed };
          return {
            left: stayed,
            failure:
              stayed.length > 1
                ? t("chat.deleteSomeFailed", { count: stayed.length })
                : t("chat.deleteFailed", { reason }),
          };
        },
      }}
      words={{
        list: t("chat.list"),
        chats: t("chat.chats"),
        archived: t("chat.archived"),
        favorites: t("chat.favorites"),
        starred: t("chat.starred"),
        unread: (count) => t("chat.unread", { count }),
        more: (name) => t("chat.manage", { name }),
        rename: t("chat.rename"),
        archive: t("chat.archive"),
        unarchive: t("chat.unarchive"),
        select: t("chat.select"),
        remove: t("chat.delete"),
        picked: (count) => t("chat.picked", { count }),
        cancel: t("chat.cancel"),
        name: t("chat.name"),
        save: t("chat.save"),
        deleteTitle: (name) => t("chat.deleteTitle", { name }),
        deleteTitleMany: (count) => t("chat.deleteTitleMany", { count }),
        deletedTitle: t("chat.deletedTitle"),
        deletedTitleMany: (count) => t("chat.deletedTitleMany", { count }),
        deleting: t("chat.deleting"),
        ok: t("chat.ok"),
        orgFilter: t("chat.orgFilter"),
        orgAll: t("chat.orgAll"),
        orgAllShort: t("chat.orgAllShort"),
      }}
    />
  );
}

/** The first that names each organization: the earliest read covers more. */
function firstOfEach(missed: ShellChats["missed"]): ShellChats["missed"] {
  return missed.filter(
    (one, at) => missed.findIndex((other) => other.org === one.org) === at,
  );
}

const keyOf = (chat: ShellChat) => `${chat.org}/${chat.with}`;

/**
 * The rows of both lists, a chat both hold as the first has it, the
 * latest first: an organization read again brings rows of any age.
 */
function joined(
  first: readonly ShellChat[],
  after: readonly ShellChat[],
): ShellChat[] {
  const held = new Set(first.map(keyOf));
  return [...first, ...after.filter((chat) => !held.has(keyOf(chat)))].sort(
    (x, y) => Date.parse(y.at ?? "0") - Date.parse(x.at ?? "0"),
  );
}
