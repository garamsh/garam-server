// The words between this browser and the computers of its owner, over
// garam, which reads none of them. One tab holds the stream; what came
// is taken in the order of garam's specs/remote-devices, as
// @garam/remote-ts checks it.

import { DeviceList } from "@garam/remote-ts/device-list";
import { hosts, type Device } from "@garam/remote-ts/device";
import type { Signed } from "@garam/remote-ts/document";
import {
  chooseKey,
  endedEnvelope,
  nextAt,
  openEnvelope,
  readHead,
  sealEnvelope,
  until,
  type Envelope,
  type Recipient,
} from "@garam/remote-ts/envelope";
import {
  nextKeyDocument,
  readKeyDocument,
  SUITE_AES,
  type KeyDocument,
} from "@garam/remote-ts/key-document";
import { CLOCK_TOLERANCE, Numbers, past } from "@garam/remote-ts/numbers";
import { Refusal } from "@garam/remote-ts/refusal";
import {
  newWord,
  writeWord,
  type Class,
  type Word,
} from "@garam/remote-ts/word";

import { follow, forget, kept, type Kept } from "./device";
import {
  apply,
  change,
  ERASED_FOR,
  forgetPeer,
  Gone,
  numbersOf,
  oldest,
  others,
  peer,
  type Erased,
  type Waiting,
} from "./peers";
import {
  Answered,
  deviceStates,
  listEntries,
  sendEnvelope,
  took,
  type EnvelopeName,
} from "./relay";
import { Ended, follow as followStream, type Event } from "./stream";

/** A computer of the owner's that this browser may talk to. */
export type Host = {
  id: string;
  name: string;
  connected: boolean;
  /** When it was last connected, where it is not now. */
  since?: string;
};

export type Status =
  /** Another tab holds the stream until it closes. */
  | "elsewhere"
  | "connecting"
  | "ready"
  | "offline"
  /** This browser is no device of the owner's any longer. */
  | "removed"
  /** garam no longer takes this session as the device. */
  | "out"
  /**
   * The list garam gives does not go on from the one taken. Nothing is
   * sent or followed any longer.
   */
  | "parted";

/** A word that was opened, with what its envelope said of it. */
export type Heard = {
  from: string;
  at: number;
  /** The envelope's, in the counter of its class (spec 9.1). */
  number: number;
  word: Word;
  /**
   * What the computer said to delete: nothing is shown of it from an
   * envelope as old as its erase, or older.
   */
  erased: Erased[];
};

export type Listener = {
  status(status: Status): void;
  hosts(hosts: Host[]): void;
  /**
   * A word is taken once this returns, so one it did not finish comes
   * again. An `erase` is answered then.
   */
  heard(heard: Heard): void | Promise<void>;
  /** A kept word that was given up without a receipt. */
  unsent(to: string, word: Word, mayHaveArrived: boolean): void;
  /** This clock and garam's are too far apart to be taken. */
  clock(wrong: boolean): void;
};

/** The words a browser says, by the class each travels in. */
const SAID = {
  "chat.write": "kept",
  "chat.take_back": "kept",
  "card.answer": "kept",
  erased: "kept",
  "view.get": "live",
  "view.open": "live",
  "chat.get": "live",
  "chat.open": "live",
  "chat.read": "live",
  "message.get": "live",
  "steps.get": "live",
  "work.stop": "live",
  "send.open": "live",
  "send.answer": "live",
  opened: "latest",
  resend: "live",
  ack: "live",
} as const satisfies Record<string, Class>;

export type Said = keyof typeof SAID;

/** How long a kept word that was taken waits for something to say. */
const ACK_AFTER = 30 * 1000;

/** garam deletes at most this many at one call. */
const TAKEN_AT_ONCE = 200;

const FIRST_RETRY = 1000;
const LONGEST_RETRY = 5 * 60 * 1000;

