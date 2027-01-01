import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import AgentPage from "@/app/console/orgs/[org]/agents/[agent]/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { renderServerComponent } from "@/testing/render";
import {
  API_URL,
  answerPermissionChecks,
  fieldOne,
  reportedAgent,
} from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

// The control service's authority is counted, which is what a re-read
// would mint again.
const minted = vi.hoisted(() => ({ count: 0 }));
vi.mock("@/features/orgs/actions", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/features/orgs/actions")>()),
  mintOperationAuthority: async () => {
    minted.count += 1;
    return { status: "ok", authority: "test-authority" };
  },
}));
vi.mock("next/navigation", async () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () => "/console/orgs/acme/agents/1c3d5e7f90a2b4c6",
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
}));

function renderAgent(agent = "1c3d5e7f90a2b4c6") {
  return renderServerComponent(
    AgentPage({ params: Promise.resolve({ org: "acme", agent }) }),
    { wrapper: TooltipProvider },
  );
}

/** Opens the rename dialog from the bot's menu. */
async function openRename(bot: string) {
  const user = userEvent.setup();
  await user.click(
    screen.getByRole("button", { name: `More actions for ${bot}` }),
  );
  await user.click(screen.getByRole("menuitem", { name: "Rename…" }));
  return screen.getByRole("alertdialog", { name: `Rename ${bot}` });
}

/** Opens one of the page's tabs, as a visitor does. */
async function openTab(name: string) {
  await userEvent.setup().click(screen.getByRole("tab", { name }));
}

/** The header's name and the line under it: the state and the place. */
function header() {
  return screen.getByRole("heading", { level: 1 }).parentElement!;
}

