import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { Composer } from "@/app/console/orgs/[org]/chat/_components/composer";

const actions = vi.hoisted(() => ({ postChatMessage: vi.fn() }));
vi.mock("@/features/orgs/actions", () => actions);

beforeEach(() => {
  actions.postChatMessage.mockReset();
  actions.postChatMessage.mockResolvedValue({ status: "done" });
});

function draw() {
  render(<Composer org="acme" to="grn:x" placeholder="Message Loa" />);
  return screen.getByRole("textbox", { name: "Message Loa" });
}

describe("the composer", () => {
  it("sends on Enter, breaks the line on Shift+Enter and empties once kept", async () => {
    const box = draw();
    await userEvent.type(box, "one{Shift>}{Enter}{/Shift}two{Enter}");

    await waitFor(() => expect(box).toHaveValue(""));
    expect(actions.postChatMessage).toHaveBeenCalledTimes(1);
    const sent = actions.postChatMessage.mock.calls[0][1] as FormData;
    // A form's own line break is CRLF.
    expect(String(sent.get("body")).replace("\r\n", "\n")).toBe("one\ntwo");
  });

  it("sends nothing on the Enter that ends a Korean composition", async () => {
    const box = draw();
    await userEvent.type(box, "안녕");

    fireEvent.keyDown(box, { key: "Enter", isComposing: true });
    fireEvent.keyDown(box, { key: "Enter", keyCode: 229 });

    expect(actions.postChatMessage).not.toHaveBeenCalled();
    expect(box).toHaveValue("안녕");
  });

  it("says a refusal and keeps what was written", async () => {
    actions.postChatMessage.mockResolvedValue({
      status: "error",
      message: "Couldn't send.",
    });
    const box = draw();
    await userEvent.type(box, "keep me{Enter}");

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Couldn't send.",
    );
    expect(box).toHaveValue("keep me");
  });

  it("offers no sending of nothing", async () => {
    const box = draw();
    await userEvent.type(box, "   {Enter}");

    expect(screen.getByRole("button", { name: "Send" })).toBeDisabled();
    expect(actions.postChatMessage).not.toHaveBeenCalled();
  });
});
