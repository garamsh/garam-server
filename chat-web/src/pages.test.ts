import { expect, test } from "vitest";

import { Pages, type Item, type Page } from "./pages";

const item = (place: number, change = place, text = `t${place}`): Item => ({
  place,
  change,
  id: `m${place}`,
  from: "bot",
  at: 1,
  text,
});

const page = (items: Item[], more = false, change = 50): Page => ({
  chat: "c",
  change,
  items,
  more,
});

const places = (pages: Pages) => pages.shown().map((one) => one.place);

test("an item below what is held whole is not shown", () => {
  const pages = new Pages();
  pages.asked("latest");
  pages.take(page([item(9), item(8)], true), "latest");

  // A change of an old item, as the computer sends while it is open.
  pages.take(page([item(2, 60)], false, 60), undefined);

  expect(places(pages)).toEqual([8, 9]);
  expect(pages.before).toBe(8);
  expect(pages.held).toBe(60);
});

test("what changed comes page by page until there is no more", () => {
  const pages = new Pages();
  pages.asked("latest");
  pages.take(page([item(1)], false, 10), "latest");

  pages.asked("after");
  expect(pages.take(page([item(2, 11)], true, 11), "after")).toBe(true);
  expect(pages.held).toBe(11);
  // A change sent meanwhile does not pass over what is still coming.
  pages.take(page([item(9, 30)], false, 30), undefined);
  expect(pages.held).toBe(11);
  pages.asked("rest");
  expect(pages.take(page([item(3, 12)], false, 30), "rest")).toBe(false);

  expect(pages.held).toBe(30);
});

test("an older change does not replace a newer one", () => {
  const pages = new Pages();
  pages.take(page([item(1, 5, "new")]), undefined);

  pages.take(page([item(1, 4, "old")]), undefined);

  expect(pages.shown()[0].text).toBe("new");
});

test("a part that does not go on from the held text is dropped", () => {
  const pages = new Pages();
  pages.take(page([{ ...item(1, 1, "ab"), textBytes: 6 }]), undefined);
  pages.askedForRest("m1");

  expect(pages.takePart({ message: "m1", from: 3, text: "zz" })).toBe(false);
  expect(pages.takePart({ message: "m1", from: 2, text: "cd" })).toBe(true);
  expect(pages.takePart({ message: "m1", from: 4, text: "ef" })).toBe(false);

  expect(pages.shown()[0]).toMatchObject({ text: "abcdef", cut: false });
});

test("what is gone is taken off", () => {
  const pages = new Pages();
  pages.take(page([item(1), item(2)]), undefined);

  pages.take({ ...page([]), gone: ["m1"] }, undefined);

  expect(places(pages)).toEqual([2]);
});

test("a page of nothing but deletions goes on from its change", () => {
  const pages = new Pages();
  pages.asked("latest");
  pages.take(page([item(1)], false, 10), "latest");

  pages.asked("after");
  const gone = { ...page([], true, 25), gone: ["m1"] };

  expect(pages.take(gone, "after")).toBe(true);
  expect(pages.held).toBe(25);
});
