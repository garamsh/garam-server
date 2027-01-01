import {
  act,
  cleanup,
  fireEvent,
  render as rtlRender,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http, type JsonBodyType } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import {
  HeldAccount,
  HeldConsole,
} from "@/app/console/_components/held-account";
import { OPEN_PALETTE } from "@/app/console/_components/command-palette";
import { KeepPanel } from "@/app/console/orgs/[org]/chat/_components/thread-frame";
import ChatPage from "@/app/console/orgs/[org]/chat/page";
import { renderServerComponent } from "@/testing/render";
import {
  API_URL,
  aliceMembership,
  answerPermissionChecks,
  botConnectorInstallation,
  fieldBot,
} from "@/testing/mocks/handlers";
import { askedBeside } from "@/testing/beside";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";
import { chatCard } from "@/testing/mocks/chat-cards";
import { answerTasks } from "@/testing/mocks/cowork-tasks";
import { answerCowork, coworkPage } from "@/testing/mocks/cowork";

const push = vi.hoisted(() => vi.fn());
const replace = vi.hoisted(() => vi.fn());
const language = vi.hoisted(() => ({ value: "en" as "en" | "ko" }));
vi.mock("@/lib/locale-server", () => ({
  readLocale: async () => language.value,
}));
vi.mock("@/lib/time-zone-server", () => ({ readTimeZone: async () => "UTC" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", async () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  useRouter: () => ({ push, replace, refresh: () => {} }),
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
}));

const ALICE = "grn:root/iam/user/alice";
const BOT = "grn:acme/iam/registered-bot/helper";
const ENG = "grn:acme/iam/group/eng";

const message = (
  id: string,
  sender: string,
  recipient: string,
  body: string,
) => ({
  id,
  kind: "chat",
  sender,
  recipient,
  toGroup: recipient === ENG,
  body,
  sentAt: "2026-12-13T09:00:00Z",
});

const NAMES: Record<string, string> = {
  "grn:acme/iam/group/eng": "Engineering",
  "grn:acme/iam/registered-bot/live": "Live bot",
};

const denied = () => problem(403, "permission_denied", "no");

/** `listMyChats` over what one organization's chat holds. */
const mine = (chat: JsonBodyType) => {
  const read = chat as { conversations: { with: string }[] };
  return HttpResponse.json({
    ...read,
    conversations: read.conversations.map((c) => ({
      org: "acme",
      orgName: "Acme",
      withName: NAMES[c.with],
      teams: [],
      moreTeams: 0,
      ...c,
    })),
  });
};

/** The chat reads of one organization; the registered bots are none. */
function answer(
  chat: JsonBodyType | "denied",
  thread?: JsonBodyType | "denied",
  seen: URL[] = [],
  bots: JsonBodyType[] = [],
) {
  server.use(
    http.get(`${API_URL}/v1/orgs/acme/chat`, ({ request }) => {
      seen.push(new URL(request.url));
      return chat === "denied" ? denied() : HttpResponse.json(chat);
    }),
    // The caller's list holds nothing of an organization whose chat they
    // may not read, and is answered all the same.
    http.get(`${API_URL}/v1/me/chats`, () =>
      mine(chat === "denied" ? { conversations: [], unread: 0 } : chat),
    ),
    http.get(`${API_URL}/v1/orgs/acme/chat/messages`, ({ request }) =>
      (seen.push(new URL(request.url)), thread) === "denied"
        ? denied()
        : HttpResponse.json(thread ?? { messages: [], canPost: true }),
    ),
    http.get(`${API_URL}/v1/orgs/acme/registered-bots`, () =>
      HttpResponse.json({ bots }),
    ),
    http.post(`${API_URL}/v1/orgs/acme/chat/read`, ({ request }) => {
      seen.push(new URL(request.url));
      return new HttpResponse(null, { status: 204 });
    }),
  );
  if (chat === "denied") {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:chat.read" ? "deny" : "allow",
      ),
    );
  }
}

const render = (
  withGrn?: string,
  cursors: { page?: string; new?: string } = {},
) =>
  renderServerComponent(
    ChatPage({
      params: Promise.resolve({ org: "acme" }),
      searchParams: Promise.resolve({ with: withGrn, ...cursors }),
    }),
  );

const bot = (grn: string, name: string, state: string) => ({
  grn,
  orgGrn: "grn:root/iam/org/acme",
  name,
  state,
  startedBy: "owner",
  owner: { grn: ALICE, name: "Alice" },
  createdAt: "2026-12-01T00:00:00Z",
});

const CLUSTER_BOT = "grn:acme/iam/bot/decl-0123456789abcdef";
const clusterBot = {
  grn: CLUSTER_BOT,
  name: "Researcher",
  namespace: "research",
  instance: "grn:acme/iam/instance/5f60710a1b2c3d4e",
  instanceName: "Lab cluster",
};

/** The bots the organization declared on its clusters (ADR-0303). */
function answerClusterBots(bots: JsonBodyType[]) {
  server.use(
    http.get(`${API_URL}/v1/orgs/acme/chat/bots`, () =>
      HttpResponse.json({ bots }),
    ),
  );
}

const botPage = coworkPage({
  id: "p1",
  title: "Payment failures",
  body: "287 failed",
  author: CLUSTER_BOT,
});

// What a test leaves written is kept in the browser for that chat.
afterEach(() => localStorage.clear());

