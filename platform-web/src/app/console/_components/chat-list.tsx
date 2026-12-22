"use client";

import { useSearchParams } from "next/navigation";
import { ChevronDown, TriangleAlert } from "lucide-react";
import { useState, useTransition } from "react";

import { UnreadDot } from "@garam/design/components/unread-dot";
import { Button } from "@garam/design/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import { useTranslator } from "@/lib/messages/locale-context";

import { ChatPreviewRow, ChatRow, OrgMark } from "./chat-rows";
import { moreChats } from "./load-more-chats";
import type { ShellChat, ShellChats } from "./org-shell";
import { useStatuses } from "./use-statuses";

/**
 * The caller's chats, the latest first, with an unread count on each
 * (ADR-0276): under Chat in the sidebar's menu, the one on screen
 * marked, and given `preview` as the page's own list, with each chat's
 * last message. The first page is what the server read; "More chats"
 * reads the next by its cursor and adds it below. What was added stays
 * through a new read of the first page, whose rows lead: a chat both
 * hold is shown once, as the newer read has it.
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
    /** Every row on show when the last page was added, and that page's. */
    rows: readonly ShellChat[];
    next: string | null;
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
  const [pending, start] = useTransition();
  const [failed, setFailed] = useState(false);
  const rows = joined(chats?.rows ?? [], added?.rows ?? []);
  const statusOf = useStatuses(rows.map((chat) => chat.org));

  if (!chats) {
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
  // One that a later read answered is missing no more.
  const missed = (added ? added.missed : chats.missed).filter(
    (one) => !chats.rows.some((chat) => chat.org === one.org),
  );

  const readPage = (token: string | null, again?: string) => {
    setFailed(false);
    start(async () => {
      const page = await moreChats(token, again);
      if (!page) {
        setFailed(true);
        return;
      }
      setAdded({
        rows: joined(rows, page.rows),
        next: again ? next : page.next,
        missed: again
          ? [...missed.filter((one) => one.org !== again), ...page.missed]
          : page.missed,
      });
    });
  };

  // The organizations the listed chats are of, by name; a choice is
  // offered only where it would leave some out.
  const orgs = [...new Map(rows.map((c) => [c.org, c.orgName]))].sort((x, y) =>
    x[1].localeCompare(y[1]),
  );
  const chosen = orgs.length > 1 ? orgs.find(([id]) => id === only) : undefined;
  const shown = chosen ? rows.filter((c) => c.org === chosen[0]) : rows;
  const hidden = rows.reduce(
    (sum, c) => sum + (shown.includes(c) ? 0 : c.unread),
    0,
  );

  return (
    <nav
      aria-label={t("chat.list")}
      className="flex flex-col [--status-surface:var(--sidebar)]"
    >
      {orgs.length > 1 && (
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
                <span className="truncate">
                  {chosen?.[1] ?? t("chat.orgAll")}
                </span>
                <ChevronDown aria-hidden />
                {hidden > 0 && (
                  <UnreadDot label={t("chat.unread", { count: hidden })} />
                )}
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start" className="w-64">
              <DropdownMenuRadioGroup
                value={chosen?.[0] ?? ""}
                onValueChange={(id) => setOnly(id || undefined)}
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
      )}
      <ul className="flex flex-col gap-px">
        {shown.map((chat) =>
          preview ? (
            <ChatPreviewRow
              key={keyOf(chat)}
              chat={chat}
              status={statusOf(chat.org, chat.with)}
              read={chats.read}
            />
          ) : (
            <ChatRow
              key={keyOf(chat)}
              chat={chat}
              current={keyOf(chat) === current}
              status={statusOf(chat.org, chat.with)}
              read={chats.read}
              onNavigate={onNavigate}
            />
          ),
        )}
      </ul>
      {missed.map((one) => (
        <p
          key={one.org}
          role="status"
          className="flex items-center gap-2 px-2 py-1 text-xs text-muted-foreground"
        >
          <TriangleAlert aria-hidden className="size-4 shrink-0 text-warn" />
          <span className="min-w-0 flex-1 break-keep wrap-anywhere">
            {t("chat.orgUnread", { name: one.name })}
          </span>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="max-md:h-11"
            disabled={pending}
            onClick={() => readPage(one.token, one.org)}
          >
            {t("chat.orgRetry")}
          </Button>
        </p>
      ))}
      {next && (
        <Button
          type="button"
          variant="ghost"
          className="justify-start px-2 text-muted-foreground max-md:h-11"
          disabled={pending}
          onClick={() => readPage(next)}
        >
          {t("chat.moreChats")}
        </Button>
      )}
      {failed && (
        <p role="alert" className="px-2 text-sm text-muted-foreground">
          {t("chat.moreFailed")}
        </p>
      )}
    </nav>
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
