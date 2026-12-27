import { createHash } from "node:crypto";
import { readdirSync } from "node:fs";
import path from "node:path";

import { NextRequest } from "next/server";
import { unstable_doesMiddlewareMatch } from "next/experimental/testing/server";
import { afterEach, describe, expect, it, vi } from "vitest";

import { config, proxy } from "@/proxy";
import { THEME_SCRIPT } from "@garam/design/lib/theme";
import { SESSION_COOKIE } from "@garam/platform-sdk-ts/session";

const ORIGIN = "http://console.garam.localhost:3000";

/** One address of every page under `src/app`, and one of none. */
const PAGES = [
  "/a/path/the/console/does/not/have",
  "/console/a.path/with.a.dot",
  ...readdirSync(path.join(__dirname, "../app"), {
    recursive: true,
    encoding: "utf8",
  })
    .filter((file) => /(^|\/)(page\.tsx|p\/\[token\]\/route\.ts)$/.test(file))
    .map((file) =>
      `/${path.dirname(file)}`
        .replace(/\/(\([^/]*\)|\.$)/g, "")
        .replace(/\[+\.*(\w+)\]+/g, "a-$1"),
    ),
];

function answered(address: string, run = proxy) {
  const request = new NextRequest(new URL(address, ORIGIN));
  request.cookies.set(SESSION_COOKIE, "token");
  return run(request);
}

/** The policy's directives by name, as the browser reads them. */
function directives(policy: string | null) {
  return new Map(
    (policy ?? "").split("; ").map((part) => {
      const [name, ...sources] = part.split(" ");
      return [name, sources];
    }),
  );
}

const policyOf = (address: string, run = proxy) =>
  directives(answered(address, run).headers.get("content-security-policy"));

describe("the headers of the console's answers", () => {
  afterEach(() => vi.unstubAllEnvs());

  it("lists the pages it holds to them", () => {
    expect(PAGES).toContain("/console/orgs/a-org/cowork/a-node");
    expect(PAGES).toContain("/p/a-token");
    expect(PAGES).toContain("/device");
  });

  it.each(PAGES)("says what %s may load and run", (address) => {
    expect(
      unstable_doesMiddlewareMatch({ config, url: `${ORIGIN}${address}` }),
    ).toBe(true);

    const response = answered(address);
    const policy = directives(response.headers.get("content-security-policy"));

    const scripts = policy.get("script-src") ?? policy.get("default-src")!;
    expect(scripts).not.toContain("'unsafe-inline'");
    expect(scripts).not.toContain("'unsafe-eval'");
    expect(policy.get("frame-ancestors")).toEqual(["'none'"]);
    expect(policy.get("base-uri")).toEqual(["'none'"]);
    expect(response.headers.get("x-content-type-options")).toBe("nosniff");
    expect(response.headers.get("referrer-policy")).not.toBeNull();
    expect(response.headers.get("permissions-policy")).toContain("camera=()");
    expect(response.headers.get("strict-transport-security")).toBe(
      "max-age=31536000",
    );
  });

  it("names a new nonce each time, and hands Next the same policy", () => {
    const [first, second] = [answered("/console"), answered("/console")];
    const nonce = (response: ReturnType<typeof proxy>) =>
      /'nonce-([^']+)'/.exec(
        response.headers.get("content-security-policy")!,
      )![1];

    expect(nonce(first)).not.toBe(nonce(second));
    expect(
      first.headers.get("x-middleware-request-content-security-policy"),
    ).toBe(first.headers.get("content-security-policy"));
  });

  it("names the theme script by its hash", () => {
    const hash = createHash("sha256").update(THEME_SCRIPT).digest("base64");

    expect(policyOf("/console").get("script-src")).toContain(
      `'sha256-${hash}'`,
    );
  });

  it("lets a published page run nothing at all", () => {
    const policy = policyOf("/p/a-token");

    expect(policy.get("default-src")).toEqual(["'none'"]);
    expect(policy.has("script-src")).toBe(false);
  });

  it.each([
    "/p/a-token",
    "/console/invitations/a-token",
    "/device?code=ABCD-EFGH",
    "/console/device?code=ABCD-EFGH",
    "/auth/callback?code=a",
  ])("tells no other page the address %s", (address) => {
    expect(answered(address).headers.get("referrer-policy")).toBe(
      "no-referrer",
    );
  });

  it("opens the preview hosts where the deployment serves them", async () => {
    expect(policyOf("/console").get("connect-src")).toEqual(["'self'"]);

    vi.resetModules();
    vi.stubEnv("GARAM_PREVIEW_HOST", "garam.example");
    const { proxy: served } = await import("@/proxy");

    expect(policyOf("/console", served).get("connect-src")).toEqual([
      "'self'",
      "https://*.preview.garam.example",
      "wss://*.preview.garam.example",
    ]);
  });

  it("allows eval in development alone", async () => {
    vi.resetModules();
    vi.stubEnv("NODE_ENV", "development");
    const { proxy: served } = await import("@/proxy");

    expect(policyOf("/console", served).get("script-src")).toContain(
      "'unsafe-eval'",
    );
  });
});
