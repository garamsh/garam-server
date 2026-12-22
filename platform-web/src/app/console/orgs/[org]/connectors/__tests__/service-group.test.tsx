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

/** The table row that names an app. */
function rowOf(name: string) {
  return screen.getByRole("row", { name: new RegExp(name) });
}

describe("the services group's connectors", () => {
  it("lists each connector by name with its slug where the name does not say it, and prints no GRN", async () => {
    const { container } = await renderPage();

    // "Deploy helper" already reads as deploy-helper.
    expect(rowOf("Deploy helper")).not.toHaveTextContent("deploy-helper");
    expect(container.textContent).not.toContain("grn:");
  });

  // Its instances are the clusters of the other group.
  it("leaves the connector program out, whose instances are bot clusters", async () => {
    await renderPage();

    expect(
      screen.queryByRole("row", { name: /Bot connector/ }),
    ).not.toBeInTheDocument();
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
    expect(
      row.getByRole("link", { name: "Open Deploy helper" }),
    ).toHaveAttribute(
      "href",
      "/console/orgs/acme/connectors/services/deploy-helper",
    );
    expect(
      row.queryByRole("button", { name: /Install/ }),
    ).not.toBeInTheDocument();
  });

  it("says how many clusters each connector runs", async () => {
    await renderPage();

    expect(rowOf("Deploy helper")).toHaveTextContent("One");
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

    expect(screen.queryByRole("table")).not.toBeInTheDocument();
    expect(
      screen.getByText(/this organization's connectors/),
    ).toBeInTheDocument();
  });

  it("says garam did not answer when it is unreachable", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/apps`, () => HttpResponse.error()),
    );

    await renderPage();

    expect(screen.queryByRole("table")).not.toBeInTheDocument();
    expect(
      screen.getByText(/this organization's connectors/),
    ).toBeInTheDocument();
  });
});
