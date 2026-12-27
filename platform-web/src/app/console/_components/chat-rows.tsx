"use client";

import { MessagesSquare } from "lucide-react";

import { MemberMark } from "@/components/member-mark";
import type { FaceStatus } from "@/features/orgs";
import { useTimeZone } from "@/hooks/use-time-zone";
import { clockOf, dayName, dayOf } from "@/lib/chat-time";
import { StatusFace } from "@garam/design/components/status-mark";
import { UnreadDot } from "@garam/design/components/unread-dot";
import { ChatWhose as SharedChatWhose } from "@garam/design/chat/list.tsx";
import { cn } from "@garam/design/lib/class-names";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";

import { chatKind, chatTitle } from "./chat-kind";
import { IntentLink } from "./intent-link";
import { chatHref } from "./navigation";
import type { ShellChat } from "./org-shell";
import { useStandingWhy } from "./use-statuses";

/** The face of a chat's other end: a bot's, a person's or a group's. */
export function ChatMark({
  grn,
  name,
  size,
}: {
  grn: string;
  name: string;
  size: 22 | 28 | 32 | 36 | 38 | 44;
}) {
  const kind = chatKind(grn);
  if (kind !== "team")
    return <MemberMark kind={kind} grn={grn} name={name} size={size} />;
  return (
    <span
      aria-hidden
      className={cn(
        "flex shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground",
        {
          22: "size-5.5",
          28: "size-7",
          32: "size-8",
          36: "size-9",
          38: "size-9.5",
          44: "size-11",
        }[size],
      )}
    >
      <MessagesSquare className="size-1/2" />
    </span>
  );
}

/** The face of a chat's other end with how they stand, where known. */
export function ChatFace({
  grn,
  name,
  size,
  status,
}: {
  grn: string;
  name: string;
  size: 28 | 32 | 36 | 38 | 44;
  status?: FaceStatus;
}) {
  const t = useTranslator();
  const why = useStandingWhy(grn);
  const face = <ChatMark grn={grn} name={name} size={size} />;
  const kind = chatKind(grn);
  if (kind === "team" || !status) return face;
  const shown = kind === "agent" ? status : personStatus(status);
  return (
    <StatusFace
      {...(kind === "agent"
        ? { kind: "bot", status: shown }
        : { kind: "person", status: personStatus(status) })}
      size={size}
      // Away is drawn as online, and is called what the dot means.
      // A cluster's bot says why it stands so.
      label={why ?? t(STATUS_WORD[shown === "away" ? "online" : shown])}
    >
      {face}
    </StatusFace>
  );
}

const personStatus = (status: FaceStatus) =>
  status === "working" ? "online" : status;

const STATUS_WORD = {
  online: "people.presence.online",
  offline: "people.presence.offline",
  working: "chat.working",
} as const;

/** Whose a chat is: the organization's mark, name and the other's teams. */
export function ChatWhose({
  chat,
  sole = false,
}: {
  chat: Pick<ShellChat, "org" | "orgName" | "teams" | "moreTeams">;
  /** Leaves the organization out, where the person has only the one. */
  sole?: boolean;
}) {
  const t = useTranslator();
  const [first, ...others] = chat.teams;
  const more = others.length + chat.moreTeams;
  const teams = [first, more > 0 && t("chat.moreTeams", { count: more })];
  if (sole)
    return <span className="truncate">{teams.filter(Boolean).join(" ")}</span>;
  return (
    <SharedChatWhose
      org={{ id: chat.org, name: chat.orgName }}
      line={[chat.orgName, ...teams].filter(Boolean).join(" ")}
    />
  );
}

/** What a list draws its times against. */
export type ReadAt = { now: string; timeZone: string };

/** When a chat's last message was said: the time today, else the day. */
export function When({
  at,
  read,
  className,
}: {
  at: string;
  read: ReadAt;
  className?: string;
}) {
  const t = useTranslator();
  const locale = useLocale();
  const timeZone = useTimeZone(read.timeZone);
  return (
    <time dateTime={at} suppressHydrationWarning className={className}>
      {dayOf(at, timeZone) === dayOf(read.now, timeZone)
        ? clockOf(at, timeZone)
        : dayName(at, { now: read.now, timeZone, locale, t })}
    </time>
  );
}

/** One chat in the page's own list, which a phone shows for the menu's. */
export function ChatPreviewRow({
  chat,
  status,
  read,
  sole,
}: {
  chat: ShellChat;
  status?: FaceStatus;
  read: ReadAt;
  sole?: boolean;
}) {
  const t = useTranslator();
  const title = chatTitle(chat, t);
  return (
    <IntentLink
      href={chatHref(chat.org, chat.with)}
      className="flex h-16 min-w-0 items-center gap-3 px-4 outline-none [--status-surface:var(--sidebar)] hover:bg-accent hover:[--status-surface:var(--accent)] focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:ring-inset"
    >
      <ChatFace grn={chat.with} name={title} size={44} status={status} />
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="flex min-w-0 items-center gap-2">
          <span className="min-w-0 flex-1 truncate font-semibold">{title}</span>
          {chat.unread > 0 && (
            <UnreadDot
              label={t("chat.unread", { count: chat.unread })}
              className="size-2"
            />
          )}
          {chat.at && (
            <When
              at={chat.at}
              read={read}
              // The row's menu button lies over the time while it is
              // shown, which on a touch screen it never is.
              className="shrink-0 text-caption font-normal text-muted-foreground group-hover/chat:invisible group-has-[:focus-visible]/chat:invisible group-has-[[data-state=open]]/chat:invisible touch:visible!"
            />
          )}
        </span>
        <span className="flex min-w-0 items-center gap-1 text-xs font-normal text-muted-foreground">
          <ChatSecondLine chat={chat} sole={sole} />
        </span>
      </span>
    </IntentLink>
  );
}

/**
 * Whose a chat is, or that its bot is gone. A bot that left no name is
 * already called that, so its row does not say it twice.
 */
export function ChatSecondLine({
  chat,
  sole = false,
}: {
  chat: ShellChat;
  /** The person belongs to one organization alone. */
  sole?: boolean;
}) {
  const t = useTranslator();
  if (!chat.gone || !(chat.named || chat.name))
    return <ChatWhose chat={chat} sole={sole} />;
  return t("chat.gone");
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
        className="flex min-h-12 min-w-0 items-center gap-3 rounded-lg px-3 py-1 outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50"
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
