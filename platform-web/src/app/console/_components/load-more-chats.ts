"use server";

import { z } from "zod";

import type { ShellChats } from "./org-shell";
import { readChats } from "./read-chats";

const Cursor = z.object({ org: z.string().min(1), before: z.string().min(1) });

/**
 * The page of the caller's chats after the one the column holds
 * (ADR-0276), or null where the read was refused or never answered, so
 * the column keeps what it has and says nothing false.
 */
export async function moreChats(
  org: string,
  before: string,
): Promise<ShellChats | null> {
  const parsed = Cursor.safeParse({ org, before });
  if (!parsed.success) return null;
  return readChats(parsed.data.org, undefined, parsed.data.before);
}
