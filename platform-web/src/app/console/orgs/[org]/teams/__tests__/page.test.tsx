import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, delay, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import TeamPage from "@/app/console/orgs/[org]/teams/[team]/page";
import TeamsLayout from "@/app/console/orgs/[org]/teams/layout";
import TeamsPage from "@/app/console/orgs/[org]/teams/page";
import {
  alice,
  answerPermissionChecks,
  API_URL,
  engineering,
} from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { askedBeside } from "@/testing/beside";
import { server } from "@/testing/setup";

const at = { path: "/console/orgs/acme/teams", query: "" };
const push = vi.fn();
const replace = vi.fn();

// Each list is an async page of its own, which the test renderer can't
// draw inside another; what the screen asks of it is what is checked.
vi.mock("@/app/console/orgs/[org]/people/page", () => ({
  default: ({
    searchParams,
  }: {
    searchParams: Promise<{ kind?: string; embedded?: boolean }>;
  }) => {
    asked.push(searchParams);
    return null;
  },
}));
vi.mock("@/app/console/orgs/[org]/agents/page", () => ({
  default: () => <p>the list of bots</p>,
}));
const asked: Promise<{ kind?: string; embedded?: boolean }>[] = [];

vi.mock("next/navigation", () => ({
  unstable_rethrow: () => {},
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  useRouter: () => ({ push, replace, refresh: () => {} }),
  usePathname: () => at.path,
  useSearchParams: () => new URLSearchParams(at.query),
}));

beforeEach(() => {
  at.path = "/console/orgs/acme/teams";
  at.query = "";
  push.mockClear();
  replace.mockClear();
  asked.length = 0;
  window.localStorage.clear();
});

// The layout around the page, as the router nests them.
const show = async () => {
  const params = Promise.resolve({ org: "acme" });
  const page = await TeamsPage({
    params,
    searchParams: Promise.resolve(
      Object.fromEntries(new URLSearchParams(at.query)),
    ),
  });
  return renderServerComponent(TeamsLayout({ params, children: page }));
};

const card = async (name: string) =>
  (await screen.findByRole("heading", { level: 2, name })).closest("li")!;

// The ⋯ of the first member of the open team.
const openActions = async () => {
  const rows = await screen.findByRole("list", { name: "Members" });
  const more = (await within(rows).findAllByRole("button"))[0];
  fireEvent.pointerDown(more, { button: 0, pointerType: "mouse" });
};

