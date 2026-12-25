import { Toaster } from "@garam/design/ui/toast";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import { ConsoleMessageToasts } from "@/app/console/_components/message-toasts";

const at = vi.hoisted(() => ({
  path: "/console/orgs/acme/cowork",
  search: "",
  push: vi.fn(),
  chats: true,
}));

vi.mock("next/navigation", () => ({
  usePathname: () => at.path,
  useSearchParams: () => new URLSearchParams(at.search),
  useRouter: () => ({ push: at.push }),
}));
vi.mock("@/features/auth/actions", () => ({
  readNotifications: async () => ({
    status: "ok",
    notifications: { chats: at.chats, handOffs: true, faults: true },
  }),
}));

const BOT = "grn:acme/iam/serviceaccount/mira";

const unread = (message: string) => ({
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
  const read = vi.fn(async () => Response.json(answered.last));
  vi.stubGlobal("fetch", read);
  render(
    <Toaster label="Notices" closeLabel="Close">
      <ConsoleMessageToasts />
    </Toaster>,
  );
  await waitFor(() => expect(read).toHaveBeenCalledTimes(1));
  // The window is come back to, which reads at once.
  const next = async (message: string) => {
    answered.last = unread(message);
    const before = read.mock.calls.length;
    act(() => void window.dispatchEvent(new Event("focus")));
    await waitFor(() => expect(read).toHaveBeenCalledTimes(before + 1));
    await act(async () => {});
  };
  return { next };
}

afterEach(() => {
  at.path = "/console/orgs/acme/cowork";
  at.search = "";
  at.chats = true;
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

  it("tells nothing where chat notifications are off", async () => {
    at.chats = false;
    const { next } = await mount("1");

    await next("2");

    expect(screen.queryByText("said 2")).toBeNull();
  });
});
