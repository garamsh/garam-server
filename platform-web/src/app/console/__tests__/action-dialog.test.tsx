import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { ActionDialog } from "@/app/console/_components/action-dialog";
import { Button } from "@garam/design/ui/button";
import { en } from "@/lib/messages/en";

type State = { status: "idle" } | { status: "error"; message: string };

function renderDialog(action: (state: State) => Promise<State>) {
  render(
    <ActionDialog<State>
      trigger={<Button>Revoke key</Button>}
      title="Revoke this key?"
      description={<p>It stops working.</p>}
      action={action}
      initialState={{ status: "idle" }}
      fields={{}}
      confirmLabel="Revoke key"
      pendingLabel="Revoking…"
      done={(state) => state.status === "idle"}
    />,
  );
}

async function confirm() {
  const user = userEvent.setup();
  await user.click(screen.getByRole("button", { name: "Revoke key" }));
  const dialog = screen.getByRole("alertdialog", { name: "Revoke this key?" });
  await user.click(within(dialog).getByRole("button", { name: "Revoke key" }));
  return dialog;
}

describe("action dialog", () => {
  it("stays open and says garam's answer did not arrive, claiming nothing either way (#1631)", async () => {
    renderDialog(() =>
      Promise.reject(
        new Error("An unexpected response was received from the server."),
      ),
    );

    const dialog = await confirm();

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      en["shared.unsent"],
    );
    expect(
      screen.getByRole("alertdialog", { name: "Revoke this key?" }),
    ).toBeVisible();
  });

  it("renders a refusal the action returned, as before", async () => {
    // The control for the case above.
    renderDialog(async () => ({
      status: "error",
      message: "You can't revoke this key.",
    }));

    const dialog = await confirm();

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "You can't revoke this key.",
    );
    expect(dialog).not.toHaveTextContent(en["shared.unsent"]);
  });

  describe("a dialog with a field", () => {
    function renderNamed(action: (state: State) => Promise<State>) {
      render(
        <ActionDialog<State>
          trigger={<Button>Rename</Button>}
          title="Rename the page"
          action={action}
          initialState={{ status: "idle" }}
          fields={{}}
          confirmLabel="Rename"
          pendingLabel="Renaming…"
          done={(state) => state.status === "idle"}
        >
          {() => <input aria-label="Name" name="name" />}
        </ActionDialog>,
      );
    }

    it("puts focus in the first field rather than on Cancel", async () => {
      renderNamed(async () => ({ status: "idle" }));
      await userEvent
        .setup()
        .click(screen.getByRole("button", { name: "Rename" }));

      expect(screen.getByRole("textbox", { name: "Name" })).toHaveFocus();
    });

    it("leaves focus on Cancel where there is nothing to write", async () => {
      renderDialog(async () => ({ status: "idle" }));
      await userEvent
        .setup()
        .click(screen.getByRole("button", { name: "Revoke key" }));

      expect(screen.getByRole("button", { name: "Cancel" })).toHaveFocus();
    });

    it("asks before Escape throws away what was written, and keeps it on Keep writing", async () => {
      renderNamed(async () => ({ status: "idle" }));
      const user = userEvent.setup();
      await user.click(screen.getByRole("button", { name: "Rename" }));
      await user.type(screen.getByRole("textbox", { name: "Name" }), "Plans");
      await user.keyboard("{Escape}");

      const dialog = screen.getByRole("alertdialog", {
        name: "Rename the page",
      });
      expect(within(dialog).getByRole("alert")).toHaveTextContent(
        en["shared.discardAsk"],
      );
      await user.click(
        within(dialog).getByRole("button", { name: en["shared.keepWriting"] }),
      );
      expect(screen.getByRole("textbox", { name: "Name" })).toHaveValue(
        "Plans",
      );
    });

    it("closes on Cancel and Discard once asked", async () => {
      renderNamed(async () => ({ status: "idle" }));
      const user = userEvent.setup();
      await user.click(screen.getByRole("button", { name: "Rename" }));
      await user.type(screen.getByRole("textbox", { name: "Name" }), "Plans");
      await user.click(screen.getByRole("button", { name: "Cancel" }));
      await user.click(
        screen.getByRole("button", { name: en["shared.discard"] }),
      );

      expect(screen.queryByRole("alertdialog")).toBeNull();
    });

    it("closes on Escape without asking while nothing is written", async () => {
      renderNamed(async () => ({ status: "idle" }));
      const user = userEvent.setup();
      await user.click(screen.getByRole("button", { name: "Rename" }));
      await user.keyboard("{Escape}");

      expect(screen.queryByRole("alertdialog")).toBeNull();
    });

    it("sends the form on Ctrl+Enter", async () => {
      const action = vi.fn(async () => ({ status: "idle" }) as State);
      renderNamed(action);
      const user = userEvent.setup();
      await user.click(screen.getByRole("button", { name: "Rename" }));
      await user.type(screen.getByRole("textbox", { name: "Name" }), "Plans");
      await user.keyboard("{Control>}{Enter}{/Control}");

      await vi.waitFor(() => expect(action).toHaveBeenCalledTimes(1));
      expect(screen.queryByRole("alertdialog")).toBeNull();
    });

    it("leaves Escape and Ctrl+Enter to an IME that is composing", async () => {
      const action = vi.fn(async () => ({ status: "idle" }) as State);
      renderNamed(action);
      const user = userEvent.setup();
      await user.click(screen.getByRole("button", { name: "Rename" }));
      const field = screen.getByRole("textbox", { name: "Name" });

      fireEvent.keyDown(field, { key: "Escape", isComposing: true });
      fireEvent.keyDown(field, {
        key: "Enter",
        ctrlKey: true,
        isComposing: true,
      });

      expect(screen.getByRole("alertdialog")).toBeVisible();
      expect(action).not.toHaveBeenCalled();
    });
  });
});
