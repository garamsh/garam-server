import { TooltipProvider } from "@garam/design/ui/tooltip";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { dropUnsent, keepCard, TASK_CHANGED } from "@/features/orgs/actions";
import { en } from "@/lib/messages/en";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { coworkPage } from "@/testing/mocks/cowork";
import { answerTasks, bob, coworkTask, ME } from "@/testing/mocks/cowork-tasks";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

import { ChatTasks, MessageCards, MessageMenu } from "../chat-tasks";
import { Inbox } from "../inbox";

// One router for every render, as Next gives.
const router = vi.hoisted(() => ({ push: () => {}, refresh: () => {} }));
vi.mock("next/navigation", async () => ({
  useRouter: () => router,
  usePathname: () => "/console/orgs/acme/mail",
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
}));

const REPLY = en["cowork.comment.reply"];
const SEND = en["cowork.comment.send"];
// Beside the list the box says whom it answers, the task's requester.
const REPLY_TO = en["cowork.task.task.replyTo"].replace("{name}", "Bob");
const PAGE = `${API_URL}/v1/orgs/acme/cowork/pages/p-plan`;
const COMMENTS = `${API_URL}/v1/orgs/acme/cowork/nodes/p-plan/comments`;
const task = coworkTask({ page: "p-plan", title: "Plan" });

