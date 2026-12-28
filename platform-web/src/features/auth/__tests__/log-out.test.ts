import { http } from "msw";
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
