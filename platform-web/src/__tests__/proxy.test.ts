import { NextRequest } from "next/server";
import {
  getRedirectUrl,
  getRewrittenUrl,
  unstable_doesMiddlewareMatch,
  unstable_getResponseFromNextConfig,
} from "next/experimental/testing/server";
import { afterEach, describe, expect, it, vi } from "vitest";

import nextConfig from "../../next.config";

import { config, proxy } from "@/proxy";
import { RETURN_PATH_HEADER } from "@garam/platform-sdk-ts/return-path";
import { SESSION_COOKIE } from "@garam/platform-sdk-ts/session";

function request(path: string, { signedIn = false } = {}) {
  const req = new NextRequest(new URL(path, "http://localhost:3000"));
  if (signedIn) {
    req.cookies.set(SESSION_COOKIE, "token");
  }
  return req;
}

describe("proxy", () => {
  it("starts a sign-in for a visitor without a session cookie, carrying where they were going", () => {
    const response = proxy(request("/console/orgs?subject=team"));

    // The cookie is host-only (ADR-0131): this host signs in as the
    // issuer's web client (garam ADR-0340).
    expect(response.status).toBe(307);
    expect(response.headers.get("location")).toBe(
      "http://localhost:3000/auth/sign-in?next=%2Fconsole%2Forgs%3Fsubject%3Dteam",
    );
  });

  it.each([
    "/login",
    "/login?next=%2Fconsole%2Finvitations%2Ftok-123",
    "/register?next=%2Fconsole%2Finvitations%2Ftok-123",
  ])("sends %s, which the site now answers, to the site", (path) => {
    expect(
      unstable_doesMiddlewareMatch({
        config,
        url: `http://localhost:3000${path}`,
      }),
    ).toBe(true);

    const response = proxy(request(path, { signedIn: true }));

    expect(response.status).toBe(307);
    expect(response.headers.get("location")).toBe(
      `http://garam.localhost:3001${path}`,
    );
  });

  it("opens the console at its own root", () => {
    expect(
      unstable_doesMiddlewareMatch({ config, url: "http://localhost:3000/" }),
    ).toBe(true);

    const response = proxy(request("/"));

    expect(response.headers.get("location")).toBe(
      "http://localhost:3000/console",
    );
  });

  it("keeps an invitation link's token through the redirect", () => {
    const response = proxy(request("/console/invitations/tok-123"));

    const location = new URL(response.headers.get("location") ?? "");
    expect(location.origin).toBe("http://localhost:3000");
    expect(location.pathname).toBe("/auth/sign-in");
    expect(location.searchParams.get("next")).toBe(
      "/console/invitations/tok-123",
    );
  });

  it("lets a visitor carrying a session cookie through", () => {
    const response = proxy(request("/console/orgs", { signedIn: true }));

    // Passing through is the property; carrying no Location header is
    // its consequence, and an error response has none either.
    expect(response.status).toBe(200);
    expect(response.headers.get("x-middleware-next")).toBe("1");
    expect(response.headers.get("location")).toBeNull();
  });

  it("stamps a request carrying a cookie with the path it asked for, over any a client sent", () => {
    const req = request("/console/invitations/tok-123?x=1", { signedIn: true });
    req.headers.set(RETURN_PATH_HEADER, "/console/elsewhere");

    const response = proxy(req);

    // Next.js forwards an overridden request header as
    // `x-middleware-request-<name>` on the response it passes through.
    expect(
      response.headers.get(`x-middleware-request-${RETURN_PATH_HEADER}`),
    ).toBe("/console/invitations/tok-123?x=1");
  });
});

/**
 * The proxy as a process started with `apiUrl` runs it: `env` is read
 * when the module loads, so each address is a fresh import.
 */
async function proxyServing(apiUrl: string) {
  vi.resetModules();
  vi.stubEnv("GARAM_API_URL", apiUrl);
  return (await import("@/proxy")).proxy;
}

