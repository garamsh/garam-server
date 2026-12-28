import type { Word } from "@garam/remote-ts/word";
import { expect, test } from "vitest";

import type { Said } from "./link";
import { Reading } from "./reading";

const item = (place: number) => ({
  place,
  change: place,
  id: `m${place}`,
  from: "bot",
  at: 1,
  text: `t${place}`,
});

// A computer whose answer arrives before the ask is over.
function quick() {
  let asked = 0;
  let number = 0;
  const reading: Reading = new Reading(
    "pc",
    "c",
    async (_to, name: Said, data, named) => {
      const id = `${name} ${++asked}`;
      named(id);
      if (name !== "chat.get") return;
      const place = data.before === undefined ? 9 : 8;
      reading.heard({
        from: "pc",
        at: 1,
        number: ++number,
        erased: [],
        word: {
          word: "chat.page",
          answers: id,
          data: {
            chat: "c",
            change: 9,
            items: [item(place)],
            more: place === 9,
          },
        } as unknown as Word,
      });
    },
    () => {},
  );
  return reading;
}

test("an answer that comes before its ask is over is known", () => {
  const reading = quick();

  reading.connect(true);
  expect(reading.pages.before).toBe(9);
  expect(reading.pages.held).toBe(9);
  reading.older();

  expect(reading.pages.shown().map((one) => one.place)).toEqual([8, 9]);
  reading.close();
});
