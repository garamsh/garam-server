"use client";

import { useSearchParams } from "next/navigation";
import { useState, useTransition } from "react";

import { Button } from "@garam/design/ui/button";
import { useTranslator } from "@/lib/messages/locale-context";

import { ChatSections } from "./chat-rows";
import { moreChats } from "./load-more-chats";
import type { ShellChat, ShellChats } from "./org-shell";

/**
 * What the sidebar's menu holds under Chat (ADR-0276, mockup 8 OChat): the
 * caller's groups and direct chats with an unread count on each, the
 * latest first, and the one on screen marked. The first page is what the
 * organization's layout read; "More chats" reads the next by its cursor
 * and adds it below. A new read of the layout replaces what was added,
 * since the pages after it are only as old as the first.
 */
export function ChatList({
  org,
  chats,
  onNavigate,
}: {
  org: string;
  chats: ShellChats | null | undefined;
  onNavigate?: () => void;
}) {
  const t = useTranslator();
  const current = useSearchParams().get("with");
  const [added, setAdded] = useState<{
    after: ShellChats;
    rows: readonly ShellChat[];
    next: string | null;
  } | null>(null);
  const [pending, start] = useTransition();
  const [failed, setFailed] = useState(false);

  if (!chats) {
    return (
      <p className="px-3 py-2 text-sm text-muted-foreground">
        {t("chat.listUnavailable")}
      </p>
    );
  }
  const own = added?.after === chats ? added : null;
  const rows = [...chats.rows, ...(own?.rows ?? [])];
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
        after: chats,
        rows: [...(own?.rows ?? []), ...page.rows],
        next: page.next,
      });
    });
  };

  return (
    <nav aria-label={t("chat.list")} className="flex flex-col gap-4">
      <ChatSections
        org={org}
        rows={rows}
        currentWith={current}
        onNavigate={onNavigate}
      />
      {rows.length === 0 && (
        <p className="px-3 text-sm text-muted-foreground">{t("chat.empty")}</p>
      )}
      {next && (
        <Button
          type="button"
          variant="ghost"
          className="justify-start px-3"
          disabled={pending}
          onClick={more}
        >
          {t("chat.moreChats")}
        </Button>
      )}
      {failed && (
        <p role="alert" className="px-3 text-sm text-muted-foreground">
          {t("chat.moreFailed")}
        </p>
      )}
    </nav>
  );
}
