import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderToString } from "react-dom/server";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { RegisterOptions } from "@/features/auth";
import { navigate } from "@/lib/navigate";
import { enter } from "@/testing/enter";
import { API_URL, alice } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

vi.mock("@/lib/navigate", () => ({ navigate: vi.fn() }));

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

function card(providers = ["google", "email"]) {
  return (
    <RegisterOptions
      title="Create an account"
      providers={providers}
      next={NEXT}
      invitationToken={null}
      continueTo={null}
      locale="en"
    />
  );
}

const address = () => screen.getByLabelText("Email");
const password = () => screen.getByLabelText("Password");
const name = () => screen.getByLabelText("Name");
const title = () => screen.getByRole("heading", { level: 1 });

async function agree(user: User) {
  for (const box of screen.getAllByRole("checkbox")) await user.click(box);
}

/** Fills the first step, asks for a code and types it. */
async function reachCode(user: User, nickname = "Ada") {
  await enter(user, address(), ADDRESS);
  await enter(user, password(), PASSWORD);
  await enter(user, name(), nickname);
  await agree(user);
  await press(user, "Create account");
  const code = await screen.findByLabelText("Code");
  await waitFor(() => expect(code).toHaveFocus());
  await enter(user, code, "1234 5678");
}

describe("making an account with an address", () => {
  beforeEach(() => {
    asked.length = 0;
    verified.length = 0;
    vi.mocked(navigate).mockClear();
  });

  it("takes the password and name first, and sends them only with the code", async () => {
    garam(() => signedIn(201));
    const user = userEvent.setup();
    render(card());
    expect(address()).toHaveAttribute("autocomplete", "email");
    expect(password()).toHaveAttribute("autocomplete", "new-password");

    await reachCode(user);

    expect(asked).toEqual([{ email: ADDRESS }]);
    expect(title()).toHaveTextContent("Check your email");
    expect(screen.getByRole("status")).toHaveTextContent(
      `${ADDRESS}Code sent. Enter it within 10 minutes.`,
    );
    expect(screen.getByLabelText("Code")).toHaveAttribute(
      "autocomplete",
      "one-time-code",
    );
    expect(screen.queryByLabelText("Password")).toBeNull();
    expect(screen.queryByRole("button", { name: /Google/u })).toBeNull();
    // Held in memory alone: in no address, storage, cookie or markup.
    const kept = [
      window.location.href,
      JSON.stringify(window.localStorage),
      JSON.stringify(window.sessionStorage),
      document.cookie,
      document.body.innerHTML,
    ].join();
    expect(kept).not.toContain(PASSWORD);

    await press(user, "Confirm");

    await waitFor(() => expect(navigate).toHaveBeenCalledWith(NEXT));
    expect(verified).toEqual([
      {
        email: ADDRESS,
        flow: "flow-1",
        code: "12345678",
        password: PASSWORD,
        nickname: "Ada",
        ageConfirmed: true,
      },
    ]);
  });

  it("refuses all it can tell at once, asking for no code", async () => {
    garam(() => signedIn(201));
    const user = userEvent.setup();
    render(card());
    await enter(user, address(), "ada");

    await press(user, "Create account");

    expect(address()).toHaveFocus();
    expect(address()).toHaveAccessibleDescription(
      "Enter an email address, such as name@example.com.",
    );
    expect(password()).toBeInvalid();
    expect(name()).toBeInvalid();
    for (const box of screen.getAllByRole("checkbox")) {
      expect(box).toBeInvalid();
    }
    expect(address()).toHaveValue("ada");
    expect(asked).toEqual([]);
  });

  it("asks for no code until both boxes are checked", async () => {
    garam(() => signedIn(201));
    const user = userEvent.setup();
    render(card());
    await enter(user, address(), ADDRESS);
    await enter(user, password(), PASSWORD);
    await enter(user, name(), "Ada");
    const [age, terms] = screen.getAllByRole("checkbox");

    await press(user, "Create account");
    expect(age).toHaveFocus();
    await user.click(age!);
    await press(user, "Create account");
    expect(terms).toHaveFocus();
    expect(asked).toEqual([]);

    await user.click(terms!);
    await press(user, "Create account");
    await waitFor(() => expect(asked).toEqual([{ email: ADDRESS }]));
  });

  it("asks before it replaces the password of an account there is", async () => {
    garam((named) => (named ? conflict("account_exists") : signedIn(200)));
    const user = userEvent.setup();
    render(card());
    await reachCode(user);
    await press(user, "Confirm");

    const cancel = await screen.findByRole("button", { name: "Cancel" });
    expect(cancel).toHaveFocus();
    expect(title()).toHaveTextContent("You already have an account");
    expect(screen.getByRole("alert")).toHaveTextContent(
      "Change its password to the one you just typed and sign in? Every other device is signed out.",
    );
    await user.click(cancel);
    // Nothing was sent by it.
    expect(verified).toHaveLength(1);
    expect(navigate).not.toHaveBeenCalled();

    await press(user, "Confirm");
    await user.click(
      await screen.findByRole("button", {
        name: "Change password and sign in",
      }),
    );
    await waitFor(() => expect(navigate).toHaveBeenCalledWith(NEXT));
    expect(verified[2]).toEqual({
      email: ADDRESS,
      flow: "flow-1",
      code: "12345678",
      password: PASSWORD,
    });
  });

  it("puts a wrong code under its field", async () => {
    garam(() =>
      problem(401, "unauthenticated", "refused", { reason: "code_rejected" }),
    );
    const user = userEvent.setup();
    render(card());
    await reachCode(user);
    await press(user, "Confirm");

    await waitFor(() => expect(screen.getByLabelText("Code")).toBeInvalid());
    expect(screen.getByLabelText("Code")).toHaveAccessibleDescription(
      "That code isn't right or is no longer good. Check it, or send another.",
    );
    expect(screen.getByLabelText("Code")).toHaveFocus();
  });

  it("goes back to a name garam refuses, keeping all of what was typed", async () => {
    let first = true;
    garam(() => {
      if (!first) return signedIn(201);
      first = false;
      return problem(400, "invalid_argument", "x", { reason: "name.unseen" });
    });
    const user = userEvent.setup();
    render(card());
    await reachCode(user, "A\u200bda");
    await press(user, "Confirm");

    await waitFor(() => expect(name()).toHaveFocus());
    expect(name()).toHaveAccessibleDescription(
      "The name has a character it can't hold.",
    );
    expect(address()).toHaveValue(ADDRESS);
    expect(password()).toHaveValue(PASSWORD);
  });

  it("goes back with the address and name kept, and the password with them, to use another address", async () => {
    garam(() => signedIn(201));
    const user = userEvent.setup();
    render(card());
    await reachCode(user);

    await press(user, "Use another email");

    expect(address()).toHaveFocus();
    expect(address()).toHaveValue(ADDRESS);
    expect(name()).toHaveValue("Ada");
    for (const box of screen.getAllByRole("checkbox")) {
      expect(box).toBeChecked();
    }
  });

  it("tells whose account has the address, and makes another only when asked", async () => {
    garam(() =>
      verified.length < 2
        ? problem(409, "failed_precondition", "x", {
            reason: "account_elsewhere",
            accounts: ["apple"],
          })
        : signedIn(201),
    );
    const user = userEvent.setup();
    render(card());
    await reachCode(user);
    await press(user, "Confirm");

    const text = await screen.findByText(
      "It was made with Apple. Sign in to it to add a password.",
    );
    expect(text).toHaveFocus();
    expect(title()).toHaveTextContent("You already have an account");
    expect(screen.queryByRole("button", { name: /Google/u })).toBeNull();
    const signIn = screen.getByRole("button", { name: "Sign in with Apple" });
    expect(new FormData(signIn.closest("form")!).get("next")).toBe(NEXT);
    expect(verified[0]).not.toHaveProperty("separate");
    expect(navigate).not.toHaveBeenCalled();

    await press(user, "Create a new account");

    await waitFor(() => expect(navigate).toHaveBeenCalledWith(NEXT));
    expect(verified[1]).toMatchObject({ nickname: "Ada", separate: true });
  });

  it("is a POST with its button off before its script runs", () => {
    const page = document.createElement("div");
    page.innerHTML = renderToString(card(["email"]));

    const form = page.querySelector("form");
    expect(form).toHaveAttribute("method", "post");
    expect(form).not.toHaveAttribute("action");
    expect(page.querySelector('button[type="submit"]')).toBeDisabled();
  });
});
