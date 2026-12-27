import "fake-indexeddb/auto";

import type { KeptWriting } from "@garam/design/cowork/port/port.ts";
import { IDBFactory, IDBObjectStore } from "fake-indexeddb";
import { NextRequest } from "next/server";
import { getRewrittenUrl } from "next/experimental/testing/server";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import {
  allRecords,
  allRefusals,
  type DraftRecord,
  inDb,
} from "../api/cowork-draft-db";
import { fetchDraftKey } from "../api/cowork-draft-seal";
import {
  createDraftStore,
  dropDrafts,
  KEPT_FOR_MS,
  RECORD_LIMIT,
  SIGN_OUT_LIMIT_MS,
  sweepDrafts,
  watchAccount,
} from "../api/cowork-drafts";

import { proxy } from "@/proxy";

const KEY = btoa("k".repeat(32));
const MINUTE = 60_000;

let answers: number;
let now: number;
const asks = vi.fn<(url: string, init: RequestInit) => Promise<Response>>(
  async () =>
    answers === 200
      ? Response.json({ key: KEY })
      : new Response(null, { status: answers }),
);

beforeEach(async () => {
  globalThis.indexedDB = new IDBFactory();
  // Node has the global and no storage behind it.
  const local = new Map<string, string>();
  vi.stubGlobal("localStorage", {
    getItem: (k: string) => local.get(k) ?? null,
    setItem: (k: string, v: string) => void local.set(k, v),
    removeItem: (k: string) => void local.delete(k),
  });
  answers = 200;
  now = Date.UTC(2026, 0, 1);
  vi.spyOn(Date, "now").mockImplementation(() => now);
  vi.stubGlobal("fetch", asks);
  asks.mockClear();
  await sweepDrafts("alice");
});

