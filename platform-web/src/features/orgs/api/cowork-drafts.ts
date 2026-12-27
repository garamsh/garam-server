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
 * the first is noted, and one a minute or more later deletes.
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
    return;
  }
  if (Date.now() - first.at < CONFIRM_AFTER_MS) return;
  for (const r of await allRecords(stores)) {
    if (r.user === user && r.org === org && (!page || r.page === page)) {
      stores.records.delete(r.id);
    }
  }
  stores.refusals.delete(at);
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
  const end = ({ account }: Ended) => {
    if (account === user) return;
    ended = true;
    key = null;
    for (const id of held.keys()) release(id);
    enders.delete(end);
    channel.close();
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
        try {
          const draft = (await open(
            secret,
            r,
            r.iv,
            r.sealed,
          )) as KeptWriting["draft"];
          taken.push({ id: r.id, page, version: r.version, draft });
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
      await inDb(async (stores) => {
        if (writes) stores.refusals.delete([user, org, page]);
        else await refused(stores, user, org, page);
      });
    },
  };
}

/**
 * Every load of the console: deletes what another account left here and
 * the records and refusals past their seven days.
 */
export async function sweepDrafts(user: string): Promise<void> {
  tell({ account: user });
  try {
    await inDb(async (stores) => {
      stores.meta.put(user, "account");
      const since = Date.now() - KEPT_FOR_MS;
      for (const r of await allRecords(stores)) {
        if (r.user !== user || r.at < since) stores.records.delete(r.id);
      }
      for (const r of await allRefusals(stores)) {
        if (r.user !== user || r.at < since) {
          stores.refusals.delete([r.user, r.org, r.page]);
        }
      }
    });
  } catch {
    // A browser that keeps nothing for this site has nothing to delete.
  }
}

/**
 * Sign-out: every tab drops its key and writes no more, and then all of
 * it is deleted. Answers when that is done.
 */
export async function dropDrafts(): Promise<void> {
  tell({ account: null });
  const clear = () =>
    inDb(async ({ records, meta, refusals }) => {
      records.clear();
      refusals.clear();
      meta.delete("account");
    });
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
}
