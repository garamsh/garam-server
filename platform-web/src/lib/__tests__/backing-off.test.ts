import { describe, expect, it, vi } from "vitest";

import { backingOff } from "@/lib/backing-off";

/** Which of the first `turns` timer turns ask. */
async function asked(answer: () => Promise<unknown>, turns: number) {
  const ask = vi.fn(answer);
  const turn = backingOff(ask);
  const at: number[] = [];
  for (let i = 0; i < turns; i++) {
    const before = ask.mock.calls.length;
    await turn();
    if (ask.mock.calls.length > before) at.push(i);
  }
  return at;
}

describe("a timer's caller that fails", () => {
  it("asks at every turn while it is answered", async () => {
    await expect(asked(async () => undefined, 4)).resolves.toEqual([
      0, 1, 2, 3,
    ]);
  });

  it.each([
    ["rejects", () => Promise.reject(new TypeError("network error"))],
    ["answers false", async () => false],
  ])("asks ever less often while it %s", async (_, answer) => {
    await expect(asked(answer, 29)).resolves.toEqual([0, 2, 6, 14, 22]);
  });

  it("asks at once as the reader returns", async () => {
    const ask = vi.fn(async () => false);
    const turn = backingOff(ask);
    await turn();

    await turn(true);

    expect(ask).toHaveBeenCalledTimes(2);
  });
});
