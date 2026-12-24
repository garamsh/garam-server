import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { ChatList } from "@/app/console/_components/chat-list";
import type {
  ShellChat,
  ShellChats,
} from "@/app/console/_components/org-shell";
import { en } from "@/lib/messages/en";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

const push = vi.fn();
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("@/lib/time-zone-server", () => ({ readTimeZone: async () => "UTC" }));
vi.mock("next/navigation", () => ({
  useSearchParams: () => new URLSearchParams(),
  useRouter: () => ({ push, prefetch: () => {} }),
}));

const BOT = "grn:acme/iam/bot/helper";
const MEMBER = "grn:root/iam/user/bob";

const chat = (over: Partial<ShellChat> = {}): ShellChat => ({
  org: "acme",
  orgName: "Acme",
  teams: [],
  moreTeams: 0,
  with: BOT,
  group: false,
  name: "Helper",
  unread: 0,
  at: null,
  ...over,
});

function draw(...rows: ShellChat[]) {
  drawPage(null, ...rows);
}

function drawPage(next: string | null, ...rows: ShellChat[]) {
  const chats: ShellChats = {
    rows,
    next,
    unread: 0,
    read: { now: "2026-12-23T00:00:00Z", timeZone: "UTC" },
    missed: [],
    orgs: [],
    denied: [],
  };
  render(<ChatList org="acme" chats={chats} />);
}

/** The requests made of one chat operation, each with its body. */
function asked(
  method: "patch" | "delete",
  path: string,
  status = 204,
  reason?: string,
) {
  const seen: { search: string; body: string }[] = [];
  server.use(
    http[method](`${API_URL}/v1/orgs/acme/${path}`, async ({ request }) => {
      seen.push({
        search: new URL(request.url).searchParams.get("with") ?? "",
        body: await request.text(),
      });
      return status === 204
        ? new HttpResponse(null, { status })
        : problem(status, "Unavailable", "not now", { reason });
    }),
  );
  return seen;
}

const menu = async (name: string) => {
  await userEvent.click(
    screen.getByRole("button", {
      name: en["chat.manage"].replace("{name}", name),
    }),
  );
};
const item = (name: string) =>
  userEvent.click(screen.getByRole("menuitem", { name }));

