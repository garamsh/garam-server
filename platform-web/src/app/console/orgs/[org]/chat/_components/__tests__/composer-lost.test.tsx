import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { Composer } from "../composer";

const server = vi.hoisted(() => ({
  post: vi.fn(),
  read: vi.fn(),
  refresh: vi.fn(),
  kept: new Map<string, string>(),
}));
vi.mock("next/navigation", async (original) => ({
  ...(await original<object>()),
  useRouter: () => ({ refresh: server.refresh }),
}));
vi.mock("@/features/orgs/actions", () => ({
  postChatMessage: server.post,
  replyStore: {
    readReply: async (key: string) => server.kept.get(key) ?? "",
    keepReply: async (key: string, text: string) => {
      server.kept.set(key, text);
    },
    dropReply: async (key: string) => {
      server.kept.delete(key);
    },
  },
}));
vi.mock("../earlier-messages", () => ({ earlierMessages: server.read }));

const lost = () => Promise.reject(new TypeError("network error"));
const holding = (...said: { text: string; requestId?: string }[]) =>
  Promise.resolve({ status: "ok", said, next: "" });
const nameSent = (call = 0) =>
  String(server.post.mock.calls[call]![1].get("requestId"));
const mine = () => ({ text: "hello", requestId: nameSent() });

async function send() {
  render(<Composer org="acme" me="grn:me" to="grn:bot" placeholder="Write" />);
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
  server.kept.clear();
  server.post.mockImplementation(lost);
});

describe("a message whose sending was never answered", () => {
  it("counts as sent where the conversation holds it", async () => {
    server.read.mockImplementation(() => holding(mine()));

    const box = await send();

    await waitFor(() => expect(server.refresh).toHaveBeenCalled());
    expect(screen.queryByText("Not confirmed as sent")).toBeNull();
    expect(box).toHaveValue("");
  });

  it("stands over the box, and is not sent again by itself", async () => {
    // The same words under another name are not this message.
    server.read.mockImplementation(() =>
      holding({ text: "hello" }, { text: "hello", requestId: "another" }),
    );

    await send();

    expect(await unconfirmed()).toBeVisible();
    expect(screen.getByText("hello")).toBeVisible();
    expect(server.post).toHaveBeenCalledTimes(1);
  });

  it("is sent again at a press, under the name it was first sent with", async () => {
    server.read.mockImplementation(() => holding());
    await send();
    await unconfirmed();
    server.post.mockResolvedValue({ status: "done" });

    sendAgain();

    await waitFor(() => expect(server.post).toHaveBeenCalledTimes(2));
    expect(server.post.mock.calls[1]![1].get("body")).toBe("hello");
    expect(nameSent(0)).toMatch(/^[0-9a-f]{32}$/);
    expect(nameSent(1)).toBe(nameSent(0));
    await waitFor(() =>
      expect(screen.queryByText("Not confirmed as sent")).toBeNull(),
    );
  });

  it("is sent again at a press where the conversation cannot be read", async () => {
    server.read.mockImplementation(lost);
    await send();
    await unconfirmed();
    server.post.mockResolvedValue({ status: "done" });

    sendAgain();

    await waitFor(() => expect(server.post).toHaveBeenCalledTimes(2));
    expect(nameSent(1)).toBe(nameSent(0));
  });

  it("is looked for again as the connection returns", async () => {
    server.read.mockImplementation(lost);
    await send();
    await unconfirmed();
    server.read.mockImplementation(() => holding(mine()));

    window.dispatchEvent(new Event("online"));

    await waitFor(() =>
      expect(screen.queryByText("Not confirmed as sent")).toBeNull(),
    );
  });

  it("keeps its name where the server's answer says nothing", async () => {
    server.post.mockResolvedValue({ status: "unanswered" });
    server.read.mockImplementation(() => holding());

    await send();

    expect(await unconfirmed()).toBeVisible();
  });

  it("goes under its name when the same words are entered again", async () => {
    server.read.mockImplementation(() => holding());
    const box = await send();
    await unconfirmed();

    fireEvent.change(box, { target: { value: "hello" } });
    fireEvent.keyDown(box, { key: "Enter" });

    await waitFor(() => expect(server.post).toHaveBeenCalledTimes(2));
    expect(nameSent(1)).toBe(nameSent(0));
  });

  it.each([
    ["the same name", [], true],
    ["a new name once edited", ["hello!", "hello"], false],
  ])("goes after a reload under %s", async (_, edits, same) => {
    server.read.mockImplementation(() => holding());
    await send();
    await unconfirmed();
    cleanup();

    render(
      <Composer org="acme" me="grn:me" to="grn:bot" placeholder="Write" />,
    );
    const box = screen.getByRole("textbox");
    await waitFor(() => expect(box).toHaveValue("hello"));
    for (const value of edits) {
      fireEvent.change(box, { target: { value } });
    }
    fireEvent.keyDown(box, { key: "Enter" });

    await waitFor(() => expect(server.post).toHaveBeenCalledTimes(2));
    expect(nameSent(1) === nameSent(0)).toBe(same);
  });
});
