import { createHash, generateKeyPairSync, sign } from "node:crypto";

import { HttpResponse, http } from "msw";
import { NextRequest } from "next/server";
import { beforeEach, describe, expect, it } from "vitest";

import { GET as callback } from "@/app/auth/callback/route";
import { GET as start } from "@/app/auth/sign-in/route";
import { signInAgainPath } from "@/lib/sign-in-path";
import { FLOW_COOKIE, openFlow, sealFlow, type Flow } from "@/lib/oidc";
import { SESSION_COOKIE } from "@garam/platform-sdk-ts/session";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

const CONSOLE = "http://console.garam.localhost:3000";
const ISSUER = "http://garam.localhost:3001/api";
const REDIRECT_URI = `${CONSOLE}/auth/callback`;

const issuerKey = generateKeyPairSync("rsa", { modulusLength: 2048 });
const foreignKey = generateKeyPairSync("rsa", { modulusLength: 2048 });

const FLOW: Flow = {
  state: "s".repeat(43),
  nonce: "n".repeat(43),
  verifier: "v".repeat(43),
  next: "/console/invitations/tok-123",
};

/** A request to this host's `path`, carrying `flow` where given. */
function request(path: string, flow?: Flow, headers?: HeadersInit) {
  const req = new NextRequest(new URL(path, CONSOLE), { headers });
  if (flow !== undefined) req.cookies.set(FLOW_COOKIE, sealFlow(flow));
  return req;
}

/** The issuer's answer for `FLOW`, with `change` applied to its query. */
function answer(change: (query: URLSearchParams) => void = () => {}) {
  const query = new URLSearchParams({
    code: "code-1",
    state: FLOW.state,
    iss: ISSUER,
  });
  change(query);
  return `/auth/callback?${query}`;
}

function segment(value: unknown): string {
  return Buffer.from(JSON.stringify(value)).toString("base64url");
}

/** An ID token as garam issues the console, with `change` applied. */
function idToken({
  claims = {},
  key = issuerKey.privateKey,
  alg = "RS256",
}: {
  claims?: Record<string, unknown>;
  key?: typeof issuerKey.privateKey;
  alg?: string;
} = {}): string {
  const header = segment({ alg, kid: "key-1", typ: "JWT" });
  const body = segment({
    iss: ISSUER,
    aud: "console",
    sub: "usr-1",
    exp: Math.floor(Date.now() / 1000) + 300,
    nonce: FLOW.nonce,
    ...claims,
  });
  const signature = sign(
    "RSA-SHA256",
    Buffer.from(`${header}.${body}`),
    key,
  ).toString("base64url");
  return `${header}.${body}.${signature}`;
}

/** What the fake issuer was sent at its token endpoint. */
let redeemed: URLSearchParams[] = [];

/**
 * Serves garam's issuer endpoints at the backend's address: discovery,
 * the key set, and a token endpoint that redeems `code-1` with
 * `FLOW.verifier` for `token`.
 */
function issuer({
  authorizationEndpoint = `${ISSUER}/oauth/authorize`,
  token = idToken(),
}: { authorizationEndpoint?: string; token?: string } = {}) {
  server.use(
    http.get(`${API_URL}/.well-known/openid-configuration`, () =>
      HttpResponse.json({
        issuer: ISSUER,
        authorization_endpoint: authorizationEndpoint,
      }),
    ),
    http.get(`${API_URL}/oauth/jwks`, () =>
      HttpResponse.json({
        keys: [
          {
            ...issuerKey.publicKey.export({ format: "jwk" }),
            kid: "key-1",
            use: "sig",
            alg: "RS256",
          },
        ],
      }),
    ),
    http.post(`${API_URL}/oauth/token`, async ({ request }) => {
      const form = new URLSearchParams(await request.text());
      redeemed.push(form);
      if (
        form.get("code") !== "code-1" ||
        form.get("code_verifier") !== FLOW.verifier ||
        form.get("redirect_uri") !== REDIRECT_URI ||
        form.get("client_id") !== "console"
      ) {
        return HttpResponse.json({ error: "invalid_grant" }, { status: 400 });
      }
      return HttpResponse.json({
        access_token: "session-token",
        token_type: "Bearer",
        expires_in: 3600,
        id_token: token,
      });
    }),
  );
}

