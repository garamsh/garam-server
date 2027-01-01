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
import { PUBLISHED_STYLE } from "@/lib/published-style";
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

const hashOf = (text: string) =>
  `'sha256-${createHash("sha256").update(text).digest("base64")}'`;

const SCREEN =
  "default-src 'self'; " +
  `script-src 'self' 'nonce-N' ${hashOf(THEME_SCRIPT)}; ` +
  "style-src 'self' 'unsafe-inline'; " +
  "img-src 'self' data: blob: https:; " +
  "font-src 'self'; connect-src 'self' https:; media-src 'self'; worker-src 'self'; " +
  "frame-src https://www.youtube.com https://player.vimeo.com " +
  "https://www.figma.com; " +
  "object-src 'none'; base-uri 'none'; frame-ancestors 'none'; " +
  "form-action 'self' http://garam.localhost:3001";

const PUBLISHED =
  "default-src 'none'; " +
  `style-src ${hashOf(PUBLISHED_STYLE)}; ` +
  "img-src 'self' https:; base-uri 'none'; form-action 'none'; " +
  "frame-ancestors 'none'";

const EXPORTED =
  "default-src 'none'; style-src 'unsafe-inline'; sandbox allow-modals; " +
  "frame-ancestors 'none'";

/** An answer's policy with its nonce, new each time, named `N`. */
const written = (address: string) =>
  answered(address)
    .headers.get("content-security-policy")!
    .replace(/'nonce-[^']+'/, "'nonce-N'");

/**
 * Every route handler under `src/app`, with the policy its HTML answer
 * carries, null where it answers no HTML. A new one is named here.
 */
const ROUTES: Record<string, [address: string, policy: string] | null> = {
  "auth/callback": null,
  "auth/sign-in": null,
  "console/orgs/[org]/cowork/[node]/export": [
    "/console/orgs/a-org/cowork/a-node/export?format=html",
    EXPORTED,
  ],
  "console/orgs/[org]/products/[product]/orders/[order]/files": null,
  "console/orgs/[org]/products/[product]/orders/[order]/files/[file]": null,
  "console/orgs/[org]/settings/data/[export]/file": null,
  "console/shared/[share]/export": [
    "/console/shared/a-share/export?format=html",
    EXPORTED,
  ],
  "console/store/cover/[product]": null,
  "console/store/files": null,
  "console/store/orders/[order]/files/[file]": null,
  "excalidraw/fonts/[...file]": null,
  healthz: null,
  "p/[token]": ["/p/a-token", PUBLISHED],
  "reads/chats": null,
  "reads/cowork/[name]": null,
  "reads/my-bots": null,
  "reads/statuses": null,
  readyz: null,
};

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

  it("writes each policy whole", () => {
    expect(written("/console")).toBe(SCREEN);
    expect(written("/p/a-token")).toBe(PUBLISHED);
    // The address the menu's upper group gives a shared page.
    expect(written("/console/documents/a-share/export")).toBe(EXPORTED);
  });

  it("names every route handler, and holds those of HTML to a policy", () => {
    const routes = readdirSync(path.join(__dirname, "../app"), {
      recursive: true,
      encoding: "utf8",
    })
      .filter((file) => path.basename(file) === "route.ts")
      .map((file) => path.dirname(file));

    expect(routes.sort()).toEqual(Object.keys(ROUTES).sort());
    for (const route of Object.values(ROUTES)) {
      if (route) expect(written(route[0])).toBe(route[1]);
    }
  });

  it.each(["/excalidraw/nothing", "/pdfjs/nothing"])(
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

  it("lets a browser call an operator's control service", () => {
    expect(policyOf("/console").get("connect-src")).toEqual([
      "'self'",
      "https:",
    ]);
  });

  it("opens a preview host's WebSocket where the deployment serves them", async () => {
    vi.resetModules();
    vi.stubEnv("GARAM_PREVIEW_HOST", "garam.example");
    const { proxy: served } = await import("@/proxy");

    expect(policyOf("/console", served).get("connect-src")).toEqual([
      "'self'",
      "https:",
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
