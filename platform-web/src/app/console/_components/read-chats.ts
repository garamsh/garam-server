// Next.js exports no public test for its redirect throw; this is the
// module `redirect()` itself builds the error from.
import { checkPermissions } from "@/lib/permission-check";
import { isRedirectError } from "next/dist/client/components/redirect-error";

import {
  isPerson,
  lookupAgents,
  lookupChatBots,
  lookupMyChats,
  lookupRegisteredBots,
  slugFromGrn,
  type MyChatList,
} from "@/features/orgs";

import { logReadFailure } from "@/lib/log-read-failure";
import { readTimeZone } from "@/lib/time-zone-server";

import { madeByServer } from "./chat-kind";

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
      // The identifier of a person or a bot is never shown as a name.
      name:
        c.withName ??
        (c.gone || isPerson(c.with) || madeByServer(c.with)
          ? ""
          : slugFromGrn(c.with)),
      named: c.name || undefined,
      archived: c.archived,
      gone: c.gone,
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
    denied: [],
  };
}

/**
 * `chats` without the organizations whose chat the caller may not read.
 * The list answers those as read and empty, so each one with no row on
 * the page is asked about.
 */
export async function readable(chats: ShellChats): Promise<ShellChats> {
  const quiet = chats.orgs.filter(
    ({ org }) =>
      !chats.rows.some((row) => row.org === org) &&
      !chats.missed.some((one) => one.org === org),
  );
  const denied = (
    await Promise.all(
      quiet.map(async ({ org }) => {
        const may = await checkPermissions(org, {
          read: { action: "iam:chat.read" },
        });
        return may.get("read") === "denied" ? org : null;
      }),
    )
  ).filter((org) => org !== null);
  return {
    ...chats,
    orgs: chats.orgs.filter(({ org }) => !denied.includes(org)),
    denied,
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
    ...(await readable(shellChats(chats.data, timeZone))),
    // A read that failed claims no bot is missing.
    bots: [agents, bots, chatBots].some(
      (list) => list?.status !== "ok" || list.data.length > 0,
    ),
  };
}
