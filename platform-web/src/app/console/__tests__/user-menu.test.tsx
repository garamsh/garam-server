import { act, render, renderHook, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { LocaleProvider } from "@/lib/messages/locale-context";
import { dropPorts, portFor } from "@/app/console/_components/cowork/ports";
import { SignOutAsking } from "@/app/console/_components/sign-out-asking";
import { UserMenu } from "@/app/console/_components/user-menu";
import { commentMethods } from "@/features/orgs/actions";
import { usePage } from "@garam/design/cowork/page/use-page.ts";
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
  dropPorts();
});

function renderMenu(nickname: string) {
  return render(
    <LocaleProvider locale="en">
      <UserMenu nickname={nickname} />
    </LocaleProvider>,
  );
}

/** A page open on alice's port, with a line typed and not yet sent. */
async function typed(changePage: (change: object) => Promise<object>) {
  const page = { id: "p", title: "Plan", version: 1, blocks: [] };
  const port = portFor("alice", "acme");
  port.drafts = undefined;
  Object.assign(port, {
    getPage: async () => structuredClone(page),
    roleOn: async () => "edit",
    listShares: async () => [],
    openLive: () => ({ close: () => {} }),
    changePage: (_: string, change: object) => changePage(change),
  });
  const open = renderHook(() => usePage(port, "p"));
  await vi.waitFor(() => expect(open.result.current.page).not.toBeNull());
  act(() => open.result.current.setTitle("Plan for Monday"));
}

async function signOutFromMenu() {
  const user = userEvent.setup();
  render(
    <LocaleProvider locale="en">
      <UserMenu nickname="Alice" />
      <SignOutAsking />
    </LocaleProvider>,
  );
  await user.click(screen.getByRole("button", { name: "Your account" }));
  await user.click(await screen.findByRole("menuitem", { name: "Sign out" }));
  return user;
}

describe("signing out with writing Cowork has not sent", () => {
  it("saves what was just typed before the session ends", async () => {
    const changePage = vi.fn(async (change: object) => ({
      id: "p",
      version: 2,
      blocks: [],
      title: "Plan",
      ...change,
    }));
    await typed(changePage);
    expect(changePage).not.toHaveBeenCalled();

    await signOutFromMenu();

    await vi.waitFor(() => expect(loggedOut).toHaveBeenCalled());
    expect(changePage).toHaveBeenCalledWith({ title: "Plan for Monday" });
  });

  it("asks where it cannot be saved, and stays when told to", async () => {
    await typed(async () => {
      throw new Error("offline");
    });

    const user = await signOutFromMenu();
    await user.click(await screen.findByRole("button", { name: "Stay" }));

    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(loggedOut).not.toHaveBeenCalled();
  });

  it("gives the writing up only when the person says so", async () => {
    await typed(async () => {
      throw new Error("offline");
    });

    const user = await signOutFromMenu();
    await screen.findByRole("alertdialog");
    expect(loggedOut).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Sign out anyway" }));

    await vi.waitFor(() => expect(loggedOut).toHaveBeenCalled());
  });
});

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

    await vi.waitFor(() => expect(loggedOut).toHaveBeenCalled());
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

    await vi.waitFor(() => expect(dropDrafts).toHaveBeenCalled());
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
