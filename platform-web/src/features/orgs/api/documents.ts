import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath, refusableRead, type RefusableRead } from "./orgs";

/** A document without its content, as a list shows it (ADR-0277). */
export type DocumentSummary = components["schemas"]["DocumentSummary"];
/** A page of the organization's documents, the latest change first. */
export type DocumentList = components["schemas"]["DocumentList"];
/** A document with its content and what the caller may do to it. */
export type OrgDocument = components["schemas"]["Document"];
export type DocumentFolder = components["schemas"]["DocumentFolder"];
export type DocumentFolderList = components["schemas"]["DocumentFolderList"];

const Format = z.enum(["md", "html", "txt", "canvas"]);
const Access = z.enum(["edit", "view"]);

const summary = {
  id: z.string(),
  title: z.string(),
  description: z.string(),
  format: Format,
  folder: z.string().optional(),
  access: Access,
  author: z.string(),
  editor: z.string(),
  version: z.number(),
  createdAt: z.string(),
  changedAt: z.string(),
};

const DocumentListParser = parserFor<DocumentList>()(
  z.object({
    documents: z.array(z.object(summary)),
    next: z.string().optional(),
  }),
);

const DocumentParser = parserFor<OrgDocument>()(
  z.object({
    ...summary,
    content: z.string(),
    canEdit: z.boolean(),
    canShare: z.boolean(),
  }),
);

const FolderListParser = parserFor<DocumentFolderList>()(
  z.object({
    folders: z.array(
      z.object({ id: z.string(), name: z.string(), documents: z.number() }),
    ),
    top: z.number(),
  }),
);

/**
 * A page of the organization's documents (`iam:document.read`): of one
 * folder, of the top with `top`, or of every folder when none is named;
 * `before` is the `next` of the page before. A refusal is said as one,
 * and an unanswered read is not an empty list.
 */
export function lookupDocuments(
  org: string,
  where: { folder?: string; before?: string } = {},
): Promise<RefusableRead<DocumentList>> {
  const query = new URLSearchParams({
    ...(where.folder ? { folder: where.folder } : {}),
    ...(where.before ? { before: where.before } : {}),
  }).toString();
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/documents${query ? `?${query}` : ""}`,
      DocumentListParser,
    ),
  );
}

/** The organization's folders with how many documents each holds. */
export function lookupDocumentFolders(
  org: string,
): Promise<RefusableRead<DocumentFolderList>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/document-folders`,
      FolderListParser,
    ),
  );
}

/**
 * One document with its content. A document that does not exist, or
 * belongs to another organization, is not found.
 */
export function lookupDocument(
  org: string,
  id: string,
): Promise<RefusableRead<OrgDocument>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/documents/${encodeURIComponent(id)}`,
      DocumentParser,
    ),
  );
}
