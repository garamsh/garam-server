/**
 * Holds the changes of the person's ways to sign in whose notice this
 * browser closed, by their identifiers (garam ADR-0462 decision 16).
 */
export const CHANGES_CLOSED_COOKIE = "garam-sign-in-changes-closed";

/** The identifiers `value`, the cookie's, holds. */
export function closedChanges(value: string | undefined): string[] {
  return value?.split(".") ?? [];
}

/** The cookie's value for `ids`. */
export function closedValue(ids: readonly string[]): string {
  return ids.join(".");
}
