import { act, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { PresenceBeat } from "@/app/console/_components/presence-beat";
import { LocaleProvider } from "@/lib/messages/locale-context";

const report = vi.hoisted(() => vi.fn());
vi.mock("@/features/orgs/actions", () => ({ reportPresence: report }));

function show(hidden: boolean) {
  Object.defineProperty(document, "visibilityState", {
    configurable: true,
    value: hidden ? "hidden" : "visible",
  });
  document.dispatchEvent(new Event("visibilitychange"));
}

describe("the caller's own presence", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    report.mockReset();
    show(false);
  });
  afterEach(() => {
    vi.useRealTimers();
    window.localStorage.clear();
  });

  const mount = (org = "acme") =>
    render(
      <LocaleProvider locale="en">
        <PresenceBeat org={org} />
      </LocaleProvider>,
    );

  it("reports online at once and again every 45 seconds", () => {
    mount();
    expect(report).toHaveBeenLastCalledWith("acme", "online");
    const first = report.mock.calls.length;
    act(() => {
      vi.advanceTimersByTime(45_000);
    });
    expect(report.mock.calls.length).toBe(first + 1);
    expect(screen.getByRole("img", { name: "Online" })).toBeInTheDocument();
  });

  it("reports away while the tab is hidden and online when it returns", () => {
    mount();
    act(() => show(true));
    expect(report).toHaveBeenLastCalledWith("acme", "away");
    expect(screen.getByRole("img", { name: "Away" })).toBeInTheDocument();
    act(() => show(false));
    expect(report).toHaveBeenLastCalledWith("acme", "online");
  });

  it("does not write away over another tab that is visible", () => {
    window.localStorage.setItem(
      "garam.presence.visible.another-tab",
      String(Date.now()),
    );
    mount();
    report.mockClear();
    act(() => show(true));
    expect(report).not.toHaveBeenCalled();
    expect(screen.getByRole("img", { name: "Away" })).toBeInTheDocument();
  });

  it("writes away once the other tab has been silent for a beat and a half", () => {
    window.localStorage.setItem(
      "garam.presence.visible.another-tab",
      String(Date.now() - 70_000),
    );
    mount();
    act(() => show(true));
    expect(report).toHaveBeenLastCalledWith("acme", "away");
  });

  it("stops reporting when it is unmounted", () => {
    const { unmount } = mount();
    unmount();
    report.mockClear();
    act(() => {
      vi.advanceTimersByTime(120_000);
    });
    expect(report).not.toHaveBeenCalled();
  });
});
