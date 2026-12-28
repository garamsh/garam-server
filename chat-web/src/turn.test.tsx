// @vitest-environment jsdom
import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";

import type { Host } from "./link";
import type { Entry, Of, Work } from "./lists";
import { Outbox } from "./outbox";
import { Doing, YourTurn, type Answering, type Pc } from "./turn";
import { wordsFor } from "./words";

const words = wordsFor("en-US");

afterEach(cleanup);

const card = (more: Partial<Entry> = {}): Entry => ({
  id: "q",
  kind: "choose",
  bot: "bot",
  chat: "c",
  title: "Which day?",
  text: "Pick one for the report.",
  at: 1,
  state: "open",
  here: true,
  digest: "d",
  buttons: [{ const: "a", title: "Monday" }, { const: "b" }],
  ...more,
});

const pc = (
  entries: Entry[],
  more: { connected?: boolean; works?: Work[]; held?: Of["held"] } = {},
  id = "pc",
): Pc => ({
  host: { id, name: `Desk ${id}`, connected: more.connected ?? true } as Host,
  of: {
    bots: new Map([["bot", { id: "bot", name: "Helper", state: "online" }]]),
    chats: new Map([["c", { id: "c", title: "Plans", change: 1, unread: 0 }]]),
    entries: new Map(entries.map((one) => [one.id, one])),
    works: new Map((more.works ?? []).map((one) => [one.id, one])),
    entriesTotal: entries.length,
    worksTotal: 0,
    held: more.held,
  },
});

function turn(pcs: Pc[], more: Partial<Answering> = {}) {
  const answering: Answering = {
    outbox: new Outbox(() => {}),
    onAnswer: vi.fn(async () => {}),
    onTakeBack: vi.fn(),
    lost: false,
    ...more,
  };
  const onOpen = vi.fn();
  render(
    <YourTurn
      words={words}
      pcs={pcs}
      now={2}
      answering={answering}
      onOpen={onOpen}
      off={(host) => `${host.name} is off, as of then`}
    />,
  );
  return { answering, onOpen };
}

const button = (name: string) => screen.queryByRole("button", { name });

test("nothing is said where nothing waits", () => {
  turn([pc([card({ state: "withdrawn" })])]);

  expect(screen.queryByRole("region")).toBeNull();
});

test("a card is answered by the button that is pressed", async () => {
  const { answering, onOpen } = turn([pc([card()])]);

  await userEvent.click(button("Monday")!);
  expect(answering.onAnswer).toHaveBeenCalledWith(
    "pc",
    expect.objectContaining({ id: "q", digest: "d" }),
    "a",
  );
  await userEvent.click(button("b")!);
  await userEvent.click(screen.getByRole("button", { name: /Helper/ }));
  expect(onOpen).toHaveBeenCalledWith("pc", "c");
});

test("a contact's card names each target", () => {
  turn([
    pc([
      card({
        kind: "contact",
        facts: [
          { name: "name", value: "Kim", of: "a" },
          { name: "affiliation", value: "Sales", of: "a" },
        ],
      }),
    ]),
  ]);

  expect(screen.getByText("Kim")).toBeTruthy();
  expect(screen.getByText("Sales")).toBeTruthy();
  expect(screen.getByRole("button", { name: /Choose/ })).toBeTruthy();
});

test.each([
  ["is cut", [card({ here: false })], {}],
  ["is of another kind", [card({ kind: "other" })], {}],
  ["has no digest", [card({ digest: undefined })], {}],
  ["is of a released computer", [card()], { held: "released" as const }],
])("a card that %s is answered on the PC", (_, entries, more) => {
  turn([pc(entries, more)]);

  expect(screen.getByText(words.answerOnPc)).toBeTruthy();
  expect(button("Monday")).toBeNull();
});

test("an answer on its way says so, with no button", () => {
  const outbox = new Outbox(() => {});
  outbox.answered("pc", "w", "q", "a");
  turn([pc([card()])], { outbox });

  expect(screen.getByText(words.answerSending)).toBeTruthy();
  expect(button("Monday")).toBeNull();
  expect(button(words.takeBackAnswer)).toBeNull();
});

test("an answer to a computer that is off can be taken back", async () => {
  const outbox = new Outbox(() => {});
  outbox.answered("pc", "w", "q", "a");
  const { answering } = turn([pc([card()], { connected: false })], {
    outbox,
  });

  expect(screen.getByText("Desk pc is off, as of then")).toBeTruthy();
  expect(screen.getByText(words.held)).toBeTruthy();
  await userEvent.click(button(words.takeBackAnswer)!);
  expect(answering.onTakeBack).toHaveBeenCalledWith("pc", "q");
});

test("a card that was answered says where", () => {
  turn([
    pc([
      card({
        state: "answered",
        answer: { pick: "a", device: "Phone", at: 2 },
      }),
    ]),
  ]);

  expect(screen.getByText("Monday")).toBeTruthy();
  expect(screen.getByText(words.answeredOn("Phone"))).toBeTruthy();
  expect(button("b")).toBeNull();
});

test("an answer that did not go through says so", () => {
  const outbox = new Outbox(() => {});
  outbox.fail("pc", "q");
  turn([pc([card()])], { outbox });

  expect(screen.getByRole("alert").textContent).toBe(words.answerFailed);
  expect(button("Monday")).toBeTruthy();
});

test("a send is read on the PC, and a task opens its chat", () => {
  turn([
    pc([
      card({ id: "s", kind: "send", title: undefined }),
      card({ id: "t", kind: "task", title: "Check the numbers" }),
    ]),
  ]);

  expect(screen.getByText(words.sendQuestion)).toBeTruthy();
  expect(screen.getByText(words.sendOnPc)).toBeTruthy();
  expect(screen.getByText("Check the numbers")).toBeTruthy();
  expect(button("Monday")).toBeNull();
});

test("cards of computers that are on stand first", () => {
  turn([
    pc([card({ title: "From the one off" })], { connected: false }, "a"),
    pc([card({ title: "From the one on" })], {}, "b"),
  ]);

  const text = screen.getByRole("region").textContent!;
  expect(text.indexOf("From the one on")).toBeLessThan(
    text.indexOf("From the one off"),
  );
});

test("works in hand are listed with how long and how far", () => {
  const onOpen = vi.fn();
  const work = (id: string, state: string): Work => ({
    id,
    bot: "bot",
    chat: "c",
    name: `${id} work`,
    state,
    done: 1,
    total: 3,
    startedAt: Date.now() - 2 * 60_000,
  });
  render(
    <Doing
      words={words}
      pcs={[
        pc([], { works: [work("one", "running"), work("old", "done")] }),
        pc([], { connected: false }, "b"),
      ]}
      onOpen={onOpen}
    />,
  );

  const list = screen.getByRole("region", { name: words.doing });
  const row = within(list).getByRole("button");
  expect(row.textContent).toContain("one work");
  expect(row.textContent).toContain(words.minutes(2));
  expect(row.textContent).toContain(words.partsDone(3, 1));
  expect(within(list).queryByText("old work")).toBeNull();
  expect(within(list).getByText(words.workUnknown("Desk b"))).toBeTruthy();
});

test("an answer waits while garam cannot be reached", () => {
  const outbox = new Outbox(() => {});
  outbox.answered("pc", "w", "q", "a");
  turn([pc([card()])], { outbox, lost: true });

  expect(screen.getByText(words.held)).toBeTruthy();
  expect(button(words.takeBackAnswer)).toBeTruthy();
});