// An envelope refused so may be taken later, and is left with garam.
// Any other refused one is dropped, or it would come again for good.
const MAY_PASS = new Set([
  "clock",
  "list_unknown",
  "key",
  "recipient",
  "not_ended",
]);

/**
 * A word was not said: this tab does not hold the stream, or the device
 * cannot be sealed to.
 */
export class NotSent extends Error {
  constructor() {
    super("not sent");
  }
}

type Came =
  { envelope: Envelope; ended: boolean } | { envelope?: never; ended?: never };

export class Link {
  private readonly stop = new AbortController();
  private record: Kept;
  private list: DeviceList | undefined;
  private readonly keys = new Map<string, KeyDocument>();
  private readonly connected = new Map<string, [boolean, string?]>();
  private taken: EnvelopeName[] = [];
  private flushing: ReturnType<typeof setTimeout> | undefined;
  private readonly owed = new Map<string, ReturnType<typeof setTimeout>>();
  /** The day each host was last told that the page is in use. */
  private readonly told = new Map<string, string>();
  // Sends go out in the order their numbers were given: a lower number
  // of `live` or `latest` that arrives later is dropped unopened.
  private sending: Promise<unknown> = Promise.resolve();
  private retry: ReturnType<typeof setTimeout> | undefined;
  private wait = FIRST_RETRY;
  // Whether the next list opens a stream, and is read whatever it says.
  private fresh = true;
  private opened = false;

  constructor(
    record: Kept,
    private readonly listener: Listener,
  ) {
    this.record = record;
  }

  /** Holds the stream until `close`, or until this browser may not. */
  async run(): Promise<void> {
    const held = () => this.follow();
    const name = "garam-chat-link";
    try {
      const at = await navigator.locks.request(
        name,
        { ifAvailable: true },
        async (lock) => {
          if (!lock) return false;
          await held();
          return true;
        },
      );
      if (at) return;
      this.listener.status("elsewhere");
      await navigator.locks.request(name, { signal: this.stop.signal }, held);
    } catch (error) {
      if (!this.stop.signal.aborted) throw error;
    }
  }

  close(): void {
    this.stop.abort();
    clearTimeout(this.flushing);
    clearTimeout(this.retry);
    for (const timer of this.owed.values()) clearTimeout(timer);
  }

  /**
   * Says a word to a host and answers its ID. A kept one that garam did
   * not take is sent again; another that did not go out throws.
   */
  say(
    to: string,
    name: Said,
    data?: Record<string, unknown>,
    answers?: string,
    // Told the word's ID before it goes out: its answer can arrive
    // before this returns.
    named?: (id: string) => void,
  ): Promise<string> {
    return this.next(async () => {
      const kind: Class = SAID[name];
      const word = newWord(name, data, answers);
      // Refused before a number is spent on it, at the largest the two
      // numbers it carries can be.
      writeWord({
        ...word,
        received: Number.MAX_SAFE_INTEGER,
        oldest: Number.MAX_SAFE_INTEGER,
      });
      this.reach(to);
      const now = Date.now();
      const { number, at, end, again } = await this.change(to, (held) => {
        const { at, again } = this.stamp(held, now);
        const number = ++held.given[kind];
        const end = until(kind, at);
        if (kind === "kept") {
          held.outbox.push({ number, word, until: end, tried: true });
        }
        word.received = held.marks.through;
        word.oldest = oldest(held);
        return { number, at, end, again };
      });
      named?.(word.id);
      // A clock that was wrong: what waits is sealed anew at once.
      if (again) void this.resendUnsent(to);
      try {
        await this.transmit(to, kind, number, word, at, end);
      } catch (error) {
        if (kind !== "kept") throw error;
        if (error instanceof Answered) await this.untried(to, number);
        this.later();
        return word.id;
      }
      if (kind === "kept") await this.sent(to, number);
      clearTimeout(this.owed.get(to));
      this.owed.delete(to);
      return word.id;
    });
  }

