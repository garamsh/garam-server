import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath, refusableRead, type RefusableRead } from "./orgs";

/** One thing a member or bot said, to another or to a group (ADR-0274). */
export type ChatMessage = components["schemas"]["ChatMessage"];
/** A chat the caller takes part in, with its last message and unread count. */
export type Conversation = components["schemas"]["Conversation"];
export type ChatList = components["schemas"]["ChatList"];
/** A page of one conversation, with the token of the older page. */
export type ChatMessages = components["schemas"]["ChatMessageList"];

const ChatMessageParser = parserFor<ChatMessage>()(
  z.object({
    id: z.string(),
    kind: z.literal("chat"),
    sender: z.string(),
    recipient: z.string(),
    toGroup: z.boolean(),
    body: z.string(),
    repliedTo: z.string().optional(),
    sentAt: z.string(),
  }),
);

const ChatListParser = parserFor<ChatList>()(
  z.object({
    conversations: z.array(
      z.object({
        with: z.string(),
        group: z.boolean(),
        last: ChatMessageParser.optional(),
        unread: z.number(),
      }),
    ),
    nextPageToken: z.string().optional(),
    unread: z.number(),
  }),
);

const ChatMessageListParser = parserFor<ChatMessages>()(
  z.object({
    messages: z.array(ChatMessageParser),
    nextPageToken: z.string().optional(),
    canPost: z.boolean(),
  }),
);

/**
 * A page of the caller's conversations, the latest first
 * (`iam:chat.read`): `pageToken` is the `nextPageToken` of the page
 * before. A refusal is said as one, and an unanswered read is not an
 * empty list.
 */
export function lookupChats(
  org: string,
  pageToken?: string,
): Promise<RefusableRead<ChatList>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/chat${tokenQuery("?", pageToken)}`,
      ChatListParser,
    ),
  );
}

/**
 * A page of one conversation, oldest first (`iam:chat.read`): the
 * latest, or with `pageToken` the older page it names.
 */
export function lookupChatMessages(
  org: string,
  withGrn: string,
  pageToken?: string,
): Promise<RefusableRead<ChatMessages>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/chat/messages?with=${encodeURIComponent(withGrn)}${tokenQuery("&", pageToken)}`,
      ChatMessageListParser,
    ),
  );
}

/** The query that carries a page's token, nothing for the first page. */
function tokenQuery(lead: "?" | "&", pageToken: string | undefined): string {
  return pageToken ? `${lead}pageToken=${encodeURIComponent(pageToken)}` : "";
}
