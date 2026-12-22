import type { ChatMessage } from "@/features/orgs";

/**
 * The words garam answers a chat turn with, in the bot's name, where the
 * bot gave no answer (ADR-0364): `NoticeUnanswered` and
 * `NoticeNotAllowed` in the platform's `internal/chat/turn.go`.
 */
export const NOTICES: ReadonlySet<string> = new Set([
  "The bot could not answer this message.",
  "This message was not given to the bot: you may no longer chat with it.",
]);

/**
 * Where a message of the reader's stands with no answer: `lost` where no
 * answer is coming, `waiting` where one still may.
 */
export type Outcome = "lost" | "waiting";

/**
 * The outcome of each of the reader's messages that has no answer on a
 * page of a conversation with a bot, oldest first. A message that was
 * answered, or sent again, is not among them.
 *
 * A reply that names a message answers that one alone, and one that names
 * none answers everything before it. A bot's turns are handed out and
 * ended in the order their messages were sent (ADR-0364), so a message
 * left behind a later one's reply gets none. On an older page a message
 * with nothing after it to tell by is left out, since its answer may be
 * on a newer page.
 */
export function outcomes(
  messages: readonly ChatMessage[],
  me: string,
  bot: string,
  latestPage: boolean,
): Map<string, Outcome> {
  const marks = new Map<string, Outcome>();
  // Read newest first, so what follows a message is known at it.
  const answered = new Set<string>();
  const noticed = new Set<string>();
  const resent = new Set<string>();
  let answeredAll = false;
  let passed = false;
  for (const message of [...messages].reverse()) {
    const { id, sender, repliedTo, body } = message;
    if (sender === bot) {
      if (!repliedTo) answeredAll = true;
      else if (NOTICES.has(body)) noticed.add(repliedTo);
      else answered.add(repliedTo);
      continue;
    }
    if (sender !== me) continue;
    const ended = answered.has(id) || noticed.has(id);
    if (!answeredAll && !answered.has(id) && !resent.has(id)) {
      if (noticed.has(id) || passed) marks.set(id, "lost");
      else if (latestPage) marks.set(id, "waiting");
    }
    passed ||= ended;
    if (repliedTo) resent.add(repliedTo);
  }
  return new Map([...marks].reverse());
}
