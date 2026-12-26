"use client";

import { MessagesSquare } from "lucide-react";

import { MemberMark } from "@/components/member-mark";
import type { FaceStatus } from "@/features/orgs";
import { useTimeZone } from "@/hooks/use-time-zone";
import { clockOf, dayName, dayOf } from "@/lib/chat-time";
import { StatusFace } from "@garam/design/components/status-mark";
import { UnreadDot } from "@garam/design/components/unread-dot";
import { orgColor } from "@garam/design/lib/org-color";
import { cn } from "@garam/design/lib/utils";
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
  size: 22 | 32 | 36 | 38 | 44;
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
  size: 32 | 36 | 38 | 44;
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
}: {
  chat: Pick<ShellChat, "org" | "orgName" | "teams" | "moreTeams">;
}) {
  const t = useTranslator();
  const [first, ...others] = chat.teams;
  const more = others.length + chat.moreTeams;
  return (
    <span className="flex min-w-0 items-center gap-1 text-xs font-normal text-muted-foreground">
      <OrgMark id={chat.org} name={chat.orgName} />
      <span className="truncate">
        {[chat.orgName, first, more > 0 && t("chat.moreTeams", { count: more })]
          .filter(Boolean)
          .join(" ")}
      </span>
    </span>
  );
}

/** An organization's tinted first letter (ADR-0398). */
export function OrgMark({ id, name }: { id: string; name: string }) {
  return (
    <span
      aria-hidden
      className={cn(
        "flex size-3.5 shrink-0 items-center justify-center rounded-sm text-badge font-semibold uppercase",
        orgColor(id),
      )}
    >
      {[...name][0]}
    </span>
  );
}

/** What a list draws its times against. */
export type ReadAt = { now: string; timeZone: string };

/** When a chat's last message was said: the time today, else the day. */
function When({ at, read }: { at: string; read: ReadAt }) {
  const t = useTranslator();
  const locale = useLocale();
  const timeZone = useTimeZone(read.timeZone);
  return (
    <time
      dateTime={at}
      suppressHydrationWarning
      // The row's menu button lies over the time while it is shown,
      // which on a touch screen it never is.
      className="shrink-0 text-caption font-normal text-muted-foreground group-hover/chat:invisible group-has-[:focus-visible]/chat:invisible group-has-[[data-state=open]]/chat:invisible touch:visible!"
    >
      {dayOf(at, timeZone) === dayOf(read.now, timeZone)
        ? clockOf(at, timeZone)
        : dayName(at, { now: read.now, timeZone, locale, t })}
    </time>
  );
}

/**
 * One chat in the menu: the face with its status, the name, when it was
 * last said and whose it is.
 */
export function ChatRow({
  chat,
  current,
  status,
  read,
  onNavigate,
}: {
  chat: ShellChat;
  /** Whether the chat is the one on screen. */
  current?: boolean;
  status?: FaceStatus;
  read: ReadAt;
  onNavigate?: () => void;
}) {
  const t = useTranslator();
  const title = chatTitle(chat, t);
  return (
    <IntentLink
      href={chatHref(chat.org, chat.with)}
      onClick={onNavigate}
      aria-current={current ? "page" : undefined}
      className="flex h-12 min-w-0 items-center gap-2 rounded-md px-2 text-sm text-sidebar-foreground outline-none [--status-surface:var(--sidebar)] hover:bg-sidebar-accent hover:[--status-surface:var(--sidebar-accent)] focus-visible:ring-3 focus-visible:ring-ring/50 aria-[current=page]:bg-sidebar-accent aria-[current=page]:font-medium aria-[current=page]:text-sidebar-accent-foreground aria-[current=page]:[--status-surface:var(--sidebar-accent)] max-md:h-14"
    >
      <ChatFace grn={chat.with} name={title} size={32} status={status} />
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="flex min-w-0 items-center gap-2">
          <span className="min-w-0 flex-1 truncate">{title}</span>
          {!current && chat.unread > 0 && (
            <UnreadDot label={t("chat.unread", { count: chat.unread })} />
          )}
          {chat.at && <When at={chat.at} read={read} />}
        </span>
        <ChatSecondLine chat={chat} />
      </span>
    </IntentLink>
  );
}

/** One chat in the page's own list, which a phone shows for the menu's. */
export function ChatPreviewRow({
  chat,
  status,
  read,
}: {
  chat: ShellChat;
  status?: FaceStatus;
  read: ReadAt;
}) {
  const t = useTranslator();
  const title = chatTitle(chat, t);
  return (
    <IntentLink
      href={chatHref(chat.org, chat.with)}
      className="flex h-16 min-w-0 items-center gap-3 px-4 outline-none hover:bg-accent hover:[--status-surface:var(--accent)] focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:ring-inset"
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
          {chat.at && <When at={chat.at} read={read} />}
        </span>
        <ChatSecondLine chat={chat} />
      </span>
    </IntentLink>
  );
}

/**
 * Whose a chat is, or that its bot is gone. A bot that left no name is
 * already called that, so its row does not say it twice.
 */
function ChatSecondLine({ chat }: { chat: ShellChat }) {
  const t = useTranslator();
  if (!chat.gone || !(chat.named || chat.name))
    return <ChatWhose chat={chat} />;
  return (
    <span className="text-xs font-normal text-muted-foreground">
      {t("chat.gone")}
    </span>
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
