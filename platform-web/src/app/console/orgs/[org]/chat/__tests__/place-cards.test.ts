import { describe, expect, it } from "vitest";

import type { ChatMessage } from "@/features/orgs";
import { chatCard } from "@/testing/mocks/chat-cards";

import { placeCards } from "../_components/place-cards";

const said = (id: string, sender: string, repliedTo?: string) =>
  ({ id, sender, repliedTo }) as ChatMessage;

describe("where a chat's cards are drawn", () => {
  it("is the last answer of the turn, or else the turn's message", () => {
    const messages = [
      said("1", "me"),
      said("2", "bot", "1"),
      said("3", "bot", "1"),
      said("4", "me"),
    ];
    const answered = chatCard("bot", "1", { id: "a" });
    const waiting = chatCard("bot", "4", { id: "b" });
    const elsewhere = chatCard("bot", "0", { id: "c" });

    expect(placeCards([answered, waiting, elsewhere], messages, "bot")).toEqual(
      new Map([
        ["3", [answered]],
        ["4", [waiting]],
      ]),
    );
  });

  it("keeps the cards of one message in the order they were asked", () => {
    const first = chatCard("bot", "1", { id: "a" });
    const second = chatCard("bot", "1", {
      id: "b",
      askedAt: "2026-12-13T09:05:00Z",
    });

    expect(
      placeCards([second, first], [said("1", "me")], "bot").get("1"),
    ).toEqual([first, second]);
  });
});
