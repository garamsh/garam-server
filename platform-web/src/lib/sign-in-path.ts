/**
 * The console's routes of its sign-in as the issuer's web client
 * `console` (garam ADR-0340): the one that starts it, which the proxy
 * and a page whose session was refused send a visitor to, and the one
 * the issuer returns the browser to with a code.
 */
export const SIGN_IN_PATH = "/auth/sign-in";

export const CALLBACK_PATH = "/auth/callback";
