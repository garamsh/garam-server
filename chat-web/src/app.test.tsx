// @vitest-environment jsdom
import "fake-indexeddb/auto";

import { locks } from "node:worker_threads";

import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IDBFactory } from "fake-indexeddb";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { App } from "./app";
import { run } from "./store";
import { wordsFor } from "./words";

beforeEach(() => {
  globalThis.indexedDB = new IDBFactory();
  // jsdom's navigator has no Web Locks, which every browser does.
  Object.defineProperty(navigator, "locks", {
    value: locks,
    configurable: true,
  });
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

// answering stands for the chat server, one answer to a call in order.
function answering(...answers: (number | { nickname: string })[]) {
  const calls: string[] = [];
  vi.stubGlobal("fetch", (path: string, init?: RequestInit) => {
    // The devices' part has tests of its own; this server has none.
    if (path === "/v1/me/remote") {
      return Promise.resolve(new Response(null, { status: 404 }));
    }
    calls.push(`${init?.method ?? "GET"} ${path}`);
    const next = answers.shift() ?? 500;
    return Promise.resolve(
      typeof next === "number"
        ? new Response(null, { status: next })
        : Response.json(next),
    );
  });
  return calls;
}

const draw = () => render(<App words={wordsFor("en-US")} />);

test("a browser with no session is asked to sign in and shown nothing", async () => {
  answering(401);
  draw();
  const link = await screen.findByRole("link", { name: "Sign in" });
  expect(link.getAttribute("href")).toBe("/auth/sign-in");
  expect(screen.queryByRole("button", { name: "Sign out" })).toBeNull();
});

test.each([
  ["en-US", "Privacy policy", "/privacy"],
  ["ko-KR", "개인정보 처리방침", "/privacy/ko"],
])("the page links the privacy policy in %s", async (language, name, to) => {
  answering(401);
  render(<App words={wordsFor(language)} />);
  const link = await screen.findByRole("link", { name });
  expect(link.getAttribute("href")).toBe(to);
});

test("signing out calls the server and then shows the sign-in", async () => {
  const calls = answering({ nickname: "Ada" }, 204);
  draw();
  await screen.findByText("Account: Ada");
  await userEvent.click(screen.getByRole("button", { name: "Sign out" }));
  await screen.findByRole("link", { name: "Sign in" });
  expect(calls).toEqual(["GET /v1/me", "POST /v1/auth/logout"]);
});

const keys = () => run("browsers", "readonly", (on) => on.getAll());

test.each([204, 401])(
  "a sign-out answered %i deletes the browser's keys",
  async (status) => {
    await run("browsers", "readwrite", (on) => on.put({ account: "a" }));
    answering({ nickname: "Ada" }, status);
    draw();
    await userEvent.click(
      await screen.findByRole("button", { name: "Sign out" }),
    );
    await screen.findByRole("link", { name: "Sign in" });
    expect(await keys()).toEqual([]);
  },
);

test("keys that are not deleted are not called signed out", async () => {
  answering({ nickname: "Ada" }, 204);
  draw();
  const button = await screen.findByRole("button", { name: "Sign out" });
  Object.defineProperty(navigator, "locks", {
    value: { request: () => Promise.reject(new Error("no lock")) },
    configurable: true,
  });
  await userEvent.click(button);
  expect((await screen.findByRole("alert")).textContent).toContain(
    "Could not delete",
  );
  expect(screen.queryByRole("link", { name: "Sign in" })).toBeNull();
});

test("a sign-out that fails says so and stays signed in", async () => {
  answering({ nickname: "Ada" }, 502);
  draw();
  await userEvent.click(
    await screen.findByRole("button", { name: "Sign out" }),
  );
  expect((await screen.findByRole("alert")).textContent).toContain(
    "still signed in",
  );
  expect(screen.getByText("Account: Ada")).toBeTruthy();
});

test("a server that does not answer is not read as signed out", async () => {
  answering(502, { nickname: "Ada" });
  draw();
  await screen.findByText("Could not reach garam.");
  expect(screen.queryByRole("link", { name: "Sign in" })).toBeNull();
  await userEvent.click(screen.getByRole("button", { name: "Try again" }));
  await screen.findByText("Account: Ada");
});

test("the words are Korean where the browser asks for it first", () => {
  expect(wordsFor("ko-KR").signIn).toBe("로그인");
  expect(wordsFor("fr").signIn).toBe("Sign in");
});
