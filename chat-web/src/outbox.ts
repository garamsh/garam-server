// The owner's words that are not yet among a chat's items, and how far
// each got (spec 10.5), as the phone's app says it
// (garam-mobile/lib/host/link/outbox.dart). The link keeps the words
// that wait, so they are here again after the page is opened anew.

import type { Heard } from "./link";
import type { Waiting } from "./peers";
import type { Word } from "@garam/remote-ts/word";

export type Delivery = "waiting" | "received" | "taken_back" | "not_delivered";

export type Written = {
  id: string;
  host: string;
  chat: string;
  text: string;
  delivery: Delivery;
};

export class Outbox {
  private readonly words = new Map<string, Written>();
  // The words a `chat.take_back` names, by that word's own ID.
  private readonly takings = new Map<string, string>();

  constructor(private readonly changed: () => void) {}

  wrote(host: string, id: string, chat: string, text: string): void {
    this.words.set(id, { id, host, chat, text, delivery: "waiting" });
    this.changed();
  }

  taking(takeBack: string, id: string): void {
    this.takings.set(takeBack, id);
  }

  /** Takes what waits for a computer from an earlier opening. */
  restore(host: string, waiting: Waiting[]): void {
    for (const { word } of waiting) {
      const { chat, text } = (word.data ?? {}) as Partial<Written>;
      if (word.word !== "chat.write" || !chat || text === undefined) continue;
      if (!this.words.has(word.id)) this.wrote(host, word.id, chat, text);
    }
  }

  heard({ from, word }: Heard): void {
    if (word.word !== "receipt" || !word.answers) return;
    const { outcome } = word.data as { outcome: string };
    const taken = this.takings.get(word.answers);
    if (taken !== undefined) {
      this.takings.delete(word.answers);
      // Refused, it was too late, and its own receipt says what became.
      if (outcome === "taken_back") this.end(from, taken, "taken_back");
      return;
    }
    this.end(
      from,
      word.answers,
      outcome === "received" || outcome === "taken_back"
        ? outcome
        : "not_delivered",
    );
  }

  /** The link gave a word up without a receipt. */
  unsent(host: string, word: Word): void {
    this.end(host, word.id, "not_delivered");
  }

  private end(host: string, id: string, delivery: Delivery): void {
    const one = this.words.get(id);
    if (one?.host !== host) return;
    one.delivery = delivery;
    this.changed();
  }

  forget(id: string): void {
    if (this.words.delete(id)) this.changed();
  }

  /** Forgets the words of computers that are no longer listed. */
  only(hosts: Set<string>): void {
    for (const one of this.words.values()) {
      if (!hosts.has(one.host)) this.words.delete(one.id);
    }
  }

  /** In the order they were written. */
  all(): Written[] {
    return [...this.words.values()];
  }

  of(host: string, chat: string): Written[] {
    return this.all().filter((one) => one.host === host && one.chat === chat);
  }
}
