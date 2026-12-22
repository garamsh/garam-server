import { z } from "zod";

import {
  GaramApiError,
  GaramUnreachableError,
  garamFetch,
  garamFetchAuthenticated,
  parserFor,
} from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath, refusableRead, type RefusableRead } from "./orgs";

type Schemas = components["schemas"];

/** Who an organization's page is shared with and its link (ADR-0299). */
export type CoworkSharing = Schemas["CoworkSharing"];
export type CoworkShare = Schemas["CoworkShare"];
export type CoworkShareRole = Schemas["CoworkShareRole"];
export type CoworkRecipient = Schemas["CoworkRecipient"];
export type CoworkComment = Schemas["CoworkComment"];
export type CoworkCommentList = Schemas["CoworkCommentList"];
export type CoworkSharedPage = Schemas["CoworkSharedPage"];
export type CoworkSharedPageList = Schemas["CoworkSharedPageList"];
export type CoworkPublishedPage = Schemas["CoworkPublishedPage"];

const Role = z.enum(["view", "comment", "edit", "manage"]);
const Share = z.object({
  id: z.string(),
  recipient: z.string(),
  name: z.string(),
  bot: z.boolean(),
  role: Role,
  pageOnly: z.boolean().optional(),
  by: z.string(),
  at: z.string(),
});
const Recipient = z.object({
  id: z.string(),
  name: z.string(),
  bot: z.boolean(),
  org: z.string(),
});
const Comment = z.object({
  id: z.string(),
  author: z.string(),
  name: z.string(),
  bot: z.boolean(),
  body: z.string(),
  at: z.string(),
});
const SharedPage = z.object({
  share: z.string(),
  kind: z.enum(["node", "copy"]),
  org: z.string().optional(),
  orgName: z.string().optional(),
  owner: z.string(),
  ownerName: z.string(),
  name: z.string(),
  body: z.string().optional(),
  version: z.number(),
  role: Role,
  changedAt: z.string(),
  sharedAt: z.string(),
  comments: z.array(Comment),
});

export const SharingParser = parserFor<CoworkSharing>()(
  z.object({
    shares: z.array(Share),
    listedOnly: z.boolean(),
    publication: z
      .object({ token: z.string(), by: z.string(), at: z.string() })
      .optional(),
    recipients: z.array(Recipient),
  }),
);
const CommentListParser = parserFor<CoworkCommentList>()(
  z.object({ comments: z.array(Comment) }),
);
const SharedPageParser = parserFor<CoworkSharedPage>()(SharedPage);
const SharedPageListParser = parserFor<CoworkSharedPageList>()(
  z.object({ pages: z.array(SharedPage) }),
);
const PublishedParser = parserFor<CoworkPublishedPage>()(
  z.object({
    name: z.string(),
    orgName: z.string(),
    html: z.string(),
    changedAt: z.string(),
  }),
);

const nodePath = (org: string, id: string) =>
  `/orgs/${orgPath(org)}/cowork/nodes/${encodeURIComponent(id)}`;

/** Who a page is shared with, its public link and who it may go to. */
export function lookupCoworkSharing(
  org: string,
  id: string,
): Promise<RefusableRead<CoworkSharing>> {
  return refusableRead(
    garamFetchAuthenticated(`${nodePath(org, id)}/sharing`, SharingParser),
  );
}

/** The latest comments on a page, the oldest first. */
export function lookupCoworkComments(
  org: string,
  id: string,
): Promise<RefusableRead<CoworkCommentList>> {
  return refusableRead(
    garamFetchAuthenticated(`${nodePath(org, id)}/comments`, CommentListParser),
  );
}

/** The pages shared with the signed-in person, the latest shared first. */
export function lookupSharedWithMe(): Promise<
  RefusableRead<CoworkSharedPageList>
> {
  return refusableRead(
    garamFetchAuthenticated("/me/cowork/shared", SharedPageListParser),
  );
}

/** One page shared with the signed-in person, with its comments. */
export function lookupSharedPage(
  share: string,
): Promise<RefusableRead<CoworkSharedPage>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/me/cowork/shared/${encodeURIComponent(share)}`,
      SharedPageParser,
    ),
  );
}

/** What reading a public link answers. */
export type PublishedRead =
  | { status: "found"; page: CoworkPublishedPage }
  | { status: "not-found" }
  | { status: "unreachable" };

/**
 * The page published at `token`, read with no session: holding the
 * link is the whole claim (ADR-0299).
 */
export async function getPublishedPage(token: string): Promise<PublishedRead> {
  try {
    return {
      status: "found",
      page: await garamFetch(
        `/published/${encodeURIComponent(token)}`,
        PublishedParser,
      ),
    };
  } catch (error) {
    if (error instanceof GaramApiError && error.status === 404) {
      return { status: "not-found" };
    }
    if (error instanceof GaramUnreachableError) {
      return { status: "unreachable" };
    }
    throw error;
  }
}
