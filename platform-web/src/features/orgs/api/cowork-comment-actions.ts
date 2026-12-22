"use server";

import { z } from "zod";

import {
  GaramApiError,
  garamFetchAuthenticated,
  parserFor,
  refusal,
} from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import {
  CommentListParser,
  CommentShape,
  servesPageComments,
  SharedPageParser,
} from "./cowork-sharing";

type Schemas = components["schemas"];

/** A page comments are on: an organization's, or one shared. */
export type CommentTarget = { org: string } | { share: string };

/**
 * What a comment call answers. A thrown error's words do not reach the
 * browser, so a refusal is returned with its status and garam's code.
 */
export type CommentReply<T> =
  { ok: true; value: T } | { ok: false; status: number; code?: string };

const Id = z.string().min(1).max(512);
const Target = z.union([z.object({ org: Id }), z.object({ share: Id })]);

const CommentParser = parserFor<Schemas["CoworkComment"]>()(CommentShape);

/** The address of the page's comments; a share is its own page. */
function commentsPath(target: CommentTarget, page: string): string {
  const of = Target.parse(target);
  return "share" in of
    ? `/me/cowork/shared/${encodeURIComponent(of.share)}/comments`
    : `/orgs/${encodeURIComponent(of.org)}/cowork/nodes/${encodeURIComponent(Id.parse(page))}/comments`;
}

function send(method: string, body?: unknown): RequestInit {
  return body === undefined
    ? { method }
    : {
        method,
        headers: { "content-type": "application/json" },
        body: JSON.stringify(body),
      };
}

async function reply<T>(run: () => Promise<T>): Promise<CommentReply<T>> {
  try {
    return { ok: true, value: await run() };
  } catch (error) {
    // Throws what is no refusal of the API's, a sign-in redirect too.
    refusal(error);
    const api = error instanceof GaramApiError ? error : null;
    return {
      ok: false,
      status: api?.status ?? 0,
      code: api?.reason?.code,
    };
  }
}

/** Whether a page of an organization takes conversations. */
export async function commentsServedOn(org: string, page: string) {
  return servesPageComments(Id.parse(org), Id.parse(page));
}

export async function readComments(
  target: CommentTarget,
  page: string,
  query: { thread?: string; resolved?: boolean; after?: string },
) {
  return reply(() => {
    const asked = new URLSearchParams();
    if (query.thread) asked.set("thread", Id.parse(query.thread));
    if (query.resolved) asked.set("resolved", "true");
    if (query.after) asked.set("pageToken", query.after);
    const said = asked.toString();
    return garamFetchAuthenticated(
      `${commentsPath(target, page)}${said ? `?${said}` : ""}`,
      CommentListParser,
    );
  });
}

export async function writeComment(
  target: CommentTarget,
  page: string,
  draft: Schemas["CoworkCommentDraft"],
) {
  return reply(() =>
    garamFetchAuthenticated(
      commentsPath(target, page),
      CommentParser,
      send("POST", draft),
    ),
  );
}

export async function changeComment(
  target: CommentTarget,
  page: string,
  comment: string,
  change: Schemas["CoworkCommentChange"],
) {
  return reply(() =>
    garamFetchAuthenticated(
      `${commentsPath(target, page)}/${encodeURIComponent(Id.parse(comment))}`,
      CommentParser,
      send("PATCH", change),
    ),
  );
}

export async function removeComment(
  target: CommentTarget,
  page: string,
  comment: string,
) {
  return reply(async () => {
    await garamFetchAuthenticated(
      `${commentsPath(target, page)}/${encodeURIComponent(Id.parse(comment))}`,
      z.unknown(),
      send("DELETE"),
    );
    return null;
  });
}

/** A shared page as it stands, for the poll of an open one. */
export async function readSharedPage(share: string) {
  return reply(() =>
    garamFetchAuthenticated(
      `/me/cowork/shared/${encodeURIComponent(Id.parse(share))}`,
      SharedPageParser,
    ),
  );
}