describe("proxy /api/*", () => {
  afterEach(() => vi.unstubAllEnvs());

  it.each([
    ["http://garam-api:8080", "http://garam-api:8080/healthz"],
    ["http://api.other.invalid:9000", "http://api.other.invalid:9000/healthz"],
  ])(
    "sends /api/healthz to the backend at %s, the address the process was given",
    async (apiUrl, want) => {
      const response = (await proxyServing(apiUrl))(request("/api/healthz"));

      // Two addresses through one build is the property: a destination
      // fixed when the code was built would be the same for both.
      expect(response.headers.get("x-middleware-rewrite")).toBe(want);
    },
  );

  it.each([
    [
      "/api/v1/orgs/acme/people?limit=5&after=x",
      "/v1/orgs/acme/people?limit=5&after=x",
    ],
    [
      "/api/v1/auth/google/callback?code=a%2Fb",
      "/v1/auth/google/callback?code=a%2Fb",
    ],
    ["/api", "/"],
    ["/api/mail/sns", "/mail/sns"],
    [
      "/api/v1/orgs/acme/agents/grn%3Aacme%2Fiam%2Fbot%2F1?x=a%2Fb",
      "/v1/orgs/acme/agents/grn%3Aacme%2Fiam%2Fbot%2F1?x=a%2Fb",
    ],
  ])("sends %s to %s, the backend's own path", async (path, want) => {
    const response = (await proxyServing("http://backend.invalid:8080"))(
      request(path),
    );

    expect(response.headers.get("x-middleware-rewrite")).toBe(
      `http://backend.invalid:8080${want}`,
    );
  });

  it("keeps a path prefix the backend's address carries", async () => {
    const response = (await proxyServing("http://gateway.invalid/garam"))(
      request("/api/v1/me"),
    );

    expect(response.headers.get("x-middleware-rewrite")).toBe(
      "http://gateway.invalid/garam/v1/me",
    );
  });

  it("answers a request with no session cookie from the backend, not with a sign-in redirect", async () => {
    const response = (await proxyServing("http://backend.invalid:8080"))(
      request("/api/v1/me"),
    );

    // The OAuth round trip and `garam login` arrive without a cookie.
    expect(response.headers.get("location")).toBeNull();
    expect(response.headers.get("x-middleware-rewrite")).not.toBeNull();
  });

  it("runs on /api and what is under it", () => {
    for (const path of ["/api", "/api/v1/me", "/api/a/b/c"]) {
      expect(
        unstable_doesMiddlewareMatch({
          config,
          url: `http://localhost:3000${path}`,
        }),
      ).toBe(true);
    }
  });
});

describe("the addresses of the menu's upper group", () => {
  it.each([
    ["/console/orgs/acme/chat?with=b", "/console/chat?with=b&org=acme"],
    ["/console/shared", "/console/documents"],
    ["/console/shared/s-1?comment=c", "/console/documents/s-1?comment=c"],
  ])("leads %s on to %s", (from, to) => {
    const response = proxy(request(from, { signedIn: true }));

    expect(response.status).toBe(307);
    expect(response.headers.get("location")).toBe(`http://localhost:3000${to}`);
  });

  it("puts an old address's organization over the one its query names", () => {
    const response = proxy(
      request("/console/orgs/acme/chat?org=beta", { signedIn: true }),
    );

    expect(response.headers.get("location")).toBe(
      "http://localhost:3000/console/chat?org=acme",
    );
  });

  it.each([
    "/console/chat?org=acme&with=b",
    "/console/documents",
    "/console/documents/s-1",
  ])("lets %s through for the server's rewrites", (from) => {
    const response = proxy(request(from, { signedIn: true }));

    expect(response.headers.get("location")).toBeNull();
    expect(response.headers.get("x-middleware-rewrite")).toBeNull();
  });

  it.each([
    ["/console/documents", "/console/shared"],
    ["/console/documents/s-1", "/console/shared/s-1"],
    ["/console/documents/s-1/export", "/console/shared/s-1/export"],
  ])("draws %s with the page at %s", async (from, page) => {
    const response = await unstable_getResponseFromNextConfig({
      url: `http://localhost:3000${from}`,
      nextConfig,
    });

    expect(new URL(getRewrittenUrl(response) ?? "http://none").pathname).toBe(
      page,
    );
  });

  // Next's test helper drops what a `has` condition captures, so what
  // this one draws is read off the config; e2e follows them for real.
  it.each([["/console/chat", "/console/orgs/:org/chat"]])(
    "draws %s naming an organization with %s",
    async (source, destination) => {
      const rewrites = await nextConfig.rewrites?.();

      expect(rewrites).toMatchObject({
        beforeFiles: expect.arrayContaining([
          expect.objectContaining({ source, destination }),
        ]),
      });
    },
  );

  // garam ADR-0475 decision 23, answered as ADR-0476 decision 4 says.
  it.each([
    "/console/inbox",
    "/console/inbox?org=acme&open=acme%2Fp1",
    "/console/orgs/acme/mail",
    "/console/orgs/acme/mail?page=2",
  ])("sends %s, a removed screen's, to the in-app page", async (from) => {
    const response = await unstable_getResponseFromNextConfig({
      url: `http://localhost:3000${from}`,
      nextConfig,
    });

    expect(response.status).toBe(307);
    expect(new URL(getRedirectUrl(response)!).pathname).toBe("/console/in-app");
  });

  it.each(["/console/chat", "/console/chat?org=..%2Fx"])(
    "leaves %s to its own page",
    async (path) => {
      const response = await unstable_getResponseFromNextConfig({
        url: `http://localhost:3000${path}`,
        nextConfig,
      });

      expect(getRewrittenUrl(response)).toBeNull();
    },
  );

  it.each([
    "/console/chat",
    "/console/chat?org=..%2Fx",
    "/console/orgs/acme/members",
  ])("leaves %s as it is", (path) => {
    const response = proxy(request(path, { signedIn: true }));

    expect(response.headers.get("location")).toBeNull();
    expect(response.headers.get("x-middleware-rewrite")).toBeNull();
  });
});
