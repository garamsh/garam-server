import { Toaster } from "@garam/design/ui/toast";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import { ConsoleMessageToasts } from "@/app/console/_components/message-toasts";

const at = vi.hoisted(() => ({
  path: "/console/orgs/acme/cowork",
  search: "",
  push: vi.fn(),
}));

vi.mock("next/navigation", () => ({
  usePathname: () => at.path,
  useSearchParams: () => new URLSearchParams(at.search),
  useRouter: () => ({ push: at.push }),
}));
const BOT = "grn:acme/iam/serviceaccount/mira";

const unread = (message: string, account = "kim") => ({
  account,
  wanted: true,
  chats: [
    {
      bot: BOT,
      name: "Mira",
      message,
      body: `said ${message}`,
      fromBot: true,
      source: "acme",
    },
  ],
  sources: ["acme"],
});

/**
 * Waits for a read just made to be on the screen. A read that is only
 * made can be drawn together with the one after it, which is then the
 * first look and no news.
 */
const drawn = () =>
  act(() => new Promise<void>((resolve) => setTimeout(resolve)));

/** Draws the notices over reads that answer `first` until told otherwise. */
async function mount(first: string) {
  vi.stubGlobal(
    "matchMedia",
    vi.fn(() => ({
      matches: false,
      addEventListener() {},
      removeEventListener() {},
    })),
  );
  const answered = { last: unread(first) };
  // A body that answers at once, so one turn of the clock in `drawn`
  // is past the whole read.
  const read = vi.fn(async () => {
    const body = answered.last;
    return { ok: true, json: async () => body };
  });
  vi.stubGlobal("fetch", read);
  render(
    <Toaster label="Notices" closeLabel="Close">
      <ConsoleMessageToasts />
    </Toaster>,
  );
  await waitFor(() => expect(read).toHaveBeenCalledTimes(1));
  await drawn();
  // The window is come back to, which reads at once.
  const next = async (message: string, over: { account?: string } = {}) => {
    answered.last = unread(message, over.account);
    const before = read.mock.calls.length;
    act(() => void window.dispatchEvent(new Event("focus")));
    await waitFor(() => expect(read).toHaveBeenCalledTimes(before + 1));
    await drawn();
  };
  return { next };
}

afterEach(() => {
  at.path = "/console/orgs/acme/cowork";
  at.search = "";
  at.push.mockReset();
  vi.unstubAllGlobals();
});

describe("The console's notices of new messages", () => {
  it("tells what is written after the first look, and opens its chat", async () => {
    const { next } = await mount("1");
    expect(screen.queryByText("said 1")).toBeNull();

    await next("2");

    await userEvent.click(await screen.findByText("said 2"));
    expect(at.push).toHaveBeenCalledWith(
      `/console/chat?org=acme&with=${encodeURIComponent(BOT)}`,
    );
  });

  it("tells nothing of the chat on the screen", async () => {
    at.path = "/console/chat";
    at.search = `org=acme&with=${encodeURIComponent(BOT)}`;
    const { next } = await mount("1");

    await next("2");

    expect(screen.queryByText("said 2")).toBeNull();
  });

  it("drops what it told once another account is signed in", async () => {
    const { next } = await mount("1");
    await next("2");
    expect(await screen.findByText("said 2")).toBeVisible();

    await next("3", { account: "lee" });

    await waitFor(() => expect(screen.queryByText("said 2")).toBeNull());
    // What the other account had unread at its first look is not news.
    expect(screen.queryByText("said 3")).toBeNull();
    await next("4", { account: "lee" });
    expect(await screen.findByText("said 4")).toBeVisible();
  });
});
