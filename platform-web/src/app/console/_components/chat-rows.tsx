"use client";

import { MessagesSquare } from "lucide-react";

import { MemberMark } from "@/components/member-mark";
import { useTimeZone } from "@/hooks/use-time-zone";
import { clockOf, dayName, dayOf } from "@/lib/chat-time";
import { cn } from "@garam/design/lib/utils";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";

import { chatKind } from "./chat-kind";
import { IntentLink } from "./intent-link";
import { chatHref } from "./navigation";
import type { ShellChat } from "./org-shell";

/** The face of a chat's other end: a bot's, a person's or a group's. */
export function ChatMark({
  grn,
  name,
  size,
}: {
  grn: string;
  name: string;
  size: 22 | 32 | 36 | 44;
}) {
  const kind = chatKind(grn);
  if (kind !== "team")
    return <MemberMark kind={kind} name={name} size={size} />;
  return (
    <span
      aria-hidden
      className={cn(
        "flex shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground",
        { 22: "size-5.5", 32: "size-8", 36: "size-9", 44: "size-11" }[size],
      )}
    >
      <MessagesSquare className="size-1/2" />
    </span>
  );
}

/** One chat in the menu: its face, its name and what is unread. */
export function ChatRow({
  org,
  chat,
  current,
  onNavigate,
}: {
  org: string;
  chat: ShellChat;
  /** Whether the chat is the one on screen. */
  current?: boolean;
  onNavigate?: () => void;
}) {
  return (
    <li>
      <IntentLink
        href={chatHref(org, chat.with)}
        onClick={onNavigate}
        aria-current={current ? "page" : undefined}
        className="flex h-8 min-w-0 items-center gap-2 rounded-md px-2 text-sm text-sidebar-foreground outline-none hover:bg-sidebar-accent focus-visible:ring-3 focus-visible:ring-ring/50 aria-[current=page]:bg-sidebar-accent aria-[current=page]:font-medium aria-[current=page]:text-sidebar-accent-foreground max-md:h-11"
      >
        <ChatMark grn={chat.with} name={chat.name} size={22} />
        <span className="min-w-0 flex-1 truncate">{chat.name}</span>
        {!current && <UnreadDot count={chat.unread} />}
      </IntentLink>
    </li>
  );
}

/** What a list on the page draws its times against. */
export type ReadAt = { now: string; timeZone: string };

/**
 * One chat in the page's own list, which a phone shows in place of the
 * menu's: its last message under its name and when it was said.
 */
export function ChatPreviewRow({
  org,
  chat,
  read,
}: {
  org: string;
  chat: ShellChat;
  read: ReadAt;
}) {
  const t = useTranslator();
  const locale = useLocale();
  const timeZone = useTimeZone(read.timeZone);
  const when =
    chat.at === null
      ? null
      : dayOf(chat.at, timeZone) === dayOf(read.now, timeZone)
        ? clockOf(chat.at, timeZone)
        : dayName(chat.at, { now: read.now, timeZone, locale, t });
  return (
    <li>
      <IntentLink
        href={chatHref(org, chat.with)}
        className="flex h-16 min-w-0 items-center gap-3 px-4 outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:ring-inset"
      >
        <ChatMark grn={chat.with} name={chat.name} size={44} />
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="flex items-baseline gap-2">
            <span className="min-w-0 flex-1 truncate font-semibold">
              {chat.name}
            </span>
            {when && chat.at && (
              <time
                dateTime={chat.at}
                className="shrink-0 text-caption text-muted-foreground"
              >
                {when}
              </time>
            )}
          </span>
          <span className="flex items-center gap-2">
            <span className="min-w-0 flex-1 truncate text-muted-foreground">
              {chat.last}
            </span>
            <UnreadDot count={chat.unread} large />
          </span>
        </span>
      </IntentLink>
    </li>
  );
}

/** A bot a chat can be started with, and the place it runs on. */
export function CandidateRow({
  org,
  grn,
  name,
  where,
}: {
  org: string;
  grn: string;
  name: string;
  where?: string;
}) {
  return (
    <li>
      <IntentLink
        href={chatHref(org, grn)}
        className="flex h-12 min-w-0 items-center gap-3 rounded-lg px-3 outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50"
      >
        <ChatMark grn={grn} name={name} size={32} />
        <span className="min-w-0 flex-1 truncate font-medium">{name}</span>
        {where && (
          <span className="max-w-1/2 truncate text-xs text-muted-foreground">
            {where}
          </span>
        )}
      </IntentLink>
    </li>
  );
}

/**
 * That messages wait unread, as a dot; the number is said, not shown.
 * Nothing at zero. `large` is the page's own list, a finger's read.
 */
export function UnreadDot({
  count,
  large = false,
}: {
  count: number;
  large?: boolean;
}) {
  const t = useTranslator();
  if (count <= 0) return null;
  return (
    <span className="inline-flex shrink-0">
      <span
        aria-hidden
        data-unread
        className={cn("rounded-full bg-brand", large ? "size-2" : "size-1.75")}
      />
      <span className="sr-only">{t("chat.unread", { count })}</span>
    </span>
  );
}
