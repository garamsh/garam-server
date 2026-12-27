import "fake-indexeddb/auto";

import { fromBase64, toBase64 } from "@garam/remote-ts/bytes";
import { checkDevice, deviceId, type Device } from "@garam/remote-ts/device";
import { DeviceList } from "@garam/remote-ts/device-list";
import { hashOf, sign, type Signed } from "@garam/remote-ts/document";
import {
  signKeyDocument,
  SUITE_AES,
  SUITE_CHACHA,
} from "@garam/remote-ts/key-document";
import { publicKey } from "@garam/remote-ts/keys";
import { IDBFactory } from "fake-indexeddb";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { candidate, counting, follow, keep, kept } from "./device";

const NOW = 1_800_000_000_000;
const ACCOUNT = "account-1";

afterEach(() => {
  vi.restoreAllMocks();
});

beforeEach(() => {
  globalThis.indexedDB = new IDBFactory();
});

/** A phone, which signs the entries of the tests' lists. */
async function phone() {
  const generate = () =>
    crypto.subtle.generateKey({ name: "ECDSA", namedCurve: "P-256" }, false, [
      "sign",
      "verify",
    ]);
  const identity = await generate();
  const approval = await generate();
  const identityKey = await publicKey(identity);
  const id = await deviceId(identityKey);
  const x25519 = toBase64(crypto.getRandomValues(new Uint8Array(32)));
  const p256 = await publicKey(await generate());
  const device: Device = {
    approvalKey: { alg: "p256", key: await publicKey(approval) },
    identityKey,
    keyDocument: await signKeyDocument(
      {
        account: ACCOUNT,
        at: NOW,
        device: id,
        keys: [
          { key: x25519, number: 1, suites: [SUITE_CHACHA] },
          { key: p256, number: 2, suites: [SUITE_AES] },
        ],
        sequence: 1,
      },
      identity.privateKey,
    ),
    kind: "phone",
    name: "Phone",
    role: "viewer",
    suites: [SUITE_CHACHA, SUITE_AES],
  };
  await checkDevice(device, ACCOUNT);
  return { device, id, key: approval.privateKey };
}

const hashed = (entry: Signed) =>
  hashOf("list-entry", fromBase64(entry.document));

async function entry(
  by: Awaited<ReturnType<typeof phone>>,
  before: Signed[],
  change: { op: "add"; device: Device } | { op: "remove"; device: string },
) {
  const last = before.at(-1);
  return sign(
    "list-entry",
    {
      account: ACCOUNT,
      at: NOW,
      ...change,
      ...(last && { previous: await hashed(last) }),
      sequence: before.length + 1,
      signer: by.id,
      v: 1,
    },
    by.key,
  );
}

/** A browser asking a phone, and the list once the phone added it. */
async function approved() {
  const by = await phone();
  const first = await entry(by, [], { op: "add", device: by.device });
  const asked = await candidate(ACCOUNT, "Firefox", NOW);
  const added = await entry(by, [first], { op: "add", device: asked.device });
  const sponsor = {
    own: asked.device,
    device: by.device,
    list: { hash: await hashed(first), id: await hashed(first), sequence: 1 },
  };
  return { by, asked, entries: [first, added], sponsor };
}

test("a kept browser signs with keys no script can export", async () => {
  const { asked, entries, sponsor } = await approved();
  await keep(asked, await DeviceList.read(ACCOUNT, entries), sponsor);

  const held = await kept(ACCOUNT);
  const pairs = [
    held!.keys.identity,
    ...held!.keys.receiving.map((r) => r.pair),
  ];
  expect(pairs.map((p) => p.privateKey.extractable)).toEqual([false, false]);
  const signed = await sign(
    "session",
    { v: 1 },
    held!.keys.identity.privateKey,
  );
  expect(signed.signature).not.toBe("");
  expect(await kept("account-2")).toBeUndefined();
});

