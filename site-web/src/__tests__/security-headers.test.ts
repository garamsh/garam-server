import { createHash } from "node:crypto";
import { readdirSync } from "node:fs";
import path from "node:path";

import { NextRequest } from "next/server";
import {
  unstable_doesMiddlewareMatch,
  unstable_getResponseFromNextConfig,
} from "next/experimental/testing/server";
import { afterEach, describe, expect, it, vi } from "vitest";

import nextConfig from "../../next.config";

import { config, proxy } from "@/proxy";
import { THEME_SCRIPT } from "@garam/design/lib/theme";

const ORIGIN = "http://garam.localhost:3001";

/** One address of every page under `src/app`, and of none. */
const PAGES = [
  "/a/path/the/site/does/not/have",
  "/nor/a/file.png",
  "/ko",
  ...readdirSync(path.join(__dirname, "../app"), {
    recursive: true,
    encoding: "utf8",
  })
    .filter((file) => path.basename(file) === "page.tsx")
    .map(
      (file) =>
        `/${path.dirname(file)}`.replace(/\/(\([^/]*\)|\.$)/g, "") || "/",
    ),
];

const answered = (address: string, run = proxy) =>
  run(new NextRequest(new URL(address, ORIGIN)));

/** The policy's directives by name, as the browser reads them. */
function directives(policy: string | null) {
  return new Map(
    (policy ?? "").split("; ").map((part) => {
      const [name, ...sources] = part.split(" ");
      return [name, sources];
    }),
  );
}

const scriptsOf = (address: string, run = proxy) =>
  directives(answered(address, run).headers.get("content-security-policy")).get(
    "script-src",
  );

describe("the headers of the site's answers", () => {
  afterEach(() => vi.unstubAllEnvs());

  it("lists the pages it holds to them", () => {
    expect(PAGES).toContain("/login");
    expect(PAGES).toContain("/");
  });

  it.each(PAGES)("says what %s may load and run", (address) => {
    expect(
      unstable_doesMiddlewareMatch({ config, url: `${ORIGIN}${address}` }),
    ).toBe(true);

    const response = answered(address);
    const policy = directives(response.headers.get("content-security-policy"));

    expect(policy.get("script-src")).not.toContain("'unsafe-inline'");
    expect(policy.get("script-src")).not.toContain("'unsafe-eval'");
    expect(policy.get("frame-ancestors")).toEqual(["'none'"]);
    expect(policy.get("base-uri")).toEqual(["'none'"]);
    expect(response.headers.get("x-content-type-options")).toBe("nosniff");
    expect(response.headers.get("referrer-policy")).not.toBeNull();
    expect(response.headers.get("permissions-policy")).toContain("camera=()");
    expect(response.headers.get("strict-transport-security")).toBe(
      "max-age=31536000",
    );
  });

  it("writes the policy whole", () => {
    const hash = createHash("sha256").update(THEME_SCRIPT).digest("base64");
    const policy = answered("/login")
      .headers.get("content-security-policy")!
      .replace(/'nonce-[^']+'/, "'nonce-N'");

    expect(policy).toBe(
      "default-src 'self'; " +
        `script-src 'self' 'nonce-N' 'sha256-${hash}'; ` +
        "style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
        "font-src 'self'; connect-src 'self'; frame-src 'none'; " +
        "object-src 'none'; base-uri 'none'; frame-ancestors 'none'; " +
        "form-action 'self' https://accounts.google.com " +
        "https://appleid.apple.com http://console.garam.localhost:3000 " +
        "http://127.0.0.1:*",
    );
  });

  it("names every route handler, none of which answers HTML", () => {
    const routes = readdirSync(path.join(__dirname, "../app"), {
      recursive: true,
      encoding: "utf8",
    })
      .filter((file) => path.basename(file) === "route.ts")
      .map((file) => path.dirname(file));

    // One that answers HTML needs a policy the proxy puts on it: its
    // matcher and this list say which.
    expect(routes.sort()).toEqual([
      // JSON or an empty 404 (src/app/.well-known/__tests__).
      ".well-known/apple-app-site-association",
      ".well-known/assetlinks.json",
      "healthz",
      "readyz",
      "releases",
    ]);
  });

  it.each(["/apple/nothing", "/landing/nothing"])(
    "lets no page frame %s, which the proxy does not run on",
    async (address) => {
      const response = await unstable_getResponseFromNextConfig({
        url: `${ORIGIN}${address}`,
        nextConfig,
      });

      expect(response.headers.get("content-security-policy")).toBe(
        "frame-ancestors 'none'",
      );
      expect(response.headers.get("x-content-type-options")).toBe("nosniff");
    },
  );

  it("tells no other page an address that carries a code", () => {
    expect(answered("/device").headers.get("referrer-policy")).toBe(
      "no-referrer",
    );
    expect(answered("/login").headers.get("referrer-policy")).toBe(
      "strict-origin-when-cross-origin",
    );
  });

  it("names a new nonce each time, and hands Next the same policy", () => {
    const [first, second] = [answered("/"), answered("/")];

    expect(scriptsOf("/")).not.toEqual(scriptsOf("/"));
    expect(
      first.headers.get("x-middleware-request-content-security-policy"),
    ).toBe(first.headers.get("content-security-policy"));
    expect(second.headers.get("content-security-policy")).not.toBe(
      first.headers.get("content-security-policy"),
    );
  });

  it("names the theme script by its hash", () => {
    const hash = createHash("sha256").update(THEME_SCRIPT).digest("base64");

    expect(scriptsOf("/")).toContain(`'sha256-${hash}'`);
  });

  it("allows eval in development alone", async () => {
    vi.resetModules();
    vi.stubEnv("NODE_ENV", "development");
    const { proxy: served } = await import("@/proxy");

    expect(scriptsOf("/", served)).toContain("'unsafe-eval'");
  });
});
