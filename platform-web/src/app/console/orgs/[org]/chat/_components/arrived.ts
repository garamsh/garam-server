import { earlierMessages } from "./earlier-messages";

/** A message whose sending was never answered. */
export interface Sent {
  to: string;
  body: string;
  /** Who wrote it; null where the session was not read. */
  me: string | null;
  /** When the newest message on screen was sent, as it was pressed. */
  after: string;
}

/**
 * Whether the conversation holds `sent`: the writer's own message of the
 * same words, newer than what was on screen, so the same words sent on
 * purpose before are not taken for it. Null where it could not be read.
 */
export async function arrived(org: string, sent: Sent) {
  // An offline browser rejects the read as it did the sending.
  const read = await earlierMessages(org, sent.to, "").catch(() => null);
  if (read?.status !== "ok") return null;
  return read.said.some(
    (message) =>
      message.sender === sent.me &&
      message.text === sent.body &&
      (!sent.after || Date.parse(message.sentAt) > Date.parse(sent.after)),
  );
}
