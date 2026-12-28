/**
 * The account screen (garam ADR-0476): the ways to sign in, the
 * password and deleting the account.
 */
export const ACCOUNT_PATH = "/console/account";

/** A user's GRN, as `GET /v1/me` answers it. */
const USER_GRN = /^grn:root\/iam\/user\/[a-z0-9-]{1,64}$/;

/**
 * The account the app says it is signed in to, from `?account=`, or
 * null where the value is not a user's GRN. Anyone can write it, so it
 * is compared with the session's user and decides nothing else.
 */
export function appAccountOf(value: unknown): string | null {
  return typeof value === "string" && USER_GRN.test(value) ? value : null;
}

/**
 * The account screen's address, keeping the app's account for the
 * comparison after a sign-in, and with the dialog that deletes the
 * account open where asked.
 */
export function accountPath(
  account: string | null,
  { deleting = false }: { deleting?: boolean } = {},
): string {
  const query = new URLSearchParams();
  if (deleting) query.set("delete", "1");
  if (account !== null) query.set("account", account);
  return query.size === 0 ? ACCOUNT_PATH : `${ACCOUNT_PATH}?${query}`;
}
