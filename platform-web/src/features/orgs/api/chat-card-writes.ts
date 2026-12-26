"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { GaramApiError, garamFetchAuthenticated, refusal } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator, type MessageKey } from "@/lib/messages";
import type { components } from "@garam/platform-sdk-ts/api";

type Schemas = components["schemas"];

const Id = z
  .string()
  .min(1)
  .max(512)
  .refine((id) => id !== "." && id !== "..");

const Press = z.object({
  org: Id,
  id: Id,
  revision: z.string().min(1).max(256),
  action: z.enum(["accept", "decline", "cancel"]),
  pick: z.string().max(64).optional(),
  words: z.string().max(2000).optional(),
});

// The refusals that say what became of the card. A card that changed is
// said by the card itself.
const SAID: Partial<Record<string, MessageKey>> = {
  "chat.answered": "chat.cardAnswered",
  "chat.card_withdrawn": "chat.cardWithdrawn",
};

export type CardPressed =
  { status: "done" } | { status: "error"; message: string; changed: boolean };

/** Answers a card with what was pressed on it, at the revision seen. */
export async function answerChatCard(
  press: z.input<typeof Press>,
): Promise<CardPressed> {
  const t = translator(await readLocale());
  const parsed = Press.safeParse(press);
  if (!parsed.success) {
    return { status: "error", message: t("chat.refused"), changed: false };
  }
  const { org, id, ...draft } = parsed.data;
  let pressed: CardPressed = { status: "done" };
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/chat/cards/${encodeURIComponent(id)}/answer`,
      z.unknown(),
      {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify(draft satisfies Schemas["ChatCardAnswerDraft"]),
      },
    );
  } catch (error) {
    const code =
      error instanceof GaramApiError ? error.reason?.code : undefined;
    const said = code ? SAID[code] : undefined;
    pressed = {
      status: "error",
      message: said ? t(said) : refusal(error).message,
      changed: code === "chat.card_changed",
    };
  }
  // A refusal too may leave the card other than it was drawn.
  revalidatePath(`/console/orgs/${org}/chat`, "layout");
  return pressed;
}
