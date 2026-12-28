// The words between this browser and the computers of its owner, over
// garam, which reads none of them. One tab holds the stream; what came is
// taken in the order of garam's specs/remote-devices, as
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
  readKeyDocument,
  SUITE_AES,
  type KeyDocument,
} from "@garam/remote-ts/key-document";
import { CLOCK_TOLERANCE, past } from "@garam/remote-ts/numbers";
import { Refusal } from "@garam/remote-ts/refusal";
import {
  newWord,
  writeWord,
  type Class,
  type Word,
} from "@garam/remote-ts/word";

import { follow, forget, kept, type Kept } from "./device";
import { apply, change, Gone, numbersOf, oldest, peer } from "./peers";
import {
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
  /** Another tab holds the stream; this one takes it when that closes. */
  | "elsewhere"
  | "connecting"
  | "ready"
  | "offline"
  /** This browser is no device of the owner's any longer. */
  | "removed"
  /** garam no longer takes this session as the device. */
  | "out";

/** A word that was opened, with what its envelope said of it. */
export type Heard = { from: string; at: number; word: Word };

export type Listener = {
  status(status: Status): void;
  hosts(hosts: Host[]): void;
  /** Also of `erase`, which is answered once this returns. */
  heard(heard: Heard): void;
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
    for (const timer of this.owed.values()) clearTimeout(timer);
  }

  /**
   * Says a word to a host and answers its ID. A kept one that garam did
   * not take is sent again at the next connection; another that did not
   * go out throws.
   */
  say(
    to: string,
    name: Said,
    data?: Record<string, unknown>,
    answers?: string,
  ): Promise<string> {
    return this.next(async () => {
      const kind: Class = SAID[name];
      const word = newWord(name, data, answers);
      // Refused before a number is spent on it.
      writeWord(word);
      const now = Date.now();
      const { number, at, end } = await this.change(to, (held) => {
        const at = this.stamp(held, now);
        const number = ++held.given[kind];
        const end = until(kind, at);
        if (kind === "kept") held.outbox.push({ number, word, until: end });
        word.received = held.marks.through;
        word.oldest = oldest(held);
        return { number, at, end };
      });
      try {
        await this.transmit(to, kind, number, word, at, end);
      } catch (error) {
        if (kind !== "kept") throw error;
        return word.id;
      }
      if (kind === "kept") await this.sent(to, number);
      clearTimeout(this.owed.get(to));
      this.owed.delete(to);
      return word.id;
    });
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

  // The time of the next envelope. Where the clock had been wrong, every
  // kept word is sealed anew.
  private stamp(
    held: Parameters<Parameters<typeof change>[2]>[0],
    now: number,
  ): number {
    const { at, again } = nextAt(held.at, now);
    if (again) {
      for (const one of held.outbox) {
        one.until = until("kept", at);
        one.sent = false;
      }
    }
    held.at = at;
    return at;
  }

  private async transmit(
    to: string,
    kind: Class,
    number: number,
    word: Word,
    at: number,
    end: number,
  ): Promise<void> {
    const list = this.list!;
    const device = list.reachable(to);
    const keys = this.keys.get(to);
    if (!device || !keys) throw new Refusal("sender");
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

  // Seals kept words again, under their numbers and IDs: those that did
  // not go out, or those that were asked for.
  private again(to: string, asked?: (number: number) => boolean) {
    return this.next(async () => {
      const now = Date.now();
      const due = await this.change(to, (held) => {
        held.outbox = held.outbox.filter((one) => !past(one.until, now));
        const wanted = held.outbox.filter((one) =>
          asked ? asked(one.number) : !one.sent,
        );
        return wanted.map((one) => {
          const at = this.stamp(held, now);
          const word = {
            ...one.word,
            received: held.marks.through,
            oldest: oldest(held),
          };
          return { number: one.number, word, at, end: one.until };
        });
      });
      for (const { number, word, at, end } of due) {
        await this.transmit(to, "kept", number, word, at, end);
        await this.sent(to, number);
      }
    });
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
        () => this.listener.status("offline"),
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
        if (!this.list?.has(hash)) await this.refresh();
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
    if (record === "removed" || record === undefined) throw new Gone();
    this.record = record;
    this.list = await DeviceList.read(record.account, record.entries, leavings);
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

  // Takes a key document of a host, and never an older one than is held.
  private async learn(
    id: string,
    device: Device,
    given: Signed,
  ): Promise<void> {
    const owner = { id, ...device };
    const account = this.record.account;
    let next: KeyDocument;
    try {
      next = await readKeyDocument(given, account, owner);
    } catch (error) {
      if (!(error instanceof Refusal)) throw error;
      // What garam gives does not check out: the entry's own stands.
      next = await readKeyDocument(device.keyDocument, account, owner);
    }
    const held = this.keys.get(id);
    if (!held || next.sequence >= held.sequence) this.keys.set(id, next);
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
      if (error.reason === "list_unknown" && !again) {
        await this.refresh();
        return this.receive(came, true);
      }
      // One that was taken before, or is over, goes; any other stays
      // until garam drops it.
      if (error.reason === "seen" || error.reason === "ended") this.done(name);
      return;
    }
    await this.change(head.from, (now) => apply(now, opened.change));
    // A live one was deleted as it was sent.
    if (head.class !== "live") this.done(name);
    if (head.class === "kept") this.owe(head.from);
    if (opened.word) {
      await this.hear({ from: head.from, at: head.at, word: opened.word });
    }
  }

  private async hear(heard: Heard): Promise<void> {
    const { from, word } = heard;
    const data = word.data ?? {};
    if (word.word === "ack") return;
    if (word.word === "resend") return this.resend(from, data);
    this.listener.heard(heard);
    if (word.word !== "erase") return;
    // The number of the `erase` envelope is the last of its class.
    const { marks } = await peer(this.self, from);
    await this.say(from, "erased", { number: marks.latest }, undefined);
    if (data.keys === true) {
      await forget(this.record);
      this.gone();
    }
  }

  private async resend(
    from: string,
    data: Record<string, unknown>,
  ): Promise<void> {
    const device = this.list?.reachable(from);
    if (!device) return;
    if (data.keyDocument) {
      await this.learn(from, device, data.keyDocument as Signed);
    }
    const numbers = data.numbers as number[] | undefined;
    await this.again(from, (n) => numbers?.includes(n) ?? true).catch(() => {});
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
      if (!listed.has(from)) continue;
      const missing = await this.change(from, (held) => {
        held.marks.known = Math.max(held.marks.known, number);
        return numbersOf(held).missing(TAKEN_AT_ONCE);
      });
      if (missing.length) {
        await this.say(from, "resend", { numbers: missing }).catch(() => {});
      }
    }
    for (const id of listed) await this.again(id).catch(() => {});
    await this.used();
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
