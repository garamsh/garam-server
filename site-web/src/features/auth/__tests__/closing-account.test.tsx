import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ClosingAccount } from "@/features/auth/components/closing-account";
import { signOutOfClosing } from "@/features/auth/actions";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { requestHeaders, server } from "@/testing/setup";

const navigate = vi.hoisted(() => vi.fn());
vi.mock("@/lib/navigate", () => ({ navigate }));
vi.mock("next/navigation", () => ({
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
}));

const DUE = "2027-01-02T12:00:00Z";
const NEXT = "/api/oauth/authorize?client_id=console&state=s";

function show(heldBy: string[] = [], locale: "en" | "ko" = "en") {
  render(
    <ClosingAccount
      nickname="Ada"
      dueAt={DUE}
      heldBy={heldBy}
      next={NEXT}
      locale={locale}
    />,
  );
}

describe("ClosingAccount", () => {
  beforeEach(() => navigate.mockClear());

  it("keeps the account and goes on to where the sign-in was going", async () => {
    let kept = 0;
    server.use(
      http.delete(`${API_URL}/v1/me/deletion`, () => {
        kept += 1;
        return new HttpResponse(null, { status: 204 });
      }),
    );
    show();
    expect(
      screen.getByRole("heading", {
        name: "This account will be erased on January 2, 2027.",
      }),
    ).toBeInTheDocument();
    expect(screen.getByText("Account: Ada")).toBeInTheDocument();
    expect(kept).toBe(0);

    await userEvent.click(screen.getByRole("button", { name: "Keep account" }));

    await vi.waitFor(() => expect(navigate).toHaveBeenCalledWith(NEXT));
    expect(kept).toBe(1);
  });

  it("says the date in Korean", () => {
    show([], "ko");

    expect(
      screen.getByRole("heading", {
        name: "이 계정은 2027년 1월 2일에 삭제됩니다.",
      }),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "계정 유지" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "로그아웃" })).toBeEnabled();
  });

  it("names the organizations that hold it up, with the same two buttons", () => {
    show(["Acme", "Beta"]);

    expect(
      screen.getByRole("heading", { name: "Not erased yet because of:" }),
    ).toBeInTheDocument();
    expect(
      screen.getAllByRole("listitem").map((item) => item.textContent),
    ).toEqual(["Acme", "Beta"]);
    expect(
      screen.getByText(
        "Keep the account, hand these over or delete them, then ask again.",
      ),
    ).toBeInTheDocument();
    expect(
      screen.getAllByRole("button").map((button) => button.textContent),
    ).toEqual(["Keep account", "Sign out"]);
  });

  it("offers no way to keep an account whose erasing has begun", async () => {
    server.use(
      http.delete(`${API_URL}/v1/me/deletion`, () =>
        problem(409, "conflict", "erasing", { reason: "account_erasing" }),
      ),
    );
    show();

    await userEvent.click(screen.getByRole("button", { name: "Keep account" }));

    expect(
      await screen.findByRole("heading", {
        name: "This account is being deleted.",
      }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Keep account" })).toBeNull();
    expect(screen.getByRole("button", { name: "Sign out" })).toBeEnabled();
    expect(navigate).not.toHaveBeenCalled();
  });

  it("says a refusal in the page's language and keeps the buttons", async () => {
    requestHeaders.set("accept-language", "ko");
    server.use(
      http.delete(`${API_URL}/v1/me/deletion`, () => HttpResponse.error()),
    );
    show([], "ko");

    await userEvent.click(screen.getByRole("button", { name: "계정 유지" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(/[가-힣]/);
    expect(screen.getByRole("button", { name: "계정 유지" })).toBeEnabled();
  });
});

describe("signOutOfClosing", () => {
  function form(next: string) {
    const data = new FormData();
    data.set("next", next);
    return data;
  }

  it("ends the session and shows the ways in, for the same place", async () => {
    let ended = 0;
    server.use(
      http.post(`${API_URL}/v1/auth/logout`, () => {
        ended += 1;
        return new HttpResponse(null, { status: 204 });
      }),
    );

    await expect(signOutOfClosing(form(NEXT))).rejects.toThrow(
      `NEXT_REDIRECT:/login?${new URLSearchParams({ continue: NEXT })}`,
    );
    expect(ended).toBe(1);
    // Another origin is dropped rather than carried on.
    await expect(
      signOutOfClosing(form("https://evil.example/")),
    ).rejects.toThrow(/NEXT_REDIRECT:\/login$/);
  });
});

describe("signOutOfClosing where the sign-in has a chat", () => {
  const CHAT = "https://chat.garam.test/auth/sign-out?value=v";
  // What the backend was asked, in the order it was.
  let asked: string[];

  function serve(value: () => Response, ended = 204) {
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

  function form(scripted: boolean) {
    const data = new FormData();
    if (scripted) data.set("scripted", "1");
    return data;
  }

  beforeEach(() => {
    asked = [];
    vi.spyOn(console, "error").mockImplementation(() => {});
  });

  it("goes to the chat's origin once the session has ended", async () => {
    serve(() => HttpResponse.json({ address: CHAT }));

    await expect(signOutOfClosing(form(true))).rejects.toThrow(
      `NEXT_REDIRECT:${CHAT}`,
    );
    expect(asked).toEqual(["value", "logout"]);
  });

  it("shows the ways in where the asking fails", async () => {
    serve(() => problem(500, "internal", "boom"));

    await expect(signOutOfClosing(form(true))).rejects.toThrow(
      /NEXT_REDIRECT:\/login$/,
    );
    expect(asked).toEqual(["value", "logout"]);
  });

  it("goes nowhere near the chat where the sign-out failed", async () => {
    serve(() => HttpResponse.json({ address: CHAT }), 500);

    await expect(signOutOfClosing(form(true))).rejects.toThrow("boom");
  });

  it("asks for nothing on a form posted without the page's script", async () => {
    serve(() => HttpResponse.json({ address: CHAT }));

    await expect(signOutOfClosing(form(false))).rejects.toThrow(
      /NEXT_REDIRECT:\/login$/,
    );
    expect(asked).toEqual(["logout"]);
  });

  it("is marked as scripted by the screen once it runs", () => {
    show();

    const button = screen.getByRole("button", { name: "Sign out" });
    expect(button.closest("form")).toContainElement(
      document.querySelector('input[name="scripted"]'),
    );
  });
});
