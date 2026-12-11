import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ReportOrgShell } from "@/app/console/_components/org-shell";
import { StarButton } from "@/app/console/_components/star-button";
import { StarredGroup } from "@/app/console/_components/starred-group";
import { SidebarProvider } from "@garam/design/ui/sidebar";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { stubLocalStorage } from "@garam/design/testing/storage";

// jsdom has no ResizeObserver; the tooltip's positioning asks for one.
vi.stubGlobal(
  "ResizeObserver",
  class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
);

const route = vi.hoisted(() => ({ pathname: "" }));

vi.mock("next/navigation", () => ({ usePathname: () => route.pathname }));

const ALICE = { grn: "grn:root/iam/user/alice", nickname: "Alice" };
const BOB = { grn: "grn:root/iam/user/bob", nickname: "Bob" };

async function renderStarred({
  user = ALICE as typeof ALICE | null,
  name = "Reviewer",
} = {}) {
  let view!: ReturnType<typeof render>;
  await act(async () => {
    view = render(
      <TooltipProvider>
        <SidebarProvider>
          <ReportOrgShell
            org="acme"
            name="Acme"
            user={user}
            role={null}
            hidden={[]}
          />
          <StarButton org="acme" id="a1" name={name} />
          <StarredGroup orgs={[{ slug: "acme", name: "Acme" }]} />
        </SidebarProvider>
      </TooltipProvider>,
    );
  });
  return view;
}

describe("starred bots", () => {
  beforeEach(() => {
    stubLocalStorage();
    window.localStorage.clear();
    route.pathname = "/console/orgs/acme/agents/a1";
  });

  it("lists a starred bot in the sidebar and takes it out again", async () => {
    const user = userEvent.setup();
    await renderStarred();
    expect(screen.getByText("Star a bot to keep it here.")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Star Reviewer" }));

    expect(screen.getByRole("link", { name: /Reviewer/ })).toHaveAttribute(
      "href",
      "/console/orgs/acme/agents/a1",
    );
    expect(screen.queryByText("Star a bot to keep it here.")).toBeNull();

    await user.click(screen.getByRole("button", { name: "Unstar Reviewer" }));

    expect(screen.queryByRole("link", { name: /Reviewer/ })).toBeNull();
  });

  it("marks the starred bot whose page is open", async () => {
    const user = userEvent.setup();
    const first = await renderStarred();
    await user.click(screen.getByRole("button", { name: "Star Reviewer" }));
    expect(screen.getByRole("link", { name: /Reviewer/ })).toHaveAttribute(
      "aria-current",
      "page",
    );
    first.unmount();

    route.pathname = "/console/orgs/acme/agents";
    await renderStarred();

    expect(screen.getByRole("link", { name: /Reviewer/ })).not.toHaveAttribute(
      "aria-current",
    );
  });

  it("keeps one person's stars from another on the same browser", async () => {
    const user = userEvent.setup();
    const first = await renderStarred();
    await user.click(screen.getByRole("button", { name: "Star Reviewer" }));
    first.unmount();

    await renderStarred({ user: BOB });

    expect(screen.queryByRole("link", { name: /Reviewer/ })).toBeNull();
  });

  it("takes the name the bot's page shows after a rename", async () => {
    const user = userEvent.setup();
    const first = await renderStarred();
    await user.click(screen.getByRole("button", { name: "Star Reviewer" }));
    first.unmount();

    await renderStarred({ name: "Editor" });

    expect(screen.getByRole("link", { name: /Editor/ })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /Reviewer/ })).toBeNull();
  });

  it("says why it cannot star when the session read failed", async () => {
    const user = userEvent.setup();
    await renderStarred({ user: null });
    const button = screen.getByRole("button", { name: "Star Reviewer" });

    expect(button).toHaveAttribute("aria-disabled", "true");
    expect(button).toHaveAccessibleDescription(
      "Your session could not be read. Reload to star this bot.",
    );
    await user.click(button);
    expect(screen.queryByRole("link", { name: /Reviewer/ })).toBeNull();
  });

  it("folds the group away", async () => {
    const user = userEvent.setup();
    await renderStarred();

    await user.click(screen.getByRole("button", { name: "Starred" }));

    expect(screen.queryByText("Star a bot to keep it here.")).toBeNull();
  });
});
