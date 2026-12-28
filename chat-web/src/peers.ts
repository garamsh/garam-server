// What this browser keeps of each device it exchanges words with: the
// numbers of what came and of what it sends (spec 9). A conversation is
// not part of it. Of its own words only the kept ones stay, until the
// other side has them.

import type { Signed } from "@garam/remote-ts/document";
import {
  Numbers,
  type Change,
  type Marks,
  type Row,
} from "@garam/remote-ts/numbers";
import type { Class, Word } from "@garam/remote-ts/word";

import type { Kept } from "./device";
import { locked, run, together } from "./store";

/** A kept word the other device is not known to have. */
export type Waiting = {
  number: number;
  word: Word;
  /** Its envelope's end, which sealing it again does not move. */
  until: number;
  /** garam took it. */
  sent?: boolean;
  /** It was given to garam, which may have taken it. */
  tried?: boolean;
};

/** What a computer said to delete, up to the time of its envelope. */
export type Erased = {
  at: number;
  all?: boolean;
  items: Record<string, unknown>[];
};

/** How long an erase is remembered (spec 10.8). */
export const ERASED_FOR = 8 * 24 * 60 * 60 * 1000;

export type Peer = {
  marks: Marks;
  rows: Row[];
  /** The last number given in each class. */
  given: Record<Class, number>;
  /** When the last envelope to it was sealed. */
  at: number;
  outbox: Waiting[];
  /** The last key document taken of it (spec 4.4). */
  keyDocument?: Signed;
  erased?: Erased[];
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
 * Changes what is kept of one device, and only while this browser's
 * keys are the ones kept: both are read and it is written in one
 * transaction, so a sign-out, which clears all of it, leaves nothing to
 * write.
 */
export function change<T>(
  self: Self,
  other: string,
  work: (held: Peer) => T,
): Promise<T> {
  return locked(async () => {
    let answer!: T;
    let failed: unknown;
    await together(["browsers", "peers"], (transaction) => {
      const browser = transaction.objectStore("browsers").get(self.account);
      browser.onsuccess = () => {
        if ((browser.result as Kept | undefined)?.id !== self.id) {
          failed = new Gone();
          return;
        }
        const peers = transaction.objectStore("peers");
        const got = peers.get(key(self, other));
        got.onsuccess = () => {
          const held = (got.result as Peer | undefined) ?? none();
          try {
            answer = work(held);
            peers.put(held, key(self, other));
          } catch (error) {
            failed = error;
            transaction.abort();
          }
        };
      };
    }).catch((error: unknown) => {
      throw failed ?? error;
    });
    if (failed) throw failed;
    return answer;
  });
}

/** The devices something is kept of. */
export async function others(self: Self): Promise<string[]> {
  const keys = await run("peers", "readonly", (on) =>
    on.getAllKeys(IDBKeyRange.bound([self.id], [self.id, []])),
  );
  return keys.map((one) => (one as string[])[1]);
}

/** Forgets what is kept of one device. */
export async function forgetPeer(self: Self, other: string): Promise<void> {
  await run("peers", "readwrite", (on) => on.delete(key(self, other)));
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

/** The lowest number kept, or the next where none is (spec 9.4). */
export function oldest(held: Peer): number {
  return Math.min(held.given.kept + 1, ...held.outbox.map((one) => one.number));
}
