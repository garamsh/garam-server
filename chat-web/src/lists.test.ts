import type { Word } from "@garam/remote-ts/word";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import type { Heard } from "./link";
import { ASK_APART, Lists, OPEN_EVERY } from "./lists";

beforeEach(() => {
  vi.useFakeTimers({ now: 1_000_000 });
});

afterEach(() => {
  vi.useRealTimers();
});

const PC = "pc";

function lists() {
  const said: [string, unknown][] = [];
  const one = new Lists(
    async (_to, name, data) => void said.push([name, data]),
    () => {},
  );
  one.hosts([{ id: PC, name: "Desk", connected: true }]);
  one.status("ready");
  let number = 0;
  let at = 0;
  // What the link keeps of the erases it took.
  const erased: Heard["erased"] = [];
  const hear = (
    name: string,
    data: Record<string, unknown>,
    given: { number?: number; at?: number } = {},
  ) => {
    number = given.number ?? number + 1;
    at = given.at ?? at + 1;
    if (name === "erase") {
      erased.push({ at, ...(data as Omit<Heard["erased"][number], "at">) });
    }
    const word = { word: name, data } as unknown as Word;
    one.heard({ from: PC, at, number, word, erased });
  };
  const view = (
    data: Record<string, unknown>,
    given?: { number?: number; at?: number },
  ) =>
    hear(
      "view",
      { number: 1, whole: false, page: 1, pages: 1, at: 5, ...data },
      given,
    );
  const ids = () => ({
    bots: [...one.get(PC)!.bots.keys()],
    chats: [...one.get(PC)!.chats.keys()],
    works: [...one.get(PC)!.works.keys()],
  });
  return { one, said, hear, view, ids };
}

const bot = (id: string) => ({ id, name: id, state: "online" });
const chat = (id: string) => ({ id, title: id, change: 1, unread: 0 });
const work = (id: string) => ({ id, bot: "b", state: "running" });

test("it asks for all as it connects, and says a list is on the screen", () => {
  const { one, said, view } = lists();
  expect(said).toEqual([["view.get", {}]]);

  view({ number: 7 });
  one.show(true);
  vi.advanceTimersByTime(OPEN_EVERY);
  one.show(false);
  vi.advanceTimersByTime(OPEN_EVERY);

  expect(said.slice(1)).toEqual([
    ["view.open", { after: 7 }],
    ["view.open", { after: 7 }],
  ]);
});

test("a whole view deletes what it does not have, once every page came", () => {
  const { view, ids } = lists();
  view({ bots: [bot("old")], chats: [chat("old"), chat("far")] });
  view({ works: [work("old")] });

  const whole = { number: 2, whole: true, pages: 2 };
  view({ ...whole, bots: [bot("b")], chats: [chat("c")] });
  expect(ids().chats).toEqual(["old", "far", "c"]);

  view({
    ...whole,
    page: 2,
    have: [
      { kind: "chat", id: "c" },
      { kind: "chat", id: "far" },
    ],
  });
  expect(ids()).toEqual({ bots: ["b"], chats: ["far", "c"], works: [] });
});

test("a lost word has all of it asked for again, not at once twice", () => {
  const { one, said, view } = lists();
  one.show(true);
  view({}, { number: 1 });
  vi.advanceTimersByTime(ASK_APART);
  said.length = 0;

  view({}, { number: 3 });
  view({}, { number: 5 });

  expect(said.filter(([name]) => name === "view.get")).toHaveLength(1);
});

test("a list that is not shown asks when it is shown", () => {
  const { one, said, view } = lists();
  view({}, { number: 1 });
  vi.advanceTimersByTime(ASK_APART);
  said.length = 0;

  view({}, { number: 3 });
  expect(said).toEqual([]);
  one.show(true);

  expect(said.map(([name]) => name)).toContain("view.get");
});

test("what was erased is not taken from an envelope sealed before", () => {
  const { hear, view, ids } = lists();
  view({ chats: [chat("a"), chat("b")] }, { at: 10 });

  hear("erase", { items: [{ kind: "chat", id: "a" }] }, { at: 20 });
  view({ chats: [chat("a")] }, { at: 20 });
  expect(ids().chats).toEqual(["b"]);

  view({ chats: [chat("a")] }, { at: 21 });
  expect(ids().chats).toEqual(["b", "a"]);

  hear("erase", { items: [], all: true }, { at: 30 });
  expect(ids().chats).toEqual([]);
});

test("a computer whose web access is off is emptied until it gives", () => {
  const { one, hear, view, ids } = lists();
  view({ bots: [bot("b")], chats: [chat("c")] });

  hear("refused", { reason: "web_off" });
  expect(ids()).toEqual({ bots: [], chats: [], works: [] });
  expect(one.get(PC)!.held).toBe("web_off");

  view({ chats: [chat("c")] });
  expect(one.get(PC)!.held).toBeUndefined();
});

test("a computer that released this browser keeps what it gave", () => {
  const { one, hear, view, ids } = lists();
  view({ chats: [chat("c")] });

  hear("refused", { reason: "released" });

  expect(ids().chats).toEqual(["c"]);
  expect(one.get(PC)!.held).toBe("released");
});

test("a clock far from garam's is told of until a computer's word", () => {
  const { one, view } = lists();

  one.clock(true);
  expect(one.get(PC)!.skewed).toBe(true);
  view({}, { at: Date.now() });

  expect(one.get(PC)!.skewed).toBe(false);
});

test("a computer whose clock is far off is told of", () => {
  const { one, view } = lists();

  view({}, { at: Date.now() - 6 * 60 * 1000 });
  expect(one.get(PC)!.skewed).toBe(true);
  view({}, { at: Date.now() });

  expect(one.get(PC)!.skewed).toBe(false);
});

test("a retry asks each connected computer for all of it", () => {
  const { one, said } = lists();
  said.length = 0;
  vi.advanceTimersByTime(ASK_APART);

  one.retry();

  expect(said).toEqual([["view.get", {}]]);
});

test("a computer that is no longer listed is forgotten", () => {
  const { one, view } = lists();
  view({ chats: [chat("c")] });

  one.hosts([]);

  expect(one.get(PC)).toBeUndefined();
});
