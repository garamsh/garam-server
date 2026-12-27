// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";

import { App } from "./app";
import { wordsFor } from "./words";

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

test("signing out calls the server and then shows the sign-in", async () => {
  const calls = answering({ nickname: "Ada" }, 204);
  draw();
  await screen.findByText("Signed in as Ada");
  await userEvent.click(screen.getByRole("button", { name: "Sign out" }));
  await screen.findByRole("link", { name: "Sign in" });
  expect(calls).toEqual(["GET /v1/me", "POST /v1/auth/logout"]);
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
  expect(screen.getByText("Signed in as Ada")).toBeTruthy();
});

test("a server that does not answer is not read as signed out", async () => {
  answering(502, { nickname: "Ada" });
  draw();
  await screen.findByText("Could not reach garam.");
  expect(screen.queryByRole("link", { name: "Sign in" })).toBeNull();
  await userEvent.click(screen.getByRole("button", { name: "Try again" }));
  await screen.findByText("Signed in as Ada");
});

test("the words are Korean where the browser asks for it first", () => {
  expect(wordsFor("ko-KR").signIn).toBe("로그인");
  expect(wordsFor("fr").signIn).toBe("Sign in");
});
