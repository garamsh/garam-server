import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, delay, http } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { listMyTasks, TASK_CHANGED } from "@/features/orgs/actions";
import { LocaleProvider } from "@/lib/messages/locale-context";
import {
  answerTasks,
  coworkTask,
  ME,
  me,
  bob,
} from "@/testing/mocks/cowork-tasks";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { askedBeside } from "@/testing/beside";
import { server } from "@/testing/setup";

import { Toasts } from "../../cowork/toasts";
import { forgetStatuses } from "../../use-statuses";
import { Inbox } from "../inbox";
import { keepMenusRead } from "../menus-read";

vi.mock("next/link", () => import("@/testing/next-link"));

// One router for every render, as Next gives.
const router = vi.hoisted(() => ({ push: () => {}, refresh: () => {} }));
vi.mock("next/navigation", async () => ({
  useRouter: () => router,
  usePathname: () => "/console/orgs/acme/mail",
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
}));

// Which of the two layouts the window is wide enough for.
let wide = true;
beforeEach(() => {
  localStorage.clear();
  wide = true;
  vi.stubGlobal("matchMedia", () => ({
    matches: wide,
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
});
afterEach(() => vi.unstubAllGlobals());

const draw = (node: React.ReactNode) =>
  render(<LocaleProvider locale="en">{node}</LocaleProvider>);
const inbox = () =>
  draw(
    <>
      <Inbox
        org="acme"
        person={ME}
        initialTab="tasks"
        download="http://site.test/download"
      >
        <p>organization mail</p>
      </Inbox>
      {/* The console's layout holds where a notice stands. */}
      <Toasts />
    </>,
  );
const settle = () => new Promise((resolve) => setTimeout(resolve, 300));
const again = () => window.dispatchEvent(new Event(TASK_CHANGED));
const times = (asked: string[], line: string) =>
  asked.filter((one) => one === line).length;

const question = {
  id: "q1",
  text: "Ship it?",
  buttons: [{ label: "Yes", kind: "primary" as const }],
  by: bob,
  at: "2026-01-02T03:04:05Z",
  yours: true,
};

const tasks = () => [
  coworkTask({
    page: "p-review",
    title: "Review the plan",
    questions: 1,
    moves: ["return"],
  }),
  coworkTask({
    page: "p-self",
    title: "My own note",
    org: "globex",
    orgName: "Globex",
    requestedBy: me,
  }),
];

const TASK = "/v1/orgs/acme/cowork/pages/p-review/task";

describe("the Inbox", () => {
  it("lists two organizations' tasks under one number, a self-given one uncounted", async () => {
    answerTasks(tasks());
    inbox();
    expect(await screen.findByText("Review the plan")).toBeInTheDocument();
    expect(screen.getByText("My own note")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Globex" })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: /Tasks/ })).toHaveTextContent(
      "Tasks1",
    );
  });

  it("opens on the read the menu's number made", async () => {
    const state = answerTasks(tasks());
    // Answered before the list mounts, so nothing under way is joined.
    const read = listMyTasks();
    await read;
    keepMenusRead(read);
    inbox();
    expect(await screen.findByText("Review the plan")).toBeInTheDocument();
    await settle();
    expect(times(state.asked, "GET /v1/me/cowork/tasks")).toBe(1);
  });

  it("reads anew where the menu's read failed", async () => {
    answerTasks(tasks());
    const failed = Promise.reject(new Error("down"));
    failed.catch(() => {});
    keepMenusRead(failed);
    inbox();
    expect(await screen.findByText("Review the plan")).toBeInTheDocument();
  });

  it("asks how the shown organization's members stand beside its tasks", async () => {
    answerTasks(tasks());
    // An answer a test before this one left pending would stand in.
    forgetStatuses();
    const beside = askedBeside("*/v1/me/cowork/tasks", "/reads/statuses");

    inbox();

    expect(await screen.findByText("Review the plan")).toBeInTheDocument();
    expect(beside()).toBe(true);
  });

  it("narrows both lists to one organization", async () => {
    answerTasks(tasks());
    inbox();
    await screen.findByText("My own note");

    await userEvent.click(screen.getByRole("button", { name: "Globex" }));
    expect(screen.queryByText("Review the plan")).toBeNull();
    expect(screen.getByText("My own note")).toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: "All" }));
    expect(screen.getByText("Review the plan")).toBeInTheDocument();
  });

  it("opens a task in Cowork from its row", async () => {
    answerTasks(tasks());
    const push = vi.spyOn(router, "push");
    inbox();
    await screen.findByText("Review the plan");

    await userEvent.click(
      screen.getAllByRole("button", { name: "Open in Cowork" })[0],
    );
    expect(push).toHaveBeenCalledWith(expect.stringContaining("p-review"));
  });

  it("reads a task it opens once, and does not go on reading it", async () => {
    const state = answerTasks(tasks(), { "p-review": [question] });
    inbox();
    await userEvent.click(await screen.findByText("Review the plan"));
    expect(await screen.findByText("Ship it?")).toBeInTheDocument();
    await settle();
    expect(times(state.asked, `GET ${TASK}`)).toBe(1);
    expect(
      times(state.asked, "GET /v1/orgs/acme/cowork/pages/p-review/questions"),
    ).toBe(1);
    expect(times(state.asked, "GET /v1/me/cowork/tasks")).toBe(1);
  });

  it("keeps the open task and what was being written where a read fails", async () => {
    answerTasks(tasks(), { "p-review": [question] });
    inbox();
    await userEvent.click(await screen.findByText("Review the plan"));
    const box = await screen.findByRole("textbox");
    await userEvent.type(box, "half an answer");
    const failing = vi.fn(() => problem(500, "internal", "down"));
    server.use(
      http.get(`${API_URL}/v1/me/cowork/tasks`, failing),
      http.get(`${API_URL}/v1/orgs/:org/cowork/pages/:page/task`, failing),
    );
    again();
    await waitFor(() => expect(failing).toHaveBeenCalledTimes(2));
    expect(
      await screen.findByText("Your organizations’ tasks could not be read."),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Review the plan" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("textbox")).toHaveValue("half an answer");
  });

  it("says nothing of an open task once the person may no longer read it", async () => {
    const state = answerTasks(tasks());
    inbox();
    await userEvent.click(await screen.findByText("Review the plan"));
    await screen.findByRole("heading", { name: "Review the plan" });
    state.tasks = state.tasks.filter((t) => t.page !== "p-review");
    server.use(
      http.get(`${API_URL}/v1/orgs/:org/cowork/pages/:page/task`, () =>
        problem(403, "forbidden", "no"),
      ),
    );
    again();
    expect(
      await screen.findByText("A task you may not open"),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.queryByText("Review the plan")).not.toBeInTheDocument(),
    );
  });

  it("puts a task off once however often it is pressed, and brings it back", async () => {
    const state = answerTasks(tasks());
    const put = vi.fn();
    server.use(
      http.put(
        `${API_URL}/v1/orgs/:org/cowork/pages/:page/task/later`,
        async () => {
          put();
          await delay(100);
          const found = state.tasks[0]!;
          found.later = "2027-01-02T03:04:05Z";
          return HttpResponse.json(found);
        },
      ),
    );
    inbox();
    await userEvent.click(await screen.findByText("Review the plan"));
    const later = await screen.findByRole("button", { name: "Later" });
    await userEvent.dblClick(later);
    await screen.findByRole("button", { name: "Bring back" });
    expect(put).toHaveBeenCalledTimes(1);
    await userEvent.click(screen.getByRole("button", { name: "Bring back" }));
    await screen.findByRole("button", { name: "Later" });
    expect(times(state.asked, `DELETE ${TASK}/later`)).toBe(1);
  });

  it("folds the done ones, shows what was answered and reopens one", async () => {
    const state = answerTasks([
      coworkTask({
        page: "p-done",
        title: "Old one",
        stage: "done",
        status: "done",
        moves: ["reopen"],
        doneAt: "2026-01-03T00:00:00Z",
        questions: 1,
        answered: {
          ...question,
          answer: {
            button: 0,
            label: "Yes",
            by: me,
            at: "2026-01-03T00:00:00Z",
          },
        },
      }),
    ]);
    const moves: unknown[] = [];
    server.use(
      http.post(
        `${API_URL}/v1/orgs/:org/cowork/pages/:page/task/moves`,
        async ({ request }) => {
          moves.push(await request.json());
          return HttpResponse.json(state.tasks[0]);
        },
      ),
    );
    inbox();
    expect(await screen.findByText("No tasks for you.")).toBeInTheDocument();
    expect(screen.queryByText("Old one")).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: /Done/ }));
    const list = await screen.findByRole("list", { name: "Done" });
    expect(await within(list).findByText("Yes")).toBeInTheDocument();
    await userEvent.click(within(list).getByText("Old one"));
    await userEvent.click(
      await screen.findByRole("button", { name: "Reopen" }),
    );
    await waitFor(() =>
      expect(moves).toContainEqual({
        move: "reopen",
        over: "p-done-1",
      }),
    );
  });

  const moving = `${API_URL}/v1/orgs/:org/cowork/pages/:page/task/moves`;
  const doable = () =>
    answerTasks([
      coworkTask({
        page: "p-review",
        title: "Review the plan",
        moves: ["take", "wait", "progress", "return", "finish"],
      }),
    ]);

  it("marks a task done where the server offers that, and no other move", async () => {
    const state = doable();
    const moves: unknown[] = [];
    server.use(
      http.post(moving, async ({ request }) => {
        moves.push(await request.json());
        return HttpResponse.json(state.tasks[0]);
      }),
    );
    inbox();
    await userEvent.click(await screen.findByText("Review the plan"));
    for (const name of [/take/i, /wait/i, /progress/i, /return/i, "Reopen"]) {
      expect(screen.queryByRole("button", { name })).not.toBeInTheDocument();
    }
    await userEvent.click(
      await screen.findByRole("button", { name: "Mark done" }),
    );
    await waitFor(() =>
      expect(moves).toEqual([{ move: "finish", over: "p-review-1" }]),
    );
  });

  it("reads the task again where it was moved under the person", async () => {
    const state = doable();
    server.use(
      http.post(moving, () => {
        state.tasks[0] = {
          ...state.tasks[0]!,
          stage: "waiting",
          moves: [],
        };
        return problem(409, "conflict", "moved", {
          reason: "cowork.task_moved",
        });
      }),
    );
    inbox();
    await userEvent.click(await screen.findByText("Review the plan"));
    await userEvent.click(
      await screen.findByRole("button", { name: "Mark done" }),
    );
    expect(
      await screen.findByText("The task changed. Read it again."),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(
        screen.queryByRole("button", { name: "Mark done" }),
      ).not.toBeInTheDocument(),
    );
  });

  it("says a page nobody is assigned to is no task, and asks nothing", async () => {
    const state = answerTasks(tasks(), { "p-review": [question] });
    inbox();
    await userEvent.click(await screen.findByText("Review the plan"));
    await screen.findByRole("button", { name: "Yes" });
    state.tasks = state.tasks.filter((t) => t.page !== "p-review");
    server.use(
      http.get(`${API_URL}/v1/orgs/:org/cowork/pages/:page/task`, () =>
        problem(400, "invalid_request", "no task", { reason: "cowork.task" }),
      ),
    );
    again();
    expect(
      await screen.findByText("This is not a task any more."),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Yes" }),
    ).not.toBeInTheDocument();
    expect(screen.queryByText("Ship it?")).not.toBeInTheDocument();
    const open = screen.getByRole("link", { name: "Open in Cowork" });
    expect(open).toHaveAttribute("href", "/console/orgs/acme/cowork/p-review");
    // A link to a document is read ahead only once it is pointed at.
    expect(open).toHaveAttribute("data-prefetch", "false");
    await userEvent.click(
      screen.getByRole("button", { name: "Back to the list" }),
    );
    expect(screen.queryByText("This is not a task any more.")).toBeNull();
  });

  it("reads the questions again as the person comes back after a failed read", async () => {
    answerTasks(tasks(), { "p-review": [question] });
    let failed = false;
    server.use(
      http.get(`${API_URL}/v1/orgs/:org/cowork/pages/:page/questions`, () => {
        if (failed) return HttpResponse.json({ questions: [question] });
        failed = true;
        return problem(500, "internal", "down");
      }),
    );
    inbox();
    await userEvent.click(await screen.findByText("Review the plan"));
    await screen.findByText("It did not work.");
    window.dispatchEvent(new Event("focus"));
    expect(await screen.findByText("Ship it?")).toBeInTheDocument();
  });

  it("moves the focus with the list and the task where they take turns", async () => {
    wide = false;
    answerTasks(tasks());
    inbox();
    await userEvent.click(await screen.findByText("Review the plan"));
    expect(
      await screen.findByRole("heading", { name: "Review the plan" }),
    ).toHaveFocus();
    await userEvent.click(
      screen.getByRole("button", { name: "Back to the list" }),
    );
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: /Review the plan/ }),
      ).toHaveFocus(),
    );
  });

  it("keeps the done ones there while more are read", async () => {
    const done = (page: string, title: string) =>
      coworkTask({ page, title, stage: "done", status: "done", moves: [] });
    // The done ones are counted with the open ones, so there are some to ask for.
    const state = answerTasks([done("p-new", "Newest")]);
    server.use(
      http.get(`${API_URL}/v1/me/cowork/tasks/done`, async ({ request }) => {
        const token = new URL(request.url).searchParams.get("pageToken");
        if (token) await delay("infinite");
        return HttpResponse.json({
          tasks: [done("p-new", "Newest")],
          counts: { yours: 0, delivered: 0, doing: 0, waiting: 0, done: 2 },
          nextPageToken: "older",
        });
      }),
    );
    inbox();
    await screen.findByText("No tasks for you.");
    await userEvent.click(screen.getByRole("button", { name: /Done/ }));
    await screen.findByText("Newest");
    await userEvent.click(screen.getByRole("button", { name: "Show more" }));
    await settle();
    expect(screen.getByText("Newest")).toBeInTheDocument();
    expect(state.asked).toContain("GET /v1/me/cowork/tasks");
  });

  it("shows the answer that stands where one comes too late", async () => {
    const state = answerTasks(tasks(), { "p-review": [question] });
    server.use(
      http.post(
        `${API_URL}/v1/orgs/:org/cowork/pages/:page/questions/:q/answer`,
        () => {
          state.questions["p-review"] = [
            {
              ...question,
              answer: {
                words: "Not this week",
                by: me,
                at: "2026-01-03T00:00:00Z",
              },
            },
          ];
          // As garam answers the task of an answered question.
          state.tasks[0] = {
            ...state.tasks[0]!,
            answered: state.questions["p-review"][0],
          };
          return problem(409, "conflict", "answered", {
            reason: "cowork.answered",
          });
        },
      ),
    );
    inbox();
    await userEvent.click(await screen.findByText("Review the plan"));
    await userEvent.click(await screen.findByRole("button", { name: "Yes" }));
    expect(await screen.findByText("Not this week")).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Yes" }),
    ).not.toBeInTheDocument();
  });

  it("leads a comment's notice to its conversation and marks it read", async () => {
    const state = answerTasks([], {}, [
      {
        id: "n1",
        org: "acme",
        orgName: "Acme",
        page: "p-plan",
        comment: "c-1",
        title: "Plan",
        kind: "mentioned",
        by: bob,
        at: "2026-01-02T03:04:05Z",
        read: false,
      },
    ]);
    inbox();
    await userEvent.click(
      await screen.findByRole("tab", { name: /Notifications/ }),
    );
    const link = await screen.findByRole("link", { name: /Plan/ });
    expect(link).toHaveAttribute(
      "href",
      "/console/orgs/acme/cowork/p-plan?comment=c-1",
    );
    expect(link).toHaveTextContent("Mention");
    expect(screen.getByText("organization mail")).toBeInTheDocument();
    link.addEventListener("click", (event) => event.preventDefault());
    await userEvent.click(link);
    await waitFor(() => expect(state.bodies).toContainEqual({ ids: ["n1"] }));
  });
});

