import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { RegisterOptions } from "@/features/auth";
import type { Locale } from "@/lib/locale";
import { enter } from "@/testing/enter";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

vi.mock("@/lib/navigate", () => ({ navigate: vi.fn() }));

/** What each native form of the page was sent with. */
const sent: Record<string, string>[] = [];

/** The page's options; a native submit is recorded and goes nowhere. */
function options(providers: string[], locale: Locale = "en") {
  return render(
    <div
      onSubmit={(event) => {
        const form = event.target as HTMLFormElement;
        if (!form.action.includes("/api/v1/auth/login/")) return;
        event.preventDefault();
        sent.push({
          to: new URL(form.action).pathname,
          ...(Object.fromEntries(new FormData(form)) as Record<string, string>),
        });
      }}
    >
      <RegisterOptions
        providers={providers}
        next="/console/invitations/tok-1"
        invitationToken={null}
        continueTo={null}
        locale={locale}
      />
    </div>,
  );
}

describe("register options", () => {
  beforeEach(() => {
    sent.length = 0;
  });

  it.each([
    ["Sign in with Apple", "apple"],
    ["Sign in with Google", "google"],
  ])(
    "sends %s only once the age is confirmed, and says so with it",
    async (name, provider) => {
      const user = userEvent.setup();
      options(["apple", "google"]);
      const box = screen.getByRole("checkbox", { name: "I am 14 or older" });
      expect(box).not.toBeChecked();

      await user.click(screen.getByRole("button", { name }));

      expect(sent).toEqual([]);
      expect(box).toHaveFocus();
      expect(box).toBeInvalid();
      expect(box).toHaveAccessibleDescription(
        "Confirm that you are 14 or older to create an account.",
      );

      await user.click(box);
      expect(box).not.toHaveAttribute("aria-invalid");
      await user.click(screen.getByRole("button", { name }));

      expect(sent).toEqual([
        {
          to: `/api/v1/auth/login/${provider}`,
          next: "/console/invitations/tok-1",
          ageConfirmed: "true",
        },
      ]);
    },
  );

  it("registers with a password only once the age is confirmed", async () => {
    const bodies: unknown[] = [];
    server.use(
      http.post(`${API_URL}/v1/auth/password/register`, async ({ request }) => {
        bodies.push(await request.json());
        return problem(409, "already_exists", "user: already exists");
      }),
    );
    const user = userEvent.setup();
    options([], "ko");
    expect(screen.queryByRole("button", { name: /Google|Apple/u })).toBeNull();
    const password = "correct-horse-battery-staple";
    await enter(user, screen.getByLabelText("사용자 이름"), "alice");
    await enter(user, screen.getByLabelText("비밀번호"), password);

    await user.click(screen.getByRole("button", { name: "계정 만들기" }));

    const box = screen.getByRole("checkbox", { name: "만 14세 이상입니다" });
    expect(box).toHaveAccessibleDescription(
      "만 14세 이상인지 확인해야 계정을 만들 수 있습니다.",
    );
    expect(bodies).toEqual([]);
    // What was typed stays for the next press.
    expect(screen.getByLabelText("비밀번호")).toHaveValue(password);

    await user.click(box);
    await user.click(screen.getByRole("button", { name: "계정 만들기" }));

    await screen.findByRole("alert");
    expect(bodies).toEqual([
      { username: "alice", password, ageConfirmed: true },
    ]);
    // A refusal does not take the confirmation back.
    expect(box).toBeChecked();
  });

  it.each([
    [
      "en",
      "By creating an account, you agree to the Terms of Service. Please also see the Privacy Policy.",
      ["Terms of Service", "/terms"],
      ["Privacy Policy", "/privacy"],
    ],
    [
      "ko",
      "계정을 만들면 이용약관에 동의하게 됩니다. 개인정보 처리방침도 확인해 주세요.",
      ["이용약관", "/terms/ko"],
      ["개인정보 처리방침", "/privacy/ko"],
    ],
  ] as const)(
    "says once in %s what making an account agrees to, under every way",
    (locale, line, terms, privacy) => {
      for (const providers of [["google", "email"], ["google"]]) {
        const page = options(providers, locale);

        const said = screen.getByText(
          (_, element) =>
            element?.tagName === "P" && element.textContent === line,
        );
        // After the last control of the last way, not inside one.
        expect(said.closest("form")).toBeNull();
        expect(said.previousElementSibling?.tagName).toBe("FORM");
        for (const [name, href] of [terms, privacy]) {
          expect(screen.getByRole("link", { name })).toHaveAttribute(
            "href",
            href,
          );
        }
        page.unmount();
      }
    },
  );
});
