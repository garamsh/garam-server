import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { LocaleProvider } from "@/lib/messages/locale-context";
import { portFor } from "@/app/console/_components/cowork/ports";
import { UserMenu } from "@/app/console/_components/user-menu";
import { commentMethods } from "@/features/orgs/actions";
import { stubLocalStorage } from "@garam/design/testing/storage";

// The Server Action revokes the session and redirects; the menu's own
// contract is that submitting the control reaches it.
const loggedOut = vi.hoisted(() => vi.fn());
vi.mock("@/features/auth/actions", () => ({ logOut: loggedOut }));

const dropDrafts = vi.hoisted(() => vi.fn(async () => {}));
vi.mock("@/features/orgs/actions", async (original) => ({
  ...(await original<object>()),
  dropDrafts,
}));

beforeEach(() => {
  loggedOut.mockClear();
  stubLocalStorage();
});

function renderMenu(nickname: string) {
  return render(
    <LocaleProvider locale="en">
      <UserMenu nickname={nickname} />
    </LocaleProvider>,
  );
}

describe("user menu", () => {
  it("names the signed-in user", () => {
    renderMenu("Alice");

    expect(
      screen.getByRole("button", { name: "Your account" }),
    ).toHaveAttribute("title", "Alice");
  });

  it("signs the user out", async () => {
    const user = userEvent.setup();
    renderMenu("Alice");
    localStorage.setItem("garam.unsent.draft.task-1", "{}");
    const held = portFor("alice", "acme");

    await user.click(screen.getByRole("button", { name: "Your account" }));
    await user.click(await screen.findByRole("menuitem", { name: "Sign out" }));

    expect(loggedOut).toHaveBeenCalled();
    // What was written of a task leaves with the person.
    expect(localStorage.getItem("garam.unsent.draft.task-1")).toBeNull();
    // So does the port holding what the server had not kept.
    expect(portFor("alice", "acme")).not.toBe(held);
  });

  it("ends the session once the kept writing is deleted", async () => {
    let deleted = () => {};
    dropDrafts.mockImplementationOnce(
      () => new Promise<void>((done) => (deleted = done)),
    );
    const user = userEvent.setup();
    renderMenu("Alice");

    await user.click(screen.getByRole("button", { name: "Your account" }));
    await user.click(await screen.findByRole("menuitem", { name: "Sign out" }));

    expect(dropDrafts).toHaveBeenCalled();
    expect(loggedOut).not.toHaveBeenCalled();
    deleted();
    await vi.waitFor(() => expect(loggedOut).toHaveBeenCalled());
  });

  it("drops the comments written and not sent as the person signs out", async () => {
    const kept = commentMethods({ org: "acme" });
    await kept.keepReply("alice acme new/p-plan", "half a thought");
    window.localStorage.setItem("another", "stays");
    const user = userEvent.setup();
    renderMenu("Alice");

    await user.click(screen.getByRole("button", { name: "Your account" }));
    await user.click(await screen.findByRole("menuitem", { name: "Sign out" }));

    expect(await kept.readReply("alice acme new/p-plan")).toBe("");
    expect(window.localStorage.getItem("another")).toBe("stays");
  });
});
