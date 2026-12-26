import { screen, within } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { ServiceGroup } from "@/app/console/orgs/[org]/connectors/_components/service-group";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import {
  API_URL,
  answerPermissionChecks,
  botConnectorInstallation,
  deployHelper,
} from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
}));

function renderPage() {
  return renderServerComponent(
    ServiceGroup({ org: "acme", connection: undefined, result: undefined }),
    { wrapper: TooltipProvider },
  );
}

/** The list row that names a service. */
function rowOf(name: string) {
  const row = screen
    .getAllByRole("listitem")
    .find((item) => item.textContent?.includes(name));
  if (!row) throw new Error(`no row names ${name}`);
  return row;
}

describe("the services group's connectors", () => {
  it("lists each connector by name and one line, with no GRN", async () => {
    const { container } = await renderPage();

    expect(rowOf("Deploy helper")).toHaveTextContent(deployHelper.description);
    expect(rowOf("Deploy helper")).not.toHaveTextContent("deploy-helper");
    expect(container.textContent).not.toContain("grn:");
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
  });

  it("describes a platform app in the screen's words, another as registered", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/apps`, () =>
        HttpResponse.json([
          {
            ...deployHelper,
            grn: "grn:root/iam/app/codehub",
            slug: "codehub",
            name: "codehub",
            description: "stored on the platform",
          },
          // An organization's own app of that name is its own.
          deployHelper,
        ]),
      ),
    );

    await renderPage();

    expect(rowOf("codehub")).toHaveTextContent(
      "Repositories for people and agents.",
    );
    expect(rowOf("Deploy helper")).toHaveTextContent(deployHelper.description);
  });

  // Its instances are the clusters of the other group.
  it("leaves the connector program out, whose instances are bot clusters", async () => {
    await renderPage();

    expect(screen.queryByText("Bot connector")).not.toBeInTheDocument();
  });

  it("offers installing what is not installed", async () => {
    await renderPage();

    expect(
      within(rowOf("Deploy helper")).getByRole("button", {
        name: "Install Deploy helper",
      }),
    ).toBeInTheDocument();
  });

  it("opens an installed connector's installation", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/installations`, () =>
        HttpResponse.json([
          {
            ...botConnectorInstallation,
            grn: "grn:acme/iam/installation/deploy-helper",
            appGrn: deployHelper.grn,
          },
        ]),
      ),
    );

    await renderPage();

    const row = within(rowOf("Deploy helper"));
    expect(row.getByText("Installed")).toBeInTheDocument();
    expect(row.getByRole("link", { name: "Deploy helper" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/connectors/services/deploy-helper",
    );
    expect(
      row.queryByRole("button", { name: /Install/ }),
    ).not.toBeInTheDocument();
  });

  it("says nothing is empty beside a service it lists", async () => {
    await renderPage();

    expect(screen.queryByRole("note")).not.toBeInTheDocument();
  });

  it("says in one line that there is no service, where there is none", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/apps`, () => HttpResponse.json([])),
      http.get(`${API_URL}/v1/orgs/acme/connections`, () =>
        HttpResponse.json({ connections: [] }),
      ),
      http.get(`${API_URL}/v1/orgs/acme/connection-providers`, () =>
        HttpResponse.json({ providers: [] }),
      ),
    );

    await renderPage();

    expect(
      screen.getByText("There is no service to connect or install yet."),
    ).toBeInTheDocument();
    expect(screen.queryByRole("list")).not.toBeInTheDocument();
  });

  it("leaves installing out for a caller the server denies it", async () => {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:installation.create" ? "deny" : "allow",
      ),
    );

    await renderPage();

    expect(
      within(rowOf("Deploy helper")).queryByRole("button", {
        name: /Install/,
      }),
    ).not.toBeInTheDocument();
    expect(
      within(rowOf("Deploy helper")).getByText("Not installed"),
    ).toBeInTheDocument();
  });

  // Whether it is installed is not known, so neither is offered or said.
  it("offers no install where the installations were not read", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/installations`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );

    await renderPage();

    const row = within(rowOf("Deploy helper"));
    expect(row.queryByRole("button")).not.toBeInTheDocument();
    expect(row.queryByText("Not installed")).not.toBeInTheDocument();
  });

  it("offers installing when the server cannot decide", async () => {
    server.use(answerPermissionChecks(() => "unknown"));

    await renderPage();

    expect(
      screen.getByRole("button", { name: "Install Deploy helper" }),
    ).toBeInTheDocument();
  });

  it("says the connectors were not read, not that there are none, when garam refuses", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/apps`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );

    await renderPage();

    expect(screen.queryByText("Deploy helper")).not.toBeInTheDocument();
    expect(
      screen.getByText(/this organization's connectors/),
    ).toBeInTheDocument();
  });

  it("says garam did not answer when it is unreachable", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/apps`, () => HttpResponse.error()),
    );

    await renderPage();

    expect(screen.queryByText("Deploy helper")).not.toBeInTheDocument();
    expect(
      screen.getByText(/this organization's connectors/),
    ).toBeInTheDocument();
  });
});
