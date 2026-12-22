import { screen, within } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import HomePage from "@/app/console/orgs/[org]/(home)/page";
import { renderServerComponent } from "@/testing/render";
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
}));

function params(org: string) {
  return { params: Promise.resolve({ org }) };
}

const NOTES = coworkPage({
  id: "n-notes",
  title: "Read release notes",
  properties: { assignee: alice.grn, status: "planned", due: "2026-12-21" },
});
const MEETING = coworkPage({
  id: "n-meeting",
  title: "Release meeting",
  properties: {
    when: { start: "2026-12-21T05:00:00Z", end: "2026-12-21T06:00:00Z" },
    attendees: [alice.grn],
  },
});

const entries = (pages: unknown[], role: string) => ({
  entries: pages.map((page) => ({ page, roles: [role] })),
});

/**
 * The caller's day: their to-dos, their schedule and their chats. The
 * server leaves out what is done or past.
 */
function today({
  todos = [] as unknown[],
  schedule = [] as unknown[],
  conversations = [] as unknown[],
} = {}) {
  server.use(
    http.get(`${API_URL}/v1/orgs/acme/cowork/agenda/assigned`, () =>
      HttpResponse.json(entries(todos, "assignee")),
    ),
    http.get(`${API_URL}/v1/orgs/acme/cowork/agenda/scheduled`, () =>
      HttpResponse.json(entries(schedule, "attendee")),
    ),
    http.get(`${API_URL}/v1/orgs/acme/chat`, () =>
      HttpResponse.json({ conversations, unread: 0 }),
    ),
  );
}

const botSaid = {
  with: reportedAgent.grn,
  group: false,
  unread: 1,
  last: {
    id: "m1",
    kind: "chat",
    sender: reportedAgent.grn,
    recipient: alice.grn,
    toGroup: false,
    body: "I wrote the release notes.",
    sentAt: "2026-12-21T02:50:00Z",
  },
};

describe("Home", () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-12-21T03:00:00Z"));
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it("names the organization, says how many bots and people it holds, and prints no GRN", async () => {
    today({ todos: [NOTES] });
    const { container } = await renderServerComponent(HomePage(params("acme")));

    const title = screen.getByRole("heading", { level: 1, name: "Acme" });
    expect(title.parentElement?.querySelector("p")).toHaveTextContent(
      /^1 bot · 1 person$/,
    );
    expect(container.textContent).not.toContain("grn:");
  });

  it("shows the caller's next to-do, next meeting and what a bot last said, each opening it", async () => {
    today({
      todos: [NOTES],
      schedule: [MEETING],
      conversations: [botSaid],
    });
    await renderServerComponent(HomePage(params("acme")));

    const rows = within(screen.getByRole("list", { name: "Today" }));
    const links = rows.getAllByRole("link");
    expect(links).toHaveLength(3);
    expect(links[0]).toHaveTextContent("Your to-do");
    expect(links[0]).toHaveTextContent("Read release notes");
    expect(links[0]).toHaveAttribute(
      "href",
      "/console/orgs/acme/cowork/n-notes",
    );
    expect(links[1]).toHaveTextContent("Next");
    expect(links[1]).toHaveTextContent("Release meeting");
    // Today's meeting is said by its time alone, in the reader's zone.
    expect(links[1]).toHaveTextContent("05:00");
    expect(links[1]).toHaveAttribute(
      "href",
      "/console/orgs/acme/cowork/n-meeting",
    );
    expect(links[2]).toHaveTextContent("Your bots did");
    expect(links[2]).toHaveTextContent("I wrote the release notes.");
    expect(links[2]).toHaveTextContent("10 minutes ago");
    expect(links[2]).toHaveAttribute(
      "href",
      `/console/orgs/acme/chat?with=${encodeURIComponent(reportedAgent.grn)}`,
    );
  });

  it("names a bot declared on a cluster in what it said, and counts it", async () => {
    const researcher = "grn:acme/iam/bot/decl-0123456789abcdef";
    today({
      conversations: [
        {
          ...botSaid,
          with: researcher,
          last: { ...botSaid.last, sender: researcher, body: "Done." },
        },
      ],
    });
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/chat/bots`, () =>
        HttpResponse.json({
          bots: [
            {
              grn: researcher,
              name: "Researcher",
              namespace: "research",
              instance: "grn:acme/iam/instance/5f60710a1b2c3d4e",
              instanceName: "Lab cluster",
            },
          ],
        }),
      ),
    );
    await renderServerComponent(HomePage(params("acme")));

    expect(
      within(screen.getByRole("list", { name: "Today" })).getByRole("link"),
    ).toHaveTextContent("Researcher: Done.");
    expect(
      screen
        .getByRole("heading", { level: 1, name: "Acme" })
        .parentElement?.querySelector("p"),
    ).toHaveTextContent(/^2 bots · 1 person$/);
  });

  it("asks for the meetings from now to within the span the server takes", async () => {
    today();
    let asked = new URLSearchParams();
    server.use(
      http.get(
        `${API_URL}/v1/orgs/acme/cowork/agenda/scheduled`,
        ({ request }) => {
          asked = new URL(request.url).searchParams;
          return HttpResponse.json(entries([MEETING], "attendee"));
        },
      ),
    );

    await renderServerComponent(HomePage(params("acme")));

    expect(asked.get("from")).toBe("2026-12-21T03:00:00.000Z");
    expect(asked.get("to")).toBe("2027-03-21T03:00:00.000Z");
  });

  it("leaves a row with nothing in it out", async () => {
    today({ schedule: [MEETING] });
    await renderServerComponent(HomePage(params("acme")));

    const links = within(
      screen.getByRole("list", { name: "Today" }),
    ).getAllByRole("link");
    expect(links).toHaveLength(1);
    expect(links[0]).toHaveTextContent("Release meeting");
  });

  it("opens on Chat rather than on empty rows when nothing is due", async () => {
    today();

    await expect(
      renderServerComponent(HomePage(params("acme"))),
    ).rejects.toThrow("NEXT_REDIRECT:/console/orgs/acme/chat");
  });

  it("takes a refused read for nothing of the caller's", async () => {
    today();
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/chat`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );

    await expect(
      renderServerComponent(HomePage(params("acme"))),
    ).rejects.toThrow("NEXT_REDIRECT:/console/orgs/acme/chat");
  });

  it("says a read garam never answered rather than opening on Chat", async () => {
    today();
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/cowork/agenda/assigned`, () =>
        HttpResponse.error(),
      ),
    );

    await renderServerComponent(HomePage(params("acme")));

    expect(screen.getByRole("alert")).toBeInTheDocument();
    expect(screen.queryByRole("list", { name: "Today" })).toBeNull();
  });

  it("answers not found for an organization the caller cannot read", async () => {
    today({ todos: [NOTES] });
    server.use(
      http.get(`${API_URL}/v1/orgs/acme`, () =>
        HttpResponse.json({ message: "no" }, { status: 403 }),
      ),
    );

    await expect(
      renderServerComponent(HomePage(params("acme"))),
    ).rejects.toThrow("NEXT_NOT_FOUND");
  });

  it("says the API did not answer rather than showing an empty Home", async () => {
    today();
    server.use(http.get(`${API_URL}/v1/orgs/acme`, () => HttpResponse.error()));

    await renderServerComponent(HomePage(params("acme")));

    expect(screen.getByRole("alert")).toBeInTheDocument();
    expect(screen.queryByRole("list", { name: "Today" })).toBeNull();
  });
});
