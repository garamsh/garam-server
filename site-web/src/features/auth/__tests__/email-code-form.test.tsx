import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderToString } from "react-dom/server";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { AuthCard, AuthTitle } from "@/features/auth/components/auth-card";
import { EmailCodeForm } from "@/features/auth/components/email-code-form";
import { PasswordWayIn } from "@/features/auth/components/password-way-in";
import { navigate } from "@/lib/navigate";
import { enter } from "@/testing/enter";
import { API_URL, alice } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

vi.mock("@/lib/navigate", () => ({ navigate: vi.fn() }));

vi.mock("@/lib/locale-server", () => ({
  readLocale: vi.fn(() => Promise.resolve("en")),
}));

/** The password these tests choose; it is a fixture, not a value. */
const PASSWORD = "correct-horse-battery-staple";
const ADDRESS = "ada@example.com";
const NEXT = "/console/invitations/tok-1";

/** What each step of the form was sent, in order. */
const asked: unknown[] = [];
const verified: Record<string, unknown>[] = [];

/**
 * garam with a code out: a right one is answered by `verify`, by whether
 * the request named an account to make.
 */
function garam(verify: (named: boolean) => Response) {
  server.use(
    http.post(`${API_URL}/v1/auth/email/code`, async ({ request }) => {
      asked.push(await request.json());
      return HttpResponse.json(
        { flow: `flow-${asked.length}`, expiresAt: "2026-12-26T00:10:00Z" },
        { status: 202 },
      );
    }),
    http.post(`${API_URL}/v1/auth/email/verify`, async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>;
      verified.push(body);
      return verify("nickname" in body);
    }),
  );
}

function signedIn(status: 200 | 201) {
  return HttpResponse.json(alice, {
    status,
    headers: { "set-cookie": "garam_session=s; Path=/; HttpOnly" },
  });
}

const conflict = (reason: string) =>
  problem(409, "failed_precondition", reason, { reason });

type User = ReturnType<typeof userEvent.setup>;
const press = (user: User, name: string) =>
  user.click(screen.getByRole("button", { name }));

/** Asks for a code and types it with a password. */
async function reachCode(user: User) {
  await enter(user, screen.getByLabelText("Email"), ADDRESS);
  await press(user, "Send code");
  const code = await screen.findByLabelText("Code");
  await waitFor(() => expect(code).toHaveFocus());
  await enter(user, code, "1234 5678");
  await enter(user, screen.getByLabelText("New password"), PASSWORD);
}

function resetting() {
  return render(
    <EmailCodeForm
      next={null}
      providers={["apple", "google", "email"]}
      locale="en"
    />,
  );
}

