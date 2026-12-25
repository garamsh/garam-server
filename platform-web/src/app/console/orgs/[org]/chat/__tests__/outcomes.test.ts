import { describe, expect, it } from "vitest";

import { NOTICES, outcomes } from "../_components/outcomes";

const ME = "grn:root/iam/user/alice";
const BOT = "grn:acme/iam/bot/decl-0123456789abcdef";

const message = (id: string, sender: string, repliedTo?: string) => ({
  id,
  kind: "chat" as const,
  sender,
  recipient: sender === ME ? BOT : ME,
  toGroup: false,
  body: `message ${id}`,
  repliedTo,
  sentAt: "2026-12-21T09:00:00Z",
  quoted: undefined as
    { sender: string; body: string; again: boolean } | undefined,
});
const mine = (id: string, repliedTo?: string) => message(id, ME, repliedTo);
const reply = (id: string, to?: string) => message(id, BOT, to);
const [notice] = [...NOTICES];

const read = (
  messages: ReturnType<typeof message>[],
  latestPage = true,
  cluster = true,
): [string, string][] => [...outcomes(messages, ME, BOT, latestPage, cluster)];

describe("where the reader's messages stand", () => {
  it("keeps the mark on earlier messages a later one's answer passed by", () => {
    expect(read([mine("1"), mine("2"), mine("3"), reply("4", "3")])).toEqual([
      ["1", "lost"],
      ["2", "lost"],
    ]);
  });

  it("takes another bot's answer naming no message as answering all before it", () => {
    expect(
      read([mine("1"), mine("2"), reply("3"), mine("4")], true, false),
    ).toEqual([["4", "waiting"]]);
  });

  it("takes nothing a cluster bot says naming no message as an answer", () => {
    expect(read([mine("1"), reply("2"), mine("3")])).toEqual([
      ["1", "waiting"],
      ["3", "waiting"],
    ]);
  });

  it("waits for a message another bot answered out of order", () => {
    expect(read([mine("1"), mine("2"), reply("3", "2")], true, false)).toEqual([
      ["1", "waiting"],
    ]);
  });

  it("waits for those still in the bot's queue", () => {
    expect(read([mine("1"), mine("2"), reply("3", "1"), mine("4")])).toEqual([
      ["2", "waiting"],
      ["4", "waiting"],
    ]);
  });

  it("marks a message garam answered with a notice, and what it passed by", () => {
    const noticed = { ...reply("3", "2"), body: notice };

    expect(read([mine("1"), mine("2"), noticed])).toEqual([
      ["1", "lost"],
      ["2", "lost"],
    ]);
    expect(read([mine("1"), mine("2"), noticed, reply("4", "2")])).toEqual([
      ["1", "lost"],
    ]);
  });

  const again = (id: string, to: string) => ({
    ...mine(id, to),
    quoted: { sender: ME, body: `message ${to}`, again: true },
  });

  it("keeps the mark of a message a later one only quotes", () => {
    const quoting = {
      ...mine("4", "1"),
      quoted: { sender: ME, body: "message 1", again: false },
    };

    expect(read([mine("1"), mine("2"), reply("3", "2"), quoting])).toEqual([
      ["1", "lost"],
      ["4", "waiting"],
    ]);
  });

  it("drops the mark of a message that was sent again", () => {
    const thread = [mine("1"), mine("2"), reply("3", "2"), again("4", "1")];

    expect(read(thread)).toEqual([["4", "waiting"]]);
    expect(read([...thread, reply("5", "4")])).toEqual([]);
  });

  it("says nothing on an older page of what a newer one may answer", () => {
    expect(
      read([mine("1"), mine("2"), reply("3", "2"), mine("4")], false),
    ).toEqual([["1", "lost"]]);
  });
});
