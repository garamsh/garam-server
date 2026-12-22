import { NextResponse, type NextRequest } from "next/server";

import {
  RETURN_PATH_HEADER,
  withReturnPath,
} from "@garam/platform-sdk-ts/return-path";
import { SESSION_COOKIE } from "@garam/platform-sdk-ts/session";

import { env } from "@/env";
import { SIGN_IN_PATH } from "@/lib/sign-in-path";

/**
 * Answers `/api/*` from the backend at `GARAM_API_URL`, with the `/api`
 * segment dropped (ADR-0009). It is a proxy rewrite rather than one in
 * `next.config.ts`, which is evaluated when the image is built, so the
 * backend's address is the deployment's and not the build's.
 */
function apiRewrite(pathname: string, search: string) {
  const path = pathname.replace(/^\/api\/?/, "");
  return NextResponse.rewrite(new URL(`${env.GARAM_API_URL}/${path}${search}`));
}

/** An organization's or a share's identifier as one path segment. */
const SEGMENT = /^[A-Za-z0-9_-]+$/;

/**
 * Where an address the console had before the menu's upper group lost
 * the organization in its path leads now (ADR-0399), with its query, or
 * null for any other. An old address's organization stays in `?org=`,
 * so it wins over the one last opened.
 */
function movedTo(url: URL): URL | null {
  const [, area, first, second, third, ...more] = url.pathname.split("/");
  if (area !== "console" || more.length > 0) return null;
  const next = new URL(url);
  if (first === "orgs" && second && SEGMENT.test(second)) {
    if (third !== "chat" && third !== "mail") return null;
    next.pathname = third === "chat" ? "/console/chat" : "/console/inbox";
    next.searchParams.set("org", second);
    return next;
  }
  if (first === "shared" && !third) {
    next.pathname = second
      ? `/console/documents/${second}`
      : "/console/documents";
    return next;
  }
  return null;
}

/**
 * The page file that draws one of the upper group's addresses, or null
 * where the address is its own page. `/console/chat` with no
 * organization is its own: it chooses one and comes back with it.
 */
function drawnBy(url: URL): URL | null {
  const [, area, first, second, ...more] = url.pathname.split("/");
  if (area !== "console" || more.length > 0) return null;
  const next = new URL(url);
  if ((first === "chat" || first === "inbox") && !second) {
    const org = url.searchParams.get("org");
    if (!org || !SEGMENT.test(org)) return null;
    next.pathname = `/console/orgs/${org}/${first === "chat" ? "chat" : "mail"}`;
    return next;
  }
  if (first === "documents") {
    next.pathname = second ? `/console/shared/${second}` : "/console/shared";
    return next;
  }
  return null;
}

/**
 * Sends visitors without a session cookie to sign in before the console
 * shell renders. The session cookie is host-only (ADR-0131), so the
 * console signs in as the issuer's web client (garam ADR-0340), which
 * `SIGN_IN_PATH` starts. This is a fast path, not the authorization
 * gate: a cookie may be expired or revoked, so `/console` verifies the
 * session against the backend's `/me` and starts the same sign-in when
 * it is refused.
 *
 * The address asked for travels through the sign-in as its return
 * path, so signing in — or registering from an invitation — lands where
 * the visitor was going rather than on the console's front page.
 *
 * `/login` and `/register` were this app's until the site took them,
 * so a bookmark of either is sent on with its query, and this host's
 * root opens the console.
 */
export function proxy(request: NextRequest) {
  const { pathname, search } = request.nextUrl;
  if (pathname === "/api" || pathname.startsWith("/api/")) {
    return apiRewrite(pathname, search);
  }
  if (pathname === "/") {
    return NextResponse.redirect(new URL("/console", request.url));
  }
  if (pathname === "/login" || pathname === "/register") {
    return NextResponse.redirect(
      new URL(pathname + search, env.GARAM_SITE_URL),
    );
  }
  const moved = movedTo(request.nextUrl);
  if (moved) return NextResponse.redirect(moved);
  if (request.cookies.has(SESSION_COOKIE)) {
    // A cookie the backend no longer honours is found out further in,
    // where the URL is not at hand; the path travels with the request.
    const headers = new Headers(request.headers);
    headers.set(RETURN_PATH_HEADER, pathname + search);
    const page = drawnBy(request.nextUrl);
    return page
      ? NextResponse.rewrite(page, { request: { headers } })
      : NextResponse.next({ request: { headers } });
  }
  return NextResponse.redirect(
    new URL(withReturnPath(SIGN_IN_PATH, pathname + search), request.url),
  );
}

/** The routes `proxy` runs on; Next.js reads this export by name. */
export const config = {
  // Everything else — static assets and the device page's forward — is
  // public. `/api` is here for its rewrite alone: the OAuth round trip
  // runs through it, and the backend is what reads the session cookie.
  matcher: ["/", "/login", "/register", "/console/:path*", "/api/:path*"],
};
