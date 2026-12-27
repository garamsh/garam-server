import { HttpResponse, delay, http } from "msw";
import { renderToReadableStream } from "react-dom/server.edge";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import HomePage from "@/app/console/orgs/[org]/(home)/page";
import { API_URL, alice, reportedAgent } from "@/testing/mocks/handlers";
import { coworkPage } from "@/testing/mocks/cowork";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

// `notFound()` and `redirect()` throw control-flow errors the router
// catches; the tests only need to observe which one was reached.
vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  useRouter: () => ({ prefetch: () => {}, push: () => {} }),
}));

/**
 * The page as the server streams it: every group resolved, and what was
 * thrown on the way.
 */
async function shown(org = "acme") {
  const thrown: string[] = [];
  const stream = await renderToReadableStream(
    await HomePage({ params: Promise.resolve({ org }) }),
    { onError: (error) => void thrown.push((error as Error).message) },
  );
  await stream.allReady;
  const container = document.createElement("div");
  container.innerHTML = await new Response(stream).text();
  return { container, thrown };
}

/** The rows of one group, each as the text of its parts. */
function rows(container: HTMLElement, group: string) {
  return [...container.querySelectorAll(`ul[aria-label="${group}"] a`)];
}

const PRIYA = { id: "grn:root/iam/user/priya", name: "Priya", bot: false };
const ME = { id: alice.grn, name: alice.nickname, bot: false };
const BOT = { id: reportedAgent.grn, name: "Jin", bot: true };

function task(page: string, title: string, over: object = {}) {
  return {
    org: "acme",
    orgName: "Acme",
    page,
    title,
    status: "planned",
    stage: "yours",
    assignee: ME,
    requestedBy: PRIYA,
    last: {
      id: "mv",
      move: "assign",
      by: PRIYA,
      at: "2026-12-21T02:00:00Z",
      status: "planned",
    },
    questions: 0,
    moves: [],
    ...over,
  };
}

const COUNTS = { yours: 0, delivered: 0, doing: 0, waiting: 0, done: 0 };

const NOTES = coworkPage({
  id: "n-notes",
  title: "Read release notes",
  properties: { due: "2026-12-21" },
});
const MEETING = coworkPage({
  id: "n-meeting",
  title: "Release meeting",
  properties: {
    when: { start: "2026-12-21T03:20:00Z", end: "2026-12-21T04:00:00Z" },
    attendees: [alice.grn, reportedAgent.grn],
  },
});

const entries = (pages: unknown[], role: string) => ({
  entries: pages.map((page) => ({ page, roles: [role] })),
});

const BASE = `${API_URL}/v1/orgs/acme`;

function answer({
  tasks = [] as unknown[],
  cards = [] as unknown[],
  todos = [] as unknown[],
  schedule = [] as unknown[],
  conversations = [] as unknown[],
  recent = [] as unknown[],
} = {}) {
  server.use(
    http.get(`${API_URL}/v1/me/cowork/tasks`, () =>
      HttpResponse.json({ tasks, counts: COUNTS }),
    ),
    http.get(`${API_URL}/v1/me/chat-cards`, () => HttpResponse.json({ cards })),
    http.get(`${BASE}/cowork/agenda/assigned`, () =>
      HttpResponse.json(entries(todos, "assignee")),
    ),
    http.get(`${BASE}/cowork/agenda/scheduled`, () =>
      HttpResponse.json(entries(schedule, "attendee")),
    ),
    http.get(`${BASE}/chat`, () =>
      HttpResponse.json({ conversations, unread: 0 }),
    ),
    http.get(`${BASE}/cowork/pages`, () =>
      HttpResponse.json({ pages: recent }),
    ),
  );
}

function said(body: string, sentAt: string, withGrn = reportedAgent.grn) {
  return {
    with: withGrn,
    group: false,
    unread: 1,
    last: {
      id: `m-${sentAt}`,
      kind: "chat",
      sender: reportedAgent.grn,
      recipient: alice.grn,
      toGroup: false,
      body,
      sentAt,
    },
  };
}

