import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import {
  sendWaitingActs,
  useUndo,
  UndoToasts,
  type UndoResult,
} from "@/app/console/_components/undo-toast";

const DELAY = 150;
const ok: UndoResult = { ok: true };

type Deferring = {
  commit?: () => Promise<UndoResult>;
  onUndo?: () => void;
  onSettled?: (result: UndoResult) => void;
};

function Deferrer({ commit, onUndo, onSettled }: Deferring) {
  const { defer } = useUndo();
  return (
    <button
      type="button"
      onClick={() =>
        defer({
          message: "Removing Bob.",
          done: "Bob was removed.",
          failed: "Bob was not removed.",
          commit: commit ?? (async () => ok),
          leaveWith: { path: "/orgs/acme/members/bob" },
          onUndo,
          onSettled,
        })
      }
    >
      Remove
    </button>
  );
}

type Sending = {
  commit?: () => Promise<UndoResult>;
  undo?: () => Promise<UndoResult>;
  onUndo?: () => void;
  onSettled?: (result: UndoResult) => void;
};

function Sender({ commit, undo, onUndo, onSettled }: Sending) {
  const { sendNow } = useUndo();
  return (
    <button
      type="button"
      onClick={() =>
        sendNow({
          message: "Changing Bob.",
          done: "Bob is now admin.",
          failed: "Bob's role was not changed.",
          commit: commit ?? (async () => ok),
          undo: undo ?? (async () => ok),
          onUndo,
          onSettled,
        })
      }
    >
      Change
    </button>
  );
}

