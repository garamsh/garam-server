import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ClusterGroup } from "@/app/console/orgs/[org]/connectors/_components/cluster-group";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import {
  API_URL,
  answerPermissionChecks,
  fieldOne,
  signedOut,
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
  useRouter: () => ({ refresh: () => {} }),
}));

function renderPage(org = "acme", connect?: string) {
  return renderServerComponent(ClusterGroup({ org, connect }), {
    wrapper: TooltipProvider,
  });
}

describe("the bot clusters group's clusters", () => {
  // Clusters alone, so the count and the empty list are theirs.
  beforeEach(() => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/installations`, () =>
        HttpResponse.json([]),
      ),
    );
  });

  it("lists an operator by name, linking to its page, with how many bots it runs and no identifier", async () => {
    const { container } = await renderPage();

    expect(
      screen.getByRole("heading", { level: 2, name: /Bot clusters/ }),
    ).toHaveTextContent("Bot clusters1");
    expect(
      screen.getByRole("link", { name: "Field cluster one" }),
    ).toHaveAttribute(
      "href",
      "/console/orgs/acme/connectors/clusters/field-one",
    );
    expect(
      screen.getByRole("link", { name: "Show the 0 bots running here" }),
    ).toHaveAttribute("href", "/console/orgs/acme/agents?runs=field-one");
    expect(screen.queryByText("field-one")).not.toBeInTheDocument();
    // ADR-0011: no GRN is printed.
    expect(container.textContent).not.toContain("grn:");
  });

  it("tells two operators of one name apart by identifier", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/operators`, () =>
        HttpResponse.json([
          fieldOne,
          { ...fieldOne, grn: "grn:acme/iam/operator/field-two" },
        ]),
      ),
    );

    await renderPage();

    const links = screen.getAllByRole("link", { name: "Field cluster one" });
    expect(links.map((link) => link.getAttribute("href"))).toEqual([
      "/console/orgs/acme/connectors/clusters/field-one",
      "/console/orgs/acme/connectors/clusters/field-two",
    ]);
  });

  it("names no control service host in the list", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/operators`, () =>
        HttpResponse.json([
          { ...fieldOne, controlEndpoint: "https://control.example.com/v1" },
        ]),
      ),
    );

    await renderPage();

    expect(screen.queryByText("control.example.com")).not.toBeInTheDocument();
  });

  // The pair is read from the control service's `manager` (ADR-0124),
  // never from names: `field-one-control` below is the name a person
  // would pair by, and only the record joins it (#1636).
  const control = {
    ...fieldOne,
    grn: "grn:acme/iam/operator/field-one-control",
    name: "Field one control",
    controlEndpoint: "https://control.example.com",
  };

  function listing(...operators: unknown[]) {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/operators`, () =>
        HttpResponse.json(operators),
      ),
    );
  }

  it("shows a linked pair as one place, named by its cluster manager", async () => {
    listing(fieldOne, { ...control, manager: fieldOne.grn });

    await renderPage();

    expect(
      screen.getByRole("heading", { level: 2, name: /Bot clusters/ }),
    ).toHaveTextContent("Bot clusters1");
    const [row] = screen.getAllByRole("listitem");
    expect(
      within(row!).getByRole("link", { name: "Field cluster one" }),
    ).toHaveAttribute(
      "href",
      "/console/orgs/acme/connectors/clusters/field-one",
    );
    expect(
      screen.queryByRole("link", { name: "Field one control" }),
    ).toBeNull();
    expect(row).not.toHaveTextContent("Not connected");
  });

  it("says a cluster manager with no control service is not connected, and pairs nothing by name", async () => {
    // The same two records with no `manager`: two Operators, neither
    // connected, though one is named like the other's control service.
    listing(fieldOne, control);

    await renderPage();

    expect(
      screen.getByRole("heading", { level: 2, name: /Bot clusters/ }),
    ).toHaveTextContent("Bot clusters2");
    // The one is not connected; the other is a control service nothing
    // pairs with it.
    const [first, second] = screen.getAllByRole("listitem");
    expect(first).toHaveTextContent("Not connected");
    expect(second).not.toHaveTextContent(/·\s*last contact/);
    expect(
      within(second!).getByRole("link", { name: "Field one control" }),
    ).toBeInTheDocument();
  });

  it("says a control service naming a cluster manager garam no longer holds has none registered", async () => {
    listing({ ...control, manager: fieldOne.grn });

    await renderPage();

    const [row] = screen.getAllByRole("listitem");
    expect(
      within(row!).getByRole("link", { name: control.name }),
    ).toBeInTheDocument();
    expect(row).toHaveTextContent("Not connected");
    expect(
      screen.queryByRole("link", { name: "Field cluster one" }),
    ).toBeNull();
  });

  it("offers only cluster managers without a control service to connect one to, choosing the one the address names", async () => {
    const fieldTwo = {
      ...fieldOne,
      grn: "grn:acme/iam/operator/field-two",
      name: "Field cluster two",
    };
    listing(fieldOne, { ...control, manager: fieldOne.grn }, fieldTwo);
    const user = userEvent.setup();

    await renderPage("acme", "field-two");

    const identity = screen.getByRole("combobox", { name: "Register" });
    expect(identity).toHaveTextContent(
      "The control service of Field cluster two",
    );
    await user.click(identity);
    expect(
      (await screen.findAllByRole("option")).map(
        (option) => option.textContent,
      ),
    ).toEqual([
      "A new Operator",
      "The control service of Field cluster two field-two",
    ]);
  });

  it("offers one way to add a cluster, and no second Connect button", async () => {
    await renderPage();

    expect(screen.getAllByText("Register a bot cluster")).toHaveLength(1);
    expect(
      screen.queryByRole("button", { name: "Connect a cluster" }),
    ).not.toBeInTheDocument();
  });

  it("opens no connect dialog from the address for a caller the server denies registering", async () => {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:operator.register" ? "deny" : "allow",
      ),
    );

    // The address a cluster's setup sends a person to asks for it; the
    // denial, a member's (ADR-0070), still wins.
    await renderPage("acme", "");

    expect(
      screen.queryByRole("dialog", { name: "Connect a cluster" }),
    ).not.toBeInTheDocument();
    // Control: the list itself is still there.
    expect(
      screen.getByRole("link", { name: "Field cluster one" }),
    ).toBeInTheDocument();
  });

  it("offers registering when the server cannot decide", async () => {
    server.use(answerPermissionChecks(() => "unknown"));

    await renderPage();

    expect(screen.getByText("Register a bot cluster")).toBeInTheDocument();
  });

  it("opens the connect dialog when the address asks for it", async () => {
    await renderPage("acme", "");

    expect(
      screen.getByRole("dialog", { name: "Connect a cluster" }),
    ).toBeInTheDocument();
  });

  it("names the absence when no operator is registered", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/operators`, () =>
        HttpResponse.json([]),
      ),
    );

    await renderPage();

    // The banner says it once; no empty list under it says it again.
    expect(screen.getByText("No cluster registered")).toBeInTheDocument();
    expect(screen.queryByText("No bot clusters yet")).not.toBeInTheDocument();
    expect(screen.queryByRole("list")).not.toBeInTheDocument();
  });

  it("says the list was refused rather than empty when garam answers 403", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/operators`, () =>
        problem(403, "permission_denied", "denied"),
      ),
    );

    await renderPage();

    expect(screen.getByRole("status")).toHaveTextContent(
      "You can't view this organization's clusters",
    );
    expect(screen.queryByText("No bot clusters yet")).not.toBeInTheDocument();
  });

  it("says the API is unreachable rather than reporting no operators", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/operators`, () => HttpResponse.error()),
    );

    await renderPage();

    expect(screen.getByRole("alert")).toHaveTextContent("Cannot reach the API");
    expect(screen.queryByText("No bot clusters yet")).not.toBeInTheDocument();
  });

  it("sends a rejected session to the login page, not to the notice", async () => {
    server.use(...signedOut());

    await expect(renderPage()).rejects.toThrow("NEXT_REDIRECT:/auth/sign-in");
  });
});
