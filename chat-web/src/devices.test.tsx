// @vitest-environment jsdom
import "fake-indexeddb/auto";

import { locks } from "node:worker_threads";

import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IDBFactory } from "fake-indexeddb";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { App } from "./app";
import { forgetAll, kept, type Kept } from "./device";
import { browserName, Devices } from "./devices";
import { run } from "./store";
import { ACCOUNT, relay } from "./testing";
import { wordsFor } from "./words";

const words = wordsFor("en-US");
// Longer than a few polls of the relay.
const soon = { timeout: 5000 };
const signedOut = vi.fn();
const bogus = {
  devices: [{ leaving: { document: "e30", signature: "AA" } }],
};
const persist = vi.fn(() => Promise.resolve(true));

beforeEach(() => {
  globalThis.indexedDB = new IDBFactory();
  // jsdom's navigator has no Web Locks, which every browser does.
  Object.defineProperty(navigator, "locks", {
    value: locks,
    configurable: true,
  });
  persist.mockClear();
  signedOut.mockClear();
  Object.defineProperty(navigator, "storage", {
    value: { persist },
    configurable: true,
  });
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

async function drawn() {
  const garam = await relay();
  vi.stubGlobal("fetch", garam.fetch);
  const view = render(<Devices words={words} onSignedOut={signedOut} />);
  return { garam, view };
}

// Approved, and the page closed.
async function approvedBrowser() {
  const { garam, view } = await drawn();
  await typeSecond(garam);
  await screen.findByText(words.confirm, {}, soon);
  await garam.confirm();
  await screen.findByText(words.approved, {}, soon);
  view.unmount();
  garam.calls.length = 0;
  return garam;
}

async function typeSecond(
  garam: Awaited<ReturnType<typeof relay>>,
  typed?: string,
) {
  garam.begin();
  const field = await screen.findByLabelText(words.typeHere, {}, soon);
  const { first, second } = await garam.numbers();
  expect(screen.getByText(first)).toBeTruthy();
  expect(screen.queryByText(second)).toBeNull();
  await userEvent.type(field, typed ?? second);
  await userEvent.click(screen.getByRole("button", { name: words.check }));
}

test("a browser is approved by two numbers and says so to garam", async () => {
  const { garam, view } = await drawn();
  await screen.findByText(words.approve);
  await typeSecond(garam);
  await screen.findByText(words.confirm, {}, soon);
  expect(await kept(ACCOUNT)).toBeUndefined();

  await garam.confirm();
  await screen.findByText(words.approved, {}, soon);

  expect(persist).toHaveBeenCalled();
  const record = (await kept(ACCOUNT))!;
  const claims = () =>
    garam.calls.filter((call) => /\/(session|leaving)$/.test(call));
  expect(claims()).toEqual([
    `PUT /v1/me/remote/devices/${record.id}/session`,
    `PUT /v1/me/remote/devices/${record.id}/leaving`,
  ]);

  // Opened again, it claims the new session and asks for no approval.
  view.unmount();
  garam.calls.length = 0;
  render(<Devices words={words} onSignedOut={signedOut} />);
  await screen.findByText(words.approved, {}, soon);
  expect(claims()).toHaveLength(2);
  expect(garam.calls.some((call) => call.includes("approvals"))).toBe(false);
});

test("a wrong number ends the approval and keeps nothing", async () => {
  const { garam } = await drawn();
  await typeSecond(garam, "not it");
  await screen.findByText(words.wrongNumber, {}, soon);

  expect(await kept(ACCOUNT)).toBeUndefined();
  expect(garam.calls.some((c) => c.startsWith("DELETE "))).toBe(true);
});

test("a browser the list removed forgets its keys", async () => {
  const garam = await approvedBrowser();

  await garam.remove();
  render(<Devices words={words} onSignedOut={signedOut} />);
  await screen.findByText(words.stale, {}, soon);
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test("another account signing in gives up the earlier one's keys", async () => {
  const garam = await approvedBrowser();

  garam.signIn({ account: "account-2", session: "session-2" });
  render(<Devices words={words} onSignedOut={signedOut} />);
  await screen.findByText(words.approve, {}, soon);
  expect(garam.calls).toContain("POST /v1/remote/leavings");
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test("a new list is told of, with nothing to press or delete", async () => {
  const garam = await approvedBrowser();

  await garam.beginAnew();
  render(<Devices words={words} onSignedOut={signedOut} />);
  await screen.findByText(words.newList, {}, soon);
  expect(screen.queryByRole("button")).toBeNull();
  expect(await kept(ACCOUNT)).toBeDefined();
});

test("an older list is said to be older and changes nothing", async () => {
  const garam = await approvedBrowser();

  garam.rollBack();
  render(<Devices words={words} onSignedOut={signedOut} />);
  await screen.findByText(words.olderList, {}, soon);
  expect((await kept(ACCOUNT))!.entries).toHaveLength(2);
});

test("an approval another sign-in would finish keeps nothing", async () => {
  const { garam } = await drawn();
  await typeSecond(garam);
  await screen.findByText(words.confirm, {}, soon);

  garam.signIn({ session: "session-2" });
  await garam.confirm();
  await screen.findByText(words.ended, {}, soon);
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test("an entry that does not come ends the wait", async () => {
  const { garam } = await drawn();
  await typeSecond(garam);
  await screen.findByText(words.confirm, {}, soon);

  const later = Date.now() + 151_000;
  vi.spyOn(Date, "now").mockReturnValue(later);
  await screen.findByText(words.ended, {}, soon);
});

test("an approval by code is not taken part in", async () => {
  const { garam } = await drawn();
  garam.begin("qr");
  await screen.findByText(words.chooseNumbers, {}, soon);
  expect(garam.calls.some((c) => c.includes("/parts/"))).toBe(false);
});

type Relay = Awaited<ReturnType<typeof relay>>;

/** Answers in the relay's place where `instead` gives an answer. */
function between(
  garam: Relay,
  instead: (
    call: string,
    init?: RequestInit,
  ) => Response | undefined | Promise<Response | undefined>,
) {
  vi.stubGlobal("fetch", async (path: string, init?: RequestInit) => {
    const call = `${init?.method ?? "GET"} ${path.split("?")[0]}`;
    return (await instead(call, init)) ?? garam.fetch(path, init);
  });
}

const answer = (status: number) => new Response(null, { status });
const parts = (garam: Relay) =>
  garam.calls.filter((call) => call.includes("/parts/"));
const draw = () => render(<Devices words={words} onSignedOut={signedOut} />);
const put = (record: Kept) =>
  run("browsers", "readwrite", (on) => on.put(record));

// An approved browser's record, taken off the disk again.
async function setAside() {
  const garam = await approvedBrowser();
  const record = (await kept(ACCOUNT))!;
  await forgetAll();
  return { garam, record };
}

test("a tab that waits gives way to the one that was approved", async () => {
  const { garam, record } = await setAside();
  draw();
  await screen.findByText(words.approve, {}, soon);

  // With no approval open, only the wait itself can see the other tab.
  await put(record);
  await screen.findByText(words.approved, {}, soon);
  expect(parts(garam)).toEqual([]);
});

test("nothing is committed once another tab was approved", async () => {
  const { garam, record } = await setAside();
  between(garam, async (call) => {
    if (call === "GET /v1/me/remote/approvals") await put(record);
    return undefined;
  });
  garam.begin();
  draw();
  await screen.findByText(words.approved, {}, soon);
  expect(parts(garam)).toEqual([]);
  expect(garam.calls.some((c) => c.startsWith("DELETE "))).toBe(false);
});

test("an approval another tab took is left to it", async () => {
  const { garam } = await drawn();
  between(garam, (call) =>
    call === "GET /v1/me/remote/approvals"
      ? Response.json({ approval: "a", way: "numbers", commitment: "c" })
      : undefined,
  );
  await screen.findByText(words.approve, {}, soon);
  await new Promise((done) => setTimeout(done, 1500));
  expect(screen.getByText(words.approve)).toBeTruthy();
  expect(parts(garam)).toEqual([]);
});

test("a fifth wrong number stops approvals by numbers", async () => {
  const { garam } = await drawn();
  for (let time = 1; time <= 5; time++) {
    await typeSecond(garam, "not it");
    await screen.findByText(words.wrongNumber, {}, soon);
    await userEvent.click(screen.getByRole("button", { name: words.retry }));
  }
  garam.begin();
  await screen.findByText(words.tooMany, {}, soon);
}, 30_000);

test("a lost connection while confirming keeps the keys", async () => {
  const { garam } = await drawn();
  await typeSecond(garam);
  await screen.findByText(words.confirm, {}, soon);
  let failures = 0;
  between(garam, (call) => {
    if (call !== "GET /v1/me/remote" || failures >= 2) return undefined;
    failures++;
    if (failures === 1) throw new TypeError("no network");
    return answer(503);
  });
  await garam.confirm();
  await screen.findByText(words.approved, {}, { timeout: 15_000 });
  expect(failures).toBe(2);
}, 30_000);

test("an entry found after the time is up still counts", async () => {
  const { garam } = await drawn();
  await typeSecond(garam);
  await screen.findByText(words.confirm, {}, soon);

  await garam.confirm();
  const later = Date.now() + 151_000;
  vi.spyOn(Date, "now").mockReturnValue(later);
  await screen.findByText(words.approved, {}, soon);
});

test("keys written as the sign-in ended are deleted", async () => {
  const { garam } = await drawn();
  await typeSecond(garam);
  await screen.findByText(words.confirm, {}, soon);
  between(garam, async (call) => {
    if (call === "GET /v1/me/remote" && (await kept(ACCOUNT))) {
      return answer(401);
    }
    return undefined;
  });
  await garam.confirm();
  await vi.waitFor(() => expect(signedOut).toHaveBeenCalled(), soon);
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test("the other device cancelling ends the number screen", async () => {
  const { garam } = await drawn();
  garam.begin();
  await screen.findByLabelText(words.typeHere, {}, soon);
  garam.cancel();
  await screen.findByText(words.ended, {}, soon);
});

test("two minutes end the number screen", async () => {
  const { garam } = await drawn();
  garam.begin();
  await screen.findByLabelText(words.typeHere, {}, soon);
  const later = Date.now() + 120_000;
  vi.spyOn(Date, "now").mockReturnValue(later);
  await screen.findByText(words.ended, {}, soon);
});

test("the other device cancelling ends the confirmation", async () => {
  const { garam } = await drawn();
  await typeSecond(garam);
  await screen.findByText(words.confirm, {}, soon);
  garam.cancel();
  await screen.findByText(words.ended, {}, soon);
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test("a session that ended is sent to sign in", async () => {
  vi.stubGlobal("fetch", () => Promise.resolve(answer(401)));
  draw();
  await vi.waitFor(() => expect(signedOut).toHaveBeenCalled());
});

test("a server that fails is not said to refuse the browser", async () => {
  const signals: unknown[] = [];
  vi.stubGlobal("fetch", (_: string, init?: RequestInit) => {
    signals.push(init?.signal);
    return Promise.resolve(answer(503));
  });
  draw();
  await screen.findByText(words.unreachable);
  expect(screen.queryByText(words.notApproved)).toBeNull();
  // No call waits for ever, holding every tab's lock.
  expect(signals[0]).toBeInstanceOf(AbortSignal);
});

test("keys whose leaving was not handed over are kept", async () => {
  const garam = await approvedBrowser();
  garam.signIn({ account: "account-2", session: "session-2" });
  between(garam, (call) =>
    call === "POST /v1/remote/leavings" ? answer(503) : undefined,
  );
  draw();
  await screen.findByText(words.unreachable, {}, soon);
  expect(await kept(ACCOUNT)).toBeDefined();
});

test.each([
  ["a leaving that is none", () => Response.json(bogus)],
  ["no leavings", () => answer(503)],
])("a removal is taken with %s", async (_, devices) => {
  const garam = await approvedBrowser();
  await garam.remove();
  between(garam, (call) =>
    call === "GET /v1/me/remote/devices" ? devices() : undefined,
  );
  draw();
  await screen.findByText(words.stale, {}, soon);
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test("signing out after a new list lets this browser be approved", async () => {
  const garam = await approvedBrowser();
  await garam.beginAnew();
  between(garam, (call) => {
    if (call === "GET /v1/me") return Response.json({ nickname: "Ada" });
    return call === "POST /v1/auth/logout" ? answer(204) : undefined;
  });
  const view = render(<App words={words} />);
  await screen.findByText(words.newList, {}, soon);
  await userEvent.click(screen.getByRole("button", { name: words.signOut }));
  await screen.findByText(words.signedOut, {}, soon);
  expect(await kept(ACCOUNT)).toBeUndefined();

  view.unmount();
  draw();
  await screen.findByText(words.approve, {}, soon);
});

test("a server with no remote devices shows nothing of them", async () => {
  vi.stubGlobal("fetch", () =>
    Promise.resolve(new Response(null, { status: 404 })),
  );
  const view = render(<Devices words={words} onSignedOut={signedOut} />);
  await vi.waitFor(() => expect(view.container.innerHTML).toBe(""));
});

test("a browser is named by what and where it is", () => {
  expect(
    browserName(
      "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0",
    ),
  ).toBe("Firefox, Linux");
  expect(
    browserName(
      "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 Version/18.0 Mobile/15E148 Safari/604.1",
    ),
  ).toBe("Safari, iOS");
  expect(browserName("")).toBe("Browser");
});
