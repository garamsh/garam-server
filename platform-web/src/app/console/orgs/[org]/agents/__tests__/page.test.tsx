import { act, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import AgentsPage from "@/app/console/orgs/[org]/agents/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { renderServerComponent } from "@/testing/render";
import {
  API_URL,
  botConnectorInstallation,
  answerPermissionChecks,
  reportedAgent,
} from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

vi.mock("next/navigation", async () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () => "/console/orgs/acme/agents",
  useRouter: () => ({ push: () => {}, refresh: () => {} }),
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
}));

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

// Radix Select measures with ResizeObserver.
vi.stubGlobal(
  "ResizeObserver",
  class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
);

function renderAgents({ bot, ...query }: Record<string, string> = {}) {
  if (bot) window.history.replaceState(null, "", `?bot=${bot}`);
  return renderServerComponent(
    AgentsPage({
      params: Promise.resolve({ org: "acme" }),
      searchParams: Promise.resolve(query),
    }),
    { wrapper: TooltipProvider },
  );
}

function refuse(path: string) {
  return http.get(`${API_URL}/v1/orgs/acme/${path}`, () =>
    problem(403, "permission_denied", "no"),
  );
}

/** The control that opens a row's bot profile: the name, the row's one stop. */
function openerOf(name: string): HTMLElement {
  return screen.getByRole("link", { name, expanded: false });
}

/** The table's rows' agent names, in order. */
function names(): string[] {
  const table = screen.getByRole("table", { name: "Bots" });
  return within(table)
    .getAllByRole("row")
    .slice(1)
    .map(
      (row) =>
        within(row)
          .getAllByRole("link")
          .find((button) => button.hasAttribute("aria-expanded"))
          ?.textContent ?? "",
    );
}

/** One active bot a member registered from their PC. */
function answerRegistered({ seated = true } = {}) {
  server.use(
    http.get(`${API_URL}/v1/orgs/acme/registered-bots`, () =>
      HttpResponse.json({
        bots: [
          {
            grn: "grn:acme/iam/bot/rex",
            name: "Rex",
            state: "active",
            startedBy: "owner",
            owner: { grn: "grn:root/iam/user/ada", name: "Ada" },
            seat: seated ? "grn:acme/iam/seat/4k7q2m" : undefined,
            createdAt: "2026-12-01T00:00:00Z",
          },
        ],
      }),
    ),
  );
}

const ORG = `${API_URL}/v1/orgs/acme`;
const CLUSTER_BOT = "grn:acme/iam/bot/decl-0123456789abcdef";

/** One bot declared on the Lab cluster, which garam judges as `status`. */
function answerClusterBot(status: "True" | "False" | "Unknown", reason = "") {
  server.use(
    http.get(`${API_URL}/v1/orgs/acme/chat/bots`, () =>
      HttpResponse.json({
        bots: [
          {
            grn: CLUSTER_BOT,
            name: "Researcher",
            namespace: "research",
            instance: "grn:acme/iam/instance/5f60710a1b2c3d4e",
            instanceName: "Lab cluster",
          },
        ],
      }),
    ),
    http.get(
      `${API_URL}/v1/orgs/acme/bots/decl-0123456789abcdef/availability`,
      () => HttpResponse.json({ status, reason }),
    ),
  );
}

