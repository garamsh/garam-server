// @vitest-environment jsdom
import "fake-indexeddb/auto";

import { locks } from "node:worker_threads";

import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IDBFactory } from "fake-indexeddb";
import {
  afterEach,
  beforeEach,
  expect,
  onTestFinished,
  test,
  vi,
} from "vitest";

import { App } from "./app";
import { forgetAll, kept, type Kept } from "./device";
import { browserName, Devices } from "./devices";
import { run } from "./store";
import { pace } from "./join";
import { ACCOUNT, relay } from "./testing";
import { wordsFor } from "./words";

const words = wordsFor("en-US");
// Longer than a few polls of the relay.
const soon = { timeout: 5000 };
pace.poll = 20;
// An approval this page would join, had nobody taken it.
const elsewhere = { approval: "A".repeat(22), adds: "browser" };
// Long enough for the page to ask the relay several times over.
const polls = () => new Promise((done) => setTimeout(done, pace.poll * 8));
const signedOut = vi.fn();
const signOut = vi.fn(() => Promise.resolve(false));
const shown = {
  words,
  nickname: "Ada",
  onSignOut: signOut,
  onSignedOut: signedOut,
};
const bogus = {
  devices: [{ leaving: { document: "e30", signature: "AA" } }],
};
const shownCode: string[] = [];
vi.mock("./qr", () => ({
  Qr: ({ text, label }: { text: string; label: string }) => {
    shownCode.push(text);
    return <svg role="img" aria-label={label} />;
  },
}));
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
  const view = render(<Devices {...shown} />);
  return { garam, view };
}

// Approved, and the page closed.
async function approvedBrowser() {
  const { garam, view } = await drawn();
  await typeAndConnect(garam);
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
  // The first number is the only one drawn: the second is never shown.
  expect(document.body.textContent.replace(/\D/g, "")).toBe(first);
  // The sixth digit answers, with nothing more to press.
  const wrong = second === "000000" ? "000001" : "000000";
  await userEvent.type(field, typed === "wrong" ? wrong : (typed ?? second));
}

/** The person takes the device that the screen names. */
async function connect() {
  await userEvent.click(
    await screen.findByRole("button", { name: words.connect }, soon),
  );
  await screen.findByText(words.allowThere, {}, soon);
}

async function typeAndConnect(garam: Awaited<ReturnType<typeof relay>>) {
  await typeSecond(garam);
  await connect();
}

test("a browser is approved by two numbers and says so to garam", async () => {
  const { garam, view } = await drawn();
  await screen.findByText(words.waitTitle);
  await typeAndConnect(garam);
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
  render(<Devices {...shown} />);
  await screen.findByText(words.approved, {}, soon);
  expect(claims()).toHaveLength(2);
  expect(garam.calls.some((call) => call.includes("approvals"))).toBe(false);
});

test("a wrong number ends the approval and keeps nothing", async () => {
  const { garam } = await drawn();
  await typeSecond(garam, "wrong");
  await screen.findByText(words.wrongTitle, {}, soon);

  expect(await kept(ACCOUNT)).toBeUndefined();
  expect(garam.calls.some((c) => c.startsWith("DELETE "))).toBe(true);
});

