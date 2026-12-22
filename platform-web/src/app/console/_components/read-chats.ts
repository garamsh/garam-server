// Next.js exports no public test for its redirect throw; this is the
// module `redirect()` itself builds the error from.
import { isRedirectError } from "next/dist/client/components/redirect-error";

import {
  lookupAgents,
  lookupChatBots,
  lookupChats,
  lookupGroups,
  lookupOrgMembers,
  lookupRegisteredBots,
} from "@/features/orgs";

import { plainText } from "@/components/markdown";
import { logReadFailure } from "@/lib/log-read-failure";

import { chatNames } from "./chat-names";
import type { ShellChats } from "./org-shell";

/**
 * What a read answered, or null where it failed in any way, which is
 * logged: nothing on the page says it.
 */
export async function settle<T>(read: Promise<T>): Promise<T | null> {
  try {
    return await read;
  } catch (error) {
    if (isRedirectError(error)) throw error;
    logReadFailure(error);
    return null;
  }
}

type ChatPage = Extract<
  Awaited<ReturnType<typeof lookupChats>>,
  { status: "ok" }
>["data"];

/** The longest last-message preview the column and the dock carry. */
const PREVIEW = 80;

/** A page of conversations as the lists of chats draw it. */
export function shellChats(
  page: ChatPage,
  nameOf: (grn: string) => string,
): ShellChats {
  return {
    rows: page.conversations.map((c) => ({
      with: c.with,
      group: c.group,
      name: nameOf(c.with),
      unread: c.unread,
      last: c.last ? plainText(c.last.body).slice(0, PREVIEW) : null,
      at: c.last?.sentAt ?? null,
    })),
    next: page.nextPageToken ?? null,
    unread: page.unread,
  };
}

/**
 * The caller's first page of conversations with their names (ADR-0276),
 * or null where the server denied the read or never answered it: the
 * column and the dock then show no chats, and the page says why.
 */
export async function readChats(
  slug: string,
  members?: Awaited<ReturnType<typeof lookupOrgMembers>> | null,
  pageToken?: string,
): Promise<ShellChats | null> {
  const [chats, read, agents, bots, chatBots, groups] = await Promise.all([
    settle(lookupChats(slug, pageToken)),
    members === undefined ? settle(lookupOrgMembers(slug)) : members,
    settle(lookupAgents(slug)),
    settle(lookupRegisteredBots(slug)),
    settle(lookupChatBots(slug)),
    settle(lookupGroups(slug)),
  ]);
  if (chats?.status !== "ok") return null;
  const unavailable = { status: "unreachable" } as const;
  const { nameOf } = chatNames({
    members: read ?? unavailable,
    agents: agents ?? unavailable,
    bots: bots ?? unavailable,
    chatBots: chatBots ?? unavailable,
    groups: groups ?? unavailable,
  });
  return {
    ...shellChats(chats.data, nameOf),
    // A read that failed claims no bot is missing.
    bots: [agents, bots, chatBots].some(
      (list) => list?.status !== "ok" || list.data.length > 0,
    ),
  };
}
