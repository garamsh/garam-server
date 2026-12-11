"use client";

import { z } from "zod";

import { useStoredItem } from "@/hooks/use-stored-item";

import { useOrgShell } from "./org-shell";

/**
 * A bot the visitor starred: its identifier, and the name its page last
 * showed in this browser.
 */
export type StarredBot = { id: string; name: string };

const stored = z.array(z.object({ id: z.string(), name: z.string() }));

function parseStarred(raw: string | null): readonly StarredBot[] {
  if (raw === null) return [];
  try {
    return stored.parse(JSON.parse(raw));
  } catch {
    return [];
  }
}

/**
 * The bots the signed-in person has starred in `org` in this browser,
 * with the ways to star or unstar one and to keep its name current.
 * `known` is false until the organization's layout has said who is
 * signed in; nothing is read or written before that. `unreadable` is
 * true when the layout has answered and could not say who: the session
 * read failed, so no star can be kept.
 */
export function useStarred(org: string): {
  known: boolean;
  unreadable: boolean;
  starred: readonly StarredBot[];
  toggle: (bot: StarredBot) => void;
  rename: (bot: StarredBot) => void;
} {
  const shell = useOrgShell();
  const user = shell?.user?.grn;
  const unreadable = shell !== undefined && shell.user === null;
  const known = user !== undefined;
  const [raw, store] = useStoredItem(
    `garam-console-starred:${org}:${user ?? ""}`,
  );
  const starred = known ? parseStarred(raw) : [];
  function keep(next: readonly StarredBot[]) {
    if (known) store(next.length === 0 ? null : JSON.stringify(next));
  }
  function toggle(bot: StarredBot) {
    keep(
      starred.some((other) => other.id === bot.id)
        ? starred.filter((other) => other.id !== bot.id)
        : [...starred, bot],
    );
  }
  function rename(bot: StarredBot) {
    const stale = starred.some(
      (other) => other.id === bot.id && other.name !== bot.name,
    );
    if (stale) {
      keep(starred.map((other) => (other.id === bot.id ? bot : other)));
    }
  }
  return { known, unreadable, starred, toggle, rename };
}
