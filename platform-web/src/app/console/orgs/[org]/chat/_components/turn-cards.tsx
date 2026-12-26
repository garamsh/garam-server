"use client";

import { ChatCard } from "@garam/design/chat/card/card.tsx";

import type { ChatCard as Card } from "@/features/orgs";

import { useCardPort } from "../../../../_components/use-card-port";

/** The cards drawn under one message, as the shared card draws them. */
export function TurnCards({
  cards,
  asker,
}: {
  cards: readonly Card[];
  asker: string;
}) {
  return cards.map((card) => (
    <TurnCard key={card.id} card={card} asker={asker} />
  ));
}

function TurnCard({ card, asker }: { card: Card; asker: string }) {
  const port = useCardPort(card.org);
  return <ChatCard card={card} asker={asker} port={port} />;
}
