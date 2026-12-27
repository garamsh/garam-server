/**
 * The browser's database of unsaved writing (ADR-0440 decision 5): the
 * sealed records, who the console last loaded for, and the refusals
 * waiting to be confirmed.
 */

const NAME = "garam-cowork-drafts";

/** What is in the clear is all here but `sealed`. */
export interface DraftRecord {
  id: string;
  user: string;
  org: string;
  page: string;
  version: number;
  at: number;
  size: number;
  format: number;
  iv: Uint8Array<ArrayBuffer>;
  sealed: ArrayBuffer;
}

/** A first refusal of a page, or of the organization's key at page "". */
export interface Refusal {
  user: string;
  org: string;
  page: string;
  at: number;
}

export interface Stores {
  records: IDBObjectStore;
  meta: IDBObjectStore;
  refusals: IDBObjectStore;
}

export const asked = <T>(request: IDBRequest<T>) =>
  new Promise<T>((resolve, reject) => {
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error!);
  });

function openDb(): Promise<IDBDatabase> {
  const request = indexedDB.open(NAME, 1);
  request.onupgradeneeded = () => {
    request.result.createObjectStore("records", { keyPath: "id" });
    request.result.createObjectStore("meta");
    request.result.createObjectStore("refusals", {
      keyPath: ["user", "org", "page"],
    });
  };
  return asked(request);
}

/**
 * Runs `work` in one transaction over all three stores and answers once
 * it is on the disk. `work` waits for nothing but the database, or the
 * transaction closes under it.
 */
export async function inDb<T>(
  work: (stores: Stores) => Promise<T>,
): Promise<T> {
  const db = await openDb();
  try {
    const tx = db.transaction(["records", "meta", "refusals"], "readwrite", {
      durability: "strict",
    });
    const done = new Promise<void>((resolve, reject) => {
      tx.oncomplete = () => resolve();
      // An error event comes before the transaction has its error: the
      // abort that follows has it.
      tx.onabort = () => reject(tx.error!);
    });
    const [value] = await Promise.all([
      work({
        records: tx.objectStore("records"),
        meta: tx.objectStore("meta"),
        refusals: tx.objectStore("refusals"),
      }),
      done,
    ]);
    return value;
  } finally {
    db.close();
  }
}

export const allRecords = ({ records }: Stores) =>
  asked(records.getAll() as IDBRequest<DraftRecord[]>);
export const allRefusals = ({ refusals }: Stores) =>
  asked(refusals.getAll() as IDBRequest<Refusal[]>);
