import { screen, within } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import AgentsPage from "@/app/console/orgs/[org]/agents/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { renderServerComponent } from "@/testing/render";
import {
  API_URL,
  answerPermissionChecks,
  reportedAgent,
} from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () => "/console/orgs/acme/agents",
  useRouter: () => ({ push: () => {}, refresh: () => {} }),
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

function renderAgents(query: Record<string, string> = {}) {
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
          .find((link) => link.getAttribute("href")?.startsWith("/console"))
          ?.textContent ?? "",
    );
}

describe("agents", () => {
  it("lists the organization's agents alone, failing ones first (ADR-0116)", async () => {
    await renderAgents();

    // The organization also holds Alice; she is People's to list.
    expect(names()).toEqual(["1c3d5e7f90a2b4c6"]);
    expect(
      screen.getByRole("link", { name: "1c3d5e7f90a2b4c6" }),
    ).toHaveAttribute("href", "/console/orgs/acme/agents/1c3d5e7f90a2b4c6");
    expect(screen.getByRole("columnheader", { name: /Runs on/ })).toBeVisible();
  });

  it("shows an agent by its name where it has one (ADR-0119)", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/agents`, () =>
        HttpResponse.json({ agents: [{ ...reportedAgent, name: "Watson" }] }),
      ),
    );
    await renderAgents();

    expect(names()).toEqual(["Watson"]);
  });

  it("gives each agent one state, saying what makes it so", async () => {
    await renderAgents();

    const failing = screen
      .getByRole("link", { name: "1c3d5e7f90a2b4c6" })
      .closest("tr") as HTMLElement;
    expect(failing).toHaveTextContent("Setup failed");
    expect(failing).toHaveTextContent("Nothing runs it now.");
    // The identifier is the name, shown once.
    expect(failing.textContent!.split("1c3d5e7f90a2b4c6")).toHaveLength(2);
    expect(failing).toHaveTextContent("Nowhere yet");
  });

  it("filters by team from the team's members", async () => {
    // Engineering holds Alice and the reported agent.
    await renderAgents({ team: "eng" });

    expect(names()).toEqual(["1c3d5e7f90a2b4c6"]);
  });

  it("filters by what runs an agent, read from its assignee alone", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/agents`, () =>
        HttpResponse.json({
          agents: [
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

  it("names a PC by its host name, from a supervisor assignee", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/agents`, () =>
        HttpResponse.json({
          agents: [
            {
              ...reportedAgent,
              assignment: {
                assigneeGrn: "grn:acme/iam/supervisor/build-07",
                epoch: 1,
                since: "2026-10-01T00:00:00Z",
              },
            },
          ],
        }),
      ),
    );

    await renderAgents({ runs: "standalone" });

    expect(names()).toEqual(["1c3d5e7f90a2b4c6"]);
    const table = screen.getByRole("table");
    expect(table).toHaveTextContent("build-07");
    expect(table).toHaveTextContent("Setup failed");
    expect(table).toHaveTextContent("build-07 could not set up this bot.");
    expect(table).not.toHaveTextContent("standalone");
  });

  it("says a refused agents list is refused, never shown as empty", async () => {
    server.use(refuse("agents"));

    await renderAgents();

    expect(
      screen.getByText("You can't view this organization's agents"),
    ).toBeInTheDocument();
    expect(screen.queryByText("No bots yet.")).toBeNull();
    expect(screen.queryByRole("table")).toBeNull();
  });

  it("keeps creating on the page, inactive with its reason, where the server denies it", async () => {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:bot.create" ? "deny" : "allow",
      ),
    );

    await renderAgents();

    const create = screen.getByRole("button", { name: "New bot" });
    expect(create).toHaveAttribute("aria-disabled", "true");
    expect(create).toHaveAccessibleDescription(
      "No policy lets you create bots.",
    );
  });

  it("offers creating as a link where the server allows it", async () => {
    // The control for the case above.
    await renderAgents();

    expect(screen.getByRole("link", { name: "New bot" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/agents/new",
    );
  });

  it("says no agents in one line, with the action to create one", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/agents`, () =>
        HttpResponse.json({ agents: [] }),
      ),
    );

    await renderAgents();

    expect(screen.getByText("No bots yet.")).toBeInTheDocument();
    // The header's and the empty state's: one action, in both places.
    expect(screen.getAllByRole("link", { name: "New bot" })).toHaveLength(2);
  });
});
