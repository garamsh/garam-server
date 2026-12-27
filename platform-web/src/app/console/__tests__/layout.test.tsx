import { act, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { notify } from "@/app/console/_components/cowork/toasts";
import { useUndo } from "@/app/console/_components/undo-toast";
import ConsoleLayout from "@/app/console/layout";

// react-dom cannot render the shell's async Server Components under
// Testing Library. A thrown promise stands in for their pending reads
// so the test controls the suspension.
const shell = vi.hoisted(() => ({
  pending: undefined as Promise<void> | undefined,
}));

vi.mock("@/app/console/_components/console-shell", () => ({
  ConsoleShell: () => {
    if (shell.pending) throw shell.pending;
    return <p>Sidebar</p>;
  },
}));

vi.mock("@/app/console/_components/shell-sidebar", () => ({
  ShellSidebarFallback: () => <p>Sidebar loading</p>,
}));

vi.mock("@/app/console/_components/terms-line", () => ({
  TermsLine: () => <p>Terms are changing</p>,
}));

vi.mock("@/app/console/_components/sign-in-line", () => ({
  SignInLine: () => <p>A way to sign in changed</p>,
}));

vi.mock("@/app/console/_components/console-command", () => ({
  ConsoleCommand: () => {
    if (shell.pending) throw shell.pending;
    return <p>Command palette</p>;
  },
}));

// The palette's fallback is the client component itself, which reads
// the router.
vi.mock("next/navigation", () => ({
  useSearchParams: () => new URLSearchParams(),
  usePathname: () => "/console/orgs",
  useRouter: () => ({ push: () => {} }),
}));

afterEach(() => {
  shell.pending = undefined;
});

describe("console layout", () => {
  it("streams children while the shell's reads are still pending", async () => {
    let resolve!: () => void;
    shell.pending = new Promise<void>((settle) => {
      resolve = settle;
    });

    render(
      <ConsoleLayout>
        <p role="status">Loading organizations…</p>
      </ConsoleLayout>,
    );

    // The `loading.tsx` stand-in: children stream immediately instead
    // of waiting on the sidebar's session and organization reads.
    expect(screen.getByRole("status")).toHaveTextContent(
      "Loading organizations…",
    );
    expect(screen.getByText("Sidebar loading")).toBeInTheDocument();
    expect(screen.queryByText("Command palette")).not.toBeInTheDocument();

    await act(async () => {
      shell.pending = undefined;
      resolve();
    });
    expect(screen.getByText("Sidebar")).toBeInTheDocument();
    expect(screen.getByText("Command palette")).toBeInTheDocument();
  });

  it("stands a page's undo notices and Cowork's in one stack", async () => {
    function Page() {
      const { sendNow } = useUndo();
      return (
        <button
          type="button"
          onClick={() =>
            sendNow({
              message: "Changing Bob.",
              done: "Bob is now admin.",
              failed: "Bob was not changed.",
              commit: async () => ({ ok: true }),
              undo: async () => ({ ok: true }),
            })
          }
        >
          Change
        </button>
      );
    }
    render(
      <ConsoleLayout>
        <Page />
      </ConsoleLayout>,
    );

    await act(async () =>
      screen.getByRole("button", { name: "Change" }).click(),
    );
    act(() => notify("The page was saved."));

    const stack = screen.getByRole("region", { name: "Notifications" });
    expect(stack).toContainElement(screen.getByText("Bob is now admin."));
    expect(stack).toContainElement(screen.getByText("The page was saved."));
  });

  // The layout reads no organization for it, so a person in none has it
  // on the page that asks them to make one.
  it.each([
    ["new terms", "Terms are changing"],
    ["a changed way to sign in", "A way to sign in changed"],
  ])("stands the line about %s above every page", (_, text) => {
    render(
      <ConsoleLayout>
        <p>No organization yet</p>
      </ConsoleLayout>,
    );

    const line = screen.getByText(text);
    expect(screen.getByRole("main")).not.toContainElement(line);
    expect(line.compareDocumentPosition(screen.getByRole("main"))).toBe(
      Node.DOCUMENT_POSITION_FOLLOWING,
    );
  });
});
