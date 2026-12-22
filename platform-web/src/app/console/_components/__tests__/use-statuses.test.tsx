import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { STALE_MS, STATUS_MS, useStatuses } from "../use-statuses";

const server = vi.hoisted(() => ({ readStatuses: vi.fn() }));
vi.mock("../read-statuses", () => server);

describe("the statuses a chat list shows", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it("says offline for one not listed, and nothing once 90 seconds pass without a read", async () => {
    server.readStatuses.mockResolvedValue({ acme: { bot: "working" } });
    const { result } = renderHook(() => useStatuses(["acme"]));
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(result.current("acme", "bot")).toBe("working");
    expect(result.current("acme", "other")).toBe("offline");
    expect(result.current("beta", "bot")).toBeUndefined();

    server.readStatuses.mockResolvedValue({});
    await act(() => vi.advanceTimersByTimeAsync(STATUS_MS));
    expect(result.current("acme", "bot")).toBe("working");
    await act(() => vi.advanceTimersByTimeAsync(STALE_MS));
    expect(result.current("acme", "bot")).toBeUndefined();
  });
});