  /** The kept words the device `to` does not have yet. */
  async waiting(to: string): Promise<Waiting[]> {
    return (await peer(this.self, to)).outbox;
  }

  /** Says that a person used the page, which each host hears daily. */
  async used(): Promise<void> {
    const today = new Date().toDateString();
    for (const { id } of this.hosts()) {
      if (this.told.get(id) === today) continue;
      this.told.set(id, today);
      await this.say(id, "opened").catch(() => this.told.delete(id));
    }
  }

  private next<T>(work: () => Promise<T>): Promise<T> {
    const done = this.sending.then(work, work);
    this.sending = done.catch(() => {});
    return done;
  }

  private get self() {
    return { account: this.record.account, id: this.record.id };
  }

  private change<T>(other: string, work: Parameters<typeof change<T>>[2]) {
    return change(this.self, other, work);
  }

  // The device `to` as it can be sealed to now.
  private reach(to: string) {
    const device = this.list?.reachable(to);
    const keys = this.keys.get(to);
    if (this.stop.signal.aborted || !device || !keys) throw new NotSent();
    return { device, keys, list: this.list! };
  }

  // The time of the next envelope. Where the clock had been wrong,
  // every kept word is sealed anew.
  private stamp(
    held: Parameters<Parameters<typeof change>[2]>[0],
    now: number,
  ): { at: number; again: boolean } {
    const { at, again } = nextAt(held.at, now);
    if (again) {
      for (const one of held.outbox) {
        one.until = until("kept", at);
        one.sent = false;
      }
    }
    held.at = at;
    return { at, again };
  }

  private async transmit(
    to: string,
    kind: Class,
    number: number,
    word: Word,
    at: number,
    end: number,
  ): Promise<void> {
    const { device, keys, list } = this.reach(to);
    const key = chooseKey(device, keys);
    await sendEnvelope(
      await sealEnvelope(
        {
          account: this.record.account,
          at,
          class: kind,
          from: this.record.id,
          key: key.number,
          list: list.newest.hash,
          number,
          suite: SUITE_AES,
          to,
          until: end,
        },
        writeWord(word),
        key.key,
        this.record.keys.identity.privateKey,
      ),
    );
  }

  private sent(to: string, number: number): Promise<void> {
    return this.change(to, (held) => {
      for (const one of held.outbox) {
        if (one.number === number) one.sent = true;
      }
    });
  }

  private untried(to: string, number: number): Promise<void> {
    return this.change(to, (held) => {
      for (const one of held.outbox) {
        if (one.number === number && !one.sent) one.tried = false;
      }
    });
  }

  private unsent(to: string, words: Waiting[]): void {
    for (const one of words) {
      this.listener.unsent(to, one.word, !!(one.sent || one.tried));
    }
  }

  // Gives up the kept words to a device that `which` names.
  private async drop(
    to: string,
    which: (one: Waiting) => boolean = () => true,
  ): Promise<void> {
    const dropped = await this.change(to, (held) => {
      const gone = held.outbox.filter(which);
      held.outbox = held.outbox.filter((one) => !which(one));
      return gone;
    });
    this.unsent(to, dropped);
  }

