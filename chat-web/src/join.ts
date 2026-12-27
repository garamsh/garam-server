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
  forget,
  keep,
  kept,
  leaveOthers,
  NotTaken,
  type Kept,
} from "./device";
import {
  Answered,
  claimDevice,
  endApproval,
  giveLeaving,
  givePart,
  leave,
  leavings,
  listEntries,
  openApproval,
  passes,
  remoteState,
  type OpenApproval,
  type RemoteState,
} from "./relay";

/** How often the relay is asked while the person acts elsewhere. */
export const POLL = 1000;
const LONGEST_PAUSE = 30 * 1000;
/** How long an approval is open (spec 6.1). */
const LASTS = 2 * 60 * 1000;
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

function pause(signal: AbortSignal, time: number): Promise<void> {
  return new Promise((resolve, reject) => {
    signal.throwIfAborted();
    const stop = () => {
      clearTimeout(timer);
      reject(signal.reason);
    };
    const timer = setTimeout(() => {
      signal.removeEventListener("abort", stop);
      resolve();
    }, time);
    signal.addEventListener("abort", stop, { once: true });
  });
}

/**
 * Asks each POLL until there is an answer. A failure that may pass is
 * asked again, after a pause that grows.
 */
async function until<T>(
  signal: AbortSignal,
  ask: () => Promise<T | undefined>,
): Promise<T> {
  let time = POLL;
  for (;;) {
    let next = POLL;
    try {
      const answer = await ask();
      signal.throwIfAborted();
      if (answer !== undefined) return answer;
    } catch (error) {
      signal.throwIfAborted();
      if (!passes(error)) throw error;
      next = Math.min(time * 2, LONGEST_PAUSE);
    }
    time = next;
    await pause(signal, time);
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
    // A removal the entries hold is taken without them.
    await leavings().catch(() => []),
  );
  if (record === "removed") return "removed";
  if (!record) return "new";
  await present(record, state.session);
  return "approved";
}

/**
 * Takes part in the next approval by numbers until this browser is
 * kept. A refusal ends the approval and keeps nothing. Where another
 * tab was approved meanwhile it stops with `held`, and ends nothing.
 */
export async function join(
  state: RemoteState,
  name: string,
  screen: Screen,
  signal: AbortSignal,
): Promise<void> {
  const open = await until(signal, async () => {
    await unheld(state.account);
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
    const held = error instanceof NotTaken && error.reason === "held";
    if (error instanceof Refusal || (error instanceof NotTaken && !held)) {
      await endApproval(open.approval).catch(() => {});
    }
    throw error;
  }
}

/** Another tab's keys are not asked beside: its approval stands. */
async function unheld(account: string): Promise<void> {
  if (await kept(account)) throw new NotTaken("held");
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
  const inTime = () => {
    if (Date.now() - began >= LASTS) refuse("ended");
  };
  const stillOpen = async () =>
    (await openApproval())?.approval === open.approval;
  // The same bytes given again are taken as given once.
  const give = (...part: Parameters<typeof givePart>) =>
    until(signal, async () => {
      inTime();
      await givePart(...part);
      return true;
    });

  await unheld(state.account);
  signal.throwIfAborted();
  await give(open.approval, "commitment", { value: begun.commitment });

  const listed = await until(signal, async () => {
    inTime();
    const now = await openApproval();
    if (now?.approval !== open.approval) return refuse("ended");
    return now.listedOffer;
  });
  const offer = await begun.offer(listed, Date.now());
  await give(open.approval, "new-offer", { document: offer.own });

  // The approval may end while the person has yet to type.
  const typing = new AbortController();
  const stop = () => typing.abort(signal.reason);
  signal.addEventListener("abort", stop, { once: true });
  const ended = until<never>(typing.signal, async () => {
    inTime();
    if (!(await stillOpen())) refuse("ended");
    return undefined;
  });
  const second = await Promise.race([
    screen.number(offer.first),
    ended,
  ]).finally(() => typing.abort());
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
  // The keys, once the list holds the entry that adds this browser.
  const added = async () => {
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
    const mine = taken.devices.some(
      (id) => taken.device(id)!.identityKey === asked.device.identityKey,
    );
    if (!mine) return undefined;
    signal.throwIfAborted();
    return keep(asked, taken, sponsor);
  };
  const record = await until(signal, async () => {
    // Read before the list, so that an approval ended once the entry
    // was written is not read as one that added nothing.
    const over = Date.now() - began > WAIT || !(await stillOpen());
    const kept = await added();
    if (!kept && over) refuse("ended");
    return kept;
  });
  await settle(record, began, same);
  await present(record, state.session);
}

/**
 * Looks at the sign-in once more after the keys were written: one that
 * ended meanwhile cleared the store before they were in it. It goes on
 * where the page was left, and leaves the keys where garam gives no
 * answer in time.
 */
async function settle(
  record: Kept,
  began: number,
  same: () => Promise<unknown>,
): Promise<void> {
  try {
    await until(new AbortController().signal, async () => {
      if (Date.now() - began <= WAIT) await same();
      return true;
    });
  } catch (error) {
    if (
      error instanceof Refusal ||
      (error instanceof Answered && error.status === 401)
    ) {
      await forget(record);
    }
    throw error;
  }
}