const notice = (id: string, org: string, title: string) => ({
  id,
  org,
  orgName: org === "acme" ? "Acme" : "Globex",
  page: `p-${id}`,
  title,
  kind: "mentioned" as const,
  by: bob,
  at: "2026-01-02T03:04:05Z",
  read: false,
});
const toNotices = async () =>
  userEvent.click(await screen.findByRole("tab", { name: /Notifications/ }));
const noticesTab = () => screen.getByRole("tab", { name: /Notifications/ });

describe("what a row and the lists do", () => {
  it("opens a row's menu by a long press, and not the task", async () => {
    answerTasks(tasks());
    inbox();
    const row = (await screen.findByText("Review the plan")).closest(
      "[data-row]",
    )!;

    fireEvent.pointerDown(row, { pointerType: "touch" });
    expect(
      await screen.findByRole("menuitem", { name: "Open in Cowork" }),
    ).toBeInTheDocument();
    fireEvent.pointerUp(row, { pointerType: "touch" });
    fireEvent.click(row, { detail: 1 });
    expect(screen.queryByText("Ship it?")).toBeNull();
    expect(row).not.toHaveAttribute("aria-current");
  });

  it("marks a notice read at once", async () => {
    const state = answerTasks([], {}, [notice("n1", "acme", "Plan")]);
    inbox();
    await toNotices();
    await screen.findByRole("img", { name: "Unread" });

    await userEvent.click(screen.getByRole("button", { name: "Mark as read" }));

    expect(screen.queryByRole("img", { name: "Unread" })).toBeNull();
    expect(noticesTab()).toHaveTextContent("Notifications0");
    await waitFor(() => expect(state.bodies).toContainEqual({ ids: ["n1"] }));
  });

  it("takes the mark back, and says so, where marking it read fails", async () => {
    answerTasks([], {}, [notice("n1", "acme", "Plan")]);
    server.use(
      http.post(`${API_URL}/v1/me/cowork/notices/read`, () =>
        problem(500, "internal", "down"),
      ),
    );
    inbox();
    await toNotices();
    await screen.findByRole("img", { name: "Unread" });

    await userEvent.click(screen.getByRole("button", { name: "Mark as read" }));

    expect(
      await screen.findByText("Couldn’t mark it as read."),
    ).toBeInTheDocument();
    expect(screen.getByRole("img", { name: "Unread" })).toBeInTheDocument();
    expect(noticesTab()).toHaveTextContent("Notifications1");
  });

  it("draws no filter for one organization, and keeps no choice", async () => {
    answerTasks(tasks());
    inbox();
    await userEvent.click(
      await screen.findByRole("button", { name: "Globex" }),
    );
    const [asked, own] = tasks();
    answerTasks([asked!, { ...own!, org: "acme", orgName: "Acme" }]);

    again();

    expect(await screen.findByText("Review the plan")).toBeInTheDocument();
    expect(screen.getByText("My own note")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Globex" })).toBeNull();
    expect(screen.queryByRole("button", { name: "All" })).toBeNull();
  });

  it("narrows both lists, and holds the choice as the Inbox is left", async () => {
    answerTasks(tasks(), {}, [
      notice("n1", "acme", "Acme notice"),
      notice("n2", "globex", "Globex notice"),
    ]);
    const { unmount } = inbox();
    await screen.findByText("My own note");
    await userEvent.click(screen.getByRole("button", { name: "Globex" }));
    await toNotices();
    expect(screen.queryByText("Acme notice")).toBeNull();
    expect(screen.getByText("Globex notice")).toBeInTheDocument();

    unmount();
    inbox();

    expect(
      await screen.findByRole("button", { name: "Globex", pressed: true }),
    ).toBeInTheDocument();
    expect(screen.queryByText("Review the plan")).toBeNull();
  });
});

describe("open tasks of more than one page", () => {
  it("lists the first page while the next is on its way", async () => {
    answerTasks([]);
    let answer = () => {};
    const held = new Promise<void>((done) => (answer = done));
    const counts = {
      yours: 2,
      delivered: 0,
      doing: 0,
      waiting: 0,
      done: 0,
    };
    server.use(
      http.get(`${API_URL}/v1/me/cowork/tasks`, async ({ request }) => {
        if (new URL(request.url).search === "") {
          return HttpResponse.json({
            tasks: [coworkTask({ page: "p-review", title: "Review the plan" })],
            counts,
            nextPageToken: "next",
          });
        }
        await held;
        return HttpResponse.json({
          tasks: [coworkTask({ page: "p-late", title: "The later one" })],
          counts,
        });
      }),
    );
    inbox();
    expect(await screen.findByText("Review the plan")).toBeInTheDocument();
    expect(screen.queryByText("The later one")).toBeNull();

    answer();
    expect(await screen.findByText("The later one")).toBeInTheDocument();
    expect(screen.getByText("Review the plan")).toBeInTheDocument();
  });
});

describe("an organization the Inbox's lists are without", () => {
  const counts = { yours: 1, delivered: 0, doing: 0, waiting: 0, done: 0 };
  const none = { ...counts, yours: 0 };
  const acme = coworkTask({ page: "p-review", title: "Review the plan" });
  const globex = coworkTask({
    page: "p-globex",
    title: "Globex's order",
    org: "globex",
    orgName: "Globex",
  });
  const without = [{ org: "globex", name: "Globex", state: "slow" }];
  // Globex is in no list of every organization, and answers when alone.
  const slow = (path: string, part: object, whole: object) =>
    http.get(`${API_URL}/v1/me/cowork/${path}`, ({ request }) =>
      HttpResponse.json(
        new URL(request.url).searchParams.get("org") === "globex"
          ? part
          : { ...whole, orgs: without },
      ),
    );

  it("is named over the tasks, and read alone when asked for again", async () => {
    answerTasks([]);
    server.use(
      slow("tasks", { tasks: [globex], counts }, { tasks: [acme], counts }),
    );
    inbox();
    expect(
      await screen.findByText("Globex's tasks didn't load"),
    ).toBeInTheDocument();
    expect(screen.getByText("Review the plan")).toBeInTheDocument();

    await userEvent.click(
      screen.getByRole("button", { name: "Try again: Globex" }),
    );

    expect(await screen.findByText("Globex's order")).toBeInTheDocument();
    expect(screen.queryByText("Globex's tasks didn't load")).toBeNull();
    expect(screen.getByRole("tab", { name: /Tasks/ })).toHaveTextContent(
      "Tasks2",
    );
  });

  it("stays named where reading it alone fails too", async () => {
    answerTasks([]);
    server.use(
      http.get(`${API_URL}/v1/me/cowork/tasks`, ({ request }) =>
        new URL(request.url).searchParams.has("org")
          ? problem(503, "unavailable", "no")
          : HttpResponse.json({
              tasks: [acme],
              counts: none,
              orgs: without,
            }),
      ),
    );
    inbox();
    await userEvent.click(
      await screen.findByRole("button", { name: "Try again: Globex" }),
    );
    await settle();

    expect(screen.getByText("Globex's tasks didn't load")).toBeInTheDocument();
    expect(screen.getByText("Review the plan")).toBeInTheDocument();
  });

  it("is named over the notices, as are the pages shared from outside", async () => {
    answerTasks([]);
    server.use(
      http.get(`${API_URL}/v1/me/cowork/notices`, () =>
        HttpResponse.json({
          notices: [],
          unread: 0,
          orgs: without,
          outsideOrgs: "unavailable",
        }),
      ),
    );
    inbox();
    await userEvent.click(screen.getByRole("tab", { name: /Notifications/ }));

    expect(
      await screen.findByText("Globex's notifications didn't load"),
    ).toBeInTheDocument();
    expect(
      screen.getByText("Notifications of pages shared with you didn't load"),
    ).toBeInTheDocument();
  });

  it("says more where only a list read alone has more", async () => {
    answerTasks([
      coworkTask({ page: "p-d", title: "Done", stage: "done", status: "done" }),
    ]);
    const done = (page: string, title: string, org?: string) =>
      coworkTask({
        page,
        title,
        ...(org && { org, orgName: "Globex" }),
        stage: "done",
        status: "done",
        moves: [],
      });
    server.use(
      slow(
        "tasks/done",
        {
          tasks: [done("p-g", "Globex done", "globex")],
          counts,
          nextPageToken: "older",
        },
        { tasks: [done("p-a", "Acme done")], counts },
      ),
    );
    inbox();
    await userEvent.click(await screen.findByRole("button", { name: /Done/ }));
    expect(
      await screen.findByText("Globex's tasks didn't load"),
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Show more" })).toBeNull();

    await userEvent.click(
      screen.getByRole("button", { name: "Try again: Globex" }),
    );

    expect(await screen.findByText("Globex done")).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Show more" }),
    ).toBeInTheDocument();
  });

  it("is not named where a later page holds it, and the rows are put in order", async () => {
    answerTasks([]);
    const doing = coworkTask({
      page: "p-doing",
      title: "Under way",
      stage: "doing",
    });
    server.use(
      http.get(`${API_URL}/v1/me/cowork/tasks`, ({ request }) =>
        HttpResponse.json(
          new URL(request.url).searchParams.has("pageToken")
            ? { tasks: [globex], counts }
            : { tasks: [doing], counts, orgs: without, nextPageToken: "next" },
        ),
      ),
    );
    inbox();
    const late = await screen.findByText("Globex's order");

    expect(screen.queryByText("Globex's tasks didn't load")).toBeNull();
    expect(late.compareDocumentPosition(screen.getByText("Under way"))).toBe(
      Node.DOCUMENT_POSITION_FOLLOWING,
    );
  });

  it("stays named where reading it alone answers without it again", async () => {
    answerTasks([]);
    server.use(
      slow(
        "tasks",
        { tasks: [], counts: none, orgs: without },
        { tasks: [acme], counts },
      ),
    );
    inbox();
    await userEvent.click(
      await screen.findByRole("button", { name: "Try again: Globex" }),
    );
    await settle();

    expect(screen.getByText("Globex's tasks didn't load")).toBeInTheDocument();
  });

  it("is named over the done ones, and read again when asked", async () => {
    answerTasks([
      coworkTask({ page: "p-d", title: "Done", stage: "done", status: "done" }),
    ]);
    const done = coworkTask({
      page: "p-g",
      title: "Globex done",
      org: "globex",
      stage: "done",
      status: "done",
      moves: [],
    });
    server.use(
      slow("tasks/done", { tasks: [done], counts }, { tasks: [], counts }),
    );
    inbox();
    await userEvent.click(await screen.findByRole("button", { name: /Done/ }));
    await userEvent.click(
      await screen.findByRole("button", { name: "Try again: Globex" }),
    );

    expect(await screen.findByText("Globex done")).toBeInTheDocument();
    expect(screen.queryByText("Globex's tasks didn't load")).toBeNull();
  });

  it("reads it alone for the notices when asked again", async () => {
    answerTasks([]);
    let alone = 0;
    server.use(
      http.get(`${API_URL}/v1/me/cowork/notices`, ({ request }) => {
        const of = new URL(request.url).searchParams.get("org");
        if (of === "globex") alone++;
        return HttpResponse.json({
          notices: [],
          unread: 0,
          ...(of === null && { orgs: without }),
        });
      }),
    );
    inbox();
    await userEvent.click(screen.getByRole("tab", { name: /Notifications/ }));
    await screen.findByText("Globex's notifications didn't load");
    await userEvent.click(
      screen.getByRole("button", { name: "Try again: Globex" }),
    );
    await settle();

    expect(alone).toBeGreaterThan(0);
    expect(screen.queryByText("Globex's notifications didn't load")).toBeNull();
  });

  it("says the skills a seat's bot waits for are accepted in the PC app", async () => {
    answerTasks([]);
    server.use(
      http.get(`${API_URL}/v1/me/bot-seats`, () =>
        HttpResponse.json({
          seats: [
            {
              organization: {
                grn: "grn:root/iam/organization/acme",
                id: "grn:root/iam/organization/acme",
                name: "Acme",
              },
              seat: "grn:acme/iam/seat/n1",
              state: "filled",
              terms: {
                version: 1,
                name: "Night desk",
                job: "",
                at: "2026-12-20T00:00:00Z",
              },
              skillsWaiting: 2,
            },
          ],
        }),
      ),
    );
    inbox();
    await userEvent.click(screen.getByRole("tab", { name: /Notifications/ }));
    await userEvent.click(await screen.findByText("Skills to accept: 2"));

    expect(
      await screen.findByText("You can accept in the PC app"),
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Accept/ })).toBeNull();
  });

  it("keeps an application and its window where its seats can't be read", async () => {
    answerTasks([]);
    let reads = 0;
    let down = false;
    server.use(
      http.get(`${API_URL}/v1/orgs`, () =>
        HttpResponse.json({
          organizations: [
            {
              grn: "grn:root/iam/organization/acme",
              name: "Acme",
              createdAt: "2026-12-20T00:00:00Z",
            },
          ],
        }),
      ),
      http.post(`${API_URL}/v1/orgs/acme/permission-checks`, () =>
        HttpResponse.json({
          results: [{ action: "iam:bot.register", decision: "allow" }],
        }),
      ),
      http.get(`${API_URL}/v1/orgs/acme/seats`, () => {
        reads++;
        if (down) return problem(503, "unavailable", "down");
        return HttpResponse.json({
          seats: [
            {
              id: "grn:acme/iam/seat/n1",
              state: "applied",
              version: 2,
              name: "Night desk",
              job: "",
              instructionsShown: false,
              teams: [],
              request: {
                id: "r1",
                by: "member",
                member: { id: "grn:root/iam/user/mina", name: "Mina" },
                version: 2,
                at: "2026-12-20T00:00:00Z",
              },
            },
          ],
        });
      }),
    );
    inbox();
    await userEvent.click(screen.getByRole("tab", { name: /Notifications/ }));
    await userEvent.click(
      await screen.findByText("Mina applied for the 'Night desk' seat"),
    );
    await userEvent.click(
      await screen.findByRole("button", { name: "Approve" }),
    );
    expect(await screen.findByRole("dialog")).toBeInTheDocument();

    down = true;
    const before = reads;
    again();
    await waitFor(() => expect(reads).toBeGreaterThan(before));
    await settle();

    expect(screen.getByRole("dialog")).toBeInTheDocument();
    expect(
      screen.getAllByText("Mina applied for the 'Night desk' seat").length,
    ).toBeGreaterThan(0);
    expect(
      screen.getByText("The seat requests could not be read"),
    ).toBeInTheDocument();
  });
});
