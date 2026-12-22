import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  forgetStatuses,
  STALE_MS,
  STATUS_MS,
  useStatuses,
} from "../use-statuses";

const server = vi.fn<(address: string) => Promise<Response>>();
const listed = () => Promise.resolve(Response.json({ bot: "working" }));
const hangs = () => new Promise<Response>(() => {});

describe("the statuses a chat list shows", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.stubGlobal("fetch", server);
    server.mockReset();
  });
  afterEach(() => {
    forgetStatuses();
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("says offline for one not listed, and nothing once 90 seconds pass without a read", async () => {
    server.mockImplementation(listed);
    const { result } = renderHook(() => useStatuses(["acme"]));
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(result.current("acme", "bot")).toBe("working");
    expect(result.current("acme", "other")).toBe("offline");
    expect(result.current("beta", "bot")).toBeUndefined();

    // A read that never answers does not keep the last one on show.
    server.mockImplementation(hangs);
    await act(() => vi.advanceTimersByTimeAsync(STATUS_MS));
    expect(result.current("acme", "bot")).toBe("working");
    await act(() => vi.advanceTimersByTimeAsync(STALE_MS));
    expect(result.current("acme", "bot")).toBeUndefined();
  });

  it("says nothing of a cluster's bot that is not listed, not offline", async () => {
    server.mockImplementation(listed);
    const { result } = renderHook(() => useStatuses(["acme"]));
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(
      result.current("acme", "grn:acme/iam/bot/decl-0123456789abcdef"),
    ).toBeUndefined();
    expect(result.current("acme", "grn:acme/iam/bot/1c3d5e7f")).toBe("offline");
  });

  it("reads an organization once for two lists, and a slow one holds back no other", async () => {
    server.mockImplementation((address) =>
      address.endsWith("=slow") ? hangs() : listed(),
    );
    const one = renderHook(() => useStatuses(["slow", "acme"]));
    renderHook(() => useStatuses(["acme"]));
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(server).toHaveBeenCalledTimes(2);
    expect(one.result.current("acme", "bot")).toBe("working");
    expect(one.result.current("slow", "bot")).toBeUndefined();
  });

  it("reads at once when the tab is shown again", async () => {
    server.mockImplementation(listed);
    renderHook(() => useStatuses(["acme"]));
    await act(() => vi.advanceTimersByTimeAsync(0));
    await act(async () => {
      document.dispatchEvent(new Event("visibilitychange"));
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(server).toHaveBeenCalledTimes(2);
  });
});
