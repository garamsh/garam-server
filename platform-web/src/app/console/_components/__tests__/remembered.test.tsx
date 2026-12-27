import { act, fireEvent, render, screen } from "@testing-library/react";
import { Component } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { watchForNewVersion } from "@/lib/stale-tab";

import { dropPorts } from "../cowork/ports";
import { Refused, SeenReader } from "../loss";
import { forgetScreens, Remembered, watchLoss } from "../remembered";

vi.mock("next/navigation", () => ({
  useRouter: () => ({ refresh: () => {} }),
  usePathname: () => "/console",
}));

const now = () => `${Date.now()}/a`;
const before = () => `${Date.now() - 60_000}/b`;

const view = (words: string) => (
  <>
    <p>{words}</p>
    <input aria-label="note" />
  </>
);

const drawn = (stamp: string, again: () => Promise<React.ReactNode>) => (
  <Remembered stamp={stamp} again={again}>
    {view("as drawn")}
  </Remembered>
);

const answers = (words: string) => vi.fn(async () => view(words));

const settle = () => act(async () => {});

/** A screen read again, then left. */
async function readOnce() {
  const stamp = before();
  render(drawn(stamp, answers("as read since"))).unmount();
  await settle();
  return stamp;
}

afterEach(() => forgetScreens());

describe("a screen the browser remembers", () => {
  it("is not read twice where the server just drew it", async () => {
    const again = answers("as read since");
    render(drawn(now(), again));
    await settle();

    expect(again).not.toHaveBeenCalled();
  });

  it("is read again where it was on show before", async () => {
    const stamp = now();
    render(drawn(stamp, answers("unused"))).unmount();

    render(drawn(stamp, answers("as read since")));

    expect(await screen.findByText("as read since")).toBeInTheDocument();
  });

  it("is read again behind what is being written on it", async () => {
    let answer: (view: React.ReactNode) => void = () => {};
    render(drawn(before(), () => new Promise((done) => void (answer = done))));
    const note = screen.getByRole<HTMLInputElement>("textbox");
    note.value = "half a line";

    await act(async () => answer(view("as read since")));

    expect(screen.getByText("as read since")).toBeInTheDocument();
    expect(screen.getByRole("textbox")).toBe(note);
    expect(note.value).toBe("half a line");
  });

  it.each([
    ["on a loss of access", () => forgetScreens()],
    ["at signing out", () => dropPorts()],
  ])("is forgotten %s", async (_, forget) => {
    const stamp = await readOnce();

    forget();
    render(drawn(stamp, () => new Promise(() => {})));

    expect(screen.getByText("as drawn")).toBeInTheDocument();
  });

  it("keeps nothing of a read that was under way when forgotten", async () => {
    let answer: (view: React.ReactNode) => void = () => {};
    const stamp = before();
    render(
      drawn(stamp, () => new Promise((done) => void (answer = done))),
    ).unmount();

    forgetScreens();
    await act(async () => answer(view("as read since")));
    render(drawn(stamp, () => new Promise(() => {})));

    expect(screen.getByText("as drawn")).toBeInTheDocument();
  });

  it("stays where the read behind it could not be made", async () => {
    const stamp = await readOnce();

    render(drawn(stamp, async () => null));
    await settle();

    expect(screen.getByText("as read since")).toBeInTheDocument();
  });

  it.each([
    ["is refused", <Refused key="refused" />],
    [
      "was read for another person",
      <SeenReader key="other" user="grn:user:ben" />,
    ],
  ])("is forgotten where another %s", async (_, told) => {
    const lost = vi.fn();
    const stop = watchLoss(lost);
    render(<SeenReader user="grn:user:ann" />).unmount();
    const stamp = await readOnce();

    render(told);
    render(drawn(stamp, () => new Promise(() => {})));

    expect(screen.getByText("as drawn")).toBeInTheDocument();
    expect(lost).toHaveBeenCalled();
    stop();
  });

  it("holds only the screens last on show", async () => {
    const first = await readOnce();
    let last = first;
    for (let n = 0; n < 20; n++) {
      last = `${Date.now() - 60_000}/more-${n}`;
      render(drawn(last, answers("as read since"))).unmount();
      await settle();
    }

    const kept = render(drawn(last, () => new Promise(() => {})));
    expect(screen.getByText("as read since")).toBeInTheDocument();
    kept.unmount();
    render(drawn(first, () => new Promise(() => {})));

    expect(screen.getByText("as drawn")).toBeInTheDocument();
  });

  it("loads nothing anew where its own read meets a newer server", async () => {
    const real = window.fetch;
    window.fetch = async () =>
      new Response(null, { headers: { "x-nextjs-action-not-found": "1" } });
    const load = vi.fn();
    watchForNewVersion(load);
    // The press that opened the screen.
    fireEvent.pointerDown(document.body);

    render(
      drawn(before(), async () => {
        await window.fetch("/console");
        return null;
      }),
    );
    await settle();

    expect(load).not.toHaveBeenCalled();
    window.fetch = real;
  });

  it("leaves the screen where it is not there any more", async () => {
    const lost = vi.fn();
    const stop = watchLoss(lost);
    class Boundary extends Component<
      { children: React.ReactNode },
      { failed: boolean }
    > {
      state = { failed: false };
      static getDerivedStateFromError() {
        return { failed: true };
      }
      render() {
        return this.state.failed ? <p>not found</p> : this.props.children;
      }
    }
    vi.spyOn(console, "error").mockImplementation(() => {});

    render(
      <Boundary>
        {drawn(before(), () =>
          Promise.reject(
            Object.assign(new Error("gone"), {
              digest: "NEXT_HTTP_ERROR_FALLBACK;404",
            }),
          ),
        )}
      </Boundary>,
    );

    expect(await screen.findByText("not found")).toBeInTheDocument();
    expect(screen.queryByText("as drawn")).toBeNull();
    // The browser's own copies are dropped too.
    expect(lost).toHaveBeenCalled();
    stop();
    vi.restoreAllMocks();
  });
});
