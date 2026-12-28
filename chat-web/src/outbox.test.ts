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
