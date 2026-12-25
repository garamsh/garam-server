import { cookies } from "next/headers";
import { NextResponse } from "next/server";

import { keepSessionCookie } from "@garam/platform-sdk-ts/session-cookie";

import { forwardedChain } from "./forwarded-chain";

/**
 * The cookie garam knows a browser by once somebody signed in on it. It
 * counts that browser's tries apart from a stranger's and opens nothing
 * (garam ADR-0421 decision 12).
 */
const KNOWN_BROWSER_COOKIE = "garam_known";

/** What garam writes the cookie's value in: base64url. */
const TOKEN = /^[A-Za-z0-9_-]+$/;

/**
 * The headers a call that signs in, or leads to one, carries for the
 * browser it is made for: the action calls the api from the server, so
 * neither its address nor the cookie it is known by goes by itself. A
 * value garam does not write is left out: the header holds one cookie.
 */
export async function signInHeaders(): Promise<Record<string, string>> {
  const known = (await cookies()).get(KNOWN_BROWSER_COOKIE);
  return {
    "content-type": "application/json",
    ...(await forwardedChain()),
    ...(known !== undefined && TOKEN.test(known.value)
      ? { cookie: `${KNOWN_BROWSER_COOKIE}=${known.value}` }
      : {}),
  };
}

/**
 * Plants on this origin the cookies a sign-in was answered with, each
 * with the attributes garam gave it. An answer that names no known
 * browser leaves the one the browser holds.
 */
export async function keepSignIn(response: Response): Promise<void> {
  await keepSessionCookie(response);
  const known = new NextResponse(null, {
    headers: response.headers,
  }).cookies.get(KNOWN_BROWSER_COOKIE);
  if (known !== undefined) (await cookies()).set(known);
}
