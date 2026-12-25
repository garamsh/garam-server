import { forgetUnsent } from "@garam/design/cowork/window/unsent.ts";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { forgetKept, keepCard, TASK_CHANGED } from "@/features/orgs/actions";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { answerTasks, bob, coworkTask, ME } from "@/testing/mocks/cowork-tasks";
import { API_URL } from "@/testing/mocks/handlers";
import { coworkPage } from "@/testing/mocks/cowork";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

import { ChatTasks, MessageCards, MessageMenu } from "../chat-tasks";

// One router for every render, as Next gives.
const router = vi.hoisted(() => ({ push: () => {}, refresh: () => {} }));
vi.mock("next/navigation", () => ({
  useRouter: () => router,
}));

const CREATE = `${API_URL}/v1/orgs/acme/cowork/tasks`;

beforeEach(() => {
  localStorage.clear();
  forgetUnsent();
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  );
  vi.stubGlobal("matchMedia", () => ({
    matches: false,
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
  // Every card is in sight.
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      constructor(private tell: (entries: object[]) => void) {}
      observe() {
        this.tell([{ isIntersecting: true }]);
      }
      disconnect() {}
    },
  );
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const chat = (person = ME, id = "m1") => (
  <LocaleProvider locale="en">
    <TooltipProvider>
      <ChatTasks
        org="acme"
        person={person}
        withGrn="grn:acme/iam/bot/scout"
        people={[
          { id: person, name: "Me", bot: false, you: true, owner: false },
          { ...bob, you: false, owner: false },
        ]}
      >
        <MessageMenu
          id={id}
          body={"Look at the plan\nby Friday"}
          sentAt="2026-01-02T03:04:00Z"
        />
        <MessageCards id={id} />
      </ChatTasks>
    </TooltipProvider>
  </LocaleProvider>
);

async function openDraft() {
  await userEvent.click(
    await screen.findByRole("button", { name: "Message actions" }),
  );
  await userEvent.click(
    await screen.findByRole("menuitem", { name: /Make a task|Writing/ }),
  );
  return screen.findByRole("textbox", { name: "Title" });
}

const made = coworkTask({ page: "p-made", title: "Look at the plan" });

describe("a task made from a chat", () => {
  it("is sent once, from the message's words, and stands as a card", async () => {
    answerTasks([made]);
    const sent: unknown[] = [];
    server.use(
      http.post(CREATE, async ({ request }) => {
        sent.push(await request.json());
        return HttpResponse.json(made, { status: 201 });
      }),
    );
    render(chat());
    expect(await openDraft()).toHaveValue("Look at the plan");
    await userEvent.dblClick(screen.getByRole("button", { name: "Send" }));
    expect(
      await screen.findByRole("button", {
        name: /Look at the plan.*Your turn/,
      }),
    ).toBeInTheDocument();
    expect(sent).toEqual([
      {
        title: "Look at the plan",
        body: "Look at the plan\nby Friday",
        assignee: ME,
        origin: "chat/m1",
        forOwner: false,
      },
    ]);
    expect(Object.keys(localStorage).join()).not.toContain("draft");
  });

  it("says it may have been made where no answer comes", async () => {
    answerTasks([]);
    server.use(http.post(CREATE, () => new Promise<never>(() => {})));
    render(chat());
    await openDraft();
    vi.useFakeTimers({ shouldAdvanceTime: true });
    await userEvent
      .setup({ advanceTimers: vi.advanceTimersByTime })
      .click(screen.getByRole("button", { name: "Send" }));
    await act(() => vi.advanceTimersByTimeAsync(21_000));
    expect(
      await screen.findByText(/the task may have been made/),
    ).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Title" })).toHaveValue(
      "Look at the plan",
    );
  });

  it("keeps a draft for its writer alone, and drops it at sign-out", async () => {
    answerTasks([]);
    const first = render(chat());
    await userEvent.type(await openDraft(), " soon");
    first.unmount();

    const other = render(chat("grn:root/iam/user/carol"));
    expect(await openDraft()).toHaveValue("Look at the plan");
    other.unmount();

    const back = render(chat());
    expect(await openDraft()).toHaveValue("Look at the plan soon");
    back.unmount();

    forgetUnsent();
    forgetKept();
    render(chat());
    expect(await openDraft()).toHaveValue("Look at the plan");
  });

  it("takes the card's title away once the task may no longer be read", async () => {
    answerTasks([made]);
    keepCard(ME, "acme", "m1", "p-made");
    render(chat());
    expect(
      await screen.findByRole("button", { name: /Look at the plan/ }),
    ).toBeInTheDocument();
    server.use(
      http.get(`${API_URL}/v1/orgs/:org/cowork/pages/:page/task`, () =>
        problem(500, "internal", "down"),
      ),
    );
    window.dispatchEvent(new Event(TASK_CHANGED));
    await new Promise((resolve) => setTimeout(resolve, 200));
    // A read that failed takes nothing away.
    expect(screen.getByText("Look at the plan")).toBeInTheDocument();
    server.use(
      http.get(`${API_URL}/v1/orgs/:org/cowork/pages/:page/task`, () =>
        problem(404, "not_found", "no"),
      ),
    );
    window.dispatchEvent(new Event(TASK_CHANGED));
    expect(
      await screen.findByRole("button", { name: /may not open/ }),
    ).toBeInTheDocument();
    expect(screen.queryByText("Look at the plan")).not.toBeInTheDocument();
  });

  it("opens a card's window and reads the task a bounded number of times", async () => {
    const state = answerTasks([made]);
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/cowork/pages/p-made`, () =>
        HttpResponse.json({
          id: "p-made",
          title: "Look at the plan",
          position: "a",
          kind: "page",
          properties: {},
          sheet: { properties: [], views: [] },
          access: { role: "manage", own: true },
          author: ME,
          editor: ME,
          version: 1,
          size: 0,
          createdAt: "2026-01-02T03:04:05Z",
          changedAt: "2026-01-02T03:04:05Z",
        }),
      ),
    );
    keepCard(ME, "acme", "m1", "p-made");
    const drawn = render(chat());
    await userEvent.click(
      await screen.findByRole("button", { name: /Look at the plan/ }),
    );
    await screen.findByRole("button", { name: "Open as page" });
    await new Promise((resolve) => setTimeout(resolve, 300));
    const reads = () =>
      state.asked.filter((one) => one.endsWith("/p-made/task")).length;
    const then = reads();
    expect(then).toBeLessThanOrEqual(3);
    // Drawn again, as a page read behind it does, it reads no more.
    drawn.rerender(chat());
    drawn.rerender(chat());
    await new Promise((resolve) => setTimeout(resolve, 300));
    await waitFor(() => expect(reads()).toBe(then));
  });

  const unassigned = () =>
    server.use(
      http.get(`${API_URL}/v1/orgs/:org/cowork/pages/:page/task`, () =>
        problem(400, "invalid_request", "no task", { reason: "cowork.task" }),
      ),
    );
  const changed = () => window.dispatchEvent(new Event(TASK_CHANGED));

  it("closes its window and shows no stage once the page is no task", async () => {
    answerTasks([made]);
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/cowork/pages/p-made`, () =>
        HttpResponse.json(coworkPage({ id: "p-made", title: made.title })),
      ),
    );
    keepCard(ME, "acme", "m1", "p-made");
    const push = vi.spyOn(router, "push");
    render(chat());
    await userEvent.click(
      await screen.findByRole("button", { name: /Your turn/ }),
    );
    await screen.findByRole("button", { name: "Open as page" });
    unassigned();
    changed();
    const card = await screen.findByRole("button", {
      name: "This is not a task any more.",
    });
    await waitFor(() =>
      expect(
        screen.queryByRole("button", { name: "Open as page" }),
      ).not.toBeInTheDocument(),
    );
    expect(screen.queryByText("Your turn")).not.toBeInTheDocument();
    await userEvent.click(card);
    expect(push).toHaveBeenCalledWith("/console/orgs/acme/cowork/p-made");
  });
});
