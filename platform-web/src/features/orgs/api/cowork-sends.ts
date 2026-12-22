import { inlineOut } from "@garam/design/cowork/editor/inline.ts";
import type { components } from "@garam/platform-sdk-ts/api";

import type { CommentReply } from "./cowork-comment-actions";
import { inTime } from "./cowork-wait";

type Wire = components["schemas"]["CoworkComment"];
type Reply = CommentReply<Wire>;

/** A send whose answer never came: it may or may not have been kept. */
const LOST = { ok: false, status: 0 } as const;

/** The IDs a conversation held before a send, where it could be read. */
type Known = ReadonlySet<string> | undefined;

/** The box a comment is sent from and the words it sends. */
interface Words {
  about: string;
  body: string;
}

const unanswered = new Map<
  string,
  Words & {
    attempt: Promise<Reply>;
    known: Known;
    /** The box has held other words since, so sending these is new. */
    rewritten: boolean;
  }
>();

export function forgetSends() {
  unanswered.clear();
}

/** Told what a box holds now, by the key its unsent words are kept by. */
export function noteBox(key: string, html: string) {
  for (const sent of unanswered.values()) {
    if (key.endsWith(` ${sent.about}`) && inlineOut(html).trim() !== sent.body)
      sent.rewritten = true;
  }
}

/**
 * Sends one comment so that sending the same words again after no answer
 * does not post them twice. `before` reads what the conversation holds
 * ahead of the post, and `landed` reads it for a comment of these words
 * that was not among them; while the first call is still on its way
 * nothing more is posted. Words the box was emptied of or changed from
 * are posted anew once the first call has ended.
 */
export async function sendOnce(
  key: string,
  words: Words,
  post: () => Promise<Reply>,
  before: () => Promise<Known>,
  landed: (known: ReadonlySet<string>) => Promise<Wire | undefined>,
): Promise<Reply> {
  const lost = unanswered.get(key);
  let known = lost?.known;
  const found = async (): Promise<Reply | undefined> => {
    const value = known && (await landed(known));
    if (!value) return undefined;
    unanswered.delete(key);
    return { ok: true, value };
  };
  const answer = (attempt: Promise<Reply>) =>
    inTime(attempt).catch(() => undefined);

  let anew = !lost;
  if (lost) {
    const late = await answer(lost.attempt);
    if (late && lost.rewritten) {
      anew = true;
    } else if (!late || (!late.ok && late.status === 0)) {
      const kept = await found();
      if (kept) return kept;
      if (!late) return LOST;
    }
    unanswered.delete(key);
    if (late?.ok && !anew) return late;
  }
  if (anew) known = await before();

  const attempt = post().catch(() => LOST);
  const reply = await answer(attempt);
  if (reply && (reply.ok || reply.status !== 0)) return reply;
  unanswered.set(key, { ...words, attempt, known, rewritten: false });
  return (await found()) ?? LOST;
}