beforeEach(() => {
  redeemed = [];
});

describe("starting a sign-in", () => {
  it("has the issuer ask again where the person is to sign in once more", async () => {
    issuer();
    const prompted = async (path: string) => {
      const response = await start(request(path));
      return new URL(response.headers.get("location") ?? "").searchParams;
    };

    const again = await prompted(signInAgainPath("/console/sessions?delete=1"));
    expect(again.get("prompt")).toBe("login");
    expect(again.get("next")).toBe("/console/sessions?delete=1");
    // The control: no other sign-in asks somebody signed in.
    expect(
      (await prompted("/auth/sign-in?next=%2Fconsole")).has("prompt"),
    ).toBe(false);
  });

  it("sends the visitor to the issuer with a state, a nonce and an S256 challenge this host holds", async () => {
    issuer();

    const response = await start(
      request("/auth/sign-in?next=%2Fconsole%2Finvitations%2Ftok-123"),
    );

    expect(response.status).toBe(303);
    expect(response.headers.get("referrer-policy")).toBe("no-referrer");
    const target = new URL(response.headers.get("location") ?? "");
    expect(`${target.origin}${target.pathname}`).toBe(
      `${ISSUER}/oauth/authorize`,
    );
    const cookie = response.cookies.get(FLOW_COOKIE);
    const flow = openFlow(cookie?.value);
    expect(flow).not.toBeNull();
    expect(Object.fromEntries(target.searchParams)).toEqual({
      response_type: "code",
      client_id: "console",
      redirect_uri: REDIRECT_URI,
      scope: "openid",
      state: flow?.state,
      nonce: flow?.nonce,
      code_challenge: createHash("sha256")
        .update(flow?.verifier ?? "")
        .digest("base64url"),
      code_challenge_method: "S256",
      next: "/console/invitations/tok-123",
    });
    expect(flow?.next).toBe("/console/invitations/tok-123");
    expect(cookie).toMatchObject({
      path: "/auth/callback",
      httpOnly: true,
      sameSite: "lax",
      secure: false,
      maxAge: 600,
    });
  });

  it("draws a fresh state, nonce and verifier for every sign-in", async () => {
    issuer();

    const first = openFlow(
      (await start(request("/auth/sign-in"))).cookies.get(FLOW_COOKIE)?.value,
    );
    const second = openFlow(
      (await start(request("/auth/sign-in"))).cookies.get(FLOW_COOKIE)?.value,
    );

    expect(new Set([first?.state, first?.nonce, first?.verifier]).size).toBe(3);
    expect(second?.state).not.toBe(first?.state);
    expect(second?.nonce).not.toBe(first?.nonce);
    expect(second?.verifier).not.toBe(first?.verifier);
  });

  it("holds the flow in a Secure cookie where the browser came over TLS", async () => {
    issuer();

    const response = await start(
      request("/auth/sign-in", undefined, { "x-forwarded-proto": "https" }),
    );

    expect(response.cookies.get(FLOW_COOKIE)?.secure).toBe(true);
  });

  it.each([
    ["the console's front page", "/console"],
    ["another origin", "https://evil.example/console"],
    ["a protocol-relative address", "//evil.example/console"],
    ["a path outside the console", "/auth/callback"],
    ["an authorization request", "/api/oauth/authorize?client_id=console"],
  ])(
    "lands on the console's front page, sending no next, for %s",
    async (_, next) => {
      issuer();

      const response = await start(
        request(`/auth/sign-in?${new URLSearchParams({ next })}`),
      );

      const target = new URL(response.headers.get("location") ?? "");
      expect(target.searchParams.has("next")).toBe(false);
      expect(openFlow(response.cookies.get(FLOW_COOKIE)?.value)?.next).toBe(
        "/console",
      );
    },
  );

  it("refuses to follow an authorization endpoint outside the issuer", async () => {
    issuer({
      authorizationEndpoint: "https://evil.example/api/oauth/authorize",
    });

    await expect(start(request("/auth/sign-in"))).rejects.toThrow(
      "not under it",
    );
  });
});