  // Seals kept words again, under their numbers and IDs: those that did
  // not go out, or those that `asked` names.
  private again(to: string, asked?: (number: number) => boolean) {
    return this.next(async () => {
      const now = Date.now();
      await this.drop(to, (one) => past(one.until, now));
      const { outbox } = await peer(this.self, to);
      const wanted = outbox.filter((one) =>
        asked ? asked(one.number) : !one.sent,
      );
      let wrong = false;
      for (const { number } of wanted) {
        const due = await this.change(to, (held) => {
          const one = held.outbox.find((other) => other.number === number);
          if (!one) return undefined;
          const { at, again } = this.stamp(held, now);
          wrong ||= again;
          // Past its end it can be sealed no more.
          if (one.until <= at) {
            held.outbox = held.outbox.filter((other) => other !== one);
            return { over: one };
          }
          const tried = one.tried;
          one.tried = true;
          const word = {
            ...one.word,
            received: held.marks.through,
            oldest: oldest(held),
          };
          return { word, at, end: one.until, tried };
        });
        if (!due) continue;
        if (due.over) {
          this.unsent(to, [due.over]);
          continue;
        }
        try {
          await this.transmit(to, "kept", number, due.word, due.at, due.end);
        } catch (error) {
          // One that cannot be sealed holds up no other.
          if (error instanceof Refusal && error.reason === "size") {
            if (!due.tried) await this.untried(to, number);
            await this.drop(to, (one) => one.number === number);
            continue;
          }
          if (error instanceof Answered && !due.tried) {
            await this.untried(to, number);
          }
          throw error;
        }
        await this.sent(to, number);
      }
      if (wrong) void this.resendUnsent(to);
    });
  }

  private async resendUnsent(to: string): Promise<void> {
    try {
      await this.again(to);
      this.wait = FIRST_RETRY;
    } catch {
      this.later();
    }
  }

  // Tries what did not go out once more while the page stands.
  private later(): void {
    if (this.retry || this.stop.signal.aborted) return;
    this.retry = setTimeout(() => {
      this.retry = undefined;
      for (const { id } of this.hosts()) void this.resendUnsent(id);
    }, this.wait);
    this.wait = Math.min(this.wait * 2, LONGEST_RETRY);
  }

  private hosts(): Host[] {
    const list = this.list;
    if (!list) return [];
    return list.devices.flatMap((id) => {
      const device = list.reachable(id);
      if (!device || !hosts(device.role)) return [];
      const [connected, since] = this.connected.get(id) ?? [false];
      return [{ id, name: device.name, connected, since }];
    });
  }

  private async follow(): Promise<void> {
    this.listener.status("connecting");
    try {
      await followStream(
        `/v1/me/remote/devices/${this.record.id}/stream`,
        this.stop.signal,
        (event) => this.take(event),
        () => {
          this.fresh = true;
          this.listener.status("offline");
        },
      );
    } catch (error) {
      if (!(error instanceof Ended)) throw error;
      this.listener.status("out");
    }
  }

  private async take({ name, data }: Event): Promise<void> {
    try {
      if (name === "list") {
        const { hash } = data as { hash: string };
        if (this.fresh || !this.list?.has(hash)) await this.refresh();
        this.fresh = false;
      } else if (name === "keys") {
        await this.refresh();
      } else if (name === "device") {
        const one = data as {
          device: string;
          connected: boolean;
          lastConnectedAt?: string;
        };
        this.connected.set(one.device, [one.connected, one.lastConnectedAt]);
        this.listener.hosts(this.hosts());
      } else if (name === "envelope" || name === "ended") {
        await this.receive({
          envelope: data as Envelope,
          ended: name === "ended",
        });
      } else if (name === "ready") {
        await this.ready(
          data as { now: string; kept: { from: string; number: number }[] },
        );
      }
    } catch (error) {
      if (
        error instanceof Refusal &&
        (error.reason === "older" || error.reason === "fork")
      ) {
        this.listener.status("parted");
        this.close();
        return;
      }
      if (!(error instanceof Gone)) throw error;
      this.gone();
    }
  }

  private gone(): void {
    this.listener.status("removed");
    this.close();
  }

