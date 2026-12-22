import "server-only";

import { REPOSITORY_PROBE_URL } from "../repository";

/** How long an answer stands before the storage is asked again. */
const KEPT_MS = 5 * 60 * 1000;

let last: { at: number; published: boolean } | undefined;

/**
 * Whether the package repositories the install commands register
 * exist: they are first written by the first release tag, and a
 * command shown before that fails on the visitor's machine. Anything
 * but a 200 is "no", which leaves the page its file list.
 *
 * The answer is kept here rather than in Next's fetch cache, which
 * stores a 200 alone: a "no" would ask on every visit, and a stale
 * "yes" would outlive every failed refresh.
 */
export async function isRepositoryPublished(): Promise<boolean> {
  if (last && Date.now() - last.at < KEPT_MS) return last.published;
  let published = false;
  try {
    const response = await fetch(REPOSITORY_PROBE_URL, {
      cache: "no-store",
      signal: AbortSignal.timeout(3000),
    });
    published = response.status === 200;
  } catch {
    // Unreachable is the same "no" to a visitor as absent.
  }
  last = { at: Date.now(), published };
  return published;
}