describe("managing a chat from the list", () => {
  it("names a chat for the caller alone", async () => {
    const seen = asked("patch", "chat/settings");
    draw(chat());

    await menu("Helper");
    await item(en["chat.rename"]);
    await userEvent.type(
      screen.getByRole("textbox", { name: en["chat.name"] }),
      "  Ops  ",
    );
    await userEvent.click(
      screen.getByRole("button", { name: en["chat.save"] }),
    );

    expect(seen).toEqual([{ search: BOT, body: '{"name":"Ops"}' }]);
  });

  it("lists an archived chat only while the archive is asked for, and takes it out of it", async () => {
    const seen = asked("patch", "chat/settings");
    draw(chat({ archived: true }), chat({ with: MEMBER, name: "Bob" }));
    expect(screen.queryByText("Helper")).not.toBeInTheDocument();

    await userEvent.click(
      screen.getByRole("button", { name: en["chat.archived"] }),
    );
    expect(screen.queryByText("Bob")).not.toBeInTheDocument();
    await menu("Helper");
    await item(en["chat.unarchive"]);

    expect(seen).toEqual([{ search: BOT, body: '{"archived":false}' }]);
  });

  it("deletes a chat after asking once", async () => {
    const seen = asked("delete", "chat");
    draw(chat());

    await menu("Helper");
    await item(en["chat.delete"]);
    expect(seen).toEqual([]);
    expect(screen.getByText(en["chat.deleteLine"])).toBeInTheDocument();
    await userEvent.click(
      screen.getByRole("button", { name: en["chat.delete"] }),
    );

    expect(seen.map((one) => one.search)).toEqual([BOT]);
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
  });

  it("says a deletion that did not happen, and takes a chat that is not there for deleted", async () => {
    asked("delete", "chat", 503);
    draw(chat());
    await menu("Helper");
    await item(en["chat.delete"]);
    await userEvent.click(
      screen.getByRole("button", { name: en["chat.delete"] }),
    );
    expect(await screen.findByRole("alert")).toBeInTheDocument();

    asked("delete", "chat", 404);
    await userEvent.click(
      screen.getByRole("button", { name: en["chat.delete"] }),
    );
    expect(screen.getByRole("alertdialog")).toBeInTheDocument();

    asked("delete", "chat", 404, "message.chat_not_found");
    await userEvent.click(
      screen.getByRole("button", { name: en["chat.delete"] }),
    );
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
  });

  it("says why a name nobody would see is not kept", async () => {
    asked("patch", "chat/settings", 400, "name.unseen");
    draw(chat());

    await menu("Helper");
    await item(en["chat.rename"]);
    await userEvent.type(
      screen.getByRole("textbox", { name: en["chat.name"] }),
      "x",
    );
    await userEvent.click(
      screen.getByRole("button", { name: en["chat.save"] }),
    );

    expect(await screen.findByRole("alert")).toHaveTextContent(
      en["chat.nameUnseen"],
    );
  });

  it("says what stays on the computer of a bot registered from one", async () => {
    draw(chat({ with: "grn:acme/iam/bot/reg-0123456789abcdef" }));

    await menu("Helper");
    await item(en["chat.delete"]);

    expect(screen.getByText(en["chat.deleteLinePc"])).toBeInTheDocument();
  });

  it("moves focus to the row beside a deleted one", async () => {
    server.use(
      http.delete(
        `${API_URL}/v1/orgs/acme/chat`,
        () => new HttpResponse(null, { status: 204 }),
      ),
    );
    draw(chat(), chat({ with: MEMBER, name: "Bob" }));

    await menu("Helper");
    await item(en["chat.delete"]);
    await userEvent.click(
      screen.getByRole("button", { name: en["chat.delete"] }),
    );

    await waitFor(() =>
      expect(screen.getByRole("link", { name: /Bob/ })).toHaveFocus(),
    );
  });

  it("moves focus to the list when the last chat is deleted", async () => {
    server.use(
      http.delete(
        `${API_URL}/v1/orgs/acme/chat`,
        () => new HttpResponse(null, { status: 204 }),
      ),
    );
    draw(chat());

    await menu("Helper");
    await item(en["chat.delete"]);
    await userEvent.click(
      screen.getByRole("button", { name: en["chat.delete"] }),
    );

    await waitFor(() =>
      expect(
        screen.getByRole("navigation", { name: en["chat.list"] }),
      ).toHaveFocus(),
    );
  });

  it("calls a living bot that has no name a bot, never by its identifier", () => {
    draw(chat({ with: "grn:acme/iam/bot/decl-0123456789abcdef", name: "" }));

    expect(screen.getByRole("link")).toHaveTextContent(en["chat.aBot"]);
    expect(screen.queryByText(/decl-/)).not.toBeInTheDocument();
  });

  it("reads on where every chat read so far is archived", async () => {
    server.use(
      http.get(`${API_URL}/v1/me/chats`, () =>
        HttpResponse.json({
          conversations: [
            {
              org: "acme",
              orgName: "Acme",
              with: MEMBER,
              withName: "Bob",
              group: false,
              unread: 0,
              teams: [],
              moreTeams: 0,
            },
          ],
          unread: 0,
        }),
      ),
    );
    drawPage("second", chat({ archived: true }));

    expect(await screen.findByText("Bob")).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: en["chat.archived"] }),
    ).toBeInTheDocument();
  });

  it("offers no deletion of a chat with a member", async () => {
    draw(chat({ with: MEMBER, name: "Bob" }));

    await menu("Bob");

    expect(
      screen.getByRole("menuitem", { name: en["chat.archive"] }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("menuitem", { name: en["chat.delete"] }),
    ).not.toBeInTheDocument();
  });

  it("archives the picked chats together", async () => {
    const seen = asked("patch", "chat/settings");
    draw(chat(), chat({ with: MEMBER, name: "Bob" }));

    await menu("Helper");
    await item(en["chat.select"]);
    await userEvent.click(screen.getByRole("checkbox", { name: "Bob" }));
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: en["chat.archive"] }));
    });

    expect(seen.map((one) => one.search).sort()).toEqual([BOT, MEMBER].sort());
  });

  it("calls a chat with a bot that is gone by the name it had, or as one that is deleted", () => {
    draw(
      chat({ name: "Old hand", gone: true }),
      chat({ with: `${BOT}-2`, name: "", gone: true }),
    );

    expect(screen.getByText("Old hand")).toBeInTheDocument();
    // Said once a row: as the second line of the one that kept its name,
    // and as the title of the one that did not.
    expect(screen.getAllByText(en["chat.gone"])).toHaveLength(2);
  });
});