  // Takes the list as it is now, and the keys of its computers.
  private async refresh(): Promise<void> {
    const entries = await listEntries(this.record.list);
    const states = await deviceStates();
    const leavings = states.flatMap(({ leaving }) =>
      leaving ? [leaving] : [],
    );
    const record = await follow(this.record.account, entries, leavings);
    // Approved anew, this browser is another device and begins again.
    if (
      record === "removed" ||
      record === undefined ||
      record.id !== this.record.id
    ) {
      throw new Gone();
    }
    this.record = record;
    this.list = await DeviceList.read(record.account, record.entries, leavings);
    for (const other of await others(this.self)) {
      if (this.list.reachable(other)) continue;
      this.unsent(other, (await peer(this.self, other)).outbox);
      await forgetPeer(this.self, other);
    }
    for (const state of states) {
      const device = this.list.reachable(state.device);
      if (!device || !hosts(device.role)) continue;
      this.connected.set(state.device, [
        state.connected,
        state.lastConnectedAt,
      ]);
      await this.learn(state.device, device, state.keyDocument);
    }
    this.listener.hosts(this.hosts());
  }

  // Takes a host's key document where it may take the place of the last
  // one taken (spec 4.4), and says whether it did.
  private async learn(
    id: string,
    device: Device,
    given: Signed,
  ): Promise<boolean> {
    const owner = { id, ...device };
    const account = this.record.account;
    const held = (await peer(this.self, id)).keyDocument ?? device.keyDocument;
    let taken = given;
    let next: KeyDocument;
    try {
      next = await nextKeyDocument(held, given, account, owner);
    } catch (error) {
      if (!(error instanceof Refusal)) throw error;
      taken = held;
      next = await readKeyDocument(held, account, owner);
    }
    const changed = taken.document !== held.document;
    if (changed) {
      await this.change(id, (kept) => {
        kept.keyDocument = taken;
      });
    }
    this.keys.set(id, next);
    return changed;
  }

  private async receive(came: Came, again = false): Promise<void> {
    const { envelope, ended } = came;
    if (!envelope || !this.list) return;
    let head;
    try {
      head = readHead(envelope.head);
    } catch (error) {
      if (error instanceof Refusal) return;
      throw error;
    }
    const held = await peer(this.self, head.from);
    const recipient: Recipient = {
      account: this.record.account,
      self: this.record.id,
      list: this.list,
      key: (number) =>
        this.record.keys.receiving.find((one) => one.number === number)?.pair,
      numbers: () => numbersOf(held),
    };
    const name = {
      from: head.from,
      class: head.class,
      number: head.number,
      ciphertextHash: head.ciphertextHash,
    };
    let opened;
    try {
      opened = ended
        ? {
            ...(await endedEnvelope(recipient, envelope, Date.now())),
            word: undefined,
          }
        : await openEnvelope(recipient, envelope, Date.now());
    } catch (error) {
      if (!(error instanceof Refusal)) throw error;
      // The list may hold by now what it names.
      const behind =
        error.reason === "list_unknown" || error.reason === "sender";
      if (behind && !again) {
        await this.refresh();
        return this.receive(came, true);
      }
      if (!MAY_PASS.has(error.reason)) this.done(name);
      return;
    }
    const { word } = opened;
    const commit = async () => {
      await this.change(head.from, (now) => {
        apply(now, opened.change);
        if (word?.word === "receipt") {
          now.outbox = now.outbox.filter((one) => one.word.id !== word.answers);
        }
      });
      // A live one was deleted as it was sent.
      if (head.class !== "live") this.done(name);
      if (head.class === "kept") this.owe(head.from);
    };
    const said = word && {
      from: head.from,
      at: head.at,
      number: head.number,
      word,
    };
    if (!said) return commit();
    // A live word comes once. Any other is counted only after what it
    // asked for was done, so that a page closed in between gets it
    // again: no word with a conversation in it has to be kept for that.
    if (head.class === "live") {
      await commit();
      await this.hear(said);
    } else if (await this.hear(said)) {
      await commit();
    }
  }

