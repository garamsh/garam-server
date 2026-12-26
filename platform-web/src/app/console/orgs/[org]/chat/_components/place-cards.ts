import type { ChatCard, ChatMessage } from "@/features/orgs";

/**
 * The cards of a page of a chat by the message each is drawn under: the
 * bot's last answer to the turn that asked, or else the message of that
 * turn. A card of a turn on neither is left to its own page.
 */
export function placeCards(
  cards: readonly ChatCard[],
  messages: readonly ChatMessage[],
  bot: string,
): Map<string, ChatCard[]> {
  const placed = new Map<string, ChatCard[]>();
  const oldestFirst = [...cards].sort(
    (a, b) => Date.parse(a.askedAt) - Date.parse(b.askedAt),
  );
  for (const card of oldestFirst) {
    const answer = messages.findLast(
      (m) => m.sender === bot && m.repliedTo === card.turn,
    );
    const at = (answer ?? messages.find((m) => m.id === card.turn))?.id;
    if (at) placed.set(at, [...(placed.get(at) ?? []), card]);
  }
  return placed;
}
