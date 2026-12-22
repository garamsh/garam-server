import type {
  Comment,
  CommentList,
  Thread,
} from "@garam/design/cowork/port/model.ts";
import type { CommentPort } from "@garam/design/cowork/port/port.ts";
import type { components } from "@garam/platform-sdk-ts/api";

import * as actions from "./cowork-comment-actions";
import type { CommentReply, CommentTarget } from "./cowork-comment-actions";
import { ordering } from "./cowork-order";
import { readComments } from "./cowork-reads";
import { sendOnce } from "./cowork-sends";
import { replyStore } from "./cowork-unsent";
import { inTime } from "./cowork-wait";

type Schemas = components["schemas"];

const api = ordering(actions);

/** A refused comment call, with garam's own name for why. */
export class CommentError extends Error {
  constructor(
    readonly status: number,
    readonly code?: string,
  ) {
    super(code ?? `comment call refused: ${status}`);
    this.name = "CommentError";
  }
}

async function taken<T>(work: Promise<CommentReply<T>>): Promise<T> {
  const reply = await inTime(work);
  if (reply.ok) return reply.value;
  throw new CommentError(reply.status, reply.code);
}

const ms = (at: string) => Date.parse(at);

function readComment(
  wire: Schemas["CoworkComment"],
  thread = wire.id,
): Comment {
  return {
    id: wire.id,
    thread: wire.thread ?? thread,
    by: { id: wire.author, name: wire.name, bot: wire.bot },
    body: wire.body,
    at: ms(wire.at),
    ...(wire.editedAt && { editedAt: ms(wire.editedAt) }),
    ...(wire.deleted && { deleted: true }),
    ...(wire.resolved && {
      resolved: { by: wire.resolved.by, at: ms(wire.resolved.at) },
    }),
    ...(wire.unreached?.length && { unreached: wire.unreached }),
  };
}

function readThread(wire: Schemas["CoworkThread"]): Thread {
  return {
    id: wire.id,
    first: readComment(wire.first, wire.id),
    count: wire.count,
    lastAt: ms(wire.lastAt),
    ...(wire.place && {
      place: {
        quote: wire.place.quote,
        ...(wire.place.start !== undefined && { start: wire.place.start }),
        ...(wire.place.end !== undefined && { end: wire.place.end }),
      },
    }),
  };
}

function readList(wire: Schemas["CoworkCommentList"]): CommentList {
  return {
    threads: (wire.threads ?? []).map(readThread),
    comments: wire.comments.map((c) => readComment(c)),
    version: wire.version ?? 0,
    revision: wire.revision ?? 0,
    ...(wire.nextPageToken && { next: wire.nextPageToken }),
  };
}

/** A comment of a conversation, with where it was begun on the page. */
interface Said {
  comment: Schemas["CoworkComment"];
  place?: Schemas["CoworkPlace"];
}

/**
 * What a draft would join: the comments of its thread, or the first of
 * each conversation of the page. Undefined where it cannot all be read.
 */
async function readSaid(
  target: CommentTarget,
  page: string,
  thread: string | undefined,
): Promise<{ said: Said[]; version?: number } | undefined> {
  const said: Said[] = [];
  let version: number | undefined;
  let after: string | undefined;
  do {
    const reply = await inTime(
      readComments(target, page, { thread, after }),
    ).catch(() => undefined);
    if (!reply?.ok) return undefined;
    const list = reply.value;
    said.push(
      ...(thread
        ? list.comments.map((comment) => ({ comment }))
        : (list.threads ?? []).map((t) => ({
            comment: t.first,
            place: t.place,
          }))),
    );
    version = list.version;
    after = list.nextPageToken;
  } while (after);
  return { said, version };
}

/**
 * The comment this send made: the writer's, of the draft's words and at
 * its place, that the conversation did not hold before. Undefined where
 * that is not certain, as where there are two of them.
 */
async function findSent(
  target: CommentTarget,
  page: string,
  draft: Schemas["CoworkCommentDraft"],
  writer: string,
  known: ReadonlySet<string>,
): Promise<Schemas["CoworkComment"] | undefined> {
  const now = await readSaid(target, page, draft.thread);
  if (!now) return undefined;
  const { thread, place } = draft;
  // A place is told apart only in the version it was chosen in.
  const there = (at?: Schemas["CoworkPlace"]) =>
    thread !== undefined ||
    (place
      ? now.version === place.version &&
        at?.quote === place.quote &&
        at.start !== undefined &&
        at.start === place.at
      : !at);
  const found = now.said.filter(
    ({ comment, place: at }) =>
      comment.author === writer &&
      comment.body === draft.body &&
      !known.has(comment.id) &&
      there(at),
  );
  return found.length === 1 ? found[0].comment : undefined;
}

/**
 * The comment calls of the shared screens' port (ADR-0379), for an
 * organization's pages or for one page shared with the person. Going to
 * a conversation is the screen's, which has the router. `writer` is who
 * is signed in, by whom a send that was not answered is found again.
 */
export function commentMethods(
  target: CommentTarget,
  writer?: string,
): Omit<CommentPort, "openComment"> {
  return {
    async listComments(page, options = {}) {
      const list = await taken(readComments(target, page, options));
      return readList(list);
    },
    async addComment(page, draft) {
      const { thread, body, place } = draft;
      const box = thread
        ? `reply/${thread}`
        : `${place ? "new" : "page"}/${page}`;
      const reply = await sendOnce(
        JSON.stringify([writer, target, page, thread, body, place]),
        { about: box, body },
        () => api.writeComment(target, page, draft),
        async () => {
          const held = writer && (await readSaid(target, page, thread));
          return held ? new Set(held.said.map((s) => s.comment.id)) : undefined;
        },
        async (known) =>
          writer ? findSent(target, page, draft, writer, known) : undefined,
      );
      if (!reply.ok) throw new CommentError(reply.status, reply.code);
      return readComment(reply.value, thread);
    },
    async changeComment(page, comment, body) {
      return readComment(
        await taken(api.changeComment(target, page, comment, { body })),
      );
    },
    async deleteComment(page, comment) {
      await taken(api.removeComment(target, page, comment));
    },
    async resolveThread(page, thread, resolved) {
      return readComment(
        await taken(api.changeComment(target, page, thread, { resolved })),
      );
    },
    ...replyStore,
  };
}
