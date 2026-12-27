import {
  CONTINUE_PARAM,
  DEFAULT_RETURN_PATH,
  RETURN_PARAM,
  safeContinuePath,
  safeReturnPath,
  safeSignInMethodsPath,
  withReturnPath,
} from "@garam/platform-sdk-ts/return-path";

/**
 * Where a visitor sent to `/login` or `/register` is going (garam
 * ADR-0340). The issuer sends one it found signed out with `continue`,
 * its own authorization request, and every sign-in lands there. A
 * console path is read from that request's `next`, which the console
 * sends it, and only to name an invitation and carry it to registering:
 * the console's own callback decides where the console lands.
 *
 * Without `continue`, `next` is the console path itself, as a link
 * from an invitation or the console's old `/login` carries it.
 */
export type SignInTarget = {
  /** The issuer's authorization request the sign-in continues to. */
  continueTo: string | null;
  /**
   * The console path the visitor was going to, an invitation among them,
   * or this site's page of the ways to sign in (garam ADR-0462).
   */
  returnPath: string | null;
};

type Params = Record<string, string | string[] | undefined>;

/** The target `params` name, each part dropped that is not safe. */
export function signInTargetOf(params: Params): SignInTarget {
  const continueTo = safeContinuePath(params[CONTINUE_PARAM]);
  return {
    continueTo,
    returnPath:
      continueTo === null
        ? (safeReturnPath(params[RETURN_PARAM]) ??
          safeSignInMethodsPath(params[RETURN_PARAM]))
        : nextWithin(continueTo),
  };
}

/**
 * The console path an authorization request carries as `next`, or null
 * where it carries none, more than one, or one that is not a console
 * path.
 */
function nextWithin(continueTo: string): string | null {
  const next = new URLSearchParams(
    continueTo.slice(continueTo.indexOf("?") + 1),
  ).getAll(RETURN_PARAM);
  return next.length === 1 ? safeReturnPath(next[0]) : null;
}

/**
 * Where a sign-in for `target` lands, a path on this site: the
 * authorization request it continues to, or the console path, which
 * this site's proxy sends on to the console, or the console.
 */
export function landingOf(target: SignInTarget): string {
  return target.continueTo ?? target.returnPath ?? DEFAULT_RETURN_PATH;
}

/**
 * Where registering for `target` lands once the account exists and
 * joined `joined`, the organization its invitation admitted it to. An
 * authorization request of another client than the console continues,
 * so the app that asked is signed in. The console's own request, or
 * none, lands in the organization: the console's callback would land on
 * the invitation just used, and on the way there the console signs in
 * by a request of its own. The request's `client_id` chooses the
 * landing and authorizes nothing: the issuer judges the request.
 */
export function registeredLandingOf(
  target: SignInTarget,
  joined: string,
): string {
  if (target.continueTo === null) return joined;
  const client = new URLSearchParams(
    target.continueTo.slice(target.continueTo.indexOf("?") + 1),
  ).get("client_id");
  return client === CONSOLE_CLIENT ? joined : target.continueTo;
}

/**
 * The target `landing` was made from: where a sign-in was to land, as
 * `landingOf` answers it and a form carries it.
 */
export function targetOfLanding(landing: string): SignInTarget {
  return signInTargetOf({ [CONTINUE_PARAM]: landing, [RETURN_PARAM]: landing });
}

/** The client the deployment registers the console as. */
const CONSOLE_CLIENT = "console";

/** `base`, a page of this site, carrying `target` on. */
export function withSignInTarget(base: string, target: SignInTarget): string {
  return target.continueTo === null
    ? withReturnPath(base, target.returnPath)
    : `${base}?${new URLSearchParams({ [CONTINUE_PARAM]: target.continueTo })}`;
}
