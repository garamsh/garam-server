import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { registerWithPassword } from "@/features/auth/api/register-with-password";
import {
  PASSWORD_MIN_LENGTH,
  USERNAME_MAX_LENGTH,
} from "@garam/platform-sdk-ts/password-credentials";
import {
  API_URL,
  acmeInvitation,
  aliceMembership,
} from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import type { components } from "@garam/platform-sdk-ts/api";
import { REFUSAL_COPY } from "@garam/platform-sdk-ts/refusal-copy";
import { problem } from "@/testing/mocks/problem";

// `redirect()` throws a control-flow error the router catches; the
// test only needs to observe where it was sent.
vi.mock("next/navigation", () => ({
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
}));

// The cookie jar the action writes the session through. The shared
// setup stubs `next/headers` for every file; this one also reads back
// what was written, which is how the planted session is observed.
const { planted } = vi.hoisted(() => ({
  planted: [] as Record<string, unknown>[],
}));
// The request the action runs in, as the proxy in front of the site
// wrote it.
const { incoming } = vi.hoisted(() => ({ incoming: new Headers() }));
vi.mock("next/headers", () => ({
  headers: () => Promise.resolve(incoming),
  cookies: () =>
    Promise.resolve({
      get: (name: string) => ({ name, value: "test-session-token" }),
      set: (options: Record<string, unknown>) => {
        planted.push(options);
      },
      delete: () => {},
    }),
}));

/** The password these tests register with; it is a fixture, not a value. */
const PASSWORD = "correct-horse-battery-staple";

const TOKEN = "invitation-token-nobody-guesses";

function form(entries: Record<string, string>): FormData {
  const data = new FormData();
  data.set("ageConfirmed", "true");
  for (const [key, value] of Object.entries(entries)) data.set(key, value);
  return data;
}

/** Records what the action posted, and answers as garam does. */
function recordRegistrations() {
  const posted: unknown[] = [];
  server.use(
    http.post(`${API_URL}/v1/auth/password/register`, async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>;
      posted.push(body);
      const created: components["schemas"]["PasswordRegistrationResult"] = {
        user: { grn: aliceMembership.userGrn, nickname: "alice" },
        ...("invitationToken" in body ? { membership: aliceMembership } : {}),
      };
      return HttpResponse.json(created, {
        status: 201,
        headers: {
          "set-cookie":
            "garam_session=session-value; Path=/; Max-Age=3600; HttpOnly; SameSite=Lax",
        },
      });
    }),
    // Read back once the account exists, to land in the organization
    // the invitation joined it to: spent by now, and still naming it.
    http.get(`${API_URL}/v1/invitations/${TOKEN}`, () =>
      HttpResponse.json({ ...acmeInvitation, state: "accepted" }),
    ),
  );
  return posted;
}

