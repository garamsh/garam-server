// Next.js exports no public test for its redirect throw; this is the
// module `redirect()` itself builds the error from.
import { isRedirectError } from "next/dist/client/components/redirect-error";

import {
  lookupAgents,
  lookupChatBots,
  lookupMyChats,
  lookupRegisteredBots,
  slugFromGrn,
  type MyChatList,
} from "@/features/orgs";

import { logReadFailure } from "@/lib/log-read-failure";
import { readTimeZone } from "@/lib/time-zone-server";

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

/** A page of the caller's conversations as the lists of chats draw it. */
export function shellChats(
  page: MyChatList,
  timeZone: string,
  token: string | null = null,
): ShellChats {
  return {
    read: { now: new Date().toISOString(), timeZone },
    rows: page.conversations.map((c) => ({
      org: c.org,
      orgName: c.orgName,
      with: c.with,
      group: c.group,
      name: c.withName ?? slugFromGrn(c.with),
      teams: c.teams.map((team) => team.name),
      moreTeams: c.moreTeams,
      unread: c.unread,
      at: c.last?.sentAt ?? null,
    })),
    next: page.nextPageToken ?? null,
    unread: page.unread,
    missed: (page.orgs ?? [])
      .filter((org) => org.state !== "read")
      .map(({ org, name }) => ({ org, name, token })),
    orgs: (page.orgs ?? []).map(({ org, name }) => ({ org, name })),
  };
}

/**
 * A page of the caller's conversations in every organization, or null
 * where the server denied the read or never answered it: the column then
 * shows no chats, and the page says why. `slug` is the organization on
 * screen, whose bots decide whether a chat can be started.
 */
export async function readChats(slug: string): Promise<ShellChats | null> {
  const [timeZone, chats, agents, bots, chatBots] = await Promise.all([
    readTimeZone(),
    settle(lookupMyChats()),
    settle(lookupAgents(slug)),
    settle(lookupRegisteredBots(slug)),
    settle(lookupChatBots(slug)),
  ]);
  if (chats?.status !== "ok") return null;
  return {
    ...shellChats(chats.data, timeZone),
    // A read that failed claims no bot is missing.
    bots: [agents, bots, chatBots].some(
      (list) => list?.status !== "ok" || list.data.length > 0,
    ),
  };
}
