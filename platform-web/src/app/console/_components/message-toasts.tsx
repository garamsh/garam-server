"use client";

import { useRouter, usePathname, useSearchParams } from "next/navigation";

import { MessageToasts } from "@garam/design/chat/message-toasts.tsx";

import type { ConsoleUnread } from "../../reads/chats/route";

import { ChatMark } from "./chat-rows";
import { chatHref, parseConsolePath } from "./navigation";
import { usePolled } from "./tasks/use-polled";

/** How long after one read the unread chats are read again. */
const MESSAGES_MS = 30_000;

async function readUnread(): Promise<ConsoleUnread> {
  const response = await fetch("/reads/chats", {
    signal: AbortSignal.timeout(MESSAGES_MS),
  });
  const unread = response.ok
    ? ((await response.json()) as ConsoleUnread | null)
    : null;
  // What was read before stands.
  if (!unread) throw new Error("the unread chats were not read");
  return unread;
}

/** A read holds chats only for a person who wants to be told of them. */
async function wanted(): Promise<boolean> {
  return true;
}

/**
 * Tells what a bot wrote in a chat that is not on the screen, as the
 * desktop app does, by the rules the two share.
 */
export function ConsoleMessageToasts() {
  const router = useRouter();
  const search = useSearchParams();
  const location = parseConsolePath(usePathname(), search);
  const { data } = usePolled(readUnread, MESSAGES_MS);
  const onChat =
    location.kind === "org" && location.section?.segment === "chat";

  return (
    <MessageToasts
      // Another account signed in from another tab, or the notices
      // turned off and on, starts over: nothing told before stays up.
      key={data && `${data.account} ${data.wanted}`}
      read={data}
      wanted={wanted}
      shown={onChat ? (search.get("with") ?? undefined) : undefined}
      face={(one) => <ChatMark grn={one.bot} name={one.name} size={32} />}
      open={(one) => router.push(chatHref(one.source, one.bot))}
    />
  );
}
