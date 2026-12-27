import "server-only";

import { env } from "@/env";

import { releaseIndex, type Release } from "../schema";

/** What the release storage answered, as the page and the API show it. */
export type ReleaseListing =
  | { state: "unavailable" }
  | { state: "ready"; baseUrl: string; releases: Release[] };

/** How long a listing stands before the storage is asked again. */
const KEPT_MS = 60 * 1000;

let last: { at: number; listing: ReleaseListing } | undefined;

/**
 * Reads `index.json` from the release storage. A storage that is
 * unset, down or serving something else is one state the page names,
 * not an exception, so the download page stays up without it: a
 * visitor can act on none of the three differently, and none of them
 * is a release list that is empty.
 *
 * A listing that was read is kept here rather than in Next's fetch
 * cache, which writes it under `.next/cache`, where the server may
 * not write.
 */
export async function listReleases(): Promise<ReleaseListing> {
  const base = env.GARAM_RELEASES_URL?.replace(/\/+$/u, "");
  if (!base) return { state: "unavailable" };
  if (last && Date.now() - last.at < KEPT_MS) return last.listing;
  try {
    const response = await fetch(`${base}/index.json`, {
      cache: "no-store",
      signal: AbortSignal.timeout(5000),
    });
    if (!response.ok) return { state: "unavailable" };
    const parsed = releaseIndex.safeParse(await response.json());
    if (!parsed.success) return { state: "unavailable" };
    const listing: ReleaseListing = {
      state: "ready",
      baseUrl: base,
      releases: parsed.data.releases,
    };
    last = { at: Date.now(), listing };
    return listing;
  } catch {
    return { state: "unavailable" };
  }
}

/**
 * Where the package signing key is published: at the root of the
 * release storage's origin, beside every product's folder, not in the
 * `garam` folder the listing is read from (garam ADR-0322).
 */
export function signingKeyUrlOf(baseUrl: string): string {
  return new URL("/signing-key.asc", baseUrl).href;
}