  // Acts on a word, and answers false where this browser is gone by it.
  private async hear(said: Omit<Heard, "erased">): Promise<boolean> {
    const { from, at, word } = said;
    const data = word.data ?? {};
    if (word.word === "ack") return true;
    if (word.word === "resend") {
      await this.resend(from, data);
      return true;
    }
    const erase = word.word === "erase";
    const erased = await this.change(from, (held) => {
      const kept = (held.erased ?? []).filter(
        (one) => one.at > Date.now() - ERASED_FOR,
      );
      if (erase) {
        kept.push({
          at,
          all: data.all === true,
          items: (data.items ?? []) as Record<string, unknown>[],
        });
      }
      held.erased = kept;
      return kept;
    });
    const wiped = erased.some((one) => one.all && at <= one.at);
    // A receipt is about words of this browser's own, which it still
    // has.
    if (erase || !wiped || word.word === "receipt") {
      await this.listener.heard({ ...said, erased });
    }
    // A browser that is served no longer has nothing to send there.
    if (
      (word.word === "refused" || word.word === "receipt") &&
      data.reason === "web_off"
    ) {
      await this.drop(from);
    }
    if (!erase) return true;
    const undelivered = (data.undelivered ?? []) as string[];
    await this.drop(
      from,
      (one) =>
        data.all === true ||
        data.keys === true ||
        undelivered.includes(one.word.id),
    );
    await this.say(from, "erased", { number: said.number });
    if (data.keys !== true) return true;
    await forget(this.record);
    this.gone();
    return false;
  }

  private async resend(
    from: string,
    data: Record<string, unknown>,
  ): Promise<void> {
    const device = this.list?.reachable(from);
    if (!device) return;
    let changed = false;
    if (data.keyDocument) {
      changed = await this.learn(from, device, data.keyDocument as Signed);
      // Sealed once more to the key it lacks, it would be asked for
      // once more.
      const keys = this.keys.get(from);
      if (keys && chooseKey(device, keys).number === data.oldKey) return;
    }
    const numbers = data.numbers as number[] | undefined;
    // To a new key goes all that waits.
    await this.again(
      from,
      (n) => changed || (numbers?.includes(n) ?? true),
    ).catch(() => this.later());
  }

  private done(name: EnvelopeName): void {
    this.taken.push(name);
    clearTimeout(this.flushing);
    this.flushing = setTimeout(() => void this.flush(), 200);
  }

  private async flush(): Promise<void> {
    while (this.taken.length) {
      // What garam did not hear of comes again, and is taken again.
      try {
        await took(this.record.id, this.taken.splice(0, TAKEN_AT_ONCE));
      } catch {
        return;
      }
    }
  }

  private owe(to: string): void {
    if (this.owed.has(to)) return;
    this.owed.set(
      to,
      setTimeout(() => {
        this.owed.delete(to);
        void this.say(to, "ack").catch(() => {});
      }, ACK_AFTER),
    );
  }

  private async ready(data: {
    now: string;
    kept: { from: string; number: number }[];
  }): Promise<void> {
    this.listener.clock(
      Math.abs(Date.now() - Date.parse(data.now)) > CLOCK_TOLERANCE,
    );
    this.listener.status("ready");
    const listed = new Set(this.hosts().map((host) => host.id));
    for (const { from, number } of data.kept) {
      if (!listed.has(from) || !Number.isSafeInteger(number) || number < 1) {
        continue;
      }
      // The number is garam's word: compared now and never stored.
      const { marks, rows } = await peer(this.self, from);
      const known = Math.max(marks.known, number);
      const missing = new Numbers({ ...marks, known }, rows).missing(
        TAKEN_AT_ONCE,
      );
      if (missing.length) {
        await this.say(from, "resend", { numbers: missing }).catch(() => {});
      }
    }
    for (const id of listed) await this.resendUnsent(id);
    // Said as the page opens; later only as a person uses it (spec
    // 10.7).
    if (!this.opened) {
      this.opened = true;
      await this.used();
    }
  }
}

/** The link of this browser for an account, where it is approved. */
export async function link(
  account: string,
  listener: Listener,
): Promise<Link | undefined> {
  const record = await kept(account);
  return record && new Link(record, listener);
}
