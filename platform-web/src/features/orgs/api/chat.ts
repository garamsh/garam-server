import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { everyOrgPath, type OrgRead } from "./every-org";
import { orgPath, refusableRead, type RefusableRead } from "./orgs";

/** One thing a member or bot said, to another or to a group (ADR-0274). */
export type ChatMessage = components["schemas"]["ChatMessage"];
/** A chat the caller takes part in, with its last message and unread count. */
export type Conversation = components["schemas"]["Conversation"];
export type ChatList = components["schemas"]["ChatList"];
/*
 * The contract's `MyChat` and `MyChatList` (garam ADR-0398), declared
 * here: the SDK that carries them also requires fields of a team that
 * garam does not send yet.
 */
export type { OrgRead };
/** A chat of the caller's, with the organization it is in. */
export type MyChat = Conversation & {
  org: string;
  orgName: string;
  withName?: string;
  /** The other one is a bot that is gone. */
  gone?: boolean;
  teams: { grn: string; name: string }[];
  moreTeams: number;
};
export type MyChatList = {
  conversations: MyChat[];
  unread: number;
  orgs?: OrgRead[];
  nextPageToken?: string;
};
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

const MyChatListParser = parserFor<MyChatList>()(
  z.object({
    conversations: z.array(
      z.object({
        org: z.string(),
        orgName: z.string(),
        with: z.string(),
        withName: z.string().optional(),
        gone: z.boolean().optional(),
        name: z.string().optional(),
        archived: z.boolean().optional(),
        group: z.boolean(),
        last: ChatMessageParser.optional(),
        unread: z.number(),
        teams: z.array(z.object({ grn: z.string(), name: z.string() })),
        moreTeams: z.number(),
      }),
    ),
    unread: z.number(),
    orgs: z
      .array(
        z.object({
          org: z.string(),
          name: z.string(),
          state: z.enum(["read", "slow", "unavailable"]),
        }),
      )
      .optional(),
    nextPageToken: z.string().optional(),
  }),
);

/**
 * The caller's conversations in every organization, the latest first
 * (`listMyChats`), or those of `only`, which tries again one that was
 * slow or could not be read.
 */
export async function lookupMyChats(
  pageToken?: string,
  only?: string,
): Promise<RefusableRead<MyChatList>> {
  return refusableRead(
    garamFetchAuthenticated(
      everyOrgPath("/me/chats", pageToken, only),
      MyChatListParser,
    ),
  );
}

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
