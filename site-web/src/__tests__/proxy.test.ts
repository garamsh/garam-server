import { NextRequest } from "next/server";
import { unstable_doesMiddlewareMatch } from "next/experimental/testing/server";
import { afterEach, describe, expect, it, vi } from "vitest";

import { ADDRESS_LOCALE_HEADER, LOCALE_HEADER } from "@/lib/locale";
import { config, proxy } from "@/proxy";

const SITE = "http://garam.localhost:3001";
const CONSOLE = "http://console.garam.localhost:3000";

/**
 * Every page the console served under this host before it moved to its
 * own (ADR-0131), one address each, with its parameters filled in and a
 * query where the page reads one. A bookmark of any of them has to land
 * on the same page at the console's origin.
 */
const BOOKMARKS = [
  "/console",
  "/console/device?code=ABCD-EFGH",
  "/console/invitations/secret-token",
  "/console/orgs",
  "/console/orgs/new",
  "/console/orgs/acme",
  "/console/orgs/acme/agents",
  "/console/orgs/acme/agents/new",
  "/console/orgs/acme/agents/build-bot",
  "/console/orgs/acme/consents",
  "/console/orgs/acme/hosts",
  "/console/orgs/acme/members/alice",
  "/console/orgs/acme/operators",
  "/console/orgs/acme/operators/field-one",
  "/console/orgs/acme/operators/field-one/connect",
  "/console/orgs/acme/people",
  "/console/orgs/acme/people/alice",
  "/console/orgs/acme/permissions",
  "/console/orgs/acme/permissions/new",
  "/console/orgs/acme/permissions/attachments",
  "/console/orgs/acme/permissions/d1e2f3a4b5c6d7e8",
  "/console/orgs/acme/projects",
  "/console/orgs/acme/projects/frontend",
  "/console/orgs/acme/settings",
  "/console/orgs/acme/teams",
  "/console/orgs/acme/teams/new",
  "/console/orgs/acme/teams/eng?tab=members",
  "/console/sessions",
  "/console/a/path/the/console/does/not/have",
  // `garam login` names `/device` relative to the host whose `/api` it
  // was pointed at.
  "/device?code=ABCD-EFGH",
];