describe("agents", () => {
  it("lists the organization's agents alone, failing ones first (ADR-0116)", async () => {
    await renderAgents();

    // The organization also holds Alice; she is People's to list.
    expect(names()).toEqual(["1c3d5e7f90a2b4c6"]);
    expect(openerOf("1c3d5e7f90a2b4c6")).toBeVisible();
    expect(screen.getByRole("columnheader", { name: /Runs on/ })).toBeVisible();
  });

  it("shows an agent by its name where it has one (ADR-0119)", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
        HttpResponse.json({ bots: [{ ...reportedAgent, name: "Watson" }] }),
      ),
    );
    await renderAgents();

    expect(names()).toEqual(["Watson"]);
  });

  it("gives each agent one state, saying what makes it so", async () => {
    await renderAgents();

    const failing = openerOf("1c3d5e7f90a2b4c6").closest("tr") as HTMLElement;
    expect(failing).toHaveTextContent("Setup failed");
    // The identifier is the name, shown once.
    expect(failing.textContent!.split("1c3d5e7f90a2b4c6")).toHaveLength(2);
    expect(failing).toHaveTextContent("Org cluster");
  });

  it("lists a bot declared on a cluster, its state from garam's judgement, tagged as the org's cluster", async () => {
    answerClusterBot("True");
    answerPresence("online");
    await renderAgents();

    expect(names()).toEqual(["1c3d5e7f90a2b4c6", "Researcher"]);
    const row = openerOf("Researcher").closest("tr") as HTMLElement;
    expect(row).toHaveTextContent("Online");
    expect(within(row).getAllByText("Lab cluster").length).toBeGreaterThan(0);
    // A row holds no link into the conversation: Bots has none.
    expect(
      within(row)
        .queryAllByRole("link")
        .filter((link) => link.getAttribute("href")?.includes("/chat")),
    ).toEqual([]);
  });

  function answerPresence(status: "online" | "working") {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/presence`, () =>
        HttpResponse.json({
          entries: [
            { who: CLUSTER_BOT, status, seenAt: "2026-12-23T00:00:00Z" },
          ],
        }),
      ),
    );
  }

  const researcher = () => openerOf("Researcher").closest("tr") as HTMLElement;

  it("says an idle cluster bot is online, with no turning ring", async () => {
    answerClusterBot("True");
    answerPresence("online");
    await renderAgents();

    expect(researcher()).toHaveTextContent("Online");
    expect(researcher()).not.toHaveTextContent("Working");
    expect(researcher().querySelector(".animate-spin")).toBeNull();
  });

  it("turns the ring of a cluster bot that is at work", async () => {
    answerClusterBot("True");
    answerPresence("working");
    await renderAgents();

    expect(researcher()).toHaveTextContent("Working");
    expect(researcher().querySelector(".animate-spin")).not.toBeNull();
  });

  it("says a cluster bot's problem ahead of its presence", async () => {
    answerClusterBot("False", "Stopped");
    answerPresence("working");
    await renderAgents();

    expect(researcher()).toHaveTextContent("Stopped");
    expect(researcher()).not.toHaveTextContent("Working");
    expect(researcher().querySelector(".animate-spin")).toBeNull();
  });

  it("says a running cluster bot with no presence entry is on, not offline", async () => {
    answerClusterBot("True");
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/presence`, () =>
        HttpResponse.json({ entries: [] }),
      ),
    );
    await renderAgents();

    expect(within(researcher()).getAllByText("On").length).toBeGreaterThan(0);
    expect(researcher()).not.toHaveTextContent("Offline");
  });

  it("says a cluster bot is on where presence could not be read", async () => {
    answerClusterBot("True");
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/presence`, () => HttpResponse.error()),
    );
    await renderAgents();

    expect(within(researcher()).getAllByText("On").length).toBeGreaterThan(0);
    expect(researcher().querySelector(".animate-spin")).toBeNull();
  });

  it("opens a bot's profile from its name, whose Chat button leads to the conversation", async () => {
    const user = userEvent.setup();
    answerClusterBot("True");
    await renderAgents();

    await user.click(openerOf("Researcher"));

    const panel = screen.getByRole("complementary", {
      name: "Profile: Researcher",
    });
    expect(panel).toHaveFocus();
    expect(within(panel).getByRole("link", { name: "Chat" })).toHaveAttribute(
      "href",
      `/console/chat?org=acme&with=${encodeURIComponent(CLUSTER_BOT)}`,
    );
    expect(within(panel).getByText("Lab cluster")).toBeVisible();
  });

  it("leads from a declared bot's row menu and profile to its page's settings", async () => {
    const user = userEvent.setup();
    answerClusterBot("Unknown", "NotReported");
    await renderAgents();
    const href = "/console/orgs/acme/agents/decl-0123456789abcdef?tab=settings";

    const row = openerOf("Researcher").closest("tr") as HTMLElement;
    await user.click(
      within(row).getByRole("button", { name: "Actions for Researcher" }),
    );
    expect(screen.getByRole("menuitem", { name: "Settings" })).toHaveAttribute(
      "href",
      href,
    );
    await user.keyboard("{Escape}");

    await user.click(openerOf("Researcher"));
    expect(
      within(screen.getByRole("complementary")).getByRole("link", {
        name: "Settings",
      }),
    ).toHaveAttribute("href", href);
  });

  it("says a refused setup on the list and profile, reading each cluster's report once", async () => {
    const user = userEvent.setup();
    const instance = `${API_URL}/v1/orgs/acme/installations/garam-bot-connector/instances/i-1a2b3c`;
    const bots = [
      { id: "decl-0123456789abcdef", name: "Researcher" },
      { id: "decl-fedcba9876543210", name: "Writer" },
    ];
    let reports = 0;
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/installations`, () =>
        HttpResponse.json([{ ...botConnectorInstallation, botHosting: true }]),
      ),
      http.get(`${API_URL}/v1/orgs/acme/chat/bots`, () =>
        HttpResponse.json({
          bots: bots.map((bot) => ({
            grn: `grn:acme/iam/bot/${bot.id}`,
            name: bot.name,
            namespace: "research",
            instance: "grn:acme/iam/instance/i-1a2b3c",
            instanceName: "Lab cluster",
          })),
        }),
      ),
      http.get(`${API_URL}/v1/orgs/acme/bots/:bot/availability`, () =>
        HttpResponse.json({ status: "Unknown", reason: "NotReported" }),
      ),
      http.get(`${instance}/report`, () => {
        reports += 1;
        return HttpResponse.json({
          lastContactAt: "2026-12-17T00:00:00Z",
          report: {
            declarations: bots.map((bot) => ({
              id: bot.id,
              generation: 2,
              outcome: "conflict",
              message: "the ownership marker is malformed",
            })),
          },
        });
      }),
      http.get(`${instance}/declarations`, () =>
        HttpResponse.json({
          declarations: bots.map((bot) => ({
            id: bot.id,
            instance: "grn:acme/iam/instance/i-1a2b3c",
            generation: 2,
            object: { kind: "Bot", metadata: { name: bot.name } },
            createdAt: "2026-12-17T00:00:00Z",
            updatedAt: "2026-12-17T00:00:00Z",
          })),
        }),
      ),
    );
    await renderAgents();

    for (const { name } of bots) {
      const row = openerOf(name).closest("tr") as HTMLElement;
      expect(row).toHaveTextContent("Setup failed");
    }
    expect(reports).toBe(1);
    await user.click(openerOf("Researcher"));
    expect(screen.getByRole("complementary")).toHaveTextContent(
      "Lab cluster could not set up this bot.",
    );
    expect(screen.queryByText(/ownership marker/)).toBeNull();
  });

  it("offers no Settings in the row menu of a bot only reported", async () => {
    const user = userEvent.setup();
    await renderAgents();

    await user.click(
      screen.getByRole("button", { name: "Actions for 1c3d5e7f90a2b4c6" }),
    );
    expect(screen.getByRole("menu")).toBeVisible();
    expect(screen.queryByRole("menuitem", { name: "Settings" })).toBeNull();
  });

  it("gives each row one tab stop for the profile, and the row menu is the other", async () => {
    answerClusterBot("True");
    await renderAgents();

    const row = openerOf("Researcher").closest("tr") as HTMLElement;
    const stops = [
      ...row.querySelectorAll("a[href], button:not([role=checkbox])"),
    ].map((control) => control.getAttribute("aria-haspopup") ?? "profile");
    expect(stops).toEqual(["profile", "menu"]);
  });

  it("closes the profile on Escape and gives focus back to the name that opened it", async () => {
    const user = userEvent.setup();
    answerClusterBot("True");
    await renderAgents();

    await user.click(openerOf("Researcher"));
    await user.keyboard("{Escape}");

    expect(screen.queryByRole("complementary")).toBeNull();
    // The table redraws its cells, so the name is found again.
    expect(openerOf("Researcher")).toHaveFocus();
  });

  it("closes an open row menu on Escape and leaves the profile open", async () => {
    const user = userEvent.setup();
    answerClusterBot("True");
    await renderAgents();
    await user.click(openerOf("Researcher"));

    await user.click(
      screen.getByRole("button", { name: "Actions for Researcher" }),
    );
    expect(screen.getByRole("menu")).toBeVisible();
    await user.keyboard("{Escape}");

    expect(screen.queryByRole("menu")).toBeNull();
    expect(screen.getByRole("complementary")).toBeVisible();
    // The control: with nothing over it, the same key closes the profile.
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("complementary")).toBeNull();
  });

  it("closes an open dialog on Escape and leaves the profile open", async () => {
    const user = userEvent.setup();
    answerClusterBot("True");
    await renderAgents();
    await user.click(openerOf("Researcher"));

    await user.click(
      screen.getByRole("button", { name: "Actions for Researcher" }),
    );
    await user.click(screen.getByRole("menuitem", { name: /Add to a team/ }));
    expect(await screen.findByRole("alertdialog")).toBeVisible();
    await user.keyboard("{Escape}");

    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(screen.getByRole("complementary")).toBeVisible();
  });

  it("follows the address: another bot named there is the one open", async () => {
    answerClusterBot("True");
    await renderAgents({ bot: "decl-0123456789abcdef" });
    expect(screen.getByRole("complementary")).toHaveAccessibleName(
      "Profile: Researcher",
    );

    act(() => window.history.replaceState(null, "", "?bot=1c3d5e7f90a2b4c6"));

    expect(screen.getByRole("complementary")).toHaveAccessibleName(
      "Profile: 1c3d5e7f90a2b4c6",
    );
  });

  it("opens the profile of the bot the address names", async () => {
    answerClusterBot("True");
    await renderAgents({ bot: "decl-0123456789abcdef" });

    expect(
      screen.getByRole("complementary", { name: "Profile: Researcher" }),
    ).toBeVisible();
  });

  it("opens a registered bot's profile from the address: its owner, no Runs on, no cluster", async () => {
    answerRegistered();
    await renderAgents({ bot: "rex" });

    const panel = screen.getByRole("complementary", { name: "Profile: Rex" });
    expect(within(panel).getByText("Ada")).toBeVisible();
    expect(within(panel).getAllByText("Owner's PC").length).toBeGreaterThan(0);
    expect(within(panel).queryByText("Runs on")).toBeNull();
    expect(within(panel).getByText("Offline")).toBeVisible();
  });

  it("says a registered bot's state is not checked where presence could not be read", async () => {
    answerRegistered();
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/presence`, () => HttpResponse.error()),
    );
    await renderAgents();

    expect(openerOf("Rex").closest("tr")).toHaveTextContent("Not checked");
  });

  it("filters the bots registered from members' PCs", async () => {
    answerRegistered();
    await renderAgents({ runs: "owner-pc" });

    expect(names()).toEqual(["Rex"]);
  });

  it("leads no row into a conversation where posting is denied", async () => {
    answerClusterBot("True");
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:chat.post" ? "deny" : "allow",
      ),
    );
    await renderAgents({ bot: "decl-0123456789abcdef" });

    const panel = screen.getByRole("complementary");
    expect(within(panel).queryByRole("link", { name: "Chat" })).toBeNull();
  });

  it("lists a bot registered from a member's PC with its owner, its state from presence", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/registered-bots`, () =>
        HttpResponse.json({
          bots: [
            {
              grn: "grn:acme/iam/bot/rex",
              name: "Rex",
              state: "active",
              startedBy: "owner",
              owner: { grn: "grn:root/iam/user/ada", name: "Ada" },
              createdAt: "2026-12-01T00:00:00Z",
            },
          ],
        }),
      ),
    );
    await renderAgents();

    const row = openerOf("Rex").closest("tr") as HTMLElement;
    expect(within(row).getAllByText("Owner's PC").length).toBeGreaterThan(0);
  });

  it("leads a member's bot to its seat and never to a chat", async () => {
    answerRegistered();
    await renderAgents();

    const row = openerOf("Rex").closest("tr") as HTMLElement;
    const hrefs = within(row)
      .queryAllByRole("link")
      .map((link) => link.getAttribute("href"));
    expect(hrefs.filter((href) => href?.includes("/chat"))).toEqual([]);
    await userEvent.click(openerOf("Rex"));

    const panel = screen.getByRole("complementary");
    expect(within(panel).queryByRole("link", { name: "Chat" })).toBeNull();
    expect(
      within(panel).getByRole("link", { name: "Write a message" }),
    ).toHaveAttribute(
      "href",
      "/console/orgs/acme/teams?write=grn%3Aacme%2Fiam%2Fseat%2F4k7q2m",
    );
  });

  it("offers no message to a member's bot that has no seat", async () => {
    answerRegistered({ seated: false });
    await renderAgents();
    await userEvent.click(openerOf("Rex"));

    const panel = screen.getByRole("complementary");
    expect(
      within(panel).queryByRole("link", { name: "Write a message" }),
    ).toBeNull();
  });

  it("tells a cluster's bots refused from not answered, beside the bots it did read", async () => {
    server.use(refuse("chat/bots"));
    await renderAgents();

    expect(names()).toEqual(["1c3d5e7f90a2b4c6"]);
    expect(
      screen.getByText(
        "You can't view the bots on the organization's clusters.",
      ),
    ).toBeVisible();
    expect(screen.queryByText(/Couldn't read/)).toBeNull();
  });

  it("says where a read of the cluster's bots failed, beside the bots it did read", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/chat/bots`, () => HttpResponse.error()),
    );
    await renderAgents();

    expect(names()).toEqual(["1c3d5e7f90a2b4c6"]);
    expect(
      screen.getByText(
        "Couldn't read the bots on the organization's clusters.",
      ),
    ).toBeVisible();
    expect(screen.queryByText(/You can't view/)).toBeNull();
  });

  it("filters a cluster's bot by the place it runs on", async () => {
    answerClusterBot("False", "Stopped");
    await renderAgents({ runs: "5f60710a1b2c3d4e" });

    expect(names()).toEqual(["Researcher"]);
    expect(screen.getByRole("table")).toHaveTextContent("Stopped");
  });

  it("offers the place filter only where the bots run on more than one", async () => {
    await renderAgents();
    expect(screen.queryByRole("combobox", { name: "Runs on" })).toBeNull();
  });

  it("offers the place filter where bots run on two places", async () => {
    answerClusterBot("True");
    await renderAgents();
    expect(screen.getByRole("combobox", { name: "Runs on" })).toBeVisible();
  });

  it("keeps the bots' records where a cluster's bots were refused", async () => {
    server.use(refuse("chat/bots"));
    await renderAgents();

    expect(names()).toEqual(["1c3d5e7f90a2b4c6"]);
  });

  it("filters by team from the team's members", async () => {
    // Engineering holds Alice and the reported agent.
    await renderAgents({ team: "eng" });

    expect(names()).toEqual(["1c3d5e7f90a2b4c6"]);
  });

  it("filters by what runs an agent, read from its assignee alone", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
        HttpResponse.json({
          bots: [
            {
              ...reportedAgent,
              // No legacy operatorGrn: the assignee says it is an
              // operator.
              assignment: {
                assigneeGrn: "grn:acme/iam/operator/field-one",
                epoch: 3,
                since: "2026-10-01T00:00:00Z",
              },
            },
          ],
        }),
      ),
    );

    await renderAgents({ runs: "field-one" });

    expect(names()).toEqual(["1c3d5e7f90a2b4c6"]);
    expect(screen.getByRole("table")).toHaveTextContent("Field cluster one");
  });

  it("runs an agent nowhere where its assignee is not an operator", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
        HttpResponse.json({
          bots: [
            {
              ...reportedAgent,
              // garam assigns a bot to an operator alone (garam
              // ADR-0345); any other assignee holds nothing.
              assignment: {
                assigneeGrn: "grn:acme/iam/user/build-07",
                epoch: 1,
                since: "2026-10-01T00:00:00Z",
              },
            },
          ],
        }),
      ),
    );

    await renderAgents({ runs: "nowhere" });

    expect(names()).toEqual(["1c3d5e7f90a2b4c6"]);
    const table = screen.getByRole("table");
    expect(table).toHaveTextContent("Org cluster");
    expect(table).not.toHaveTextContent("build-07");
  });

  it("says a refused agents list is refused, never shown as empty", async () => {
    server.use(refuse("bots"));

    await renderAgents();

    expect(
      screen.getByText("You can't view this organization's bots"),
    ).toBeInTheDocument();
    expect(screen.queryByText("No bots yet.")).toBeNull();
    expect(screen.queryByRole("table")).toBeNull();
  });

  it("keeps the other source's bots and says what could not be read where one answers 500", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/chat/bots`, () =>
        problem(500, "internal", "boom"),
      ),
    );

    await renderAgents();

    expect(
      screen.getByText(
        "Couldn't read the bots on the organization's clusters.",
      ),
    ).toBeInTheDocument();
    expect(screen.getByRole("table")).toBeInTheDocument();
  });

  it("keeps creating on the page, inactive with its reason, where the server denies it", async () => {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:bot.create" ? "deny" : "allow",
      ),
    );

    await renderAgents();

    const create = screen.getByRole("button", { name: "Create bot" });
    expect(create).toHaveAttribute("aria-disabled", "true");
    expect(create).toHaveAccessibleDescription(
      "No policy lets you create bots.",
    );
  });

  it("offers creating as a link where the server allows it", async () => {
    // The control for the case above.
    await renderAgents();

    expect(screen.getByRole("link", { name: "Create bot" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/agents/new",
    );
  });

  /** Two bots on the Lab cluster, and Rex on a member's PC. */
  function answerTwoClusterBots() {
    answerClusterBot("True", "Available");
    answerRegistered();
    server.use(
      http.get(`${ORG}/chat/bots`, () =>
        HttpResponse.json({
          bots: ["Ada", "Bo"].map((name) => ({
            grn: `grn:acme/iam/bot/decl-${name.toLowerCase()}`,
            name,
            namespace: "research",
            instance: "grn:acme/iam/instance/5f60710a1b2c3d4e",
            instanceName: "Lab cluster",
          })),
        }),
      ),
      ...["ada", "bo"].map((id) =>
        http.get(`${ORG}/bots/decl-${id}/availability`, () =>
          HttpResponse.json({ status: "True", reason: "Available" }),
        ),
      ),
    );
  }

  async function choose(
    user: ReturnType<typeof userEvent.setup>,
    ...bots: string[]
  ) {
    for (const name of bots) {
      await user.click(
        screen.getByRole("checkbox", { name: `Select ${name}` }),
      );
    }
  }

  it("stops the chosen bots of a cluster, naming each that was not with the reason", async () => {
    answerTwoClusterBots();
    const asked: string[] = [];
    let refusing = true;
    server.use(
      http.post(`${ORG}/bots/:bot/stop`, ({ params }) => {
        asked.push(String(params.bot));
        return refusing && params.bot === "decl-bo"
          ? problem(409, "failed_precondition", "no", {
              reason: "cluster_update_needed",
            })
          : new HttpResponse(null, { status: 204 });
      }),
    );
    await renderAgents();
    const user = userEvent.setup();
    await choose(user, "Ada", "Bo", "Rex");
    await user.click(screen.getByRole("button", { name: "Stop…" }));

    const dialog = within(
      screen.getByRole("alertdialog", { name: "Stop Ada and Bo?" }),
    );
    expect(
      dialog.getByText(
        "Rex: It is not on a cluster, so it is not stopped or started here.",
      ),
    ).toBeVisible();
    await user.click(dialog.getByRole("button", { name: "Stop" }));
    expect(await dialog.findByRole("alert")).toHaveTextContent(
      "Bo: Update the cluster's connector first.",
    );
    expect(asked).toEqual(["decl-ada", "decl-bo"]);

    // Asked again, it is of the one that was refused alone.
    refusing = false;
    expect(
      screen.getByRole("alertdialog", { name: "Stop Bo?" }),
    ).toBeInTheDocument();
    await user.click(dialog.getByRole("button", { name: "Stop" }));
    expect(await screen.findByText("Asked Bo to stop.")).toBeInTheDocument();
    expect(asked).toEqual(["decl-ada", "decl-bo", "decl-bo"]);
  });

  it("starts the chosen bots again, and says which of them is not stopped", async () => {
    answerTwoClusterBots();
    server.use(
      http.post(`${ORG}/bots/:bot/start`, ({ params }) =>
        params.bot === "decl-ada"
          ? problem(409, "failed_precondition", "no")
          : new HttpResponse(null, { status: 204 }),
      ),
    );
    await renderAgents();
    const user = userEvent.setup();
    await choose(user, "Ada", "Bo");
    await user.click(screen.getByRole("button", { name: "Start again…" }));
    await user.click(
      within(
        screen.getByRole("alertdialog", { name: "Start Ada and Bo again?" }),
      ).getByRole("button", { name: "Start again" }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Ada: It is not stopped.",
    );
  });

  it("keeps stopping inactive with its reason where no chosen bot can be stopped", async () => {
    answerTwoClusterBots();
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:bot.place" ? "deny" : "allow",
      ),
    );
    await renderAgents();
    const user = userEvent.setup();
    await choose(user, "Rex");
    const stop = () => screen.getByRole("button", { name: "Stop" });
    expect(stop()).toHaveAttribute("aria-disabled", "true");
    expect(stop()).toHaveAccessibleDescription(
      "None of the chosen bots is on a cluster.",
    );
    await choose(user, "Ada");
    expect(stop()).toHaveAccessibleDescription(
      "You cannot stop or start the chosen bots.",
    );
  });

  it("says no agents in one line, with the action to create one", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
        HttpResponse.json({ bots: [] }),
      ),
    );

    await renderAgents();

    expect(screen.getByText("No bots yet.")).toBeInTheDocument();
    // Once, in the empty state, and no filter or search over nothing.
    expect(screen.getAllByRole("link", { name: "Create bot" })).toHaveLength(1);
    expect(screen.queryByRole("combobox")).not.toBeInTheDocument();
    expect(screen.queryByRole("searchbox")).not.toBeInTheDocument();
  });
});
