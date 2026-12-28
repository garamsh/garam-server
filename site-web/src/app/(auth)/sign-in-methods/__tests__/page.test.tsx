import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import SignInMethodsPage from "@/app/(auth)/sign-in-methods/page";
import { navigate } from "@/lib/navigate";
import { enter } from "@/testing/enter";
import { API_URL, alice, signedOut } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { requestHeaders, server } from "@/testing/setup";

const { router } = vi.hoisted(() => ({
  router: { refresh: vi.fn(), replace: vi.fn() },
}));
vi.mock("next/navigation", () => ({
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  useRouter: () => router,
}));
vi.mock("@/lib/navigate", () => ({ navigate: vi.fn() }));

const MINUTE = 60_000;
const ADDRESS = "ada@example.com";
const PASSWORD = "correct-horse-battery-staple";

/** What garam was asked to change, and what it answers next. */
const changed: { method: string; path: string; body: unknown }[] = [];
let answer: () => Response;

type Given = {
  ways?: string[];
  current?: string;
  providers?: string[];
  hasPassword?: boolean;
  address?: string;
  /** Minutes since the person signed in. */
  age?: number;
  held?: Record<string, unknown>;
  /** Who the browser is signed in as. */
  user?: { grn: string; nickname: string };
};

const bob = { grn: "grn:root/iam/user/bob", nickname: "Bob" };

function garam({
  ways = ["google", "email"],
  current = ways[0],
  providers = ["google", "apple", "email"],
  hasPassword = true,
  address,
  age = 1,
  held,
  user = alice,
}: Given = {}) {
  const get = (path: string, body: object) =>
    http.get(`${API_URL}/v1${path}`, () => HttpResponse.json(body));
  const change = async ({ request }: { request: Request }) => {
    const text = await request.text();
    changed.push({
      method: request.method,
      path: new URL(request.url).pathname,
      body: text === "" ? null : JSON.parse(text),
    });
    return answer();
  };
  server.use(
    get("/me", { ...user, hasPassword }),
    get("/auth/providers", providers),
    get("/me/sign-ins", {
      ways: ways.map((kind) => ({
        kind,
        addedAt: "2026-01-02T03:04:05Z",
        current: kind === current,
      })),
      ...(address === undefined ? {} : { address }),
    }),
    get("/me/sessions", [
      {
        id: "s",
        createdAt: new Date(Date.now() - age * MINUTE).toISOString(),
        current: true,
      },
    ]),
    http.get(`${API_URL}/v1/auth/held`, () =>
      held === undefined
        ? problem(404, "not_found", "x")
        : HttpResponse.json({
            kind: "google",
            nickname: "Ada Lovelace",
            add: true,
            accounts: [],
            next: "/sign-in-methods?add=google",
            expiresAt: "2026-12-28T00:10:00Z",
            ...held,
          }),
    ),
    http.post(`${API_URL}/v1/me/sign-ins`, change),
    http.delete(`${API_URL}/v1/me/sign-ins/:kind`, change),
    http.post(`${API_URL}/v1/auth/email/code`, () =>
      HttpResponse.json(
        { flow: "flow-1", expiresAt: "2026-12-28T00:10:00Z" },
        { status: 202 },
      ),
    ),
  );
}

const open = async (params: Record<string, string> = {}) =>
  render(await SignInMethodsPage({ searchParams: Promise.resolve(params) }));

const refused = (status: number, reason: string) => () =>
  problem(status, "failed_precondition", "x", { reason });
const title = () => screen.getByRole("heading", { level: 1 });
const button = (name: string) => screen.getByRole("button", { name });
const again = (query: string) =>
  `/login?${new URLSearchParams({ next: `/sign-in-methods${query}`, again: "1" })}`;

