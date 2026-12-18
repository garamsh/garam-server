import { NextResponse, type NextRequest } from "next/server";

import { withReturnPath } from "@garam/platform-sdk-ts/return-path";
import { SESSION_COOKIE } from "@garam/platform-sdk-ts/session";

import {
  FLOW_COOKIE,
  type Flow,
  discover,
  idTokenHolds,
  openFlow,
  redeemCode,
  sameSecret,
  servedOverTls,
} from "@/lib/oidc";
import { CALLBACK_PATH } from "@/lib/sign-in-path";
import { siteUrl } from "@/lib/site-url";

/**
 * Takes the issuer's answer to the sign-in this browser started (garam
 * ADR-0340). The answer holds only where it carries the state this
 * browser holds and the issuer's own `iss` (RFC 9207), and its code
 * redeems with this browser's verifier for an ID token of the issuer,
 * for the console, carrying this browser's nonce. Then the session the
 * code opened is planted on this host as `garam_session`, host-only,
 * and ends with the sign-in on the site.
 *
 * The flow cookie is spent either way. An answer that does not hold
 * plants nothing and sends the visitor to sign in on the site, which
 * starts over from a session that does exist.
 */
export async function GET(request: NextRequest) {
  const flow = openFlow(request.cookies.get(FLOW_COOKIE)?.value);
  const session = flow === null ? null : await signedIn(request, flow);
  const response =
    flow === null || session === null
      ? redirect(siteUrl(withReturnPath("/login", flow?.next ?? null)))
      : redirect(flow.next);
  response.cookies.set({
    name: FLOW_COOKIE,
    value: "",
    path: CALLBACK_PATH,
    maxAge: 0,
    httpOnly: true,
    sameSite: "lax",
    secure: servedOverTls(request),
  });
  if (session === null) return response;
  response.cookies.set({
    name: SESSION_COOKIE,
    value: session.token,
    path: "/",
    maxAge: session.maxAge,
    httpOnly: true,
    sameSite: "lax",
    secure: servedOverTls(request),
  });
  return response;
}

/**
 * The session the issuer's answer opens for `flow`, or null where the
 * answer does not hold.
 */
async function signedIn(
  request: NextRequest,
  flow: Flow,
): Promise<{ token: string; maxAge: number } | null> {
  const params = request.nextUrl.searchParams;
  const state = params.getAll("state");
  const code = params.getAll("code");
  if (
    state.length !== 1 ||
    !sameSecret(state[0], flow.state) ||
    code.length !== 1 ||
    code[0] === "" ||
    params.has("error")
  ) {
    return null;
  }
  const issuer = await discover();
  if (params.getAll("iss").join() !== issuer.issuer) return null;
  const tokens = await redeemCode(code[0], flow.verifier);
  if (tokens === null) return null;
  if (!(await idTokenHolds(tokens.id_token, issuer.issuer, flow.nonce))) {
    return null;
  }
  return { token: tokens.access_token, maxAge: tokens.expires_in };
}

/**
 * A redirect that sends no referrer: the code rides in this route's
 * address, and the return path can hold an invitation token. A console
 * path is relative: it is this host's, whatever name the request
 * reached it by.
 */
function redirect(location: string): NextResponse {
  return new NextResponse(null, {
    status: 303,
    headers: { location, "referrer-policy": "no-referrer" },
  });
}
