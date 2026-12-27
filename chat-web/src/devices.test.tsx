// @vitest-environment jsdom
import "fake-indexeddb/auto";

import { locks } from "node:worker_threads";

import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IDBFactory } from "fake-indexeddb";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { kept } from "./device";
import { browserName, Devices } from "./devices";
import { ACCOUNT, relay } from "./testing";
import { wordsFor } from "./words";

const words = wordsFor("en-US");
// Longer than a few polls of the relay.
const soon = { timeout: 5000 };
const persist = vi.fn(() => Promise.resolve(true));

beforeEach(() => {
  globalThis.indexedDB = new IDBFactory();
  // jsdom's navigator has no Web Locks, which every browser does.
  Object.defineProperty(navigator, "locks", {
    value: locks,
    configurable: true,
  });
  persist.mockClear();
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
  const view = render(<Devices words={words} />);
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
  render(<Devices words={words} />);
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
  render(<Devices words={words} />);
  await screen.findByText(words.stale, {}, soon);
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test("another account signing in gives up the earlier one's keys", async () => {
  const garam = await approvedBrowser();

  garam.signIn({ account: "account-2", session: "session-2" });
  render(<Devices words={words} />);
  await screen.findByText(words.approve, {}, soon);
  expect(garam.calls).toContain("POST /v1/remote/leavings");
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test("a new list is told of, with nothing to press or delete", async () => {
  const garam = await approvedBrowser();

  await garam.beginAnew();
  render(<Devices words={words} />);
  await screen.findByText(words.newList, {}, soon);
  expect(screen.queryByRole("button")).toBeNull();
  expect(await kept(ACCOUNT)).toBeDefined();
});

test("an older list is said to be older and changes nothing", async () => {
  const garam = await approvedBrowser();

  garam.rollBack();
  render(<Devices words={words} />);
  await screen.findByText(words.olderList, {}, soon);
  expect((await kept(ACCOUNT))!.entries).toHaveLength(2);
});

test("an approval another sign-in would finish keeps nothing", async () => {
  const { garam } = await drawn();
  await typeSecond(garam);
  await screen.findByText(words.confirm, {}, soon);

  garam.signIn({ session: "session-2" });
  await garam.confirm();
  await screen.findByText(words.notApproved, {}, soon);
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test("an entry that does not come ends the wait", async () => {
  const { garam } = await drawn();
  await typeSecond(garam);
  await screen.findByText(words.confirm, {}, soon);

  const later = Date.now() + 151_000;
  vi.spyOn(Date, "now").mockReturnValue(later);
  await screen.findByText(words.notApproved, {}, soon);
});

test("an approval by code is not taken part in", async () => {
  const { garam } = await drawn();
  garam.begin("qr");
  await screen.findByText(words.chooseNumbers, {}, soon);
  expect(garam.calls.some((c) => c.includes("/parts/"))).toBe(false);
});

test("a server with no remote devices shows nothing of them", async () => {
  vi.stubGlobal("fetch", () =>
    Promise.resolve(new Response(null, { status: 404 })),
  );
  const view = render(<Devices words={words} />);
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
