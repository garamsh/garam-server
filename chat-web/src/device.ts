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
import { Refusal, refuse } from "@garam/remote-ts/refusal";

import { forgetPeers, locked, run } from "./store";

/** Why the page takes no list, beyond the specification's refusals. */
export class NotTaken extends Error {
  constructor(
    readonly reason:
      | "held"
      | "taken"
      | "stranded"
      | "claimed"
      | "late"
      | "listed"
      | "new_list",
  ) {
    super(reason);
  }
}

/** A browser that asks to be approved. Nothing of it is kept yet. */
export type Candidate = AsNew & { keys: DeviceKeys };

/** What an approved browser keeps of one account. */
export type Kept = {
  account: string;
  id: string;
  /** The ID of the list that added this browser. */
  list: string;
  keys: DeviceKeys;
  /** The entries of the list as far as this browser took it. */
  entries: Signed[];
  /** The hash of the last of them, which a later list has to hold. */
  newest: string;
  /** What this browser gave garam for the time it is signed out. */
  leaving: Signed;
};

/**
 * Makes new keys and the device they describe, to be approved. A
 * browser approved again is a new device (spec 4.1).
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

/** What is kept of an account this browser was approved for. */
export function kept(account: string): Promise<Kept | undefined> {
  return run("browsers", "readonly", (on) => on.get(account));
}

/**
 * Forgets the keys of every account. A sign-out from this page does it
 * itself, whatever the browser makes of the header that asks it to.
 */
export function forgetAll(): Promise<void> {
  return locked(async () => {
    await run("browsers", "readwrite", (on) => on.clear());
    await run("peers", "readwrite", (on) => on.clear());
  });
}

/** Forgets what was kept, unless another device took its place. */
export function forget({ account, id }: Kept): Promise<void> {
  return locked(async () => {
    await run("browsers", "readwrite", (on) => {
      const again = on.get(account);
      again.onsuccess = () => {
        if ((again.result as Kept | undefined)?.id === id) on.delete(account);
      };
      return again;
    });
    await forgetPeers(id);
  });
}

/**
 * Keeps a candidate that the list joins as its approval says, with the
 * leaving it signs for that entry. A list that does not is refused and
 * nothing is kept. So is one on which the browser that is kept here is
 * still listed: its keys are not written over.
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
    const held = await kept(asked.account);
    if (held && held.list === list.id && list.device(held.id)) {
      throw new NotTaken("listed");
    }
    const record: Kept = {
      account: asked.account,
      id,
      list: list.id,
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
 * Takes the list and the leavings as garam gives them now. A browser
 * the list removed, or that left, forgets its keys (spec 5.4) and
 * answers "removed". A list that does not hold the last entry taken is
 * refused with `older` and changes nothing. A leaving the list does
 * not take is passed over, as the phone passes it over.
 */
export function follow(
  account: string,
  entries: readonly Signed[],
  leavings: readonly Signed[] = [],
): Promise<Kept | "removed" | undefined> {
  return locked(async () => {
    const held = await kept(account);
    if (!held) return undefined;
    let list = await DeviceList.read(account, entries);
    for (const one of leavings) {
      try {
        list = await list.leave(one);
      } catch (error) {
        if (!(error instanceof Refusal)) throw error;
      }
    }
    list.goesOnFrom(held.newest);
    const gone = !list.device(held.id) || list.left(held.id);
    const record = { ...held, entries: list.entries, newest: list.newest.hash };
    let written = false;
    // Read again in the transaction that writes: a sign-out in another
    // tab clears what is kept and waits for no lock.
    await run("browsers", "readwrite", (on) => {
      const again = on.get(account);
      again.onsuccess = () => {
        if ((again.result as Kept | undefined)?.id !== held.id) return;
        if (gone) on.delete(account);
        else on.put(record);
        written = true;
      };
      return again;
    });
    if (!written) return undefined;
    if (gone) await forgetPeers(held.id);
    return gone ? "removed" : record;
  });
}

/**
 * Gives garam the leaving of every other account this browser was
 * approved for, and forgets its keys: another signed in since, which
 * signs the earlier one out (ADR-0457 decision 7).
 */
export function leaveOthers(
  account: string,
  give: (leaving: Signed) => Promise<void>,
): Promise<void> {
  return locked(async () => {
    const all = await run<Kept[]>("browsers", "readonly", (on) => on.getAll());
    for (const other of all.filter((one) => one.account !== account)) {
      await give(other.leaving);
      await run("browsers", "readwrite", (on) => on.delete(other.account));
      await forgetPeers(other.id);
    }
  });
}

/**
 * Runs a step that counts wrong numbers (spec 6.4). The count is this
 * browser's, whoever is signed in, and is stored before the step's
 * answer or refusal comes out.
 */
export function counting<T>(
  step: (tries: Tries) => T | Promise<T>,
): Promise<T> {
  return locked(async () => {
    const stored = await run<Tries | undefined>("tries", "readonly", (on) =>
      on.get("numbers"),
    );
    const tries = stored ?? { wrong: [], until: 0 };
    try {
      return await step(tries);
    } finally {
      await run("tries", "readwrite", (on) => on.put(tries, "numbers"));
    }
  });
}
