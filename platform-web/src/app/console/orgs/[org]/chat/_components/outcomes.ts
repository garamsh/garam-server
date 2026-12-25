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
 * A reply that names a message answers that one alone. A cluster bot's
 * turns are handed out and ended in the order their messages were sent,
 * each with a reply that names its message (ADR-0360, ADR-0364): a
 * message left behind a later one's reply gets none, and what the bot
 * says naming no message answers nothing. Another bot keeps no such
 * order, so what it says naming none answers everything before it, and
 * only garam's notice says that no answer is coming. On an older page a
 * message with nothing after it to tell by is left out, since its answer
 * may be on a newer page.
 */
export function outcomes(
  messages: readonly ChatMessage[],
  me: string,
  bot: string,
  latestPage: boolean,
  cluster: boolean,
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
      if (!repliedTo) answeredAll ||= !cluster;
      else if (NOTICES.has(body)) noticed.add(repliedTo);
      else answered.add(repliedTo);
      continue;
    }
    if (sender !== me) continue;
    const ended = answered.has(id) || noticed.has(id);
    if (!answeredAll && !answered.has(id) && !resent.has(id)) {
      if (noticed.has(id) || (cluster && passed)) marks.set(id, "lost");
      else if (latestPage) marks.set(id, "waiting");
    }
    passed ||= ended;
    // A reply in the same words says the message again; any other one
    // quotes it.
    if (repliedTo && message.quoted?.again) resent.add(repliedTo);
  }
  return new Map([...marks].reverse());
}