describe("the page of the ways to sign in", () => {
  beforeEach(() => {
    changed.length = 0;
    answer = () => new HttpResponse(null, { status: 204 });
    vi.mocked(navigate).mockClear();
    router.refresh.mockClear();
    router.replace.mockClear();
  });

  it("lists what the account has and what garam has turned on, and no more", async () => {
    garam({
      ways: ["google", "username", "passkey"],
      current: "username",
      providers: ["email"],
    });
    await open();

    expect(title()).toHaveTextContent("Sign-in methods");
    expect(screen.getByText("Account: Alice")).toBeInTheDocument();
    expect(
      screen.getAllByRole("listitem").map((row) => row.textContent),
    ).toEqual([
      // Turned off, it stays where the account has it.
      "GoogleDisconnect",
      "EmailConnect",
      "UsernameDisconnect",
      // Not known to this release, it is named and left alone.
      "Another way",
    ]);
    expect(
      screen.getByRole("link", { name: "Back to my account" }),
    ).toHaveAttribute("href", "/console/account");
  });

  it("takes the only way off no account", async () => {
    garam({ ways: ["google"] });
    await open({ remove: "google" });

    expect(screen.queryByRole("button", { name: /Disconnect/u })).toBeNull();
    expect(
      screen.getByText("The only method cannot be disconnected."),
    ).toBeInTheDocument();
  });

  it("starts at a provider from its own form, and signs in again first where it was long ago", async () => {
    garam();
    const first = await open();
    const form = button("Connect Apple").closest("form")!;
    expect(form).toHaveAttribute("method", "post");
    expect(form).toHaveAttribute("action", "/api/v1/auth/login/apple");
    expect(new FormData(form).get("next")).toBe("/sign-in-methods?add=apple");
    expect(new FormData(form).get("add")).toBe("true");
    // The browser itself posts it, so nothing here holds it back.
    const submitted = new SubmitEvent("submit", {
      bubbles: true,
      cancelable: true,
    });
    let posted = false;
    window.addEventListener(
      "submit",
      (event) => {
        posted = !event.defaultPrevented;
        event.preventDefault();
      },
      { once: true },
    );
    act(() => void form.dispatchEvent(submitted));
    expect(posted).toBe(true);
    first.unmount();

    garam({ age: 11 });
    const user = userEvent.setup();
    await open();
    await user.click(button("Connect Apple"));
    expect(navigate).toHaveBeenLastCalledWith(again(""));
  });

  it.each([
    ["Disconnect Email", "?remove=email", ["google", "email"]],
    ["Connect Email", "?add=email", ["google", "apple"]],
  ])(
    "signs in again before %s where it was long ago",
    async (name, query, ways) => {
      garam({ age: 11, ways });
      const user = userEvent.setup();
      await open();

      await user.click(button(name));

      expect(navigate).toHaveBeenCalledWith(again(query));
    },
  );

  it("asks before it adds what was proven, and adds it on the press alone", async () => {
    garam({ ways: ["email"], held: {} });
    answer = () => HttpResponse.json({}, { status: 201 });
    const user = userEvent.setup();
    await open({ add: "google" });

    expect(title()).toHaveTextContent(
      "Connect Google sign-in to the account Alice?",
    );
    expect(
      screen.getByText(
        "This is the Google account of Ada Lovelace. You can sign in with Google from now on.",
      ),
    ).toHaveClass("wrap-anywhere");
    expect(changed).toEqual([]);

    await user.click(button("Connect"));

    expect(await screen.findByRole("status")).toHaveTextContent(
      "Google sign-in was connected.",
    );
    expect(changed).toEqual([
      { method: "POST", path: "/v1/me/sign-ins", body: { held: true } },
    ]);
    // The list is read again, at an address that asks nothing.
    expect(router.replace).toHaveBeenCalledWith("/sign-in-methods");
    expect(router.refresh).toHaveBeenCalled();
    expect(navigate).not.toHaveBeenCalled();
  });

  it.each([
    ["the held sign-in", ["email"], "add", "google", "Connect"],
    ["taking one off", ["google", "email"], "remove", "email", "Disconnect"],
  ])(
    "changes no other account than the one it shows, and then shows that: %s",
    async (_, ways, param, kind, press) => {
      const given = { ways, held: {}, current: "other" };
      garam(given);
      const user = userEvent.setup();
      const page = await open({ [param]: kind });
      // Another tab signs in to another account.
      garam({ ...given, user: bob });
      await user.click(button(press));

      await waitFor(() => expect(router.refresh).toHaveBeenCalled());
      expect(changed).toEqual([]);

      page.rerender(
        await SignInMethodsPage({
          searchParams: Promise.resolve(
            param === "add" ? { add: kind } : { remove: "" },
          ),
        }),
      );
      expect(page.container).toHaveTextContent("Bob");
      expect(page.container).not.toHaveTextContent("Alice");
    },
  );

  it("adds an address to no other account than the one it shows", async () => {
    garam({ ways: ["google"] });
    const user = userEvent.setup();
    await open({ add: "email" });
    await enter(user, screen.getByLabelText("Email"), ADDRESS);
    await user.click(button("Send code"));
    await enter(user, await screen.findByLabelText("Code"), "12345678");
    garam({ ways: ["google"], user: bob });
    await user.click(button("Connect an email"));

    await waitFor(() => expect(router.refresh).toHaveBeenCalled());
    expect(changed).toEqual([]);
  });

  it.each([
    ["another provider's", { kind: "apple" }],
    ["another person's", { expiresAt: "2026-12-28T00:11:00Z" }],
  ])("adds nothing where %s sign-in is held by then", async (_, held) => {
    garam({ ways: ["email"], held: {} });
    const user = userEvent.setup();
    await open({ add: "google" });
    garam({ ways: ["email"], held });
    await user.click(button("Connect"));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "The provider did not complete the sign-in.",
    );
    expect(changed).toEqual([]);
  });

  it("asks for the account of the same email where garam refuses this one", async () => {
    garam({ ways: ["email"], held: { add: false, next: "/console/inbox" } });
    answer = () => problem(404, "not_found", "x");
    const user = userEvent.setup();
    await open({ add: "google" });
    await user.click(button("Connect"));

    expect(
      await screen.findByText(
        "Sign in to the account made with the same email.",
      ),
    ).toBeInTheDocument();
    expect(title()).toHaveTextContent(
      "This cannot be connected to this account",
    );
    await user.click(button("Sign in again"));
    expect(navigate).toHaveBeenCalledWith(again("?add=google"));
  });

  it("measures the time left without the browser's clock", async () => {
    garam();
    const user = userEvent.setup();
    await open();
    const now = vi.spyOn(Date, "now").mockReturnValue(Date.now() + 60 * MINUTE);
    const elapsed = vi.spyOn(performance, "now");
    try {
      await user.click(button("Disconnect Email"));
      expect(title()).toHaveTextContent("Disconnect Email sign-in?");
      await user.click(button("Cancel"));

      elapsed.mockReturnValue(performance.now() + 9.5 * MINUTE);
      await user.click(button("Disconnect Email"));
      expect(navigate).toHaveBeenCalledWith(again("?remove=email"));
    } finally {
      now.mockRestore();
      elapsed.mockRestore();
    }
  });

  it("goes on to where a first sign-in was going, added or not", async () => {
    const next = "/api/oauth/authorize?client_id=console";
    garam({ ways: ["email"], held: { add: false, next } });
    answer = () => HttpResponse.json({}, { status: 201 });
    const user = userEvent.setup();
    const page = await open({ add: "google" });
    await user.click(button("Connect"));
    await waitFor(() => expect(navigate).toHaveBeenCalledWith(next));
    page.unmount();

    vi.mocked(navigate).mockClear();
    await open({ add: "google" });
    await user.click(button("Cancel"));
    expect(navigate).toHaveBeenCalledWith(next);
    expect(changed).toHaveLength(1);
  });

  it.each([
    ["nothing is held", undefined],
    ["another kind is held", { kind: "apple" }],
  ])("says the sign-in did not finish where %s", async (_, held) => {
    garam({ ways: ["email"], held });
    await open({ add: "google" });

    expect(title()).toHaveTextContent("Sign-in methods");
    expect(screen.getByRole("alert")).toHaveTextContent(
      "The provider did not complete the sign-in. Try again, or use another way in.",
    );
  });

  it("says why a provider sent the person back, and nothing for a way just added", async () => {
    garam();
    const page = await open({ error: "oauth_cancelled" });
    expect(screen.getByRole("status")).toHaveTextContent(
      "Sign-in was cancelled at the provider.",
    );
    page.unmount();

    await open({ add: "google" });
    expect(screen.queryByRole("alert")).toBeNull();
    expect(title()).toHaveTextContent("Sign-in methods");
  });

  it.each([
    [
      refused(409, "way_elsewhere"),
      "This cannot be connected",
      "Another account uses this Google account. Accounts cannot be merged.",
    ],
    [
      () => problem(404, "not_found", "x"),
      "Sign-in methods",
      "The provider did not complete the sign-in. Try again, or use another way in.",
    ],
  ])("tells a refused addition apart: %#", async (refusal, heading, text) => {
    garam({ ways: ["email"], held: {} });
    answer = refusal;
    const user = userEvent.setup();
    await open({ add: "google" });
    await user.click(button("Connect"));

    expect(await screen.findByText(text)).toBeInTheDocument();
    expect(title()).toHaveTextContent(heading);
  });

  it.each([
    [{}, ""],
    [{ add: false, next: "/console/inbox" }, "?add=google"],
  ])(
    "signs in again where garam asks for it, and returns only to a proof still good: %#",
    async (held, query) => {
      garam({ ways: ["email"], held });
      answer = refused(403, "sign_in_again");
      const user = userEvent.setup();
      await open({ add: "google" });
      await user.click(button("Connect"));

      await waitFor(() => expect(navigate).toHaveBeenCalledWith(again(query)));
    },
  );

  it("adds an address by its code, with a password where the account has none", async () => {
    garam({ ways: ["google"], hasPassword: false, address: ADDRESS });
    const user = userEvent.setup();
    await open();
    await user.click(button("Connect Email"));

    const email = screen.getByLabelText("Email");
    expect(email).toHaveFocus();
    expect(email).toHaveValue(ADDRESS);
    await user.click(button("Send code"));
    const code = await screen.findByLabelText("Code");
    await waitFor(() => expect(code).toHaveFocus());
    expect(title()).toHaveTextContent("Check your email");
    await enter(user, code, "1234 5678");
    await enter(user, screen.getByLabelText("New password"), PASSWORD);

    answer = refused(401, "code_rejected");
    await user.click(button("Connect an email"));
    await waitFor(() => expect(code).toBeInvalid());

    answer = () => HttpResponse.json({}, { status: 201 });
    await user.click(button("Connect an email"));
    expect(await screen.findByRole("status")).toHaveTextContent(
      "Email sign-in was connected.",
    );
    expect(changed.at(-1)).toEqual({
      method: "POST",
      path: "/v1/me/sign-ins",
      body: {
        email: {
          email: ADDRESS,
          flow: "flow-1",
          code: "12345678",
          password: PASSWORD,
        },
      },
    });
  });

  it("asks for no password where the account has one, and tells an address of another account", async () => {
    garam({ ways: ["username"], hasPassword: true });
    answer = refused(409, "way_elsewhere");
    const user = userEvent.setup();
    await open({ add: "email" });
    await enter(user, screen.getByLabelText("Email"), ADDRESS);
    await user.click(button("Send code"));
    const code = await screen.findByLabelText("Code");
    expect(screen.queryByLabelText("New password")).toBeNull();
    await enter(user, code, "12345678");
    await user.click(button("Connect an email"));

    expect(
      await screen.findByText(
        "Another account uses this email. Accounts cannot be merged.",
      ),
    ).toBeInTheDocument();
    expect(changed[0]!.body).toEqual({
      email: { email: ADDRESS, flow: "flow-1", code: "12345678" },
    });
    await user.click(button("Back to sign-in methods"));
    expect(title()).toHaveTextContent("Sign-in methods");
  });

  it("takes a way off once asked, saying what ends", async () => {
    garam();
    const user = userEvent.setup();
    await open();
    await user.click(button("Disconnect Email"));
    expect(title()).toHaveTextContent("Disconnect Email sign-in?");
    expect(
      screen.getByText(
        "Devices signed in with email are signed out, and the password is deleted.",
      ),
    ).toBeInTheDocument();
    await user.click(button("Cancel"));
    expect(changed).toEqual([]);

    await user.click(button("Disconnect Email"));
    await user.click(button("Disconnect"));
    expect(await screen.findByRole("status")).toHaveTextContent(
      "Email sign-in was disconnected.",
    );
    expect(changed).toEqual([
      { method: "DELETE", path: "/v1/me/sign-ins/email", body: null },
    ]);
  });

  it.each([
    [["google", "email", "username"], "email", "with email are signed out."],
    [["google", "username"], "username", "and the password is deleted."],
    [["google", "email"], "google", "with Google are signed out."],
  ])(
    "says the password goes only with the last way that uses it: %#",
    async (ways, kind, text) => {
      garam({ ways, current: "other" });
      await open({ remove: kind });

      expect(screen.getByText(/^Devices signed in/u).textContent).toContain(
        text,
      );
    },
  );

  it.each(["before a press", "by garam"])(
    "tells who signed in by the way itself to sign in another way: %s",
    async (when) => {
      const known = when === "before a press";
      garam({ current: known ? "google" : "other" });
      answer = refused(403, "sign_in_other_way");
      const user = userEvent.setup();
      await open();
      await user.click(button("Disconnect Google"));
      if (!known) await user.click(button("Disconnect"));

      expect(
        await screen.findByText(
          "You are signed in with Google. Sign in another way first to disconnect it.",
        ),
      ).toBeInTheDocument();
      expect(changed).toHaveLength(known ? 0 : 1);
      await user.click(button("Sign in again"));
      expect(navigate).toHaveBeenCalledWith(again("?remove=google"));
    },
  );

  it("says how long a new way waits to take others off, with one way on", async () => {
    garam({ current: "email" });
    answer = refused(403, "way_added_recently");
    const user = userEvent.setup();
    await open({ remove: "google" });
    await user.click(button("Disconnect"));

    expect(
      await screen.findByText(
        "A method can disconnect others seven days after it was connected.",
      ),
    ).toBeInTheDocument();
    expect(screen.getAllByRole("button")).toHaveLength(1);
    await user.click(button("Confirm"));
    expect(within(screen.getByRole("list")).getByText("Google")).toBeVisible();
  });

  it("reads the list again where the way went or became the last meanwhile", async () => {
    garam({ current: "email" });
    answer = refused(409, "last_way");
    const user = userEvent.setup();
    await open({ remove: "google" });
    await user.click(button("Disconnect"));

    await waitFor(() => expect(router.refresh).toHaveBeenCalled());
    expect(title()).toHaveTextContent("Sign-in methods");
  });

  it("sends somebody signed out to sign in and back, keeping what it knows of the address", async () => {
    server.use(...signedOut());

    await expect(open({ add: "google" })).rejects.toThrow(
      `NEXT_REDIRECT:/login?${new URLSearchParams({ next: "/sign-in-methods?add=google" })}`,
    );
    await expect(open({ add: "x&again=1" })).rejects.toThrow(
      `NEXT_REDIRECT:/login?${new URLSearchParams({ next: "/sign-in-methods" })}`,
    );
  });

  it("says the API is unreachable instead of failing", async () => {
    server.use(http.get(`${API_URL}/v1/me`, () => HttpResponse.error()));
    await open();

    expect(title()).toHaveTextContent("Cannot reach the API");
  });

  it("is worded in Korean for a browser that asks for Korean", async () => {
    requestHeaders.set("accept-language", "ko-KR");
    garam({ ways: ["email"], held: { nickname: undefined } });
    const page = await open({ add: "google" });
    expect(title()).toHaveTextContent(
      "Alice 계정에 Google 로그인을 연결할까요?",
    );
    expect(
      screen.getByText("다음부터 Google로도 로그인할 수 있습니다."),
    ).toBeInTheDocument();
    page.unmount();

    garam({ ways: ["google", "username"], current: "google" });
    await open({ remove: "username" });
    expect(
      screen.getByText(
        "사용자 이름으로 로그인한 기기는 로그아웃되고, 비밀번호도 지워집니다.",
      ),
    ).toBeInTheDocument();
  });

  it("stops where the browser is signed in as another than the screen that led here", async () => {
    garam({ user: bob });
    await open({ remove: "google", shown: alice.grn, account: alice.grn });

    expect(title()).toHaveTextContent(
      "This browser is signed in to a different account",
    );
    expect(screen.getByText("Account: Bob")).toBeInTheDocument();
    expect(screen.queryByRole("button")).toBeNull();
    expect(
      screen.getByRole("link", { name: "Back to my account" }),
    ).toHaveAttribute(
      "href",
      `/console/account?${new URLSearchParams({ account: alice.grn })}`,
    );
  });

  it("names the account it disconnects from, and keeps the accounts named", async () => {
    const kept = { shown: alice.grn, account: alice.grn };
    garam();
    await open({ remove: "email", ...kept });

    expect(screen.getByText(`Account: ${alice.nickname}`)).toBeInTheDocument();
    await userEvent.setup().click(button("Disconnect"));

    await waitFor(() =>
      expect(router.replace).toHaveBeenCalledWith(
        `/sign-in-methods?${new URLSearchParams(kept)}`,
      ),
    );
    expect(
      await screen.findByRole("link", { name: "Back to my account" }),
    ).toHaveAttribute(
      "href",
      `/console/account?${new URLSearchParams({ account: alice.grn })}`,
    );
  });

  it("keeps the accounts named through signing in", async () => {
    server.use(...signedOut());
    const params = {
      add: "google",
      shown: alice.grn,
      account: alice.grn,
    };

    await expect(open({ ...params, other: "x" })).rejects.toThrow(
      `NEXT_REDIRECT:/login?${new URLSearchParams({
        next: `/sign-in-methods?${new URLSearchParams(params)}`,
      })}`,
    );
  });
});
