"use server";

import { z } from "zod";

import { lookupStatuses, type FaceStatus } from "@/features/orgs";

import { settle } from "./read-chats";

const Orgs = z.array(z.string().min(1)).max(100);

/**
 * Who is online or at work in each of `orgs`, by GRN; an organization
 * that was not read, or that the caller may not ask of, is left out.
 */
export async function readStatuses(
  orgs: string[],
): Promise<Record<string, Record<string, FaceStatus>>> {
  const parsed = Orgs.safeParse(orgs);
  if (!parsed.success) return {};
  const reads = await Promise.all(
    parsed.data.map(async (org) => {
      const read = await settle(lookupStatuses(org));
      return read?.status === "ok"
        ? [org, Object.fromEntries(read.data)]
        : null;
    }),
  );
  return Object.fromEntries(reads.filter((read) => read !== null));
}
