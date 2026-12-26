"use server";

// Next.js exports no public test for its redirect throw; this is the
// module `redirect()` itself builds the error from.
import { isRedirectError } from "next/dist/client/components/redirect-error";
import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import { slugFromGrn } from "@/lib/grn";
import type { components } from "@garam/platform-sdk-ts/api";

import { PageListParser } from "./cowork-page-shapes";
import { GrnParser, orgPath } from "./orgs";

/**
 * What the palette finds by name. garam also finds policies of the
 * earlier engine, whose identifiers the permissions pages no longer
 * open (ADR-0169), so the palette does not list them.
 */
export type FoundKind = Exclude<
  components["schemas"]["FoundKind"]["kind"],
  "policy"
>;

/** One thing found: what it is, its name, and the identifier it is at. */
export type FoundObject = {
  grn: string;
  name: string;
  identifier: string;
};

/** One Cowork page found: its title, its kind and the id it opens at. */
export type FoundPage = {
  id: string;
  title: string;
  kind: components["schemas"]["CoworkPageKind"];
};

/**
 * What a search answered: up to `PER_KIND` of each kind garam lets the
 * caller list, in the order its list gives them, and how many more
 * matched past that; and up to `PER_KIND` Cowork pages whose title or
 * body holds what was typed, the latest changed first, none where the
 * caller may not read Cowork.
 */
export type ObjectSearch =
  | {
      status: "ok";
      found: { kind: FoundKind; objects: FoundObject[]; more: number }[];
      cowork: { pages: FoundPage[]; more: number };
    }
  | { status: "unanswered" };

/** How many of one kind a search answers before counting the rest. */
const PER_KIND = 5;

const Query = z.object({
  org: z.string().min(1),
  query: z.string().trim().min(1).max(100),
});

/** Whether the palette lists what this kind finds. */
function isListed<T extends { kind: string }>(
  found: T,
): found is T & { kind: FoundKind } {
  return found.kind !== "policy";
}

const OrgSearchParser = parserFor<components["schemas"]["OrgSearch"]>()(
  z.object({
    found: z.array(
      z.object({
        kind: z.enum(["person", "bot", "team", "policy", "project"]),
        objects: z.array(
          z.object({ grn: GrnParser, name: z.string().optional() }),
        ),
        more: z.number().int(),
      }),
    ),
  }),
);

/**
 * The Cowork pages whose title or body holds the query
 * (`searchCoworkPages`);
 * none where Cowork is refused or does not answer, which leaves the
 * rest of the search standing.
 */
async function searchCowork(
  org: string,
  query: string,
): Promise<{ pages: FoundPage[]; more: number }> {
  try {
    const answer = await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/cowork/page-search?${new URLSearchParams({ q: query })}`,
      PageListParser,
    );
    return {
      pages: answer.pages
        .slice(0, PER_KIND)
        .map(({ id, title, kind }) => ({ id, title, kind })),
      more: Math.max(0, answer.pages.length - PER_KIND),
    };
  } catch (error) {
    if (isRedirectError(error)) throw error;
    return { pages: [], more: 0 };
  }
}

/**
 * Finds the organization's members, agents, teams and projects whose
 * name or identifier holds what was typed, case aside, and its Cowork
 * pages by title or body,
 * for the command palette (ADR-0113). garam matches them
 * (`searchOrg`), so only the first few of each kind cross to the web
 * server, and a page the palette is never searched on asks nothing.
 */
export async function searchOrgObjects(
  org: string,
  query: string,
): Promise<ObjectSearch> {
  const parsed = Query.safeParse({ org, query });
  if (!parsed.success) return { status: "unanswered" };
  const params = new URLSearchParams({
    q: parsed.data.query,
    limit: String(PER_KIND),
  });
  try {
    const [answer, cowork] = await Promise.all([
      garamFetchAuthenticated(
        `/orgs/${orgPath(org)}/search?${params}`,
        OrgSearchParser,
      ),
      searchCowork(org, parsed.data.query),
    ]);
    return {
      status: "ok",
      cowork,
      found: answer.found.filter(isListed).map(({ kind, objects, more }) => ({
        kind,
        objects: objects.map((object) => ({
          grn: object.grn,
          // An agent the organization calls nothing is shown by its
          // identifier (ADR-0119).
          name:
            object.name ??
            (kind === "bot" ? slugFromGrn(object.grn) : "No name on record"),
          identifier: slugFromGrn(object.grn),
        })),
        more,
      })),
    };
  } catch (error) {
    // The session ending is the one failure that is not the search's.
    if (isRedirectError(error)) throw error;
    return { status: "unanswered" };
  }
}
