// A browser being approved by a code it shows or by two numbers (spec
// 6), and what an approved one says to garam. The rules are @garam/remote-ts's; this
// carries each step to the relay and waits for the other device's.

import {
  beginNumbers,
  showCode,
  type AsNew,
  type Sponsor,
} from "@garam/remote-ts/approval";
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

/**
 * How often the relay is asked while the person acts elsewhere. The
 * tests shorten it, so as not to wait in real time.
 */
export const pace = { poll: 1000 };
const LONGEST_PAUSE = 30 * 1000;
/** How long an approval is open (spec 6.1). */
const LASTS = 2 * 60 * 1000;
/** An approval's two minutes, and the time its entry takes to show. */
const WAIT = 150 * 1000;

/** The device that approves this browser. */
export type Listed = Sponsor["device"];

/** What an approval shows the person and asks of them. */
export type Screen = {
  /**
   * No approval this browser takes by itself is open. `accept` is given
   * where one is that does not say what it adds.
   */
  waiting(accept?: () => void): void;
  /** Shows the code, which the other device scans before `ends`. */
  code(text: string, ends: number): void;
  /** Shows the first number and answers the second one, as typed. */
  number(first: string): Promise<string>;
  /** Asks the person to take `by`, which answers as they do. */
  confirm(by: Listed): Promise<void>;
  /** `by` has yet to write the list. */
  listing(by: Listed): void;
};

/** The reasons an approval is stopped for where the person says so. */
export const CANCELLED = Symbol("cancelled");
export const SIGNING_OUT = Symbol("signing out");

/** Whether the person stopped it, and did not only leave the page. */
const stopped = (signal: AbortSignal) =>
  signal.reason === CANCELLED || signal.reason === SIGNING_OUT;

/** Ends a pause early, or the next one where none runs. */
type Hurry = { due?: boolean; go?: () => void };

function pause(
  signal: AbortSignal,
  time: number,
  hurry?: Hurry,
): Promise<void> {
  return new Promise((resolve, reject) => {
    signal.throwIfAborted();
    if (hurry?.due) {
      hurry.due = false;
      return resolve();
    }
    const stop = () => {
      clearTimeout(timer);
      reject(signal.reason);
    };
    const done = () => {
      clearTimeout(timer);
      signal.removeEventListener("abort", stop);
      if (hurry) hurry.go = undefined;
      resolve();
    };
    const timer = setTimeout(done, time);
    if (hurry) hurry.go = done;
    signal.addEventListener("abort", stop, { once: true });
  });
}

/**
 * Asks at each pace.poll until there is an answer. A failure that may pass is
 * asked again, after a pause that grows.
 */
async function until<T>(
  signal: AbortSignal,
  ask: () => Promise<T | undefined>,
  hurry?: Hurry,
): Promise<T> {
  let time = pace.poll;
  for (;;) {
    let next = pace.poll;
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
    await pause(signal, time, hurry);
  }
}

/**
 * Answers what the person does, unless `check` refuses first: the
 * approval may end while they have yet to act.
 */
