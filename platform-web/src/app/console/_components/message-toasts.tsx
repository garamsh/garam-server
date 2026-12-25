"use client";

import { useRouter, usePathname, useSearchParams } from "next/navigation";

import {
  MessageToasts,
  type UnreadMessages,
} from "@garam/design/chat/message-toasts.tsx";

import { readNotifications } from "@/features/auth/actions";

import { ChatMark } from "./chat-rows";
import { chatHref, parseConsolePath } from "./navigation";
import { usePolled } from "./tasks/use-polled";

/** How long after one read the unread chats are read again. */
const MESSAGES_MS = 30_000;

async function readUnread(): Promise<UnreadMessages> {
  const response = await fetch("/reads/chats", {
    signal: AbortSignal.timeout(MESSAGES_MS),
  });
  const unread = response.ok
    ? ((await response.json()) as UnreadMessages | null)
    : null;
  // What was read before stands.
  if (!unread) throw new Error("the unread chats were not read");
  return unread;
}

/** Whether the person has the "Chat" notifications on. */
async function wantsChats(): Promise<boolean> {
  const read = await readNotifications();
  if (read.status !== "ok") throw new Error("the choices were not read");
  return read.notifications.chats;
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
      read={data}
      wanted={wantsChats}
      shown={onChat ? (search.get("with") ?? undefined) : undefined}
      face={(one) => <ChatMark grn={one.bot} name={one.name} size={32} />}
      open={(one) => router.push(chatHref(one.source, one.bot))}
    />
  );
}
