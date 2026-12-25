import { RETURN_PARAM } from "@garam/platform-sdk-ts/return-path";

/**
 * The console's routes of its sign-in as the issuer's web client
 * `console` (garam ADR-0340): the one that starts it, which the proxy
 * and a page whose session was refused send a visitor to, and the one
 * the issuer returns the browser to with a code.
 */
export const SIGN_IN_PATH = "/auth/sign-in";

export const CALLBACK_PATH = "/auth/callback";

/** Set to `1`, it has the issuer ask although somebody is signed in. */
export const AGAIN_PARAM = "again";

/** Where the person signs in again before they come back to `path`. */
export function signInAgainPath(path: string): string {
  return `${SIGN_IN_PATH}?${new URLSearchParams({ [RETURN_PARAM]: path, [AGAIN_PARAM]: "1" })}`;
}
