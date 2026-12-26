import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { ClusterGroup } from "@/app/console/orgs/[org]/connectors/_components/cluster-group";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { renderServerComponent } from "@/testing/render";
import { API_URL, fieldBot } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () => "/console/orgs/acme/connectors",
  useRouter: () => ({ refresh: () => {} }),
}));

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

// Radix Select measures with ResizeObserver, which jsdom lacks.
vi.stubGlobal(
  "ResizeObserver",
  class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
);

function renderPlaces() {
  return renderServerComponent(
    ClusterGroup({ org: "acme", connect: undefined }),
    { wrapper: TooltipProvider },
  );
}

describe("the bot clusters group's instances", () => {
  it("lists an app cluster with one state, and no PC", async () => {
    await renderPlaces();

    const places = screen.getByRole("list", { name: "Bot clusters" });
    // The connector program's cluster has no page of its own.
    expect(within(places).getByText(fieldBot.name)).toBeInTheDocument();
    expect(
      within(places).queryByRole("link", { name: fieldBot.name }),
    ).toBeNull();
    expect(places).not.toHaveTextContent("PC");
  });

  it("says an app cluster list was refused, and counts no clusters", async () => {
    server.use(
      http.get(
        `${API_URL}/v1/orgs/acme/installations/garam-bot-connector/instances`,
        () => problem(403, "permission_denied", "no"),
      ),
    );

    await renderPlaces();

    expect(
      screen.getByText("You can't view this organization's connector clusters"),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { level: 2, name: /Bot clusters/ }),
    ).toHaveTextContent(/^Bot clusters$/);
  });

  it("registers a cluster by its name alone where the connector is installed", async () => {
    const user = userEvent.setup();
    await renderPlaces();

    await user.click(
      screen.getByRole("button", { name: "Register a bot cluster" }),
    );

    const dialog = screen.getByRole("dialog", {
      name: "Register a bot cluster",
    });
    expect(within(dialog).getAllByRole("textbox")).toHaveLength(1);
    expect(within(dialog).getByRole("textbox", { name: "Name" })).toBeVisible();
  });

  it("installs the connector program first, from the same button, where it is not", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/installations`, () =>
        HttpResponse.json([]),
      ),
    );
    const user = userEvent.setup();

    await renderPlaces();
    await user.click(
      screen.getByRole("button", { name: "Register a bot cluster" }),
    );

    expect(
      screen.getByRole("dialog", { name: "Install Bot connector" }),
    ).toBeInTheDocument();
  });

  it("says the bots have nowhere to run where no cluster is registered", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/operators`, () =>
        HttpResponse.json([]),
      ),
      http.get(
        `${API_URL}/v1/orgs/acme/installations/garam-bot-connector/instances`,
        () => HttpResponse.json([]),
      ),
    );

    await renderPlaces();

    expect(screen.getByText("No bot cluster yet")).toBeInTheDocument();
  });

  it("says nothing of a missing cluster where one is registered", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/operators`, () =>
        HttpResponse.json([]),
      ),
    );

    await renderPlaces();

    expect(screen.queryByText("No bot cluster yet")).not.toBeInTheDocument();
  });

  it("says nothing of a missing cluster where the list was not read", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/operators`, () =>
        HttpResponse.json([]),
      ),
      http.get(
        `${API_URL}/v1/orgs/acme/installations/garam-bot-connector/instances`,
        () => problem(403, "permission_denied", "no"),
      ),
    );

    await renderPlaces();

    expect(screen.queryByText("No bot cluster yet")).not.toBeInTheDocument();
  });

  it("opens registering when the address asks for it, as after the install", async () => {
    window.history.replaceState(null, "", "/connectors?register#bot-clusters");
    await renderServerComponent(
      ClusterGroup({ org: "acme", connect: undefined, register: "" }),
      { wrapper: TooltipProvider },
    );

    expect(
      screen.getByRole("dialog", { name: "Register a bot cluster" }),
    ).toBeInTheDocument();
    // A reload would open it again.
    expect(window.location.search).toBe("");
    expect(window.location.hash).toBe("#bot-clusters");
  });
});
