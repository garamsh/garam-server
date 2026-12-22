import { render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { NewChat } from "../new-chat";

vi.mock("next/navigation", () => ({
  useRouter: () => ({ replace: () => {} }),
}));

function page(open: boolean) {
  return (
    <>
      <button type="button">Open</button>
      {open && (
        <NewChat
          org="acme"
          candidates={[{ grn: "grn:acme/iam/bot/rex", name: "Rex" }]}
          back="/back"
        />
      )}
    </>
  );
}

describe("the new chat's dialog", () => {
  it("gives the focus back to what opened it", async () => {
    const view = render(page(false));
    const opener = screen.getByRole("button", { name: "Open" });
    opener.focus();

    view.rerender(page(true));
    await waitFor(() =>
      expect(screen.getByRole("textbox", { name: "To" })).toHaveFocus(),
    );
    view.rerender(page(false));

    await waitFor(() => expect(opener).toHaveFocus());
  });

  it("gives the focus to the drawer's button where its opener left with the drawer", async () => {
    const drawer = (open: boolean, opened: boolean) => (
      <>
        <button type="button" data-sidebar-trigger="">
          Sidebar
        </button>
        {opened && <button type="button">In the drawer</button>}
        {page(open)}
      </>
    );
    const view = render(drawer(false, true));
    screen.getByRole("button", { name: "In the drawer" }).focus();

    view.rerender(drawer(true, true));
    await waitFor(() =>
      expect(screen.getByRole("textbox", { name: "To" })).toHaveFocus(),
    );
    view.rerender(drawer(true, false));
    view.rerender(drawer(false, false));

    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Sidebar" })).toHaveFocus(),
    );
  });
});
