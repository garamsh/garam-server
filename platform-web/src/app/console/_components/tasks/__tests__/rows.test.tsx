import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, delay, http } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { LocaleProvider } from "@/lib/messages/locale-context";
import {
  answerTasks,
  bob,
  coworkTask,
  ME,
  me,
} from "@/testing/mocks/cowork-tasks";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

import { Inbox } from "../inbox";
import { When } from "../when";

// One router for every render, as Next gives.
const router = vi.hoisted(() => ({ push: () => {}, refresh: () => {} }));
vi.mock("next/navigation", async () => ({
  useRouter: () => router,
  usePathname: () => "/console/orgs/acme/mail",
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
}));

beforeEach(() => {
  localStorage.clear();
  vi.stubGlobal("matchMedia", () => ({
    matches: true,
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

const inbox = (sole?: boolean) =>
  render(
    <LocaleProvider locale="en">
      <Inbox
        org="acme"
        person={ME}
        initialTab="tasks"
        download="http://site.test/download"
        sole={sole}
      >
        <p>mail</p>
      </Inbox>
    </LocaleProvider>,
  );

const scout = { id: "grn:acme/iam/bot/scout", name: "Scout", bot: true };
const asks = {
  id: "p-1",
  move: "ask" as const,
  by: scout,
  at: "2026-01-02T03:04:05Z",
  status: "planned" as const,
};

const row = (title: string) =>
  screen.findByRole("button", { name: new RegExp(title) });

describe("the organization a row names", () => {
  it.each([
    ["names it for a person of several", false],
    ["leaves it out for a person of one", true],
  ])("%s", async (_name, sole) => {
    answerTasks([coworkTask({ page: "p-got", title: "Handed to me" })]);
    inbox(sole);

    const found = await row("Handed to me");
    expect(found.textContent?.includes("Acme")).toBe(!sole);
  });
});

describe("the name a task stands under", () => {
  it("is the doer's for what the person gave, never their own", async () => {
    answerTasks([
      coworkTask({
        page: "p-given",
        title: "Given out",
        stage: "doing",
        requestedBy: me,
        assignee: scout,
      }),
      coworkTask({
        page: "p-waits",
        title: "Held up",
        stage: "waiting",
        requestedBy: me,
        assignee: scout,
        next: bob,
      }),
      coworkTask({ page: "p-got", title: "Handed to me" }),
      coworkTask({ page: "p-self", title: "My own note", requestedBy: me }),
    ]);
    inbox();
    expect(await row("Given out")).toHaveTextContent("Scout");
    expect(await row("Held up")).toHaveTextContent("Scout");
    expect(await row("Held up")).not.toHaveTextContent("Bob");
    expect(await row("Handed to me")).toHaveTextContent("Bob");
    expect(await row("My own note")).not.toHaveTextContent("Alice");
  });

  it("is the asker's where the turn is a question, in row and pane", async () => {
    answerTasks(
      [
        coworkTask({
          page: "p-1",
          title: "Retry gap",
          requestedBy: me,
          assignee: scout,
          questions: 1,
          last: asks,
        }),
      ],
      {
        "p-1": [
          {
            id: "q1",
            text: "How long?",
            buttons: [],
            by: scout,
            at: asks.at,
            yours: true,
          },
        ],
      },
    );
    inbox();
    const found = await row("Retry gap");
    expect(found).toHaveTextContent("Scout");
    expect(found).not.toHaveTextContent("Alice");
    await userEvent.click(found);
    const pane = await screen.findByRole("article");
    expect(
      await within(pane).findByRole("textbox", { name: "Reply to Scout" }),
    ).toBeInTheDocument();
    expect(pane).not.toHaveTextContent("Alice");
  });

  it.each(["answer", "change"] as const)(
    "is the assignee's in review where the latest move is their %s",
    async (move) => {
      answerTasks([
        coworkTask({
          page: "p-1",
          title: "Pick a day",
          status: "review",
          requestedBy: me,
          assignee: scout,
          questions: 1,
          last: { ...asks, move: move as "change", by: me, status: "review" },
        }),
      ]);
      inbox();
      const found = await row("Pick a day");
      expect(found).toHaveTextContent("Scout");
      expect(found).not.toHaveTextContent("Alice");
    },
  );

  it("is the assignee's in review, whoever asked for the task", async () => {
    answerTasks([
      coworkTask({
        page: "p-1",
        title: "Pick a day",
        status: "review",
        requestedBy: bob,
        assignee: scout,
        last: { ...asks, move: "change", by: me, status: "review" },
      }),
    ]);
    inbox();
    const found = await row("Pick a day");
    expect(found).toHaveTextContent("Scout");
    expect(found).not.toHaveTextContent("Bob");
  });

  it.each(["ask", "return"] as const)(
    "is the one's who made the move where that was to %s",
    async (move) => {
      answerTasks([
        coworkTask({
          page: "p-1",
          title: "Pick a day",
          requestedBy: bob,
          assignee: me,
          last: { ...asks, move },
        }),
      ]);
      inbox();
      const found = await row("Pick a day");
      expect(found).toHaveTextContent("Scout");
      expect(found).not.toHaveTextContent("Bob");
    },
  );
});

describe("why a row asks for a look", () => {
  it("says that, and its stage where there is no more to say", async () => {
    const moved = (move: "assign" | "return") => ({ ...asks, move, by: bob });
    answerTasks([
      coworkTask({ page: "a", title: "Asked", questions: 1, last: asks }),
      coworkTask({ page: "b", title: "Fresh", last: moved("assign") }),
      coworkTask({ page: "c", title: "Back again", last: moved("return") }),
      coworkTask({ page: "d", title: "Under way", stage: "doing" }),
      coworkTask({ page: "e", title: "Sent", stage: "delivered" }),
    ]);
    inbox();
    expect(await row("Asked")).toHaveTextContent("Decision needed");
    expect(await row("Fresh")).toHaveTextContent("New task");
    expect(await row("Back again")).toHaveTextContent("Check needed");
    expect(await row("Under way")).toHaveTextContent("Working");
    expect(await row("Sent")).toHaveTextContent("Delivered");
    expect(await row("Under way")).not.toHaveTextContent("In progress");
  });
});

describe("a list not read yet", () => {
  it("shows that it is being read", async () => {
    answerTasks([]);
    server.use(
      http.get(`${API_URL}/v1/me/cowork/tasks`, async () => {
        await delay("infinite");
        return HttpResponse.json({});
      }),
    );
    inbox();
    expect(await screen.findByRole("status")).toHaveTextContent("Loading");
  });
});

describe("a row's moment", () => {
  it.each([
    ["today's", new Date(2026, 0, 15, 9, 5), "09:05"],
    ["this week's", new Date(2026, 0, 13, 9, 5), "Tue"],
    ["an older one", new Date(2026, 0, 2, 9, 5), "Jan 2"],
  ])("is said short, %s", (_, at, said) => {
    vi.useFakeTimers({ now: new Date(2026, 0, 15, 12, 0) });
    render(
      <LocaleProvider locale="en">
        <When value={at.toISOString()} />
      </LocaleProvider>,
    );
    expect(screen.getByText(said)).toBeInTheDocument();
  });
});
