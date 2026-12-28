// A computer of the owner's and the relay between it and this browser,
// for the tests of the link. The computer seals and opens as a host
// does, with @garam/remote-ts.

import { toBase64 } from "@garam/remote-ts/bytes";
import { deviceId, type Device } from "@garam/remote-ts/device";
import { DeviceList } from "@garam/remote-ts/device-list";
import {
  openEnvelope,
  readHead,
  sealEnvelope,
  until,
  type Envelope,
} from "@garam/remote-ts/envelope";
import {
  signKeyDocument,
  SUITE_AES,
  SUITE_CHACHA,
} from "@garam/remote-ts/key-document";
import { generateDeviceKeys, publicKey } from "@garam/remote-ts/keys";
import { Numbers } from "@garam/remote-ts/numbers";
import {
  newWord,
  writeWord,
  type Class,
  type Word,
} from "@garam/remote-ts/word";

import { candidate, keep } from "./device";
import type { Heard, Listener, Status } from "./link";
import type { EnvelopeName } from "./relay";
import { ACCOUNT, entry, hashed, NOW, phone } from "./testing";

async function computer() {
  const keys = await generateDeviceKeys(Date.now());
  const approval = await crypto.subtle.generateKey(
    { name: "ECDSA", namedCurve: "P-256" },
    false,
    ["sign", "verify"],
  );
  const identityKey = await publicKey(keys.identity);
  const id = await deviceId(identityKey);
  const device: Device = {
    approvalKey: { alg: "p256", key: await publicKey(approval) },
    identityKey,
    keyDocument: await signKeyDocument(
      {
        account: ACCOUNT,
        at: NOW,
        device: id,
        keys: [
          {
            key: await publicKey(keys.receiving[0].pair),
            number: 1,
            suites: [SUITE_AES],
          },
          {
            key: toBase64(crypto.getRandomValues(new Uint8Array(32))),
            number: 2,
            suites: [SUITE_CHACHA],
          },
        ],
        sequence: 1,
      },
      keys.identity.privateKey,
    ),
    kind: "pc",
    name: "Desk",
    role: "host",
    suites: [SUITE_CHACHA, SUITE_AES],
  };
  return { id, device, keys };
}

/** What the computer got, opened as it opens it. */
export type Got = {
  number: number;
  key: number;
  class: string;
  word: Word;
};

/**
 * Keeps this browser as approved beside a computer, and answers for
 * garam at `fetch`.
 */
