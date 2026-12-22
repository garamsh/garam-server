import { act, render } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { KeepFresh } from "@/app/console/orgs/[org]/chat/_components/keep-fresh";
import { KeepThread } from "@/app/console/orgs/[org]/chat/_components/keep-thread";

const router = vi.hoisted(() => ({ refresh: vi.fn() }));
const read = vi.hoisted(() => ({ newestMessage: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => router }));
vi.mock("@/app/console/orgs/[org]/chat/_components/newest-message", () => read);

const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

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
  read.newestMessage.mockResolvedValue("1");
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

    read.newestMessage.mockResolvedValue("2");
    await pass(2_000);
    expect(router.refresh).toHaveBeenCalledTimes(1);
  });

  it("has one question out at a time", async () => {
    read.newestMessage.mockReturnValue(new Promise(() => {}));
    render(kept());
    await pass(20_000);
    document.dispatchEvent(new Event("visibilitychange"));

    expect(read.newestMessage).toHaveBeenCalledTimes(1);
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

  it("draws again as soon as the server answers where the last redraw failed", async () => {
    const thread = (drawn: "whole" | "failed") => (
      <KeepThread drawn={drawn} latest="1">
        {drawn === "whole" && kept({ waited: null, awaiting: false })}
      </KeepThread>
    );
    const view = render(thread("whole"));
    read.newestMessage.mockResolvedValue(null);
    view.rerender(thread("failed"));
    await pass(10_000);
    expect(read.newestMessage).toHaveBeenCalledTimes(2);
    expect(router.refresh).not.toHaveBeenCalled();

    read.newestMessage.mockResolvedValue("1");
    await pass(5_000);
    expect(router.refresh).toHaveBeenCalledTimes(1);
  });

  it("asks nothing on an older page", async () => {
    render(kept({ latest: null, waited: null, awaiting: false }));
    await pass(60_000);
    expect(read.newestMessage).not.toHaveBeenCalled();
  });

  it("never draws the page on a question that failed, and asks again", async () => {
    read.newestMessage.mockRejectedValueOnce(new Error("offline"));
    read.newestMessage.mockResolvedValue(null);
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
