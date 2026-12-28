// @vitest-environment jsdom
import "fake-indexeddb/auto";

import { locks } from "node:worker_threads";

import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IDBFactory } from "fake-indexeddb";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { BLINK, Home } from "./home";
import { ACCOUNT } from "./testing";
import { world } from "./testing-host";
import { wordsFor } from "./words";

const words = wordsFor("en-US");
const signOut = vi.fn();
const gone = vi.fn();
const soon = { timeout: BLINK + 3000 };

beforeEach(() => {
  globalThis.indexedDB = new IDBFactory();
  // jsdom's navigator has no Web Locks, which every browser does.
  Object.defineProperty(navigator, "locks", {
    value: locks,
    configurable: true,
  });
  signOut.mockClear();
  gone.mockClear();
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

type World = Awaited<ReturnType<typeof world>>;

function draw() {
  render(
    <Home
      words={words}
      account={ACCOUNT}
      nickname="Ada"
      onSignOut={signOut}
      onGone={gone}
    />,
  );
}

async function drawn(given?: World) {
  const w = given ?? (await world());
  vi.stubGlobal("fetch", w.fetch);
  draw();
  await vi.waitFor(() => expect(w.opens).toBe(1));
  await w.begin();
  return w;
}

const view = async (w: World) =>
  w.say(
    "envelope",
    await w.seal("live", "view", {
      number: 1,
      whole: true,
      page: 1,
      pages: 1,
      at: Date.now(),
      bots: [{ id: "bot", name: "Helper", state: "online" }],
      chats: [{ id: "c", title: "Plans", change: 1, unread: 0, bots: ["bot"] }],
      have: [
        { kind: "bot", id: "bot" },
        { kind: "chat", id: "c" },
      ],
    }),
  );

const refuse = async (w: World, reason: string) => {
  await vi.waitFor(() => expect(w.got.length).toBeGreaterThan(0));
  const answers = w.got[0].word.id;
  w.say("envelope", await w.seal("live", "refused", { reason }, { answers }));
};

const named = () => screen.queryByRole("heading", { level: 2 });

test("the chats of the one computer are listed, its name not said", async () => {
  const w = await drawn();

  await view(w);

  expect(await screen.findByText("Plans")).toBeTruthy();
  expect(screen.getByText(words.online)).toBeTruthy();
  expect(named()).toBeNull();
});

test("a computer that is off is named, and its bots are off", async () => {
  const w = await world();
  w.serve((await w.keys(2, 3)) as never, false);
  await drawn(w);

  await view(w);

  expect(await screen.findByText("Plans")).toBeTruthy();
  expect(named()!.textContent).toContain(words.hostOff("Desk"));
  expect(screen.getByText(words.offline)).toBeTruthy();
});

test("web access off is said under the computer's name", async () => {
  const w = await drawn();
  await view(w);
  await screen.findByText("Plans");

  await refuse(w, "web_off");

  const part = await screen.findByRole("region", { name: "Desk" });
  expect(await within(part).findByText(words.webOff)).toBeTruthy();
  expect(named()!.textContent).toBe("Desk");
  expect(screen.queryByText("Plans")).toBeNull();
});

test("a released browser keeps its list and can sign out", async () => {
  const w = await drawn();
  await view(w);
  await screen.findByText("Plans");

  await refuse(w, "released");
  await userEvent.click(
    await screen.findByRole("button", { name: words.reconnect }),
  );

  expect(screen.getByText(words.released)).toBeTruthy();
  expect(screen.getByText("Plans")).toBeTruthy();
  expect(screen.getByText(words.offline)).toBeTruthy();
  expect(signOut).toHaveBeenCalledOnce();
});

test("a limit is said above the list, and can be tried again", async () => {
  const w = await drawn();
  await refuse(w, "limit");
  const retry = await screen.findByRole("button", { name: words.retry });
  expect(screen.getByRole("status").textContent).toContain(words.limit);
  // The first ask was just now, and one is not made again at once.
  await new Promise((done) => setTimeout(done, 2100));
  const before = w.got.length;

  await userEvent.click(retry);

  await vi.waitFor(() =>
    expect(w.got.slice(before).map((one) => one.word.word)).toContain(
      "view.get",
    ),
  );
});

test("a browser with no computer is told how to connect one", async () => {
  const w = await world();
  await w.remove();

  await drawn(w);

  expect(await screen.findByText(words.noHostTitle)).toBeTruthy();
  expect(screen.queryByRole("heading", { name: words.chats })).toBeNull();
});

test("a second tab is told that chat is open in another", async () => {
  await drawn();
  draw();

  expect(await screen.findByText(words.elsewhereTitle)).toBeTruthy();
});

test(
  "a break is said once it has lasted",
  async () => {
    const w = await drawn();
    await view(w);
    await screen.findByText("Plans");
    const fetch = w.fetch;
    vi.stubGlobal("fetch", (path: string, init?: RequestInit) =>
      path.includes("/stream")
        ? Promise.resolve(new Response(null, { status: 503 }))
        : fetch(path, init),
    );
    const broke = Date.now();

    w.break();

    expect(await screen.findByText(words.reconnecting, {}, soon)).toBeTruthy();
    expect(Date.now() - broke).toBeGreaterThanOrEqual(BLINK);
    expect(screen.getByText("Plans")).toBeTruthy();
  },
  BLINK + 6000,
);
