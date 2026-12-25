"use client";

import { useRouter, useSearchParams } from "next/navigation";
import { ChevronDown } from "lucide-react";
import { useEffect, useRef, useState, useTransition } from "react";

import {
  ArchiveFilter,
  ChatSelectionBar,
  DeleteChatDialog,
  ManagedChatRow,
  RenameChatDialog,
} from "@garam/design/chat/manage.tsx";
import { UnreadDot } from "@garam/design/components/unread-dot";
import { Button } from "@garam/design/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import { deleteChat, setChatSettings } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { UnreadLine } from "./unread-line";
import { chatKind, chatTitle, onOwnPc } from "./chat-kind";
import { ChatPreviewRow, ChatRow, OrgMark } from "./chat-rows";
import { moreChats } from "./load-more-chats";
import { chatHref, orgHref } from "./navigation";
import type { ShellChat, ShellChats } from "./org-shell";
import { useStatuses } from "./use-statuses";

/** As long as a chat's name may be. */
const CHAT_NAME = 80;

/**
 * The caller's chats, the latest first, with an unread count on each
 * (ADR-0276): under Chat in the sidebar's menu, the one on screen
 * marked, and given `preview` as the page's own list, with each chat's
 * last message. The first page is what the server read; "More chats"
 * reads the next by its cursor and adds it below. What was added stays
 * through a new read of the first page, whose rows lead: a chat both
 * hold is shown once, as the newer read has it. A row's menu names,
 * archives and deletes the chat, and the archived ones are listed in
 * their place while asked for (ADR-0413).
 */