// Ends every store, which frees the locks its records held.
afterEach(async () => {
  await dropDrafts();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const writing = (
  id: string,
  page = "p1",
  line = "a secret line",
): KeptWriting => ({
  id,
  page,
  version: 3,
  draft: {
    title: { text: "A secret title", read: "digest" },
    runs: [
      {
        lines: [line],
        old: { digest: "d", count: 0 },
        at: 0,
        before: "start",
        after: "end",
      },
    ],
  },
});

const stored = () => inDb(allRecords);
const ids = async () => (await stored()).map((r) => r.id).sort();
const change = (id: string, to: Partial<DraftRecord>) =>
  inDb(async (stores) => {
    const found = (await allRecords(stores)).find((r) => r.id === id)!;
    stores.records.delete(id);
    stores.records.put({ ...found, ...to });
  });
// What the tabs hear when their person's session ends under them: their
// locks come free and the records stay.
async function tabsGone() {
  const channel = new BroadcastChannel("garam-cowork-drafts");
  channel.postMessage({ account: null });
  channel.close();
  await vi.waitFor(async () =>
    expect((await navigator.locks.query()).held).toEqual([]),
  );
}
// A record left by a tab that is gone.
async function leftOver(id: string, page = "p1", org = "acme") {
  expect(await createDraftStore("alice", org).keep(writing(id, page))).toBe(
    "kept",
  );
  await tabsGone();
}

it("asks for the key of the organization and holds it unreadable", async () => {
  const got = await fetchDraftKey("acme");

  const [url, init] = asks.mock.calls[0]!;
  expect(init).toMatchObject({ method: "POST", cache: "no-store" });
  // Where the console's proxy takes that address is the server's route.
  const to = getRewrittenUrl(
    proxy(new NextRequest(new URL(url, "http://localhost:3000"))),
  );
  expect(new URL(to!).pathname).toBe("/v1/orgs/acme/cowork/draft-key");
  expect(got.key?.extractable).toBe(false);
});

it("stores neither the title nor a line", async () => {
  await createDraftStore("alice", "acme").keep(writing("r1"));

  const [record] = await stored();
  const bytes = new TextDecoder().decode(record!.sealed);
  expect(bytes).not.toContain("secret");
  expect(Object.keys(record!).sort()).toEqual(
    "at format id iv org page sealed size user version".split(" "),
  );
  expect(JSON.stringify(record)).not.toContain("secret");
});

it("gives a page's writing back once no tab holds it", async () => {
  const first = createDraftStore("alice", "acme");
  await first.keep(writing("r1"));

  expect(await createDraftStore("alice", "acme").take("p1")).toEqual([]);

  await tabsGone();
  expect(await createDraftStore("alice", "acme").take("p1")).toEqual([
    writing("r1"),
  ]);
});

it("frees a record's lock as it is dropped", async () => {
  const store = createDraftStore("alice", "acme");
  await store.keep(writing("r1"));

  await store.drop("r1");

  expect(await ids()).toEqual([]);
  await vi.waitFor(async () =>
    expect((await navigator.locks.query()).held).toEqual([]),
  );
});

it.each([
  ["record", { id: "r2" }, "acme", "p1"],
  ["page", { page: "p2" }, "acme", "p2"],
  ["organization", { org: "other" }, "other", "p1"],
])("does not open one moved to another %s", async (_, to, org, page) => {
  await leftOver("r1");
  await change("r1", to);

  expect(await createDraftStore("alice", org).take(page)).toEqual([]);
  expect(await ids()).toEqual([]);
});

it("does not open one moved to another person", async () => {
  await leftOver("r1");
  await change("r1", { user: "bora" });
  await inDb(async ({ meta }) => {
    meta.put("bora", "account");
  });

  expect(await createDraftStore("bora", "acme").take("p1")).toEqual([]);
  expect(await ids()).toEqual([]);
});

it("leaves a format it does not know until it is seven days old", async () => {
  await leftOver("r1");
  await change("r1", { format: 2 });

  expect(await createDraftStore("alice", "acme").take("p1")).toEqual([]);
  expect(await ids()).toEqual(["r1"]);

  now += KEPT_FOR_MS + 1;
  await sweepDrafts("alice");
  expect(await ids()).toEqual([]);
});

it("deletes at a load what is past seven days, and no sooner", async () => {
  await leftOver("r1");

  now += KEPT_FOR_MS;
  await sweepDrafts("alice");
  expect(await ids()).toEqual(["r1"]);

  now += 1;
  expect(await createDraftStore("alice", "acme").pages()).toEqual([]);
  await sweepDrafts("alice");
  expect(await ids()).toEqual([]);
});

it("deletes another account's records as the console loads", async () => {
  const theirs = createDraftStore("alice", "acme");
  await theirs.keep(writing("r1"));

  await sweepDrafts("bora");

  expect(await ids()).toEqual([]);
  expect(await theirs.keep(writing("r2"))).toBe("off");
  expect(await ids()).toEqual([]);
});

it("writes nothing for an account the console did not load for", async () => {
  await inDb(async ({ meta }) => {
    meta.put("bora", "account");
  });

  expect(await createDraftStore("alice", "acme").keep(writing("r1"))).toBe(
    "off",
  );
  expect(await ids()).toEqual([]);
});

it("leaves no record at sign-out, with a second tab typing", async () => {
  const one = createDraftStore("alice", "acme");
  const two = createDraftStore("alice", "acme");
  await one.keep(writing("r1"));
  await two.keep(writing("r2"));

  const out = dropDrafts();
  const typed = two.keep(writing("r2", "p1", "one more"));
  await out;

  expect(await typed).toBe("off");
  expect(await one.keep(writing("r3"))).toBe("off");
  // One that never heard of the sign-out writes nothing either.
  expect(await createDraftStore("alice", "acme").keep(writing("r4"))).toBe(
    "off",
  );
  expect(await ids()).toEqual([]);
});

it("deletes at sign-out only once a write under way has ended", async () => {
  await leftOver("r1");
  let end!: () => void;
  const writingNow = navigator.locks.request(
    "garam-cowork-drafts",
    { mode: "shared" },
    () => new Promise<void>((done) => (end = done)),
  );
  let out = false;
  const signedOut = dropDrafts().then(() => (out = true));

  await new Promise((done) => setTimeout(done, 50));
  expect(out).toBe(false);
  expect(await ids()).toEqual(["r1"]);

  end();
  await writingNow;
  await signedOut;
  expect(await ids()).toEqual([]);
});

it("keeps no record past its size, and deletes no other", async () => {
  const store = createDraftStore("alice", "acme");
  await store.keep(writing("small"));

  const large = writing("large", "p1", "x".repeat(RECORD_LIMIT));

  expect(await store.keep(large)).toBe("full");
  expect(await ids()).toEqual(["small"]);
});

it("keeps no record past the origin's size", async () => {
  const store = createDraftStore("alice", "acme");
  const line = "x".repeat(RECORD_LIMIT - 1000);
  for (let i = 0; i < 10; i++) {
    expect(await store.keep(writing(`r${i}`, "p1", line))).toBe("kept");
  }

  expect(await store.keep(writing("r10", "p1", line))).toBe("full");
  expect(await store.keep(writing("r0", "p1", line))).toBe("kept");
  expect(await ids()).toHaveLength(10);
});

it("says full where the browser's quota is", async () => {
  vi.spyOn(crypto.subtle, "encrypt").mockRejectedValue(
    new DOMException("", "QuotaExceededError"),
  );

  expect(await createDraftStore("alice", "acme").keep(writing("r1"))).toBe(
    "full",
  );
});

it("deletes a page's records on the second refusal a minute on", async () => {
  await leftOver("r1");
  await leftOver("r2", "p2");
  const store = createDraftStore("alice", "acme");

  await store.access("p1", false);
  expect(await ids()).toEqual(["r1", "r2"]);
  expect(await store.take("p1")).toEqual([]);
  expect((await store.pages()).map((p) => p.page)).toEqual(["p2"]);

  now += MINUTE - 1;
  await store.access("p1", false);
  expect(await ids()).toEqual(["r1", "r2"]);

  now += 1;
  await store.access("p1", false);
  expect(await ids()).toEqual(["r2"]);
});

it("forgets a refusal once the page is the person's again", async () => {
  await leftOver("r1");
  const store = createDraftStore("alice", "acme");

  await store.access("p1", false);
  await store.access("p1", true);
  now += MINUTE;
  await store.access("p1", false);

  expect(await ids()).toEqual(["r1"]);
});

it("forgets at a load a refusal past seven days", async () => {
  await createDraftStore("alice", "acme").access("p1", false);

  now += KEPT_FOR_MS;
  await sweepDrafts("alice");
  expect(await inDb(allRefusals)).toHaveLength(1);

  now += 1;
  await sweepDrafts("alice");
  expect(await inDb(allRefusals)).toEqual([]);
});

it.each([403, 404])(
  "deletes the organization's records on a second %i for the key",
  async (status) => {
    await leftOver("r1");
    await leftOver("r2", "p1", "other");
    answers = status;

    expect(await createDraftStore("alice", "acme").take("p1")).toEqual([]);
    expect(await ids()).toEqual(["r1", "r2"]);
    expect(await createDraftStore("alice", "acme").pages()).toEqual([]);

    now += MINUTE;
    await createDraftStore("alice", "acme").take("p1");
    expect(await ids()).toEqual(["r2"]);
  },
);

it.each([401, 503])("deletes nothing on a %i for the key", async (status) => {
  await leftOver("r1");
  answers = status;

  await createDraftStore("alice", "acme").take("p1");
  now += MINUTE;
  await createDraftStore("alice", "acme").take("p1");

  expect(await ids()).toEqual(["r1"]);
});

it("keeps nothing without a key, and asks again a while later", async () => {
  answers = 503;
  const store = createDraftStore("alice", "acme");

  expect(await store.keep(writing("r1"))).toBe("off");
  expect(await store.keep(writing("r1"))).toBe("off");
  expect(asks).toHaveBeenCalledTimes(1);

  answers = 200;
  now += 15_000;
  expect(await store.keep(writing("r1"))).toBe("kept");
});

it("lists the pages with writing, newest first, and discards one", async () => {
  await leftOver("r1", "p1");
  now += 1;
  await leftOver("r2", "p2");
  const store = createDraftStore("alice", "acme");

  expect((await store.pages()).map((p) => p.page)).toEqual(["p2", "p1"]);

  await store.discard("p2");
  expect(await ids()).toEqual(["r1"]);
});

it("opens what a record holds once it has its lock", async () => {
  await leftOver("r1");
  const request = navigator.locks.request.bind(navigator.locks) as (
    ...args: unknown[]
  ) => Promise<unknown>;
  const newer = createDraftStore("alice", "acme");
  let written = false;
  vi.spyOn(navigator.locks, "request").mockImplementation(async (...args) => {
    // The tab that held it writes once more, and goes.
    if (args[0] === "garam-cowork-draft:r1" && !written) {
      written = true;
      await newer.keep({ ...writing("r1", "p1", "later"), version: 4 });
      await tabsGone();
    }
    return request(...args);
  });

  expect(await createDraftStore("alice", "acme").take("p1")).toEqual([
    { ...writing("r1", "p1", "later"), version: 4 },
  ]);
});

it("fails a transaction with the error it was aborted for", async () => {
  await leftOver("r1");
  const [record] = await stored();

  await expect(
    inDb(async ({ records }) => {
      records.add(record);
    }),
  ).rejects.toMatchObject({ name: "ConstraintError" });
});

it("says full where the database has no room left", async () => {
  const put = IDBObjectStore.prototype.put;
  vi.spyOn(IDBObjectStore.prototype, "put").mockImplementation(function (
    this: IDBObjectStore,
    ...args
  ) {
    const request = put.apply(this, args);
    if (this.name === "records") {
      // As a browser ends a transaction past its quota.
      (this.transaction as unknown as { _abort(name: string): void })._abort(
        "QuotaExceededError",
      );
    }
    return request;
  });

  expect(await createDraftStore("alice", "acme").keep(writing("r1"))).toBe(
    "full",
  );
});

it("keeps nothing and signs out where there are no web locks", async () => {
  await leftOver("r1");
  vi.spyOn(navigator, "locks", "get").mockReturnValue(
    undefined as unknown as LockManager,
  );

  expect(await createDraftStore("alice", "acme").keep(writing("r2"))).toBe(
    "off",
  );
  await dropDrafts();
  expect(await ids()).toEqual([]);
});

it("deletes at the next load what a sign-out could not", async () => {
  await leftOver("r1");
  const real = globalThis.indexedDB;
  vi.stubGlobal("indexedDB", {
    open: () => {
      throw new DOMException("", "UnknownError");
    },
  });

  await dropDrafts();
  vi.stubGlobal("indexedDB", real);
  expect(await ids()).toEqual(["r1"]);

  await sweepDrafts("alice");
  expect(await ids()).toEqual([]);

  await leftOver("r2");
  await sweepDrafts("alice");
  expect(await ids()).toEqual(["r2"]);
});

it("signs out though the database never answers", async () => {
  await leftOver("r1");
  const real = globalThis.indexedDB;
  const hung: { onerror?: () => void; error: Error }[] = [];
  vi.stubGlobal("indexedDB", {
    open: () => {
      hung.push({ error: new Error("closed") });
      return hung.at(-1)!;
    },
  });
  vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });

  let out = false;
  const signedOut = dropDrafts().then(() => (out = true));
  await vi.advanceTimersByTimeAsync(SIGN_OUT_LIMIT_MS);
  vi.useRealTimers();
  await signedOut;
  expect(out).toBe(true);

  // Lets the deletion left waiting end, with the lock it holds.
  hung.forEach((request) => request.onerror?.());
  vi.stubGlobal("indexedDB", real);
  await sweepDrafts("alice");
  expect(await ids()).toEqual([]);
});

it("is written again by the same person signed in again", async () => {
  const store = createDraftStore("alice", "acme");
  await store.keep(writing("r1"));

  await dropDrafts();
  expect(await store.keep(writing("r1"))).toBe("off");

  // Signing out failed after the deletion, or succeeded and was undone.
  await sweepDrafts("alice");
  await vi.waitFor(async () =>
    expect(await store.keep(writing("r1"))).toBe("kept"),
  );
});

it("says which account another tab loaded for, and no sign-out", async () => {
  const saw = vi.fn();
  const stop = watchAccount(saw);

  await dropDrafts();
  await sweepDrafts("bora");

  await vi.waitFor(() => expect(saw.mock.calls).toEqual([["bora"]]));
  stop();
});

it("says whether a refusal deleted what it kept", async () => {
  await leftOver("r1");
  const store = createDraftStore("alice", "acme");

  expect(await store.access("p1", false)).toBe(false);
  now += MINUTE;
  expect(await store.access("p1", false)).toBe(true);
  expect(await store.access("p1", true)).toBe(false);
});
