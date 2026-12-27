import { NextResponse, type NextRequest } from "next/server";

import { env } from "@/env";
import {
  ADDRESS_LOCALE_HEADER,
  LOCALE_HEADER,
  localeOfPath,
  namedAddress,
} from "@/lib/locale";
import { logRoutesOfFailedProxies } from "@/lib/proxy-log";

// The proxy is loaded before the first request it can hand on.
logRoutesOfFailedProxies(
  env.GARAM_API_URL,
  JSON.parse(process.env.API_PATHS ?? "[]") as string[],
);

/**
 * Sends every address the console answers to the console's own origin
 * (ADR-0131), keeping the path and the query. The console was served
 * under `/console` on this host, so a bookmark of it, a return path
 * the backend's OAuth callback lands on, and `/device`, which
 * `garam login` names relative to this host's `/api`, all arrive here
 * and are sent on rather than answered.
 *
 * It also answers `/api/*` from the backend at `GARAM_API_URL`, with
 * the `/api` segment dropped (ADR-0009), as the console does.
 *
 * Every other page is served in the language its path or the browser
 * names (ADR-0361), passed on as a request header the root layout reads
 * for `<html lang>`; the answer varies with `Accept-Language`, so a cache
 * keeps one copy per language.
 *
 * `/en`, `/ko` and the same below them are in the language they name,
 * whatever the browser asks for (ADR-0443); next.config.ts answers them
 * with the page without the prefix.
 *
 * It runs when the request arrives, so the console's and the
 * backend's addresses are the deployment's and not the build's.
 */
export function proxy(request: NextRequest) {
  const { pathname, search } = request.nextUrl;
  if (pathname === "/api" || pathname.startsWith("/api/")) {
    const path = pathname.replace(/^\/api\/?/, "");
    return NextResponse.rewrite(
      new URL(`${env.GARAM_API_URL}/${path}${search}`),
    );
  }
  if (
    pathname === "/console" ||
    pathname.startsWith("/console/") ||
    pathname === "/device"
  ) {
    return NextResponse.redirect(
      new URL(pathname + search, env.GARAM_CONSOLE_URL),
    );
  }
  const sent = new Headers(request.headers);
  sent.set(
    LOCALE_HEADER,
    localeOfPath(pathname, request.headers.get("accept-language")),
  );
  // The proxy alone says what an address names, never the request.
  sent.delete(ADDRESS_LOCALE_HEADER);
  const named = namedAddress(pathname);
  if (named) sent.set(ADDRESS_LOCALE_HEADER, named.locale);
  const response = NextResponse.next({ request: { headers: sent } });
  if (!named) response.headers.append("Vary", "Accept-Language");
  return response;
}

/**
 * The routes `proxy` runs on; Next.js reads this export by name. The
 * last entry is every page: it leaves out the build's assets, the
 * probes, the release index and a file under `public/`, none of which
 * has a language.
 */
export const config = {
  matcher: [
    "/console/:path*",
    "/device",
    "/api/:path*",
    "/((?!_next/|api/|healthz$|readyz$|releases$|\\.well-known/|.*\\.[A-Za-z0-9]+$).*)",
  ],
};
