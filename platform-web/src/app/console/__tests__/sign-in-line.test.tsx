import { act, render, screen } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { hydrateRoot } from "react-dom/client";
import { renderToString } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { SignInLine } from "@/app/console/_components/sign-in-line";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { API_URL, alice } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

const COOKIE = "garam-sign-in-changes-closed";

// The cookies the browser holds are the ones the next request carries.
const at = vi.hoisted(() => ({ path: "/console/orgs", query: "" }));
vi.mock("next/navigation", () => ({
  usePathname: () => at.path,
  useSearchParams: () => new URLSearchParams(at.query),
}));

vi.mock("next/headers", async () => {
  const setup = await import("@/testing/setup");
  return {
    headers: async () => setup.requestHeaders,
    cookies: async () => ({
      get: (name: string) => {
        const value = document.cookie
          .split("; ")
          .find((pair) => pair.startsWith(`${name}=`))
          ?.slice(name.length + 1);
        return value === undefined ? undefined : { name, value };
      },
    }),
  };
});

const GOOGLE = {
  id: "1",
  kind: "google",
  change: "added",
  at: "2026-12-26T12:00:00Z",
};
const EMAIL = {
  id: "2",
  kind: "email",
  change: "removed",
  at: "2026-12-27T12:00:00Z",
};

function told(...changes: object[]) {
  server.use(
    http.get(`${API_URL}/v1/me`, () =>
      HttpResponse.json({ ...alice, signInChanges: changes }),
    ),
  );
}

async function draw(locale: "en" | "ko" = "en") {
  return <LocaleProvider locale={locale}>{await SignInLine()}</LocaleProvider>;
}

const line = () => screen.queryByRole("status")?.textContent;
const close = () => act(() => screen.getByRole("button").click());

describe("the line about a changed way to sign in", () => {
  beforeEach(() => window.history.replaceState(null, "", "/console/orgs"));
  afterEach(() => {
    document.cookie = `${COOKIE}=; Path=/console; Max-Age=0`;
  });

  it("tells the newest change, and the one before once that is closed", async () => {
    told(GOOGLE, EMAIL);
    const { unmount } = render(await draw());

    expect(line()).toBe(
      "Email sign-in was disconnected on December 27. If this was not you, check your sign-in methods.",
    );
    expect(
      screen.getByRole("link", { name: "Sign-in methods" }),
    ).toHaveAttribute("href", "http://garam.localhost:3001/sign-in-methods");

    close();
    expect(line()).toBe(
      "Google sign-in was connected on December 26. If this was not you, check your sign-in methods.",
    );
    unmount();

    // Another page of this browser: the closed one stays closed.
    const next = render(await draw());
    expect(line()).toContain("December 26");
    close();
    expect(line()).toBeUndefined();
    next.unmount();
    render(await draw());
    expect(line()).toBeUndefined();
  });

  it("tells a change made after one was closed, and keeps no more than garam tells", async () => {
    document.cookie = `${COOKIE}=long-ago.1; Path=/console`;
    told(GOOGLE, EMAIL);
    render(await draw());

    expect(line()).toContain("December 27");
    close();
    expect(line()).toBeUndefined();
    expect(document.cookie).toContain(`${COOKIE}=1.2`);
  });

  it("names a kind it does not know in general terms", async () => {
    told({ ...GOOGLE, kind: "passkey" });
    render(await draw());

    expect(line()).toBe(
      "A sign-in method was connected on December 26. If this was not you, check your sign-in methods.",
    );
  });

  it("holds its link on the account screen the app named another for", async () => {
    at.path = "/console/account";
    at.query = "account=grn:root/iam/user/bob";
    told(GOOGLE);
    render(await draw());

    expect(
      screen.getByRole("button", { name: "Sign-in methods" }),
    ).toBeDisabled();
    expect(screen.queryByRole("link")).toBeNull();
    at.path = "/console/orgs";
    at.query = "";
  });

  it("says it in Korean", async () => {
    told(GOOGLE);
    render(await draw("ko"));

    expect(line()).toBe(
      "12월 26일에 Google 로그인을 연결했습니다. 직접 한 일이 아니면 로그인 방법을 확인하세요.",
    );
  });

  it("is not there with nothing to tell, or for who is not signed in", async () => {
    const { unmount } = render(await draw());
    expect(line()).toBeUndefined();
    unmount();

    server.use(
      http.get(`${API_URL}/v1/me`, () =>
        problem(401, "unauthenticated", "no session"),
      ),
    );
    render(await draw());
    expect(line()).toBeUndefined();
  });

  it("is drawn the same by the server and the browser's first render", async () => {
    told(GOOGLE);
    const tree = await draw();
    const host = document.body.appendChild(document.createElement("div"));
    host.innerHTML = renderToString(tree);
    const mismatch = vi.fn();

    const root = await act(async () =>
      hydrateRoot(host, tree, { onRecoverableError: mismatch }),
    );

    expect(mismatch).not.toHaveBeenCalled();
    act(() => root.unmount());
    host.remove();
  });
});
