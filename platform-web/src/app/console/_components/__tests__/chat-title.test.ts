import { describe, expect, it } from "vitest";

import { translator } from "@/lib/messages";

import { chatTitle } from "../chat-kind";
import { shellChats } from "../read-chats";

describe("the name of a chat whose other end has none", () => {
  it("says a person left, a bot is a bot, and shows no identifier", () => {
    const chat = {
      org: "acme",
      orgName: "Acme",
      group: false,
      archived: false,
      gone: false,
      teams: [],
      moreTeams: 0,
      unread: 0,
    };
    const { rows } = shellChats(
      {
        conversations: [
          { ...chat, with: "grn:root/iam/user/usr-1" },
          { ...chat, with: "grn:root/iam/user/usr-2", withName: "Ada" },
          { ...chat, with: "grn:root/iam/user/usr-3", name: "Design" },
          { ...chat, with: "grn:acme/iam/bot/reg-1" },
          { ...chat, with: "grn:acme/iam/bot/reg-2", gone: true },
        ],
        unread: 0,
      },
      "UTC",
    );

    expect(rows.map((row) => chatTitle(row, translator("en")))).toEqual([
      "Former member",
      "Ada",
      "Design",
      "Bot",
      "Deleted bot",
    ]);
  });
});
