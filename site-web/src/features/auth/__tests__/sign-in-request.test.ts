import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  requestEmailCode,
  verifyEmailCode,
} from "@/features/auth/api/email-code";
import { signInWithPassword } from "@/features/auth/api/sign-in-with-password";
import { API_URL, alice } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

/** The browser's cookies, and what an action planted in it. */
const { jar, planted } = vi.hoisted(() => ({
  jar: new Map<string, string>(),
  planted: [] as Record<string, unknown>[],
}));
vi.mock("next/headers", () => ({
  headers: () =>
    Promise.resolve(new Headers({ "x-forwarded-for": "203.0.113.9" })),
  cookies: () =>
    Promise.resolve({
      get: (name: string) =>
        jar.has(name) ? { name, value: jar.get(name) } : undefined,
      set: (cookie: Record<string, unknown>) => planted.push(cookie),
    }),
}));

const PASSWORD = "correct-horse-battery-staple";
const SESSION = "garam_session=s; Path=/; Max-Age=3600; HttpOnly; SameSite=Lax";
const KNOWN =
  "garam_known=new-token; Path=/; Max-Age=15552000; HttpOnly; Secure; SameSite=Lax";

/** Every call that signs in, or leads to one, by the route it takes. */
const calls: Record<string, () => Promise<unknown>> = {
  "/auth/email/code": () => requestEmailCode("ada@example.com"),
  "/auth/email/verify": () =>
    verifyEmailCode({
      email: "ada@example.com",
      flow: "flow",
      code: "12345678",
      password: PASSWORD,
      ageConfirmed: false,
      next: null,
    }),
  "/auth/password/login": () => {
    const form = new FormData();
    form.set("username", "ada@example.com");
    form.set("password", PASSWORD);
    return signInWithPassword({ status: "idle" }, form);
  },
};

describe("a call that signs in", () => {
  beforeEach(() => {
    jar.clear();
    planted.length = 0;
  });

  it.each(Object.keys(calls))(
    "carries the browser's address and the cookie it is known by to %s",
    async (path) => {
      const seen: (string | null)[][] = [];
      // The mock backend has a cookie jar of its own, which it adds to the
      // requests it hands over, so what is sent is read before it.
      const fetched = vi
        .spyOn(globalThis, "fetch")
        .mockImplementation((_url, init) => {
          const sent = new Headers(init?.headers);
          seen.push([sent.get("x-forwarded-for"), sent.get("cookie")]);
          return Promise.resolve(
            HttpResponse.json(
              { flow: "f", expiresAt: "", ...alice },
              { headers: [["set-cookie", SESSION]] },
            ),
          );
        });

      await calls[path]();
      jar.set("garam_known", "held-token");
      await calls[path]();
      // A value garam never wrote goes nowhere.
      jar.set("garam_known", "held; garam_session=other");
      await calls[path]();

      expect(seen).toEqual([
        ["203.0.113.9", null],
        ["203.0.113.9", "garam_known=held-token"],
        ["203.0.113.9", null],
      ]);
      fetched.mockRestore();
    },
  );

  it.each(["/auth/email/verify", "/auth/password/login"])(
    "plants the cookie %s made the browser known by, as garam wrote it",
    async (path) => {
      server.use(
        http.post(`${API_URL}/v1${path}`, () =>
          HttpResponse.json(alice, {
            headers: [
              ["set-cookie", KNOWN],
              ["set-cookie", SESSION],
            ],
          }),
        ),
      );

      await calls[path]();

      expect(planted).toHaveLength(2);
      expect(planted[1]).toEqual({
        name: "garam_known",
        value: "new-token",
        path: "/",
        maxAge: 15_552_000,
        httpOnly: true,
        secure: true,
        sameSite: "lax",
      });
    },
  );
});
