/**
 * Where the console keeps unsaved Cowork writing through a closed tab
 * and a power cut: the screens' `DraftStore` over IndexedDB, and what
 * sign-out and a console load delete (ADR-0440).
 */
import type {
  DraftStore,
  KeptWriting,
} from "@garam/design/cowork/port/port.ts";

import {
  allRecords,
  allRefusals,
  asked,
  type DraftRecord,
  inDb,
  type Stores,
} from "./cowork-draft-db";
import { type DraftKey, fetchDraftKey, open, seal } from "./cowork-draft-seal";

const FORMAT = 1;
export const KEPT_FOR_MS = 7 * 24 * 60 * 60 * 1000;
export const RECORD_LIMIT = 1024 * 1024;
export const ORIGIN_LIMIT = 10 * RECORD_LIMIT;
// How far apart two refusals are for the second to confirm the first.
export const CONFIRM_AFTER_MS = 60_000;
// How long a key not had stands before it is asked for again.
const ASK_AGAIN_MS = 15_000;
// How long sign-out waits for a write to end before it deletes anyway.
const SIGN_OUT_WAIT_MS = 3_000;
// How long sign-out waits for the deletion itself.
export const SIGN_OUT_LIMIT_MS = 5_000;
// Set while a sign-out's deletion is not known to be done.
const UNDELETED = "garam-cowork-drafts:signed-out";

// Held shared by each write and alone by sign-out.
const ALL = "garam-cowork-drafts";
const CHANNEL = "garam-cowork-drafts";
const lockOf = (id: string) => `garam-cowork-draft:${id}`;

// The account signed in, or null once signed out.
type Ended = { account: string | null };

const enders = new Set<(ended: Ended) => void>();

function tell(ended: Ended) {
  for (const end of enders) end(ended);
  const channel = new BroadcastChannel(CHANNEL);
  channel.postMessage(ended);
  channel.close();
}

// Storage a browser refuses leaves the deletion unmarked.
function undeleted(set?: boolean): boolean {
  try {
    if (set === true) localStorage.setItem(UNDELETED, "1");
    if (set === false) localStorage.removeItem(UNDELETED);
    return localStorage.getItem(UNDELETED) !== null;
  } catch {
    return false;
  }
}

/**
 * Says whose sign-in another tab, or this one, last loaded the console
 * for. The tabs of a browser share one session, so a tab that holds
 * another person's writing has to let it go.
 */
export function watchAccount(saw: (account: string) => void): () => void {
  const channel = new BroadcastChannel(CHANNEL);
  channel.onmessage = (event: MessageEvent<Ended>) => {
    if (event.data.account !== null) saw(event.data.account);
  };
  return () => channel.close();
}

/** Takes a record's lock for as long as the tab, where no tab has it. */
function hold(id: string): Promise<(() => void) | null> {
  return new Promise((taken, failed) => {
    navigator.locks
      .request(lockOf(id), { ifAvailable: true }, (lock) => {
        if (!lock) return taken(null);
        return new Promise<void>((release) => taken(release));
      })
      .catch(failed);
  });
}

/**
 * A refusal of a page, or of the organization's key where `page` is "":
 * the first is noted, and one a minute or more later deletes. Answers
 * whether it did.
 */
async function refused(
  stores: Stores,
  user: string,
  org: string,
  page: string,
) {
  const at = [user, org, page];
  const first = await asked(
    stores.refusals.get(at) as IDBRequest<{ at: number } | undefined>,
  );
  if (!first) {
    stores.refusals.put({ user, org, page, at: Date.now() });
    return false;
  }
  if (Date.now() - first.at < CONFIRM_AFTER_MS) return false;
  for (const r of await allRecords(stores)) {
    if (r.user === user && r.org === org && (!page || r.page === page)) {
      stores.records.delete(r.id);
    }
  }
  stores.refusals.delete(at);
  return true;
}

