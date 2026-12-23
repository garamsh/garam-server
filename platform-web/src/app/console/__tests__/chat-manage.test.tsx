import { act, fireEvent, render, screen } from "@testing-library/react";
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
  const chats: ShellChats = {
    rows,
    next: null,
    unread: 0,
    read: { now: "2026-12-23T00:00:00Z", timeZone: "UTC" },
    missed: [],
    orgs: [],
    denied: [],
  };
  render(<ChatList org="acme" chats={chats} />);
}

/** The requests made of one chat operation, each with its body. */
function asked(method: "patch" | "delete", path: string, status = 204) {
  const seen: { search: string; body: string }[] = [];
  server.use(
    http[method](`${API_URL}/v1/orgs/acme/${path}`, async ({ request }) => {
      seen.push({
        search: new URL(request.url).searchParams.get("with") ?? "",
        body: await request.text(),
      });
      return status === 204
        ? new HttpResponse(null, { status })
        : problem(status, "Unavailable", "not now");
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
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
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