describe("proxy", () => {
  it.each(BOOKMARKS)(
    "sends %s to the same address on the console",
    (bookmark) => {
      // Matched first: a path the matcher leaves out never reaches the
      // function, and this site would answer it with its own 404.
      expect(
        unstable_doesMiddlewareMatch({ config, url: `${SITE}${bookmark}` }),
      ).toBe(true);

      const response = proxy(new NextRequest(new URL(bookmark, SITE)));

      expect(response.status).toBe(307);
      expect(response.headers.get("location")).toBe(`${CONSOLE}${bookmark}`);
    },
  );

  it.each([
    ["/", "ko-KR,ko;q=0.9,en;q=0.8", "ko"],
    ["/login", "en-US,en;q=0.9", "en"],
    ["/download", "fr-FR,de;q=0.9", "en"],
    ["/register", null, "en"],
    ["/privacy/ko", "en-US", "ko"],
    ["/privacy/ko/previous", "en-US", "ko"],
    ["/terms/previous", "ko-KR", "en"],
    ["/terms/ko/upcoming", "en-US", "ko"],
    ["/privacy/upcoming", "ko-KR", "en"],
    ["/terms", "ko-KR", "en"],
  ])(
    "serves %s itself, in the language its path or %s names",
    (page, acceptLanguage, want) => {
      expect(
        unstable_doesMiddlewareMatch({ config, url: `${SITE}${page}` }),
      ).toBe(true);
      const request = new NextRequest(new URL(page, SITE), {
        headers: acceptLanguage ? { "accept-language": acceptLanguage } : {},
      });

      const response = proxy(request);

      // Passed on to the page, not redirected or rewritten.
      expect(response.headers.get("location")).toBeNull();
      expect(response.headers.get("x-middleware-rewrite")).toBeNull();
      expect(
        response.headers.get(`x-middleware-request-${LOCALE_HEADER}`),
      ).toBe(want);
      expect(response.headers.get("vary")).toContain("Accept-Language");
    },
  );

  it.each([
    ["/en", "en", "ko-KR"],
    ["/ko", "ko", "en-US"],
    ["/en/download", "en", "ko-KR"],
    ["/ko/download?x=1", "ko", "en-US"],
  ])(
    "names %s's language %s, whatever %s asks for",
    (address, locale, acceptLanguage) => {
      expect(
        unstable_doesMiddlewareMatch({ config, url: `${SITE}${address}` }),
      ).toBe(true);

      const response = proxy(
        new NextRequest(new URL(address, SITE), {
          headers: { "accept-language": acceptLanguage },
        }),
      );

      // Never redirected: the browser keeps the address.
      expect(response.headers.get("location")).toBeNull();
      for (const header of [LOCALE_HEADER, ADDRESS_LOCALE_HEADER]) {
        expect(response.headers.get(`x-middleware-request-${header}`)).toBe(
          locale,
        );
      }
    },
  );

  it("takes what an address names from the address, never the request", () => {
    const response = proxy(
      new NextRequest(new URL("/", SITE), {
        headers: { [ADDRESS_LOCALE_HEADER]: "ko" },
      }),
    );

    expect(
      response.headers.get(`x-middleware-request-${ADDRESS_LOCALE_HEADER}`),
    ).toBeNull();
  });

  it("splits only the landing and the download page by language", () => {
    for (const path of ["/ko/login", "/en/register", "/ko/privacy"]) {
      const response = proxy(new NextRequest(new URL(path, SITE)));

      expect(
        response.headers.get(`x-middleware-request-${ADDRESS_LOCALE_HEADER}`),
      ).toBeNull();
    }
  });

  it("leaves the build's assets, the probes and public files alone", () => {
    for (const path of [
      "/_next/static/chunks/app.js",
      "/healthz",
      "/readyz",
      "/releases",
      "/.well-known/security.txt",
      "/landing/desktop-chat-en.webp",
      "/icon.svg",
    ]) {
      expect(
        unstable_doesMiddlewareMatch({ config, url: `${SITE}${path}` }),
      ).toBe(false);
    }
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
      const response = (await proxyServing(apiUrl))(
        new NextRequest(new URL("/api/healthz", SITE)),
      );

      // Two addresses through one build is the property: a destination
      // fixed when the code was built would be the same for both.
      expect(response.headers.get("x-middleware-rewrite")).toBe(want);
    },
  );

  it.each([
    ["/api/v1/me?x=1", "/v1/me?x=1"],
    [
      "/api/v1/auth/google/callback?code=a%2Fb",
      "/v1/auth/google/callback?code=a%2Fb",
    ],
    ["/api", "/"],
    ["/api/mail/sns", "/mail/sns"],
    [
      "/api/v1/orgs/acme/agents/grn%3Aacme%2Fiam%2Fagent%2F1?x=a%2Fb",
      "/v1/orgs/acme/agents/grn%3Aacme%2Fiam%2Fagent%2F1?x=a%2Fb",
    ],
  ])("sends %s to %s, the backend's own path", async (path, want) => {
    const response = (await proxyServing("http://backend.invalid:8080"))(
      new NextRequest(new URL(path, SITE)),
    );

    expect(response.headers.get("x-middleware-rewrite")).toBe(
      `http://backend.invalid:8080${want}`,
    );
    expect(response.headers.get("location")).toBeNull();
  });

  it("keeps a path prefix the backend's address carries", async () => {
    const response = (await proxyServing("http://gateway.invalid/garam"))(
      new NextRequest(new URL("/api/v1/me", SITE)),
    );

    expect(response.headers.get("x-middleware-rewrite")).toBe(
      "http://gateway.invalid/garam/v1/me",
    );
  });

  it("runs on /api and what is under it, and on no path that only starts with it", () => {
    for (const path of ["/api", "/api/v1/me", "/api/a/b/c"]) {
      expect(
        unstable_doesMiddlewareMatch({ config, url: `${SITE}${path}` }),
      ).toBe(true);
    }
    // A page whose name only starts with it is served, not proxied.
    const page = proxy(new NextRequest(new URL("/apiary", SITE)));
    expect(page.headers.get("x-middleware-rewrite")).toBeNull();
  });
});
