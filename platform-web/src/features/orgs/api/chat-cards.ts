// The cards a bot asks a person with (ADR-0432), read in the shape the
// shared card draws them in.
import { isRedirectError } from "next/dist/client/components/redirect-error";
import { z } from "zod";

import {
  GaramApiError,
  garamFetchAuthenticated,
  GaramUnreachableError,
  parserFor,
  refusal,
} from "@/lib/garam";
import { logReadFailure } from "@/lib/log-read-failure";
import type { components } from "@garam/platform-sdk-ts/api";

import { everyOrgPath, type ListHow, ListHowShape, OrgId } from "./every-org";
import { orgPath, refusableRead, type RefusableRead } from "./orgs";

type Schemas = components["schemas"];

/** A card as the platform answers it. */
export type ChatCard = Schemas["ChatCard"];

/** How long the platform has to answer. */
const PATIENCE_MS = 5_000;

const CardShape = z.object({
  id: z.string(),
  org: z.string(),
  bot: z.string(),
  turn: z.string(),
  kind: z.string(),
  message: z.string(),
  choices: z.array(
    z.object({
      const: z.string(),
      title: z.string(),
      note: z.string().optional(),
    }),
  ),
  facts: z.array(
    z.object({
      name: z.string(),
      value: z.string(),
      of: z.string().optional(),
    }),
  ),
  revision: z.string(),
  // A state this does not know is drawn as one that needs a newer page.
  state: z.custom<ChatCard["state"]>((one) => typeof one === "string"),
  task: z.object({ id: z.string(), question: z.string() }).optional(),
  answer: z
    .object({
      action: z.enum(["accept", "decline", "cancel"]),
      pick: z.string().optional(),
      words: z.string().optional(),
      by: z.string(),
      at: z.string(),
    })
    .optional(),
  askedAt: z.string(),
  orgName: z.string().optional(),
  botName: z.string().optional(),
});

const ListParser = parserFor<Schemas["ChatCardList"]>()(
  z.object({
    cards: z.array(CardShape),
    nextPageToken: z.string().optional(),
  }),
);

const MyListParser = parserFor<Schemas["MyChatCardList"] & ListHow>()(
  z.object({
    cards: z.array(CardShape),
    nextPageToken: z.string().optional(),
    ...ListHowShape,
  }),
);

/**
 * The caller's cards of the chat with one bot, asked at `since` or
 * later: the list comes the latest first, so the pages behind a card
 * older than the messages on show are not read.
 */
export async function lookupChatCards(
  org: string,
  withGrn: string,
  since: string,
): Promise<RefusableRead<ChatCard[]>> {
  const cards: ChatCard[] = [];
  let token: string | undefined;
  try {
    do {
      const query = new URLSearchParams({
        with: withGrn,
        ...(token ? { pageToken: token } : {}),
      });
      const read = await refusableRead(
        garamFetchAuthenticated(
          `/orgs/${orgPath(org)}/chat/cards?${query}`,
          ListParser,
          { signal: AbortSignal.timeout(PATIENCE_MS) },
        ),
      );
      if (read.status !== "ok") return read;
      cards.push(...read.data.cards);
      token = read.data.nextPageToken;
      const oldest = read.data.cards.at(-1);
      if (oldest && Date.parse(oldest.askedAt) < Date.parse(since)) break;
    } while (token);
  } catch (error) {
    if (isRedirectError(error)) throw error;
    const failed =
      error instanceof GaramApiError || error instanceof GaramUnreachableError;
    if (!failed) throw error;
    // No such chat, or a server with no cards, holds none.
    if (error instanceof GaramApiError && error.status === 404) {
      return { status: "ok", data: [] };
    }
    logReadFailure(error);
    return { status: "unreachable" };
  }
  return { status: "ok", data: cards };
}

/**
 * A page of the caller's open cards in every organization. A refusal is
 * answered with its status, which tells it from an outage.
 */
export async function lookupMyChatCards(token?: string, org?: string) {
  try {
    const value = await garamFetchAuthenticated(
      everyOrgPath(
        "/me/chat-cards",
        token === undefined ? undefined : z.string().max(4096).parse(token),
        org === undefined ? undefined : OrgId.parse(org),
      ),
      MyListParser,
      { signal: AbortSignal.timeout(PATIENCE_MS) },
    );
    return { ok: true as const, value };
  } catch (error) {
    refusal(error);
    const status = error instanceof GaramApiError ? error.status : 0;
    return { ok: false as const, status };
  }
}
