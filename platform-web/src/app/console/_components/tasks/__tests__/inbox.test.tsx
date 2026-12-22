import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, delay, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { TASK_CHANGED } from "@/features/orgs/actions";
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
import { server } from "@/testing/setup";

import { Inbox } from "../inbox";
import { YoursBadge } from "../yours-badge";

// One router for every render, as Next gives.
const router = vi.hoisted(() => ({ push: () => {}, refresh: () => {} }));
vi.mock("next/navigation", () => ({
  useRouter: () => router,
  usePathname: () => "/console/orgs/acme/mail",
}));

beforeEach(() => localStorage.clear());

const draw = (node: React.ReactNode) =>
  render(<LocaleProvider locale="en">{node}</LocaleProvider>);
const inbox = () =>
  draw(
    <Inbox person={ME} initialTab="tasks">
      <p>organization mail</p>
    </Inbox>,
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
    expect(screen.getByText("Globex")).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: /Tasks/ })).toHaveTextContent(
      "Tasks1",
    );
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

describe("the menu's number", () => {
  it("is the count of the person's turn", async () => {
    answerTasks(tasks());
    draw(<YoursBadge />);
    expect(await screen.findByLabelText("1 waiting for you")).toHaveTextContent(
      "1",
    );
  });

  it("is not drawn where the server holds no tasks", async () => {
    const { container } = draw(<YoursBadge />);
    await settle();
    expect(container).toBeEmptyDOMElement();
  });
});
