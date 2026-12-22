import { act, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { KeepFresh } from "@/app/console/orgs/[org]/chat/_components/keep-fresh";
import {
  ConnectionLost,
  KeepThread,
} from "@/app/console/orgs/[org]/chat/_components/keep-thread";

const router = vi.hoisted(() => ({ refresh: vi.fn() }));
const read = vi.hoisted(() => ({ newestMessage: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => router }));
vi.mock("@/app/console/orgs/[org]/chat/_components/newest-message", () => read);

const ok = (id: string) => ({ status: "ok", id });

/** Lets time pass, drawn again at each second as a browser would. */
async function pass(ms: number) {
  for (let left = ms; left > 0; left -= 1_000) {
    await act(() => vi.advanceTimersByTimeAsync(Math.min(left, 1_000)));
  }
}

const kept = (props: Partial<React.ComponentProps<typeof KeepFresh>> = {}) => (
  <KeepFresh
    org="acme"
    withGrn="grn:x"
    latest="1"
    waited={0}
    awaiting
    {...props}
  />
);

beforeEach(() => {
  router.refresh.mockReset();
  read.newestMessage.mockReset();
  read.newestMessage.mockResolvedValue(ok("1"));
  vi.useFakeTimers();
});
afterEach(() => {
  vi.restoreAllMocks();
  vi.useRealTimers();
});

describe("asking after an open conversation", () => {
  it("asks every two seconds for a minute after a send, then every five", async () => {
    render(kept({ waited: 50_000 }));
    await pass(10_000);
    expect(read.newestMessage).toHaveBeenCalledTimes(5);
    await pass(10_000);
    expect(read.newestMessage).toHaveBeenCalledTimes(7);
    expect(router.refresh).not.toHaveBeenCalled();
  });

  it("asks every thirty where nothing is awaited, and stops once closed", async () => {
    const view = render(kept({ waited: null, awaiting: false }));
    await pass(29_999);
    expect(read.newestMessage).not.toHaveBeenCalled();
    await pass(1);
    expect(read.newestMessage).toHaveBeenCalledTimes(1);

    view.unmount();
    await pass(60_000);
    expect(read.newestMessage).toHaveBeenCalledTimes(1);
  });

  it("draws the page again once something newer was said", async () => {
    render(kept());
    await pass(2_000);
    expect(router.refresh).not.toHaveBeenCalled();

    read.newestMessage.mockResolvedValue(ok("2"));
    await pass(2_000);
    expect(router.refresh).toHaveBeenCalledTimes(1);
  });

  it("has one question out at a time", async () => {
    read.newestMessage.mockReturnValue(new Promise(() => {}));
    render(kept());
    await pass(6_000);
    document.dispatchEvent(new Event("visibilitychange"));

    expect(read.newestMessage).toHaveBeenCalledTimes(1);
  });

  it("gives a question up after seven seconds, one a navigation dropped included", async () => {
    read.newestMessage.mockReturnValueOnce(new Promise(() => {}));
    read.newestMessage.mockResolvedValue(ok("2"));
    render(kept({ waited: null, awaiting: false }));
    await pass(30_000 + 7_000);
    expect(read.newestMessage).toHaveBeenCalledTimes(1);

    await pass(30_000);
    expect(read.newestMessage).toHaveBeenCalledTimes(2);
    expect(router.refresh).toHaveBeenCalledTimes(1);
  });

  it("draws the page again where the conversation is gone", async () => {
    read.newestMessage.mockResolvedValue({ status: "gone" });
    render(kept());
    await pass(2_000);
    expect(router.refresh).toHaveBeenCalledTimes(1);
  });

  it("asks on after a redraw that dropped a question unanswered", async () => {
    read.newestMessage.mockReturnValueOnce(new Promise(() => {}));
    const view = render(kept());
    await pass(2_000);
    expect(read.newestMessage).toHaveBeenCalledTimes(1);

    view.rerender(kept({ waited: 2_000 }));
    await pass(2_000);
    expect(read.newestMessage).toHaveBeenCalledTimes(2);
  });

  describe("where the last redraw failed", () => {
    const thread = (
      drawn: "whole" | "failed",
      props: Partial<React.ComponentProps<typeof KeepFresh>> = {},
    ) => (
      <KeepThread drawn={drawn} view="" latest="1">
        {drawn === "whole" && (
          <>
            {kept({ waited: null, awaiting: false, ...props })}
            <ConnectionLost />
          </>
        )}
      </KeepThread>
    );

    it("draws again as soon as the server answers", async () => {
      const view = render(thread("whole"));
      read.newestMessage.mockResolvedValue({ status: "unanswered" });
      view.rerender(thread("failed"));
      await pass(10_000);
      expect(read.newestMessage).toHaveBeenCalledTimes(2);
      expect(router.refresh).not.toHaveBeenCalled();

      read.newestMessage.mockResolvedValue(ok("1"));
      await pass(5_000);
      expect(router.refresh).toHaveBeenCalledTimes(1);
    });

    it("asks for the page less and less while it goes on failing, to every thirty seconds", async () => {
      const view = render(thread("whole", { waited: 0, awaiting: true }));
      view.rerender(thread("failed"));
      const at: number[] = [];
      const from = Date.now();
      router.refresh.mockImplementation(() => at.push(Date.now() - from));
      await pass(120_000);
      const gaps = at.map((time, i) => time - (at[i - 1] ?? 0));
      expect(gaps.slice(0, 6)).toEqual([
        2_000, 4_000, 8_000, 16_000, 30_000, 30_000,
      ]);

      // Once one succeeds, the next failure starts over.
      view.rerender(thread("whole", { waited: 0, awaiting: true }));
      view.rerender(thread("failed"));
      router.refresh.mockClear();
      await pass(2_000);
      expect(router.refresh).toHaveBeenCalledTimes(1);
    });

    it("says that it is not connected after thirty seconds, until it is", async () => {
      const view = render(thread("whole"));
      view.rerender(thread("failed"));
      await pass(29_999);
      expect(screen.queryByText("Not connected")).toBeNull();
      await pass(1);
      expect(screen.getByRole("status")).toHaveTextContent("Not connected");

      view.rerender(thread("whole"));
      expect(screen.queryByText("Not connected")).toBeNull();
    });

    it("says so too where only the questions go unanswered", async () => {
      render(thread("whole", { waited: 0, awaiting: true }));
      read.newestMessage.mockResolvedValue({ status: "unanswered" });
      await pass(33_000);
      expect(screen.getByText("Not connected")).toBeVisible();

      read.newestMessage.mockResolvedValue(ok("1"));
      await pass(3_000);
      expect(screen.queryByText("Not connected")).toBeNull();
    });
  });

  it("asks nothing on an older page", async () => {
    render(kept({ latest: null, waited: null, awaiting: false }));
    await pass(60_000);
    expect(read.newestMessage).not.toHaveBeenCalled();
  });

  it("never draws the page on a question that failed, and asks again", async () => {
    read.newestMessage.mockRejectedValueOnce(new Error("offline"));
    read.newestMessage.mockResolvedValue({ status: "unanswered" });
    render(kept({ waited: 0 }));
    await pass(40_000);

    expect(read.newestMessage.mock.calls.length).toBeGreaterThan(10);
    expect(router.refresh).not.toHaveBeenCalled();
  });

  it("asks nothing behind another tab, and at once on the way back", async () => {
    const seen = vi
      .spyOn(document, "visibilityState", "get")
      .mockReturnValue("hidden");
    render(kept());
    await pass(20_000);
    expect(read.newestMessage).not.toHaveBeenCalled();

    seen.mockReturnValue("visible");
    document.dispatchEvent(new Event("visibilitychange"));
    expect(read.newestMessage).toHaveBeenCalledTimes(1);
  });
});