/** One person's unsaved writing in one organization. */
export function createDraftStore(user: string, org: string): DraftStore {
  const held = new Map<string, () => void>();
  let ended = false;
  let key: Promise<DraftKey> | null = null;
  let askedAt = 0;

  const release = (id: string) => {
    held.get(id)?.();
    held.delete(id);
  };
  // The same person signed in again takes the store up again.
  const end = ({ account }: Ended) => {
    ended = account !== user;
    if (!ended) return;
    key = null;
    for (const id of held.keys()) release(id);
  };
  const channel = new BroadcastChannel(CHANNEL);
  channel.onmessage = (event: MessageEvent<Ended>) => end(event.data);
  enders.add(end);

  async function keyOf(): Promise<CryptoKey | null> {
    if (ended) return null;
    const found = key && (await key);
    if (found?.key) return found.key;
    if (!key || (found && Date.now() - askedAt >= ASK_AGAIN_MS)) {
      askedAt = Date.now();
      key = fetchDraftKey(org).then(async (got) => {
        if (got.key) {
          await inDb(async ({ refusals }) => {
            refusals.delete([user, org, ""]);
          });
        } else if (got.why === "refused") {
          await inDb((stores) => refused(stores, user, org, ""));
        }
        return got;
      });
      key.catch(() => (key = null));
    }
    return (await key!).key;
  }

  // The person's records here that may be shown, and none while a
  // refusal of their page or of the key waits to be confirmed.
  const shown = () =>
    inDb(async (stores) => {
      const barred = new Set(
        (await allRefusals(stores))
          .filter((r) => r.user === user && r.org === org)
          .map((r) => r.page),
      );
      if (barred.has("")) return [];
      const since = Date.now() - KEPT_FOR_MS;
      return (await allRecords(stores))
        .filter(
          (r) =>
            r.user === user &&
            r.org === org &&
            r.at >= since &&
            !barred.has(r.page),
        )
        .sort((a, b) => a.at - b.at);
    });

  async function write(writing: KeptWriting, secret: CryptoKey) {
    const { id, page, version, draft } = writing;
    const bound = { id, user, org, page, format: FORMAT };
    const { iv, sealed } = await seal(secret, bound, draft);
    const record: DraftRecord = {
      ...bound,
      version,
      at: Date.now(),
      size: sealed.byteLength,
      iv,
      sealed,
    };
    if (record.size > RECORD_LIMIT) return "full";
    return inDb(async (stores) => {
      // Signed out, or the console has loaded for someone else.
      if ((await asked(stores.meta.get("account"))) !== user) return "off";
      const rest = (await allRecords(stores)).reduce(
        (sum, r) => (r.id === id ? sum : sum + r.size),
        0,
      );
      if (rest + record.size > ORIGIN_LIMIT) return "full";
      stores.records.put(record);
      return "kept";
    });
  }

  return {
    async keep(writing) {
      try {
        const secret = await keyOf();
        if (!secret) return "off";
        if (!held.has(writing.id)) {
          const lock = await hold(writing.id);
          if (!lock) return "off";
          held.set(writing.id, lock);
        }
        return await navigator.locks.request(ALL, { mode: "shared" }, () =>
          write(writing, secret),
        );
      } catch (error) {
        return (error as Error | null)?.name === "QuotaExceededError"
          ? "full"
          : "off";
      }
    },

    async drop(id) {
      await inDb(async ({ records }) => {
        records.delete(id);
      });
      release(id);
    },

    async take(page) {
      const secret = await keyOf();
      if (!secret) return [];
      const taken: KeptWriting[] = [];
      for (const r of await shown()) {
        if (r.page !== page || r.format !== FORMAT) continue;
        if (!held.has(r.id)) {
          const lock = await hold(r.id);
          if (!lock) continue;
          held.set(r.id, lock);
        }
        // The tab that held it may have written it, or dropped it, since
        // it was listed.
        const now = await inDb(({ records }) =>
          asked(records.get(r.id) as IDBRequest<DraftRecord | undefined>),
        );
        if (!now) {
          release(r.id);
          continue;
        }
        try {
          const draft = (await open(
            secret,
            now,
            now.iv,
            now.sealed,
          )) as KeptWriting["draft"];
          taken.push({ id: r.id, page, version: now.version, draft });
        } catch {
          await this.drop(r.id);
        }
      }
      return taken;
    },

    async pages() {
      if (ended) return [];
      const latest = new Map<string, number>();
      for (const r of await shown()) latest.set(r.page, r.at);
      return [...latest]
        .map(([page, at]) => ({ page, at }))
        .sort((a, b) => b.at - a.at);
    },

    async discard(page) {
      const gone = await inDb(async (stores) => {
        const of = (await allRecords(stores)).filter(
          (r) => r.user === user && r.org === org && r.page === page,
        );
        for (const r of of) stores.records.delete(r.id);
        return of;
      });
      for (const r of gone) release(r.id);
    },

    async access(page, writes) {
      const deleted = await inDb(async (stores) => {
        if (!writes) return refused(stores, user, org, page);
        stores.refusals.delete([user, org, page]);
        return false;
      });
      // The answer is for screens that ask whether the writing went; the
      // port's type names none yet.
      return deleted as unknown as void;
    },
  };
}

/**
 * Every load of the console: deletes what another account left here,
 * what a sign-out could not, and the records and refusals past their
 * seven days.
 */
export async function sweepDrafts(user: string): Promise<void> {
  tell({ account: user });
  const all = undeleted();
  try {
    await inDb(async (stores) => {
      stores.meta.put(user, "account");
      const since = Date.now() - KEPT_FOR_MS;
      for (const r of await allRecords(stores)) {
        if (all || r.user !== user || r.at < since) {
          stores.records.delete(r.id);
        }
      }
      for (const r of await allRefusals(stores)) {
        if (all || r.user !== user || r.at < since) {
          stores.refusals.delete([r.user, r.org, r.page]);
        }
      }
    });
    if (all) undeleted(false);
  } catch {
    // A browser that keeps nothing for this site has nothing to delete.
  }
}

/**
 * Sign-out: every tab drops its key and writes no more, and then all of
 * it is deleted. Answers when that is done, or after a while where the
 * database does not answer: the next console load deletes it then.
 */
export async function dropDrafts(): Promise<void> {
  tell({ account: null });
  undeleted(true);
  const clear = async () => {
    await inDb(async ({ records, meta, refusals }) => {
      records.clear();
      refusals.clear();
      meta.delete("account");
    });
    undeleted(false);
  };
  const cleared = async () => {
    try {
      await navigator.locks.request(
        ALL,
        { signal: AbortSignal.timeout(SIGN_OUT_WAIT_MS) },
        clear,
      );
    } catch {
      // A write that does not end, or a browser without locks: delete
      // anyway, and sign out whatever the database says.
      await clear().catch(() => undefined);
    }
  };
  let limit: ReturnType<typeof setTimeout> | undefined;
  await Promise.race([
    cleared(),
    new Promise<void>((done) => {
      limit = setTimeout(done, SIGN_OUT_LIMIT_MS);
    }),
  ]);
  clearTimeout(limit);
}
