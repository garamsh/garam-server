import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ClusterGroup } from "@/app/console/orgs/[org]/connectors/_components/cluster-group";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import {
  API_URL,
  answerPermissionChecks,
  botConnectorInstallation,
  fieldBot,
} from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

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

const ORG = `${API_URL}/v1/orgs/acme`;

function renderClusters() {
  return renderServerComponent(
    ClusterGroup({ org: "acme", connect: undefined }),
    { wrapper: TooltipProvider },
  );
}

/** The installed connector program, with or without bot hosting. */
function installation(botHosting: boolean) {
  return http.get(`${ORG}/installations`, () =>
    HttpResponse.json([{ ...botConnectorInstallation, botHosting }]),
  );
}

function route(ready: { status: string; reason?: string }) {
  return http.get(`${ORG}/model-routes`, () =>
    HttpResponse.json({
      routes: [
        {
          name: "anthropic",
          instanceGrn: fieldBot.grn,
          instanceName: fieldBot.name,
          hosts: ["api.anthropic.com"],
          provider: "anthropic",
          allowedModels: ["claude-sonnet-5-6"],
          ready,
        },
      ],
    }),
  );
}

function row() {
  return screen.getByText(fieldBot.name).closest("tr")!;
}

describe("a cluster's row", () => {
  beforeEach(() => {
    server.use(
      http.get(`${ORG}/operators`, () => HttpResponse.json([])),
      installation(true),
    );
  });

  it("says nothing of the model path where every route is ready", async () => {
    server.use(route({ status: "True" }));

    await renderClusters();

    expect(row()).toHaveTextContent("Connected");
    expect(row()).not.toHaveTextContent("anthropic");
  });

  it("says a route the connected cluster reports as broken, in place of Connected", async () => {
    server.use(route({ status: "False", reason: "KeyMissing" }));

    await renderClusters();

    expect(row()).toHaveTextContent("Model key missing (anthropic)");
    expect(row()).not.toHaveTextContent("Connected");
  });

  it("claims no breakage of a route the cluster said nothing of", async () => {
    server.use(route({ status: "Unknown" }));

    await renderClusters();

    expect(row()).toHaveTextContent("Connected");
  });

  it("disconnects after saying what stops, once the name is typed", async () => {
    let deleted = 0;
    server.use(
      http.delete(
        `${ORG}/installations/garam-bot-connector/instances/i-1a2b3c`,
        () => {
          deleted += 1;
          return new HttpResponse(null, { status: 204 });
        },
      ),
    );
    const user = userEvent.setup();
    await renderClusters();

    await user.click(
      screen.getByRole("button", { name: `Actions for ${fieldBot.name}` }),
    );
    expect(screen.getByRole("menuitem", { name: /Update/ })).toHaveAttribute(
      "href",
      expect.stringContaining("#upgrading"),
    );
    await user.click(screen.getByRole("menuitem", { name: "Disconnect" }));
    const dialog = screen.getByRole("alertdialog");
    expect(dialog).toHaveTextContent(
      "Its bots can no longer reach garam or receive messages.",
    );
    expect(deleted).toBe(0);

    await user.type(within(dialog).getByRole("textbox"), fieldBot.name);
    await expect(
      user.click(within(dialog).getByRole("button", { name: "Disconnect" })),
    ).resolves.toBeUndefined();

    await vi.waitFor(() => expect(deleted).toBe(1));
  });

  it("offers no disconnect to a caller the server denies it", async () => {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:instance.delete" ? "deny" : "allow",
      ),
    );
    const user = userEvent.setup();
    await renderClusters();

    await user.click(
      screen.getByRole("button", { name: `Actions for ${fieldBot.name}` }),
    );

    expect(screen.queryByRole("menuitem", { name: "Disconnect" })).toBeNull();
  });
});

describe("the menu for every cluster", () => {
  const actions = { name: "Actions for all clusters" };

  it("blocks and removes, each after a line saying what it does", async () => {
    server.use(installation(true));
    const user = userEvent.setup();
    await renderClusters();

    await user.click(screen.getByRole("button", actions));
    await user.click(
      screen.getByRole("menuitem", { name: "Block bots on every cluster" }),
    );
    expect(screen.getByRole("alertdialog")).toHaveTextContent(
      "You can allow them again.",
    );
    await user.keyboard("{Escape}");

    await user.click(screen.getByRole("button", actions));
    await user.click(
      screen.getByRole("menuitem", { name: "Remove every cluster connection" }),
    );
    expect(screen.getByRole("alertdialog")).toHaveTextContent(
      "This cannot be undone.",
    );
  });

  it("offers allowing again, and says bots are blocked, where hosting was withdrawn", async () => {
    server.use(installation(false));
    const user = userEvent.setup();
    await renderClusters();

    expect(
      screen.getByText("Bots are blocked from garam on every cluster."),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", actions));
    expect(
      screen.getByRole("menuitem", { name: "Allow again" }),
    ).toBeInTheDocument();
  });

  it("asks for the grant outright before a first cluster", async () => {
    server.use(
      installation(false),
      http.get(`${ORG}/installations/garam-bot-connector/instances`, () =>
        HttpResponse.json([]),
      ),
    );

    await renderClusters();

    expect(
      screen.getByRole("button", { name: "Allow bots to run" }),
    ).toBeInTheDocument();
    expect(screen.queryByText(/blocked from garam/)).toBeNull();
  });

  it("is left out for a caller the server denies both acts", async () => {
    server.use(
      installation(true),
      answerPermissionChecks((action) =>
        action.startsWith("iam:installation.") ? "deny" : "allow",
      ),
    );

    await renderClusters();

    expect(screen.queryByRole("button", actions)).toBeNull();
  });
});
