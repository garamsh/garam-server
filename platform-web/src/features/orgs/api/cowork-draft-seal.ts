/**
 * The key that seals a person's unsaved writing in this browser, and the
 * sealing (ADR-0440 decisions 6 to 9). The key is held in memory alone
 * and no script can read it back.
 */

const ANSWER_WAIT_MS = 20_000;

/** What a record is bound to: moved to another, it does not open. */
export interface Bound {
  id: string;
  user: string;
  org: string;
  page: string;
  format: number;
}

export type DraftKey =
  | { key: CryptoKey }
  // "refused" is the server saying the person may not have it; "absent"
  // says nothing about them.
  | { key: null; why: "refused" | "absent" };

export async function fetchDraftKey(org: string): Promise<DraftKey> {
  try {
    const reply = await fetch(
      `/api/v1/orgs/${encodeURIComponent(org)}/cowork/draft-key`,
      {
        method: "POST",
        credentials: "same-origin",
        cache: "no-store",
        signal: AbortSignal.timeout(ANSWER_WAIT_MS),
      },
    );
    if (reply.status === 403 || reply.status === 404) {
      return { key: null, why: "refused" };
    }
    if (!reply.ok) return { key: null, why: "absent" };
    const { key } = (await reply.json()) as { key: string };
    const bytes = Uint8Array.from(atob(key), (c) => c.charCodeAt(0));
    if (bytes.length !== 32) return { key: null, why: "absent" };
    const imported = await crypto.subtle.importKey(
      "raw",
      bytes,
      "AES-GCM",
      false,
      ["encrypt", "decrypt"],
    );
    bytes.fill(0);
    return { key: imported };
  } catch {
    return { key: null, why: "absent" };
  }
}

const boundBytes = ({ id, user, org, page, format }: Bound) =>
  new TextEncoder().encode(JSON.stringify([id, user, org, page, format]));

export async function seal(key: CryptoKey, bound: Bound, value: unknown) {
  const iv = crypto.getRandomValues(new Uint8Array(12));
  const sealed = await crypto.subtle.encrypt(
    { name: "AES-GCM", iv, additionalData: boundBytes(bound) },
    key,
    new TextEncoder().encode(JSON.stringify(value)),
  );
  return { iv, sealed };
}

/** Rejects where the bytes do not open under this key as bound. */
export async function open(
  key: CryptoKey,
  bound: Bound,
  iv: Uint8Array<ArrayBuffer>,
  sealed: ArrayBuffer,
): Promise<unknown> {
  const bytes = await crypto.subtle.decrypt(
    { name: "AES-GCM", iv, additionalData: boundBytes(bound) },
    key,
    sealed,
  );
  return JSON.parse(new TextDecoder().decode(bytes)) as unknown;
}