export function ChatList({
  org,
  chats,
  preview = false,
  onNavigate,
}: {
  /** The organization on screen. */
  org: string;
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
  const [only, setOnly] = useState<string>();
  // A chat that opens outside the chosen organization brings every
  // organization back, so its row is listed.
  const [seen, setSeen] = useState(current);
  if (seen !== current) {
    setSeen(current);
    if (only && open !== null && only !== org) setOnly(undefined);
  }
  const router = useRouter();
  const [inArchive, setInArchive] = useState(false);
  // The chats picked, while picking.
  const [picked, setPicked] = useState<ReadonlySet<string>>();
  const [naming, setNaming] = useState<ShellChat>();
  const [removing, setRemoving] = useState<ShellChat[]>();
  const [refused, setRefused] = useState<string>();
  const [pending, start] = useTransition();
  const [failed, setFailed] = useState(false);
  const list = useRef<HTMLElement>(null);
  // Where focus goes once the dialog closes over deleted rows: the row
  // beside them, or with none, the list.
  const afterDelete = useRef<{ href: string | null }>(undefined);
  useEffect(() => {
    const to = afterDelete.current;
    if (removing || !to) return;
    afterDelete.current = undefined;
    // After the dialog's own return of focus, to a button now gone.
    setTimeout(() => {
      const row =
        to.href &&
        list.current?.querySelector<HTMLElement>(`a[href="${to.href}"]`);
      (row || list.current)?.focus();
    });
  }, [removing]);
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
      const page = await moreChats(token, of);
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

  // The organizations the list is of, by name; a choice is offered only
  // where it would leave some out.
  const orgs = [
    ...new Map([
      ...chats.orgs.map((one) => [one.org, one.name] as const),
      ...rows.map((c) => [c.org, c.orgName] as const),
    ]),
  ].sort((x, y) => x[1].localeCompare(y[1]));
  const chosen = orgs.length > 1 ? orgs.find(([id]) => id === only) : undefined;
  // With nothing archived there is no archive to be in.
  const anyArchived = rows.some((c) => c.archived);
  // A page not read yet may hold one, so the archive is offered then too.
  const mayArchive = anyArchived || more !== null;
  const archive = inArchive && mayArchive;
  const shown = rows.filter(
    (c) => !!c.archived === archive && (!chosen || c.org === chosen[0]),
  );
  const marked = shown.filter((c) => picked?.has(keyOf(c)));
  const stopPicking = () => setPicked(undefined);
  const flip = (key: string) =>
    setPicked((was) => {
      const next = new Set(was);
      if (!next.delete(key)) next.add(key);
      return next;
    });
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
  const archiveThese = async (ones: ShellChat[]) => {
    setRefused(undefined);
    stopPicking();
    const done: ShellChat[] = [];
    for (const one of ones) {
      const answer = await setChatSettings(one, { archived: !archive });
      if (answer.status === "error") {
        setRefused(answer.message);
        continue;
      }
      amend(one, { archived: !archive });
      done.push(one);
    }
    if (!archive) leave(done);
  };
  const removeThese = async (ones: ShellChat[]) => {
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
    stopPicking();
    if (left.length === 0) return;
    // Confirming again goes on with what did not go.
    setRemoving(left);
    return {
      failure:
        left.length > 1
          ? t("chat.deleteSomeFailed", { count: left.length })
          : t("chat.deleteFailed", { reason }),
    };
  };
  // Only a chat with a bot is deleted: one between members is the
  // other's too.
  const deletable = (chat: ShellChat) => chatKind(chat.with) === "agent";
  const remove = (ones: ShellChat[]) => {
    const some = ones.filter(deletable);
    if (some.length > 0) setRemoving(some);
  };

  return (
    <nav
      ref={list}
      tabIndex={-1}
      aria-label={t("chat.list")}
      className="flex flex-col rounded-md outline-none [--status-surface:var(--sidebar)] focus-visible:ring-3 focus-visible:ring-ring/50"
    >
      {orgs.length > 1 && (
        <OrgFilter
          orgs={orgs}
          rows={rows}
          shown={shown}
          chosen={chosen}
          choose={setOnly}
        />
      )}
      {missed.map((one) => (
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
      {picked && (
        <ChatSelectionBar
          count={marked.length}
          words={{
            count: (count) => t("chat.picked", { count }),
            archive: t("chat.archive"),
            unarchive: t("chat.unarchive"),
            remove: t("chat.delete"),
            cancel: t("chat.cancel"),
          }}
          archived={archive}
          archive={() => void archiveThese(marked)}
          remove={() => remove(marked)}
          cancel={stopPicking}
        />
      )}
      {refused && (
        <p role="alert" className="px-2 py-1 text-xs text-danger">
          {refused}
        </p>
      )}
      <ul
        aria-label={archive ? t("chat.archived") : t("chat.chats")}
        className="flex flex-col gap-px"
      >
        {shown.map((chat) => {
          const key = keyOf(chat);
          return (
            <ManagedChatRow
              key={key}
              name={chatTitle(chat, t)}
              words={{
                more: (name) => t("chat.manage", { name }),
                rename: t("chat.rename"),
                archive: t("chat.archive"),
                unarchive: t("chat.unarchive"),
                select: t("chat.select"),
                remove: t("chat.delete"),
              }}
              archived={archive}
              selection={
                picked && {
                  picked: picked.has(key),
                  toggle: () => flip(key),
                }
              }
              rename={() => setNaming(chat)}
              archive={() => void archiveThese([chat])}
              remove={deletable(chat) ? () => remove([chat]) : undefined}
              select={() => flip(key)}
            >
              {preview ? (
                <ChatPreviewRow
                  chat={chat}
                  status={statusOf(chat.org, chat.with)}
                  read={chats.read}
                />
              ) : (
                <ChatRow
                  chat={chat}
                  current={key === current}
                  status={statusOf(chat.org, chat.with)}
                  read={chats.read}
                  onNavigate={onNavigate}
                />
              )}
            </ManagedChatRow>
          );
        })}
      </ul>
      {chosen && !archive && shown.length === 0 && (
        <p role="note" className="px-2 py-1.5 text-sm text-muted-foreground">
          {t("chat.orgNone")}
        </p>
      )}
      {shown.length === 0 && more && !pending && !failed && (
        <ReadOn more={more} />
      )}
      {more && (
        <Button
          type="button"
          variant="ghost"
          className="justify-start px-2 text-muted-foreground max-md:h-11"
          disabled={pending}
          onClick={more}
        >
          {t("chat.moreChats")}
        </Button>
      )}
      {failed && (
        <p role="alert" className="px-2 text-sm text-muted-foreground">
          {t("chat.moreFailed")}
        </p>
      )}
      {mayArchive && (
        <div className="flex px-2 py-1">
          <ArchiveFilter
            label={t("chat.archived")}
            on={archive}
            toggle={() => {
              setInArchive(!archive);
              stopPicking();
            }}
          />
        </div>
      )}
      {naming && (
        <RenameChatDialog
          words={{
            title: t("chat.rename"),
            field: t("chat.name"),
            save: t("chat.save"),
            cancel: t("chat.cancel"),
          }}
          name={naming.named ?? ""}
          placeholder={chatTitle({ ...naming, named: undefined }, t)}
          maxLength={CHAT_NAME}
          save={async (name) => {
            const answer = await setChatSettings(naming, { name });
            if (answer.status === "error") return answer.message;
            amend(naming, { named: name || undefined });
            return undefined;
          }}
          close={() => setNaming(undefined)}
        />
      )}
      {removing && (
        <DeleteChatDialog
          words={{
            title:
              removing.length === 1
                ? t("chat.deleteTitle", { name: chatTitle(removing[0], t) })
                : t("chat.deleteTitleMany", { count: removing.length }),
            line: removing.some((c) => onOwnPc(c.with))
              ? t("chat.deleteLinePc")
              : t("chat.deleteLine"),
            action: t("chat.delete"),
            working: t("chat.deleting"),
            cancel: t("chat.cancel"),
            done: t("chat.ok"),
          }}
          confirm={() => removeThese(removing)}
          close={() => setRemoving(undefined)}
        />
      )}
    </nav>
  );
}

/**
 * Reads the next page where those read hold nothing to list, as when
 * every chat of the first page is archived.
 */
function ReadOn({ more }: { more: () => void }) {
  const read = useRef(more);
  useEffect(() => read.current(), []);
  return null;
}

/** Above this many, the organizations are one button's menu. */
const CHIPS = 4;

/**
 * Narrows the list to one organization; it chooses no space
 * (ADR-0398). A few organizations are chips, more are one button.
 */
function OrgFilter({
  orgs,
  rows,
  shown,
  chosen,
  choose,
}: {
  orgs: readonly (readonly [string, string])[];
  rows: readonly ShellChat[];
  shown: readonly ShellChat[];
  chosen?: readonly [string, string];
  choose: (org: string | undefined) => void;
}) {
  const t = useTranslator();
  // What the choice leaves out of sight and unread.
  const hidden = (org?: string) =>
    rows.reduce(
      (sum, c) =>
        sum + (shown.includes(c) || (org && c.org !== org) ? 0 : c.unread),
      0,
    );
  const dot = (count: number) =>
    count > 0 && <UnreadDot label={t("chat.unread", { count })} />;

  if (orgs.length <= CHIPS) {
    return (
      <div
        role="group"
        aria-label={t("chat.orgFilter")}
        className="flex flex-wrap gap-1 px-2 py-1"
      >
        {[undefined, ...orgs].map((one) => (
          <Button
            key={one?.[0] ?? ""}
            type="button"
            size="sm"
            variant={chosen?.[0] === one?.[0] ? "secondary" : "outline"}
            className="max-w-full min-w-0 rounded-full max-md:h-11"
            aria-pressed={chosen?.[0] === one?.[0]}
            onClick={() => choose(one?.[0])}
          >
            {one && <OrgMark id={one[0]} name={one[1]} />}
            <span className="truncate">
              {one ? one[1] : t("chat.orgAllShort")}
            </span>
            {one && dot(hidden(one[0]))}
          </Button>
        ))}
      </div>
    );
  }
  return (
    <div className="flex px-2 py-1">
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            type="button"
            size="sm"
            variant="secondary"
            className="max-w-full rounded-full max-md:h-11"
          >
            {chosen && <OrgMark id={chosen[0]} name={chosen[1]} />}
            <span className="truncate">{chosen?.[1] ?? t("chat.orgAll")}</span>
            <ChevronDown aria-hidden />
            {dot(hidden())}
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="w-64">
          <DropdownMenuRadioGroup
            value={chosen?.[0] ?? ""}
            onValueChange={(id) => choose(id || undefined)}
          >
            <DropdownMenuRadioItem value="">
              {t("chat.orgAll")}
            </DropdownMenuRadioItem>
            {orgs.map(([id, name]) => (
              <DropdownMenuRadioItem key={id} value={id}>
                <OrgMark id={id} name={name} />
                <span className="min-w-0 flex-1 truncate">{name}</span>
              </DropdownMenuRadioItem>
            ))}
          </DropdownMenuRadioGroup>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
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
