import { NextResponse, type NextRequest } from "next/server";

import {
  DEFAULT_RETURN_PATH,
  RETURN_PARAM,
  safeReturnPath,
} from "@garam/platform-sdk-ts/return-path";

import {
  CLIENT_ID,
  FLOW_COOKIE,
  FLOW_MAX_AGE,
  challengeOf,
  discover,
  randomToken,
  redirectUri,
  sealFlow,
  servedOverTls,
} from "@/lib/oidc";
import { AGAIN_PARAM, CALLBACK_PATH } from "@/lib/sign-in-path";

/**
 * Starts the console's sign-in as the issuer's web client (garam
 * ADR-0340). A state, a nonce and a PKCE verifier are drawn and held in
 * a cookie only the callback is sent, and the visitor goes to the
 * issuer's authorization endpoint, which signs them in on the site
 * first where they are not.
 *
 * The console path they were going to is held in the same cookie and
 * also sent to the issuer as `next`, which the issuer carries to the
 * site's `/login` within `continue`, so an invitation opened signed out
 * is shown there and carried to registering.
 *
 * With `again=1` the issuer has the person sign in although they are
 * signed in, as deleting an account needs (garam ADR-0420).
 *
 * A browser navigation lands here, from the proxy or from a page whose
 * session the backend rejected, so this is a route and not an action.
 */
export async function GET(request: NextRequest) {
  const next =
    safeReturnPath(request.nextUrl.searchParams.get(RETURN_PARAM)) ??
    DEFAULT_RETURN_PATH;
  const issuer = await discover();
  const flow = {
    state: randomToken(),
    nonce: randomToken(),
    verifier: randomToken(),
    next,
  };
  const target = new URL(issuer.authorization_endpoint);
  target.search = new URLSearchParams({
    response_type: "code",
    client_id: CLIENT_ID,
    redirect_uri: redirectUri(),
    scope: "openid",
    state: flow.state,
    nonce: flow.nonce,
    code_challenge: challengeOf(flow.verifier),
    code_challenge_method: "S256",
    ...(request.nextUrl.searchParams.get(AGAIN_PARAM) === "1"
      ? { prompt: "login" }
      : {}),
    ...(next === DEFAULT_RETURN_PATH ? {} : { [RETURN_PARAM]: next }),
  }).toString();
  const response = NextResponse.redirect(target, 303);
  response.cookies.set({
    name: FLOW_COOKIE,
    value: sealFlow(flow),
    path: CALLBACK_PATH,
    maxAge: FLOW_MAX_AGE,
    httpOnly: true,
    sameSite: "lax",
    secure: servedOverTls(request),
  });
  // The return path can hold an invitation token.
  response.headers.set("referrer-policy", "no-referrer");
  return response;
}
