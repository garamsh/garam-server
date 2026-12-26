import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import CodeMirror from "../code-mirror";

const TEXT = "permit (\n  principal,\n  action, resource\n);";

function renderCode(faultLines: number[], invalid: boolean) {
  return render(
    <CodeMirror
      value={TEXT}
      onChange={vi.fn()}
      faultLines={faultLines}
      invalid={invalid}
      label="Cedar text"
    />,
  );
}

describe("the policy's code field", () => {
  it("is a named multi-line text box", () => {
    renderCode([], false);

    const field = screen.getByRole("textbox", { name: "Cedar text" });
    expect(field).toHaveAttribute("aria-multiline", "true");
    expect(field).not.toHaveAttribute("aria-invalid");
  });

  it("marks the lines found at fault", () => {
    const { container } = renderCode([2, 99], true);

    expect(screen.getByRole("textbox")).toHaveAttribute("aria-invalid", "true");
    const marked = container.querySelectorAll("[data-fault]");
    expect([...marked].map((line) => line.textContent)).toEqual([
      "  principal,",
    ]);
  });

  it("leaves Tab to the page, so the keyboard gets out", () => {
    renderCode([], false);

    // `fireEvent` answers false where the field took the key.
    expect(fireEvent.keyDown(screen.getByRole("textbox"), { key: "Tab" })).toBe(
      true,
    );
  });
});
