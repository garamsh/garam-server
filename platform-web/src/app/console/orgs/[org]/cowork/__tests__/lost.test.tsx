import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import { dropPorts } from "@/app/console/_components/cowork/ports";
import { watchLoss } from "@/app/console/_components/remembered";
import CoworkPageNotFound from "@/app/console/orgs/[org]/cowork/[node]/not-found";
import CoworkNodePage from "@/app/console/orgs/[org]/cowork/[node]/page";
import { coworkEn as en } from "@/lib/messages/cowork.en";
import { answerCowork, coworkPage } from "@/testing/mocks/cowork";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

const refresh = vi.hoisted(() => vi.fn());
vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", async () => ({
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  useRouter: () => ({ refresh, push: () => {} }),
  useParams: () => ({ org: "acme", node: "p-plan" }),
  usePathname: () => "/console/orgs/acme/cowork/p-plan",
}));

// Longer than the open page waits before it reads again.
const LIVE_MS = 10_000;

const PAGE = `${API_URL}/v1/orgs/acme/cowork/pages/p-plan`;
const PLAN = coworkPage({
  id: "p-plan",
  title: "Launch plan",
  body: "Ship it on Monday",
  access: { role: "edit", own: false },
});

async function open() {
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
  answerCowork([PLAN]);
  await renderServerComponent(
    CoworkNodePage({
      params: Promise.resolve({ org: "acme", node: "p-plan" }),
      searchParams: Promise.resolve({}),
    }),
  );
  await screen.findByRole("textbox", { name: "Title" });
}

/** The server refuses the page from here on. */
const takeAway = () =>
  server.use(
    http.get(PAGE, () => problem(404, "not_found", "no")),
    http.patch(PAGE, () => problem(404, "not_found", "no")),
  );

const poll = () => act(() => vi.advanceTimersByTimeAsync(LIVE_MS));

afterEach(() => {
  refresh.mockClear();
  vi.useRealTimers();
  dropPorts();
});

describe("a page the reader loses", () => {
  it("leaves the screen", async () => {
    await open();
    takeAway();

    await poll();

    expect(await screen.findByText(en["cowork.closed"])).toBeInTheDocument();
    expect(screen.queryByText("Ship it on Monday")).not.toBeInTheDocument();
    expect(
      screen.queryByText(en["cowork.closed.written"]),
    ).not.toBeInTheDocument();
    // What the router kept of this and every screen is dropped.
    expect(refresh).toHaveBeenCalled();
  });

  it("shows what was not kept, to copy or to discard", async () => {
    await open();
    const user = userEvent.setup();
    const copied = vi
      .spyOn(navigator.clipboard, "writeText")
      .mockResolvedValue();
    takeAway();

    await user.type(screen.getByRole("textbox", { name: "Title" }), " draft");
    await poll();

    await screen.findByText(en["cowork.closed"]);
    await user.click(
      screen.getByRole("button", { name: en["cowork.closed.copy"] }),
    );
    expect(copied).toHaveBeenCalledWith(expect.stringContaining("draft"));

    await user.click(
      screen.getByRole("button", { name: en["cowork.closed.discard"] }),
    );
    expect(
      screen.queryByText(en["cowork.closed.written"]),
    ).not.toBeInTheDocument();
  });

  // The page drawn says `edit`; the server says `view` by the time the
  // screen is up.
  it("is read as the server now allows it", async () => {
    answerCowork([PLAN]);
    const drawn = await CoworkNodePage({
      params: Promise.resolve({ org: "acme", node: "p-plan" }),
      searchParams: Promise.resolve({}),
    });
    server.use(
      http.get(PAGE, () =>
        HttpResponse.json({ ...PLAN, access: { role: "view", own: false } }),
      ),
    );

    render(drawn);

    await waitFor(() =>
      expect(
        document.querySelector('[role="textbox"][aria-label="Title"]'),
      ).toHaveAttribute("contenteditable", "false"),
    );
    expect(screen.getByText("Ship it on Monday")).toBeInTheDocument();
  });

  it("answers nothing behind a page on show while garam is out", async () => {
    answerCowork([PLAN]);
    const drawn = await CoworkNodePage({
      params: Promise.resolve({ org: "acme", node: "p-plan" }),
      searchParams: Promise.resolve({}),
    });
    server.use(http.get(PAGE, () => HttpResponse.error()));

    expect(await drawn.props.again()).toBeNull();
  });

  it.each([403, 404])(
    "has everything forgotten where a later reading is answered %i",
    async (status) => {
      // One address is told of a refusal once in a while.
      window.history.replaceState(null, "", `/answered-${status}`);
      answerCowork([PLAN]);
      const lost = vi.fn();
      const stop = watchLoss(lost);
      const page = () =>
        CoworkNodePage({
          params: Promise.resolve({ org: "acme", node: "p-plan" }),
          searchParams: Promise.resolve({}),
        });
      const drawn = await page();
      server.use(http.get(PAGE, () => problem(status, "x", "no")));

      if (status === 403) render(await drawn.props.again());
      else await expect(page()).rejects.toThrow("NEXT_NOT_FOUND");
      if (status === 404) render(<CoworkPageNotFound />);

      await waitFor(() => expect(lost).toHaveBeenCalled());
      stop();
    },
  );

  it("has everything forgotten where another person is answered", async () => {
    answerCowork([PLAN]);
    const lost = vi.fn();
    const stop = watchLoss(lost);
    const drawn = await CoworkNodePage({
      params: Promise.resolve({ org: "acme", node: "p-plan" }),
      searchParams: Promise.resolve({}),
    });
    const first = render(await drawn.props.again());
    first.unmount();
    expect(lost).not.toHaveBeenCalled();
    server.use(
      http.get(`${API_URL}/v1/me`, () =>
        HttpResponse.json({ grn: "grn:iam:::user/ben", nickname: "ben" }),
      ),
    );

    render(await drawn.props.again());

    await waitFor(() => expect(lost).toHaveBeenCalled());
    stop();
  });

  it("stays where a read only failed", async () => {
    await open();
    server.use(http.get(PAGE, () => HttpResponse.error()));

    await poll();

    expect(screen.getByRole("textbox", { name: "Title" })).toBeInTheDocument();
    expect(screen.queryByText(en["cowork.closed"])).not.toBeInTheDocument();
  });
});