describe("registerWithPassword", () => {
  it("posts the invitation, the username and the password, plants the session, and lands in the organization joined", async () => {
    planted.length = 0;
    const posted = recordRegistrations();

    await expect(
      registerWithPassword(
        { status: "idle" },
        form({
          invitationToken: TOKEN,
          username: "alice",
          password: PASSWORD,
        }),
      ),
    ).rejects.toThrow(
      "NEXT_REDIRECT:http://console.garam.localhost:3000/console/orgs/acme",
    );

    expect(posted).toEqual([
      {
        invitationToken: TOKEN,
        username: "alice",
        password: PASSWORD,
        ageConfirmed: true,
      },
    ]);
    expect(planted).toEqual([
      {
        name: "garam_session",
        value: "session-value",
        path: "/",
        httpOnly: true,
        secure: false,
        sameSite: "lax",
        maxAge: 3600,
      },
    ]);
  });

  it.each([
    [
      "the console's own authorization request",
      "/api/oauth/authorize?client_id=console&next=%2Fconsole%2Finvitations%2Fx",
      "http://console.garam.localhost:3000/console/orgs/acme",
    ],
    [
      "a continue that is not an authorization request",
      "/api/oauth/token?client_id=desktop",
      "http://console.garam.localhost:3000/console/orgs/acme",
    ],
  ])(
    "lands, continuing %s, where the app that asked is signed in",
    async (_, continueTo, landing) => {
      recordRegistrations();

      await expect(
        registerWithPassword(
          { status: "idle" },
          form({
            invitationToken: TOKEN,
            username: "alice",
            password: PASSWORD,
            continue: continueTo,
          }),
        ),
      ).rejects.toThrow(`NEXT_REDIRECT:${landing}`);
    },
  );

  it("hands the form an authorization request of another app to land on", async () => {
    recordRegistrations();
    const authorize = "/api/oauth/authorize?client_id=desktop&state=s";

    await expect(
      registerWithPassword(
        { status: "idle" },
        form({
          invitationToken: TOKEN,
          username: "alice",
          password: PASSWORD,
          continue: authorize,
        }),
      ),
    ).resolves.toEqual({ status: "redirect", to: authorize });
  });

  it("sends the password in the body of a POST and puts it in no URL", async () => {
    const seen: { method: string; url: string }[] = [];
    server.use(
      http.post(`${API_URL}/v1/auth/password/register`, ({ request }) => {
        seen.push({ method: request.method, url: request.url });
        return problem(404, "not_found", "invitation not found");
      }),
    );

    const state = await registerWithPassword(
      { status: "idle" },
      form({ invitationToken: TOKEN, username: "alice", password: PASSWORD }),
    );

    expect(seen).toEqual([
      { method: "POST", url: `${API_URL}/v1/auth/password/register` },
    ]);
    expect(state).toEqual({
      status: "error",
      message: REFUSAL_COPY.invitationNotFound,
      field: "invitationToken",
    });
    expect(JSON.stringify(state)).not.toContain(PASSWORD);
  });

  it("refuses a password under the floor before anything is sent", async () => {
    const posted = recordRegistrations();
    const short = "a".repeat(PASSWORD_MIN_LENGTH - 1);

    await expect(
      registerWithPassword(
        { status: "idle" },
        form({ invitationToken: TOKEN, username: "alice", password: short }),
      ),
    ).resolves.toEqual({
      status: "error",
      message: `A password holds at least ${PASSWORD_MIN_LENGTH} characters.`,
      field: "password",
    });
    expect(posted).toEqual([]);

    // The control: the same password one character longer is posted, so
    // the floor is what refused it.
    await expect(
      registerWithPassword(
        { status: "idle" },
        form({
          invitationToken: TOKEN,
          username: "alice",
          password: `${short}a`,
        }),
      ),
    ).rejects.toThrow(
      "NEXT_REDIRECT:http://console.garam.localhost:3000/console/orgs/acme",
    );
    expect(posted).toHaveLength(1);
  });

  it("refuses a username the character rule does not allow before anything is sent", async () => {
    const posted = recordRegistrations();

    await expect(
      registerWithPassword(
        { status: "idle" },
        form({
          invitationToken: TOKEN,
          username: "Alice",
          password: PASSWORD,
        }),
      ),
    ).resolves.toEqual({
      status: "error",
      message: "A username holds only lowercase letters, digits and hyphens.",
      field: "username",
    });
    expect(posted).toEqual([]);

    // The control: the same username cased down is posted, so the
    // character rule is what refused it.
    await expect(
      registerWithPassword(
        { status: "idle" },
        form({
          invitationToken: TOKEN,
          username: "alice",
          password: PASSWORD,
        }),
      ),
    ).rejects.toThrow(
      "NEXT_REDIRECT:http://console.garam.localhost:3000/console/orgs/acme",
    );
    expect(posted).toHaveLength(1);
  });

  it("refuses a username past the length the reserved prefix leaves", async () => {
    const posted = recordRegistrations();
    const tooLong = "a".repeat(USERNAME_MAX_LENGTH + 1);

    await expect(
      registerWithPassword(
        { status: "idle" },
        form({
          invitationToken: TOKEN,
          username: tooLong,
          password: PASSWORD,
        }),
      ),
    ).resolves.toEqual({
      status: "error",
      message: `A username holds at most ${USERNAME_MAX_LENGTH} characters; this one holds ${tooLong.length}.`,
      field: "username",
    });
    expect(posted).toEqual([]);
  });

  it("says no age was confirmed where the form does not, and shows garam's refusal in the page's language", async () => {
    const bodies: unknown[] = [];
    server.use(
      http.post(`${API_URL}/v1/auth/password/register`, async ({ request }) => {
        bodies.push(await request.json());
        return problem(
          400,
          "invalid_argument",
          "an account is made for a person who confirmed they are 14 or older",
          { reason: "age_unconfirmed" },
        );
      }),
    );
    const unconfirmed = form({ username: "alice", password: PASSWORD });
    unconfirmed.delete("ageConfirmed");

    incoming.set("accept-language", "ko");
    const state = await registerWithPassword({ status: "idle" }, unconfirmed);
    incoming.delete("accept-language");

    expect(bodies).toEqual([
      { username: "alice", password: PASSWORD, ageConfirmed: false },
    ]);
    expect(state).toEqual({
      status: "error",
      message: "만 14세 이상인지 확인해야 계정을 만들 수 있습니다.",
      field: undefined,
    });
  });

  it("registers without an invitation, naming none, and lands on the console's front page", async () => {
    planted.length = 0;
    const posted = recordRegistrations();

    await expect(
      registerWithPassword(
        { status: "idle" },
        form({ username: "alice", password: PASSWORD }),
      ),
    ).rejects.toThrow(
      "NEXT_REDIRECT:http://console.garam.localhost:3000/console",
    );
    expect(posted).toEqual([
      { username: "alice", password: PASSWORD, ageConfirmed: true },
    ]);
    expect(planted).toHaveLength(1);
  });

  it("carries the visitor's forwarded address on to the api", async () => {
    const forwarded: (string | null)[] = [];
    server.use(
      http.post(`${API_URL}/v1/auth/password/register`, ({ request }) => {
        forwarded.push(request.headers.get("x-forwarded-for"));
        return problem(409, "already_exists", "user: already exists");
      }),
    );

    incoming.set("x-forwarded-for", "203.0.113.9");
    await registerWithPassword(
      { status: "idle" },
      form({ username: "alice", password: PASSWORD }),
    );
    // The control: a request with no chain sends none.
    incoming.delete("x-forwarded-for");
    await registerWithPassword(
      { status: "idle" },
      form({ username: "alice", password: PASSWORD }),
    );

    expect(forwarded).toEqual(["203.0.113.9", null]);
  });

  it("names no invitation when the field arrived blank", async () => {
    const posted = recordRegistrations();

    await expect(
      registerWithPassword(
        { status: "idle" },
        form({ invitationToken: "   ", username: "alice", password: PASSWORD }),
      ),
    ).rejects.toThrow(
      "NEXT_REDIRECT:http://console.garam.localhost:3000/console",
    );
    expect(posted).toEqual([
      { username: "alice", password: PASSWORD, ageConfirmed: true },
    ]);
  });

  it("shows what garam refused the invitation or the username with", async () => {
    server.use(
      http.post(`${API_URL}/v1/auth/password/register`, () =>
        problem(409, "already_exists", "user: already exists"),
      ),
    );

    await expect(
      registerWithPassword(
        { status: "idle" },
        form({
          invitationToken: TOKEN,
          username: "alice",
          password: PASSWORD,
        }),
      ),
    ).resolves.toEqual({
      status: "error",
      message: "That username is taken. Choose another one.",
      field: "username",
    });
  });

  it("answers an unreachable API with a state rather than a throw", async () => {
    server.use(
      http.post(`${API_URL}/v1/auth/password/register`, () =>
        HttpResponse.error(),
      ),
    );

    await expect(
      registerWithPassword(
        { status: "idle" },
        form({
          invitationToken: TOKEN,
          username: "alice",
          password: PASSWORD,
        }),
      ),
    ).resolves.toEqual({
      status: "error",
      message: REFUSAL_COPY.unreachable,
    });
  });

  it("refuses a submission that arrived without the fields", async () => {
    await expect(
      registerWithPassword({ status: "idle" }, form({ username: "alice" })),
    ).resolves.toEqual({
      status: "error",
      message: "The form did not arrive complete.",
    });
  });
});