test("a browser the list removed forgets its keys", async () => {
  const garam = await approvedBrowser();

  await garam.remove();
  render(<Devices {...shown} />);
  await screen.findByText(words.removedTitle, {}, soon);
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test("another account signing in gives up the earlier one's keys", async () => {
  const garam = await approvedBrowser();

  garam.signIn({ account: "account-2", session: "session-2" });
  render(<Devices {...shown} />);
  await screen.findByText(words.waitTitle, {}, soon);
  expect(garam.calls).toContain("POST /v1/remote/leavings");
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test("a new list is told of, with nothing to press or delete", async () => {
  const garam = await approvedBrowser();

  await garam.beginAnew();
  render(<Devices {...shown} />);
  await screen.findByText(words.newListTitle, {}, soon);
  // Nothing in the card; the sign-out is under it.
  expect(document.querySelector("section button")).toBeNull();
  expect(await kept(ACCOUNT)).toBeDefined();
});

test("an older list is said to be older and changes nothing", async () => {
  const garam = await approvedBrowser();

  garam.rollBack();
  render(<Devices {...shown} />);
  await screen.findByText(words.failedTitle, {}, soon);
  expect(screen.getByRole("alert").textContent).toContain(words.olderList);
  expect((await kept(ACCOUNT))!.entries).toHaveLength(2);
});

test("an approval another sign-in would finish keeps nothing", async () => {
  const { garam } = await drawn();
  await typeAndConnect(garam);

  garam.signIn({ session: "session-2" });
  await garam.confirm();
  await screen.findByText(words.failedTitle, {}, soon);
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test("an entry that does not come ends the wait", async () => {
  const { garam } = await drawn();
  await typeAndConnect(garam);

  const later = Date.now() + 151_000;
  vi.spyOn(Date, "now").mockReturnValue(later);
  await screen.findByText(words.lateTitle, {}, soon);
});

test("a browser is approved by the code it shows", async () => {
  const { garam } = await drawn();
  garam.begin("qr");
  await screen.findByRole("img", { name: words.codeLabel }, soon);
  const code = shownCode.at(-1)!;
  // Its secret goes to the screen alone.
  await garam.scan(code);
  const question = await screen.findByRole(
    "heading",
    { name: words.connectTo("Phone") },
    soon,
  );
  // Another device chose the name: it is set apart, its kind in words.
  expect(question.querySelector("bdi")?.textContent).toBe("Phone");
  expect(screen.getByText(words.kinds.phone, { selector: "p" })).toBeTruthy();
  expect(await kept(ACCOUNT)).toBeUndefined();
  await connect();
  await garam.confirm();
  await screen.findByText(words.approved, {}, soon);
  expect(await kept(ACCOUNT)).toBeDefined();
  // The code's secret goes to the screen alone.
  const secret = Buffer.from(code.slice(4), "base64url").subarray(17, 49);
  const sent = [...garam.calls, ...garam.bodies].join();
  for (const form of ["base64url", "base64", "hex"] as const) {
    expect(sent).not.toContain(secret.toString(form));
  }
  expect(sent).not.toContain(code);
});

test.each(["proof", "listedOffer"] as const)(
  "a %s that does not check out ends it, and no retry is offered",
  async (part) => {
    const { garam } = await drawn();
    garam.begin("qr");
    await screen.findByRole("img", { name: words.codeLabel }, soon);
    between(garam, async (call) => {
      if (call !== "GET /v1/me/remote/approvals") return undefined;
      const response = await garam.fetch("/v1/me/remote/approvals");
      if (!response.ok) return response;
      const open = await response.json();
      if (open.proof && part === "proof") open.proof = "A".repeat(43);
      if (open.listedOffer && part === "listedOffer") {
        const signature = open.listedOffer.signature as string;
        const other = signature[0] === "A" ? "B" : "A";
        open.listedOffer.signature = other + signature.slice(1);
      }
      return Response.json(open);
    });
    await garam.scan(shownCode.at(-1)!);

    await screen.findByText(words.failedTitle, {}, soon);
    expect(screen.getByRole("alert").textContent).toContain(words.untrusted);
    expect(screen.queryByRole("button", { name: words.startAgain })).toBeNull();
    expect(await kept(ACCOUNT)).toBeUndefined();
  },
);

test("a part another took first is not this browser's to end", async () => {
  const { garam } = await drawn();
  between(garam, (call) => (call.startsWith("PUT ") ? answer(409) : undefined));
  garam.begin();
  await screen.findByText(words.failedTitle, {}, soon);
  expect(screen.getByRole("alert").textContent).toContain(words.taken);
  expect(garam.calls.some((c) => c.startsWith("DELETE "))).toBe(false);
});

test.each([30_000, 90_000])(
  "the code goes when garam's %d ms have passed",
  async (lasts) => {
    const { garam } = await drawn();
    garam.begin("qr", lasts);
    await screen.findByRole("img", { name: words.codeLabel }, soon);
    const later = Date.now() + lasts;
    vi.spyOn(Date, "now").mockReturnValue(later);
    await screen.findByText(words.lateTitle, {}, soon);
    expect(screen.queryByRole("img", { name: words.codeLabel })).toBeNull();
  },
);

test.each([-3_600_000, 3_600_000])(
  "the time left is read by garam's clock, %d ms off this one",
  async (by) => {
    const { garam, view } = await drawn();
    view.unmount();
    garam.skew(by);
    garam.begin("qr");
    draw();
    await screen.findByRole("img", { name: words.codeLabel }, soon);
    expect(screen.getByText(/^(2m 0s|1m 5\ds) left$/)).toBeTruthy();
  },
);

test("an entry written after the approval's time is still taken", async () => {
  const { garam } = await drawn();
  await typeAndConnect(garam);
  const later = Date.now() + 130_000;
  vi.spyOn(Date, "now").mockReturnValue(later);
  await polls();
  await garam.confirm();
  await screen.findByText(words.approved, {}, soon);
});

test("a number with spaces is one try, typed or pasted", async () => {
  const { garam } = await drawn();
  garam.begin();
  const field = await screen.findByLabelText(words.typeHere, {}, soon);
  const { second } = await garam.numbers();
  await userEvent.click(field);
  await userEvent.paste(` ${second.slice(0, 3)} ${second.slice(3)}`);
  await screen.findByRole("button", { name: words.connect }, soon);
});

test("cancelling as the keys are written leaves none", async () => {
  const { garam } = await drawn();
  await typeAndConnect(garam);
  between(garam, async (call) => {
    if (call === "GET /v1/me/remote" && (await kept(ACCOUNT))) {
      screen.queryByRole("button", { name: words.cancel })?.click();
    }
    return undefined;
  });
  await garam.confirm();

  await screen.findByText(words.strandedTitle, {}, soon);
  expect(await kept(ACCOUNT)).toBeUndefined();
  expect(garam.calls.some((c) => c.endsWith("/session"))).toBe(false);
});

test("signing out as the keys are written leaves none", async () => {
  const { garam } = await drawn();
  await typeAndConnect(garam);
  signOut.mockImplementationOnce(async () => {
    await forgetAll();
    return false;
  });
  let pressed = false;
  between(garam, async (call) => {
    if (call === "GET /v1/me/remote" && !pressed && (await kept(ACCOUNT))) {
      pressed = true;
      screen.getByRole("button", { name: words.signOut }).click();
    }
    return undefined;
  });
  await garam.confirm();

  await vi.waitFor(() => expect(pressed).toBe(true), soon);
  await polls();
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test("a sign-out that fails begins the approval anew", async () => {
  const { garam } = await drawn();
  await typeSecond(garam);
  await screen.findByRole("button", { name: words.connect }, soon);
  signOut.mockResolvedValueOnce(true);
  await userEvent.click(screen.getByRole("button", { name: words.signOut }));
  await screen.findByText(words.waitTitle, {}, soon);
  expect(garam.calls.some((c) => c.startsWith("DELETE "))).toBe(true);
});

test("cancelling after the other device added this browser says so", async () => {
  const { garam } = await drawn();
  await typeSecond(garam);
  const cancel = await screen.findByRole("button", { name: words.cancel });
  await garam.confirm();
  await userEvent.click(cancel);
  await screen.findByText(words.strandedTitle, {}, soon);
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test.each(["byNumbers", "noDevice"] as const)(
  "turning from a code that is up by %s withdraws it",
  async (link) => {
    const { garam } = await drawn();
    garam.begin("qr");
    await screen.findByRole("img", { name: words.codeLabel }, soon);

    await userEvent.click(screen.getByRole("button", { name: words[link] }));
    const next = link === "byNumbers" ? words.waitTitle : words.lostTitle;
    await screen.findByText(next, {}, soon);
    expect(screen.queryByRole("img", { name: words.codeLabel })).toBeNull();
    expect(garam.calls.some((c) => c.startsWith("DELETE "))).toBe(true);
  },
);

test.each(["listedOffer", "newOffer"])(
  "a code that has a %s is left alone",
  async (offer) => {
    const { garam } = await drawn();
    between(garam, (call) =>
      call === "GET /v1/me/remote/approvals"
        ? Response.json({ ...elsewhere, way: "qr", [offer]: {} })
        : undefined,
    );
    await screen.findByText(words.waitTitle, {}, soon);
    await polls();
    expect(screen.queryByRole("img", { name: words.codeLabel })).toBeNull();
    expect(parts(garam)).toEqual([]);
  },
);

test("nothing is kept before the person takes the device", async () => {
  const { garam } = await drawn();
  await typeSecond(garam);
  await screen.findByRole("button", { name: words.connect }, soon);
  await garam.confirm();
  await polls();
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test.each(["number", "confirm"])(
  "cancelling at the %s screen ends the approval",
  async (at) => {
    const { garam } = await drawn();
    if (at === "number") {
      garam.begin();
      await screen.findByLabelText(words.typeHere, {}, soon);
    } else {
      await typeSecond(garam);
      await screen.findByRole("button", { name: words.connect }, soon);
    }
    await userEvent.click(screen.getByRole("button", { name: words.cancel }));
    await screen.findByText(words.waitTitle, {}, soon);
    expect(garam.calls.some((c) => c.startsWith("DELETE "))).toBe(true);
  },
);

test("a question left past the approval's time ends it as late", async () => {
  const { garam } = await drawn();
  await typeSecond(garam);
  await screen.findByRole("button", { name: words.connect }, soon);

  const later = Date.now() + 151_000;
  vi.spyOn(Date, "now").mockReturnValue(later);
  await screen.findByText(words.lateTitle, {}, soon);
  expect(await kept(ACCOUNT)).toBeUndefined();
  expect(garam.calls.some((c) => c.startsWith("DELETE "))).toBe(true);
});

test("the other device cancelling ends the question", async () => {
  const { garam } = await drawn();
  await typeSecond(garam);
  await screen.findByRole("button", { name: words.connect }, soon);
  garam.cancel();
  await screen.findByText(words.failedTitle, {}, soon);
});

test("the person asks for the code or has none of their devices", async () => {
  await drawn();
  await screen.findByText(words.waitTitle, {}, soon);
  await userEvent.click(screen.getByRole("button", { name: words.byCode }));
  expect(screen.getByText(words.scanTitle)).toBeTruthy();
  await userEvent.click(screen.getByRole("button", { name: words.noDevice }));
  expect(screen.getByText(words.lostTitle)).toBeTruthy();
  await userEvent.click(screen.getByRole("button", { name: words.back }));
  expect(screen.getByText(words.waitTitle)).toBeTruthy();
});

test("a removed browser's one button signs out", async () => {
  const garam = await approvedBrowser();
  await garam.remove();
  draw();
  await screen.findByText(words.removedTitle, {}, soon);
  signOut.mockClear();
  await userEvent.click(screen.getByRole("button", { name: words.signOut }));
  expect(signOut).toHaveBeenCalledOnce();
});

test.each(["phone", "pc"])(
  "an approval that adds a %s is left to it",
  async (kind) => {
    const { garam } = await drawn();
    await screen.findByText(words.waitTitle, {}, soon);
    garam.begin("numbers", 120_000, kind);
    const asked = () =>
      garam.calls.filter((call) => call.endsWith("/approvals")).length;
    const before = asked();
    await vi.waitFor(() => expect(asked()).toBeGreaterThan(before + 1), soon);
    expect(garam.calls.some((call) => call.includes("/parts/"))).toBe(false);
    expect(screen.queryByRole("button", { name: words.addThis })).toBeNull();
  },
);

test("an approval that says no kind is joined once the person asks", async () => {
  const { garam } = await drawn();
  await screen.findByText(words.waitTitle, {}, soon);
  garam.begin("numbers", 120_000, null);
  const press = await screen.findByRole(
    "button",
    { name: words.addThis },
    soon,
  );
  expect(garam.calls.some((call) => call.includes("/parts/"))).toBe(false);
  await userEvent.click(press);
  await screen.findByLabelText(words.typeHere, {}, soon);
});

test("the next approval that says no kind is asked about again", async () => {
  const { garam } = await drawn();
  garam.begin("numbers", 120_000, null);
  await screen.findByRole("button", { name: words.addThis }, soon);
  // Pressed as that one gives way to another.
  fireEvent.click(screen.getByRole("button", { name: words.addThis }));
  garam.begin("numbers", 120_000, null);
  const asked = () =>
    garam.calls.filter((call) => call.endsWith("/approvals")).length;
  const before = asked();
  await vi.waitFor(() => expect(asked()).toBeGreaterThan(before + 1), soon);
  expect(garam.calls.some((call) => call.includes("/parts/"))).toBe(false);
});

test("a session whose keys are gone signs out before an approval", async () => {
  const garam = await approvedBrowser();
  globalThis.indexedDB = new IDBFactory();
  garam.begin();
  const view = render(<Devices {...shown} />);
  await screen.findByText(words.claimedTitle, {}, soon);
  expect(garam.calls.some((call) => call.includes("approvals"))).toBe(false);
  signOut.mockClear();
  await userEvent.click(screen.getByRole("button", { name: words.signOut }));
  expect(signOut).toHaveBeenCalledOnce();
  view.unmount();

  // Signed in again it is approved as any other.
  garam.signIn({ session: "session-2" });
  render(<Devices {...shown} />);
  await screen.findByLabelText(words.typeHere, {}, soon);
});

test("keys of another device than the session's are not claimed", async () => {
  const garam = await approvedBrowser();
  garam.claim("another");
  draw();
  await screen.findByText(words.claimedTitle, {}, soon);
  expect(garam.calls.some((call) => /\/(session|leaving)$/.test(call))).toBe(
    false,
  );
});

test("a tab that waited through another's claim gives nothing", async () => {
  const { garam } = await drawn();
  await screen.findByText(words.waitTitle, {}, soon);
  // Another tab was approved, claimed, and cancelled: its keys are gone.
  garam.claim("another");
  garam.begin();
  await screen.findByText(words.claimedTitle, {}, soon);
  expect(parts(garam)).toEqual([]);
  expect(garam.calls.some((c) => c.startsWith("DELETE "))).toBe(false);
});

test("a claim made as the entry is waited for keeps no key", async () => {
  const { garam } = await drawn();
  await typeAndConnect(garam);
  garam.claim("another");
  await garam.confirm();
  await screen.findByText(words.strandedTitle, {}, soon);
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test("a sign-out that fails leaves the lost keys' screen", async () => {
  const garam = await approvedBrowser();
  globalThis.indexedDB = new IDBFactory();
  garam.begin();
  signOut.mockClear();
  signOut.mockImplementationOnce(() => Promise.resolve(true));
  draw();
  await screen.findByText(words.claimedTitle, {}, soon);
  garam.calls.length = 0;
  await userEvent.click(screen.getByRole("button", { name: words.signOut }));
  await screen.findByText(words.claimedTitle, {}, soon);
  await vi.waitFor(() => expect(garam.calls.length).toBeGreaterThan(0), soon);
  expect(garam.calls.some((call) => call.includes("approvals"))).toBe(false);
});

test("a press is answered at once, with no wait for the next poll", async () => {
  const { garam } = await drawn();
  garam.begin("numbers", 120_000, null);
  const press = await screen.findByRole(
    "button",
    { name: words.addThis },
    soon,
  );
  // The next poll is now a minute away.
  pace.poll = 60_000;
  onTestFinished(() => {
    pace.poll = 20;
  });
  await new Promise((done) => setTimeout(done, 200));
  const before = garam.calls.length;
  fireEvent.click(press);
  expect(screen.getByText(words.loading)).toBeTruthy();
  await vi.waitFor(
    () => expect(garam.calls.length).toBeGreaterThan(before),
    soon,
  );
});

test("an approval by code that says no kind shows its code once asked", async () => {
  const { garam } = await drawn();
  garam.begin("qr", 120_000, null);
  await userEvent.click(
    await screen.findByRole("button", { name: words.addThis }, soon),
  );
  await screen.findByRole("img", { name: words.codeLabel }, soon);
});

test("a joined approval that adds a phone ends and says so", async () => {
  const { garam } = await drawn();
  garam.begin("numbers", 120_000, null, "phone");
  await userEvent.click(
    await screen.findByRole("button", { name: words.addThis }, soon),
  );
  await screen.findByText(
    words.otherKind,
    { normalizer: (text) => text },
    soon,
  );
  expect(garam.calls.some((c) => c.startsWith("DELETE "))).toBe(true);
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test("a name is followed by the particle its sound takes", () => {
  const ko = wordsFor("ko-KR");
  expect(ko.connectTo("샘의 PC")).toBe("샘의 PC와 연결할까요?");
  expect(ko.connectTo("iPhone")).toBe("iPhone과 연결할까요?");
  expect(ko.waitingFor("노트북")).toBe("노트북을 기다리는 중");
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
const draw = () => render(<Devices {...shown} />);
const put = (record: Kept) =>
  run("browsers", "readwrite", (on) => on.put(record));

// An approved browser's record, taken off the disk again, in a sign-in
// that has claimed no device yet.
async function setAside() {
  const garam = await approvedBrowser();
  const record = (await kept(ACCOUNT))!;
  await forgetAll();
  garam.signIn({ session: "session-2" });
  return { garam, record };
}

test("a tab that waits gives way to the one that was approved", async () => {
  const { garam, record } = await setAside();
  draw();
  await screen.findByText(words.waitTitle, {}, soon);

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
      ? Response.json({ ...elsewhere, way: "numbers", commitment: "c" })
      : undefined,
  );
  await screen.findByText(words.waitTitle, {}, soon);
  await polls();
  expect(screen.getByText(words.waitTitle)).toBeTruthy();
  expect(parts(garam)).toEqual([]);
});

test("a fifth wrong number stops approvals by numbers", async () => {
  const { garam } = await drawn();
  for (let time = 1; time <= 5; time++) {
    await typeSecond(garam, "wrong");
    await screen.findByText(words.wrongTitle, {}, soon);
    await userEvent.click(
      screen.getByRole("button", { name: words.startAgain }),
    );
  }
  garam.begin();
  await screen.findByText(words.blockedTitle, {}, soon);
}, 30_000);

test("a lost connection while confirming keeps the keys", async () => {
  const { garam } = await drawn();
  await typeAndConnect(garam);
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
  await typeAndConnect(garam);

  await garam.confirm();
  const later = Date.now() + 151_000;
  vi.spyOn(Date, "now").mockReturnValue(later);
  await screen.findByText(words.approved, {}, soon);
});

test("keys written as the sign-in ended are deleted", async () => {
  const { garam } = await drawn();
  await typeAndConnect(garam);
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
  await screen.findByText(words.failedTitle, {}, soon);
});

test("a newer approval ends the one in hand and is not followed", async () => {
  const { garam } = await drawn();
  await typeSecond(garam);
  await screen.findByRole("button", { name: words.connect }, soon);
  const given = parts(garam).length;
  garam.begin();
  await screen.findByText(words.failedTitle, {}, soon);
  expect(screen.getByRole("button", { name: words.startAgain })).toBeTruthy();
  expect(parts(garam)).toHaveLength(given);
});

test("two minutes end the number screen", async () => {
  const { garam } = await drawn();
  garam.begin();
  await screen.findByLabelText(words.typeHere, {}, soon);
  const later = Date.now() + 120_000;
  vi.spyOn(Date, "now").mockReturnValue(later);
  await screen.findByText(words.lateTitle, {}, soon);
});

test("the other device cancelling ends the confirmation", async () => {
  const { garam } = await drawn();
  await typeAndConnect(garam);
  garam.cancel();
  await screen.findByText(words.failedTitle, {}, soon);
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
  expect(screen.queryByText(words.failedTitle)).toBeNull();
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
  await screen.findByText(words.removedTitle, {}, soon);
  expect(await kept(ACCOUNT)).toBeUndefined();
});

test("signing out after a new list lets this browser be approved", async () => {
  const garam = await approvedBrowser();
  await garam.beginAnew();
  between(garam, (call) => {
    if (call === "GET /v1/me") return Response.json({ nickname: "Ada" });
    if (call !== "POST /v1/auth/logout") return undefined;
    // The sign-in after it is another session.
    garam.signIn({ session: "session-2" });
    return answer(204);
  });
  const view = render(<App words={words} />);
  await screen.findByText(words.newListTitle, {}, soon);
  await userEvent.click(screen.getByRole("button", { name: words.signOut }));
  await screen.findByText(words.signedOut, {}, soon);
  expect(await kept(ACCOUNT)).toBeUndefined();

  view.unmount();
  draw();
  await screen.findByText(words.waitTitle, {}, soon);
});

test("a server with no remote devices shows nothing of them", async () => {
  vi.stubGlobal("fetch", () =>
    Promise.resolve(new Response(null, { status: 404 })),
  );
  const view = render(<Devices {...shown} />);
  await vi.waitFor(() => expect(view.container.innerHTML).not.toContain("…"));
  expect(view.container.querySelector("section")).toBeNull();
  expect(screen.getByRole("button", { name: words.signOut })).toBeTruthy();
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
