"use client";

import type { CardPort } from "@garam/design/chat/card/port.ts";
import { useMemo } from "react";

import { useTimeZone } from "@/hooks/use-time-zone";
import {
  answerChatCard,
  type CardPressed,
  TASK_CHANGED,
} from "@/features/orgs/actions";
import { clockOf } from "@/lib/chat-time";
import { useTranslator } from "@/lib/messages/locale-context";

class Refused extends Error {
  constructor(readonly pressed: Extract<CardPressed, { status: "error" }>) {
    super(pressed.message);
  }
}

/**
 * What the console does for a bot's card (ADR-0432) asked in the
 * organization.
 */
export function useCardPort(org: string): CardPort {
  const t = useTranslator();
  const timeZone = useTimeZone("UTC");
  return useMemo<CardPort>(
    () => ({
      say: (word, values) => t(word, values),
      time: (at) => clockOf(at, timeZone),
      answer: async (card, revision, answer) => {
        const pressed = await answerChatCard({
          org,
          id: card.id,
          revision,
          ...answer,
        });
        // The lists polled here are read again at once.
        dispatchEvent(new Event(TASK_CHANGED));
        if (pressed.status === "error") throw new Refused(pressed);
      },
      changed: (error) => error instanceof Refused && error.pressed.changed,
      why: (error) =>
        error instanceof Refused ? error.message : t("chat.refused"),
    }),
    [org, t, timeZone],
  );
}
