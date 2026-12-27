/**
 * Holds the changes of the person's ways to sign in whose notice this
 * browser closed, by their identifiers (garam ADR-0462 decision 16).
 */
export const CHANGES_CLOSED_COOKIE = "garam-sign-in-changes-closed";

/** What garam writes an identifier in. */
const IDENTIFIER = /^[A-Za-z0-9_-]+$/;

/** The identifiers `value`, the cookie's, holds. */
export function closedChanges(value: string | undefined): string[] {
  return (value ?? "").split(".").filter((id) => IDENTIFIER.test(id));
}

/** The cookie's value for `ids`. */
export function closedValue(ids: readonly string[]): string {
  return ids.filter((id) => IDENTIFIER.test(id)).join(".");
}
