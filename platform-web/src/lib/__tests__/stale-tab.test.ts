// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  isOffered,
  keepsWriting,
  setOffered,
  unsavedWords,
  watchForNewVersion,
} from "@/lib/stale-tab";

const action = { method: "POST", headers: { "next-action": "0".repeat(42) } };
const unknown = () =>
  new Response(null, {
    status: 404,
    headers: { "x-nextjs-action-not-found": "1" },
  });

function tab() {
  const server = vi.fn(async () => unknown());
  window.fetch = server;
  const load = vi.fn();
  watchForNewVersion(load);
  return { server, load };
}

const returnToTab = () => document.dispatchEvent(new Event("visibilitychange"));

// Each tab's listeners are taken down with it, so one test's tab does not
// load in the next one's place.
const listening: [string, EventListenerOrEventListenerObject][] = [];

beforeEach(() => {
  vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible");
  const add = document.addEventListener.bind(document);
  vi.spyOn(document, "addEventListener").mockImplementation((type, one) => {
    listening.push([type, one]);
    add(type, one);
  });
});

afterEach(() => {
  for (const [type, one] of listening.splice(0)) {
    document.removeEventListener(type, one);
  }
  vi.restoreAllMocks();
  setOffered(false);
  sessionStorage.clear();
  document.body.innerHTML = "";
});

describe("a tab older than the server", () => {
  it("asks once, and answers itself from then on", async () => {
    const { server } = tab();

    const first = await window.fetch("/console", action);
    const second = await window.fetch("/console", action);

    expect(server).toHaveBeenCalledTimes(1);
    expect([first.status, second.status]).toEqual([404, 404]);
  });

  it("loads anew as it is returned to, with nothing to lose", async () => {
    const { load } = tab();
    await window.fetch("/console", action);
    expect(load).not.toHaveBeenCalled();

    await vi.waitFor(() => expect(isOffered()).toBe("version"));
    returnToTab();

    await vi.waitFor(() => expect(load).toHaveBeenCalledTimes(1));
  });

  it("does not load over writing only the screen holds, and says so", async () => {
    const { load } = tab();
    const stop = keepsWriting({
      held: async () => "unkept",
      words: () => "a drawing's label",
    });

    await window.fetch("/console", action);
    await vi.waitFor(() => expect(isOffered()).toBe("unsaved"));
    returnToTab();
    await new Promise((done) => setTimeout(done, 0));

    expect(load).not.toHaveBeenCalled();
    expect(unsavedWords()).toBe("a drawing's label");
    stop();
  });

  it("loads anew where the browser keeps the writing", async () => {
    const { load } = tab();
    const stop = keepsWriting({ held: async () => "kept", words: () => "" });

    await window.fetch("/console", action);
    await vi.waitFor(() => expect(isOffered()).toBe("version"));
    returnToTab();

    await vi.waitFor(() => expect(load).toHaveBeenCalled());
    stop();
  });

  it("leaves a Cowork page's own boxes to what keeps their writing", async () => {
    const { load } = tab();
    document.body.innerHTML =
      '<div data-page-area><div contenteditable="true">saved</div></div>';
    const box = document.querySelector("[contenteditable]")!;
    // jsdom does not implement the property the browser answers.
    Object.defineProperty(box, "isContentEditable", { value: true });
    box.dispatchEvent(new Event("input", { bubbles: true }));

    await window.fetch("/console", action);
    await vi.waitFor(() => expect(isOffered()).toBe("version"));
    returnToTab();

    await vi.waitFor(() => expect(load).toHaveBeenCalled());
  });
});
