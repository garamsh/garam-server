import { screen, within } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import NewAgentPage from "@/app/console/orgs/[org]/agents/new/page";
import { renderServerComponent } from "@/testing/render";
import {
  API_URL,
  answerPermissionChecks,
  botConnectorInstallation,
  fieldBot,
  fieldOne,
} from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { REFUSAL_COPY } from "@garam/platform-sdk-ts/refusal-copy";
import { problem } from "@/testing/mocks/problem";

vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
}));
// The authority is minted by a Server Action, which the template step
// calls in the browser; nothing here reaches it.
vi.mock("@/features/orgs/actions", () => ({
  mintOperationAuthority: async () => ({ status: "unavailable" }),
}));

const ENDPOINT = "https://control.example.test/garam";
const HOSTED = "grn:acme/iam/operator/hosted";

function page() {
  return NewAgentPage({ params: Promise.resolve({ org: "acme" }) });
}

/** The step the wizard marks as the one in hand. */
function currentStep(): HTMLElement | undefined {
  return within(screen.getByRole("list", { name: "New bot steps" }))
    .getAllByRole("listitem")
    .find((item) => item.getAttribute("aria-current") === "step");
}

/** A hosted operator whose grant carries `operations`. */
function hostedWith(operations: string[]) {
  return [
    http.get(`${API_URL}/v1/orgs/acme/operators`, () =>
      HttpResponse.json([
        fieldOne,
        { ...fieldOne, grn: HOSTED, name: "Hosted", controlEndpoint: ENDPOINT },
      ]),
    ),
    http.get(`${API_URL}/v1/orgs/acme/operators/hosted/delegation`, () =>
      HttpResponse.json({
        grantId: "grant-1",
        operatorGrn: HOSTED,
        controllers: [fieldOne.grn],
        operations,
        expiresAt: "2099-01-01T00:00:00Z",
        grantedBy: "grn:root/iam/user/alice",
        grantedAt: "2026-10-01T00:00:00Z",
      }),
    ),
  ];
}

describe("new agent page", () => {
  it("sends on to the add member form where a cluster hosts bots", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/installations`, () =>
        HttpResponse.json([{ ...botConnectorInstallation, botHosting: true }]),
      ),
      http.get(
        `${API_URL}/v1/orgs/acme/installations/garam-bot-connector/instances`,
        () => HttpResponse.json([fieldBot]),
      ),
    );

    await expect(page()).rejects.toThrow(
      "NEXT_REDIRECT:/console/orgs/acme/members/add?kind=bot",
    );
  });

  it("offers no form that sends garam a definition or a template", async () => {
    // garam accepts no desired value (ADR-0090) and its templates left
    // the console (ADR-0116): the page reads neither and offers no
    // field to enter a value into.
    const read: string[] = [];
    server.events.on("request:start", ({ request }) => {
      read.push(new URL(request.url).pathname);
    });
    await renderServerComponent(page());
    server.events.removeAllListeners();

    expect(read).not.toContain("/v1/orgs/acme/agent-templates");
    expect(read).not.toContain("/v1/orgs/acme/agent-definitions");
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { level: 2, name: "Define in garam" }),
    ).not.toBeInTheDocument();
    // The control: the page did read garam, for the operators whose
    // control service it creates through.
    expect(read).toContain("/v1/orgs/acme/operators");
  });

  it("recommends making the bot on the PC where the organization has no cluster", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/operators`, () =>
        HttpResponse.json([]),
      ),
    );
    await renderServerComponent(page());

    expect(
      screen.getByText("Make your first bot on your PC"),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Download the app" }),
    ).toHaveAttribute("href", expect.stringMatching(/\/download$/));
    expect(
      screen.getByRole("link", { name: "Register a bot cluster" }),
    ).toHaveAttribute("href", "/console/orgs/acme/connectors#bot-clusters");
    expect(screen.queryByRole("list", { name: "New bot steps" })).toBeNull();
  });

  it("is no dead end without a control service: it says why and links to where that is fixed", async () => {
    await renderServerComponent(page());

    expect(currentStep()).toHaveTextContent("Control service");
    expect(
      screen.getByText(/No control service is registered/),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Open clusters" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/connectors#bot-clusters",
    );
  });

  it("says why when the operators cannot be read, and links to no page the caller cannot open", async () => {
    // The control: with the operators read, the step links to them.
    const listed = await renderServerComponent(page());
    expect(
      screen.getByRole("link", { name: "Open clusters" }),
    ).toBeInTheDocument();
    listed.unmount();

    server.use(
      http.get(`${API_URL}/v1/orgs/acme/operators`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );
    await renderServerComponent(page());

    expect(currentStep()).toHaveTextContent("Control service");
    expect(
      screen.getByText(/garam refused to list this organization's operators/),
    ).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /^Open/ })).toBeNull();
  });

  it("links to the operator whose grant lacks creating", async () => {
    server.use(...hostedWith(["iam:bot-template.read"]));

    await renderServerComponent(page());

    expect(currentStep()).toHaveTextContent("Control service");
    expect(
      screen.getByText(
        "Hosted's delegation does not include “Create bots from published templates”.",
      ),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Open the cluster" }),
    ).toHaveAttribute("href", "/console/orgs/acme/connectors/clusters/hosted");
  });

  it("resumes at the template step once a control service can create", async () => {
    server.use(...hostedWith(["iam:bot.create", "iam:bot-template.read"]));

    await renderServerComponent(page());

    expect(currentStep()).toHaveTextContent("Template");
    expect(screen.queryByRole("link", { name: /^Open/ })).toBeNull();
  });

  it("says creating is denied where the server denies it", async () => {
    server.use(
      ...hostedWith(["iam:bot.create", "iam:bot-template.read"]),
      answerPermissionChecks((action) =>
        action === "iam:bot.create" ? "deny" : "allow",
      ),
    );

    await renderServerComponent(page());

    expect(currentStep()).toHaveTextContent("Control service");
    expect(screen.getByText(REFUSAL_COPY.permissionDenied)).toBeInTheDocument();
  });

  it("lets creating through where the server cannot answer whether it may", async () => {
    server.use(
      ...hostedWith(["iam:bot.create", "iam:bot-template.read"]),
      answerPermissionChecks(() => "unknown"),
    );

    await renderServerComponent(page());

    expect(currentStep()).toHaveTextContent("Template");
    expect(screen.queryByText(REFUSAL_COPY.permissionDenied)).toBeNull();
  });
});
