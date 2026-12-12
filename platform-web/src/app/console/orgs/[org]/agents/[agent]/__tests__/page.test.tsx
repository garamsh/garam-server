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
  buildHost,
  fieldOne,
  reportedAgent,
} from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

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
vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () => "/console/orgs/acme/agents/1c3d5e7f90a2b4c6",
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

describe("agent page", () => {
  it("shows whether the agent is online, away or offline by what it reported (ADR-0280)", async () => {
    server.use(
      http.get(`${API_URL}/orgs/acme/presence`, () =>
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

  it("shows an agent that has not reported as offline", async () => {
    await renderAgent();
    expect(screen.getByText("Offline")).toBeInTheDocument();
  });

  it("titles a named agent by its name, and offers that name to change from the menu (ADR-0119)", async () => {
    server.use(
      http.get(`${API_URL}/orgs/acme/agents`, () =>
        HttpResponse.json([{ ...reportedAgent, name: "Watson" }]),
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
    // The identifier is offered to copy as well, in mono.
    expect(screen.getByRole("group", { name: "Identifier" })).toHaveTextContent(
      "1c3d5e7f90a2b4c6",
    );
    // One state in the shared word, and each report once, under it.
    const status = screen.getByRole("region", { name: "Status" });
    expect(within(status).getByText("Setup failed")).toBeInTheDocument();
    expect(status).toHaveTextContent("Nothing runs it now.");
    expect(status).not.toHaveTextContent("1c3d5e7f90a2b4c6");
    expect(within(status).getByRole("group")).toHaveAttribute("open");
    expect(status).toHaveTextContent(/Setup on its place\s*Failed/);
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
      http.get(`${API_URL}/orgs/acme/agents/1c3d5e7f90a2b4c6/events`, () =>
        HttpResponse.json(
          { kind: "permission_denied", message: "refused" },
          { status: 403 },
        ),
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
      http.get(`${API_URL}/orgs/acme/agents`, () =>
        HttpResponse.json(
          { kind: "permission_denied", message: "no" },
          { status: 403 },
        ),
      ),
    );

    await renderAgent();

    expect(screen.getByText("You can't view this agent")).toBeInTheDocument();
    expect(screen.queryByRole("tab")).toBeNull();
  });

  it("reads the execution once, and a switch back to Execution does not read it again", async () => {
    const endpoint = "https://control.example.test/garam";
    const hosted = "grn:acme/iam/operator/hosted";
    let reads = 0;
    server.use(
      http.get(`${API_URL}/orgs/acme/operators`, () =>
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
      http.get(`${API_URL}/orgs/acme/operators/hosted/delegation`, () =>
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
    expect(screen.getByRole("link", { name: "Open places" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/places",
    );
  });

  it("links to no page the caller was refused: an unlisted operators list gets the reason alone", async () => {
    // The control: with the list read, the same section links to it.
    const listed = await renderAgent();
    await openTab("Execution");
    expect(
      screen.getByRole("link", { name: "Open places" }),
    ).toBeInTheDocument();
    listed.unmount();

    server.use(
      http.get(`${API_URL}/orgs/acme/operators`, () =>
        HttpResponse.json(
          { kind: "permission_denied", message: "no" },
          { status: 403 },
        ),
      ),
    );
    await renderAgent();
    await openTab("Execution");

    expect(
      screen.getByText(/garam refused to list this organization's operators/),
    ).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /^Open/ })).toBeNull();
  });

  it("folds the reports away for a working bot, and links the cluster it runs on", async () => {
    server.use(
      http.get(`${API_URL}/orgs/acme/agents`, () =>
        HttpResponse.json([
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
        ]),
      ),
    );

    await renderAgent();

    const status = screen.getByRole("region", { name: "Status" });
    expect(status).toHaveTextContent(
      "Reporting normally on Field cluster one.",
    );
    expect(within(status).getByRole("group")).not.toHaveAttribute("open");
    expect(
      within(status).getByRole("link", { name: "Open Field cluster one" }),
    ).toHaveAttribute("href", "/console/orgs/acme/places/field-one");
  });

  describe("details", () => {
    /** The value a fact of the details holds. */
    function headerFact(term: string) {
      const dt = screen
        .getAllByText(term, { selector: "dt" })
        .find((element) => element.closest('[role="tabpanel"]') === null);
      return dt?.nextElementSibling as HTMLElement;
    }

    function heldBy(assignment: object | undefined) {
      server.use(
        http.get(`${API_URL}/orgs/acme/agents`, () =>
          HttpResponse.json([{ ...reportedAgent, assignment }]),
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

      expect(headerFact("Runs on")).toHaveTextContent("Field cluster one");
      expect(
        screen.getByText("Created by Field cluster one's control service."),
      ).toBeInTheDocument();
    });

    it("shows the generation garam last activated where the read answers one (#1576)", async () => {
      server.use(
        http.get(`${API_URL}/orgs/acme/agents`, () =>
          HttpResponse.json([{ ...reportedAgent, generation: "4" }]),
        ),
      );

      await renderAgent();

      expect(headerFact("Generation")).toHaveTextContent("4");
    });

    it("omits the generation where the read answers none", async () => {
      // The control for the case above.
      server.use(
        http.get(`${API_URL}/orgs/acme/agents`, () =>
          HttpResponse.json([reportedAgent]),
        ),
      );

      await renderAgent();

      expect(headerFact("Runs on")).toBeDefined();
      expect(
        screen.queryByText("Generation", { selector: "dt" }),
      ).not.toBeInTheDocument();
    });

    it("says which PC a bot its supervisor holds joined from", async () => {
      heldBy({
        assigneeGrn: "grn:acme/iam/supervisor/build-07",
        epoch: 2,
        since: "2026-10-01T00:00:00Z",
      });

      await renderAgent();

      expect(headerFact("Runs on")).toHaveTextContent(/^build-07$/);
      expect(
        screen.getByText("Joined from the PC build-07."),
      ).toBeInTheDocument();
    });
  });

  describe("Move to another PC", () => {
    function heldBy(assignment: object) {
      server.use(
        http.get(`${API_URL}/orgs/acme/agents`, () =>
          HttpResponse.json([{ ...reportedAgent, assignment }]),
        ),
      );
    }

    it("approves a new PC from exactly the assignment the page read", async () => {
      heldBy({
        assigneeGrn: "grn:acme/iam/supervisor/build-07",
        epoch: 2,
        since: "2026-10-01T00:00:00Z",
      });
      const sent: unknown[] = [];
      server.use(
        http.post(
          `${API_URL}/orgs/acme/agent-enrollments`,
          async ({ request }) => {
            sent.push(await request.json());
            return HttpResponse.json({}, { status: 201 });
          },
        ),
      );
      const user = userEvent.setup();
      await renderAgent();

      await user.click(
        screen.getByRole("button", {
          name: "More actions for 1c3d5e7f90a2b4c6",
        }),
      );
      await user.click(
        screen.getByRole("menuitem", { name: "Move to another PC…" }),
      );
      const dialog = screen.getByRole("alertdialog", {
        name: "Move 1c3d5e7f90a2b4c6 to another PC?",
      });
      expect(dialog).toHaveTextContent(
        /build-07 stops running 1c3d5e7f90a2b4c6/,
      );
      await user.click(
        within(dialog).getByRole("textbox", {
          name: "What garam standalone prepare printed",
        }),
      );
      await user.paste(
        JSON.stringify({ requestId: "r-1", secretSha256: "b".repeat(64) }),
      );
      await user.type(
        within(dialog).getByRole("textbox", { name: "Host name" }),
        "build-09",
      );
      await user.click(
        within(dialog).getByRole("button", { name: "Approve move" }),
      );

      await vi.waitFor(() =>
        expect(sent).toEqual([
          expect.objectContaining({
            replaces: {
              agentGrn: reportedAgent.grn,
              assigneeGrn: "grn:acme/iam/supervisor/build-07",
              epoch: 2,
            },
          }),
        ]),
      );
    });

    it("stays inactive for a bot a cluster holds, since its control service moves it", async () => {
      heldBy({
        assigneeGrn: "grn:acme/iam/operator/field-one",
        epoch: 3,
        since: "2026-10-01T00:00:00Z",
      });

      await renderAgent();

      await userEvent.setup().click(
        screen.getByRole("button", {
          name: "More actions for 1c3d5e7f90a2b4c6",
        }),
      );
      const move = screen.getByRole("menuitem", { name: /Move to another PC/ });
      expect(move).toHaveAttribute("aria-disabled", "true");
      expect(move).toHaveAccessibleDescription(
        "Field cluster one's control service moves this bot.",
      );
    });
  });
});

describe("stopping a bot on its PC", () => {
  const BOT = "1c3d5e7f90a2b4c6";

  /** The bot held by build-07, whose supervisor stands in `state`. */
  function heldByPc(state: "active" | "revoked") {
    const assigneeGrn = buildHost.grn;
    server.use(
      http.get(`${API_URL}/orgs/acme/agents`, () =>
        HttpResponse.json([
          {
            ...reportedAgent,
            assignment: {
              assigneeGrn,
              epoch: 2,
              since: "2026-10-01T00:00:00Z",
            },
          },
        ]),
      ),
      http.get(`${API_URL}/orgs/acme/agent-supervisors`, () =>
        HttpResponse.json([{ ...buildHost, state }]),
      ),
    );
  }

  it("stops it from the menu, after saying what stops and what stays, with Cancel focused", async () => {
    heldByPc("active");
    const revoked: string[] = [];
    server.use(
      http.delete(
        `${API_URL}/orgs/acme/agent-supervisors/:supervisor`,
        ({ params }) => {
          revoked.push(String(params.supervisor));
          return new HttpResponse(null, { status: 204 });
        },
      ),
    );
    const user = userEvent.setup();
    await renderAgent();
    const menu = screen.getByRole("button", {
      name: `More actions for ${BOT}`,
    });
    const open = async () => {
      await user.click(menu);
      await user.click(
        screen.getByRole("menuitem", { name: "Stop running on build-07…" }),
      );
      return screen.getByRole("alertdialog", {
        name: `Stop running ${BOT} on build-07?`,
      });
    };

    const dialog = await open();
    expect(dialog).toHaveTextContent(
      "garam stops accepting this bot's work from build-07 now. Programs already running on that PC keep running until you stop them there.",
    );
    expect(dialog).toHaveTextContent(
      "The bot, its settings and its memory stay.",
    );
    const cancel = within(dialog).getByRole("button", { name: "Cancel" });
    expect(cancel).toHaveFocus();
    await user.click(cancel);
    await vi.waitFor(() => expect(menu).toHaveFocus());
    expect(revoked).toEqual([]);

    await user.click(
      within(await open()).getByRole("button", { name: "Stop running" }),
    );
    await vi.waitFor(() => expect(revoked).toEqual(["build-07"]));
  });

  it("keeps the item, inactive with the reason, where iam:bot.enroll is denied", async () => {
    heldByPc("active");
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:bot.enroll" ? "deny" : "allow",
      ),
    );
    const user = userEvent.setup();
    await renderAgent();

    await user.click(
      screen.getByRole("button", { name: `More actions for ${BOT}` }),
    );
    const item = screen.getByRole("menuitem", { name: /Stop running on/ });
    expect(item).toHaveAttribute("aria-disabled", "true");
    expect(item).toHaveAccessibleDescription("No policy lets you manage PCs.");
    await user.click(item);
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
  });

  it("says a stopped PC is stopped, and offers no second stop", async () => {
    heldByPc("revoked");

    await renderAgent();

    expect(screen.getByText("build-07 (stopped)")).toBeInTheDocument();
    await userEvent
      .setup()
      .click(screen.getByRole("button", { name: `More actions for ${BOT}` }));
    expect(
      screen.queryByRole("menuitem", { name: /Stop running/ }),
    ).not.toBeInTheDocument();
  });
});
