import { HttpResponse, delay, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { logOut } from "@/features/auth/api/log-out";
import { SESSION_COOKIE } from "@garam/platform-sdk-ts/session";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

// The cookie jar exists only inside a request; this one records what
// the action deleted from it.
const deleted = vi.hoisted(() => vi.fn());

vi.mock("next/headers", () => ({
  cookies: () =>
    Promise.resolve({
      get: (name: string) => ({ name, value: "test-session-token" }),
      delete: deleted,
    }),
}));

// `redirect()` throws a control-flow error the router catches; the
// test only needs to observe where it was sent.
vi.mock("next/navigation", () => ({
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
}));

describe("logOut", () => {
  // Each test asserts what its own run deleted, not an earlier test's.
  beforeEach(() => deleted.mockClear());

  it("logs the browser out when the backend already rejects the session", async () => {
    server.use(
      http.post(`${API_URL}/v1/auth/logout`, () =>
        problem(401, "unauthenticated", "no session"),
      ),
    );

    await expect(logOut()).rejects.toThrow(
      "NEXT_REDIRECT:http://garam.localhost:3001/login",
    );
    expect(deleted).toHaveBeenCalledWith(SESSION_COOKIE);
  });

  it("clears the cookie while propagating a failure that is not an expired session", async () => {
    server.use(
      http.post(`${API_URL}/v1/auth/logout`, () =>
        problem(500, "internal", "boom"),
      ),
    );

    await expect(logOut()).rejects.toThrow("boom");
    expect(deleted).toHaveBeenCalledWith(SESSION_COOKIE);
  });
});

describe("logOut where the sign-in has a chat", () => {
  const CHAT = "https://chat.garam.test/auth/sign-out?value=v";
  const LOGIN = "NEXT_REDIRECT:http://garam.localhost:3001/login";
  // What the backend was asked, in the order it was.
  let asked: string[];

  function serve(value: () => Response | Promise<Response>, ended = 204) {
    server.use(
      http.post(`${API_URL}/v1/auth/chat-sign-out`, () => {
        asked.push("value");
        return value();
      }),
      http.post(`${API_URL}/v1/auth/logout`, () => {
        asked.push("logout");
        return ended === 204
          ? new HttpResponse(null, { status: 204 })
          : problem(ended, "internal", "boom");
      }),
    );
  }

  beforeEach(() => {
    asked = [];
    vi.spyOn(console, "error").mockImplementation(() => {});
  });

  it("goes to the chat's origin once the session has ended", async () => {
    serve(() => HttpResponse.json({ address: CHAT }));

    await expect(logOut()).rejects.toThrow(`NEXT_REDIRECT:${CHAT}`);
    expect(asked).toEqual(["value", "logout"]);
  });

  it.each([
    ["there is none", () => new HttpResponse(null, { status: 204 })],
    ["it is refused", () => problem(403, "permission_denied", "no")],
    ["it fails", () => problem(500, "internal", "boom")],
    ["it answers nonsense", () => HttpResponse.json({ address: 1 })],
  ])("signs out to the site where %s", async (_, value) => {
    serve(value);

    await expect(logOut()).rejects.toThrow(LOGIN);
    expect(asked).toEqual(["value", "logout"]);
  });

  it("signs out to the site where no answer comes", async () => {
    serve(async () => {
      await delay("infinite");
      return new HttpResponse(null, { status: 204 });
    });

    await expect(logOut()).rejects.toThrow(LOGIN);
    expect(asked).toEqual(["value", "logout"]);
  }, 10_000);

  it("goes nowhere near the chat where the sign-out failed", async () => {
    serve(() => HttpResponse.json({ address: CHAT }), 500);

    await expect(logOut()).rejects.toThrow("boom");
  });

  it("asks for nothing on a form posted without the page's script", async () => {
    serve(() => HttpResponse.json({ address: CHAT }));

    await expect(logOut(new FormData())).rejects.toThrow(LOGIN);
    expect(asked).toEqual(["logout"]);
  });
});
