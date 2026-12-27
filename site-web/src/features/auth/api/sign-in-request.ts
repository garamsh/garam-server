import { cookies } from "next/headers";
import { NextResponse } from "next/server";

import { SESSION_COOKIE } from "@garam/platform-sdk-ts/session";
import { keepSessionCookie } from "@garam/platform-sdk-ts/session-cookie";

import { forwardedChain } from "./forwarded-chain";

/**
 * The cookies garam keeps on a browser beside its session.
 *
 * `garam_known` knows a browser somebody signed in on. It counts that
 * browser's tries apart from a stranger's and opens nothing (garam
 * ADR-0421 decision 12). The next two name the proven sign-in that waits
 * for its person, by the name garam gives it over https and without; and
 * the last holds the address the person signed in with (garam ADR-0462
 * decisions 6 and 9).
 */
const BROWSER_COOKIES = [
  "garam_known",
  "__Host-garam_held_sign_in",
  "garam_held_sign_in",
  "garam_sign_in_address",
];

/** What garam writes a cookie's value in: base64url. */
const TOKEN = /^[A-Za-z0-9_-]+$/;

/**
 * The headers a call that signs in, or leads to one, carries for the
 * browser it is made for: the action calls the api from the server, so
 * neither its address nor garam's cookies go by themselves. A value garam
 * does not write is left out.
 */
export async function signInHeaders(): Promise<Record<string, string>> {
  return headersWith(BROWSER_COOKIES);
}

/** The same for a call made as the person signed in on the browser. */
export async function signedInHeaders(): Promise<Record<string, string>> {
  return headersWith([SESSION_COOKIE, ...BROWSER_COOKIES]);
}

async function headersWith(names: string[]): Promise<Record<string, string>> {
  const jar = await cookies();
  const sent = names.flatMap((name) => {
    const value = jar.get(name)?.value;
    return value !== undefined && TOKEN.test(value) ? [`${name}=${value}`] : [];
  });
  return {
    "content-type": "application/json",
    ...(await forwardedChain()),
    ...(sent.length > 0 ? { cookie: sent.join("; ") } : {}),
  };
}

/**
 * Plants on this origin the cookies a sign-in was answered with, each
 * with the attributes garam gave it.
 */
export async function keepSignIn(response: Response): Promise<void> {
  await keepSessionCookie(response);
  await keepBrowserCookies(response);
}

/**
 * Plants, or ends, the cookies garam keeps beside the session as
 * `response` says. One it does not name stays as the browser holds it.
 */
export async function keepBrowserCookies(response: Response): Promise<void> {
  const answered = new NextResponse(null, { headers: response.headers })
    .cookies;
  const jar = await cookies();
  for (const name of BROWSER_COOKIES) {
    const cookie = answered.get(name);
    if (cookie === undefined) continue;
    // Next's reader leaves out an empty value and a `Max-Age` of 0, by
    // which garam ends a cookie.
    jar.set(cookie.value ? cookie : { ...cookie, value: "", maxAge: 0 });
  }
}
