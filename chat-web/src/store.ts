// What this origin keeps across restarts, in IndexedDB, which stores a
// WebCrypto key as it is: one that cannot be exported stays so
// (ADR-0457 decision 8). A sign-out that reaches this origin clears it
// all (ADR-0460 decision 6).

const NAME = "garam-chat";

/**
 * The stores: the browsers by account, the wrong numbers typed, and the
 * numbers kept of each device this browser exchanges words with. No
 * conversation is kept.
 */
export type Store = "browsers" | "tries" | "peers";

function open(): Promise<IDBDatabase> {
  const opening = indexedDB.open(NAME, 2);
  opening.onupgradeneeded = (event) => {
    if (event.oldVersion < 1) {
      opening.result.createObjectStore("browsers", { keyPath: "account" });
      opening.result.createObjectStore("tries");
    }
    opening.result.createObjectStore("peers");
  };
  return new Promise((resolve, reject) => {
    opening.onsuccess = () => resolve(opening.result);
    opening.onerror = () => reject(opening.error);
  });
}

/**
 * Runs one request on a store and answers once its transaction is done.
 * The connection is closed after it, so that none holds the database
 * open against a sign-out that clears it.
 */
export async function run<T>(
  store: Store,
  mode: IDBTransactionMode,
  work: (on: IDBObjectStore) => IDBRequest<T>,
): Promise<T> {
  const database = await open();
  try {
    return await new Promise((resolve, reject) => {
      // A key that was answered as kept is on the disk.
      const transaction = database.transaction(store, mode, {
        durability: "strict",
      });
      const request = work(transaction.objectStore(store));
      transaction.oncomplete = () => resolve(request.result);
      transaction.onabort = () =>
        reject(transaction.error ?? new Error(`${store}: not written`));
    });
  } finally {
    database.close();
  }
}

/**
 * Runs what `work` asks of several stores in one transaction, so that
 * nothing comes between what it reads and what it writes. `work` asks
 * for its first request and the rest follow from the answers.
 */
export async function together(
  stores: Store[],
  work: (on: IDBTransaction) => void,
): Promise<void> {
  const database = await open();
  try {
    await new Promise<void>((resolve, reject) => {
      const transaction = database.transaction(stores, "readwrite", {
        durability: "strict",
      });
      transaction.oncomplete = () => resolve();
      transaction.onabort = () =>
        reject(transaction.error ?? new Error(`${stores}: not written`));
      work(transaction);
    });
  } finally {
    database.close();
  }
}

/** Forgets the numbers that were counted under a browser's ID. */
export async function forgetPeers(id: string): Promise<void> {
  // Every key [id, other] sorts between these two.
  await run("peers", "readwrite", (on) =>
    on.delete(IDBKeyRange.bound([id], [id, []])),
  );
}

/**
 * Runs `work` while no other tab of this origin runs one. Whatever
 * reads what is kept and writes it again goes through here.
 */
export function locked<T>(work: () => Promise<T>): Promise<T> {
  // TypeScript types the answer as a promise of the promise.
  return navigator.locks.request("garam-chat", work) as Promise<T>;
}
