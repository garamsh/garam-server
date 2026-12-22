import type { components } from "@garam/platform-sdk-ts/api";

import type { CommentReply } from "./cowork-comment-actions";
import { inTime } from "./cowork-wait";

type Wire = components["schemas"]["CoworkComment"];
type Reply = CommentReply<Wire>;

/** A send whose answer never came: it may or may not have been kept. */
const LOST = { ok: false, status: 0 } as const;

const unanswered = new Map<
  string,
  { attempt: Promise<Reply>; known: ReadonlySet<string> }
>();
/** The comments read so far, none of which a later send can have made. */
const seen = new Set<string>();

export function sawComments(comments: readonly { id: string }[]) {
  for (const { id } of comments) seen.add(id);
}

export function forgetSends() {
  unanswered.clear();
  seen.clear();
}

/**
 * Sends one comment so that sending the same words again after no answer
 * does not post them twice. `landed` reads the conversation for a comment
 * of these words that was not there before; while the first call is still
 * on its way nothing more is posted.
 */
export async function sendOnce(
  key: string,
  post: () => Promise<Reply>,
  landed: (known: ReadonlySet<string>) => Promise<Wire | undefined>,
): Promise<Reply> {
  const before = unanswered.get(key);
  const known = before?.known ?? new Set(seen);
  const found = async (): Promise<Reply | undefined> => {
    const value = await landed(known);
    if (!value) return undefined;
    unanswered.delete(key);
    return { ok: true, value };
  };
  const answer = (attempt: Promise<Reply>) =>
    inTime(attempt).catch(() => undefined);

  if (before) {
    const late = await answer(before.attempt);
    if (!late || (!late.ok && late.status === 0)) {
      const kept = await found();
      if (kept) return kept;
      if (!late) return LOST;
    }
    unanswered.delete(key);
    if (late?.ok) return late;
  }

  const attempt = post().catch(() => LOST);
  const reply = await answer(attempt);
  if (reply && (reply.ok || reply.status !== 0)) return reply;
  unanswered.set(key, { attempt, known });
  return (await found()) ?? LOST;
}
