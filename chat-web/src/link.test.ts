import "fake-indexeddb/auto";

import { toBase64 } from "@garam/remote-ts/bytes";
import { MAX_WORD, newWord } from "@garam/remote-ts/word";
import { IDBFactory } from "fake-indexeddb";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { forgetAll, kept } from "./device";
import { link, NotSent, type Link } from "./link";
import { change, ERASED_FOR, peer, type Waiting } from "./peers";
import { listEntries } from "./relay";
import { run, together } from "./store";
import { ACCOUNT, NOW } from "./testing";
import { listening, world } from "./testing-host";

let open: Link[] = [];

beforeEach(() => {
  globalThis.indexedDB = new IDBFactory();
});

afterEach(() => {
  vi.useRealTimers();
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

  // garam did not hear it was taken: after a restart it comes again.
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

  // Both are taken, or the first would come again for good.
  await vi.waitFor(() => expect(w.taken).toHaveLength(2));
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
  await expect(second.say(first.w.pc, "view.get", {})).rejects.toThrow(NotSent);
  expect(first.w.opens).toBe(1);

  first.one.close();

  await vi.waitFor(() => expect(first.w.opens).toBe(2));
  second.close();
  await running;
});

type World = Awaited<ReturnType<typeof world>>;

const soon = { timeout: 4000 };

/** Breaks the stream and begins the one that follows. */
async function reconnect(w: World, screen: ReturnType<typeof listening>) {
  const before = w.opens;
  const readies = () => screen.statuses.filter((s) => s === "ready").length;
  const ready = readies();
  w.break();
  await vi.waitFor(() => expect(w.opens).toBe(before + 1), soon);
  await w.begin();
  await vi.waitFor(() => expect(readies()).toBe(ready + 1));
}

const self = (w: World) => ({ account: ACCOUNT, id: w.record.id });

const waits = (w: World, one: Partial<Waiting> & { number: number }) =>
  change(self(w), w.pc, (held) => {
    held.given.kept = Math.max(held.given.kept, one.number);
    held.outbox.push({
      word: {
        word: "erased",
        id: toBase64(new Uint8Array(16).fill(one.number)),
        received: 0,
        oldest: 1,
        data: { number: one.number },
      },
      until: Date.now() + 60_000,
      ...one,
    });
  });

const numbers = (w: World) =>
  w.got.filter((g) => g.class === "kept").map((g) => g.number);

const outbox = async (w: World) =>
  (await peer(w.record, w.pc)).outbox.map((one) => one.number);

test("a sign-out that comes while something is kept leaves nothing", async () => {
  const w = await world();

  const writing = waits(w, { number: 1 }).catch(() => {});
  // As the sign-out's header does it, which waits for no lock.
  const clearing = Promise.resolve().then(() =>
    together(["browsers", "peers"], (on) => {
      on.objectStore("browsers").clear();
      on.objectStore("peers").clear();
    }),
  );
  await Promise.all([writing, clearing]);

  expect(await run("peers", "readonly", (on) => on.count())).toBe(0);
});

test("no key document older than the last one taken is sealed to", async () => {
  const { w, screen, one } = await linked();
  w.serve(await w.keys(2, 3));
  w.say("keys", {});
  await vi.waitFor(async () =>
    expect((await peer(w.record, w.pc)).keyDocument).toBeDefined(),
  );

  // After a reload garam gives the one before, and then another under
  // the same sequence.
  one.close();
  const again = await linked(w);
  await again.one.say(w.pc, "view.get", {});
  w.serve(await w.keys(1, 9));
  await reconnect(w, again.screen);
  await again.one.say(w.pc, "view.get", {});
  w.serve(await w.keys(2, 11));
  await reconnect(w, again.screen);
  await again.one.say(w.pc, "view.get", {});

  const sealed = w.got.filter((g) => g.word.word === "view.get");
  expect(sealed.map((g) => g.key)).toEqual([3, 3, 3]);
  expect(screen.lost).toEqual([]);
});

test("a key the computer no longer has is not sealed to again", async () => {
  const { w, one } = await linked();
  const document = await w.keys(2, 3);
  w.serve(document);
  w.say("keys", {});
  await one.say(w.pc, "erased", { number: 1 });
  await vi.waitFor(() => expect(numbers(w)).toEqual([1]));
  const ask = (keyDocument: unknown, oldKey: number) =>
    w
      .seal("live", "resend", { numbers: [1], keyDocument, oldKey })
      .then((envelope) => w.say("envelope", envelope));

  await ask(document, 3);
  await new Promise((resolve) => setTimeout(resolve, 100));
  expect(numbers(w)).toEqual([1]);

  await ask(await w.keys(3, 5), 3);
  await vi.waitFor(() => expect(numbers(w)).toEqual([1, 1]));
  expect(w.got.at(-1)!.key).toBe(5);
});