describe("agent page", () => {
  it("shows whether the agent is online, away or offline by what it reported (ADR-0280)", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/presence`, () =>
        HttpResponse.json({
          entries: [
            {
              who: reportedAgent.grn,
              status: "away",
              seenAt: "2026-12-13T00:00:00Z",
            },
          ],
        }),
      ),
    );
    await renderAgent();
    expect(screen.getByText("Away")).toBeInTheDocument();
  });

  it("lists what the bot finished, and a task not shared as just that", async () => {
    server.use(
      http.get(
        `${API_URL}/v1/orgs/acme/bots/1c3d5e7f90a2b4c6/finished-tasks`,
        () =>
          HttpResponse.json({
            tasks: [
              {
                bot: { id: reportedAgent.grn, name: "", bot: true },
                at: "2026-12-30T00:00:00Z",
                said: "Forty parcels",
                task: { id: "t1", title: "Count the parcels" },
              },
              {
                bot: { id: reportedAgent.grn, name: "", bot: true },
                at: "2026-12-29T00:00:00Z",
              },
            ],
          }),
      ),
    );
    await renderAgent();
    const table = screen.getByRole("table", {
      name: "Finished in the last 30 days",
    });
    expect(
      within(table)
        .getAllByRole("row")
        .slice(1)
        .map((row) => within(row).getAllByRole("cell")[0]?.textContent),
    ).toEqual(["Count the parcels", "Not shared with you"]);
    expect(within(table).getByText("Forty parcels")).toBeInTheDocument();
  });

  it("is drawn whole where what the bot finished is not answered", async () => {
    server.use(
      http.get(
        `${API_URL}/v1/orgs/acme/bots/1c3d5e7f90a2b4c6/finished-tasks`,
        () => problem(404, "not_found", "no"),
      ),
    );
    await renderAgent();
    expect(screen.getByRole("heading", { level: 1 })).toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: "Finished in the last 30 days" }),
    ).toBeNull();
  });

  it("shows an agent that has not reported as offline", async () => {
    await renderAgent();
    expect(screen.getByText("Offline")).toBeInTheDocument();
  });

  it("titles a named agent by its name, and offers that name to change from the menu (ADR-0119)", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
        HttpResponse.json({ bots: [{ ...reportedAgent, name: "Watson" }] }),
      ),
    );
    await renderAgent();

    expect(
      screen.getByRole("heading", { level: 1, name: "Watson" }),
    ).toBeInTheDocument();
    const dialog = await openRename("Watson");
    expect(within(dialog).getByRole("textbox", { name: "Name" })).toHaveValue(
      "Watson",
    );
  });

  it("offers no rename where iam:bot.rename is denied on the agent", async () => {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:bot.rename" ? "deny" : "allow",
      ),
    );
    await renderAgent();

    const user = userEvent.setup();
    await user.click(
      screen.getByRole("button", {
        name: "More actions for 1c3d5e7f90a2b4c6",
      }),
    );
    const item = screen.getByRole("menuitem", { name: /Rename/ });
    expect(item).toHaveAttribute("aria-disabled", "true");
    expect(item).toHaveAccessibleDescription(
      "No policy lets you rename this bot.",
    );
    await user.click(item);
    expect(screen.queryByRole("alertdialog")).toBeNull();
  });

  it("calls an agent the organization calls nothing by its identifier, and states its one state with a sentence and each report once", async () => {
    const { container } = await renderAgent();

    // No name on the record, so the identifier is the title (ADR-0119).
    expect(
      screen.getByRole("heading", { level: 1, name: "1c3d5e7f90a2b4c6" }),
    ).toBeInTheDocument();
    // One state in the shared word, and each report once, under it.
    const status = screen.getByRole("region", { name: "Status" });
    expect(within(status).getByText("Setup failed")).toBeInTheDocument();
    expect(status).toHaveTextContent("Nothing runs it now.");
    expect(status).not.toHaveTextContent("1c3d5e7f90a2b4c6");
    expect(within(status).getByRole("group")).toHaveAttribute("open");
    expect(status).toHaveTextContent(/Setup on its cluster\s*Failed/);
    expect(status).toHaveTextContent(/Connection\s*Lost/);
    expect(
      within(status).queryByRole("link", { name: /^Open / }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: "Reported" }),
    ).not.toBeInTheDocument();
    expect(screen.getByText("Nothing holds it yet.")).toBeInTheDocument();
    // Policies are no longer attached from here (ADR-0169).
    expect(
      screen.queryByRole("link", { name: "Manage policies" }),
    ).not.toBeInTheDocument();
    expect(screen.getAllByRole("tab").map((tab) => tab.textContent)).toEqual([
      "Overview",
      "Execution",
    ]);
    expect(container.textContent).not.toContain("grn:");
  });

  it("says since when the bot is in its state and lists its events, newest first (#2206)", async () => {
    await renderAgent();

    // A failed setup began with the provisioning report, not the later
    // runtime one, and the duration is stated beside it.
    const status = screen.getByRole("region", { name: "Status" });
    expect(status).toHaveTextContent(/Since .+ — \d+ (day|days)/);
    const events = screen.getByRole("region", { name: "Events" });
    const lines = within(events)
      .getAllByRole("listitem")
      .map((item) => item.textContent ?? "");
    expect(lines).toHaveLength(2);
    expect(lines[0]).toContain("The bot stopped responding");
    expect(lines[1]).toContain("Setup failed");
  });

  it("says the events are not shown where their read is refused, and an empty list as nothing changed", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots/1c3d5e7f90a2b4c6/events`, () =>
        problem(403, "permission_denied", "refused"),
      ),
    );
    await renderAgent();
    expect(
      within(screen.getByRole("region", { name: "Events" })).getByText(
        "Events are not shown to you.",
      ),
    ).toBeInTheDocument();
  });

  it("answers 404 for an identifier the agents list does not hold", async () => {
    await expect(renderAgent("9f2ac1b40d8e7a35")).rejects.toThrow(
      "NEXT_NOT_FOUND",
    );
  });

  it("says a refused agents list is refused rather than missing", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );

    await renderAgent();

    expect(screen.getByText("You can't view this bot")).toBeInTheDocument();
    expect(screen.queryByRole("tab")).toBeNull();
  });

  it("reads the execution once, and a switch back to Execution does not read it again", async () => {
    const endpoint = "https://control.example.test/garam";
    const hosted = "grn:acme/iam/operator/hosted";
    let reads = 0;
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/operators`, () =>
        HttpResponse.json([
          fieldOne,
          {
            ...fieldOne,
            grn: hosted,
            name: "Hosted",
            controlEndpoint: endpoint,
          },
        ]),
      ),
      http.get(`${API_URL}/v1/orgs/acme/operators/hosted/delegation`, () =>
        HttpResponse.json({
          grantId: "grant-1",
          operatorGrn: hosted,
          controllers: [fieldOne.grn],
          operations: ["iam:bot.execution-read"],
          expiresAt: "2099-01-01T00:00:00Z",
          grantedBy: "grn:root/iam/user/alice",
          grantedAt: "2026-10-01T00:00:00Z",
        }),
      ),
      http.get(`${endpoint}/v1/orgs/acme/agents/:agent/execution`, () => {
        reads += 1;
        return HttpResponse.json({
          desired: { revision: "1", pending: true },
          rendered: null,
          effective: null,
        });
      }),
    );
    minted.count = 0;
    await renderAgent();
    await openTab("Execution");
    expect(await screen.findByText("Revision 1 (pending)")).toBeInTheDocument();

    await openTab("Overview");
    await openTab("Execution");

    expect(screen.getByText("Revision 1 (pending)")).toBeInTheDocument();
    expect(reads).toBe(1);
    expect(minted.count).toBe(1);
  });

  it("says a missing control service under Execution and links to where it is fixed", async () => {
    await renderAgent();
    await openTab("Execution");

    expect(
      screen.getByText(/No control service is registered/),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Open clusters" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/connectors#bot-clusters",
    );
  });

  it("links to no page the caller was refused: an unlisted operators list gets the reason alone", async () => {
    // The control: with the list read, the same section links to it.
    const listed = await renderAgent();
    await openTab("Execution");
    expect(
      screen.getByRole("link", { name: "Open clusters" }),
    ).toBeInTheDocument();
    listed.unmount();

    server.use(
      http.get(`${API_URL}/v1/orgs/acme/operators`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );
    await renderAgent();
    await openTab("Execution");

    expect(
      screen.getByText(/garam refused to list this organization's operators/),
    ).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /^Open/ })).toBeNull();
  });

  it("says nothing more of a working bot, and links the cluster it runs on", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
        HttpResponse.json({
          bots: [
            {
              ...reportedAgent,
              provisioningState: "ready",
              runtimeState: "connected",
              assignment: {
                assigneeGrn: "grn:acme/iam/operator/field-one",
                epoch: 1,
                since: "2026-10-01T00:00:00Z",
              },
            },
          ],
        }),
      ),
    );

    await renderAgent();

    expect(screen.queryByRole("region", { name: "Status" })).toBeNull();
    expect(
      within(header()).getByRole("link", { name: "Field cluster one" }),
    ).toHaveAttribute(
      "href",
      "/console/orgs/acme/connectors/clusters/field-one",
    );
  });

  describe("details", () => {
    function heldBy(assignment: object | undefined) {
      server.use(
        http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
          HttpResponse.json({ bots: [{ ...reportedAgent, assignment }] }),
        ),
      );
    }

    it("states what holds an agent, read from its assignee, and where it came from", async () => {
      heldBy({
        assigneeGrn: "grn:acme/iam/operator/field-one",
        epoch: 7,
        since: "2026-10-01T00:00:00Z",
      });

      await renderAgent();

      expect(header()).toHaveTextContent("Field cluster one");
      expect(
        screen.getByText("Created by Field cluster one's control service."),
      ).toBeInTheDocument();
    });

    it("shows the generation garam last activated where the read answers one (#1576)", async () => {
      server.use(
        http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
          HttpResponse.json({
            bots: [{ ...reportedAgent, generation: "4" }],
          }),
        ),
      );

      await renderAgent();

      expect(
        screen.getByRole("region", { name: "Generation" }),
      ).toHaveTextContent("4");
    });

    it("omits the generation where the read answers none", async () => {
      // The control for the case above.
      server.use(
        http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
          HttpResponse.json({ bots: [reportedAgent] }),
        ),
      );

      await renderAgent();

      expect(
        screen.queryByRole("region", { name: "Generation" }),
      ).not.toBeInTheDocument();
    });

    it("says nothing holds an agent whose assignee is not an operator", async () => {
      // garam assigns a bot to an operator alone (garam ADR-0345).
      heldBy({
        assigneeGrn: "grn:acme/iam/user/build-07",
        epoch: 2,
        since: "2026-10-01T00:00:00Z",
      });

      await renderAgent();

      expect(within(header()).queryByText(/cluster/)).not.toBeInTheDocument();
      expect(screen.getByText("Nothing holds it yet.")).toBeInTheDocument();
      expect(screen.queryByText(/build-07/)).not.toBeInTheDocument();
    });
  });
});

describe("a bot's mail on its page", () => {
  const EMAIL = `${API_URL}/v1/orgs/acme/bots/:bot/email`;
  const renderSettings = async () => {
    await renderServerComponent(
      AgentPage({
        params: Promise.resolve({ org: "acme", agent: "1c3d5e7f90a2b4c6" }),
      }),
      { wrapper: TooltipProvider },
    );
    await userEvent.click(screen.getByRole("tab", { name: "Settings" }));
  };
  const mail = {
    on: false,
    available: true,
    value: "allow",
    readers: [],
    mayConfigure: true,
    version: 0,
    domains: [],
  };

  it("gives a bot with no other setting a settings tab", async () => {
    server.use(http.get(EMAIL, () => HttpResponse.json(mail)));
    await renderSettings();

    expect(screen.getByRole("switch", { name: "Mail" })).toBeVisible();
  });

  it.each([
    ["with its connectors", true],
    ["with no connector to give", false],
  ])("offers who is asked once on the page, %s", async (_name, connects) => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/connection-providers`, () =>
        HttpResponse.json({
          providers: connects
            ? [
                {
                  id: "chat",
                  displayName: "Chat",
                  configured: true,
                  scopes: [],
                  hosts: [],
                },
              ]
            : [],
        }),
      ),
      http.get(`${API_URL}/v1/orgs/acme/bots/:bot/connections`, () =>
        HttpResponse.json({ connections: [] }),
      ),
      http.get(EMAIL, () => HttpResponse.json({ ...mail, on: true })),
      http.get(`${API_URL}/v1/orgs/acme/bots/:bot/answerer`, () =>
        HttpResponse.json({ settable: true }),
      ),
    );
    await renderSettings();

    expect(
      screen.queryAllByRole("region", { name: "Connectors" }),
    ).toHaveLength(connects ? 1 : 0);
    expect(
      screen.getAllByRole("combobox", { name: "Asks go to" }),
    ).toHaveLength(1);
  });
});
