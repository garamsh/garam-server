import "server-only";

import { env } from "@/env";

import { releaseIndex, type Release } from "../schema";

/** What the release storage answered, as the page and the API show it. */
export type ReleaseListing =
  | { state: "unavailable" }
  | { state: "ready"; baseUrl: string; releases: Release[] };

/**
 * Reads `index.json` from the release storage. A storage that is
 * unset, down or serving something else is one state the page names,
 * not an exception, so the download page stays up without it: a
 * visitor can act on none of the three differently, and none of them
 * is a release list that is empty.
 */
export async function listReleases(): Promise<ReleaseListing> {
  const base = env.GARAM_RELEASES_URL?.replace(/\/+$/u, "");
  if (!base) return { state: "unavailable" };
  try {
    const response = await fetch(`${base}/index.json`, {
      next: { revalidate: 60 },
      signal: AbortSignal.timeout(5000),
    });
    if (!response.ok) return { state: "unavailable" };
    const parsed = releaseIndex.safeParse(await response.json());
    if (!parsed.success) return { state: "unavailable" };
    return { state: "ready", baseUrl: base, releases: parsed.data.releases };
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
