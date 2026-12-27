import { screen, within } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import InstallationPage from "@/app/console/orgs/[org]/connectors/services/[app]/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import {
  API_URL,
  answerPermissionChecks,
  botConnector,
  botConnectorInstallation,
  deployHelper,
  fieldBot,
} from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

vi.mock("next/navigation", async () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () =>
    "/console/orgs/acme/connectors/services/garam-bot-connector",
  useRouter: () => ({ refresh: () => {} }),
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
}));

function renderPage(tab?: string, app = "garam-bot-connector") {
  window.history.replaceState(null, "", tab ? `?tab=${tab}` : "?");
  return renderServerComponent(
    InstallationPage({
      params: Promise.resolve({ org: "acme", app }),
    }),
    { wrapper: TooltipProvider },
  );
}

function fact(term: string) {
  return screen.getByText(term, { selector: "dt" })
    .nextElementSibling as HTMLElement;
}

describe("installation page", () => {
  it("titles the page with the app's name, offers its slug to copy, and prints no GRN or ISO date", async () => {
    const { container } = await renderPage();

    expect(
      screen.getByRole("heading", { level: 1, name: "Bot connector" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("group", { name: "Identifier" })).toHaveTextContent(
      "garam-bot-connector",
    );
    expect(container.textContent).not.toContain("grn:");
    expect(container.textContent).not.toMatch(/\d{4}-\d{2}-\d{2}T/);
  });

  it("says what was installed and over what", async () => {
    await renderPage();

    expect(fact("Scope")).toHaveTextContent("The whole organization");
    expect(fact("Actions it requests")).toHaveTextContent("None");
    expect(fact("Clusters")).toHaveTextContent("Many");
    expect(fact("Installed")).toHaveTextContent("by Alice");
  });

  it("names the projects of a project-scoped installation", async () => {
    server.use(
      http.get(
        `${API_URL}/v1/orgs/acme/installations/garam-bot-connector`,
        () =>
          HttpResponse.json({
            grn: "grn:acme/iam/installation/garam-bot-connector",
            orgGrn: "grn:root/iam/org/acme",
            appGrn: botConnector.grn,
            incarnation: "1",
            acceptedActions: [],
            botHosting: false,
            projects: ["grn:acme/iam/project/frontend"],
            createdBy: "grn:root/iam/user/alice",
            createdAt: "2026-11-02T08:00:00Z",
          }),
      ),
    );

    await renderPage();

    expect(fact("Scope")).toHaveTextContent("Frontend");
  });

  // The connector program's instances are bot clusters, listed on the
  // connectors screen and nowhere else.
  it("registers a cluster from the connector program's page without listing the clusters again", async () => {
    await renderPage("instances");

    expect(screen.queryByRole("table")).not.toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: fieldBot.name }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Show the bot clusters" }),
    ).toHaveAttribute("href", "/console/orgs/acme/connectors#bot-clusters");
    expect(
      screen.getByRole("button", { name: "Register a bot cluster" }),
    ).toBeInTheDocument();
  });

  /** Acme with `deployHelper` installed, running the one instance. */
  function serveOtherConnector(contact = "2026-11-04T08:00:00Z") {
    const installation = `${API_URL}/v1/orgs/acme/installations/deploy-helper`;
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/apps/deploy-helper`, () =>
        HttpResponse.json({ ...deployHelper, instances: "many" }),
      ),
      http.get(installation, () =>
        HttpResponse.json({
          ...botConnectorInstallation,
          grn: "grn:acme/iam/installation/deploy-helper",
          appGrn: deployHelper.grn,
        }),
      ),
      http.get(`${installation}/instances`, () =>
        HttpResponse.json([fieldBot]),
      ),
      http.get(`${installation}/instances/i-1a2b3c/report`, () =>
        HttpResponse.json({
          lastContactAt: contact === "" ? null : contact,
        }),
      ),
    );
  }

  it("lists another connector's instances with the kind as text and the last contact", async () => {
    serveOtherConnector();

    await renderPage("instances", "deploy-helper");

    const row = screen.getByRole("row", { name: /Field bot/ });
    expect(
      within(row).getByRole("link", { name: "Field bot" }),
    ).toHaveAttribute(
      "href",
      "/console/orgs/acme/connectors/services/deploy-helper/i-1a2b3c",
    );
    expect(row).toHaveTextContent(fieldBot.kind);
    expect(row).not.toHaveTextContent("Never");
    expect(
      screen.getByRole("button", { name: "Create a cluster" }),
    ).toBeInTheDocument();
  });

  it("says never for an instance that has made no contact", async () => {
    serveOtherConnector("");

    await renderPage("instances", "deploy-helper");

    expect(screen.getByRole("row", { name: /Field bot/ })).toHaveTextContent(
      "Never",
    );
  });

  it("leaves creating a cluster out where the app runs none", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/apps/garam-bot-connector`, () =>
        HttpResponse.json({ ...botConnector, instances: "none" }),
      ),
    );

    await renderPage("instances");

    expect(
      screen.queryByRole("button", { name: "Register a bot cluster" }),
    ).not.toBeInTheDocument();
    expect(screen.getByText(/runs no cluster/)).toBeInTheDocument();
  });

  it("leaves creating a cluster out where the app runs one and it exists", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/apps/garam-bot-connector`, () =>
        HttpResponse.json({ ...botConnector, instances: "one" }),
      ),
    );

    await renderPage("instances");

    expect(
      screen.queryByRole("button", { name: "Register a bot cluster" }),
    ).not.toBeInTheDocument();
  });

  it("leaves creating and uninstalling out for a caller the server denies them", async () => {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:instance.register" ||
        action === "iam:installation.delete"
          ? "deny"
          : "allow",
      ),
    );

    await renderPage("instances");

    expect(
      screen.queryByRole("button", { name: "Register a bot cluster" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Uninstall connector" }),
    ).not.toBeInTheDocument();
    // Control: the tab itself is there.
    expect(
      screen.getByRole("link", { name: "Show the bot clusters" }),
    ).toBeInTheDocument();
  });

  it("offers uninstalling in the danger zone", async () => {
    await renderPage("instances");

    expect(
      screen.getByRole("button", { name: "Uninstall connector" }),
    ).toBeInTheDocument();
  });

  it("says garam did not show the instances, not that there are none, when refused", async () => {
    serveOtherConnector();
    server.use(
      http.get(
        `${API_URL}/v1/orgs/acme/installations/deploy-helper/instances`,
        () => problem(403, "permission_denied", "no"),
      ),
    );

    await renderPage("instances", "deploy-helper");

    expect(screen.queryByRole("table")).not.toBeInTheDocument();
    expect(screen.getByText(/this connector's clusters/)).toBeInTheDocument();
  });

  describe("bot hosting", () => {
    function serveHostingApp(botHosting: boolean) {
      server.use(
        http.get(`${API_URL}/v1/orgs/acme/apps/garam-bot-connector`, () =>
          HttpResponse.json({ ...botConnector, requestsBotHosting: true }),
        ),
        http.get(
          `${API_URL}/v1/orgs/acme/installations/garam-bot-connector`,
          () => HttpResponse.json({ ...botConnectorInstallation, botHosting }),
        ),
      );
    }

    it("leaves bot hosting out for an app that does not ask for it", async () => {
      await renderPage();

      expect(screen.queryByText("Bot hosting")).not.toBeInTheDocument();
    });

    it("says hosting is not granted and offers the grant", async () => {
      serveHostingApp(false);
      await renderPage();

      expect(fact("Bot hosting")).toHaveTextContent("Not granted");
      expect(
        screen.getByRole("button", { name: "Grant bot hosting" }),
      ).toBeInTheDocument();
    });

    it("says hosting is granted and offers the withdrawal", async () => {
      serveHostingApp(true);
      await renderPage();

      expect(fact("Bot hosting")).toHaveTextContent("Granted");
      expect(
        screen.getByRole("button", { name: "Withdraw bot hosting" }),
      ).toBeInTheDocument();
    });

    it("shows the state but no control to a caller the server denies iam:installation.update", async () => {
      serveHostingApp(true);
      server.use(
        answerPermissionChecks((action) =>
          action === "iam:installation.update" ? "deny" : "allow",
        ),
      );
      await renderPage();

      expect(fact("Bot hosting")).toHaveTextContent("Granted");
      expect(
        screen.queryByRole("button", { name: /bot hosting$/ }),
      ).not.toBeInTheDocument();
    });
  });
});
