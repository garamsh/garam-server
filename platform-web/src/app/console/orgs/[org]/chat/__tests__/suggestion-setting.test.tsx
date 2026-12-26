import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { SuggestionSetting } from "@/app/console/orgs/[org]/chat/_components/suggestion-setting";

const actions = vi.hoisted(() => ({ setChatSettings: vi.fn() }));
vi.mock("@/features/orgs/actions", () => actions);

beforeEach(() => {
  actions.setChatSettings.mockReset();
});
afterEach(cleanup);

describe("the setting of a chat's suggestions", () => {
  it("asks for them to stop, and says why one was not kept", async () => {
    actions.setChatSettings.mockResolvedValue({
      status: "error",
      message: "Not allowed.",
    });
    render(<SuggestionSetting org="acme" grn="grn:x" on />);
    const box = screen.getByRole("checkbox", {
      name: "Suggest what to say next",
    });
    expect(box).toBeChecked();

    await userEvent.click(box);

    await waitFor(() =>
      expect(screen.getByRole("alert")).toHaveTextContent("Not allowed."),
    );
    expect(actions.setChatSettings).toHaveBeenCalledWith(
      { org: "acme", with: "grn:x" },
      { suggest: false },
    );
    expect(box).toBeChecked();
  });
});
