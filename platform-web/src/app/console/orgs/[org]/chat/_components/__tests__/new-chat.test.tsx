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
});
