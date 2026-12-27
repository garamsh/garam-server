import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { Composer } from "../composer";

const post = vi.hoisted(() => vi.fn());
vi.mock("next/navigation", async (original) => ({
  ...(await original<object>()),
  useRouter: () => ({ refresh: () => {} }),
}));
vi.mock("@/features/orgs/actions", () => ({
  postChatMessage: async (_state: unknown, form: FormData) => {
    post(form.get("body"));
    return { status: "done" };
  },
}));

function typed() {
  render(
    <Composer
      org="acme"
      me={null}
      to="grn:acme/iam/bot/rex"
      placeholder="Write"
    />,
  );
  return screen.getByRole("textbox");
}

describe("the composer", () => {
  it("sends on Enter", () => {
    post.mockClear();
    const box = typed();
    fireEvent.change(box, { target: { value: "hello" } });

    fireEvent.keyDown(box, { key: "Enter" });

    return vi.waitFor(() => expect(post).toHaveBeenCalledWith("hello"));
  });

  it("does not send on the Enter that ends an input method's composition", async () => {
    post.mockClear();
    const box = typed();
    fireEvent.change(box, { target: { value: "안녕" } });

    // Chromium and Firefox: still composing.
    fireEvent.keyDown(box, { key: "Enter", isComposing: true });
    // Safari: composition already over, the key code says it was one.
    fireEvent.keyDown(box, { key: "Enter", keyCode: 229 });
    await new Promise((resolve) => setTimeout(resolve, 20));

    expect(post).not.toHaveBeenCalled();
  });

  it("breaks the line on Shift+Enter instead of sending", async () => {
    post.mockClear();
    const box = typed();
    fireEvent.change(box, { target: { value: "hi" } });

    fireEvent.keyDown(box, { key: "Enter", shiftKey: true });
    await new Promise((resolve) => setTimeout(resolve, 20));

    expect(post).not.toHaveBeenCalled();
  });
});
