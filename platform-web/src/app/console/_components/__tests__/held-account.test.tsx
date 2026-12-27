import { useHeld } from "@garam/design/hooks/use-held";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { isValidElement } from "react";
import { describe, expect, it, vi } from "vitest";

import { HeldAccount } from "@/app/console/_components/held-account";
import { endSession } from "@/app/console/_components/sign-out";
import ConsoleLayout from "@/app/console/layout";

const grn = "grn:main/iam/user/sam";

vi.mock("@/features/auth", async (original) => ({
  ...(await original<typeof import("@/features/auth")>()),
  getSession: async () => ({
    status: "signed-in",
    user: { grn, nickname: "sam" },
  }),
}));
vi.mock("@/features/auth/actions", () => ({ logOut: vi.fn() }));
vi.mock("@/features/orgs/actions", () => ({
  dropDrafts: vi.fn(),
  dropUnsent: vi.fn(),
}));
vi.mock("@/app/console/_components/console-orgs", () => ({
  listConsoleOrgs: async () => ({ status: "ok", orgs: [] }),
}));
vi.mock("@/app/console/_components/chosen-org", () => ({
  chooseOrg: async () => null,
}));

// The layout's own parts that ask for a request are not what is read here.
vi.mock("@/app/console/_components/shell-sidebar", () => ({
  ShellSidebar: () => null,
  ShellTopBar: () => null,
  ShellSidebarFallback: () => null,
}));
vi.mock("@/app/console/_components/terms-line", () => ({
  TermsLine: () => null,
}));
vi.mock("@/app/console/_components/sign-in-line", () => ({
  SignInLine: () => null,
}));
vi.mock("@/app/console/_components/console-command", () => ({
  ConsoleCommand: () => null,
}));
vi.mock("@/app/console/_components/message-toasts", () => ({
  ConsoleMessageToasts: () => null,
}));
vi.mock("@/app/console/_components/command-palette", () => ({
  CommandPalette: () => null,
}));
vi.mock("next/navigation", () => ({
  usePathname: () => "/console",
  useSearchParams: () => new URLSearchParams(),
  useRouter: () => ({ push: vi.fn(), refresh: vi.fn() }),
}));

/** A screen that keeps one thing it read. */
function Screen() {
  const [read, setRead] = useHeld({ org: "acme", screen: "probe" }, "nothing");
  return (
    <button type="button" onClick={() => setRead("the teams")}>
      {read}
    </button>
  );
}

// react-dom cannot render the async shell; the last test calls it instead.
vi.mock("@/app/console/_components/console-shell", () => ({
  ConsoleShell: () => null,
}));

function at(user: string | null, shown: boolean) {
  return (
    <>
      <HeldAccount user={user} />
      <ConsoleLayout>{shown ? <Screen /> : null}</ConsoleLayout>
    </>
  );
}

async function readAs(user: string) {
  const view = render(at(user, true));
  await userEvent.click(screen.getByRole("button"));
  return view;
}

describe("what the console's screens have read", () => {
  it("is there when a screen is opened again", async () => {
    const view = await readAs("ana");
    view.rerender(at("ana", false));
    view.rerender(at("ana", true));

    expect(screen.getByRole("button")).toHaveTextContent("the teams");
  });

  it("is forgotten once another account is signed in", async () => {
    const view = await readAs("ben");
    view.rerender(at("cho", true));
    expect(screen.getByRole("button")).toHaveTextContent("nothing");

    view.rerender(at("ben", true));
    expect(screen.getByRole("button")).toHaveTextContent("nothing");
  });

  it("stays where the session was not read", async () => {
    const view = await readAs("dee");
    view.rerender(at(null, true));

    expect(screen.getByRole("button")).toHaveTextContent("the teams");
  });

  it("is forgotten at sign-out", async () => {
    await readAs("eli");
    await act(async () => endSession());

    expect(screen.getByRole("button")).toHaveTextContent("nothing");
  });

  it("is told whose it is by the shell", async () => {
    const { ConsoleShell } = await vi.importActual<
      typeof import("@/app/console/_components/console-shell")
    >("@/app/console/_components/console-shell");
    const shell = await ConsoleShell();
    const parts = [shell.props.children].flat().filter(isValidElement);

    expect(parts.find((part) => part.type === HeldAccount)?.props).toEqual({
      user: grn,
    });
  });
});
