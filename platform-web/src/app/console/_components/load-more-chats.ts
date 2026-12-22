"use server";

import { z } from "zod";

import { lookupMyChats } from "@/features/orgs";
import { readTimeZone } from "@/lib/time-zone-server";

import type { ShellChats } from "./org-shell";
import { settle, shellChats } from "./read-chats";

const Ask = z.object({
  pageToken: z.string().min(1).nullable(),
  only: z.string().min(1).optional(),
});

/**
 * The page of the caller's chats at `pageToken`, or one organization's
 * part of it, or null where the read was refused or never answered, so
 * the column keeps what it has and says nothing false.
 */
export async function moreChats(
  pageToken: string | null,
  only?: string,
): Promise<ShellChats | null> {
  const parsed = Ask.safeParse({ pageToken, only });
  if (!parsed.success) return null;
  const timeZone = await readTimeZone();
  const read = await settle(
    lookupMyChats(parsed.data.pageToken ?? undefined, parsed.data.only),
  );
  return read?.status === "ok"
    ? shellChats(read.data, timeZone, parsed.data.pageToken)
    : null;
}