describe("teams screen", () => {
  it("draws the organization's teams on the screen both apps use", async () => {
    await show();

    expect(await card("Engineering")).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { level: 1, name: /^Teams/ }),
    ).toBeInTheDocument();
  });

  it("reads the teams once, the seats arriving after them", async () => {
    const reads: string[] = [];
    const seen = ({ request }: { request: Request }) => {
      reads.push(new URL(request.url).pathname);
    };
    server.events.on("request:start", seen);
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/seats`, async () => {
        await delay(200);
        return HttpResponse.json({ seats: [] });
      }),
    );

    await show();
    expect(await card("Engineering")).toBeInTheDocument();
    await new Promise((resolve) => setTimeout(resolve, 500));
    server.events.removeListener("request:start", seen);

    expect(
      reads.filter((path) => path === "/reads/cowork/readTeamsScreen"),
    ).toHaveLength(1);
  });

  it("asks how members stand beside the screen's read", async () => {
    const beside = askedBeside(
      "*/reads/cowork/readTeamsScreen",
      "/reads/statuses",
    );

    await show();

    expect(await card("Engineering")).toBeInTheDocument();
    expect(beside()).toBe(true);
  });

  it("asks what members say without waiting for how they stand", async () => {
    // Only a cluster's bot makes the screen wait for how it stands.
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/chat/bots`, () =>
        HttpResponse.json({
          bots: [
            {
              grn: "grn:acme/iam/bot/decl-0123456789abcdef",
              name: "Builder",
              instance: "grn:acme/apps/instance/build",
              instanceName: "Build",
            },
          ],
        }),
      ),
    );
    const beside = askedBeside("*/reads/statuses", "/reads/cowork/readAbouts");

    await show();

    expect(await card("Engineering")).toBeInTheDocument();
    expect(beside()).toBe(true);
  });

  it("opens the team the address names", async () => {
    at.path = "/console/orgs/acme/teams/eng";

    await show();

    expect(
      await screen.findByRole("heading", { name: "Engineering" }),
    ).toBeInTheDocument();
  });

  // Presence: a tab's name ends with its count.
  const tab = (name: RegExp) => screen.findByRole("tab", { name });
  // A server with skills is what gives a team its tabs.
  const withSkills = () =>
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/skills`, () =>
        HttpResponse.json({ items: [], mayApply: false }),
      ),
    );

  it("opens the team's tab the address names", async () => {
    at.path = "/console/orgs/acme/teams/eng";
    at.query = "tab=skills";

    withSkills();

    await show();

    expect(await tab(/^Skills/)).toHaveAttribute("aria-selected", "true");
  });

  it("puts a pressed tab of the team in the address", async () => {
    at.path = "/console/orgs/acme/teams/eng";

    withSkills();

    await show();
    await userEvent.click(await tab(/^Skills/));
    expect(window.location.search).toBe("?tab=skills");

    await userEvent.click(await tab(/^Members/));
    expect(window.location.search).toBe("");
  });

  it("answers a team that isn't there as not found", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/groups/none`, () =>
        problem(404, "not_found", "No such team."),
      ),
    );

    await expect(
      TeamPage({
        params: Promise.resolve({ org: "acme", team: "none" }),
      }),
    ).rejects.toThrow("NEXT_NOT_FOUND");
  });

  it("says what each member says of themselves, and takes a task", async () => {
    at.path = "/console/orgs/acme/teams/eng";
    let asked: string[] = [];
    server.use(
      http.get(`${API_URL}/v1/me/cowork/tasks`, () =>
        HttpResponse.json({ tasks: [] }),
      ),
      http.get(`${API_URL}/v1/orgs/acme/contacts/lookup`, ({ request }) => {
        asked = new URL(request.url).searchParams.getAll("id");
        return HttpResponse.json({
          entries: asked.map((id) => ({
            id,
            contact: { id, about: "Keeps the build green" },
          })),
        });
      }),
    );
    await show();

    expect(
      (await screen.findAllByText("Keeps the build green")).length,
    ).toBeGreaterThan(0);
    expect(asked.length).toBeGreaterThan(0);
    fireEvent.click(screen.getByRole("button", { name: "Give a task" }));

    expect(await screen.findByRole("dialog")).toBeInTheDocument();
  });

  it("keeps the lines written where a member has written none", async () => {
    at.path = "/console/orgs/acme/teams/eng";
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/contacts/lookup`, ({ request }) => {
        const ids = new URL(request.url).searchParams.getAll("id");
        return HttpResponse.json({
          entries: ids.map((id, i) => ({
            id,
            contact: i ? { id } : { id, about: "Keeps the build green" },
          })),
        });
      }),
    );

    await show();

    expect(
      (await screen.findAllByText("Keeps the build green")).length,
    ).toBeGreaterThan(0);
  });

  it("offers no task to who may not write one", async () => {
    at.path = "/console/orgs/acme/teams/eng";
    server.use(
      http.get(`${API_URL}/v1/me/cowork/tasks`, () =>
        HttpResponse.json({ tasks: [] }),
      ),
      answerPermissionChecks((action) =>
        action === "iam:document.write" ? "deny" : "allow",
      ),
    );

    await show();

    expect(
      await screen.findByRole("button", { name: "Message the team" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Give a task" }),
    ).not.toBeInTheDocument();
  });

  it("gives a task to a person or a registered bot alone", async () => {
    at.path = "/console/orgs/acme/teams/eng";
    server.use(
      http.get(`${API_URL}/v1/me/cowork/tasks`, () =>
        HttpResponse.json({ tasks: [] }),
      ),
    );
    await show();

    fireEvent.click(await screen.findByRole("button", { name: "Give a task" }));
    fireEvent.pointerDown(
      await screen.findByRole("button", { name: /Assignee/ }),
      { button: 0, pointerType: "mouse" },
    );

    const offered = await screen.findAllByRole("menuitem");
    expect(offered).toHaveLength(1);
    expect(offered[0]).toHaveTextContent(alice.nickname ?? "");
  });

  it("says of a team's block its subteams and its seats, open ones apart", async () => {
    const seat = (id: string, state: string) => ({
      id: `grn:acme/iam/seat/${id}`,
      state,
      version: 1,
      name: id,
      job: "",
      instructionsShown: false,
      teams: [{ id: engineering.grn, name: "Engineering" }],
    });
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/groups`, () =>
        HttpResponse.json({
          groups: [
            engineering,
            {
              ...engineering,
              grn: "grn:acme/iam/group/web",
              name: "Web",
              parent: engineering.grn,
            },
          ],
        }),
      ),
      http.get(`${API_URL}/v1/orgs/acme/seats`, () =>
        HttpResponse.json({
          seats: [seat("n1", "open"), seat("n2", "filled")],
        }),
      ),
    );

    await show();

    const block = await card("Engineering");
    expect(await within(block).findByText("2 (1 open)")).toBeInTheDocument();
    expect(within(block).getByText("Web")).toBeInTheDocument();
    // A subteam has no block of its own until it is looked for.
    expect(screen.queryByRole("heading", { level: 2, name: "Web" })).toBeNull();
    await userEvent.type(
      screen.getByRole("searchbox", { name: "Find teams" }),
      "web",
    );
    expect(await card("Web")).toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { level: 2, name: "Engineering" }),
    ).toBeNull();
  });

  it("keeps the view in the address", async () => {
    await show();
    await card("Engineering");

    fireEvent.click(screen.getByRole("button", { name: "List" }));

    expect(push).toHaveBeenCalledWith("/console/orgs/acme/teams?view=list");
  });

  it("opens a team's permissions from a right click on it", async () => {
    await show();

    fireEvent.contextMenu(await card("Engineering"));
    fireEvent.click(
      await screen.findByRole("menuitem", { name: "Permissions" }),
    );

    expect(push).toHaveBeenCalledWith("/console/orgs/acme/teams/eng/access");
  });

  it("asks the platform to rename a team, and says why it refused", async () => {
    let sent: unknown;
    server.use(
      http.patch(`${API_URL}/v1/orgs/acme/groups/eng`, async ({ request }) => {
        sent = await request.json();
        return HttpResponse.json(
          {
            type: "about:blank",
            title: "Forbidden",
            status: 403,
            detail: "Only an owner renames a team.",
          },
          {
            status: 403,
            headers: { "content-type": "application/problem+json" },
          },
        );
      }),
    );
    await show();

    fireEvent.contextMenu(await card("Engineering"));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Rename" }));
    fireEvent.change(await screen.findByRole("textbox", { name: "Name" }), {
      target: { value: "Platform" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Rename" }));

    await waitFor(() => expect(sent).toEqual({ name: "Platform" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "you don’t have permission",
    );
  });

  it("says the teams were not read, and draws none", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/groups`, () => HttpResponse.error()),
    );

    await show();

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "the server couldn’t be reached",
    );
    expect(
      screen.getByRole("button", { name: "Try again" }),
    ).toBeInTheDocument();
  });

  it("says the account may not read the teams, and draws none", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/groups`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );

    await show();

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "you don’t have permission",
    );
    expect(screen.queryByRole("heading", { level: 2 })).toBeNull();
  });

  it("lists the people alone, under the screen's own title and filter", async () => {
    at.query = "view=list&kind=person";

    await show();

    expect(
      await screen.findByText("People", { selector: '[aria-current="page"]' }),
    ).toBeInTheDocument();
    expect(await asked[0]).toEqual({ kind: "people", embedded: true });
  });

  it("lists the bots under their own view", async () => {
    at.query = "view=list&kind=bot";

    await show();

    expect(
      await screen.findByText("Bots", { selector: '[aria-current="page"]' }),
    ).toBeInTheDocument();
    expect(screen.getByText("the list of bots")).toBeInTheDocument();
  });

  it("comes back to the view chosen last", async () => {
    window.localStorage.setItem("garam.teams.view.acme", "teams");

    await show();

    expect(replace).toHaveBeenCalledWith("/console/orgs/acme/teams?view=list");
  });

  it("opens a member of a team in the list of people", async () => {
    at.path = "/console/orgs/acme/teams/eng";
    await show();

    await openActions();
    fireEvent.click(
      await screen.findByRole("menuitem", { name: "Show in list" }),
    );

    expect(push).toHaveBeenCalledWith(
      expect.stringMatching(/^\/console\/orgs\/acme\/(people|agents)/),
    );
  });

  it("takes a member out once it is confirmed", async () => {
    let removed = "";
    server.use(
      http.delete(
        `${API_URL}/v1/orgs/acme/groups/eng/members/:member`,
        ({ params }) => {
          removed = String(params.member);
          return new HttpResponse(null, { status: 204 });
        },
      ),
    );
    at.path = "/console/orgs/acme/teams/eng";
    await show();

    await openActions();
    fireEvent.click(
      await screen.findByRole("menuitem", { name: "Remove from Engineering" }),
    );
    expect(removed).toBe("");
    fireEvent.click(await screen.findByRole("button", { name: "Remove" }));

    await waitFor(() => expect(removed).not.toBe(""));
  });

  it("deletes a team once it is confirmed", async () => {
    let gone = false;
    server.use(
      http.delete(`${API_URL}/v1/orgs/acme/groups/eng`, () => {
        gone = true;
        return new HttpResponse(null, { status: 204 });
      }),
    );
    await show();

    fireEvent.contextMenu(await card("Engineering"));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Delete" }));
    expect(gone).toBe(false);
    fireEvent.click(await screen.findByRole("button", { name: "Delete" }));

    await waitFor(() => expect(gone).toBe(true));
  });

  it("says why a member could not be added", async () => {
    server.use(
      // The team holds no one, so someone is left to offer.
      http.get(`${API_URL}/v1/orgs/acme/groups/eng/members`, () =>
        HttpResponse.json([]),
      ),
      http.post(`${API_URL}/v1/orgs/acme/groups/eng/members`, () =>
        problem(409, "conflict", "already a member"),
      ),
    );
    at.path = "/console/orgs/acme/teams/eng";
    await show();

    // The team's ⋯ is drawn twice, for a narrow screen and a wide one.
    fireEvent.pointerDown(
      (await screen.findAllByRole("button", { name: /Engineering/ })).findLast(
        (one) => one.hasAttribute("aria-haspopup"),
      )!,
      { button: 0, pointerType: "mouse" },
    );
    fireEvent.click(
      await screen.findByRole("menuitem", { name: "Add member" }),
    );
    const dialog = await screen.findByRole("dialog");
    const who = within(dialog).getByRole<HTMLSelectElement>("combobox", {
      name: "Who",
    });
    const offered = [...who.options].find((option) => option.value !== "");
    fireEvent.change(who, { target: { value: offered!.value } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Add member" }));

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "it already exists or has just changed",
    );
  });

  it("says why a member could not be removed", async () => {
    server.use(
      http.delete(`${API_URL}/v1/orgs/acme/groups/eng/members/:member`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );
    at.path = "/console/orgs/acme/teams/eng";
    await show();

    await openActions();
    fireEvent.click(
      await screen.findByRole("menuitem", { name: "Remove from Engineering" }),
    );
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Remove" }));

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "you don’t have permission",
    );
  });

  it("writes to a team from its page, and says why it was refused", async () => {
    let sent: unknown;
    let full = true;
    server.use(
      http.post(
        `${API_URL}/v1/orgs/acme/groups/eng/mail`,
        async ({ request }) => {
          sent = await request.json();
          return full
            ? problem(429, "resource_exhausted", "full", {
                reason: "mail.team_full",
              })
            : HttpResponse.json({}, { status: 201 });
        },
      ),
    );
    at.path = "/console/orgs/acme/teams/eng";
    await show();

    fireEvent.click(
      await screen.findByRole("button", { name: "Message the team" }),
    );
    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByRole("textbox", { name: "Message" }), {
      target: { value: "The build is red." },
    });
    fireEvent.click(within(dialog).getByRole("button", { name: "Send" }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "too much mail is waiting for this team",
    );
    full = false;
    fireEvent.click(within(dialog).getByRole("button", { name: "Send" }));

    expect(await screen.findByRole("status")).toHaveTextContent(
      "Your message was sent.",
    );
    expect(sent).toEqual({ body: "The build is red." });
  });

  it("keeps the team and says why when it may not be deleted", async () => {
    server.use(
      http.delete(`${API_URL}/v1/orgs/acme/groups/eng`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );
    await show();

    fireEvent.contextMenu(await card("Engineering"));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Delete" }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Delete" }));

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "you don’t have permission",
    );
  });

  it("removes a member from the one team and leaves their other", async () => {
    const asked: string[] = [];
    server.use(
      http.delete(
        `${API_URL}/v1/orgs/acme/groups/:team/members/:member`,
        ({ params }) => {
          asked.push(String(params.team));
          return new HttpResponse(null, { status: 204 });
        },
      ),
    );
    at.path = "/console/orgs/acme/teams/eng";
    await show();

    await openActions();
    fireEvent.click(
      await screen.findByRole("menuitem", { name: "Remove from Engineering" }),
    );
    fireEvent.click(await screen.findByRole("button", { name: "Remove" }));

    await waitFor(() => expect(asked).toEqual(["eng"]));
  });

  it("offers a member who may change nothing no button to make or change", async () => {
    server.use(
      http.post(
        `${API_URL}/v1/orgs/acme/permission-checks`,
        async ({ request }) => {
          const { checks } = (await request.json()) as {
            checks: { action: string }[];
          };
          return HttpResponse.json({
            results: checks.map((check) => ({ ...check, decision: "deny" })),
          });
        },
      ),
    );
    await show();

    await card("Engineering");
    await waitFor(() =>
      expect(screen.queryByRole("button", { name: "Create team" })).toBeNull(),
    );
    fireEvent.contextMenu(await card("Engineering"));

    expect(
      (await screen.findAllByRole("menuitem")).map((one) => one.textContent),
    ).toEqual(["Permissions"]);
  });
});

describe("the reads of the Teams screen", () => {
  it("asks whom a task may go to while the permission is checked", async () => {
    const beside = askedBeside(
      `${API_URL}/v1/orgs/acme/permission-checks`,
      "/registered-bots",
    );

    await show();

    expect(beside()).toBe(true);
  });
});