describe("the organization's Chat", () => {
  it("tells a first visitor where to begin", async () => {
    language.value = "en";
    answer({ conversations: [], unread: 0 });
    await render();

    expect(
      screen.getByRole("heading", { level: 1, name: "New chat" }),
    ).toBeInTheDocument();
    // An empty list has nothing to choose from, so it is not asked.
    expect(
      screen.queryByText("Choose a chat from the list."),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("region", { name: "New chat" }),
      "where no chat is open, a new one is offered",
    ).toBeInTheDocument();
  });

  /**
   * A chat with a bot that is gone, listed on the second page only, which is
   * held until `release` is called. `asked` counts the reads of that page.
   */
  function onALaterPage(gone: string, said: JsonBodyType[]) {
    const row = { org: "acme", orgName: "Acme", group: false, unread: 0 };
    const later = { release: () => {}, asked: 0 };
    const held = new Promise<void>((resolve) => (later.release = resolve));
    answer(
      { conversations: [], unread: 0 },
      { messages: said, canPost: false },
    );
    server.use(
      http.get(`${API_URL}/v1/me/chats`, async ({ request }) => {
        if (!new URL(request.url).searchParams.has("pageToken"))
          return HttpResponse.json({
            conversations: [],
            unread: 0,
            nextPageToken: "second",
          });
        later.asked += 1;
        await held;
        return HttpResponse.json({
          conversations: [
            {
              ...row,
              with: gone,
              withName: "Old hand",
              gone: true,
              teams: [],
              moreTeams: 0,
            },
          ],
          unread: 0,
        });
      }),
    );
    return later;
  }

  it("never calls a bot by its identifier, and finds its name on a later page", async () => {
    language.value = "en";
    const gone = "grn:acme/iam/bot/decl-fedcba9876543210";
    const later = onALaterPage(gone, [message("1", ALICE, gone, "hello")]);
    // A title that waits suspends, which React 19 retries in a test only
    // where the render was awaited inside `act`.
    await act(async () => {
      await render(gone);
    });
    const title = screen.getByRole("heading", { level: 1 });
    expect(title).toHaveTextContent(/^Bot$/);

    later.release();

    await waitFor(() => expect(title).toHaveTextContent("Old hand"));
    expect(screen.queryByText(/decl-/)).not.toBeInTheDocument();
  });

  it("does not look through later pages for a chat nothing has been said in", async () => {
    language.value = "en";
    const gone = "grn:acme/iam/bot/decl-fedcba9876543210";
    const later = onALaterPage(gone, []);
    await render(gone);

    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(
      /^Bot$/,
    );
    expect(later.asked).toBe(0);
  });

  it("does not offer an organization whose chat may not be read", async () => {
    language.value = "en";
    answer({ conversations: [], unread: 0 });
    server.use(
      http.get(`${API_URL}/v1/me/chats`, () =>
        HttpResponse.json({
          conversations: [
            {
              org: "acme",
              orgName: "Acme",
              with: BOT,
              group: false,
              unread: 0,
              teams: [],
              moreTeams: 0,
            },
          ],
          unread: 0,
          orgs: ["acme", "beta", "cobalt"].map((org) => ({
            org,
            name: org,
            state: "read",
          })),
        }),
      ),
      http.post(
        `${API_URL}/v1/orgs/:org/permission-checks`,
        async ({ request, params }) => {
          const { checks } = (await request.json()) as {
            checks: { action: string }[];
          };
          return HttpResponse.json({
            results: checks.map((check) => ({
              ...check,
              decision: params.org === "beta" ? "deny" : "allow",
            })),
          });
        },
      ),
    );
    await render();

    const filter = screen.getByRole("group", { name: "Organization" });
    expect(within(filter).queryByRole("button", { name: /beta/ })).toBeNull();
    expect(
      within(filter).getByRole("button", { name: /cobalt/ }),
    ).toBeInTheDocument();
  });

  it("draws the list, not an empty chat, while an organization is unread", async () => {
    language.value = "en";
    answer({ conversations: [], unread: 0 });
    server.use(
      http.get(`${API_URL}/v1/me/chats`, () =>
        HttpResponse.json({
          conversations: [],
          unread: 0,
          orgs: [{ org: "beta", name: "Beta", state: "slow" }],
          nextPageToken: "beta-1",
        }),
      ),
    );
    const checked: string[] = [];
    server.use(
      http.post(
        `${API_URL}/v1/orgs/:org/permission-checks`,
        async ({ request, params }) => {
          checked.push(String(params.org));
          const { checks } = (await request.json()) as {
            checks: { action: string }[];
          };
          return HttpResponse.json({
            results: checks.map((check) => ({ ...check, decision: "allow" })),
          });
        },
      ),
    );
    await render();

    expect(screen.getByText("Couldn't load Beta")).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Try again: Beta" }),
    ).toBeInTheDocument();
    // An organization that was not read is asked nothing about.
    expect(checked).not.toContain("beta");
  });

  it("says the bots were not read instead of saying there is none", async () => {
    answer({ conversations: [], unread: 0 });
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots`, () => HttpResponse.error()),
    );
    await render();

    expect(screen.getByText("Couldn't read the bots.")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Try again" })).toHaveAttribute(
      "href",
      "/console/chat?org=acme",
    );
    expect(screen.queryByText("No bot to chat with yet.")).toBeNull();
  });

  it("says in one line that there is no bot yet, and leads to making one", async () => {
    answer({ conversations: [], unread: 0 });
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
        HttpResponse.json({ bots: [] }),
      ),
    );
    await render();

    expect(screen.getByText("No bot to chat with yet.")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "New bot" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/agents/new",
    );
    expect(
      screen.queryByRole("region", { name: "New chat" }),
    ).not.toBeInTheDocument();
  });

  it("asks to choose a chat, and lists them for a phone, which has no menu on screen", async () => {
    answer({
      conversations: [
        {
          with: ENG,
          group: true,
          last: message("1", BOT, ENG, "**build** is green"),
          unread: 2,
        },
      ],
      unread: 5,
    });
    await render();

    expect(screen.getByText("Choose a chat from the list.")).toBeVisible();
    const list = screen.getByRole("navigation", { name: "Chat list" });
    expect(list.parentElement).toHaveClass("md:hidden");
    const row = within(list).getByRole("link");
    expect(row).toHaveTextContent("Engineering");
    // The mockup's phone list shows no words of a chat.
    expect(row).not.toHaveTextContent("build is green");
    expect(within(row).getByText("2 unread")).toBeInTheDocument();
  });

  const named = (name: string) => ({
    ...clusterBot,
    grn: `grn:acme/iam/registered-bot/${name.split(" ")[0].toLowerCase()}`,
    name,
  });

  const withOne = () => {
    answerClusterBots(["Live bot", "Fresh bot", "Other bot"].map(named));
    answer({
      conversations: [
        {
          with: "grn:acme/iam/registered-bot/live",
          group: false,
          last: message("1", ALICE, "grn:acme/iam/registered-bot/live", "hi"),
          unread: 0,
        },
      ],
      unread: 0,
    });
  };

  it("offers a new chat with every bot, one talked with opening its chat", async () => {
    withOne();
    replace.mockClear();
    await render(undefined, { new: "1" });

    const dialog = screen.getByRole("dialog", { name: "New chat" });
    const start = within(dialog).getByRole("button", { name: "Start chat" });
    expect(start).toBeDisabled();
    await userEvent.click(
      within(dialog).getByRole("radio", { name: /Live bot/ }),
    );
    await userEvent.click(start);
    expect(replace).toHaveBeenCalledWith(
      `/console/chat?org=acme&with=${encodeURIComponent("grn:acme/iam/registered-bot/live")}`,
    );
  });

  it("finds a bot by its name, and starts nothing the search hides", async () => {
    withOne();
    await render(undefined, { new: "1" });

    const dialog = screen.getByRole("dialog", { name: "New chat" });
    await userEvent.click(
      within(dialog).getByRole("radio", { name: /Fresh bot/ }),
    );
    await userEvent.type(
      within(dialog).getByRole("textbox", { name: "To" }),
      "other",
    );
    expect(within(dialog).getAllByRole("radio")).toHaveLength(1);
    expect(
      within(dialog).getByRole("button", { name: "Start chat" }),
    ).toBeDisabled();
  });

  it("goes back to the chat as the new one is given up", async () => {
    withOne();
    replace.mockClear();
    await render(undefined, { new: "1" });

    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(replace).toHaveBeenCalledWith("/console/chat?org=acme");
  });

  it("lists the bots in the pane, over no dialog, where there is no chat yet", async () => {
    answer({ conversations: [], unread: 0 });
    await render(undefined, { new: "1" });

    expect(screen.queryByRole("dialog")).toBeNull();
    expect(
      screen.getByRole("region", { name: "New chat" }),
    ).toBeInTheDocument();
  });

  it("opens the new chat over the chat that is open, and goes back to it", async () => {
    answer({ conversations: [], unread: 0 }, { messages: [], canPost: true });
    replace.mockClear();
    await render(BOT, { new: "1" });

    const dialog = screen.getByRole("dialog", { name: "New chat" });
    await userEvent.click(
      within(dialog).getByRole("button", { name: "Close" }),
    );
    expect(replace).toHaveBeenCalledWith(
      `/console/chat?org=acme&with=${encodeURIComponent(BOT)}`,
    );
  });

  it("opens the palette from the phone's search field", async () => {
    withOne();
    const opened = vi.fn();
    window.addEventListener(OPEN_PALETTE, opened);
    await render();

    await userEvent.click(screen.getByRole("button", { name: /Find/ }));
    expect(opened).toHaveBeenCalled();
    window.removeEventListener(OPEN_PALETTE, opened);
  });

  it("offers no new chat beside a conversation that is open", async () => {
    answer({ conversations: [], unread: 0 }, { messages: [], canPost: true });
    await render(BOT);

    expect(screen.queryByRole("region", { name: "New chat" })).toBeNull();
  });

  it("draws a message as Markdown, with HTML shown as text and no script link", async () => {
    answer(
      {
        conversations: [
          {
            with: BOT,
            group: false,
            last: message("1", BOT, ALICE, "x"),
            unread: 0,
          },
        ],
        unread: 0,
      },
      {
        messages: [
          message(
            "1",
            BOT,
            ALICE,
            "**done** <img src=x onerror=alert(1)> [run](javascript:alert(1)) [docs](https://example.com/a)",
          ),
        ],
        canPost: true,
      },
    );
    await render(BOT);

    const thread = screen.getByRole("log", { name: "Messages" });
    expect(within(thread).getByText("done").closest("strong")).not.toBeNull();
    expect(thread.querySelector('img[src="x"]')).toBeNull();
    expect(thread.textContent).toContain("<img src=x onerror=alert(1)>");
    expect(thread.querySelector('a[href^="javascript"]')).toBeNull();
    expect(within(thread).getByRole("link", { name: "docs" })).toHaveAttribute(
      "href",
      "https://example.com/a",
    );
  });

  it("opens a conversation with its messages and a place to write", async () => {
    answer(
      {
        conversations: [
          {
            with: BOT,
            group: false,
            last: message("2", BOT, ALICE, "done"),
            unread: 1,
          },
        ],
        unread: 1,
      },
      {
        messages: [
          message("1", ALICE, BOT, "please build"),
          message("2", BOT, ALICE, "done"),
        ],
        canPost: true,
      },
    );
    await render(BOT);

    const thread = screen.getByRole("log", { name: "Messages" });
    expect(within(thread).getByText("please build")).toBeInTheDocument();
    expect(within(thread).getByText("done")).toBeInTheDocument();
    expect(within(thread).getByText("You")).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: /helper/ })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Send" })).toBeInTheDocument();
  });

  it("says whose the chat is on one line under the name", async () => {
    const live = "grn:acme/iam/registered-bot/live";
    answer({
      conversations: [{ with: live, group: false, unread: 0 }],
      unread: 0,
    });
    await render(live);

    const head = screen.getByRole("heading", { level: 1 }).closest("header")!;
    const line = within(head).getByText("Acme");
    // The mark and the name stand side by side, in one paragraph.
    expect(line.parentElement?.tagName).toBe("P");
    expect(line.parentElement?.childElementCount).toBe(2);
  });

  it("stars the chat from its head, and keeps the star under the caller", async () => {
    localStorage.clear();
    answer({ conversations: [], unread: 0 });
    const user = userEvent.setup();
    await render(BOT);

    const star = screen.getByRole("button", { name: "Star" });
    expect(star).toHaveAttribute("aria-pressed", "false");
    await user.click(star);
    expect(star).toHaveAttribute("aria-pressed", "true");
    expect(localStorage.getItem(`garam-chat-stars:${ALICE}`)).toBe(
      JSON.stringify([BOT]),
    );
    await user.click(star);
    expect(star).toHaveAttribute("aria-pressed", "false");
  });

  it("offers to make a task from a message where the server holds tasks", async () => {
    answerTasks([]);
    answer(
      { conversations: [], unread: 0 },
      { messages: [message("1", BOT, ALICE, "done")], canPost: true },
    );
    await render(BOT);

    expect(
      await screen.findByRole("button", { name: "Message actions" }),
    ).toBeInTheDocument();
  });

  it("opens a message's menu by a right click on it, which says when it was sent", async () => {
    answerTasks([]);
    answer(
      { conversations: [], unread: 0 },
      { messages: [message("1", BOT, ALICE, "done")], canPost: true },
    );
    await render(BOT);
    await screen.findByRole("button", { name: "Message actions" });

    fireEvent.contextMenu(screen.getByText("done"));

    const menu = await screen.findByRole("menu");
    expect(within(menu).getByText(/^\d\d:\d\d$/)).toBeInTheDocument();
  });

  it("quotes the message chosen to reply to over the box", async () => {
    answer(
      { conversations: [], unread: 0 },
      { messages: [message("1", BOT, ALICE, "done")], canPost: true },
    );
    await render(BOT);

    await userEvent.click(screen.getByRole("button", { name: "Reply" }));

    expect(screen.getByRole("textbox")).toHaveFocus();
    expect(screen.getAllByText("done")).toHaveLength(2);
    await userEvent.click(screen.getByRole("button", { name: "Do not reply" }));
    expect(screen.getAllByText("done")).toHaveLength(1);
  });

  it("draws what a message of the caller's quotes, one the server does not give included", async () => {
    answer(
      { conversations: [], unread: 0 },
      {
        messages: [
          {
            ...message("2", ALICE, BOT, "why?"),
            repliedTo: "0",
            quoted: { sender: BOT, body: "an older answer", again: false },
          },
          { ...message("3", ALICE, BOT, "and this?"), repliedTo: "9" },
          { ...message("4", BOT, ALICE, "because"), repliedTo: "2" },
          // Said again: it quotes what "why?" quotes, loaded or not.
          { ...message("5", ALICE, BOT, "why?"), repliedTo: "2" },
          {
            ...message("6", ALICE, BOT, "since when?"),
            repliedTo: "1",
            quoted: {
              sender: ALICE,
              body: "since when?",
              again: true,
              quoted: { sender: BOT, body: "**the** first\n\nanswer" },
            },
          },
        ],
        canPost: true,
      },
    );
    await render(BOT);

    expect(screen.getAllByText("an older answer")).toHaveLength(2);
    expect(screen.getByText("Reply", { selector: "span" })).toBeInTheDocument();
    expect(screen.getByText("the first answer")).toBeInTheDocument();
    // The bot's answer is not drawn as a quote of what it answers.
    expect(screen.getAllByText("why?")).toHaveLength(2);
  });

  it("says a conversation with nothing said yet", async () => {
    answer({ conversations: [], unread: 0 }, { messages: [], canPost: true });
    await render(BOT);

    expect(screen.getByText("No messages yet.")).toBeInTheDocument();
  });

  it("says a refused read, never an empty chat", async () => {
    answer("denied");
    await render();

    expect(
      screen.getByText("You can't view this organization's chat"),
    ).toBeInTheDocument();
    expect(screen.queryByText("No chat yet.")).toBeNull();
  });

  it("says a conversation that was refused apart from the list", async () => {
    answer({ conversations: [], unread: 0 }, "denied");
    await render(BOT);

    expect(
      screen.getByText("You can't view this organization's chat"),
    ).toBeInTheDocument();
  });

  it("says an unanswered read as unreachable", async () => {
    server.use(
      http.get(`${API_URL}/v1/me/chats`, () => HttpResponse.error()),
      http.get(`${API_URL}/v1/orgs/acme/registered-bots`, () =>
        HttpResponse.json({ bots: [] }),
      ),
    );
    await render();

    expect(screen.queryByText("No chat yet.")).toBeNull();
    expect(screen.getByRole("alert")).toBeInTheDocument();
  });

  it("speaks Korean when the request does", async () => {
    language.value = "ko";
    answer({ conversations: [], unread: 0 });
    await render();

    expect(
      screen.getByRole("heading", { level: 1, name: "새 채팅" }),
    ).toBeInTheDocument();
    language.value = "en";
    expect(screen.getByRole("region", { name: "새 채팅" })).toBeInTheDocument();
  });

  it("asks for the page a token names and links to the older one", async () => {
    const seen: URL[] = [];
    answer(
      { conversations: [], unread: 0 },
      {
        messages: [message("1", BOT, ALICE, "an older word")],
        nextPageToken: "41",
        canPost: true,
      },
      seen,
    );
    await render(BOT, { page: "99" });

    const asked = seen.find((url) => url.pathname.endsWith("/chat/messages"));
    expect(asked?.searchParams.get("pageToken")).toBe("99");
    expect(
      screen.getByRole("link", { name: "Show earlier messages" }),
    ).toHaveAttribute(
      "href",
      `/console/chat?org=acme&with=${encodeURIComponent(BOT)}&page=41`,
    );
    expect(
      screen.getByRole("link", { name: "Back to the latest" }),
    ).toHaveAttribute(
      "href",
      `/console/chat?org=acme&with=${encodeURIComponent(BOT)}`,
    );
  });

  it("offers no earlier page where there is none, and no way back from the latest", async () => {
    answer(
      { conversations: [], unread: 0 },
      { messages: [message("1", BOT, ALICE, "all of it")], canPost: true },
    );
    await render(BOT);

    expect(
      screen.queryByRole("link", { name: "Show earlier messages" }),
    ).toBeNull();
    expect(
      screen.queryByRole("link", { name: "Back to the latest" }),
    ).toBeNull();
  });

  it("reads a chat with someone who is gone but does not offer to write to them", async () => {
    answer(
      { conversations: [], unread: 0 },
      { messages: [message("1", BOT, ALICE, "farewell")], canPost: false },
    );
    await render(BOT);

    expect(screen.getByText("farewell")).toBeInTheDocument();
    expect(screen.getByText(/is no longer here/)).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).toBeNull();
  });

  it("sends nobody to write by mail to a person who left", async () => {
    const LEFT = "grn:root/iam/user/u-left";
    answer(
      { conversations: [], unread: 0 },
      { messages: [message("1", LEFT, ALICE, "farewell")], canPost: false },
    );
    await render(LEFT);

    expect(screen.getByText(/^You can read this chat/)).toBeInTheDocument();
    expect(screen.queryByText(/by mail/)).toBeNull();
  });

  it("offers the composer to a participant who is still here", async () => {
    answer(
      { conversations: [], unread: 0 },
      { messages: [message("1", BOT, ALICE, "hello")], canPost: true },
    );
    await render(BOT);

    expect(screen.getByRole("textbox")).toBeInTheDocument();
    expect(screen.queryByText(/is no longer here/)).toBeNull();
  });

  it("offers the composer only to a caller who may post", async () => {
    answer(
      { conversations: [], unread: 0 },
      { messages: [message("1", BOT, ALICE, "hello")], canPost: true },
    );
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:chat.post" ? "deny" : "allow",
      ),
    );
    await render(BOT);

    expect(screen.getByText("hello")).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).toBeNull();
  });

  describe("a bot's task that failed", () => {
    const failed = (reason: string, alone: boolean, body: string) =>
      answer(
        { conversations: [], unread: 0 },
        {
          messages: [
            message("1", ALICE, CLUSTER_BOT, "report"),
            {
              ...message("2", CLUSTER_BOT, ALICE, body),
              repliedTo: "1",
              failure: { reason, alone },
            },
          ],
          canPost: true,
        },
      );
    const may = (connect: boolean) =>
      server.use(
        answerPermissionChecks((action) =>
          action === "iam:installation.create" && !connect ? "deny" : "allow",
        ),
      );

    it.each([
      ["balanceEmpty", /API credit it runs on is used up/, true],
      ["credentialRefused", /key it runs on was refused/, true],
      ["usageLimit", /reached a usage limit/, false],
    ])(
      "says %s in the console's words, and leads who may to the key",
      async (reason, said, key) => {
        may(true);
        failed(reason, true, "I could not do this.");
        await render(CLUSTER_BOT);

        const thread = screen.getByRole("log", { name: "Messages" });
        expect(within(thread).getByText(said)).toBeInTheDocument();
        expect(within(thread).queryByText("I could not do this.")).toBeNull();
        const link = within(thread).queryByRole("link", {
          name: "Open connectors",
        });
        if (key)
          expect(link).toHaveAttribute("href", "/console/orgs/acme/connectors");
        else expect(link).toBeNull();
      },
    );

    it("tells everyone else whom to tell, under what the bot had said", async () => {
      may(false);
      failed("balanceEmpty", false, "I looked at the report.");
      await render(CLUSTER_BOT);

      const thread = screen.getByRole("log", { name: "Messages" });
      expect(
        within(thread).getByText("I looked at the report."),
      ).toBeInTheDocument();
      expect(
        within(thread).getByText(
          /used up\. Tell your organization’s administrator\./,
        ),
      ).toBeInTheDocument();
      expect(within(thread).queryByRole("link")).toBeNull();
    });

    it("says it in Korean when the request does", async () => {
      language.value = "ko";
      may(true);
      failed("balanceEmpty", true, "I could not do this.");
      await render(CLUSTER_BOT);
      language.value = "en";

      expect(
        screen.getByText("이 봇이 쓰는 API 크레딧이 부족해 답하지 못했습니다."),
      ).toBeInTheDocument();
      expect(
        screen.getByRole("link", { name: "커넥터 열기" }),
      ).toBeInTheDocument();
    });

    it("draws the bot's own sentence for a reason it does not know", async () => {
      failed("laterReason", true, "I could not do this.");
      await render(CLUSTER_BOT);

      expect(screen.getByText("I could not do this.")).toBeInTheDocument();
    });
  });

  it("offers no member's bot, which takes messages at its seat", async () => {
    answer(
      { conversations: [], unread: 0 },
      undefined,
      [],
      [bot("grn:acme/iam/registered-bot/live", "Live bot", "active")],
    );
    answerClusterBots([clusterBot]);
    await render();

    const people = screen.getByRole("list", { name: "Chat with" });
    expect(
      within(people).getByRole("link", { name: /Researcher/ }),
    ).toBeInTheDocument();
    expect(within(people).queryByText("Live bot")).toBeNull();
  });

  it("offers a bot declared on a cluster, named by the place it runs on", async () => {
    answer({ conversations: [], unread: 0 });
    answerClusterBots([clusterBot]);
    await render();

    const link = within(
      screen.getByRole("list", { name: "Chat with" }),
    ).getByRole("link", { name: /Researcher/ });
    expect(link).toHaveTextContent("Lab cluster");
    expect(link).toHaveAttribute(
      "href",
      `/console/chat?org=acme&with=${encodeURIComponent(CLUSTER_BOT)}`,
    );
  });

  it("names a cluster's bot in its chat and offers to write to it", async () => {
    answer(
      { conversations: [], unread: 0 },
      { messages: [message("1", CLUSTER_BOT, ALICE, "ready")], canPost: true },
    );
    answerClusterBots([clusterBot]);
    await render(CLUSTER_BOT);

    expect(
      screen.getByRole("heading", { level: 1, name: "Researcher" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("textbox", { name: "Message Researcher" }),
    ).toBeInTheDocument();
  });

  it("opens the bot's profile from the name in the header, and closes it on Escape, the focus back on the name", async () => {
    const user = userEvent.setup();
    answer(
      { conversations: [], unread: 0 },
      { messages: [message("1", CLUSTER_BOT, ALICE, "ready")], canPost: true },
    );
    answerClusterBots([clusterBot]);
    await render(CLUSTER_BOT);
    const name = screen.getByRole("button", {
      name: "Researcher",
      expanded: false,
    });

    await user.click(name);

    const panel = screen.getByRole("complementary", {
      name: "Profile: Researcher",
    });
    expect(panel).toHaveFocus();
    expect(name).toHaveAttribute("aria-expanded", "true");
    expect(within(panel).getByText("Lab cluster")).toBeVisible();
    expect(
      within(panel).getByRole("link", { name: "Settings" }),
    ).toHaveAttribute(
      "href",
      `/console/orgs/acme/agents/${CLUSTER_BOT.split("/").at(-1)}?tab=settings`,
    );
    // The conversation is already open: the panel does not lead to it.
    expect(within(panel).queryByRole("link", { name: "Chat" })).toBeNull();

    await user.keyboard("{Escape}");

    expect(screen.queryByRole("complementary")).toBeNull();
    expect(name).toHaveFocus();
  });

  it("opens what the bot made beside the chat, a page in the same place, and its settings and back", async () => {
    const user = userEvent.setup();
    const linked = "[Payment failures](node:p1)";
    answer(
      { conversations: [], unread: 0 },
      {
        messages: [message("1", CLUSTER_BOT, ALICE, linked)],
        canPost: true,
      },
    );
    answerClusterBots([clusterBot]);
    server.use(
      http.get(
        `${API_URL}/v1/orgs/acme/cowork/pages/p1`,
        () => HttpResponse.json(botPage),
        { once: true },
      ),
      http.get(`${API_URL}/v1/orgs/acme/cowork/pages/p1`, () =>
        problem(403, "permission_denied", "You may not read this page."),
      ),
    );
    await render(CLUSTER_BOT);
    const toggle = screen.getByRole("button", { name: "This chat" });

    await user.click(toggle);

    const panel = screen.getByRole("complementary", { name: "This chat" });
    expect(panel).toHaveFocus();
    await user.click(
      await within(panel).findByRole("button", { name: /Payment failures/ }),
    );
    expect(await within(panel).findByRole("alert")).toHaveTextContent(
      "Could not read the page",
    );
    expect(
      within(panel).getByRole("link", { name: "Open in Cowork" }),
    ).toHaveAttribute("href", "/console/orgs/acme/cowork/p1");

    await user.click(within(panel).getByRole("button", { name: "Back" }));
    await user.click(
      within(panel).getByRole("button", { name: "Settings of Researcher" }),
    );
    const profile = screen.getByRole("complementary", {
      name: "Profile: Researcher",
    });
    await user.click(within(profile).getByRole("button", { name: "Back" }));
    await user.keyboard("{Escape}");
    await user.click(toggle);
    await user.click(toggle);

    expect(screen.queryByRole("complementary")).toBeNull();
  });

  it("shows the words of a page the bot made in the panel", async () => {
    const user = userEvent.setup();
    answer(
      { conversations: [], unread: 0 },
      {
        messages: [
          message("1", CLUSTER_BOT, ALICE, "[Payment failures](node:p1)"),
        ],
        canPost: true,
      },
    );
    answerClusterBots([clusterBot]);
    answerCowork([botPage]);
    await render(CLUSTER_BOT);

    await user.click(screen.getByRole("button", { name: "This chat" }));
    const panel = screen.getByRole("complementary", { name: "This chat" });
    await user.click(
      await within(panel).findByRole("button", { name: /Payment failures/ }),
    );

    expect(await within(panel).findByText("287 failed")).toBeVisible();
  });

  it("lists only the pages the bot made, and reads older messages for more", async () => {
    const user = userEvent.setup();
    const linking = "[Payment failures](node:p1) [Their plan](node:p2)";
    answer(
      { conversations: [], unread: 0 },
      {
        messages: [message("2", CLUSTER_BOT, ALICE, linking)],
        canPost: true,
      },
    );
    answerClusterBots([clusterBot]);
    answerCowork([
      botPage,
      coworkPage({ id: "p2", title: "Their plan" }),
      coworkPage({ id: "p3", title: "Old board", author: CLUSTER_BOT }),
    ]);
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/chat/messages`, ({ request }) =>
        HttpResponse.json(
          new URL(request.url).searchParams.has("pageToken")
            ? {
                messages: [
                  message("1", CLUSTER_BOT, ALICE, "[Old board](node:p3)"),
                ],
                canPost: true,
              }
            : {
                messages: [message("2", CLUSTER_BOT, ALICE, linking)],
                canPost: true,
                nextPageToken: "older",
              },
        ),
      ),
    );
    await render(CLUSTER_BOT);

    await user.click(screen.getByRole("button", { name: "This chat" }));
    const panel = screen.getByRole("complementary", { name: "This chat" });
    await within(panel).findByRole("button", { name: /Payment failures/ });
    await user.click(
      await within(panel).findByRole("button", { name: "Show earlier" }),
    );

    expect(
      await within(panel).findByRole("button", { name: /Old board/ }),
    ).toBeVisible();
    expect(
      within(panel).queryByRole("button", { name: /Their plan/ }),
    ).toBeNull();
  });

  it("says where a canvas is read and that a page is empty, and Escape still closes", async () => {
    const user = userEvent.setup();
    answer(
      { conversations: [], unread: 0 },
      {
        messages: [
          message("1", CLUSTER_BOT, ALICE, "[Board](node:p3) [Memo](node:p4)"),
        ],
        canPost: true,
      },
    );
    answerClusterBots([clusterBot]);
    answerCowork([
      coworkPage({
        id: "p3",
        title: "Board",
        kind: "canvas",
        author: CLUSTER_BOT,
      }),
      coworkPage({ id: "p4", title: "Memo", author: CLUSTER_BOT }),
    ]);
    await render(CLUSTER_BOT);

    await user.click(screen.getByRole("button", { name: "This chat" }));
    const panel = screen.getByRole("complementary", { name: "This chat" });
    await user.click(
      await within(panel).findByRole("button", { name: /Board/ }),
    );
    expect(
      await within(panel).findByText(
        "This cannot be shown here. Open it in Cowork.",
      ),
    ).toBeVisible();
    await user.click(within(panel).getByRole("button", { name: "Back" }));
    expect(panel).toHaveFocus();
    await user.click(within(panel).getByRole("button", { name: /Memo/ }));
    expect(
      await within(panel).findByText("Nothing is written yet."),
    ).toBeVisible();
    await user.keyboard("{Escape}");

    expect(screen.queryByRole("complementary")).toBeNull();
  });

  it.each([
    ["claude-code", 1],
    ["codex", 0],
  ])(
    "keeps the suggestion's setting in the bot's settings, for an engine that suggests: %s",
    async (engine, boxes) => {
      const user = userEvent.setup();
      answer(
        { conversations: [], unread: 0 },
        { messages: [], canPost: true, suggest: true },
      );
      answerClusterBots([
        { ...clusterBot, ai: { engine, reportedBy: "declaration" } },
      ]);
      await render(CLUSTER_BOT);
      await user.click(screen.getByRole("button", { name: "This chat" }));
      const setting = { name: "Suggest what to say next" };
      expect(screen.queryByRole("checkbox", setting)).toBeNull();

      await user.click(
        screen.getByRole("button", { name: "Settings of Researcher" }),
      );

      expect(screen.queryAllByRole("checkbox", setting)).toHaveLength(boxes);
    },
  );

  it("keeps the panel open at its first view in another bot's chat", async () => {
    const user = userEvent.setup();
    answer(
      { conversations: [], unread: 0 },
      { messages: [], canPost: true },
      [],
      [bot(BOT, "Helper", "active")],
    );
    answerClusterBots([clusterBot]);
    const chat = async (withGrn: string) => (
      <KeepPanel>
        {await ChatPage({
          params: Promise.resolve({ org: "acme" }),
          searchParams: Promise.resolve({ with: withGrn }),
        })}
      </KeepPanel>
    );
    const { rerender } = rtlRender(await chat(CLUSTER_BOT));

    await user.click(screen.getByRole("button", { name: "This chat" }));
    rerender(await chat(BOT));

    expect(
      screen.getByRole("complementary", { name: "This chat" }),
    ).toHaveTextContent("Settings of Helper");
  });

  it("puts the panel in the address, so Back closes it and not the chat", async () => {
    const user = userEvent.setup();
    answer({ conversations: [], unread: 0 }, { messages: [], canPost: true });
    answerClusterBots([clusterBot]);
    await render(CLUSTER_BOT);

    await user.click(screen.getByRole("button", { name: "This chat" }));
    expect(window.location.search).toBe("?panel=chat");
    act(() => window.history.back());

    await waitFor(() => expect(screen.queryByRole("complementary")).toBeNull());
  });

  it("stands the panel the address names, as after a reload", async () => {
    window.history.replaceState(null, "", "?panel=chat");
    answer({ conversations: [], unread: 0 }, { messages: [], canPost: true });
    answerClusterBots([clusterBot]);
    await render(CLUSTER_BOT);

    expect(
      await screen.findByRole("complementary", { name: "This chat" }),
    ).toBeInTheDocument();
  });

  it("widens the panel by the keyboard and keeps the width", async () => {
    const user = userEvent.setup();
    answer({ conversations: [], unread: 0 }, { messages: [], canPost: true });
    answerClusterBots([clusterBot]);
    await render(CLUSTER_BOT);

    await user.click(screen.getByRole("button", { name: "This chat" }));
    const edge = screen.getByRole("separator", { name: "Panel width" });
    fireEvent.keyDown(edge, { key: "ArrowLeft" });

    expect(edge).toHaveAttribute("aria-valuenow", "416");
    expect(localStorage.getItem("garam-chat-panel-width")).toBe("416");
  });

  it("opens a registered bot's profile with its presence and owner, and no Chat button", async () => {
    const user = userEvent.setup();
    answer(
      { conversations: [], unread: 0 },
      { messages: [message("1", BOT, ALICE, "hello")], canPost: true },
      [],
      [bot(BOT, "Helper", "active")],
    );
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/presence`, () =>
        HttpResponse.json({
          entries: [
            { who: BOT, status: "online", seenAt: "2026-12-13T09:00:00Z" },
          ],
        }),
      ),
    );
    await render(BOT);

    await user.click(screen.getByRole("button", { name: "Helper" }));

    const panel = screen.getByRole("complementary", {
      name: "Profile: Helper",
    });
    expect(within(panel).getByText("Online")).toBeVisible();
    expect(within(panel).getAllByText("Owner's PC").length).toBeGreaterThan(0);
    expect(within(panel).getByText("Alice")).toBeVisible();
    expect(within(panel).queryByRole("link", { name: "Chat" })).toBeNull();
  });

  it("says a registered bot is not checked where presence could not be read", async () => {
    const user = userEvent.setup();
    answer(
      { conversations: [], unread: 0 },
      { messages: [message("1", BOT, ALICE, "hello")], canPost: true },
      [],
      [bot(BOT, "Helper", "active")],
    );
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/presence`, () => HttpResponse.error()),
    );
    await render(BOT);

    await user.click(screen.getByRole("button", { name: "Helper" }));

    expect(screen.getByRole("complementary")).toHaveTextContent("Not checked");
  });

  it("opens an operator's bot's profile with its state and a Settings button", async () => {
    const user = userEvent.setup();
    const grn = "grn:acme/iam/bot/1c3d5e7f90a2b4c6";
    answer(
      { conversations: [], unread: 0 },
      { messages: [message("1", grn, ALICE, "hello")], canPost: true },
    );
    await render(grn);

    await user.click(screen.getByRole("button", { name: "1c3d5e7f90a2b4c6" }));

    const panel = screen.getByRole("complementary");
    expect(panel).toHaveTextContent("Setup failed");
    expect(panel).toHaveTextContent("Nothing runs it now.");
    expect(
      within(panel).getByRole("link", { name: "Settings" }),
    ).toHaveAttribute("href", "/console/orgs/acme/agents/1c3d5e7f90a2b4c6");
    expect(within(panel).queryByRole("link", { name: "Chat" })).toBeNull();
  });

  it("starts another conversation with its profile closed, and a return to the first does not reopen it", async () => {
    const user = userEvent.setup();
    answer(
      { conversations: [], unread: 0 },
      { messages: [message("1", CLUSTER_BOT, ALICE, "ready")], canPost: true },
    );
    answerClusterBots([clusterBot]);
    const { rerender } = await render(CLUSTER_BOT);
    await user.click(screen.getByRole("button", { name: "Researcher" }));
    expect(screen.getByRole("complementary")).toBeVisible();

    // The other conversation, then back to the first.
    for (const withGrn of [ALICE, CLUSTER_BOT]) {
      // A link to a chat carries no panel.
      window.history.replaceState(null, "", "?");
      rerender(
        await ChatPage({
          params: Promise.resolve({ org: "acme" }),
          searchParams: Promise.resolve({ with: withGrn }),
        }),
      );
      expect(screen.queryByRole("complementary")).toBeNull();
    }
    expect(
      screen.getByRole("button", { name: "Researcher", expanded: false }),
    ).toBeVisible();
  });

  it("gives a person's header no profile to open", async () => {
    answer(
      { conversations: [], unread: 0 },
      { messages: [message("1", ALICE, ALICE, "note")], canPost: true },
    );
    await render(ALICE);

    expect(screen.queryByRole("button", { expanded: false })).toBeNull();
  });

  it("still offers the agents where a cluster's bots were not answered", async () => {
    answer({ conversations: [], unread: 0 });
    server.use(http.get(`${API_URL}/v1/orgs/acme/chat/bots`, () => denied()));
    await render();

    expect(
      within(screen.getByRole("list", { name: "Chat with" })).getByRole(
        "link",
        { name: /1c3d5e7f90a2b4c6/ },
      ),
    ).toBeInTheDocument();
  });

  it("marks the conversation read up to the last message it showed", async () => {
    const seen: URL[] = [];
    answer(
      {
        conversations: [
          {
            with: BOT,
            group: false,
            last: message("2", BOT, ALICE, "two"),
            unread: 2,
          },
        ],
        unread: 2,
      },
      {
        messages: [
          message("1", BOT, ALICE, "one"),
          message("2", BOT, ALICE, "two"),
        ],
        canPost: true,
      },
      seen,
    );
    await render(BOT);

    await waitFor(() => {
      const read = seen.find((url) => url.pathname.endsWith("/chat/read"));
      expect(read?.searchParams.get("upTo")).toBe("2");
      expect(read?.searchParams.get("with")).toBe(BOT);
    });
  });

  it("marks nothing for a conversation with nothing unread", async () => {
    const seen: URL[] = [];
    answer(
      {
        conversations: [
          {
            with: BOT,
            group: false,
            last: message("1", BOT, ALICE, "one"),
            unread: 0,
          },
        ],
        unread: 0,
      },
      { messages: [message("1", BOT, ALICE, "one")], canPost: true },
      seen,
    );
    await render(BOT);
    await screen.findByText("one");

    expect(seen.some((url) => url.pathname.endsWith("/chat/read"))).toBe(false);
  });

  it("offers a bot and never a member to start a chat with", async () => {
    answer({ conversations: [], unread: 0 });
    answerClusterBots([clusterBot]);
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        HttpResponse.json([
          aliceMembership,
          {
            ...aliceMembership,
            userGrn: "grn:root/iam/user/bob",
            nickname: "Bob",
          },
        ]),
      ),
    );
    await render();

    const people = screen.getByRole("list", { name: "Chat with" });
    expect(
      within(people).getByRole("link", { name: /Researcher/ }),
    ).toBeInTheDocument();
    expect(within(people).queryByText("Bob")).toBeNull();
  });

  it("reads a group's chat and says that a chat is with a bot", async () => {
    answer(
      { conversations: [], unread: 0 },
      { messages: [message("1", BOT, ENG, "release at five")], canPost: true },
    );
    await render(ENG);

    expect(screen.getByText("release at five")).toBeInTheDocument();
    expect(screen.getByText(/A chat is with a bot/)).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).toBeNull();
  });

  describe("with a message of the caller's unanswered", () => {
    const asked = (sentAt: string, to = CLUSTER_BOT) => ({
      messages: [{ ...message("1", ALICE, to, "are you there"), sentAt }],
      canPost: true,
    });
    const none = { conversations: [], unread: 0 };
    const NOW = () => new Date().toISOString();
    const LONG_AGO = "2026-12-13T09:00:00Z";

    /** What the place says of the bot, and how it is declared. */
    function answerBot(
      status: "True" | "False",
      agent: JsonBodyType,
      reason = "Stopped",
    ) {
      // Declared on the place whose declaration is answered below.
      answerClusterBots([
        { ...clusterBot, instance: "grn:acme/iam/instance/i-1a2b3c" },
      ]);
      const id = "decl-0123456789abcdef";
      server.use(
        http.get(`${API_URL}/v1/orgs/acme/installations`, () =>
          HttpResponse.json([
            { ...botConnectorInstallation, botHosting: true },
          ]),
        ),
        http.get(`${API_URL}/v1/orgs/acme/bots/${id}/availability`, () =>
          HttpResponse.json(
            status === "True"
              ? { status, reason: "Reporting" }
              : { status, reason },
          ),
        ),
        http.get(
          `${API_URL}/v1/orgs/acme/installations/garam-bot-connector/instances/i-1a2b3c/declarations/${id}`,
          () =>
            HttpResponse.json({
              id,
              instance: "grn:acme/iam/instance/i-1a2b3c",
              generation: 1,
              object: { kind: "Bot", spec: { agent } },
              createdAt: LONG_AGO,
              updatedAt: LONG_AGO,
            }),
        ),
      );
    }

    it("shows a working bot at a message just sent", async () => {
      answer(none, asked(NOW()));
      answerBot("True", { harness: "claude-code", paidKeys: true });
      await render(CLUSTER_BOT);

      expect(screen.getByText("Waiting for Researcher")).toBeInTheDocument();
      expect(screen.queryByText(/No answer/)).toBeNull();
    });

    it("waits for a bot that is starting as for a working one", async () => {
      answer(none, asked(NOW()));
      answerBot("False", { paidKeys: true }, "Starting");
      await render(CLUSTER_BOT);

      expect(screen.getByText("Waiting for Researcher")).toBeInTheDocument();
      expect(
        screen.queryByRole("button", { name: "Send again" }),
        "what is on its way is not sent twice",
      ).toBeNull();
    });

    it.each([
      [
        "whose setup its cluster applied",
        "NotReported",
        [{ outcome: "applied" }],
      ],
      ["its cluster has not reported", "NotReported", []],
      ["whose cluster's report has gone stale", "ReportStale", []],
    ])(
      "waits at a message just sent for a bot %s",
      async (_, reason, outcomes) => {
        answer(none, asked(NOW()));
        answerBot("True", { harness: "claude-code", paidKeys: true });
        const id = "decl-0123456789abcdef";
        const place = `${API_URL}/v1/orgs/acme/installations/garam-bot-connector/instances/i-1a2b3c`;
        server.use(
          http.get(`${API_URL}/v1/orgs/acme/bots/${id}/availability`, () =>
            HttpResponse.json({ status: "Unknown", reason }),
          ),
          http.get(
            `${API_URL}/v1/orgs/acme/installations/garam-bot-connector/instances`,
            () => HttpResponse.json([fieldBot]),
          ),
          http.get(`${place}/report`, () =>
            HttpResponse.json({
              lastContactAt: LONG_AGO,
              report: {
                declarations: outcomes.map((o) => ({
                  id,
                  generation: 1,
                  ...o,
                })),
              },
            }),
          ),
          http.get(`${place}/declarations`, () =>
            HttpResponse.json({
              declarations: [
                {
                  id,
                  instance: "grn:acme/iam/instance/i-1a2b3c",
                  generation: 1,
                  object: { kind: "Bot", metadata: { name: "researcher" } },
                  createdAt: LONG_AGO,
                  updatedAt: LONG_AGO,
                },
              ],
            }),
          ),
        );
        await render(CLUSTER_BOT);

        expect(screen.getByText("Waiting for Researcher")).toBeInTheDocument();
        expect(screen.queryByText(/No answer/)).toBeNull();
      },
    );

    it("says a bot has no model where its declaration lets it use none", async () => {
      answer(none, asked(NOW()));
      answerBot("True", { harness: "claude-code" });
      await render(CLUSTER_BOT);

      expect(
        screen.getByText("No answer yet. This bot has no model set."),
      ).toBeVisible();
      expect(
        screen.getByRole("button", { name: "Send again" }),
      ).toBeInTheDocument();
      expect(
        screen.queryByRole("link", { name: "Bot settings" }),
        "a cluster's bot has no page of its own to lead to",
      ).toBeNull();
    });

    it("says no more than that there is no answer yet where the server tells nothing", async () => {
      answer(none, asked(LONG_AGO));
      answerBot("True", { harness: "claude-code", paidKeys: true });
      await render(CLUSTER_BOT);

      expect(screen.getByText(/No answer/)).toHaveTextContent(
        /^No answer yet\.$/,
      );
    });

    it("says nothing under a message the bot answered", async () => {
      answer(none, {
        messages: [
          message("1", ALICE, CLUSTER_BOT, "are you there"),
          { ...message("2", CLUSTER_BOT, ALICE, "yes"), repliedTo: "1" },
        ],
        canPost: true,
      });
      answerBot("False", {});
      await render(CLUSTER_BOT);

      expect(screen.queryByText(/No answer/)).toBeNull();
      expect(within(screen.getByRole("log")).queryByRole("status")).toBeNull();
    });

    it("keeps each unanswered message's own mark under it, past later answers", async () => {
      answer(none, {
        messages: [
          message("1", ALICE, CLUSTER_BOT, "first"),
          message("2", ALICE, CLUSTER_BOT, "second"),
          message("3", ALICE, CLUSTER_BOT, "third"),
          { ...message("4", CLUSTER_BOT, ALICE, "done"), repliedTo: "3" },
        ],
        canPost: true,
      });
      answerBot("True", { harness: "claude-code", paidKeys: true });
      await render(CLUSTER_BOT);

      const marks = screen.getAllByText("No answer came.");
      expect(marks).toHaveLength(2);
      expect(
        screen.getAllByRole("button", { name: "Send again" }),
      ).toHaveLength(2);
      const items = within(screen.getByRole("log")).getAllByRole("listitem");
      const at = (text: string) =>
        items.findIndex((item) => item.textContent?.includes(text));
      expect(marks[0].closest("li")).toBe(items[at("first") + 1]);
      expect(marks[1].closest("li")).toBe(items[at("second") + 1]);
    });

    it.each([
      ["busy with an earlier one", "True"],
      ["that is off", "False"],
    ] as const)(
      "says of messages queued for a bot %s that there is no answer yet, and offers to send only the newest",
      async (_, status) => {
        answer(none, {
          messages: ["first", "second", "third"].map((body, at) => ({
            ...message(String(at + 1), ALICE, CLUSTER_BOT, body),
            sentAt: LONG_AGO,
          })),
          canPost: true,
        });
        answerBot(status, { harness: "claude-code", paidKeys: true });
        await render(CLUSTER_BOT);

        expect(screen.getAllByText(/No answer yet/)).toHaveLength(3);
        expect(screen.queryByText(/No answer came/)).toBeNull();
        const send = screen.getByRole("button", { name: "Send again" });
        expect(send.closest("li")?.previousElementSibling).toHaveTextContent(
          "third",
        );
      },
    );

    it("takes another bot's one answer naming no message as answering all before it", async () => {
      answer(
        none,
        {
          messages: [
            message("1", ALICE, BOT, "first"),
            message("2", ALICE, BOT, "second"),
            message("3", BOT, ALICE, "both done"),
          ],
          canPost: true,
        },
        [],
        [bot(BOT, "Helper", "active")],
      );
      await render(BOT);

      expect(screen.queryByText(/No answer/)).toBeNull();
    });

    it("takes the mark off a message once it was sent again", async () => {
      answer(none, {
        messages: [
          message("1", ALICE, CLUSTER_BOT, "are you there"),
          {
            ...message("2", ALICE, CLUSTER_BOT, "are you there"),
            repliedTo: "1",
            quoted: { sender: ALICE, body: "are you there", again: true },
          },
          { ...message("3", CLUSTER_BOT, ALICE, "yes"), repliedTo: "2" },
        ],
        canPost: true,
      });
      answerBot("True", { harness: "claude-code", paidKeys: true });
      await render(CLUSTER_BOT);

      expect(screen.queryByText(/No answer/)).toBeNull();
    });

    it("gives an offline bot's state as the reason", async () => {
      answer(none, asked(NOW(), BOT), [], [bot(BOT, "Helper", "active")]);
      server.use(
        http.get(`${API_URL}/v1/orgs/acme/presence`, () =>
          HttpResponse.json({ entries: [] }),
        ),
      );
      await render(BOT);

      expect(screen.getByText("No answer yet. Status: Offline.")).toBeVisible();
    });
  });

  describe("read again while it is open", () => {
    const said = (...bodies: string[]) => ({
      messages: bodies.map((body, at) =>
        message(String(at + 1), CLUSTER_BOT, ALICE, body),
      ),
      canPost: true,
    });
    const page = (token?: string) =>
      ChatPage({
        params: Promise.resolve({ org: "acme" }),
        searchParams: Promise.resolve({ with: CLUSTER_BOT, page: token }),
      });

    /** The place says the bot is working. */
    const working = () => {
      answerClusterBots([clusterBot]);
      server.use(
        http.get(
          `${API_URL}/v1/orgs/acme/bots/decl-0123456789abcdef/availability`,
          () => HttpResponse.json({ status: "True", reason: "Reporting" }),
        ),
      );
    };

    async function open() {
      answer({ conversations: [], unread: 0 }, said("ready"));
      working();
      const view = await render(CLUSTER_BOT);
      await userEvent.type(screen.getByRole("textbox"), "half written");
      return {
        redraw: async (token?: string) => view.rerender(await page(token)),
      };
    }

    it.each([
      ["the messages answer 500", "/v1/orgs/acme/chat/messages", 500],
      ["the messages answer 503", "/v1/orgs/acme/chat/messages", 503],
      ["the session answers 500", "/v1/me", 500],
      ["the session answers 503", "/v1/me", 503],
    ])(
      "keeps what is on show and what is being written where %s, and goes on after it",
      async (_, path, status) => {
        vi.spyOn(console, "error").mockImplementation(() => {});
        const { redraw } = await open();
        server.use(
          http.get(`${API_URL}${path}`, () => problem(status, "x", "down")),
        );
        await redraw();

        expect(screen.getByText("ready")).toBeVisible();
        expect(screen.getByRole("textbox")).toHaveValue("half written");
        expect(screen.queryByRole("alert")).toBeNull();

        server.resetHandlers();
        answer({ conversations: [], unread: 0 }, said("ready", "and done"));
        working();
        await redraw();
        expect(screen.getByText("and done")).toBeVisible();
        expect(screen.getByRole("textbox")).toHaveValue("half written");
        vi.restoreAllMocks();
      },
    );

    it.each([
      [
        "a refusal nobody expects",
        () => problem(422, "invalid_argument", "no"),
      ],
      ["an answer of another shape", () => HttpResponse.json({ bots: "?" })],
    ])("hides no %s behind what was on show", async (_, reply) => {
      const { redraw } = await open();
      server.use(http.get(`${API_URL}/v1/orgs/acme/chat/bots`, reply));

      await expect(redraw()).rejects.toThrow();
    });

    it("says that an older page was not read, and keeps what is being written", async () => {
      const { redraw } = await open();
      server.use(
        http.get(`${API_URL}/v1/orgs/acme/chat/messages`, () =>
          HttpResponse.error(),
        ),
        http.get(`${API_URL}/v1/me/chats`, () => HttpResponse.error()),
      );
      await redraw("41");

      expect(screen.getByRole("alert")).toHaveTextContent(
        "Cannot reach the API",
      );
      expect(screen.queryByText("ready")).toBeNull();
      expect(
        screen.getByRole("link", { name: "Back to the latest" }),
      ).toBeVisible();
      expect(screen.getByRole("textbox")).toHaveValue("half written");
    });

    it("shows a newer message where the list of chats was not read", async () => {
      const { redraw } = await open();
      answer({ conversations: [], unread: 0 }, said("ready", "and done"));
      server.use(
        http.get(`${API_URL}/v1/orgs/acme/chat`, () =>
          problem(500, "internal", "down"),
        ),
      );
      await redraw();

      expect(screen.getByText("and done")).toBeVisible();
      expect(screen.getByRole("textbox")).toHaveValue("half written");
    });

    it("keeps the bot's open profile where its lists were not read", async () => {
      const { redraw } = await open();
      await userEvent.click(screen.getByRole("button", { name: "Researcher" }));
      server.use(
        http.get(`${API_URL}/v1/orgs/acme/chat/bots`, () =>
          problem(503, "unavailable", "down"),
        ),
      );
      await redraw();

      expect(
        screen.getByRole("complementary", { name: "Profile: Researcher" }),
      ).toBeVisible();
    });

    it("says a refusal over what was on show", async () => {
      const { redraw } = await open();
      answer({ conversations: [], unread: 0 }, "denied");
      await redraw();

      expect(
        screen.getByText("You can't view this organization's chat"),
      ).toBeVisible();
      expect(screen.queryByText("ready")).toBeNull();
    });
  });
});