beforeEach(() => {
  localStorage.clear();
  dropUnsent();
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  );
  vi.stubGlobal("matchMedia", () => ({
    matches: true,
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
afterEach(() => vi.unstubAllGlobals());

/** A server with the task's page, and what is sent to its comments. */
function answer({ role = "edit", question = false } = {}) {
  const tasks = answerTasks(
    [{ ...task, questions: question ? 1 : 0 }],
    question
      ? {
          "p-plan": [
            {
              id: "q1",
              text: "Ship it?",
              buttons: [{ label: "Yes", kind: "primary" }],
              by: bob,
              at: "2026-01-02T03:04:05Z",
              yours: true,
            },
          ],
        }
      : {},
  );
  const sent: unknown[] = [];
  server.use(
    http.get(PAGE, () =>
      HttpResponse.json(
        coworkPage({
          id: "p-plan",
          title: "Plan",
          body: "Ship it on Monday",
          access: { role: role as "edit", own: false },
        }),
      ),
    ),
    http.get(COMMENTS, () =>
      HttpResponse.json({
        comments: [],
        threads: [],
        version: 1,
        revision: 0,
      }),
    ),
    http.post(COMMENTS, async ({ request }) => {
      const draft = (await request.json()) as { body: string };
      sent.push(draft);
      return HttpResponse.json({
        id: "c-1",
        author: ME,
        name: "Me",
        bot: false,
        body: draft.body,
        at: "2026-12-20T09:00:00Z",
      });
    }),
  );
  return { sent, tasks };
}

async function openInInbox() {
  render(
    <LocaleProvider locale="en">
      <Inbox
        org="acme"
        person={ME}
        initialTab="tasks"
        download="http://site.test/download"
      >
        <p>mail</p>
      </Inbox>
    </LocaleProvider>,
  );
  await userEvent.click(await screen.findByRole("button", { name: /Plan/ }));
  return screen.findByRole("article");
}

const chat = (person = ME) => (
  <LocaleProvider locale="en">
    <TooltipProvider>
      <ChatTasks
        org="acme"
        person={person}
        withGrn="grn:acme/iam/bot/scout"
        people={[
          { id: person, name: "Me", bot: false, you: true, owner: false },
        ]}
      >
        <MessageMenu
          id="m1"
          body="Look at the plan"
          sentAt="2026-01-02T03:04:00Z"
        />
        <MessageCards id="m1" />
      </ChatTasks>
    </TooltipProvider>
  </LocaleProvider>
);

async function openInChat(person = ME) {
  keepCard(person, "acme", "m1", "p-plan");
  const drawn = render(chat(person));
  await userEvent.click(
    await screen.findByRole("button", { name: /Plan.*Your turn/ }),
  );
  const window = await screen.findByRole("dialog", { name: "Plan" });
  return { drawn, window };
}

const boxIn = (element: HTMLElement, name: string = REPLY) =>
  within(element).findByRole("textbox", { name });

describe.each([
  ["beside the Inbox list", openInInbox, REPLY_TO],
  ["in a chat's task window", async () => (await openInChat()).window, REPLY],
])("the reply box %s", (_, open, label) => {
  it("sends a comment about the task's page as a whole", async () => {
    const { sent, tasks } = answer();
    const at = await open();

    await userEvent.type(await boxIn(at, label), "Looks right");
    await userEvent.click(within(at).getByRole("button", { name: SEND }));

    await waitFor(() => expect(sent).toEqual([{ body: "Looks right" }]));
    expect(await within(at).findByText("Looks right")).toBeVisible();
    // A comment is no move of the task and answers nothing.
    expect(tasks.asked.filter((one) => /\/(moves|answer)/.test(one))).toEqual(
      [],
    );
  });

  it("is not there for someone who may not comment", async () => {
    answer({ role: "view" });
    const at = await open();
    await within(at).findAllByText(/Plan/);
    await new Promise((resolve) => setTimeout(resolve, 300));

    expect(within(at).queryByRole("textbox", { name: label })).toBeNull();
  });

  it("is not there where the server serves no conversations", async () => {
    answer();
    server.use(http.get(COMMENTS, () => problem(404, "not_found", "no")));
    const at = await open();
    await new Promise((resolve) => setTimeout(resolve, 300));

    expect(within(at).queryByRole("textbox", { name: label })).toBeNull();
  });

  it("gives way to the answer the task asks the person for", async () => {
    answer({ question: true });
    const at = await open();
    expect(await within(at).findByText("Ship it?")).toBeVisible();
    await new Promise((resolve) => setTimeout(resolve, 300));

    // Beside the list the question's answer box bears the same words, so
    // there is that one and no second.
    expect(within(at).queryAllByRole("textbox", { name: label })).toHaveLength(
      label === REPLY ? 0 : 1,
    );
  });
});

describe("questions beside the list", () => {
  const ask = (id: string, text: string, buttons: string[] = []) => ({
    id,
    text,
    buttons: buttons.map((label) => ({ label, kind: "default" as const })),
    by: bob,
    at: "2026-01-02T03:04:05Z",
    yours: true,
  });

  it("has a box for each, the second one's under its own", async () => {
    const { tasks } = answer({ question: true });
    tasks.tasks = [{ ...task, questions: 2 }];
    tasks.questions["p-plan"] = [
      ask("q1", "Ship it?", ["Yes"]),
      ask("q2", "Which day?"),
    ];
    const pane = await openInInbox();
    await within(pane).findByText("Which day?");

    expect(await within(pane).findAllByRole("textbox")).toHaveLength(2);
    await userEvent.type(
      await boxIn(pane, en["cowork.task.question.otherwise"]),
      "Monday",
    );
    expect(await boxIn(pane, REPLY_TO)).toHaveTextContent("");
  });

  it("leaves the box being written in as one arrives", async () => {
    const { sent, tasks } = answer();
    const pane = await openInInbox();
    await userEvent.type(await boxIn(pane, REPLY_TO), "half");

    tasks.tasks = [{ ...task, questions: 1 }];
    tasks.questions["p-plan"] = [ask("q1", "Which day?")];
    window.dispatchEvent(new Event(TASK_CHANGED));
    await within(pane).findByText("Which day?");

    const box = await boxIn(pane, REPLY_TO);
    expect(box).toHaveTextContent("half");
    await userEvent.type(box, " said");
    await userEvent.click(within(pane).getByRole("button", { name: SEND }));
    await waitFor(() => expect(sent).toEqual([{ body: "half said" }]));
    expect(
      await boxIn(pane, en["cowork.task.question.otherwise"]),
    ).toHaveTextContent("");
  });

  it("leaves a comment half written its box on coming back", async () => {
    const { tasks } = answer();
    const pane = await openInInbox();
    await userEvent.type(await boxIn(pane, REPLY_TO), "half");
    await userEvent.click(screen.getByRole("tab", { name: /Notifications/ }));

    tasks.tasks = [{ ...task, questions: 1 }];
    tasks.questions["p-plan"] = [ask("q1", "Which day?")];
    await userEvent.click(screen.getByRole("tab", { name: /Tasks/ }));
    const again = await screen.findByRole("article");
    await within(again).findByText("Which day?");

    await waitFor(async () =>
      expect(await boxIn(again, REPLY_TO)).toHaveTextContent("half"),
    );
    expect(
      await boxIn(again, en["cowork.task.question.otherwise"]),
    ).toHaveTextContent("");
  });

  it.each([
    ["withdrawn", { withdrawnAt: "2026-01-03T00:00:00Z" }, "Withdrawn"],
    [
      "answered elsewhere",
      { answer: { words: "Tuesday", by: bob, at: "2026-01-03T00:00:00Z" } },
      "Tuesday",
    ],
  ])(
    "keeps the words written for a question %s, and says it ended",
    async (_, ended, said) => {
      const { tasks } = answer({ question: true });
      tasks.tasks = [{ ...task, questions: 2 }];
      tasks.questions["p-plan"] = [
        ask("q1", "Ship it?"),
        ask("q2", "Which day?"),
      ];
      const pane = await openInInbox();
      await within(pane).findByText("Which day?");
      await userEvent.type(await boxIn(pane, REPLY_TO), "Monday");

      tasks.tasks = [{ ...task, questions: 1 }];
      tasks.questions["p-plan"] = [
        { ...ask("q1", "Ship it?"), ...ended },
        ask("q2", "Which day?"),
      ];
      window.dispatchEvent(new Event(TASK_CHANGED));

      expect(await within(pane).findByText(said)).toBeVisible();
      expect(
        within(pane).getByRole("textbox", { name: "Not sent" }),
      ).toHaveValue("Monday");
      // Neither the other question nor the comment box took them.
      for (const name of [REPLY_TO, en["cowork.task.question.otherwise"]]) {
        expect(await boxIn(pane, name)).toHaveTextContent("");
      }
    },
  );
});

describe("the box at the foot", () => {
  it("answers whom the head names, the one who handed it back", async () => {
    const { tasks } = answer();
    const scout = { id: "grn:acme/iam/bot/scout", name: "Scout", bot: true };
    tasks.tasks = [
      { ...task, last: { ...task.last, move: "return", by: scout } },
    ];
    const pane = await openInInbox();
    const name = en["cowork.task.task.replyTo"].replace("{name}", "Scout");
    expect(await boxIn(pane, name)).toBeVisible();
    expect(within(pane).queryByRole("textbox", { name: REPLY_TO })).toBeNull();
  });
});

describe("a reply not sent", () => {
  it("is kept for its writer alone and dropped at sign-out", async () => {
    answer();
    const first = await openInChat();
    await userEvent.type(await boxIn(first.window), "half said");
    first.drawn.unmount();

    const other = await openInChat(bob.id);
    expect(await boxIn(other.window)).toHaveTextContent("");
    other.drawn.unmount();

    const again = await openInChat();
    await waitFor(async () =>
      expect(await boxIn(again.window)).toHaveTextContent("half said"),
    );
    again.drawn.unmount();

    dropUnsent();
    expect(Object.keys(localStorage).join()).not.toContain("unsent");
    const after = await openInChat();
    expect(await boxIn(after.window)).toHaveTextContent("");
  });
});