async function during<T>(
  signal: AbortSignal,
  answer: Promise<T>,
  check: () => Promise<void>,
): Promise<T> {
  const done = new AbortController();
  const stop = () => done.abort(signal.reason);
  signal.addEventListener("abort", stop, { once: true });
  const ended = until<never>(done.signal, async () => {
    await check();
    return undefined;
  });
  try {
    return await Promise.race([answer, ended]);
  } finally {
    done.abort();
    signal.removeEventListener("abort", stop);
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
 * which case garam is told so, removed, not approved, kept for a list
 * that another took the place of, or without the keys of the device the
 * session claimed, or with those of another, which no approval and no
 * claim can put right (spec 11). Another account's keys are
 * given up first.
 */
export async function standing(
  state: RemoteState,
): Promise<"approved" | "removed" | "new" | "newList" | "claimed"> {
  await leaveOthers(state.account, leave);
  const held = await kept(state.account);
  const none = state.device ? "claimed" : "new";
  if (!held) return none;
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
  if (!record) return none;
  if (state.device && state.device !== record.id) return "claimed";
  await present(record, state.session);
  return "approved";
}

/**
 * Takes part in the next approval that adds a browser until this one is
 * kept, and in one that does not say what it adds once the person asks.
 * A refusal ends the approval and keeps nothing. Where another tab was
 * approved meanwhile it stops with `held`, and ends nothing.
 */
export async function join(
  state: RemoteState,
  name: string,
  screen: Screen,
  signal: AbortSignal,
): Promise<void> {
  let asked: string | undefined;
  const hurry: Hurry = {};
  const open = await until(
    signal,
    async () => {
      await unheld(state.account);
      const found = await openApproval();
      // One that has this side's first part was taken by another tab or
      // page, and a code the other device shows cannot be scanned here.
      const taken =
        found?.way === "qr"
          ? found.newOffer || found.listedOffer
          : found?.commitment;
      if (!found || taken || (found.adds && found.adds !== "browser")) {
        screen.waiting();
        return undefined;
      }
      if (found.adds === "browser" || asked === found.approval) {
        // Another tab may have claimed a device while this one waited.
        if ((await remoteState())?.device) throw new NotTaken("claimed");
        return found;
      }
      screen.waiting(() => {
        asked = found.approval;
        hurry.due = !hurry.go;
        hurry.go?.();
      });
      return undefined;
    },
    hurry,
  );
  try {
    await take(state, name, open, screen, signal);
  } catch (error) {
    // The relay may have ended it already, which says nothing new.
    // Another tab's approval is left to it.
    const others =
      error instanceof NotTaken &&
      (error.reason === "held" || error.reason === "taken");
    if (
      stopped(signal) ||
      error instanceof Refusal ||
      (error instanceof NotTaken && !others)
    ) {
      await endApproval(open.approval).catch(() => {});
    }
    throw error;
  }
}

/** Another tab's keys are not asked beside: its approval stands. */
async function unheld(account: string): Promise<void> {
  if (await kept(account)) throw new NotTaken("held");
}

/** One approval, and what its steps share. */
type Step = {
  open: OpenApproval;
  asked: AsNew;
  began: number;
  /** When the approval ends, by this browser's clock. */
  ends: number;
  signal: AbortSignal;
  screen: Screen;
  current: () => Promise<OpenApproval>;
  give: (...part: Parameters<typeof givePart>) => Promise<boolean>;
};

/** Shows a code and waits for the device that scans it (spec 6.3). */
async function byCode({
  open,
  asked,
  began,
  ends,
  signal,
  screen,
  current,
  give,
}: Step): Promise<Sponsor> {
  const showing = await showCode(asked, open.approval, began);
  await unheld(asked.account);
  signal.throwIfAborted();
  await give(open.approval, "new-offer", { document: showing.own });
  screen.code(showing.code, ends);
  const scanned = await until(signal, async () => {
    const { listedOffer, proof } = await current();
    return listedOffer && proof ? { listedOffer, proof } : undefined;
  });
  return showing.offer(scanned.listedOffer, scanned.proof, Date.now());
}

/** Shows one number and takes the other (spec 6.4). */
async function byNumbers({
  open,
  asked,
  began,
  signal,
  screen,
  current,
  give,
}: Step): Promise<Sponsor> {
  const tries = await counting((t) => structuredClone(t));
  const begun = await beginNumbers(asked, open.approval, began, tries);
  await unheld(asked.account);
  signal.throwIfAborted();
  await give(open.approval, "commitment", { value: begun.commitment });
  const listed = await until(signal, async () => (await current()).listedOffer);
  const offer = await begun.offer(listed, Date.now());
  await give(open.approval, "new-offer", { document: offer.own });
  const second = await during(signal, screen.number(offer.first), async () => {
    await current();
  });
  signal.throwIfAborted();
  // Asked as the person answers, so that the browser does not drop the
  // keys where it runs short of space (ADR-0457). It may say no.
  void navigator.storage?.persist?.();
  return counting((t) => offer.typed(second, Date.now(), t));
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
  // The earlier of garam's end, read by this clock, and this side's.
  const theirs = Date.parse(open.endsAt) + state.behind;
  const ends = Math.min(began + LASTS, theirs);
  const inTime = () => {
    if (Date.now() >= ends) throw new NotTaken("late");
  };
  const stillOpen = async () =>
    (await openApproval())?.approval === open.approval;
  // The approval as it stands, which has to be this one still.
  const current = async () => {
    inTime();
    const now = await openApproval();
    if (now?.approval !== open.approval) {
      // garam drops one whose time passed.
      inTime();
      return refuse("ended");
    }
    return now;
  };
  // The same bytes given again are taken as given once.
  const give = (...part: Parameters<typeof givePart>) =>
    until(signal, async () => {
      inTime();
      try {
        await givePart(...part);
      } catch (error) {
        // Another tab gave its own first.
        if (error instanceof Answered && error.status === 409) {
          // Another tab's where this browser has its keys by now.
          const mine = await kept(state.account);
          throw new NotTaken(mine ? "held" : "taken");
        }
        throw error;
      }
      return true;
    });
  const step = { open, asked, began, ends, signal, screen, current, give };
  const sponsor = await (open.way === "qr" ? byCode(step) : byNumbers(step));
  // Whether the sign-in the approval began under is still the one.
  const same = async () => {
    const now = await remoteState();
    if (now?.account !== state.account || now.session !== state.session) {
      return refuse("ended");
    }
    return now;
  };
  // The other device knows this one from here on, and may write the
  // list up to the last moment: its entry is waited for past the end.
  const inGrace = () => {
    if (Date.now() - began > WAIT) throw new NotTaken("late");
  };
  // Whether the approval was ended before its time.
  const ended = async () => !(await stillOpen()) && Date.now() < ends;
  /** The list, where it holds this browser. */
  async function listed(): Promise<DeviceList | undefined> {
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
    return mine ? taken : undefined;
  }
  let record: Kept | undefined;
  try {
    // The person confirms here as on the other device (spec 6.1), which
    // may have written the list by then and ended the approval.
    await during(signal, screen.confirm(sponsor.device), async () => {
      inGrace();
      if (!(await ended())) return;
      const { list } = await same();
      if (!list || list.sequence <= sponsor.list.sequence) refuse("ended");
    });
    signal.throwIfAborted();
    screen.listing(sponsor.device);
    // The keys, once the list holds the entry that adds this browser.
    const added = async () => {
      const taken = await listed();
      if (!taken) return undefined;
      // The entry is written, and a session that claimed another device
      // meanwhile can never claim this one: no key of it is kept.
      if ((await same()).device) throw new NotTaken("stranded");
      signal.throwIfAborted();
      record = await keep(asked, taken, sponsor);
      return record;
    };
    const written = await until(signal, async () => {
      // Read before the list, so that an approval ended once the entry
      // was written is not read as one that added nothing.
      const late = Date.now() - began > WAIT;
      const over = await ended();
      const entry = await added();
      if (!entry && late) throw new NotTaken("late");
      if (!entry && over) refuse("ended");
      return entry;
    });
    await settle(written, began, same);
    signal.throwIfAborted();
    await present(written, state.session);
    signal.throwIfAborted();
  } catch (error) {
    if (!stopped(signal)) throw error;
    // No key stays of an approval the person stopped.
    if (record) await forget(record);
    // The other device may have signed the entry already.
    if (await listed().catch(() => undefined)) {
      throw new NotTaken("stranded");
    }
    throw error;
  }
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