test("the leaving names the entry that added the browser", async () => {
  const { by, asked, entries, sponsor } = await approved();
  const other = await candidate(ACCOUNT, "Chrome", NOW);
  const later = [
    ...entries,
    await entry(by, entries, { op: "add", device: other.device }),
  ];
  const list = await DeviceList.read(ACCOUNT, later);

  const record = await keep(asked, list, sponsor);

  expect((await list.leave(record.leaving)).left(record.id)).toBe(true);
});

test("a browser added by another than its approval's device keeps nothing", async () => {
  const { asked, entries, sponsor } = await approved();
  const list = await DeviceList.read(ACCOUNT, entries);
  const another = { ...sponsor, device: (await phone()).device };

  await expect(keep(asked, list, another)).rejects.toMatchObject({
    reason: "approval_list",
  });
  expect(await kept(ACCOUNT)).toBeUndefined();
  await keep(asked, list, sponsor);
  expect(await kept(ACCOUNT)).toBeDefined();
});

test("a removed browser forgets its keys", async () => {
  const { by, asked, entries, sponsor } = await approved();
  await keep(asked, await DeviceList.read(ACCOUNT, entries), sponsor);
  const id = await deviceId(asked.device.identityKey);
  const removal = await entry(by, entries, { op: "remove", device: id });

  expect(await follow(ACCOUNT, [...entries, removal])).toBe("removed");
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test("a list older than the one taken removes nothing", async () => {
  const { by, asked, entries, sponsor } = await approved();
  await keep(asked, await DeviceList.read(ACCOUNT, entries), sponsor);
  const other = await candidate(ACCOUNT, "Chrome", NOW);
  const longer = [
    ...entries,
    await entry(by, entries, { op: "add", device: other.device }),
  ];
  await follow(ACCOUNT, longer);

  for (const older of [entries, entries.slice(0, 1)]) {
    await expect(follow(ACCOUNT, older)).rejects.toMatchObject({
      reason: "older",
    });
  }
  expect((await kept(ACCOUNT))!.entries).toHaveLength(3);
});

test("a browser that left forgets its keys", async () => {
  const { asked, entries, sponsor } = await approved();
  const list = await DeviceList.read(ACCOUNT, entries);
  const { leaving } = await keep(asked, list, sponsor);
  expect(await follow(ACCOUNT, entries)).toMatchObject({ account: ACCOUNT });

  expect(await follow(ACCOUNT, entries, [leaving])).toBe("removed");
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test("a sign-out while a list is taken is not written over", async () => {
  const { asked, entries, sponsor } = await approved();
  await keep(asked, await DeviceList.read(ACCOUNT, entries), sponsor);
  const read = DeviceList.read.bind(DeviceList);
  // As Clear-Site-Data from another tab does, between the two reads.
  vi.spyOn(DeviceList, "read").mockImplementationOnce((...given) => {
    globalThis.indexedDB = new IDBFactory();
    return read(...given);
  });

  expect(await follow(ACCOUNT, entries)).toBeUndefined();
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test("a write that is not committed is not answered as kept", async () => {
  const { asked, entries, sponsor } = await approved();
  const list = await DeviceList.read(ACCOUNT, entries);
  const put = IDBObjectStore.prototype.put;
  vi.spyOn(IDBObjectStore.prototype, "put").mockImplementationOnce(function (
    this: IDBObjectStore,
    ...given
  ) {
    const request = put.apply(this, given);
    request.onsuccess = () => this.transaction.abort();
    return request;
  });

  await expect(keep(asked, list, sponsor)).rejects.toThrow();
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test("a count made after a step waited is stored", async () => {
  await counting(async (tries) => {
    await Promise.resolve();
    await new Promise((resolve) => setTimeout(resolve, 20));
    tries.wrong.push(NOW);
  });

  expect(await counting((tries) => tries.wrong.length)).toBe(1);
});

test("a wrong number is counted though its step is refused", async () => {
  const wrong = () =>
    counting((tries) => {
      tries.wrong.push(NOW);
      throw new Error("number");
    });
  // Two tabs at once, neither of which may write over the other.
  await Promise.all([
    expect(wrong()).rejects.toThrow("number"),
    expect(wrong()).rejects.toThrow("number"),
  ]);

  expect(await counting((tries) => tries.wrong.length)).toBe(2);
});
