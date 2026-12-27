import { act, render, screen } from "@testing-library/react";
import { hydrateRoot } from "react-dom/client";
import { renderToString } from "react-dom/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { TermsLine } from "@/app/console/_components/terms-line";
import { TERMS_EFFECTIVE_DATE } from "@/lib/terms-change";
import { requestHeaders } from "@/testing/setup";

import { EFFECTIVE_DATE } from "../../../../../site-web/src/app/_components/legal-dates";

// The cookies the browser holds are the ones the next request carries.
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

const path = vi.hoisted(() => ({ current: "/console/orgs" }));
vi.mock("next/navigation", () => ({ usePathname: () => path.current }));

/** What the server draws for a request made now. */
async function draw(place: "menu" | "top" = "top") {
  return (await TermsLine({ place })) ?? <></>;
}

beforeEach(() => {
  path.current = "/console/orgs";
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(new Date("2026-12-26T12:00:00+09:00"));
  requestHeaders.set("accept-language", "ko");
  window.history.replaceState(null, "", "/console/orgs");
});

afterEach(() => {
  vi.useRealTimers();
  document.cookie = "garam-terms-closed=; Path=/console; Max-Age=0";
});

describe("the line about new terms", () => {
  it("states the day the site's pages state", () => {
    expect(TERMS_EFFECTIVE_DATE).toBe(EFFECTIVE_DATE);
  });

  it("says the day and links the texts to come, in Korean", async () => {
    render(await draw());

    expect(
      screen.getByText("약관과 개인정보 처리방침이 2027년 1월 4일에 바뀝니다", {
        exact: false,
      }),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "새 약관" })).toHaveAttribute(
      "href",
      "http://garam.localhost:3001/terms/ko/upcoming",
    );
    expect(
      screen.getByRole("link", { name: "새 개인정보 처리방침" }),
    ).toHaveAttribute(
      "href",
      "http://garam.localhost:3001/privacy/ko/upcoming",
    );
  });

  it("says the same in English", async () => {
    requestHeaders.set("accept-language", "en");

    render(await draw());

    expect(
      screen.getByText(
        "The terms and the privacy policy change on January 4, 2027",
        { exact: false },
      ),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "New terms" })).toHaveAttribute(
      "href",
      "http://garam.localhost:3001/terms/upcoming",
    );
  });

  it("stays closed in this browser once closed", async () => {
    const { unmount } = render(await draw());

    act(() => screen.getByRole("button", { name: "닫기" }).click());

    expect(screen.queryByRole("link")).not.toBeInTheDocument();
    unmount();
    render(await draw());
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
  });

  it("returns once to a browser that closed the first one", async () => {
    document.cookie = "garam-terms-closed=2027-01-04; Path=/console";

    const { unmount } = render(await draw());
    act(() => screen.getByRole("button", { name: "닫기" }).click());

    expect(screen.queryByRole("link")).not.toBeInTheDocument();
    unmount();
    render(await draw());
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
  });

  it("returns for another day's change", async () => {
    document.cookie = "garam-terms-closed=2026-06-01.2; Path=/console";

    render(await draw());

    expect(screen.getByRole("link", { name: "새 약관" })).toBeInTheDocument();
  });

  it("is there until the day begins in Korea and not from then", async () => {
    vi.setSystemTime(new Date("2027-01-03T23:59:59+09:00"));
    const { unmount } = render(await draw());
    expect(screen.getByRole("link", { name: "새 약관" })).toBeInTheDocument();
    unmount();

    vi.setSystemTime(new Date("2027-01-04T00:00:00+09:00"));
    render(await draw());
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
  });

  it.each(["/console/orgs/acme", "/console/orgs/acme/chat", "/console/chat"])(
    "stands on top of the first screen %s",
    async (at) => {
      path.current = at;

      render(await draw());

      expect(screen.getByRole("link", { name: "새 약관" })).toBeInTheDocument();
    },
  );

  it("stands on no other screen's top, and in the menu on every one", async () => {
    path.current = "/console/orgs/acme/permissions";

    const top = render(await draw());
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
    top.unmount();

    render(await draw("menu"));
    expect(screen.getByRole("link", { name: "새 약관" })).toBeInTheDocument();
  });

  it("is drawn the same by the server and the browser's first render", async () => {
    const tree = await draw();
    const host = document.body.appendChild(document.createElement("div"));
    host.innerHTML = renderToString(tree);
    const served = host.innerHTML;
    const mismatch = vi.fn();

    const root = await act(async () =>
      hydrateRoot(host, tree, { onRecoverableError: mismatch }),
    );

    expect(mismatch).not.toHaveBeenCalled();
    expect(host.innerHTML).toBe(served);
    act(() => root.unmount());
    host.remove();
  });
});
