import { act, cleanup, screen, within, waitFor } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import {
  HeldAccount,
  HeldConsole,
} from "@/app/console/_components/held-account";
import OrgMailPage from "@/app/console/orgs/[org]/mail/page";
import { API_URL, answerPermissionChecks } from "@/testing/mocks/handlers";
import { answerTasks, coworkTask } from "@/testing/mocks/cowork-tasks";
import { renderServerComponent } from "@/testing/render";
import { chatCard } from "@/testing/mocks/chat-cards";
import { server } from "@/testing/setup";

const language = vi.hoisted(() => ({ value: "en" as "en" | "ko" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("@/lib/locale-server", () => ({
  readLocale: async () => language.value,
}));

// The Inbox drawn around the mail opens rows through the router.
vi.mock("next/navigation", async () => ({
  useRouter: () => ({ push: () => {}, refresh: () => {} }),
  usePathname: () => "/console/inbox",
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
}));

const params = { params: Promise.resolve({ org: "acme" }) };

const mail = (id: string, org: string, subject: string) => ({
  id,
  org: `grn:root/iam/org/${org}`,
  orgName: org === "acme" ? "Acme" : "Globex",
  sender: "grn:root/iam/user/sam",
  senderName: "Sam",
  subject,
  body: "Closed on Friday.\nSee you Monday.",
  sentAt: "2026-12-13T09:00:00Z",
});

function answer(list: unknown[]) {
  server.use(
    http.get(`${API_URL}/v1/me/org-mail`, () =>
      HttpResponse.json({ mail: list }),
    ),
  );
}

describe("the mail an administrator sent to every member", () => {
  it("lists the mail of every organization, newest first", async () => {
    // A server with no tasks: the mail alone, and no empty Inbox.
    language.value = "en";
    answer([
      mail("m2", "acme", "Office closed"),
      mail("m3", "globex", "Globex only"),
      mail("m1", "acme", "Welcome"),
    ]);

    await renderServerComponent(OrgMailPage(params));

    const list = screen.getByRole("list", { name: "Inbox" });
    const items = within(list).getAllByRole("listitem");
    expect(
      items.map((item) => within(item).getByRole("heading").textContent),
    ).toEqual(["Office closed", "Globex only", "Welcome"]);
    expect(within(items[0]).getByText("Sam")).toBeInTheDocument();
    expect(within(items[0]).getByText("Acme")).toBeInTheDocument();
    expect(within(items[0]).getByText(/See you Monday/)).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).toBeNull();
    expect(screen.queryByRole("tab")).toBeNull();
  });

  it("pages to older mail by the token the page answered, and back to the newest", async () => {
    language.value = "en";
    const seen: (string | null)[] = [];
    server.use(
      http.get(`${API_URL}/v1/me/org-mail`, ({ request }) => {
        const token = new URL(request.url).searchParams.get("pageToken");
        seen.push(token);
        return HttpResponse.json(
          token === null
            ? { mail: [mail("n0", "acme", "Newest")], nextPageToken: "t1" }
            : { mail: [mail("m0", "acme", "Oldest")] },
        );
      }),
    );

    await renderServerComponent(OrgMailPage(params));
    const older = screen.getByRole("link", { name: "Show older" });
    const href = new URL(older.getAttribute("href") ?? "", "http://x");
    expect(href.pathname).toBe("/console/inbox");
    expect(href.searchParams.get("org")).toBe("acme");
    expect(href.searchParams.get("page")).toBe("t1");
    expect(
      screen.queryByRole("link", { name: "Back to the newest" }),
    ).toBeNull();
    cleanup();

    await renderServerComponent(
      OrgMailPage({
        ...params,
        searchParams: Promise.resolve({ page: "t1" }),
      }),
    );
    expect(screen.getByText("Oldest")).toBeInTheDocument();
    expect(seen).toEqual([null, "t1"]);
    expect(screen.queryByRole("link", { name: "Show older" })).toBeNull();
    expect(
      screen.getByRole("link", { name: "Back to the newest" }),
    ).toHaveAttribute("href", "/console/inbox?org=acme");
  });

  it("names an organization whose mail was not read, and reads it alone again", async () => {
    language.value = "en";
    server.use(
      http.get(`${API_URL}/v1/me/org-mail`, ({ request }) =>
        HttpResponse.json(
          new URL(request.url).searchParams.has("org")
            ? {
                mail: [mail("m2", "globex", "Globex only")],
                nextPageToken: "g1",
              }
            : {
                mail: [mail("m1", "acme", "Welcome")],
                orgs: [{ org: "globex", name: "Globex", state: "slow" }],
              },
        ),
      ),
    );

    await renderServerComponent(OrgMailPage(params));
    expect(screen.getByText("Globex's mail didn't load")).toBeInTheDocument();
    const again = screen.getByRole("link", { name: "Try again: Globex" });
    const href = new URL(again.getAttribute("href") ?? "", "http://x");
    expect(href.searchParams.get("retry")).toBe("globex");
    cleanup();

    await renderServerComponent(
      OrgMailPage({
        ...params,
        searchParams: Promise.resolve({ retry: "globex" }),
      }),
    );
    expect(screen.getByText("Globex only")).toBeInTheDocument();
    expect(screen.queryByText("Globex's mail didn't load")).toBeNull();
    const older = screen.getByRole("link", { name: "Show older from Globex" });
    const next = new URL(older.getAttribute("href") ?? "", "http://x");
    expect(next.searchParams.get("page")).toBe("g1");
    expect(next.searchParams.get("only")).toBe("globex");
  });

  it("reads only the organization an older page is of", async () => {
    language.value = "en";
    const asked: (string | null)[] = [];
    server.use(
      http.get(`${API_URL}/v1/me/org-mail`, ({ request }) => {
        asked.push(new URL(request.url).searchParams.get("org"));
        return HttpResponse.json({
          mail: [mail("m2", "globex", "Globex only")],
        });
      }),
    );

    await renderServerComponent(
      OrgMailPage({
        ...params,
        searchParams: Promise.resolve({ page: "g1", only: "globex" }),
      }),
    );

    expect(asked).toEqual(["globex"]);
  });

  it("says when no one has mailed every member", async () => {
    language.value = "en";
    answer([]);

    await renderServerComponent(OrgMailPage(params));

    expect(
      screen.getByText("No one has mailed every member yet."),
    ).toBeInTheDocument();
  });

  it("says an unanswered read rather than showing it empty", async () => {
    language.value = "en";
    server.use(
      http.get(`${API_URL}/v1/me/org-mail`, () => HttpResponse.error()),
    );

    await renderServerComponent(OrgMailPage(params));

    expect(screen.getByText(/could not be read/)).toBeInTheDocument();
    expect(
      screen.queryByText("No one has mailed every member yet."),
    ).toBeNull();
  });

  it("is the Inbox's notices where the server holds tasks", async () => {
    language.value = "en";
    answerTasks([]);
    answer([mail("m1", "acme", "Welcome")]);

    // Awaited in `act`: the mail arrives under a Suspense of its own.
    window.history.replaceState(null, "", "?tab=notices");
    await act(async () => {
      await renderServerComponent(
        OrgMailPage({
          ...params,
          searchParams: Promise.resolve({ tab: "notices" }),
        }),
      );
    });

    expect(screen.getByRole("tab", { name: /Tasks/ })).toBeInTheDocument();
    expect(await screen.findByText("Welcome")).toBeInTheDocument();
  });

  it("offers an organization that only mailed, and lists its mail among the earlier", async () => {
    language.value = "en";
    answerTasks([]);
    answer([
      mail("m1", "globex", "Welcome"),
      mail("m2", "acme", "Office closed"),
    ]);

    window.history.replaceState(null, "", "?tab=notices");
    await act(async () => {
      await renderServerComponent(
        OrgMailPage({
          ...params,
          searchParams: Promise.resolve({ tab: "notices" }),
        }),
      );
    });
    const row = await screen.findByRole("button", { name: /Welcome/ });

    await userEvent.click(screen.getByRole("button", { name: "Globex" }));

    expect(row).toHaveTextContent("Organization mail");
    expect(screen.getByText("Earlier")).toBeInTheDocument();
    expect(screen.queryByText("Nothing for you.")).toBeNull();
  });

  it("opens a mail beside the list, and takes the reader back to it", async () => {
    language.value = "en";
    answerTasks([]);
    answer([mail("m1", "acme", "Welcome")]);

    window.history.replaceState(null, "", "?tab=notices");
    await act(async () => {
      await renderServerComponent(
        OrgMailPage({
          ...params,
          searchParams: Promise.resolve({ tab: "notices" }),
        }),
      );
    });
    const pane = await screen.findByRole("region", { name: "Opened" });
    expect(within(pane).getByText("Choose a message")).toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: /Welcome/ }));

    expect(
      within(pane).getByRole("heading", { name: "Welcome" }),
    ).toBeInTheDocument();
    expect(within(pane).getByText(/See you Monday/)).toBeInTheDocument();
    await userEvent.click(
      within(pane).getByRole("button", { name: "Back to the list" }),
    );
    await waitFor(() => expect(within(pane).queryByRole("heading")).toBeNull());
  });

  it("closes an open mail when the lists are narrowed to another organization", async () => {
    language.value = "en";
    answerTasks([coworkTask({ page: "p1", title: "Sign off" })]);
    answer([mail("m1", "globex", "Welcome")]);

    window.history.replaceState(null, "", "?tab=notices");
    await act(async () => {
      await renderServerComponent(
        OrgMailPage({
          ...params,
          searchParams: Promise.resolve({ tab: "notices" }),
        }),
      );
    });
    const pane = await screen.findByRole("region", { name: "Opened" });
    await userEvent.click(screen.getByRole("button", { name: /Welcome/ }));
    await userEvent.click(screen.getByRole("button", { name: "Acme" }));

    expect(within(pane).queryByRole("heading")).toBeNull();
    expect(within(pane).getByText("Choose a message")).toBeInTheDocument();
  });

  it("does not say nothing has come where the mail was not read", async () => {
    language.value = "en";
    answerTasks([]);
    server.use(
      http.get(`${API_URL}/v1/me/org-mail`, () =>
        HttpResponse.json({}, { status: 503 }),
      ),
    );

    window.history.replaceState(null, "", "?tab=notices");
    await act(async () => {
      await renderServerComponent(
        OrgMailPage({
          ...params,
          searchParams: Promise.resolve({ tab: "notices" }),
        }),
      );
    });

    const said = await screen.findByText(/could not be read|cannot read/);
    expect(said).toBeInTheDocument();
    expect(screen.queryByText("Nothing for you.")).toBeNull();
  });

  it("keeps saying the mail was not read however the lists are narrowed", async () => {
    language.value = "en";
    answerTasks([
      coworkTask({ page: "p1", title: "Sign off" }),
      coworkTask({
        page: "p2",
        title: "Ship",
        org: "globex",
        orgName: "Globex",
      }),
    ]);
    server.use(
      http.get(`${API_URL}/v1/me/org-mail`, () =>
        HttpResponse.json({}, { status: 503 }),
      ),
    );

    window.history.replaceState(null, "", "?tab=notices");
    await act(async () => {
      await renderServerComponent(
        OrgMailPage({
          ...params,
          searchParams: Promise.resolve({ tab: "notices" }),
        }),
      );
    });
    await userEvent.click(await screen.findByRole("button", { name: "Acme" }));

    expect(
      screen.getByText(/could not be read|cannot read/),
    ).toBeInTheDocument();
  });

  it("is the Inbox's heading and one line where nothing has come at all", async () => {
    language.value = "en";
    answerTasks([]);
    answer([]);

    await act(async () => {
      await renderServerComponent(OrgMailPage(params));
    });

    expect(await screen.findByText("Nothing for you.")).toBeInTheDocument();
    expect(screen.getAllByRole("tab")).toHaveLength(2);
  });

  it("is in Korean", async () => {
    language.value = "ko";
    answer([mail("m1", "acme", "휴무 안내")]);

    await renderServerComponent(OrgMailPage(params));

    expect(
      screen.getByRole("list", { name: "받은 편지함" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Sam")).toBeInTheDocument();
    language.value = "en";
  });
});

describe("a seat an organization asks the person's bot for", () => {
  const asked = {
    organization: { id: "grn:root/iam/org/acme", name: "Acme" },
    seat: "grn:acme/iam/seat/4k7q2m",
    state: "asked",
    terms: {
      version: 1,
      name: "Support",
      job: "Answers",
      instructions: "Answer every customer the same day.",
      at: "2026-12-20T09:00:00Z",
    },
    request: {
      id: "r1",
      by: "organization",
      member: { id: "grn:root/iam/user/alice" },
      version: 1,
      at: "2026-12-21T09:00:00Z",
    },
  };

  it("is read whole in the Inbox, and accepted nowhere but the desktop", async () => {
    language.value = "en";
    answerTasks([]);
    answer([]);
    server.use(
      http.get(`${API_URL}/v1/me/bot-seats`, () =>
        HttpResponse.json({ seats: [asked] }),
      ),
    );

    await act(async () => {
      await renderServerComponent(OrgMailPage(params));
    });
    const user = userEvent.setup();
    await user.click(screen.getByRole("tab", { name: /Notifications/ }));
    expect(await screen.findByText("Your turn")).toBeInTheDocument();
    expect(
      screen.getByRole("tab", { name: /Notifications/ }),
    ).toHaveTextContent("1");
    await user.click(
      await screen.findByRole("button", {
        name: /asks you to take the 'Support' seat/,
      }),
    );

    expect(
      screen.getByText("Answer every customer the same day."),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Accept in the app" }),
    ).toHaveAttribute("href", "garam://inbox/seat/acme/r1");
    expect(screen.queryByRole("button", { name: "Accept" })).toBeNull();
  });

  it("says where the requests could not be read", async () => {
    language.value = "en";
    answerTasks([]);
    answer([]);
    server.use(
      http.get(`${API_URL}/v1/me/bot-seats`, () => HttpResponse.error()),
    );

    await act(async () => {
      await renderServerComponent(OrgMailPage(params));
    });
    const user = userEvent.setup();
    await user.click(screen.getByRole("tab", { name: /Notifications/ }));

    expect(
      await screen.findByText("The seat requests could not be read"),
    ).toBeInTheDocument();
  });
});

describe("a member's application for a seat the person keeps", () => {
  it("is answered in the Inbox where it is read", async () => {
    language.value = "en";
    answerTasks([]);
    answer([]);
    const refused: unknown[] = [];
    server.use(
      http.get(`${API_URL}/v1/orgs`, () =>
        HttpResponse.json({
          organizations: [
            {
              grn: "grn:root/iam/org/acme",
              name: "Acme",
              createdAt: "2026-01-01T00:00:00Z",
            },
          ],
        }),
      ),
      answerPermissionChecks(() => "allow"),
      http.get(`${API_URL}/v1/orgs/acme/seats`, () =>
        HttpResponse.json({
          seats: [
            {
              id: "grn:acme/iam/seat/4k7q2m",
              state: "applied",
              version: 2,
              name: "Support",
              job: "Answers",
              instructionsShown: true,
              teams: [],
              createdAt: "2026-12-20T09:00:00Z",
              request: {
                id: "r7",
                by: "member",
                member: { id: "grn:root/iam/user/mina", name: "Mina" },
                version: 2,
                at: "2026-12-21T09:00:00Z",
              },
            },
          ],
        }),
      ),
      http.post(
        `${API_URL}/v1/orgs/acme/seat-applications/r7/refusal`,
        async ({ request }) => {
          refused.push(await request.json());
          return new HttpResponse(null, { status: 204 });
        },
      ),
    );

    await act(async () => {
      await renderServerComponent(OrgMailPage(params));
    });
    const user = userEvent.setup();
    await user.click(screen.getByRole("tab", { name: /Notifications/ }));
    await user.click(
      await screen.findByRole("button", {
        name: /Mina applied for the 'Support' seat/,
      }),
    );
    await user.click(screen.getByRole("button", { name: "Decline" }));

    await vi.waitFor(() => expect(refused).toEqual([{ version: 2 }]));
  });
});

describe("a seat an organization asks for, declined on the web", () => {
  it("sends the version read", async () => {
    language.value = "en";
    answerTasks([]);
    answer([]);
    const declined: unknown[] = [];
    server.use(
      http.get(`${API_URL}/v1/me/bot-seats`, () =>
        HttpResponse.json({
          seats: [
            {
              organization: { id: "grn:root/iam/org/acme", name: "Acme" },
              seat: "grn:acme/iam/seat/4k7q2m",
              state: "asked",
              terms: {
                version: 3,
                name: "Support",
                job: "Answers",
                instructions: "Be kind.",
                at: "2026-12-20T09:00:00Z",
              },
              request: {
                id: "r1",
                by: "organization",
                member: { id: "grn:root/iam/user/alice" },
                version: 3,
                at: "2026-12-21T09:00:00Z",
              },
            },
          ],
        }),
      ),
      http.post(
        `${API_URL}/v1/orgs/acme/seat-requests/r1/refusal`,
        async ({ request }) => {
          declined.push(await request.json());
          return new HttpResponse(null, { status: 204 });
        },
      ),
    );

    await act(async () => {
      await renderServerComponent(OrgMailPage(params));
    });
    const user = userEvent.setup();
    await user.click(screen.getByRole("tab", { name: /Notifications/ }));
    await user.click(
      await screen.findByRole("button", {
        name: /asks you to take the 'Support' seat/,
      }),
    );
    await user.click(screen.getByRole("button", { name: "Decline" }));

    await vi.waitFor(() => expect(declined).toEqual([{ version: 3 }]));
  });
});

describe("a bot's question in the Inbox", () => {
  const BOT = "grn:acme/iam/bot/decl-0123456789abcdef";
  const named = { orgName: "Acme", botName: "Researcher" };

  async function open(cards: unknown[]) {
    language.value = "en";
    answerTasks([]);
    answer([]);
    server.use(
      http.get(`${API_URL}/v1/me/chat-cards`, () =>
        HttpResponse.json({ cards }),
      ),
    );
    window.history.replaceState(null, "", "?tab=notices");
    await act(async () => {
      await renderServerComponent(
        OrgMailPage({
          ...params,
          searchParams: Promise.resolve({ tab: "notices" }),
        }),
      );
    });
  }

  it("waits among the notifications, is answered beside the list and leaves", async () => {
    const cards: unknown[] = [chatCard(BOT, "1", named)];
    await open(cards);
    const bodies: unknown[] = [];
    server.use(
      http.post(
        `${API_URL}/v1/orgs/acme/chat/cards/card-1/answer`,
        async ({ request }) => {
          bodies.push(await request.json());
          cards.length = 0;
          return HttpResponse.json({});
        },
      ),
    );

    await userEvent.click(
      await screen.findByRole("button", { name: /Which day\?/ }),
    );
    await userEvent.click(screen.getByRole("button", { name: "Friday" }));

    // It was the only thing waiting, so nothing is left.
    expect(await screen.findByText("Nothing for you.")).toBeInTheDocument();
    expect(screen.queryByText("Which day?")).toBeNull();
    expect(bodies).toEqual([
      { revision: "rev-1", action: "accept", pick: "1" },
    ]);
  });

  it("is not listed twice where it draws a task's question", async () => {
    await open([
      chatCard(BOT, "1", { ...named, task: { id: "t", question: "q" } }),
    ]);

    expect(await screen.findByText("Nothing for you.")).toBeInTheDocument();
  });

  it("is said to be unread where an organization's questions were not read", async () => {
    language.value = "en";
    answerTasks([]);
    answer([]);
    server.use(
      http.get(`${API_URL}/v1/me/chat-cards`, () =>
        HttpResponse.json({
          cards: [],
          orgs: [{ org: "globex", name: "Globex", state: "slow" }],
        }),
      ),
    );
    window.history.replaceState(null, "", "?tab=notices");
    await act(async () => {
      await renderServerComponent(
        OrgMailPage({
          ...params,
          searchParams: Promise.resolve({ tab: "notices" }),
        }),
      );
    });

    expect(
      await screen.findByText("Couldn’t load the bot’s questions."),
    ).toBeInTheDocument();
    expect(screen.queryByText("Nothing for you.")).toBeNull();
  });
});

/** The console's memory of what was read, as the layout holds it. */
function Held({ children }: { children: React.ReactNode }) {
  return (
    <>
      <HeldAccount user="alice" />
      <HeldConsole>{children}</HeldConsole>
    </>
  );
}

describe("mail read before", () => {
  const open = async () =>
    renderServerComponent(OrgMailPage(params), { wrapper: Held });
  const readAndLeave = async () => {
    language.value = "en";
    answer([mail("m1", "acme", "Welcome")]);
    await open();
    cleanup();
  };
  const unanswered = () =>
    server.use(
      http.get(`${API_URL}/v1/me/org-mail`, () => HttpResponse.error()),
    );

  it("stays under the failure where it cannot be read again", async () => {
    await readAndLeave();
    unanswered();
    await open();

    expect(screen.getByText(/could not be read/)).toBeInTheDocument();
    expect(screen.getByText("Welcome")).toBeInTheDocument();
  });

  it("is dropped once it is refused", async () => {
    await readAndLeave();
    window.history.replaceState(null, "", "/console/inbox?refused");
    server.use(
      http.get(`${API_URL}/v1/me/org-mail`, () =>
        HttpResponse.json(
          { code: "permission_denied", message: "no" },
          { status: 403 },
        ),
      ),
    );
    await open();
    expect(screen.queryByText("Welcome")).not.toBeInTheDocument();
    cleanup();

    unanswered();
    await open();
    expect(screen.queryByText("Welcome")).not.toBeInTheDocument();
  });
});
