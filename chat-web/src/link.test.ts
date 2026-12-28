import "fake-indexeddb/auto";

import { IDBFactory } from "fake-indexeddb";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { forgetAll, kept } from "./device";
import { link, type Link } from "./link";
import { peer } from "./peers";
import { run } from "./store";
import { ACCOUNT, NOW } from "./testing";
import { listening, world } from "./testing-host";

let open: Link[] = [];

beforeEach(() => {
  globalThis.indexedDB = new IDBFactory();
});

afterEach(() => {
  for (const one of open) one.close();
  open = [];
  vi.unstubAllGlobals();
});

async function linked(
  given?: Awaited<ReturnType<typeof world>>,
  kept: { from: string; number: number }[] = [],
) {
  const w = given ?? (await world());
  vi.stubGlobal("fetch", w.fetch);
  const screen = listening();
  const one = (await link(ACCOUNT, screen.listener))!;
  open.push(one);
  const before = w.opens;
  const running = one.run();
  await vi.waitFor(() => expect(w.opens).toBe(before + 1));
  await w.begin(kept);
  await vi.waitFor(() => expect(screen.statuses).toContain("ready"));
  return { w, screen, one, running };
}

const said = (w: Awaited<ReturnType<typeof world>>) =>
  w.got.map((one) => one.word.word);

test("a connected browser lists the computers and says it was opened", async () => {
  const { w, screen } = await linked();

  await vi.waitFor(() => expect(said(w)).toEqual(["opened"]));
  expect(screen.names).toEqual(["Desk"]);
  expect(screen.clock).toBe(false);
});

test("a kept word is heard once, taken and counted", async () => {
  const { w, screen, one } = await linked();
  const news = await w.seal("kept", "news", { about: "answer", at: NOW });

  w.say("envelope", news);

  await vi.waitFor(() => expect(w.taken).toHaveLength(1));
  expect(screen.heard.map((h) => h.word.word)).toEqual(["news"]);
  expect((await peer(w.record, w.pc)).marks.through).toBe(1);

  // garam did not hear that it was taken: after a restart it comes again.
  one.close();
  const again = await linked(w);
  w.say("envelope", news);
  await vi.waitFor(() => expect(w.taken).toHaveLength(2));
  expect(again.screen.heard).toEqual([]);
});

test("an envelope that was changed on the way is not heard or taken", async () => {
  const { w, screen } = await linked();
  const news = await w.seal("kept", "news", { about: "answer", at: NOW });
  const other = await w.seal("kept", "news", { about: "answer", at: NOW });

  w.say("envelope", { ...news, ciphertext: other.ciphertext });
  w.say("envelope", other);

  await vi.waitFor(() => expect(w.taken).toHaveLength(1));
  expect(w.taken[0].number).toBe(2);
  expect(screen.heard).toHaveLength(1);
});

test("an erase is told of and then answered, and kept until it is had", async () => {
  const { w, screen } = await linked();

  w.say("envelope", await w.seal("latest", "erase", { items: [], all: true }));

  await vi.waitFor(() => expect(said(w)).toContain("erased"));
  expect(screen.heard.map((h) => h.word.word)).toEqual(["erase"]);
  expect(w.got.at(-1)!.word.data).toEqual({ number: 1 });
  expect((await peer(w.record, w.pc)).outbox).toHaveLength(1);

  w.say(
    "envelope",
    await w.seal("kept", "news", { about: "a", at: NOW }, { received: 1 }),
  );
  await vi.waitFor(async () =>
    expect((await peer(w.record, w.pc)).outbox).toEqual([]),
  );
});

test("an erase of the keys forgets them once it is answered", async () => {
  const { w, screen } = await linked();

  w.say(
    "envelope",
    await w.seal("latest", "erase", { items: [], all: true, keys: true }),
  );

  await vi.waitFor(() => expect(screen.statuses).toContain("removed"));
  expect(said(w)).toContain("erased");
  expect(await kept(ACCOUNT)).toBeUndefined();
  expect(await run("peers", "readonly", (on) => on.count())).toBe(0);
});

test("a kept word that did not go out goes at the next connection", async () => {
  const { w, one } = await linked();
  w.down(true);
  const id = await one.say(w.pc, "erased", { number: 1 });
  await expect(one.say(w.pc, "view.get", {})).rejects.toThrow("503");

  w.down(false);
  w.break();
  await vi.waitFor(() => expect(w.opens).toBe(2), { timeout: 3000 });
  await w.begin();

  await vi.waitFor(() => expect(said(w)).toContain("erased"));
  const sent = w.got.find((g) => g.word.word === "erased")!;
  expect([sent.word.id, sent.number]).toEqual([id, 1]);
});

test("live words go out in the order of their numbers", async () => {
  const { w, one } = await linked();
  await vi.waitFor(() => expect(said(w)).toEqual(["opened"]));
  w.slow();

  await Promise.all([1, 2, 3].map(() => one.say(w.pc, "view.get", {})));

  expect(w.got.filter((g) => g.class === "live").map((g) => g.number)).toEqual([
    1, 2, 3,
  ]);
});

test("a word the computer asks for again is sealed under its number", async () => {
  const { w, one } = await linked();
  const id = await one.say(w.pc, "erased", { number: 7 });

  w.say("envelope", await w.seal("live", "resend", { numbers: [1] }));

  await vi.waitFor(() =>
    expect(
      w.got.filter((g) => g.number === 1 && g.class === "kept"),
    ).toHaveLength(2),
  );
  expect((await peer(w.record, w.pc)).given.kept).toBe(1);
  expect(id).not.toBe("");
});

test("a number that neither came nor ended is asked for", async () => {
  const w = await world();

  await linked(w, [{ from: w.pc, number: 2 }]);

  await vi.waitFor(() => expect(said(w)).toContain("resend"));
  const asked = w.got.find((g) => g.word.word === "resend")!;
  expect(asked.word.data).toEqual({ numbers: [1, 2] });
});

test("after a sign-out nothing is written and the link ends", async () => {
  const { w, one } = await linked();

  await forgetAll();

  await expect(one.say(w.pc, "view.get", {})).rejects.toThrow("gone");
  expect(await run("peers", "readonly", (on) => on.count())).toBe(0);
});

test("a second tab waits for the first to close", async () => {
  const first = await linked();
  const screen = listening();
  const second = (await link(ACCOUNT, screen.listener))!;
  open.push(second);
  const running = second.run();
  await vi.waitFor(() => expect(screen.statuses).toEqual(["elsewhere"]));
  expect(first.w.opens).toBe(1);

  first.one.close();

  await vi.waitFor(() => expect(first.w.opens).toBe(2));
  second.close();
  await running;
});
