import { HttpResponse, delay, http } from "msw";
import { renderToReadableStream } from "react-dom/server.edge";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import HomePage from "@/app/console/orgs/[org]/(home)/page";
import { API_URL, alice, reportedAgent } from "@/testing/mocks/handlers";
import { coworkPage } from "@/testing/mocks/cowork";
import { server } from "@/testing/setup";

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

/** Pages the caller is the assignee of, each due today. */
const due = (count: number) =>
  Array.from({ length: count }, (_, i) =>
    coworkPage({
      id: `d${i}`,
      title: `Due ${i}`,
      properties: { due: "2026-12-21" },
    }),
  );

const entries = (pages: unknown[], role: string) => ({
  entries: pages.map((page) => ({ page, roles: [role] })),
});

const BASE = `${API_URL}/v1/orgs/acme`;

function answer({
  todos = [] as unknown[],
  schedule = [] as unknown[],
  recent = [] as unknown[],
} = {}) {
  server.use(
    http.get(`${BASE}/cowork/agenda/assigned`, () =>
      HttpResponse.json(entries(todos, "assignee")),
    ),
    http.get(`${BASE}/cowork/agenda/scheduled`, () =>
      HttpResponse.json(entries(schedule, "attendee")),
    ),
    http.get(`${BASE}/cowork/pages`, () =>
      HttpResponse.json({ pages: recent }),
    ),
  );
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

  it("shows what waits for the caller: due and met today", async () => {
    answer({ todos: [NOTES], schedule: [MEETING] });
    const { container } = await shown();

    const turn = rows(container, "Your turn");
    expect(turn).toHaveLength(2);
    expect(turn[0]).toHaveTextContent("Read release notes");
    expect(turn[0]).toHaveTextContent("due today");
    expect(turn[1]).toHaveTextContent("Release meeting");
    expect(turn[1]).toHaveTextContent("Today 03:20, ");
    expect(turn[1]).toHaveTextContent("Alice");
    expect(turn[1]).toHaveTextContent("in 20 minutes");
    expect(container.querySelector("h2")).toHaveTextContent("Your turn2");
  });

  it("counts everything that waits while drawing five", async () => {
    answer({ todos: due(7) });
    const { container } = await shown();

    expect(rows(container, "Your turn")).toHaveLength(5);
    expect(container.querySelector("h2")).toHaveTextContent("Your turn7");
  });

  it("gives meetings two rows where enough else waits", async () => {
    answer({
      todos: due(4),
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
      expect.stringContaining("Due 0"),
      expect.stringContaining("Due 1"),
      expect.stringContaining("Due 2"),
      expect.stringContaining("Meeting at 3"),
      expect.stringContaining("Meeting at 4"),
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
      http.get(`${BASE}/cowork/agenda/assigned`, async () => {
        await delay("infinite");
        return HttpResponse.json({ entries: [] });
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
    expect(text).not.toContain("Your turn");
  });

  it("draws the organization's name alone when nothing is there", async () => {
    answer();
    const { container, thrown } = await shown();

    expect(thrown).toEqual([]);
    expect(container.querySelector("h1")).toHaveTextContent("Acme");
    expect(container.querySelector("ul")).toBeNull();
    expect(container.querySelector('[role="alert"]')).toBeNull();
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
    server.use(
      http.get(`${BASE}/cowork/agenda/assigned`, () => HttpResponse.error()),
    );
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
