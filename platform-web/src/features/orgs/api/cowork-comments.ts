import type {
  Comment,
  CommentList,
  Thread,
} from "@garam/design/cowork/port/model.ts";
import type { CommentPort } from "@garam/design/cowork/port/port.ts";
import type { components } from "@garam/platform-sdk-ts/api";

import * as api from "./cowork-comment-actions";
import type { CommentReply, CommentTarget } from "./cowork-comment-actions";
import { replyStore } from "./cowork-unsent";
import { inTime } from "./cowork-wait";

type Schemas = components["schemas"];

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

/**
 * The comment calls of the shared screens' port (ADR-0379), for an
 * organization's pages or for one page shared with the person. Going to
 * a conversation is the screen's, which has the router.
 */
export function commentMethods(
  target: CommentTarget,
): Omit<CommentPort, "openComment"> {
  return {
    async listComments(page, options = {}) {
      return readList(await taken(api.readComments(target, page, options)));
    },
    async addComment(page, draft) {
      return readComment(
        await taken(api.writeComment(target, page, draft)),
        draft.thread,
      );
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
