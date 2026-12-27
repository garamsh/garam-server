// This browser as a device of an owner's list: the keys it makes to be
// approved, and what it keeps once it is. The format and its rules are
// garam's specs/remote-devices, as @garam/remote-ts has them.

import {
  joined,
  type AsNew,
  type Sponsor,
  type Tries,
} from "@garam/remote-ts/approval";
import { checkDevice, deviceId, type Device } from "@garam/remote-ts/device";
import { DeviceList, signLeaving } from "@garam/remote-ts/device-list";
import type { Signed } from "@garam/remote-ts/document";
import { signKeyDocument, SUITE_AES } from "@garam/remote-ts/key-document";
import {
  generateDeviceKeys,
  publicKey,
  type DeviceKeys,
} from "@garam/remote-ts/keys";
import { refuse } from "@garam/remote-ts/refusal";

import { locked, run } from "./store";

/** A browser that asks to be approved. Nothing of it is kept yet. */
export type Candidate = AsNew & { keys: DeviceKeys };

/** What an approved browser keeps of one account. */
export type Kept = {
  account: string;
  id: string;
  keys: DeviceKeys;
  /** The entries of the list as far as this browser took it. */
  entries: Signed[];
  /** The hash of the last of them, which a later list has to hold. */
  newest: string;
  /** What this browser gave garam for the time it is signed out. */
  leaving: Signed;
};

/**
 * Makes new keys and the device they describe, to be approved. A browser
 * approved again is a new device (spec 4.1).
 */
export async function candidate(
  account: string,
  name: string,
  now: number,
): Promise<Candidate> {
  const keys = await generateDeviceKeys(now);
  const identityKey = await publicKey(keys.identity);
  const id = await deviceId(identityKey);
  const keyDocument = await signKeyDocument(
    {
      account,
      at: now,
      device: id,
      keys: await Promise.all(
        keys.receiving.map(async ({ number, pair }) => ({
          key: await publicKey(pair),
          number,
          suites: [SUITE_AES],
        })),
      ),
      sequence: 1,
    },
    keys.identity.privateKey,
  );
  const device: Device = {
    identityKey,
    keyDocument,
    kind: "browser",
    name,
    role: "viewer",
    suites: [SUITE_AES],
  };
  await checkDevice(device, account);
  return { account, device, identity: keys.identity.privateKey, keys };
}

/** What is kept of an account, where this browser was approved for it. */
export function kept(account: string): Promise<Kept | undefined> {
  return run("browsers", "readonly", (on) => on.get(account));
}

/**
 * Keeps a candidate that the list joins as its approval says, with the
 * leaving it signs for that entry. A list that does not is refused and
 * nothing is kept.
 */
export function keep(
  asked: Candidate,
  list: DeviceList,
  sponsor: Sponsor,
): Promise<Kept> {
  return locked(async () => {
    const entry = await joined(list, sponsor);
    const id = await deviceId(asked.device.identityKey);
    if (!list.device(id)) refuse("approval_list");
    const record: Kept = {
      account: asked.account,
      id,
      keys: asked.keys,
      entries: list.entries,
      newest: list.newest.hash,
      leaving: await signLeaving(asked.account, id, entry, asked.identity),
    };
    await run("browsers", "readwrite", (on) => on.put(record));
    return record;
  });
}

/**
 * Takes the list as garam gives it now. A browser it removed forgets its
 * keys (spec 5.4) and answers "removed". A list that does not hold the
 * last entry taken is refused with `older` and changes nothing.
 */
export function follow(
  account: string,
  entries: readonly Signed[],
): Promise<Kept | "removed" | undefined> {
  return locked(async () => {
    const held = await kept(account);
    if (!held) return undefined;
    const list = await DeviceList.read(account, entries);
    list.goesOnFrom(held.newest);
    if (!list.device(held.id)) {
      await run("browsers", "readwrite", (on) => on.delete(account));
      return "removed";
    }
    const record = { ...held, entries: list.entries, newest: list.newest.hash };
    await run("browsers", "readwrite", (on) => on.put(record));
    return record;
  });
}

/**
 * Runs a step that counts wrong numbers (spec 6.4). The count is this
 * browser's, whoever is signed in, and is stored before the step's
 * answer or refusal comes out.
 */
export function counting<T>(step: (tries: Tries) => T): Promise<T> {
  return locked(async () => {
    const stored = await run<Tries | undefined>("tries", "readonly", (on) =>
      on.get("numbers"),
    );
    const tries = stored ?? { wrong: [], until: 0 };
    try {
      return step(tries);
    } finally {
      await run("tries", "readwrite", (on) => on.put(tries, "numbers"));
    }
  });
}
