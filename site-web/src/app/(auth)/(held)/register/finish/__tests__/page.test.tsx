import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import FinishPage from "@/app/(auth)/(held)/register/finish/page";
import { navigate } from "@/lib/navigate";
import { API_URL, alice } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { requestHeaders, server } from "@/testing/setup";

const { refresh } = vi.hoisted(() => ({ refresh: vi.fn() }));
vi.mock("next/navigation", () => ({
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  useRouter: () => ({ refresh }),
}));
vi.mock("@/lib/navigate", () => ({ navigate: vi.fn() }));

const NEXT = "/console/invitations/tok-1";

/** What making the account was asked with. */
const made: unknown[] = [];

function held(over: Record<string, unknown> = {}, answer?: () => Response) {
  server.use(
    http.get(`${API_URL}/v1/auth/held`, () =>
      HttpResponse.json({
        kind: "apple",
        nickname: "Sam",
        add: false,
        accounts: [],
        next: NEXT,
        expiresAt: "2026-12-28T00:10:00Z",
        ...over,
      }),
    ),
    http.post(`${API_URL}/v1/auth/held/account`, async ({ request }) => {
      made.push(await request.json());
      return (
        answer?.() ??
        HttpResponse.json(
          { user: alice, next: NEXT },
          {
            status: 201,
            headers: { "set-cookie": "garam_session=s; Path=/; HttpOnly" },
          },
        )
      );
    }),
  );
}

const open = async () => render(await FinishPage());

describe("the page a first sign-in at a provider ends on", () => {
  beforeEach(() => {
    made.length = 0;
    refresh.mockClear();
    vi.mocked(navigate).mockClear();
  });

  it("makes the account by one press, once the age is said", async () => {
    held();
    const user = userEvent.setup();
    await open();
    expect(screen.getByRole("heading")).toHaveTextContent("Create account");
    expect(screen.getByText("Account: Sam")).toBeInTheDocument();
    // The terms are said under the button, not asked for in a box.
    expect(screen.getAllByRole("checkbox")).toHaveLength(1);
    expect(screen.getByText(/By creating an account/u)).toHaveTextContent(
      "By creating an account, you agree to the Terms of Service. Please also read the Privacy Policy.",
    );
    expect(screen.getByRole("link", { name: "Sign in" })).toHaveAttribute(
      "href",
      `/login?${new URLSearchParams({ next: NEXT })}`,
    );

    await user.click(screen.getByRole("button", { name: "Create account" }));
    const age = screen.getByRole("checkbox", { name: "I am 14 or older" });
    expect(age).toHaveFocus();
    expect(age).toBeInvalid();
    expect(made).toEqual([]);

    await user.click(age);
    await user.click(screen.getByRole("button", { name: "Create account" }));

    await waitFor(() => expect(navigate).toHaveBeenCalledWith(NEXT));
    expect(made).toEqual([{ ageConfirmed: true, separate: false }]);
  });

  it("tells of the account there is first, and leads to it and back to the question", async () => {
    held({ accounts: ["google"] });
    const user = userEvent.setup();
    await open();

    expect(screen.getByRole("heading")).toHaveTextContent(
      "An account already uses this email",
    );
    expect(
      screen.getByText(
        "It was made with Google. Sign in to it to use Apple as well.",
      ),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Sign in and connect" }),
    ).toHaveAttribute(
      "href",
      `/login?${new URLSearchParams({ next: "/sign-in-methods?add=apple", again: "1" })}`,
    );

    await user.click(screen.getByRole("checkbox"));
    await user.click(
      screen.getByRole("button", { name: "Create a new account" }),
    );
    await waitFor(() =>
      expect(made).toEqual([{ ageConfirmed: true, separate: true }]),
    );
  });

  it("names a kind of account it does not know in general terms", async () => {
    held({ accounts: ["passkey"] });
    await open();

    expect(
      screen.getByText(
        "It was made with another way. Sign in to it to use Apple as well.",
      ),
    ).toBeInTheDocument();
  });

  it("reads the page again where an account got the address meanwhile", async () => {
    held({}, () =>
      problem(409, "failed_precondition", "x", {
        reason: "account_elsewhere",
        accounts: ["google"],
      }),
    );
    const user = userEvent.setup();
    await open();
    await user.click(screen.getByRole("checkbox"));
    await user.click(screen.getByRole("button", { name: "Create account" }));

    await waitFor(() => expect(refresh).toHaveBeenCalled());
    expect(navigate).not.toHaveBeenCalled();
  });

  it("says at the ways in that a sign-in lapsed, before a press and after", async () => {
    server.use(
      http.get(`${API_URL}/v1/auth/held`, () => problem(404, "not_found", "x")),
    );
    await expect(open()).rejects.toThrow(
      "NEXT_REDIRECT:/login?error=oauth_failed",
    );

    held({}, () => problem(404, "not_found", "x"));
    const user = userEvent.setup();
    await open();
    await user.click(screen.getByRole("checkbox"));
    await user.click(screen.getByRole("button", { name: "Create account" }));
    await waitFor(() =>
      expect(navigate).toHaveBeenCalledWith("/login?error=oauth_failed"),
    );
  });

  it("makes no account of one proven for an account there is", async () => {
    held({ add: true, next: "/sign-in-methods?add=apple" });

    await expect(open()).rejects.toThrow(
      "NEXT_REDIRECT:/sign-in-methods?add=apple",
    );
  });

  it("lands on the console where garam names a place off the site", async () => {
    held({ add: true, next: "https://elsewhere.example" });

    await expect(open()).rejects.toThrow("NEXT_REDIRECT:/console");
  });

  it("is worded in Korean for a browser that asks for Korean", async () => {
    requestHeaders.set("accept-language", "ko-KR");
    held({ accounts: ["google", "apple"], kind: "apple" });
    await open();

    expect(
      screen.getByText(
        "Google, Apple로 만들었습니다. 로그인하면 Apple도 함께 쓸 수 있습니다.",
      ),
    ).toBeInTheDocument();
    expect(screen.getByText(/새 계정을 만들면/u)).toHaveTextContent(
      "새 계정을 만들면 이용약관에 동의하게 됩니다. 개인정보 처리방침도 확인해 주세요.",
    );
  });
});
