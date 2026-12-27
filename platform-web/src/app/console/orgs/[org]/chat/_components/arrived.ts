import { earlierMessages } from "./earlier-messages";

/** A message whose sending was never answered. */
export interface Sent {
  to: string;
  body: string;
  /** The sender's name for this one message. */
  requestId: string;
}

/**
 * Whether the conversation holds `sent`, by the name it was sent with.
 * Null where it could not be read.
 */
export async function arrived(org: string, sent: Sent) {
  // An offline browser rejects the read as it did the sending.
  const read = await earlierMessages(org, sent.to, "").catch(() => null);
  if (read?.status !== "ok") return null;
  return read.said.some((message) => message.requestId === sent.requestId);
}

/**
 * A new name for a message. `crypto.randomUUID` is absent from a page
 * served without TLS; these bytes are not.
 */
export const newRequestId = () =>
  Array.from(crypto.getRandomValues(new Uint8Array(16)), (byte) =>
    byte.toString(16).padStart(2, "0"),
  ).join("");
