// A browser being approved by two numbers (spec 6.4), and what an
// approved one says to garam. The rules are @garam/remote-ts's; this
// carries each step to the relay and waits for the other device's.

import { beginNumbers } from "@garam/remote-ts/approval";
import { DeviceList, signClaim } from "@garam/remote-ts/device-list";
import { Refusal, refuse } from "@garam/remote-ts/refusal";

import {
  candidate,
  counting,
  follow,
  keep,
  kept,
  leaveOthers,
  NotTaken,
  type Kept,
} from "./device";
import {
  claimDevice,
  endApproval,
  giveLeaving,
  givePart,
  leave,
  leavings,
  listEntries,
  openApproval,
  remoteState,
  type OpenApproval,
  type RemoteState,
} from "./relay";

/** How often the relay is asked while the person acts elsewhere. */
export const POLL = 1000;
/** An approval's two minutes, and the time its entry takes to show. */
const WAIT = 150 * 1000;

/** What an approval shows the person and asks of them. */
export type Screen = {
  /** No approval by numbers is open yet; `qr` says one by code is. */
  waiting(qr: boolean): void;
  /** Shows the first number and answers the second one, as typed. */
  number(first: string): Promise<string>;
  /** The other device has yet to confirm. */
  confirm(): void;
};

function pause(signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    signal.throwIfAborted();
    const stop = () => {
      clearTimeout(timer);
      reject(signal.reason);
    };
    const timer = setTimeout(() => {
      signal.removeEventListener("abort", stop);
      resolve();
    }, POLL);
    signal.addEventListener("abort", stop, { once: true });
  });
}

/** Asks each POLL until there is an answer. */
async function until<T>(
  signal: AbortSignal,
  ask: () => Promise<T | undefined>,
): Promise<T> {
  for (;;) {
    const answer = await ask();
    signal.throwIfAborted();
    if (answer !== undefined) return answer;
    await pause(signal);
  }
}

/** Claims the session for a kept browser and gives its leaving. */
async function present(record: Kept, session: string): Promise<void> {
  await claimDevice(
    record.id,
    await signClaim(
      record.account,
      Date.now(),
      record.id,
      session,
      record.keys.identity.privateKey,
    ),
  );
  await giveLeaving(record.id, record.leaving);
}

/**
 * Where this browser stands at a sign-in's start: kept and listed, in
 * which case garam is told so, removed, not approved, or kept for a
 * list that another took the place of. Another account's keys are given up
 * first.
 */
export async function standing(
  state: RemoteState,
): Promise<"approved" | "removed" | "new" | "newList"> {
  await leaveOthers(state.account, leave);
  const held = await kept(state.account);
  if (!held) return "new";
  if (!state.list) return refuse("older");
  // Nothing of it is deleted on garam's word of a new list (spec 5.8).
  if (state.list.id !== held.list) return "newList";
  const record = await follow(
    state.account,
    await listEntries(held.list),
    await leavings(),
  );
  if (record === "removed") return "removed";
  if (!record) return "new";
  await present(record, state.session);
  return "approved";
}

/**
 * Takes part in the next approval by numbers until this browser is
 * kept. A refusal ends the approval and keeps nothing.
 */
export async function join(
  state: RemoteState,
  name: string,
  screen: Screen,
  signal: AbortSignal,
): Promise<void> {
  const open = await until(signal, async () => {
    const found = await openApproval();
    // One that has a commitment was taken by another tab or page.
    if (found?.way === "numbers" && !found.commitment) return found;
    screen.waiting(found?.way === "qr");
    return undefined;
  });
  try {
    await take(state, name, open, screen, signal);
  } catch (error) {
    // The relay may have ended it already, which says nothing new.
    if (error instanceof Refusal || error instanceof NotTaken) {
      await endApproval(open.approval).catch(() => {});
    }
    throw error;
  }
}

async function take(
  state: RemoteState,
  name: string,
  open: OpenApproval,
  screen: Screen,
  signal: AbortSignal,
): Promise<void> {
  const began = Date.now();
  const asked = await candidate(state.account, name, began);
  const tries = await counting((t) => structuredClone(t));
  const begun = await beginNumbers(asked, open.approval, began, tries);
  signal.throwIfAborted();
  await givePart(open.approval, "commitment", { value: begun.commitment });

  const listed = await until(signal, async () => {
    const now = await openApproval();
    if (now?.approval !== open.approval) return refuse("ended");
    return now.listedOffer;
  });
  const offer = await begun.offer(listed, Date.now());
  await givePart(open.approval, "new-offer", { document: offer.own });
  const second = await screen.number(offer.first);
  signal.throwIfAborted();
  // Asked as the person answers, so that the browser does not drop the
  // keys where it runs short of space (ADR-0457). It may say no.
  void navigator.storage?.persist?.();
  const sponsor = await counting((t) => offer.typed(second, Date.now(), t));

  screen.confirm();
  // Whether the sign-in the approval began under is still the one.
  const same = async () => {
    const now = await remoteState();
    if (now?.account !== state.account || now.session !== state.session) {
      return refuse("ended");
    }
    return now;
  };
  const record = await until(signal, async () => {
    if (Date.now() - began > WAIT) return refuse("ended");
    const { list } = await same();
    if (!list) return refuse("older");
    if (list.id !== sponsor.list.id) throw new NotTaken("new_list");
    if (list.sequence < sponsor.list.sequence) return refuse("older");
    if (list.sequence === sponsor.list.sequence) return undefined;
    const taken = await DeviceList.read(
      state.account,
      await listEntries(list.id),
    );
    // Another device may have been added in the meantime.
    const added = taken.devices.some(
      (id) => taken.device(id)!.identityKey === asked.device.identityKey,
    );
    if (!added) return undefined;
    await same();
    signal.throwIfAborted();
    return keep(asked, taken, sponsor);
  });
  await present(record, state.session);
}
