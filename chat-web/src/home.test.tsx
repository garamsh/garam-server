// @vitest-environment jsdom
import "fake-indexeddb/auto";

import { locks } from "node:worker_threads";

import {
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/react";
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
  // jsdom has the dialog and not its opening.
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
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
  // It asks first, and nothing is done when that is cancelled.
  const ask = screen.getByRole("dialog");
  expect(ask.textContent).not.toContain(words.againOthers);
  await userEvent.click(
    within(ask).getByRole("button", { name: words.cancel }),
  );
  fireEvent(ask, new Event("close"));
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(signOut).not.toHaveBeenCalled();
  await userEvent.click(screen.getByRole("button", { name: words.reconnect }));
  await userEvent.click(
    within(screen.getByRole("dialog")).getByRole("button", {
      name: words.reconnect,
    }),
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

type Sent = { place: number; change?: number } & Record<string, unknown>;

const message = (place: number, more: Partial<Sent> = {}): Sent => ({
  place,
  change: place,
  id: `m${place}`,
  from: "bot",
  at: Date.now(),
  text: `message ${place}`,
  ...more,
});

const asked = (w: World, name: string) =>
  w.got.filter((one) => one.word.word === name);

async function page(
  w: World,
  items: Sent[],
  given: { more?: boolean; answers?: number } = {},
) {
  const name = "chat.get";
  const count = given.answers ?? 1;
  await vi.waitFor(() => expect(asked(w, name).length).toBe(count));
  w.say(
    "envelope",
    await w.seal(
      "live",
      "chat.page",
      { chat: "c", change: 100, items, more: given.more ?? false },
      { answers: asked(w, name)[count - 1].word.id },
    ),
  );
}

async function opened() {
  const w = await drawn();
  await view(w);
  await userEvent.click(await screen.findByRole("button", { name: /Plans/ }));
  return w;
}

test("a chat that is opened is asked for, watched and read", async () => {
  const w = await opened();

  await page(w, [
    message(1, { from: "owner", text: "Hello" }),
    message(2, { text: "**Hi** there" }),
    { place: 3, change: 3, line: "stays_on_host" },
  ]);

  expect((await screen.findByText("Hi")).closest("strong")).not.toBeNull();
  expect(screen.getByText("Hello")).toBeTruthy();
  expect(screen.getByText(words.staysOnHost)).toBeTruthy();
  await vi.waitFor(() => {
    expect(asked(w, "chat.open")[0].word.data).toEqual({ chat: "c" });
    expect(asked(w, "chat.read")[0].word.data).toEqual({
      chat: "c",
      place: 3,
    });
  });
});

test("back closes the open chat", async () => {
  await opened();

  await userEvent.click(screen.getByRole("button", { name: words.back }));

  await vi.waitFor(() =>
    expect(screen.queryByRole("button", { name: words.back })).toBeNull(),
  );
});

test("earlier messages are asked for before the lowest held", async () => {
  const w = await opened();
  await page(w, [message(9)], { more: true });

  await userEvent.click(
    await screen.findByRole("button", { name: words.older }),
  );
  await page(w, [message(8)], { answers: 2 });

  expect(asked(w, "chat.get")[1].word.data).toEqual({
    chat: "c",
    before: 9,
  });
  expect(await screen.findByText("message 8")).toBeTruthy();
  expect(screen.queryByRole("button", { name: words.older })).toBeNull();
});

test("a cut text is read on", async () => {
  const w = await opened();
  await page(w, [message(1, { text: "half ", textBytes: 9 })]);

  await userEvent.click(
    await screen.findByRole("button", { name: words.readMore }),
  );
  await vi.waitFor(() => expect(asked(w, "message.get")).toHaveLength(1));
  expect(asked(w, "message.get")[0].word.data).toEqual({
    chat: "c",
    message: "m1",
    from: 5,
  });
  w.say(
    "envelope",
    await w.seal(
      "live",
      "message.part",
      { chat: "c", message: "m1", from: 5, text: "done", textBytes: 9 },
      { answers: asked(w, "message.get")[0].word.id },
    ),
  );

  expect(await screen.findByText("half done")).toBeTruthy();
  expect(screen.queryByRole("button", { name: words.readMore })).toBeNull();
});

test("a chat its computer no longer serves is taken off", async () => {
  const w = await opened();
  await page(w, [message(1)]);
  await screen.findByText("message 1");

  await vi.waitFor(() => expect(asked(w, "chat.open")).toHaveLength(1));
  w.say(
    "envelope",
    await w.seal(
      "live",
      "refused",
      { reason: "unknown" },
      { answers: asked(w, "chat.open")[0].word.id },
    ),
  );

  expect(await screen.findByText(words.chatGone)).toBeTruthy();
  expect(screen.queryByText("message 1")).toBeNull();
});

test("web access off takes the open chat off and says why", async () => {
  const w = await opened();
  await page(w, [message(1)]);
  await screen.findByText("message 1");

  await refuse(w, "web_off");

  expect(await screen.findByText(words.webOffTitle("Desk"))).toBeTruthy();
  expect(screen.queryByText("message 1")).toBeNull();
  // Nothing of the chat is named: its head says the computer's state.
  expect(
    screen.getByRole("heading", { level: 1, name: /Desk/ }).textContent,
  ).toBe(`Desk, ${words.webOff}`);
});

test("a released browser reads what it has and says why", async () => {
  const w = await opened();
  await page(w, [message(1)]);
  await screen.findByText("message 1");

  await refuse(w, "released");

  expect(await screen.findByText(words.releasedTitle("Desk"))).toBeTruthy();
  expect(screen.getByText("message 1")).toBeTruthy();
});

const box = () => screen.getByRole("textbox", { name: words.message });

async function written(text = "Do it") {
  const w = await opened();
  await page(w, [message(1)]);
  await screen.findByText("message 1");
  await userEvent.type(box(), `${text}{Enter}`);
  await vi.waitFor(() => expect(asked(w, "chat.write")).toHaveLength(1));
  return w;
}

const receipt = async (w: World, id: string, outcome: string) =>
  w.say(
    "envelope",
    await w.seal(
      "kept",
      "receipt",
      outcome === "refused" ? { outcome, reason: "limit" } : { outcome },
      { answers: id },
    ),
  );

const off = (w: World) => w.say("device", { device: w.pc, connected: false });

const sentId = (w: World) => asked(w, "chat.write")[0].word.id;

test("what is written is said to the chat, and waits for it", async () => {
  const w = await written();

  expect(asked(w, "chat.write")[0].word.data).toMatchObject({
    chat: "c",
    text: "Do it",
  });
  await vi.waitFor(() => expect((box() as HTMLTextAreaElement).value).toBe(""));
  // Its computer can be reached: nothing is said of it yet.
  expect(screen.queryByText(words.sendWaits)).toBeNull();
  off(w);
  expect(await screen.findByText(words.sendWaits)).toBeTruthy();

  await receipt(w, sentId(w), "received");
  await vi.waitFor(() =>
    expect(screen.queryByText(words.sendWaits)).toBeNull(),
  );
  expect(screen.getByText("Do it")).toBeTruthy();
});

test("words that wait can be taken back", async () => {
  const w = await written();
  off(w);

  await userEvent.click(
    await screen.findByRole("button", { name: words.takeBack }),
  );
  await vi.waitFor(() => expect(asked(w, "chat.take_back")).toHaveLength(1));
  const taking = asked(w, "chat.take_back")[0].word;
  expect(taking.data).toEqual({ sent: sentId(w) });
  await receipt(w, taking.id, "taken_back");

  expect(await screen.findByText(words.takenBack)).toBeTruthy();
});

test("words that were refused can be sent again", async () => {
  const w = await written();

  await receipt(w, sentId(w), "refused");
  await userEvent.click(
    await screen.findByRole("button", { name: words.sendAgain }),
  );

  await vi.waitFor(() => expect(asked(w, "chat.write")).toHaveLength(2));
  await vi.waitFor(() =>
    expect(screen.queryByText(words.notDelivered)).toBeNull(),
  );
  expect(screen.getAllByText("Do it")).toHaveLength(1);
});

test("a receipt that comes before its send is over is known", async () => {
  const w = await opened();
  await page(w, [message(1)]);
  await screen.findByText("message 1");
  await vi.waitFor(() => expect(asked(w, "chat.read")).toHaveLength(1));

  const sent = w.hold();
  await userEvent.type(box(), "Do it{Enter}");
  await vi.waitFor(() => expect(asked(w, "chat.write")).toHaveLength(1));
  expect((box() as HTMLTextAreaElement).value).toBe("");
  off(w);
  const took = w.hold();
  await userEvent.click(
    await screen.findByRole("button", { name: words.takeBack }),
  );
  sent();
  await vi.waitFor(() => expect(asked(w, "chat.take_back")).toHaveLength(1));
  await receipt(w, asked(w, "chat.take_back")[0].word.id, "taken_back");

  expect(await screen.findByText(words.takenBack)).toBeTruthy();
  took();
});

test("an early refusal is shown while its send goes on", async () => {
  const w = await opened();
  await page(w, [message(1)]);
  await screen.findByText("message 1");
  await vi.waitFor(() => expect(asked(w, "chat.read")).toHaveLength(1));

  const sent = w.hold();
  await userEvent.type(box(), "Do it{Enter}");
  await vi.waitFor(() => expect(asked(w, "chat.write")).toHaveLength(1));
  await receipt(w, sentId(w), "refused");

  expect(await screen.findByText(words.notDelivered)).toBeTruthy();
  sent();
});

test("what is too long stays in the box and is said", async () => {
  const w = await opened();
  await page(w, [message(1)]);
  await screen.findByText("message 1");
  const long = "a".repeat(2_000_000);

  fireEvent.change(box(), { target: { value: long } });
  fireEvent.submit(box().closest("form")!);

  expect(await screen.findByRole("alert")).toHaveProperty(
    "textContent",
    words.tooLong,
  );
  expect((box() as HTMLTextAreaElement).value).toBe(long);
  expect(asked(w, "chat.write")).toHaveLength(0);
});

test("words garam has not taken are here after the page opens anew", async () => {
  const w = await opened();
  await page(w, [message(1)]);
  await screen.findByText("message 1");
  w.down(true);
  await userEvent.type(box(), "Later{Enter}");
  await screen.findByText("Later");

  cleanup();
  draw();
  await vi.waitFor(() => expect(w.opens).toBe(2));
  await w.begin();
  await view(w);
  await userEvent.click(await screen.findByRole("button", { name: /Plans/ }));

  expect(await screen.findByText("Later")).toBeTruthy();
  off(w);
  expect(await screen.findByText(words.sendWaits)).toBeTruthy();
});

test("signing out to reconnect shows what would be lost", async () => {
  const w = await written();

  await refuse(w, "released");
  await screen.findByText(words.releasedTitle("Desk"));
  await userEvent.click(
    screen.getAllByRole("button", { name: words.reconnect })[0],
  );

  const ask = screen.getByRole("dialog");
  expect(within(ask).getByText("Do it")).toBeTruthy();
  expect(within(ask).getByText(words.unsentLost)).toBeTruthy();
  expect(screen.queryByRole("textbox")).toBeNull();
});

test("what was erased before it arrived is kept apart", async () => {
  const w = await written();

  w.say(
    "envelope",
    await w.seal("latest", "erase", {
      number: 1,
      items: [{ kind: "chat", id: "c" }],
      undelivered: [sentId(w)],
    }),
  );

  const apart = await screen.findByRole("region", { name: words.apart });
  expect(within(apart).getByText("Do it")).toBeTruthy();
  await userEvent.click(
    within(apart).getByRole("button", { name: words.discard }),
  );
  expect(screen.queryByRole("region", { name: words.apart })).toBeNull();
});

const erase = async (w: World, data: Record<string, unknown>) =>
  w.say("envelope", await w.seal("latest", "erase", { number: 1, ...data }));

const said = () => screen.queryByText("Do it");

// Its computer has the words: the line that they wait goes.
const had = async (w: World) => {
  off(w);
  await screen.findByText(words.sendWaits);
  await receipt(w, sentId(w), "received");
  await vi.waitFor(() =>
    expect(screen.queryByText(words.sendWaits)).toBeNull(),
  );
};

test("words garam cannot be reached for say that they wait", async () => {
  const w = await written();
  const fetch = w.fetch;
  vi.stubGlobal("fetch", (path: string, init?: RequestInit) =>
    path.includes("/stream")
      ? Promise.resolve(new Response(null, { status: 503 }))
      : fetch(path, init),
  );

  w.break();

  expect(await screen.findByText(words.sendWaits, {}, soon)).toBeTruthy();
});

test("received words are not drawn again once the chat is opened anew", async () => {
  const w = await written();
  await had(w);
  expect(said()).toBeTruthy();

  await userEvent.click(screen.getByRole("button", { name: words.back }));
  await vi.waitFor(() => expect(said()).toBeNull());
  await userEvent.click(screen.getByRole("button", { name: /Plans/ }));

  await screen.findByRole("button", { name: words.back });
  expect(said()).toBeNull();
});

test("words once among the items are gone with their item", async () => {
  const w = await written();
  w.say(
    "envelope",
    await w.seal("live", "chat.page", {
      chat: "c",
      change: 101,
      items: [message(2, { from: "owner", text: "Do it", sentId: sentId(w) })],
      more: false,
    }),
  );
  await vi.waitFor(() => expect(screen.getAllByText("Do it")).toHaveLength(1));
  await vi.waitFor(() => expect(screen.queryByRole("status")).toBeNull());

  await erase(w, { items: [{ kind: "message", id: "m2" }] });

  await vi.waitFor(() => expect(said()).toBeNull());
});

test.each([
  ["the chat", { items: [{ kind: "chat", id: "c" }] }],
  ["all of it", { items: [], all: true }],
])("an erase of %s takes its received words", async (_, data) => {
  const w = await written();
  await had(w);

  await erase(w, data);

  await vi.waitFor(() => expect(said()).toBeNull());
});

test("what a computer had and will not do is kept apart", async () => {
  const w = await written();
  await had(w);

  await erase(w, {
    items: [{ kind: "chat", id: "c" }],
    undelivered: [sentId(w)],
  });

  const apart = await screen.findByRole("region", { name: words.apart });
  expect(within(apart).getByText("Do it")).toBeTruthy();
});

test("reconnecting names what is still in a box", async () => {
  const w = await opened();
  await page(w, [message(1)]);
  await screen.findByText("message 1");
  await userEvent.type(box(), "Half said");

  await refuse(w, "released");
  await screen.findByText(words.releasedTitle("Desk"));
  await userEvent.click(
    screen.getAllByRole("button", { name: words.reconnect })[0],
  );

  const ask = screen.getByRole("dialog");
  expect(within(ask).getByText("Half said")).toBeTruthy();
});

test("signing out asks where words would be lost, and copies them", async () => {
  const w = await opened();
  await page(w, [message(1)]);
  await screen.findByText("message 1");
  await userEvent.type(box(), "Half said");

  await userEvent.click(screen.getByRole("button", { name: words.signOut }));

  const ask = screen.getByRole("dialog");
  expect(signOut).not.toHaveBeenCalled();
  expect(within(ask).getByText(words.signOutTitle)).toBeTruthy();
  const copy = within(ask).getByRole("button", { name: words.copy });
  const user = userEvent.setup();
  await user.click(copy);
  expect(await navigator.clipboard.readText()).toBe("Half said");
  await vi.waitFor(() => expect(copy.textContent).toBe(""));
  await userEvent.click(
    within(ask).getByRole("button", { name: words.signOut }),
  );
  expect(signOut).toHaveBeenCalled();
});

test("signing out with nothing to lose asks nothing", async () => {
  await opened();

  await userEvent.click(screen.getByRole("button", { name: words.signOut }));

  expect(signOut).toHaveBeenCalled();
  expect(screen.queryByRole("dialog")).toBeNull();
});

const entry = {
  id: "q",
  kind: "choose",
  bot: "bot",
  chat: "c",
  title: "Which day?",
  text: "Pick one.",
  at: 1,
  state: "open",
  here: true,
  digest: "d",
  buttons: [{ const: "a", title: "Monday" }],
};

const carded = async (w: World) =>
  w.say(
    "envelope",
    await w.seal("live", "view", {
      number: 1,
      whole: true,
      page: 1,
      pages: 1,
      at: Date.now(),
      bots: [{ id: "bot", name: "Helper", state: "online" }],
      chats: [{ id: "c", title: "Plans", change: 1, unread: 0 }],
      entries: [entry],
      have: [
        { kind: "bot", id: "bot" },
        { kind: "chat", id: "c" },
        { kind: "card", id: "q" },
      ],
    }),
  );

async function asking() {
  const w = await drawn();
  await carded(w);
  await userEvent.click(await screen.findByRole("button", { name: "Monday" }));
  await vi.waitFor(() => expect(asked(w, "card.answer")).toHaveLength(1));
  return w;
}

const answering = (w: World) => asked(w, "card.answer")[0].word;

test("an answer is said of the card, and its receipt settles it", async () => {
  const w = await asking();
  expect(answering(w).data).toEqual({
    card: "q",
    digest: "d",
    action: "accept",
    pick: "a",
  });
  expect(await screen.findByText(words.answerSending)).toBeTruthy();

  w.say(
    "envelope",
    await w.seal(
      "kept",
      "receipt",
      {
        outcome: "received",
        entry: {
          ...entry,
          state: "answered",
          answer: { action: "accept", pick: "a", device: "Firefox", at: 2 },
        },
      },
      { answers: answering(w).id },
    ),
  );

  expect(await screen.findByText(words.answeredOn("Firefox"))).toBeTruthy();
  expect(screen.queryByText(words.answerSending)).toBeNull();
});

test("an answer is taken back while its computer is off", async () => {
  const w = await asking();
  off(w);

  await userEvent.click(
    await screen.findByRole("button", { name: words.takeBackAnswer }),
  );

  await vi.waitFor(() =>
    expect(asked(w, "chat.take_back")[0].word.data).toEqual({
      sent: answering(w).id,
    }),
  );
});

test("an answer that waits is here after the page opens anew", async () => {
  const w = await asking();
  cleanup();
  w.got.length = 0;
  const opens = w.opens;
  vi.stubGlobal("fetch", w.fetch);
  draw();
  await vi.waitFor(() => expect(w.opens).toBeGreaterThan(opens));
  await w.begin();
  await carded(w);

  expect(await screen.findByText(words.answerSending)).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Monday" })).toBeNull();
});

test("words of a chat that is gone are copied or deleted", async () => {
  const w = await written();
  await had(w);
  await erase(w, {
    items: [{ kind: "chat", id: "c" }],
    undelivered: [sentId(w)],
  });

  await screen.findByText(words.notDelivered);
  expect(screen.queryByRole("button", { name: words.sendAgain })).toBeNull();
  const user = userEvent.setup();
  const copy = screen.getAllByRole("button", { name: words.copy });
  await user.click(copy[0]);
  expect(await navigator.clipboard.readText()).toBe("Do it");
  await user.click(screen.getAllByRole("button", { name: words.discard })[0]);
  expect(said()).toBeNull();
});

test("an answer that could not be said says so", async () => {
  const w = await drawn();
  await carded(w);
  const button = await screen.findByRole("button", { name: "Monday" });
  vi.spyOn(IDBObjectStore.prototype, "put").mockImplementation(() => {
    throw new Error("no room");
  });

  await userEvent.click(button);

  expect((await screen.findByRole("alert")).textContent).toBe(
    words.answerFailed,
  );
  vi.restoreAllMocks();
});
