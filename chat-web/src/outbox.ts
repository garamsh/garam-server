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
  /** It is no longer drawn after its chat's items. */
  hidden?: boolean;
};

// A card's answer that has no receipt yet.
type Answer = { host: string; card: string; pick: string };

const at = (host: string, card: string) => `${host} ${card}`;

export class Outbox {
  private readonly words = new Map<string, Written>();
  // The words a `chat.take_back` names, by that word's own ID.
  private readonly takings = new Map<string, string>();
  // The words that are settled, which a read of what waits that began
  // before must not bring back.
  private readonly done = new Set<string>();
  private readonly answers = new Map<string, Answer>();
  // The cards whose last answer did not go through.
  private readonly failed = new Set<string>();

  constructor(private readonly changed: () => void) {}

  wrote(host: string, id: string, chat: string, text: string): void {
    this.words.set(id, { id, host, chat, text, delivery: "waiting" });
    this.changed();
  }

  answered(host: string, id: string, card: string, pick: string): void {
    this.answers.set(id, { host, card, pick });
    this.failed.delete(at(host, card));
    this.changed();
  }

  /** The answer to a card that has no receipt, by its own ID. */
  answer(host: string, card: string): (Answer & { id: string }) | undefined {
    for (const [id, one] of this.answers) {
      if (one.host === host && one.card === card) return { id, ...one };
    }
    return;
  }

  fail(host: string, card: string): void {
    this.failed.add(at(host, card));
    this.changed();
  }

  didFail(host: string, card: string): boolean {
    return this.failed.has(at(host, card));
  }

  taking(takeBack: string, id: string): void {
    this.takings.set(takeBack, id);
  }

  /** Takes what waits for a computer from an earlier opening. */
  restore(host: string, waiting: Waiting[]): void {
    for (const { word } of waiting) {
      const data = (word.data ?? {}) as Partial<Written & Answer>;
      const { chat, text, card, pick } = data;
      if (word.word === "card.answer" && card && pick !== undefined) {
        if (!this.done.has(word.id) && !this.answers.has(word.id)) {
          this.answered(host, word.id, card, pick);
        }
        continue;
      }
      if (word.word !== "chat.write" || !chat || text === undefined) continue;
      if (this.done.has(word.id) || this.words.has(word.id)) continue;
      this.wrote(host, word.id, chat, text);
    }
  }

  heard({ from, word }: Heard): void {
    // Once among its chat's items, a word is the item alone.
    if (word.word === "chat.page") {
      const { items } = word.data as { items: { sentId?: string }[] };
      for (const { sentId } of items) {
        if (sentId && this.words.get(sentId)?.host === from) {
          this.forget(sentId);
        }
      }
      return;
    }
    if (word.word === "erase") return this.erase(from, word.data as never);
    if (word.word !== "receipt" || !word.answers) return;
    const { outcome, reason } = word.data as {
      outcome: string;
      reason?: string;
    };
    this.done.add(word.answers);
    const taken = this.takings.get(word.answers);
    if (taken !== undefined) {
      this.takings.delete(word.answers);
      // Refused, it was too late, and its own receipt says what became.
      if (outcome === "taken_back") {
        this.done.add(taken);
        this.drop(from, taken);
        this.end(from, taken, "taken_back");
      }
      return;
    }
    const answer = this.answers.get(word.answers);
    if (answer?.host === from) {
      this.drop(from, word.answers);
      // Of a card that changed, the card itself says so.
      if (outcome === "refused" && reason !== "changed") {
        this.fail(from, answer.card);
      }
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

  // What will not be done is set apart before anything is deleted
  // (spec 10.8).
  private erase(
    host: string,
    data: {
      all?: boolean;
      items?: { kind: string; id: string }[];
      undelivered?: string[];
    },
  ): void {
    for (const id of data.undelivered ?? []) {
      this.end(host, id, "not_delivered");
    }
    const chats = new Set(
      (data.items ?? [])
        .filter((one) => one.kind === "chat" || one.kind === "meeting")
        .map((one) => one.id),
    );
    for (const one of this.all()) {
      const had = one.delivery === "received" || one.delivery === "taken_back";
      if (one.host === host && had && (data.all || chats.has(one.chat))) {
        this.forget(one.id);
      }
    }
  }

  /** The link gave a word up without a receipt. */
  unsent(host: string, word: Word): void {
    const { chat, text } = (word.data ?? {}) as Partial<Written>;
    // One whose text was not read back yet is kept all the same.
    if (word.word === "chat.write" && chat && text !== undefined) {
      if (!this.done.has(word.id) && !this.words.has(word.id)) {
        this.wrote(host, word.id, chat, text);
      }
    }
    this.done.add(word.id);
    this.drop(host, word.id);
    this.end(host, word.id, "not_delivered");
  }

  private drop(host: string, id: string): void {
    if (this.answers.get(id)?.host !== host) return;
    this.answers.delete(id);
    this.changed();
  }

  /**
   * A chat opened anew shows what its computer has among its items, so a
   * word it received is not drawn after them again.
   */
  reopened(host: string, chat: string): void {
    for (const one of this.of(host, chat)) {
      if (one.delivery === "received") one.hidden = true;
    }
  }

  private end(host: string, id: string, delivery: Delivery): void {
    const one = this.words.get(id);
    if (one?.host !== host) return;
    one.delivery = delivery;
    if (delivery === "not_delivered") one.hidden = false;
    this.changed();
  }

  forget(id: string): void {
    this.done.add(id);
    if (this.words.delete(id)) this.changed();
  }

  /** Forgets the words of computers that are no longer listed. */
  only(hosts: Set<string>): void {
    for (const one of this.words.values()) {
      if (!hosts.has(one.host)) this.words.delete(one.id);
    }
    for (const [id, one] of this.answers) {
      if (!hosts.has(one.host)) this.answers.delete(id);
    }
  }

  /** In the order they were written. */
  all(): Written[] {
    return [...this.words.values()];
  }

  of(host: string, chat: string): Written[] {
    return this.all().filter(
      (one) => one.host === host && one.chat === chat && !one.hidden,
    );
  }
}
