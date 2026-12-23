"use client";

import { useSearchParams } from "next/navigation";
import { ChevronDown } from "lucide-react";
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

import { UnreadLine } from "./unread-line";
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
  const [pending, start] = useTransition();
  const [failed, setFailed] = useState(false);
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
  const shown = chosen ? rows.filter((c) => c.org === chosen[0]) : rows;

  return (
    <nav
      aria-label={t("chat.list")}
      className="flex flex-col [--status-surface:var(--sidebar)]"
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
      {chosen && shown.length === 0 && (
        <p role="note" className="px-2 py-1.5 text-sm text-muted-foreground">
          {t("chat.orgNone")}
        </p>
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
    </nav>
  );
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
