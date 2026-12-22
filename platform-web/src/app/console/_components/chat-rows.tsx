"use client";

import { MemberMark } from "@/components/member-mark";
import { cn } from "@garam/design/lib/utils";
import { useTranslator } from "@/lib/messages/locale-context";

import { IntentLink } from "./intent-link";
import { chatHref } from "./navigation";
import type { ShellChat } from "./org-shell";

const ROW =
  "flex min-h-9 items-center py-1 gap-3 rounded-lg px-3 text-sm outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50 aria-[current=page]:bg-accent aria-[current=page]:font-medium aria-[current=page]:text-accent-foreground";

/** One chat as the list column and the dock draw it: its mark, name, the place a bot to start one with runs on, and unread count. */
export function ChatRow({
  org,
  chat,
  current,
  preview,
  onNavigate,
  className,
  where,
}: {
  org: string;
  chat: ShellChat;
  /** The place the bot runs on, drawn after its name as the desktop does. */
  where?: string;
  /** Whether the chat is the one on screen. */
  current?: boolean;
  /** Whether to draw the last message under the name. */
  preview?: boolean;
  onNavigate?: () => void;
  className?: string;
}) {
  return (
    <li>
      <IntentLink
        href={chatHref(org, chat.with)}
        onClick={onNavigate}
        aria-current={current ? "page" : undefined}
        className={cn(ROW, className)}
      >
        {chat.group ? (
          <span
            aria-hidden="true"
            className="w-6 shrink-0 text-center text-lg font-medium text-muted-foreground"
          >
            #
          </span>
        ) : (
          <MemberMark kind="person" name={chat.name} />
        )}
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="truncate">{chat.name}</span>
          {preview && chat.last && (
            <span className="truncate text-xs font-normal text-muted-foreground">
              {chat.last}
            </span>
          )}
        </span>
        {where && (
          <span className="shrink-0 text-xs text-muted-foreground">
            {where}
          </span>
        )}
        <UnreadBadge count={chat.unread} />
      </IntentLink>
    </li>
  );
}

/** The chats under a Groups and a Direct heading, each heading only where it has any. */
export function ChatSections({
  org,
  rows,
  currentWith,
  preview,
  onNavigate,
}: {
  org: string;
  rows: readonly ShellChat[];
  currentWith?: string | null;
  /** Whether each row carries its last message. */
  preview?: boolean;
  onNavigate?: () => void;
}) {
  const t = useTranslator();
  const sections = [
    {
      key: "groups",
      label: t("chat.groups"),
      rows: rows.filter((r) => r.group),
    },
    {
      key: "direct",
      label: t("chat.direct"),
      rows: rows.filter((r) => !r.group),
    },
  ].filter((section) => section.rows.length > 0);
  return (
    <>
      {sections.map((section) => (
        <section key={section.key} className="flex flex-col gap-1">
          <h2 className="px-3 text-xs font-medium tracking-wide text-muted-foreground uppercase">
            {section.label}
          </h2>
          <ul className="flex flex-col gap-1">
            {section.rows.map((chat) => (
              <ChatRow
                key={chat.with}
                org={org}
                chat={chat}
                current={chat.with === currentWith}
                preview={preview}
                onNavigate={onNavigate}
              />
            ))}
          </ul>
        </section>
      ))}
    </>
  );
}

/** How many messages wait unread, said as a badge; nothing at zero. */
export function UnreadBadge({ count }: { count: number }) {
  const t = useTranslator();
  if (count <= 0) return null;
  return (
    <span className="inline-flex min-w-5 items-center justify-center rounded-full bg-primary px-1.5 text-xs font-medium text-primary-foreground tabular-nums">
      <span aria-hidden>{count}</span>
      <span className="sr-only">{t("chat.unread", { count })}</span>
    </span>
  );
}