export async function world() {
  const by = await phone();
  const pc = await computer();
  let entries = [await entry(by, [], { op: "add", device: by.device })];
  entries.push(await entry(by, entries, { op: "add", device: pc.device }));
  const asked = await candidate(ACCOUNT, "Firefox", NOW);
  const before = entries.length;
  entries = [
    ...entries,
    await entry(by, entries, { op: "add", device: asked.device }),
  ];
  const record = await keep(asked, await DeviceList.read(ACCOUNT, entries), {
    own: asked.device,
    device: by.device,
    list: {
      hash: await hashed(entries[before - 1]),
      id: await hashed(entries[0]),
      sequence: before,
    },
  });
  const list = () => DeviceList.read(ACCOUNT, entries);

  // The computer's receiving keys by number, and the document it gives.
  const pairs = new Map([[1, pc.keys.receiving[0].pair]]);
  let keyDocument = pc.device.keyDocument;
  let connected = true;

  /** Signs a key document with a new receiving key under `number`. */
  async function keys(sequence: number, number: number) {
    const pair = (await generateDeviceKeys(Date.now())).receiving[0].pair;
    pairs.set(number, pair);
    return signKeyDocument(
      {
        account: ACCOUNT,
        at: NOW,
        device: pc.id,
        keys: [
          { key: await publicKey(pair), number, suites: [SUITE_AES] },
          {
            key: toBase64(crypto.getRandomValues(new Uint8Array(32))),
            number: number + 1,
            suites: [SUITE_CHACHA],
          },
        ],
        sequence,
      },
      pc.keys.identity.privateKey,
    );
  }

  const got: Got[] = [];
  const taken: EnvelopeName[] = [];
  const numbers = new Numbers();
  const given: Record<Class, number> = { kept: 0, live: 0, latest: 0 };
  let at = 0;
  let stream: ReadableStreamDefaultController<Uint8Array> | undefined;
  let opens = 0;
  let down = false;
  let slow = false;
  let holding: Promise<void> | undefined;

  async function open(envelope: Envelope) {
    const head = readHead(envelope.head);
    const opened = await openEnvelope(
      {
        account: ACCOUNT,
        self: pc.id,
        list: await list(),
        key: (number) => pairs.get(number),
        numbers: () => numbers,
      },
      envelope,
      Date.now(),
    );
    numbers.apply(opened.change);
    // One sealed again is taken again, and nothing is done twice.
    if (opened.refused && opened.refused !== "again") {
      throw new Error(`refused: ${opened.refused}`);
    }
    got.push({
      number: head.number,
      key: head.key,
      class: head.class,
      word: opened.word ?? ({ word: opened.refused } as Word),
    });
  }

  async function fetch(path: string, init?: RequestInit): Promise<Response> {
    const route = path.split("?")[0].slice("/v1/me/remote".length);
    const body = init?.body ? JSON.parse(init.body as string) : undefined;
    if (route.endsWith("/stream")) {
      opens++;
      return new Response(
        new ReadableStream<Uint8Array>({
          start(controller) {
            stream = controller;
            init?.signal?.addEventListener("abort", () => {
              try {
                controller.error(new DOMException("aborted", "AbortError"));
              } catch {
                // It had ended already.
              }
            });
          },
        }),
      );
    }
    if (route.endsWith("/entries")) return Response.json({ entries });
    if (route === "/devices") {
      return Response.json({
        devices: [
          {
            device: pc.id,
            connected,
            keyDocument,
          },
        ],
      });
    }
    if (route === "/envelopes") {
      if (down) return new Response(null, { status: 503 });
      if (slow) {
        slow = false;
        await new Promise((resolve) => setTimeout(resolve, 50));
      }
      const held = holding;
      holding = undefined;
      await open(body.envelope as Envelope);
      await held;
      return Response.json({ state: "sent" }, { status: 201 });
    }
    if (route.endsWith("/taken")) {
      taken.push(...(body.envelopes as EnvelopeName[]));
      return new Response(null, { status: 204 });
    }
    throw new Error(`no route ${path}`);
  }

  const say = (event: string, data: unknown) =>
    stream!.enqueue(
      new TextEncoder().encode(
        `event: ${event}\ndata: ${JSON.stringify(data)}\n\n`,
      ),
    );

  return {
    record,
    pc: pc.id,
    fetch,
    keys,
    /** What garam gives of the computer from now. */
    serve(document: typeof keyDocument, on = true) {
      keyDocument = document;
      connected = on;
    },
    phone: by.id,
    /** Takes the computer off the list, or the last entry back. */
    async remove() {
      const op = { op: "remove" as const, device: pc.id };
      entries = [...entries, await entry(by, entries, op)];
    },
    rollback() {
      entries = entries.slice(0, -1);
    },
    got,
    taken,
    say,
    get opens() {
      return opens;
    },
    /** Keeps the next envelope on its way for a while. */
    slow() {
      slow = true;
    },
    /** Takes the next envelope and answers for it when told to. */
    hold() {
      let release = () => {};
      holding = new Promise((resolve) => (release = resolve));
      return release;
    },
    /** Whether garam takes no envelope. */
    down(is: boolean) {
      down = is;
    },
    /** What a stream begins with. */
    async begin(kept: { from: string; number: number }[] = []) {
      say("list", {
        id: await hashed(entries[0]),
        hash: await hashed(entries.at(-1)!),
        sequence: entries.length,
      });
      say("ready", { now: new Date().toISOString(), kept });
    },
    break() {
      stream!.close();
    },
    /** Seals one word of the computer's to the browser. */
    async seal(
      kind: Class,
      name: string,
      data?: Record<string, unknown>,
      marks: {
        received?: number;
        answers?: string;
        number?: number;
        key?: number;
        at?: number;
      } = {},
    ): Promise<Required<Envelope>> {
      const word = newWord(name, data, marks.answers);
      word.received = marks.received ?? 0;
      const number = marks.number ?? ++given[kind];
      given[kind] = Math.max(given[kind], number);
      at = marks.at ?? Math.max(Date.now(), at + 1);
      return sealEnvelope(
        {
          account: ACCOUNT,
          at,
          class: kind,
          from: pc.id,
          key: marks.key ?? record.keys.receiving[0].number,
          list: await hashed(entries.at(-1)!),
          number,
          suite: SUITE_AES,
          to: record.id,
          until: until(kind, at),
        },
        writeWord(word),
        toBase64(
          new Uint8Array(
            await crypto.subtle.exportKey(
              "raw",
              record.keys.receiving[0].pair.publicKey,
            ),
          ),
        ),
        pc.keys.identity.privateKey,
      );
    },
  };
}

export function listening() {
  const statuses: Status[] = [];
  const heard: Heard[] = [];
  const names: string[] = [];
  const lost: [string, boolean][] = [];
  const connected: boolean[] = [];
  let clock = false;
  const listener: Listener = {
    status: (status) => statuses.push(status),
    hosts: (hosts) => {
      names.splice(0, names.length, ...hosts.map((h) => h.name));
      connected.splice(0, connected.length, ...hosts.map((h) => h.connected));
    },
    heard: (one) => void heard.push(one),
    unsent: (_, word, mayHaveArrived) =>
      void lost.push([word.word, mayHaveArrived]),
    clock: (wrong) => (clock = wrong),
  };
  return {
    listener,
    statuses,
    heard,
    names,
    connected,
    lost,
    get clock() {
      return clock;
    },
  };
}
