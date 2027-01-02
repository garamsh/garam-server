import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath, refusableRead, type RefusableRead } from "./orgs";

/** One thing a member or bot said, to another or to a group (ADR-0274). */
export type ChatMessage = components["schemas"]["ChatMessage"];
/** A page of one conversation, with the token of the older page. */
export type ChatMessages = components["schemas"]["ChatMessageList"];
/** A bot the organization declared on a cluster, which the caller may chat with. */
export type ChatBot = components["schemas"]["ChatBot"];

const ChatMessageParser = parserFor<ChatMessage>()(
  z.object({
    id: z.string(),
    kind: z.literal("chat"),
    sender: z.string(),
    recipient: z.string(),
    toGroup: z.boolean(),
    body: z.string(),
    repliedTo: z.string().optional(),
    quoted: z
      .object({
        sender: z.string(),
        body: z.string(),
        again: z.boolean(),
        quoted: z.object({ sender: z.string(), body: z.string() }).optional(),
      })
      .optional(),
    requestId: z.string().optional(),
    sentAt: z.string(),
    failure: z.object({ reason: z.string(), alone: z.boolean() }).optional(),
  }),
);

const ChatMessageListParser = parserFor<ChatMessages>()(
  z.object({
    messages: z.array(ChatMessageParser),
    nextPageToken: z.string().optional(),
    canPost: z.boolean(),
    suggest: z.boolean().optional(),
    suggestion: z.string().optional(),
  }),
);

const ChatBotListParser = parserFor<components["schemas"]["ChatBotList"]>()(
  z.object({
    bots: z.array(
      z.object({
        grn: z.string(),
        name: z.string(),
        namespace: z.string(),
        instance: z.string(),
        instanceName: z.string(),
        ai: z
          .object({
            engine: z.string(),
            company: z.string().optional(),
            model: z.string().optional(),
            reportedBy: z.enum(["pc", "declaration"]),
          })
          .optional(),
        look: z.custom<components["schemas"]["BotLook"]>().optional(),
        availability: z
          .object({
            status: z.enum(["True", "False", "Unknown"]),
            reason: z.string(),
          })
          .optional(),
      }),
    ),
  }),
);

/**
 * The bots the organization declared on its clusters that the caller
 * may chat with (`iam:chat.read`, ADR-0303), each with the place it runs
 * on: the list the desktop starts a chat from.
 */
export async function lookupChatBots(
  org: string,
  signal?: AbortSignal,
): Promise<RefusableRead<ChatBot[]>> {
  const read = await refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/chat/bots`,
      ChatBotListParser,
      { signal },
    ),
  );
  return read.status === "ok" ? { status: "ok", data: read.data.bots } : read;
}

/**
 * A page of one conversation, oldest first (`iam:chat.read`): the
 * latest, or with `pageToken` the older page it names.
 */
export function lookupChatMessages(
  org: string,
  withGrn: string,
  pageToken?: string,
  signal?: AbortSignal,
): Promise<RefusableRead<ChatMessages>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/chat/messages?with=${encodeURIComponent(withGrn)}${tokenQuery("&", pageToken)}`,
      ChatMessageListParser,
      { signal },
    ),
  );
}

/** The query that carries a page's token, nothing for the first page. */
function tokenQuery(lead: "?" | "&", pageToken: string | undefined): string {
  return pageToken ? `${lead}pageToken=${encodeURIComponent(pageToken)}` : "";
}
