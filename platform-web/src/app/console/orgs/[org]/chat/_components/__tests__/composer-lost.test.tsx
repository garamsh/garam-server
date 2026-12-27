import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { Composer } from "../composer";

const server = vi.hoisted(() => ({
  post: vi.fn(),
  read: vi.fn(),
  refresh: vi.fn(),
}));
vi.mock("next/navigation", async (original) => ({
  ...(await original<object>()),
  useRouter: () => ({ refresh: server.refresh }),
}));
vi.mock("@/features/orgs/actions", () => ({
  postChatMessage: server.post,
  replyStore: {
    readReply: async () => "",
    keepReply: async () => {},
    dropReply: async () => {},
  },
}));
vi.mock("../earlier-messages", () => ({ earlierMessages: server.read }));

const lost = () => Promise.reject(new TypeError("network error"));
const holding = (...said: { sender: string; text: string; sentAt: string }[]) =>
  Promise.resolve({ status: "ok", said, next: "" });
const mine = (sentAt: string) => ({ sender: "grn:me", text: "hello", sentAt });
const SEEN = "2026-12-27T10:00:00Z";
const LATER = "2026-12-27T10:00:05Z";

async function send() {
  render(
    <Composer
      org="acme"
      me="grn:me"
      to="grn:bot"
      placeholder="Write"
      after={SEEN}
    />,
  );
  const box = screen.getByRole("textbox");
  fireEvent.change(box, { target: { value: "hello" } });
  fireEvent.keyDown(box, { key: "Enter" });
  await waitFor(() => expect(server.post).toHaveBeenCalled());
  return box;
}

const unconfirmed = () => screen.findByText("Not confirmed as sent");
const sendAgain = () =>
  fireEvent.click(screen.getByRole("button", { name: "Send again" }));

beforeEach(() => {
  vi.resetAllMocks();
  server.post.mockImplementation(lost);
});

describe("a message whose sending was never answered", () => {
  it("counts as sent where the conversation holds it", async () => {
    server.read.mockImplementation(() => holding(mine(LATER)));

    const box = await send();

    await waitFor(() => expect(server.refresh).toHaveBeenCalled());
    expect(screen.queryByText("Not confirmed as sent")).toBeNull();
    expect(box).toHaveValue("");
  });

  it("stands over the box, and is not sent again by itself", async () => {
    // The same words sent before are not this message.
    server.read.mockImplementation(() =>
      holding(mine(SEEN), { sender: "grn:bot", text: "hello", sentAt: LATER }),
    );

    await send();

    expect(await unconfirmed()).toBeVisible();
    expect(screen.getByText("hello")).toBeVisible();
    expect(server.post).toHaveBeenCalledTimes(1);
  });

  it("is sent again at a press, where it is still not there", async () => {
    server.read.mockImplementation(() => holding());
    await send();
    await unconfirmed();
    server.post.mockResolvedValue({ status: "done" });

    sendAgain();

    await waitFor(() => expect(server.post).toHaveBeenCalledTimes(2));
    expect(server.post.mock.calls[1][1].get("body")).toBe("hello");
    await waitFor(() =>
      expect(screen.queryByText("Not confirmed as sent")).toBeNull(),
    );
  });

  it("is not sent at a press where it has arrived since", async () => {
    server.read.mockImplementation(() => holding());
    await send();
    await unconfirmed();
    server.read.mockImplementation(() => holding(mine(LATER)));

    sendAgain();

    await waitFor(() =>
      expect(screen.queryByText("Not confirmed as sent")).toBeNull(),
    );
    expect(server.post).toHaveBeenCalledTimes(1);
  });

  it("is not sent at a press where the conversation cannot be read", async () => {
    server.read.mockImplementation(lost);
    await send();
    await unconfirmed();

    sendAgain();

    await waitFor(() => expect(server.read).toHaveBeenCalledTimes(2));
    expect(server.post).toHaveBeenCalledTimes(1);
    expect(await unconfirmed()).toBeVisible();
  });

  it("is looked for again as the connection returns", async () => {
    server.read.mockImplementation(lost);
    await send();
    await unconfirmed();
    server.read.mockImplementation(() => holding(mine(LATER)));

    window.dispatchEvent(new Event("online"));

    await waitFor(() =>
      expect(screen.queryByText("Not confirmed as sent")).toBeNull(),
    );
  });
});