describe("email code form", () => {
  beforeEach(() => {
    asked.length = 0;
    verified.length = 0;
    vi.mocked(navigate).mockClear();
  });

  it("makes an account for a forgotten password's address only with a name and the age", async () => {
    garam((named) => (named ? signedIn(201) : conflict("account_absent")));
    const user = userEvent.setup();
    resetting();
    expect(screen.queryByLabelText("Name")).toBeNull();
    await reachCode(user);
    expect(screen.getByRole("status")).toHaveTextContent(
      "If you signed up with Google or Apple, use that button.",
    );
    await press(user, "Change password and sign in");

    expect(await screen.findByLabelText("Name")).toHaveFocus();
    expect(screen.getByRole("alert")).toHaveTextContent(
      "No account uses this address. Enter a name to create one.",
    );
    await enter(user, screen.getByLabelText("Name"), "Ada");
    await press(user, "Create account");
    const box = screen.getByRole("checkbox", { name: "I am 14 or older" });
    expect(box).toHaveFocus();
    expect(box).toBeInvalid();
    expect(verified).toHaveLength(1);

    await user.click(box);
    await press(user, "Create account");
    const terms = screen.getByRole("checkbox", {
      name: "I agree to the Terms of Service",
    });
    expect(terms).toHaveFocus();
    expect(verified).toHaveLength(1);

    await user.click(terms);
    await press(user, "Create account");
    await waitFor(() => expect(navigate).toHaveBeenCalledWith("/console"));
    expect(verified[1]).toMatchObject({
      code: "12345678",
      password: PASSWORD,
      nickname: "Ada",
      ageConfirmed: true,
    });
  });

  it("forgets what a code found once the address is asked for again", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      garam(() => conflict("account_absent"));
      const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
      resetting();
      await reachCode(user);
      await press(user, "Change password and sign in");
      expect(await screen.findAllByRole("checkbox")).toHaveLength(2);

      server.use(
        http.post(`${API_URL}/v1/auth/email/code`, () =>
          problem(409, "failed_precondition", "x", {
            reason: "mail_suppressed",
          }),
        ),
      );
      act(() => void vi.advanceTimersByTime(30_000));
      await press(user, "Send again");
      expect(await screen.findByLabelText("Email")).toBeInvalid();

      // Nothing of the account not found is asked for at this step.
      garam(() => signedIn(200));
      const before = asked.length;
      await press(user, "Send code");
      await waitFor(() => expect(asked).toHaveLength(before + 1));
      expect(await screen.findByLabelText("Code")).toBeInTheDocument();
      expect(screen.queryByRole("checkbox")).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it("puts a refused code under its field and keeps the password", async () => {
    garam(() =>
      problem(401, "unauthenticated", "refused", { reason: "code_rejected" }),
    );
    const user = userEvent.setup();
    resetting();
    await reachCode(user);
    await press(user, "Change password and sign in");

    await waitFor(() => expect(screen.getByLabelText("Code")).toBeInvalid());
    expect(screen.getByLabelText("Code")).toHaveAccessibleDescription(
      "That code isn't right or is no longer good. Check it, or send another.",
    );
    expect(screen.getByLabelText("Code")).toHaveFocus();
    expect(screen.getByLabelText("New password")).toHaveValue(PASSWORD);
  });

  it.each([
    [
      problem(409, "failed_precondition", "x", { reason: "mail_suppressed" }),
      "garam cannot send mail to this address. Use another one, or contact garam.",
      "이 주소로는 메일을 보낼 수 없습니다. 다른 주소를 쓰거나 garam에 문의하세요.",
    ],
    [
      problem(503, "unavailable", "x", { reason: "mail_failed" }),
      "The email couldn't be sent. Try again in a moment.",
      "메일을 보내지 못했습니다. 잠시 뒤 다시 시도하세요.",
    ],
    [
      problem(429, "resource_exhausted", "x"),
      "Too many requests. Try again later.",
      "요청이 많습니다. 잠시 뒤 다시 해 주세요.",
    ],
    [
      problem(400, "invalid_argument", "x"),
      "Enter an email address, such as name@example.com.",
      "name@example.com 같은 이메일 주소를 입력하세요.",
    ],
  ])("says why no code was sent", async (answer, english, korean) => {
    const { readLocale } = await import("@/lib/locale-server");
    server.use(
      http.post(`${API_URL}/v1/auth/email/code`, () => answer.clone()),
    );
    for (const [locale, sentence] of [
      ["en", english],
      ["ko", korean],
    ] as const) {
      vi.mocked(readLocale).mockResolvedValue(locale);
      const user = userEvent.setup();
      const { unmount } = render(
        <EmailCodeForm next={null} providers={["email"]} locale={locale} />,
      );
      await enter(
        user,
        screen.getByLabelText(locale === "en" ? "Email" : "이메일"),
        ADDRESS,
      );
      await press(user, locale === "en" ? "Send code" : "코드 보내기");
      expect(await screen.findByText(sentence)).toBeInTheDocument();
      unmount();
    }
    vi.mocked(readLocale).mockResolvedValue("en");
  });

  it("sends another code thirty seconds later, which the form then uses", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      garam(() => signedIn(200));
      const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
      resetting();
      await reachCode(user);
      expect(screen.getByRole("status")).toHaveTextContent(
        "Code sent. Enter it within 10 minutes.",
      );
      expect(screen.getByRole("button", { name: "Send again" })).toBeDisabled();
      act(() => void vi.advanceTimersByTime(30_000));
      await press(user, "Send again");
      await waitFor(() => expect(asked).toHaveLength(2));
      await waitFor(() =>
        expect(
          screen.getByRole("button", { name: "Change password and sign in" }),
        ).toBeEnabled(),
      );
      expect(screen.getByRole("status")).toHaveTextContent(
        "New code sent. Enter the code from the new email.",
      );
      expect(screen.getByLabelText("Code")).toHaveFocus();
      expect(screen.getByRole("button", { name: "Send again" })).toBeDisabled();
      await press(user, "Change password and sign in");
      await waitFor(() => expect(verified).toHaveLength(1));
      expect(verified[0]).toMatchObject({ flow: "flow-2" });
    } finally {
      vi.useRealTimers();
    }
  });

  it("takes the whole card to say whose account has the address, and offers no other", async () => {
    garam(() =>
      problem(409, "failed_precondition", "x", {
        reason: "account_elsewhere",
        accounts: ["google", "apple"],
      }),
    );
    const user = userEvent.setup();
    render(
      <AuthCard>
        <AuthTitle>Sign in to garam</AuthTitle>
        <EmailCodeForm next={NEXT} providers={["email"]} locale="en" />
      </AuthCard>,
    );
    await reachCode(user);
    await press(user, "Change password and sign in");

    expect(
      await screen.findByText(
        "It was made with Google or Apple. Sign in to it to add a password.",
      ),
    ).toHaveFocus();
    expect(
      screen.getAllByRole("heading").map((title) => title.textContent),
    ).toEqual(["You already have an account"]);
    expect(
      screen.getAllByRole("button").map((button) => button.textContent),
    ).toEqual(["Sign in with Apple", "Sign in with Google"]);
    expect(navigate).not.toHaveBeenCalled();
  });

  it("says why an address just added resets no password", async () => {
    garam(() =>
      problem(403, "permission_denied", "x", { reason: "way_added_recently" }),
    );
    const user = userEvent.setup();
    resetting();
    await reachCode(user);
    await press(user, "Change password and sign in");

    expect(
      await screen.findByText(
        "This email can reset the password seven days after it was added. Sign in with your username and password.",
      ),
    ).toBeInTheDocument();
  });
});

describe("the form before its script runs", () => {
  it("is a POST with its button off, so nothing typed is in an address", () => {
    const page = document.createElement("div");
    page.innerHTML = renderToString(
      <EmailCodeForm next={NEXT} providers={["email"]} locale="en" />,
    );

    const form = page.querySelector("form");
    expect(form).toHaveAttribute("method", "post");
    expect(form).not.toHaveAttribute("action");
    expect(page.querySelector('button[type="submit"]')).toBeDisabled();
  });
});

describe("the ways in, where garam mails codes", () => {
  it("offers a forgotten password's form only there, and the way back", async () => {
    const user = userEvent.setup();
    const { rerender } = render(<PasswordWayIn providers={[]} locale="en" />);
    expect(screen.getByLabelText("Email or username")).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Forgot your password?" }),
    ).toBeNull();

    rerender(<PasswordWayIn providers={["email"]} locale="en" />);
    await press(user, "Forgot your password?");
    expect(screen.getByLabelText("Email")).toHaveFocus();
    await press(user, "Back to sign in");
    expect(screen.getByLabelText("Email or username")).toHaveFocus();
  });
});