describe("Home", () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-12-21T03:00:00Z"));
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it("names the organization, says how many bots and people it holds, and prints no GRN", async () => {
    answer({ todos: [NOTES] });
    const { container } = await shown();

    expect(container.querySelector("h1")).toHaveTextContent("Acme");
    expect(container.querySelector("h1 ~ p")).toHaveTextContent(
      /^1 bot, 1 person$/,
    );
    expect(container.textContent).not.toContain("grn:");
  });

  it("shows what waits for the caller: asked, given, due and met today", async () => {
    answer({
      tasks: [
        task("t-ask", "Fix payment retries", {
          assignee: ME,
          requestedBy: ME,
          questions: 1,
          last: {
            id: "mv",
            move: "ask",
            by: BOT,
            at: "2026-12-21T02:00:00Z",
            status: "waiting",
          },
        }),
        task("t-given", "Check the price list", {
          due: { start: "2026-12-21" },
        }),
      ],
      todos: [NOTES],
      schedule: [MEETING],
    });
    server.use(
      http.get(`${BASE}/cowork/pages/t-ask/questions`, () =>
        HttpResponse.json({
          questions: [
            {
              id: "q1",
              text: "Which retry interval?",
              buttons: [],
              by: BOT,
              at: "2026-12-21T02:00:00Z",
              yours: true,
            },
          ],
        }),
      ),
    );
    const { container } = await shown();

    const turn = rows(container, "Your turn");
    expect(turn).toHaveLength(4);
    expect(turn[0]).toHaveTextContent("Which retry interval?");
    expect(turn[0]).toHaveTextContent("Jin, Fix payment retries");
    expect(turn[0]).toHaveTextContent("Answer");
    expect(turn[0]).toHaveAttribute(
      "href",
      "/console/inbox?in=acme&open=acme%2Ft-ask",
    );
    expect(turn[1]).toHaveTextContent("Check the price list");
    expect(turn[1]).toHaveTextContent("From Priya, due today");
    expect(turn[2]).toHaveTextContent("Read release notes");
    expect(turn[2]).toHaveTextContent("due today");
    expect(turn[3]).toHaveTextContent("Release meeting");
    expect(turn[3]).toHaveTextContent("Today 03:20, ");
    expect(turn[3]).toHaveTextContent("Alice");
    expect(turn[3]).toHaveTextContent("in 20 minutes");
    expect(container.querySelector("h2")).toHaveTextContent("Your turn4");
  });

  it("leaves out what is another organization's, put off or not the caller's turn", async () => {
    answer({
      tasks: [
        task("t-other", "Elsewhere", { org: "beta" }),
        task("n-notes", "Read release notes", {
          later: "2026-12-30T00:00:00Z",
        }),
        task("t-doing", "Under way", { stage: "doing" }),
        task("t-own", "My own plan", { requestedBy: ME }),
      ],
      cards: [card("c1", "beta", "Elsewhere too")],
      todos: [NOTES],
      conversations: [said("Done.", "2026-12-21T02:50:00Z")],
    });
    const { container } = await shown();

    expect(rows(container, "Your turn")).toHaveLength(0);
  });

  it("shows a bot's waiting question with a way to answer it", async () => {
    answer({ cards: [card("c1", "acme", "May I send this?")] });
    const { container } = await shown();

    const [row] = rows(container, "Your turn");
    expect(row).toHaveTextContent("May I send this?");
    expect(row).toHaveTextContent("Answer");
    expect(row).toHaveAttribute(
      "href",
      `/console/chat?org=acme&with=${encodeURIComponent(reportedAgent.grn)}`,
    );
  });

  it("puts a question before the tasks given, and keeps its row", async () => {
    answer({
      tasks: Array.from({ length: 6 }, (_, i) => task(`t${i}`, `Task ${i}`)),
      cards: [card("c1", "acme", "May I send this?")],
    });
    const { container } = await shown();

    const turn = rows(container, "Your turn");
    expect(turn).toHaveLength(5);
    expect(turn[0]).toHaveTextContent("May I send this?");
    expect(turn[1]).toHaveTextContent("Task 0");
  });

  it("counts everything that waits while drawing five", async () => {
    answer({
      tasks: Array.from({ length: 7 }, (_, i) => task(`t${i}`, `Task ${i}`)),
    });
    const { container } = await shown();

    expect(rows(container, "Your turn")).toHaveLength(5);
    expect(container.querySelector("h2")).toHaveTextContent("Your turn7");
  });

  it("keeps a question in view on a day of five meetings", async () => {
    answer({
      cards: [card("c1", "acme", "May I send this?")],
      schedule: [7, 3, 4, 5, 6].map((hour) =>
        coworkPage({
          id: `n-${hour}`,
          title: `Meeting at ${hour}`,
          properties: { when: { start: `2026-12-21T0${hour}:30:00Z` } },
        }),
      ),
    });
    const { container } = await shown();

    const turn = rows(container, "Your turn");
    expect(turn.map((row) => row.textContent)).toEqual([
      expect.stringContaining("May I send this?"),
      expect.stringContaining("Meeting at 3"),
      expect.stringContaining("Meeting at 4"),
      expect.stringContaining("Meeting at 5"),
      expect.stringContaining("Meeting at 6"),
    ]);
    expect(container.querySelector("h2")).toHaveTextContent("Your turn6");
  });

  it("gives meetings two rows where enough else waits", async () => {
    answer({
      tasks: Array.from({ length: 4 }, (_, i) => task(`t${i}`, `Task ${i}`)),
      schedule: [3, 4, 5].map((hour) =>
        coworkPage({
          id: `n-${hour}`,
          title: `Meeting at ${hour}`,
          properties: { when: { start: `2026-12-21T0${hour}:30:00Z` } },
        }),
      ),
    });
    const { container } = await shown();

    const turn = rows(container, "Your turn");
    expect(turn.map((row) => row.textContent)).toEqual([
      expect.stringContaining("Task 0"),
      expect.stringContaining("Task 1"),
      expect.stringContaining("Task 2"),
      expect.stringContaining("Meeting at 3"),
      expect.stringContaining("Meeting at 4"),
    ]);
  });

  it("draws a bot's face as its head alone", async () => {
    answer({ conversations: [said("one", "2026-12-21T02:00:00Z")] });
    const { container } = await shown();

    const [row] = rows(container, "What your bots did");
    expect(row.querySelector('[data-slot="bot-avatar"]')).toHaveAttribute(
      "data-crop",
      "head",
    );
  });

  it("shows the three latest things bots said, in their own words", async () => {
    answer({
      conversations: [
        said("one", "2026-12-20T02:00:00Z", "grn:a"),
        said("two", "2026-12-21T02:50:00Z", "grn:b"),
        said("three", "2026-12-21T01:00:00Z", "grn:c"),
        said("four", "2026-12-01T01:00:00Z", "grn:d"),
      ],
    });
    const { container } = await shown();

    const list = rows(container, "What your bots did");
    expect(list.map((row) => row.textContent)).toEqual([
      expect.stringMatching(/two02:50$/),
      expect.stringMatching(/three01:00$/),
      expect.stringMatching(/oneyesterday$/),
    ]);
  });

  it("shows the documents that changed last and who changed them, no chat rooms", async () => {
    answer({
      recent: [
        coworkPage({ id: "r", title: "A room", kind: "chat_room" }),
        coworkPage({
          id: "t",
          title: "Thrown away",
          trashedAt: "2026-12-21T01:00:00Z",
        }),
        coworkPage({
          id: "f",
          title: "prices.pdf",
          kind: "file",
          editor: alice.grn,
          createdAt: "2026-12-21T02:00:00Z",
          changedAt: "2026-12-21T02:00:00Z",
        }),
        coworkPage({
          id: "p",
          title: "Plan",
          editor: "grn:root/iam/user/gone",
          changedAt: "2026-12-20T03:00:00Z",
        }),
      ],
    });
    const { container } = await shown();

    const list = rows(container, "Recent documents");
    expect(list).toHaveLength(2);
    expect(list[0]).toHaveTextContent("prices.pdfUploaded by Alice1 hour ago");
    expect(list[0]).toHaveAttribute("href", "/console/orgs/acme/cowork/f");
    expect(list[1]).toHaveTextContent("Planyesterday");
    expect(list[1]).not.toHaveTextContent("Edited by");
  });

  it("draws what has answered while another group is still being read", async () => {
    answer({ recent: [coworkPage({ id: "p", title: "Plan" })] });
    server.use(
      http.get(`${BASE}/chat`, async () => {
        await delay("infinite");
        return HttpResponse.json({ conversations: [], unread: 0 });
      }),
    );

    const stream = await renderToReadableStream(
      await HomePage({ params: Promise.resolve({ org: "acme" }) }),
    );
    const reader = stream.getReader();
    const decoder = new TextDecoder();
    let text = "";
    while (!text.includes("Plan")) {
      const { value, done } = await reader.read();
      if (done) break;
      text += decoder.decode(value, { stream: true });
    }
    await reader.cancel();

    expect(text).toContain("Plan");
    expect(text).not.toContain("What your bots did");
  });

  it("opens on Chat rather than on an empty page when nothing is there", async () => {
    answer();

    // Thrown by the page itself, before anything of it is streamed: the
    // server answers with a redirect rather than with a page that moves.
    await expect(
      HomePage({ params: Promise.resolve({ org: "acme" }) }),
    ).rejects.toThrow("NEXT_REDIRECT:/console/chat?org=acme");
  });

  it("takes a refused or absent read for nothing of the caller's", async () => {
    answer();
    server.use(
      http.get(`${BASE}/chat`, () => problem(403, "permission_denied", "no")),
      http.get(`${API_URL}/v1/me/cowork/tasks`, () =>
        problem(404, "not_found", "no such route"),
      ),
      http.get(`${API_URL}/v1/me/chat-cards`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );

    await expect(
      HomePage({ params: Promise.resolve({ org: "acme" }) }),
    ).rejects.toThrow("NEXT_REDIRECT:/console/chat?org=acme");
  });

  it("says a read garam never answered, and still draws the others", async () => {
    answer({ recent: [coworkPage({ id: "p", title: "Plan" })] });
    server.use(
      http.get(`${BASE}/cowork/agenda/assigned`, () => HttpResponse.error()),
    );
    const { container, thrown } = await shown();

    expect(container.querySelector('[role="alert"]')).not.toBeNull();
    expect(rows(container, "Recent documents")).toHaveLength(1);
    expect(thrown).toEqual([]);
  });

  it("stays, saying so, where nothing is there but a read went unanswered", async () => {
    answer();
    server.use(http.get(`${BASE}/chat`, () => HttpResponse.error()));
    const { container, thrown } = await shown();

    expect(thrown).toEqual([]);
    expect(container.querySelector('[role="alert"]')).not.toBeNull();
  });

  it("answers not found for an organization the caller cannot read", async () => {
    answer({ todos: [NOTES] });
    server.use(
      http.get(BASE, () =>
        HttpResponse.json({ message: "no" }, { status: 403 }),
      ),
    );

    await expect(shown()).rejects.toThrow("NEXT_NOT_FOUND");
  });

  it("says the API did not answer rather than showing an empty Home", async () => {
    answer();
    server.use(http.get(BASE, () => HttpResponse.error()));
    const { container } = await shown();

    expect(container.querySelector('[role="alert"]')).not.toBeNull();
    expect(container.querySelector("ul")).toBeNull();
  });
});

function card(id: string, org: string, message: string) {
  return {
    id,
    org,
    bot: reportedAgent.grn,
    turn: "m1",
    kind: "choose",
    message,
    choices: [],
    facts: [],
    revision: "1",
    state: "open",
    askedAt: "2026-12-21T02:00:00Z",
    botName: "Jin",
  };
}
