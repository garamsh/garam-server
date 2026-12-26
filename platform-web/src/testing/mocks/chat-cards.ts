import type { ChatCard } from "@/features/orgs";

/** A waiting choice of two, asked in Acme by `bot` on the turn `turn`. */
export function chatCard(
  bot: string,
  turn: string,
  more: Partial<ChatCard> = {},
): ChatCard {
  return {
    id: "card-1",
    org: "acme",
    bot,
    turn,
    kind: "choose",
    message: "Which day?",
    choices: [
      { const: "0", title: "Monday" },
      { const: "1", title: "Friday" },
    ],
    facts: [],
    revision: "rev-1",
    state: "open",
    askedAt: "2026-12-13T09:00:00Z",
    ...more,
  };
}
