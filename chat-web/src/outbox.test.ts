import type { Word } from "@garam/remote-ts/word";
import { expect, test } from "vitest";

import { Outbox } from "./outbox";
import type { Waiting } from "./peers";

const word = {
  id: "w",
  word: "chat.write",
  data: { chat: "c", text: "Do it" },
} as unknown as Word;

const heard = (name: string, data: unknown) => ({
  from: "pc",
  at: 1,
  number: 1,
  erased: [],
  word: { id: "r", word: name, answers: "w", data } as unknown as Word,
});

const waiting = [{ number: 1, word, until: 2 }] as Waiting[];

test("a word settled while what waits was read is not brought back", () => {
  const outbox = new Outbox(() => {});

  outbox.heard(heard("receipt", { outcome: "received" }));
  outbox.restore("pc", waiting);

  expect(outbox.all()).toEqual([]);
});

test("a word given up before it was read back is kept", () => {
  const outbox = new Outbox(() => {});

  outbox.unsent("pc", word);
  outbox.restore("pc", waiting);

  expect(outbox.all()).toMatchObject([
    { id: "w", text: "Do it", delivery: "not_delivered" },
  ]);
});

test("a discarded word stays discarded", () => {
  const outbox = new Outbox(() => {});
  outbox.restore("pc", waiting);

  outbox.forget("w");
  outbox.restore("pc", waiting);

  expect(outbox.all()).toEqual([]);
});

test("an answer settled while what waits was read is not brought back", () => {
  const outbox = new Outbox(() => {});
  const answer = {
    id: "w",
    word: "card.answer",
    data: { card: "q", pick: "a" },
  } as unknown as Word;

  outbox.heard(heard("receipt", { outcome: "received" }));
  outbox.restore("pc", [{ number: 1, word: answer, until: 2 }] as Waiting[]);

  expect(outbox.answer("pc", "q")).toBeUndefined();
});

const answering = () => {
  const outbox = new Outbox(() => {});
  outbox.answered("pc", "w", "q", "a");
  return outbox;
};

test.each([
  [{ outcome: "received" }, false],
  [{ outcome: "refused", reason: "limit" }, true],
  // The card itself says that it changed.
  [{ outcome: "refused", reason: "changed" }, false],
])("a receipt %j settles the answer", (data, failed) => {
  const outbox = answering();

  outbox.heard(heard("receipt", data));

  expect(outbox.answer("pc", "q")).toBeUndefined();
  expect(outbox.didFail("pc", "q")).toBe(failed);
});

test("an answer that was taken back is no longer on its way", () => {
  const outbox = answering();
  outbox.taking("back", "w");

  outbox.heard({
    ...heard("receipt", { outcome: "taken_back" }),
    word: {
      id: "r",
      word: "receipt",
      answers: "back",
      data: { outcome: "taken_back" },
    } as unknown as Word,
  });

  expect(outbox.answer("pc", "q")).toBeUndefined();
});

test("an answer the link gave up is no longer on its way", () => {
  const outbox = answering();

  outbox.unsent("pc", { id: "w", word: "card.answer" } as unknown as Word);

  expect(outbox.answer("pc", "q")).toBeUndefined();
});

test("the answers of a computer that is listed no longer are gone", () => {
  const outbox = answering();

  outbox.only(new Set());

  expect(outbox.answer("pc", "q")).toBeUndefined();
});