test("a new stream asks for the computers again", async () => {
  const { w, screen } = await linked();
  w.serve((await w.keys(2, 3)) as never, false);

  await reconnect(w, screen);

  expect(screen.connected).toEqual([false]);
});

test("garam's word of the last number is compared and not kept", async () => {
  const w = await world();
  const bad = [2.5, 2 ** 60, -1].map((number) => ({ from: w.pc, number }));

  await linked(w, [...bad, { from: w.pc, number: 2 }]);

  await vi.waitFor(() => expect(said(w)).toContain("resend"));
  expect(said(w).filter((word) => word === "resend")).toHaveLength(1);
  expect((await peer(w.record, w.pc)).marks.known).toBe(0);
});

test("a tab left open says nothing of being used as it reconnects", async () => {
  const { w, screen, one } = await linked();
  await vi.waitFor(() => expect(said(w)).toEqual(["opened"]));
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(Date.now() + 24 * 60 * 60 * 1000);

  await reconnect(w, screen);
  expect(said(w)).toEqual(["opened"]);

  await one.used();
  expect(said(w)).toEqual(["opened", "opened"]);
});

test("a word too long at the largest numbers takes no number", async () => {
  const { w, one } = await linked();
  const data = { chat: "c", text: "", at: NOW };
  const bare = JSON.stringify({ ...newWord("chat.write", data) }).length;
  data.text = "a".repeat(MAX_WORD - bare - 10);

  await expect(one.say(w.pc, "chat.write", data)).rejects.toThrow("size");

  expect((await peer(w.record, w.pc)).given.kept).toBe(0);
});

test("a waiting word that cannot be sealed holds up no other", async () => {
  const { w, screen } = await linked();
  await waits(w, { number: 1 });
  await change(self(w), w.pc, (held) => {
    held.outbox[0].word.data = { text: "a".repeat(MAX_WORD) };
  });
  await waits(w, { number: 2 });

  await reconnect(w, screen);

  await vi.waitFor(() => expect(numbers(w)).toEqual([2]));
  expect(screen.lost).toEqual([["erased", false]]);
});

test("a word that was not done with comes again", async () => {
  const { w, screen } = await linked();
  const heard = vi.fn(() => Promise.reject(new Error("closed")));
  const kept = screen.listener.heard;
  screen.listener.heard = heard;
  const news = await w.seal("kept", "news", { about: "answer", at: NOW });

  w.say("envelope", news);
  await vi.waitFor(() => expect(heard).toHaveBeenCalled());
  await vi.waitFor(() => expect(w.opens).toBe(2), soon);
  expect(w.taken).toEqual([]);
  expect((await peer(w.record, w.pc)).marks.through).toBe(0);

  screen.listener.heard = kept;
  await w.begin();
  w.say("envelope", news);
  await vi.waitFor(() => expect(w.taken).toHaveLength(1));
  expect(screen.heard.map((h) => [h.word.word, h.number])).toEqual([
    ["news", 1],
  ]);
});

test("a word that did not go out is tried again while connected", async () => {
  const { w, one } = await linked();
  w.down(true);
  await one.say(w.pc, "erased", { number: 1 });

  w.down(false);

  await vi.waitFor(() => expect(numbers(w)).toEqual([1]), soon);
  expect(w.opens).toBe(1);
});

test("a word past its end is given up and told of", async () => {
  const { w, screen } = await linked();
  const day = 24 * 60 * 60 * 1000;
  await waits(w, { number: 1, until: Date.now() - day, sent: true });
  // Ended too short a while ago for the computer to refuse it as ended.
  await waits(w, { number: 2, until: Date.now() - 60_000 });
  await waits(w, { number: 3 });

  await reconnect(w, screen);

  await vi.waitFor(() => expect(numbers(w)).toEqual([3]));
  expect(screen.lost).toEqual([
    ["erased", true],
    ["erased", false],
  ]);
  expect(await outbox(w)).toEqual([3]);
});

test("a clock that was wrong has what waits sealed anew at once", async () => {
  const { w, one } = await linked();
  await one.say(w.pc, "erased", { number: 1 });
  await change(self(w), w.pc, (held) => {
    held.at = Date.now() + 60 * 60 * 1000;
  });

  await one.say(w.pc, "view.get", {});

  await vi.waitFor(() => expect(numbers(w)).toEqual([1, 1]));
  expect(w.opens).toBe(1);
});

