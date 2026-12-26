import { screen, within } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import ConnectorsPage from "@/app/console/orgs/[org]/connectors/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { API_URL, fieldBot } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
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
  useSearchParams: () => new URLSearchParams(),
  useRouter: () => ({ refresh: () => {} }),
}));

function renderPage() {
  return renderServerComponent(
    ConnectorsPage({
      params: Promise.resolve({ org: "acme" }),
      searchParams: Promise.resolve({}),
    }),
    { wrapper: TooltipProvider },
  );
}

const refuse = (path: string) =>
  http.get(`${API_URL}/v1/orgs/acme/${path}`, () =>
    problem(403, "permission_denied", "no"),
  );

const services = () => screen.getByRole("region", { name: "Services" });
const clusters = () => screen.getByRole("region", { name: /Bot clusters/ });

describe("the connectors screen", () => {
  it("holds the services and then the bot clusters under one heading", async () => {
    await renderPage();

    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(
      "Connectors",
    );
    expect(
      services().compareDocumentPosition(clusters()) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it("lists a cluster once, among the bot clusters", async () => {
    await renderPage();

    expect(screen.getAllByText(fieldBot.name)).toHaveLength(1);
    expect(within(clusters()).getByText(fieldBot.name)).toBeInTheDocument();
    // Nor is the connector program listed as a service.
    expect(within(services()).queryByText("Bot connector")).toBeNull();
  });

  it("says the services cannot be read and still shows the clusters", async () => {
    server.use(refuse("connections"), refuse("apps"));

    await renderPage();

    expect(
      within(services()).getByText(
        "You can't view this organization's connected services",
      ),
    ).toBeInTheDocument();
    expect(
      within(clusters()).getByRole("link", { name: "Field cluster one" }),
    ).toBeInTheDocument();
  });

  it("says the clusters cannot be read and still shows the services", async () => {
    server.use(
      refuse("operators"),
      http.get(`${API_URL}/v1/orgs/acme/connections`, () =>
        HttpResponse.json({ connections: [] }),
      ),
    );

    await renderPage();

    expect(
      within(clusters()).getByText(
        "You can't view this organization's clusters",
      ),
    ).toBeInTheDocument();
    expect(
      within(services()).getByRole("list", { name: "Services" }),
    ).toBeInTheDocument();
  });
  // The caller who may not read operators, garam's own refusal of the
  // one read, still has every service.
  it("shows the services to a caller who cannot read the clusters", async () => {
    server.use(refuse("operators"));

    await renderPage();

    expect(within(services()).getByText("Deploy helper")).toBeInTheDocument();
    expect(
      within(services()).getByRole("button", {
        name: "Install Deploy helper",
      }),
    ).toBeInTheDocument();
    expect(within(services()).queryByText(/You can't view/)).toBeNull();
  });
});
