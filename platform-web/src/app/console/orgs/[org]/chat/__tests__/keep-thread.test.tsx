import { act, render, screen } from "@testing-library/react";
import { Component, Suspense } from "react";
import { describe, expect, it, vi } from "vitest";

import { KeepThread } from "@/app/console/orgs/[org]/chat/_components/keep-thread";

class Boundary extends Component<{ children: React.ReactNode }> {
  state = { said: null as string | null };
  static getDerivedStateFromError(error: Error) {
    return { said: error.message };
  }
  render() {
    return this.state.said ?? this.props.children;
  }
}

describe("KeepThread", () => {
  it("shows a partial redraw for a newer message alone", () => {
    const view = render(
      <KeepThread drawn="whole" latest="1">
        first
      </KeepThread>,
    );
    view.rerender(
      <KeepThread drawn="partial" latest="1">
        nameless
      </KeepThread>,
    );
    expect(view.container).toHaveTextContent("first");

    view.rerender(
      <KeepThread drawn="partial" latest="2">
        nameless, newer
      </KeepThread>,
    );
    expect(view.container).toHaveTextContent("nameless, newer");
  });

  it("hands what the page threw to the boundary where nothing is on show", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    const failure = Promise.reject<never>(new Error("boom"));
    failure.catch(() => {});
    await act(async () =>
      render(
        <Boundary>
          <Suspense>
            <KeepThread drawn="failed" latest="" failure={failure} />
          </Suspense>
        </Boundary>,
      ),
    );

    expect(await screen.findByText("boom")).toBeVisible();
    vi.restoreAllMocks();
  });
});
