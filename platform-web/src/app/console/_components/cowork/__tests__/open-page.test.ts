import { describe, expect, it, vi } from "vitest";

import { afterKept, holdOpenPage } from "../open-page";

describe("acting on a page from its row", () => {
  it("waits for the open page's words, and for no other page's", () => {
    let kept: (() => void) | undefined;
    const release = holdOpenPage("p-open", (then) => {
      kept = then;
    });
    const open = vi.fn();
    const other = vi.fn();

    afterKept("p-open", open);
    afterKept("p-other", other);

    expect(open).not.toHaveBeenCalled();
    expect(other).toHaveBeenCalledOnce();
    kept!();
    expect(open).toHaveBeenCalledOnce();

    release();
    const after = vi.fn();
    afterKept("p-open", after);
    expect(after).toHaveBeenCalledOnce();
  });

  it("keeps the page that took its place when the one before lets go", () => {
    const first = holdOpenPage("p-a", () => {});
    const leave = vi.fn();
    const second = holdOpenPage("p-b", leave);

    first();
    afterKept("p-b", () => {});

    expect(leave).toHaveBeenCalledOnce();
    second();
  });
});
