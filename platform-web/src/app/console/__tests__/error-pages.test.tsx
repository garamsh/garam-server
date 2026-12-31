import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import {
  DetailPageSkeleton,
  ListPageSkeleton,
} from "@/app/console/_components/page-skeletons";
import ConsoleError from "@/app/console/error";
import ConsoleNotFound from "@/app/console/not-found";

describe("console error boundary", () => {
  it("says what happened in words and never the thrown message", () => {
    const error = Object.assign(
      new Error("org not found: grn:root/iam/org/acme"),
      { digest: "1234567890" },
    );
    render(<ConsoleError error={error} retry={() => {}} />);

    expect(screen.getByRole("alert")).toHaveTextContent(
      "This page didn’t load",
    );
    expect(screen.queryByText(/org not found/)).not.toBeInTheDocument();
    // The digest matches the server log, so it is the reference
    // offered.
    expect(screen.getByText("1234567890")).toBeInTheDocument();
  });

  it("tries the segment again", async () => {
    const user = userEvent.setup();
    const retry = vi.fn();
    render(<ConsoleError error={new Error("x")} retry={retry} />);

    expect(retry).not.toHaveBeenCalled();

    await user.click(screen.getByRole("button", { name: "Try again" }));

    expect(retry).toHaveBeenCalledOnce();
    expect(
      screen.getByRole("link", { name: "Your organizations" }),
    ).toHaveAttribute("href", "/console/orgs");
  });
});

describe("a page whose connection was lost while it loaded", () => {
  const offline = () =>
    vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
  const comesBack = () => {
    vi.spyOn(navigator, "onLine", "get").mockReturnValue(true);
    window.dispatchEvent(new Event("online"));
  };

  afterEach(() => void vi.restoreAllMocks());

  it("says so, and loads again by itself once the connection is back", () => {
    offline();
    const retry = vi.fn();
    render(
      <ConsoleError error={new TypeError("network error")} retry={retry} />,
    );

    expect(screen.getByRole("alert")).toHaveTextContent(
      "The connection was lost while it was loading.",
    );
    expect(screen.queryByText(/on our side/)).not.toBeInTheDocument();
    expect(retry).not.toHaveBeenCalled();

    comesBack();
    comesBack();

    expect(retry).toHaveBeenCalledOnce();
  });

  it("loads again at once where the connection is there, and not without end", () => {
    // Long after any screen that failed before this one.
    vi.spyOn(performance, "now").mockReturnValue(performance.now() + 60_000);
    const retry = vi.fn();
    const failed = () => (
      <ConsoleError error={new Error("Connection closed.")} retry={retry} />
    );
    render(failed()).unmount();
    expect(retry).toHaveBeenCalledOnce();

    render(failed());
    expect(retry).toHaveBeenCalledOnce();

    comesBack();
    expect(retry).toHaveBeenCalledTimes(2);
  });

  it.each([
    [
      "an error the server threw",
      Object.assign(new Error("Connection closed."), { digest: "1" }),
    ],
    ["a fault of the page's", new TypeError("x is not a function")],
    [
      "a script a deploy took away",
      Object.assign(new Error("gone"), { name: "ChunkLoadError" }),
    ],
  ])("says nothing of the connection for %s", (_, error) => {
    const retry = vi.fn();
    render(<ConsoleError error={error} retry={retry} />);

    expect(screen.getByRole("alert")).toHaveTextContent("on our side");
    expect(retry).not.toHaveBeenCalled();
  });

  it("takes a script that did not arrive offline for a lost connection", () => {
    offline();
    render(
      <ConsoleError
        error={Object.assign(new Error("gone"), { name: "ChunkLoadError" })}
        retry={() => {}}
      />,
    );

    expect(screen.getByRole("alert")).toHaveTextContent("connection was lost");
  });
});

describe("console not-found page", () => {
  it("covers a page that does not exist and one the caller cannot see", () => {
    render(<ConsoleNotFound />);

    expect(
      screen.getByRole("heading", { name: "Page not found" }),
    ).toBeInTheDocument();
    // Presence: the sentence names both cases ADR-0011 answers alike.
    expect(
      screen.getByText(/doesn’t exist, or you don’t have access/),
    ).toBeInTheDocument();
  });
});

describe("page skeletons", () => {
  it("announce the page as loading", () => {
    render(
      <>
        <ListPageSkeleton />
        <DetailPageSkeleton />
      </>,
    );

    expect(screen.getAllByRole("status", { name: "Loading" })).toHaveLength(2);
  });
});