function renderToasts(children: React.ReactNode) {
  return render(<UndoToasts delay={DELAY}>{children}</UndoToasts>);
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const away = () => {
  vi.spyOn(document, "hasFocus").mockReturnValue(false);
  act(() => {
    window.dispatchEvent(new Event("blur"));
  });
};
const past = () => new Promise((resolve) => setTimeout(resolve, DELAY * 3));

describe("undo toasts, an act that waits", () => {
  it("sends the act once the delay is out and says it was done", async () => {
    const commit = vi.fn(async () => ok);
    const user = userEvent.setup();
    renderToasts(<Deferrer commit={commit} />);

    await user.click(screen.getByRole("button", { name: "Remove" }));
    expect(screen.getByText("Removing Bob.")).toBeVisible();
    expect(commit).not.toHaveBeenCalled();

    expect(await screen.findByText("Bob was removed.")).toBeVisible();
    expect(commit).toHaveBeenCalledOnce();
  });

  it("sends nothing and gives the row back when the person takes it back", async () => {
    const commit = vi.fn(async () => ok);
    const onUndo = vi.fn();
    const user = userEvent.setup();
    renderToasts(<Deferrer commit={commit} onUndo={onUndo} />);

    await user.click(screen.getByRole("button", { name: "Remove" }));
    await user.click(screen.getByRole("button", { name: "Undo" }));
    await new Promise((resolve) => setTimeout(resolve, DELAY * 2));

    expect(onUndo).toHaveBeenCalledOnce();
    expect(commit).not.toHaveBeenCalled();
    expect(screen.queryByText("Removing Bob.")).toBeNull();
  });

  it("keeps the refusal on screen with a Close that removes it", async () => {
    const onSettled = vi.fn();
    const user = userEvent.setup();
    renderToasts(
      <Deferrer
        commit={async () => ({ ok: false, message: "Bob is the last owner." })}
        onSettled={onSettled}
      />,
    );

    await user.click(screen.getByRole("button", { name: "Remove" }));
    const alert = await screen.findByRole("alert");

    expect(alert).toHaveTextContent("Bob is the last owner.");
    expect(onSettled).toHaveBeenCalledWith({
      ok: false,
      message: "Bob is the last owner.",
    });
    await user.click(screen.getByRole("button", { name: "Close" }));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("says the act was not done where the send itself threw", async () => {
    const user = userEvent.setup();
    renderToasts(
      <Deferrer
        commit={() => Promise.reject(new Error("An unexpected response."))}
      />,
    );

    await user.click(screen.getByRole("button", { name: "Remove" }));

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Bob was not removed.");
    expect(alert).toHaveTextContent("Try again in a moment.");
  });

  it("gives the whole reason, after a title that says the act failed", async () => {
    const user = userEvent.setup();
    renderToasts(
      <Deferrer
        commit={async () => ({ ok: false, message: "Bob is the last owner." })}
      />,
    );

    await user.click(screen.getByRole("button", { name: "Remove" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Bob was not removed.",
    );
    expect(screen.queryByText("Removing Bob.")).toBeNull();
    expect(screen.getByText("Bob is the last owner.")).not.toHaveClass(
      "line-clamp-2",
    );
  });

  it("does not send while the person is not looking at the notice", async () => {
    const commit = vi.fn(async () => ok);
    const user = userEvent.setup();
    renderToasts(<Deferrer commit={commit} />);

    await user.click(screen.getByRole("button", { name: "Remove" }));
    away();
    await past();

    expect(commit).not.toHaveBeenCalled();
  });

  it("sends at once where the notice is closed, and says a refusal", async () => {
    const commit = vi.fn(async () => ({
      ok: false as const,
      message: "Bob is the last owner.",
    }));
    const user = userEvent.setup();
    render(
      <UndoToasts delay={60_000}>
        <Deferrer commit={commit} />
      </UndoToasts>,
    );

    await user.click(screen.getByRole("button", { name: "Remove" }));
    await user.click(screen.getByRole("button", { name: "Close" }));

    expect(commit).toHaveBeenCalledOnce();
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Bob is the last owner.",
    );
  });

  it.each([
    ["the console is left", (leave: () => void) => leave()],
    ["the session is about to end", () => act(() => sendWaitingActs())],
  ])("sends the waiting act once where %s", async (_, go) => {
    const fetchMock = vi.fn(async () => new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", fetchMock);
    const commit = vi.fn(async () => ok);
    const user = userEvent.setup();
    const view = renderToasts(<Deferrer commit={commit} />);

    await user.click(screen.getByRole("button", { name: "Remove" }));
    go(view.unmount);
    await past();

    expect(fetchMock).toHaveBeenCalledOnce();
    expect(commit).not.toHaveBeenCalled();
  });

  it("sends the waiting act as the page goes, by a request that outlives it, and gives up the undo", async () => {
    const fetchMock = vi.fn(async () => new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", fetchMock);
    const commit = vi.fn(async () => ok);
    const user = userEvent.setup();
    renderToasts(<Deferrer commit={commit} />);

    await user.click(screen.getByRole("button", { name: "Remove" }));
    act(() => {
      window.dispatchEvent(new Event("pagehide"));
    });

    expect(fetchMock).toHaveBeenCalledOnce();
    expect(fetchMock).toHaveBeenCalledWith("/api/v1/orgs/acme/members/bob", {
      method: "DELETE",
      keepalive: true,
      credentials: "same-origin",
    });
    // The Server Action is not what the page leaves behind.
    await new Promise((resolve) => setTimeout(resolve, DELAY * 2));
    expect(commit).not.toHaveBeenCalled();
    expect(screen.queryByRole("button", { name: "Undo" })).toBeNull();
  });

  it("sends an act as the page goes once, though the page goes twice", async () => {
    const fetchMock = vi.fn(async () => new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", fetchMock);
    const user = userEvent.setup();
    renderToasts(<Deferrer />);

    await user.click(screen.getByRole("button", { name: "Remove" }));
    act(() => {
      window.dispatchEvent(new Event("pagehide"));
      window.dispatchEvent(new Event("pagehide"));
    });

    expect(fetchMock).toHaveBeenCalledOnce();
  });

  it("sends nothing as the page goes where no act waits any more", async () => {
    const fetchMock = vi.fn(async () => new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", fetchMock);
    const user = userEvent.setup();
    renderToasts(<Deferrer />);

    await user.click(screen.getByRole("button", { name: "Remove" }));
    await screen.findByText("Bob was removed.");
    act(() => {
      window.dispatchEvent(new Event("pagehide"));
    });

    expect(fetchMock).not.toHaveBeenCalled();
  });
});

describe("undo toasts, an act sent at once", () => {
  it("offers Undo after the send and sends the reverse when it is pressed", async () => {
    const commit = vi.fn(async () => ok);
    const undo = vi.fn(async () => ok);
    const onUndo = vi.fn();
    const user = userEvent.setup();
    renderToasts(<Sender commit={commit} undo={undo} onUndo={onUndo} />);

    await user.click(screen.getByRole("button", { name: "Change" }));
    await user.click(await screen.findByRole("button", { name: "Undo" }));

    await waitFor(() => expect(onUndo).toHaveBeenCalledOnce());
    expect(commit).toHaveBeenCalledOnce();
    expect(undo).toHaveBeenCalledOnce();
    expect(screen.queryByText("Bob is now admin.")).toBeNull();
  });

  it("takes Undo away once its time is out and sends no reverse", async () => {
    const undo = vi.fn(async () => ok);
    const user = userEvent.setup();
    renderToasts(<Sender undo={undo} />);

    await user.click(screen.getByRole("button", { name: "Change" }));
    expect(await screen.findByText("Bob is now admin.")).toBeVisible();
    await waitFor(() =>
      expect(screen.queryByText("Bob is now admin.")).toBeNull(),
    );

    expect(screen.queryByRole("button", { name: "Undo" })).toBeNull();
    expect(undo).not.toHaveBeenCalled();
  });

  it("ends the offer by the clock, though the person is not looking", async () => {
    const user = userEvent.setup();
    renderToasts(<Sender />);

    await user.click(screen.getByRole("button", { name: "Change" }));
    await screen.findByText("Bob is now admin.");
    away();
    await past();

    expect(screen.queryByRole("button", { name: "Undo" })).toBeNull();
  });

  it("opens again with the refusal where it was closed while the send was out", async () => {
    let answer!: (result: UndoResult) => void;
    const user = userEvent.setup();
    renderToasts(
      <Sender commit={() => new Promise((resolve) => (answer = resolve))} />,
    );

    await user.click(screen.getByRole("button", { name: "Change" }));
    await user.click(screen.getByRole("button", { name: "Close" }));
    expect(screen.queryByText("Changing Bob.")).toBeNull();
    await act(async () => answer({ ok: false, message: "Only an owner may." }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Only an owner may.",
    );
  });

  it("keeps the refusal of the send with a Close, and offers no Undo for it", async () => {
    const onSettled = vi.fn();
    const user = userEvent.setup();
    renderToasts(
      <Sender
        commit={async () => ({ ok: false, message: "Only an owner may." })}
        onSettled={onSettled}
      />,
    );

    await user.click(screen.getByRole("button", { name: "Change" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Only an owner may.",
    );
    expect(screen.queryByRole("button", { name: "Undo" })).toBeNull();
    expect(onSettled).toHaveBeenCalledWith({
      ok: false,
      message: "Only an owner may.",
    });
  });

  it("says why the reverse failed where permissions changed meanwhile, and leaves the act standing", async () => {
    const onUndo = vi.fn();
    const user = userEvent.setup();
    renderToasts(
      <Sender
        undo={async () => ({
          ok: false,
          message: "You may no longer change an owner.",
        })}
        onUndo={onUndo}
      />,
    );

    await user.click(screen.getByRole("button", { name: "Change" }));
    await user.click(await screen.findByRole("button", { name: "Undo" }));

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("That was not undone.");
    expect(alert).toHaveTextContent("You may no longer change an owner.");
    expect(onUndo).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Close" }));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("says it was not done where the reverse itself threw", async () => {
    const user = userEvent.setup();
    renderToasts(
      <Sender undo={() => Promise.reject(new Error("connection dropped"))} />,
    );

    await user.click(screen.getByRole("button", { name: "Change" }));
    await user.click(await screen.findByRole("button", { name: "Undo" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Try again in a moment.",
    );
  });

  it("sends nothing as the page goes, since the act was sent already", async () => {
    const fetchMock = vi.fn(async () => new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", fetchMock);
    const user = userEvent.setup();
    renderToasts(<Sender />);

    await user.click(screen.getByRole("button", { name: "Change" }));
    await screen.findByText("Bob is now admin.");
    act(() => {
      window.dispatchEvent(new Event("pagehide"));
    });

    expect(fetchMock).not.toHaveBeenCalled();
  });
});

describe("undo toasts, without a provider", () => {
  it("refuses to be used outside one", () => {
    const quiet = vi.spyOn(console, "error").mockImplementation(() => {});
    expect(() => render(<Deferrer />)).toThrow(
      "useUndo needs an UndoToasts provider",
    );
    quiet.mockRestore();
  });
});