describe("the reads of an open chat", () => {
  it("asks whether tasks are held while the messages are being read", async () => {
    answer({ conversations: [], unread: 0 });
    const beside = askedBeside(
      `${API_URL}/v1/orgs/acme/chat/messages`,
      "/me/cowork/tasks",
    );

    await render(BOT);

    expect(beside()).toBe(true);
  });
});

describe("a card a bot asks with", () => {
  const asked = message("1", ALICE, CLUSTER_BOT, "Plan the release");
  const replied = {
    ...message("2", CLUSTER_BOT, ALICE, "Asked below."),
    repliedTo: "1",
  };

  function answerCards(...cards: JsonBodyType[]) {
    language.value = "en";
    answer(
      { conversations: [], unread: 0 },
      { messages: [asked, replied], canPost: true },
    );
    answerClusterBots([clusterBot]);
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/chat/cards`, () =>
        HttpResponse.json({ cards }),
      ),
    );
  }

  /** The bodies of the presses, each answered with what `reply` gives. */
  function presses(reply: () => HttpResponse<JsonBodyType>) {
    const bodies: unknown[] = [];
    server.use(
      http.post(
        `${API_URL}/v1/orgs/acme/chat/cards/card-1/answer`,
        async ({ request }) => {
          bodies.push(await request.json());
          return reply();
        },
      ),
    );
    return bodies;
  }

  const card = () => screen.getByRole("region", { name: "Researcher asks" });

  it("is drawn under the answer of the turn that asked, and a press answers it", async () => {
    answerCards(chatCard(CLUSTER_BOT, "1"));
    const bodies = presses(() => HttpResponse.json({}));
    await render(CLUSTER_BOT);

    expect(within(card()).getByText("Which day?")).toBeVisible();
    const reply = screen.getByText("Asked below.");
    expect(
      reply.compareDocumentPosition(card()) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();

    await userEvent.click(
      within(card()).getByRole("button", { name: "Friday" }),
    );

    await vi.waitFor(() =>
      expect(bodies).toEqual([
        { revision: "rev-1", action: "accept", pick: "1" },
      ]),
    );
    expect(within(card()).queryByRole("alert")).toBeNull();
  });

  it.each([
    ["chat.answered", "This was already answered."],
    ["chat.card_changed", "The question changed. Check it again."],
    ["chat.card_withdrawn", "The bot took this question back."],
  ])("says why a press was refused with %s", async (code, words) => {
    answerCards(chatCard(CLUSTER_BOT, "1"));
    presses(() => problem(409, "conflict", "refused", { reason: code }));
    await render(CLUSTER_BOT);

    await userEvent.click(
      within(card()).getByRole("button", { name: "Friday" }),
    );

    expect(await within(card()).findByRole("alert")).toHaveTextContent(words);
  });

  it("is said to be unread, not absent, where the cards did not load", async () => {
    answerCards();
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/chat/cards`, () =>
        problem(503, "unavailable", "down"),
      ),
    );
    await render(CLUSTER_BOT);

    expect(
      screen.getByText("Couldn’t load the bot’s questions."),
    ).toBeVisible();
  });

  // The card of a turn with no answer yet stands under the person's own
  // message, and is still the bot's.
  it("is the bot's even under the person's own message", async () => {
    language.value = "en";
    answer(
      { conversations: [], unread: 0 },
      { messages: [asked], canPost: true },
    );
    answerClusterBots([clusterBot]);
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/chat/cards`, () =>
        HttpResponse.json({ cards: [chatCard(CLUSTER_BOT, "1")] }),
      ),
    );
    await render(CLUSTER_BOT);

    expect(card()).toBeVisible();
  });
});

/** The console's memory of what was read, as the layout holds it. */
function Held({ children }: { children: React.ReactNode }) {
  return (
    <>
      <HeldAccount user="alice" />
      <HeldConsole>{children}</HeldConsole>
    </>
  );
}

describe("a chat read before", () => {
  const said = {
    messages: [message("m1", BOT, ALICE, "Ready when you are")],
    canPost: true,
  };
  const open = async () =>
    renderServerComponent(
      ChatPage({
        params: Promise.resolve({ org: "acme" }),
        searchParams: Promise.resolve({ with: BOT }),
      }),
      { wrapper: Held },
    );
  const readAndLeave = async () => {
    language.value = "en";
    answer({ conversations: [], unread: 0 }, said);
    await open();
    cleanup();
  };
  const unanswered = () =>
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/chat/messages`, () =>
        HttpResponse.error(),
      ),
    );

  it("stays under the failure where it cannot be read again", async () => {
    await readAndLeave();
    unanswered();
    await open();

    expect(
      screen.getByText("Couldn’t read this chat again."),
    ).toBeInTheDocument();
    expect(screen.getByText("Ready when you are")).toBeInTheDocument();
  });

  it("is dropped once it is refused", async () => {
    await readAndLeave();
    window.history.replaceState(null, "", "/console/chat?refused");
    answer({ conversations: [], unread: 0 }, "denied");
    await open();
    expect(screen.queryByText("Ready when you are")).not.toBeInTheDocument();
    cleanup();

    unanswered();
    await open();
    expect(screen.queryByText("Ready when you are")).not.toBeInTheDocument();
  });
});
