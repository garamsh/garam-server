// What this browser keeps of each device it exchanges words with: the
// numbers of what came and of what it sends (spec 9). A conversation is
// not part of it. Of its own words only the kept ones stay, until the
// other side has them.

import {
  Numbers,
  type Change,
  type Marks,
  type Row,
} from "@garam/remote-ts/numbers";
import type { Class, Word } from "@garam/remote-ts/word";

import { kept } from "./device";
import { locked, run } from "./store";

/** A kept word the other device is not known to have. */
export type Waiting = {
  number: number;
  word: Word;
  /** Its envelope's end, which sealing it again does not move. */
  until: number;
  /** garam took it. */
  sent?: boolean;
};

export type Peer = {
  marks: Marks;
  rows: Row[];
  /** The last number given in each class. */
  given: Record<Class, number>;
  /** When the last envelope to it was sealed. */
  at: number;
  outbox: Waiting[];
};

const none = (): Peer => ({
  marks: { through: 0, known: 0, live: 0, latest: 0, received: 0 },
  rows: [],
  given: { kept: 0, live: 0, latest: 0 },
  at: 0,
  outbox: [],
});

export const numbersOf = (peer: Peer) => new Numbers(peer.marks, peer.rows);

/** The account and device that a browser's words are counted under. */
export type Self = { account: string; id: string };

/** Another device was approved in this one's place, or none is kept. */
export class Gone extends Error {
  constructor() {
    super("gone");
  }
}

const key = (self: Self, other: string) => [self.id, other];

export async function peer(self: Self, other: string): Promise<Peer> {
  const found = await run<Peer | undefined>("peers", "readonly", (on) =>
    on.get(key(self, other)),
  );
  return found ?? none();
}

/**
 * Changes what is kept of one device and stores it in one transaction,
 * and only while this browser's keys are the ones kept: a sign-out
 * leaves nothing for it to write.
 */
export function change<T>(
  self: Self,
  other: string,
  work: (held: Peer) => T,
): Promise<T> {
  return locked(async () => {
    if ((await kept(self.account))?.id !== self.id) throw new Gone();
    const held = await peer(self, other);
    const answer = work(held);
    await run("peers", "readwrite", (on) => on.put(held, key(self, other)));
    return answer;
  });
}

/** Makes what is kept what an opened envelope changed of it. */
export function apply(held: Peer, change: Change): void {
  const rows = new Map(held.rows.map((row) => [row.number, row]));
  for (const row of change.put) rows.set(row.number, row);
  for (const number of change.forget) rows.delete(number);
  held.rows = [...rows.values()];
  held.marks = change.marks;
  held.outbox = held.outbox.filter((one) => one.number > held.marks.received);
}

/** The lowest number still kept, or the next where none is (spec 9.4). */
export function oldest(held: Peer): number {
  return Math.min(held.given.kept + 1, ...held.outbox.map((one) => one.number));
}