test("nothing is kept of a computer that left the list", async () => {
  const { w, screen } = await linked();
  await waits(w, { number: 1 });

  await w.remove();
  await w.begin();

  await vi.waitFor(() => expect(screen.names).toEqual([]));
  expect(await run("peers", "readonly", (on) => on.count())).toBe(0);
  expect(screen.lost).toEqual([["erased", false]]);
});

test("a computer that serves no browser is sent nothing that waited", async () => {
  const { w, screen } = await linked();
  await waits(w, { number: 1 });

  const answers = toBase64(new Uint8Array(16));
  w.say(
    "envelope",
    await w.seal("live", "refused", { reason: "web_off" }, { answers }),
  );

  await vi.waitFor(async () => expect(await outbox(w)).toEqual([]));
  expect(screen.lost).toEqual([["erased", false]]);
});

test("an erase of all gives up what waited", async () => {
  const { w, screen } = await linked();
  await waits(w, { number: 1 });

  w.say("envelope", await w.seal("latest", "erase", { items: [], all: true }));

  await vi.waitFor(() => expect(said(w)).toContain("erased"));
  expect(await outbox(w)).toEqual([2]);
  expect(screen.lost).toEqual([["erased", false]]);
});

test("a receipt ends the waiting of its word", async () => {
  const { w } = await linked();
  await waits(w, { number: 1 });
  const { id } = (await peer(w.record, w.pc)).outbox[0].word;
  const data = { outcome: "received" };

  w.say("envelope", await w.seal("kept", "receipt", data, { answers: id }));

  await vi.waitFor(async () => expect(await outbox(w)).toEqual([]));
});

test("an erase is remembered for 8 days, over a reload", async () => {
  const { w, screen, one } = await linked();
  const items = [{ kind: "chat", id: "c" }];
  w.say("envelope", await w.seal("latest", "erase", { items }));
  await vi.waitFor(() => expect(said(w)).toContain("erased"));
  const { at } = screen.heard[0];
  one.close();

  const again = await linked(w);
  const news = () => w.seal("kept", "news", { about: "answer", at: NOW });
  w.say("envelope", await news());
  await vi.waitFor(() => expect(again.screen.heard).toHaveLength(1));
  expect(again.screen.heard[0].erased).toEqual([{ at, all: false, items }]);

  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(at + ERASED_FOR + 1);
  w.say("envelope", await news());
  await vi.waitFor(() => expect(again.screen.heard).toHaveLength(2));
  expect(again.screen.heard[1].erased).toEqual([]);
});

test("what was sealed before an erase of all is not told of", async () => {
  const { w, screen } = await linked();
  const before = Date.now() - 1000;
  w.say("envelope", await w.seal("latest", "erase", { items: [], all: true }));
  const old = await w.seal(
    "kept",
    "news",
    { about: "a", at: NOW },
    { at: before },
  );

  w.say("envelope", old);

  await vi.waitFor(() => expect(w.taken).toHaveLength(2));
  expect(screen.heard.map((h) => h.word.word)).toEqual(["erase"]);
});

test("a list that does not go on from the one taken stops the link", async () => {
  const { w, screen, one, running } = await linked();
  w.rollback();

  w.say("keys", {});

  await running;
  expect(screen.statuses.at(-1)).toBe("parted");
  await expect(one.say(w.pc, "view.get", {})).rejects.toThrow(NotSent);
  expect(w.opens).toBe(1);
});

test("a browser approved anew begins again", async () => {
  const { w, screen } = await linked();
  await run("browsers", "readwrite", (on) =>
    on.put({ ...w.record, id: w.phone }),
  );

  w.say("keys", {});

  await vi.waitFor(() => expect(screen.statuses.at(-1)).toBe("removed"));
  expect((await kept(ACCOUNT))?.id).toBe(w.phone);
});

test("an envelope that may pass is left with garam", async () => {
  const { w, screen } = await linked();
  const data = { about: "a", at: NOW };

  w.say("envelope", await w.seal("kept", "news", data, { key: 99 }));
  w.say("envelope", await w.seal("kept", "news", data));

  await vi.waitFor(() => expect(w.taken).toHaveLength(1));
  expect(w.taken[0].number).toBe(2);
  expect(screen.heard).toHaveLength(1);
});

test("a page of entries that comes again is not followed", async () => {
  const fetch = vi.fn(() =>
    Promise.resolve(Response.json({ entries: [], nextPageToken: "a" })),
  );
  vi.stubGlobal("fetch", fetch);

  await expect(listEntries("l")).rejects.toThrow("again");

  expect(fetch).toHaveBeenCalledTimes(2);
});
