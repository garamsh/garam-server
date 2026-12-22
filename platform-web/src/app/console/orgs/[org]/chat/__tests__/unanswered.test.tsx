import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { Unanswered } from "@/app/console/orgs/[org]/chat/_components/unanswered";

const actions = vi.hoisted(() => ({ postChatMessage: vi.fn() }));
vi.mock("@/features/orgs/actions", () => actions);

const SENT = "2026-12-22T09:00:00Z";
const BOT = "grn:acme/iam/bot/loa";

const draw = (props: Partial<React.ComponentProps<typeof Unanswered>> = {}) =>
  render(
    <Unanswered
      org="acme"
      id="m-1"
      to={BOT}
      name="Loa"
      body="**please** build"
      sentAt={SENT}
      now={SENT}
      working
      reason={null}
      settingsHref={null}
      mayPost
      {...props}
    />,
  );

beforeEach(() => {
  actions.postChatMessage.mockReset();
  actions.postChatMessage.mockResolvedValue({ status: "done" });
});
afterEach(() => vi.useRealTimers());

describe("a message with no answer", () => {
  it("shows a working bot at it, and after five minutes says there is none yet", () => {
    vi.useFakeTimers({ now: new Date(SENT) });
    draw();
    expect(screen.getByRole("status")).toHaveTextContent("Waiting for Loa");

    act(() => vi.advanceTimersByTime(5 * 60_000 - 1));
    expect(screen.queryByText("No answer yet.")).toBeNull();
    act(() => vi.advanceTimersByTime(1));

    expect(screen.getByText("No answer yet.")).toBeVisible();
    expect(screen.queryByText("No answer came.")).toBeNull();
    expect(screen.queryByText("Waiting for Loa")).toBeNull();
  });

  it("never shows a bot at work that is not known to be", () => {
    draw({ working: false });

    expect(screen.queryByText("Waiting for Loa")).toBeNull();
    expect(screen.getByRole("status")).toHaveTextContent(/^No answer yet\./);
  });

  it("gives the reason it was handed and leads to the settings", () => {
    draw({
      working: false,
      reason: "This bot has no model set.",
      settingsHref: "/console/orgs/acme/agents/loa",
    });

    expect(
      screen.getByText("No answer yet. This bot has no model set."),
    ).toBeVisible();
    expect(screen.getByRole("link", { name: "Bot settings" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/agents/loa",
    );
  });

  it("sends the message again as it was written, and says a refusal", async () => {
    actions.postChatMessage.mockResolvedValue({
      status: "error",
      message: "Not now.",
    });
    draw({ working: false });

    await userEvent.click(screen.getByRole("button", { name: "Send again" }));

    const sent = actions.postChatMessage.mock.calls[0][1] as FormData;
    expect(Object.fromEntries(sent)).toEqual({
      org: "acme",
      to: BOT,
      body: "**please** build",
      repliedTo: "m-1",
    });
    expect(await screen.findByRole("alert")).toHaveTextContent("Not now.");
  });

  it("offers no sending to a caller who may not post", () => {
    draw({ working: false, mayPost: false });

    expect(screen.queryByRole("button")).toBeNull();
  });

  it("says at once that a passed message got none, with nothing to announce", () => {
    draw({ lost: true });

    expect(screen.getByText("No answer came.")).toBeVisible();
    expect(screen.queryByText("Waiting for Loa")).toBeNull();
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("leaves the waiting to the newest message, and marks its own when late", () => {
    vi.useFakeTimers({ now: new Date(SENT) });
    draw({ quiet: true });

    expect(screen.queryByRole("status")).toBeNull();
    act(() => vi.advanceTimersByTime(5 * 60_000));

    expect(screen.getByText("No answer yet.")).toBeVisible();
    expect(screen.queryByRole("status")).toBeNull();
    expect(
      screen.queryByRole("button"),
      "a queued message is not sent twice",
    ).toBeNull();
  });
});
