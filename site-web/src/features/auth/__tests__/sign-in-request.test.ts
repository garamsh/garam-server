import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  addHeldSignIn,
  removeSignIn,
} from "@/features/auth/api/change-sign-ins";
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

/** The other cookies garam keeps on a browser beside its session. */
const OTHERS = {
  "__Host-garam_held_sign_in": "over-https",
  garam_held_sign_in: "held-one",
  garam_sign_in_address: "an-address",
};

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
      for (const [name, value] of Object.entries(OTHERS)) jar.set(name, value);
      jar.set("garam_session", "of-another-person");
      await calls[path]();
      for (const name of Object.keys(OTHERS)) jar.delete(name);
      jar.delete("garam_session");
      // A value garam never wrote goes nowhere.
      jar.set("garam_known", "held; garam_session=other");
      await calls[path]();

      expect(seen).toEqual([
        ["203.0.113.9", null],
        ["203.0.113.9", "garam_known=held-token"],
        [
          "203.0.113.9",
          "garam_known=held-token; __Host-garam_held_sign_in=over-https; garam_held_sign_in=held-one; garam_sign_in_address=an-address",
        ],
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

  it("ends the cookies a sign-in ends, and keeps the address it signed in with", async () => {
    server.use(
      http.post(`${API_URL}/v1/auth/password/login`, () =>
        HttpResponse.json(alice, {
          headers: [
            ["set-cookie", SESSION],
            ["set-cookie", "garam_held_sign_in=; Path=/; Max-Age=0; HttpOnly"],
            [
              "set-cookie",
              "garam_sign_in_address=new-one; Path=/; Max-Age=600; HttpOnly",
            ],
          ],
        }),
      ),
    );

    await calls["/auth/password/login"]!();

    expect(planted.slice(1)).toMatchObject([
      { name: "garam_held_sign_in", value: "", maxAge: 0, httpOnly: true },
      { name: "garam_sign_in_address", value: "new-one", maxAge: 600 },
    ]);
  });
});

describe("a call made as the person signed in", () => {
  it("carries the session beside garam's other cookies, and ends what was used", async () => {
    jar.clear();
    planted.length = 0;
    jar.set("garam_session", "mine");
    jar.set("garam_held_sign_in", "held-one");
    let sent: string | null = null;
    const asked = { kind: "google", expiresAt: "soon" } as const;
    const fetched = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((url, init) => {
        const { pathname } = new URL(String(url));
        if (pathname === "/v1/me") {
          return Promise.resolve(HttpResponse.json(alice));
        }
        if (pathname === "/v1/auth/held") {
          return Promise.resolve(
            HttpResponse.json({ ...asked, add: true, accounts: [], next: "/" }),
          );
        }
        sent = new Headers(init?.headers).get("cookie");
        return Promise.resolve(
          HttpResponse.json(
            {},
            {
              status: 201,
              headers: { "set-cookie": "garam_held_sign_in=; Max-Age=0" },
            },
          ),
        );
      });

    expect(await addHeldSignIn(alice.grn, asked)).toEqual({ status: "done" });

    expect(sent).toBe("garam_session=mine; garam_held_sign_in=held-one");
    expect(planted).toMatchObject([{ name: "garam_held_sign_in", maxAge: 0 }]);
    fetched.mockRestore();
  });
});

it("asks garam for no way whose kind is not one of its own", async () => {
  const fetched = vi.spyOn(globalThis, "fetch");
  try {
    // An action takes whatever a browser sends it.
    const kind = "../deletion" as "email";

    expect(await removeSignIn(alice.grn, kind)).toEqual({ status: "gone" });
    expect(fetched).not.toHaveBeenCalled();
  } finally {
    fetched.mockRestore();
  }
});
