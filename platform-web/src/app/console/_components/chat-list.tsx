"use client";

import { useSearchParams } from "next/navigation";
import { useState, useTransition } from "react";

import { Button } from "@garam/design/ui/button";
import { useTranslator } from "@/lib/messages/locale-context";

import { ChatPreviewRow, ChatRow, type ReadAt } from "./chat-rows";
import { moreChats } from "./load-more-chats";
import type { ShellChat, ShellChats } from "./org-shell";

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
  preview,
  onNavigate,
}: {
  org: string;
  chats: ShellChats | null | undefined;
  /** Draws the page's list, its times against this. */
  preview?: ReadAt;
  onNavigate?: () => void;
}) {
  const t = useTranslator();
  const current = useSearchParams().get("with");
  const [added, setAdded] = useState<{
    org: string;
    /** Every row on show when the last page was added, and that page's. */
    rows: readonly ShellChat[];
    next: string | null;
  } | null>(null);
  const [pending, start] = useTransition();
  const [failed, setFailed] = useState(false);

  if (!chats) {
    return (
      <p className="px-2 py-1.5 text-sm text-muted-foreground">
        {t("chat.listUnavailable")}
      </p>
    );
  }
  const own = added?.org === org ? added : null;
  // A row that was added is read no more, so opening its chat, which
  // marks it read, is counted here.
  if (own?.rows.some((chat) => chat.with === current && chat.unread > 0)) {
    setAdded({
      ...own,
      rows: own.rows.map((chat) =>
        chat.with === current ? { ...chat, unread: 0 } : chat,
      ),
    });
  }
  const rows = joined(chats.rows, own?.rows ?? []);
  const next = own ? own.next : chats.next;

  const more = () => {
    if (!next) return;
    setFailed(false);
    start(async () => {
      const page = await moreChats(org, next);
      if (!page) {
        setFailed(true);
        return;
      }
      setAdded({
        org,
        rows: joined(rows, page.rows),
        next: page.next,
      });
    });
  };

  return (
    <nav aria-label={t("chat.list")} className="flex flex-col">
      <ul className="flex flex-col gap-px">
        {rows.map((chat) =>
          preview ? (
            <ChatPreviewRow
              key={chat.with}
              org={org}
              chat={chat}
              read={preview}
            />
          ) : (
            <ChatRow
              key={chat.with}
              org={org}
              chat={chat}
              current={chat.with === current}
              onNavigate={onNavigate}
            />
          ),
        )}
      </ul>
      {next && (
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

/** The rows of both lists, a chat both hold as the first has it. */
function joined(
  first: readonly ShellChat[],
  after: readonly ShellChat[],
): ShellChat[] {
  const held = new Set(first.map((chat) => chat.with));
  return [...first, ...after.filter((chat) => !held.has(chat.with))];
}
