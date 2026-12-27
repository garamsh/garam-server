import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { DraftStore, Keeping } from "@garam/design/cowork/port/port.ts";

import { watchDrafts } from "@/lib/kept-drafts";

const writing = (id: string) => ({
  id,
  page: "p",
  version: 1,
  draft: { title: { text: "Plan", read: "" }, runs: [] },
});

function watched(keeping: Keeping) {
  return watchDrafts({
    keep: async () => keeping,
    drop: async () => {},
  } as unknown as DraftStore);
}

async function allKept(store: ReturnType<typeof watched>) {
  const answer = store.allKept();
  await vi.runAllTimersAsync();
  return answer;
}

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

describe("writing the browser was handed", () => {
  it("is all kept where every record was", async () => {
    const store = watched("kept");
    await store.drafts.keep(writing("a"));

    await expect(allKept(store)).resolves.toBe(true);
    expect(store.words()).toBe("Plan");
  });

  it.each(["off", "full"] as const)(
    "is not kept where the store answered %s",
    async (keeping) => {
      const store = watched(keeping);
      await store.drafts.keep(writing("a"));

      await expect(allKept(store)).resolves.toBe(false);
    },
  );

  it("is not taken for kept where nothing was handed over", async () => {
    await expect(allKept(watched("kept"))).resolves.toBe(false);
  });
});