describe("taking the issuer's answer", () => {
  it("plants the session the code opened and lands where the visitor was going", async () => {
    issuer();

    const response = await callback(request(answer(), FLOW));

    expect(response.status).toBe(303);
    expect(response.headers.get("location")).toBe(FLOW.next);
    expect(response.headers.get("referrer-policy")).toBe("no-referrer");
    expect(response.cookies.get(SESSION_COOKIE)).toMatchObject({
      value: "session-token",
      path: "/",
      maxAge: 3600,
      httpOnly: true,
      sameSite: "lax",
    });
    expect(response.cookies.get(FLOW_COOKIE)).toMatchObject({
      value: "",
      path: "/auth/callback",
      maxAge: 0,
    });
    expect(redeemed).toHaveLength(1);
    expect(redeemed[0].get("grant_type")).toBe("authorization_code");
  });

  it("plants a Secure session where the browser came over TLS", async () => {
    issuer();

    const response = await callback(
      request(answer(), FLOW, { "x-forwarded-proto": "https" }),
    );

    expect(response.cookies.get(SESSION_COOKIE)?.secure).toBe(true);
  });

  /** Asserts `response` planted nothing and sent the visitor to the site. */
  function refused(
    response: Response & { cookies: { get: (n: string) => unknown } },
  ) {
    expect(response.status).toBe(303);
    expect(response.headers.get("location")).toBe(
      `http://garam.localhost:3001/login?${new URLSearchParams({ next: FLOW.next })}`,
    );
    expect(response.cookies.get(SESSION_COOKIE)).toBeUndefined();
    expect(response.cookies.get(FLOW_COOKIE)).toMatchObject({ maxAge: 0 });
  }

  it("refuses an answer to a browser holding no sign-in", async () => {
    issuer();

    const response = await callback(request(answer()));

    expect(response.headers.get("location")).toBe(
      "http://garam.localhost:3001/login",
    );
    expect(response.cookies.get(SESSION_COOKIE)).toBeUndefined();
    expect(redeemed).toHaveLength(0);
  });

  it.each([
    ["another state", (q: URLSearchParams) => q.set("state", "x".repeat(43))],
    ["no state", (q: URLSearchParams) => q.delete("state")],
    ["a second state", (q: URLSearchParams) => q.append("state", FLOW.state)],
    [
      "another issuer",
      (q: URLSearchParams) => q.set("iss", "https://evil.example/api"),
    ],
    ["no issuer", (q: URLSearchParams) => q.delete("iss")],
    ["an error", (q: URLSearchParams) => q.set("error", "access_denied")],
    ["no code", (q: URLSearchParams) => q.delete("code")],
    ["an empty code", (q: URLSearchParams) => q.set("code", "")],
  ])(
    "refuses an answer carrying %s without redeeming it",
    async (_, change) => {
      issuer();

      refused(await callback(request(answer(change), FLOW)));
      expect(redeemed).toHaveLength(0);
    },
  );

  it("refuses a code the issuer does not redeem for this browser's verifier", async () => {
    issuer();

    refused(
      await callback(request(answer(), { ...FLOW, verifier: "w".repeat(43) })),
    );
    expect(redeemed).toHaveLength(1);
  });

  it.each([
    ["another nonce", { claims: { nonce: "m".repeat(43) } }],
    ["no nonce", { claims: { nonce: undefined } }],
    ["another audience", { claims: { aud: "desktop" } }],
    ["another issuer", { claims: { iss: "https://evil.example/api" } }],
    [
      "an expiry past the leeway",
      { claims: { exp: Math.floor(Date.now() / 1000) - 120 } },
    ],
    ["a key outside the issuer's set", { key: foreignKey.privateKey }],
    ["another algorithm", { alg: "none" }],
  ])("refuses an ID token carrying %s", async (_, change) => {
    issuer({ token: idToken(change) });

    refused(await callback(request(answer(), FLOW)));
  });
});
