import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import {
  notify,
  notifyFailure,
  Toasts,
} from "@/app/console/_components/cowork/toasts";
import { UNDO_MS } from "@/app/console/_components/undo-toast";

const at = vi.hoisted(() => ({ path: "/console/orgs/acme/cowork" }));

vi.mock("next/navigation", () => ({ usePathname: () => at.path }));

const reverse = (run: () => unknown) => ({
  label: "Undo",
  undoFailed: "That was not undone.",
  run,
});

afterEach(() => {
  at.path = "/console/orgs/acme/cowork";
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe("Cowork's notices", () => {
  it("interrupts with a failure and keeps it until it is closed", () => {
    vi.useFakeTimers();
    render(<Toasts />);

    act(() => notifyFailure("The page was not saved."));
    act(() => vi.advanceTimersByTime(60_000));

    expect(screen.getByRole("alert")).toHaveTextContent(
      "The page was not saved.",
    );
  });

  it("says a refused reverse on the notice that offered it", async () => {
    const user = userEvent.setup();
    render(<Toasts />);

    act(() =>
      notify(
        "Roadmap is in the trash.",
        reverse(() => Promise.reject(new Error("You may not restore it."))),
      ),
    );
    await user.click(screen.getByRole("button", { name: "Undo" }));

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("That was not undone.");
    expect(alert).toHaveTextContent("You may not restore it.");
    expect(screen.queryByText("Roadmap is in the trash.")).toBeNull();
    expect(screen.getAllByRole("button", { name: "Close" })).toHaveLength(1);
  });

  it("ends the offer to reverse by the clock, though nobody looks", () => {
    vi.useFakeTimers();
    vi.spyOn(document, "hasFocus").mockReturnValue(false);
    render(<Toasts />);

    act(() =>
      notify(
        "Roadmap is in the trash.",
        reverse(() => {}),
      ),
    );
    act(() => vi.advanceTimersByTime(UNDO_MS - 1));
    expect(screen.getByRole("button", { name: "Undo" })).toBeInTheDocument();
    act(() => vi.advanceTimersByTime(1));

    expect(screen.queryByRole("button", { name: "Undo" })).toBeNull();
  });

  it("carries no notice into another organization, a late one included", () => {
    const view = render(<Toasts />);
    act(() => notify("Roadmap is in the trash.", undefined, "acme"));
    act(() => notifyFailure("The page was not saved."));

    at.path = "/console/orgs/other/cowork";
    view.rerender(<Toasts />);
    act(() => notify("Budget is restored.", undefined, "acme"));

    expect(screen.queryByText("Roadmap is in the trash.")).toBeNull();
    expect(screen.queryByText("The page was not saved.")).toBeNull();
    expect(screen.queryByText("Budget is restored.")).toBeNull();
  });

  it("is emptied as the console is left", () => {
    const view = render(<Toasts />);
    act(() => notify("Roadmap is in the trash.", undefined, "acme"));

    view.unmount();
    render(<Toasts />);

    expect(screen.queryByText("Roadmap is in the trash.")).toBeNull();
  });
});
