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
        title="Create an account"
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
    ["Continue with Apple", "apple"],
    ["Continue with Google", "google"],
  ])("sends %s with the boxes unchecked", async (name, provider) => {
    const user = userEvent.setup();
    options(["apple", "google"]);

    await user.click(screen.getByRole("button", { name }));

    expect(sent).toEqual([
      {
        to: `/api/v1/auth/login/${provider}`,
        next: "/console/invitations/tok-1",
      },
    ]);
  });

  it("says the age with a provider's sign-in once both boxes are checked", async () => {
    const user = userEvent.setup();
    options(["google"]);

    await user.click(
      screen.getByRole("checkbox", { name: "I am 14 or older" }),
    );
    await user.click(
      screen.getByRole("checkbox", {
        name: "I agree to the Terms of Service",
      }),
    );
    await user.click(
      screen.getByRole("button", { name: "Continue with Google" }),
    );

    expect(sent[0]).toMatchObject({ ageConfirmed: "true" });
  });

  it.each(["I am 14 or older", "I agree to the Terms of Service"])(
    "says no age while only %s is checked",
    async (box) => {
      const user = userEvent.setup();
      options(["google"]);

      await user.click(screen.getByRole("checkbox", { name: box }));
      await user.click(
        screen.getByRole("button", { name: "Continue with Google" }),
      );

      expect(sent).toEqual([
        {
          to: "/api/v1/auth/login/google",
          next: "/console/invitations/tok-1",
        },
      ]);
    },
  );

  it("puts Apple above Google, and Apple only where it is registered", () => {
    const page = options(["google", "apple"]);
    expect(
      screen
        .getAllByRole("button", { name: /^Continue with/u })
        .map((button) => button.textContent),
    ).toEqual(["Continue with Apple", "Continue with Google"]);
    page.unmount();

    options(["google"]);
    expect(screen.queryByRole("button", { name: /Apple/u })).toBeNull();
  });

  it("draws no divider where no provider is registered", () => {
    options(["email"]);

    expect(screen.queryByText("or")).toBeNull();
    expect(screen.getByLabelText("Email")).toBeInTheDocument();
  });

  it("registers with a username only once both boxes are checked", async () => {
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
    const age = screen.getByRole("checkbox", { name: "만 14세 이상입니다" });
    const terms = screen.getByRole("checkbox", {
      name: "이용약관에 동의합니다",
    });

    await user.click(screen.getByRole("button", { name: "계정 만들기" }));

    expect(age).toHaveFocus();
    expect(age).toHaveAccessibleDescription(
      "만 14세 이상인지 확인해야 계정을 만들 수 있습니다.",
    );
    expect(terms).toHaveAccessibleDescription(
      "이용약관에 동의해야 계정을 만들 수 있습니다.",
    );
    await user.click(age);
    await user.click(screen.getByRole("button", { name: "계정 만들기" }));
    expect(terms).toHaveFocus();
    expect(bodies).toEqual([]);
    // What was typed stays for the next press.
    expect(screen.getByLabelText("비밀번호")).toHaveValue(password);

    await user.click(terms);
    await user.click(screen.getByRole("button", { name: "계정 만들기" }));

    await screen.findByRole("alert");
    expect(bodies).toEqual([
      { username: "alice", password, ageConfirmed: true },
    ]);
  });

  it.each([
    ["en", "I agree to the Terms of Service", "Terms of Service", "/terms"],
    ["ko", "이용약관에 동의합니다", "이용약관", "/terms/ko"],
  ] as const)(
    "links the terms beside their box in %s, and asks no agreement to privacy",
    (locale, box, link, href) => {
      options(["google"], locale);

      expect(screen.getByRole("checkbox", { name: box })).toBeInTheDocument();
      expect(screen.getAllByRole("checkbox")).toHaveLength(2);
      expect(screen.getByRole("link", { name: link })).toHaveAttribute(
        "href",
        href,
      );
      // Read in another tab, so what was typed stays.
      expect(screen.getByRole("link", { name: link })).toHaveAttribute(
        "target",
        "_blank",
      );
      expect(
        screen.queryByRole("link", { name: /Privacy|개인정보/u }),
      ).toBeNull();
    },
  );
});
