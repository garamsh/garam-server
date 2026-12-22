import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { DeclareBotForm } from "@/app/console/orgs/[org]/agents/new/_components/declare-bot-form";
import NewAgentPage from "@/app/console/orgs/[org]/agents/new/page";
import type { BotPlace, ModelRoute } from "@/features/orgs";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { enter } from "@/testing/enter";
import {
  API_URL,
  botConnectorInstallation,
  fieldBot,
} from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

// `revalidatePath` needs a request scope the test does not run in.
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
}));

const NO_ROUTE = /Register a model route and its key on the cluster first/;

const DECLARATIONS = `${API_URL}/v1/orgs/acme/installations/garam-bot-connector/instances/i-default/declarations`;

const home: BotPlace = {
  installation: "garam-bot-connector",
  instance: "i-default",
  name: "garam",
};

const claude: ModelRoute = {
  name: "claude",
  instanceGrn: "grn:acme/iam/instance/i-default",
  instanceName: "garam",
  hosts: ["api.anthropic.com"],
  provider: "anthropic",
  allowedModels: ["claude-sonnet-4-5", "claude-opus-4-5"],
  ready: { status: "True", reason: "Accepted" },
};

const field: BotPlace = {
  installation: "garam-bot-connector",
  instance: "i-1a2b3c",
  name: "Field bot",
};

/** Records each declaration posted, answering it as stored. */
function recordDeclarations(): unknown[] {
  const sent: unknown[] = [];
  server.use(
    http.post(DECLARATIONS, async ({ request }) => {
      const body = (await request.json()) as { object: unknown };
      sent.push(body);
      return HttpResponse.json(
        {
          id: "decl-5f60710a1b2c3d4e",
          instance: "grn:acme/iam/instance/i-default",
          generation: 1,
          object: body.object,
          createdAt: "2026-12-17T00:00:00Z",
          updatedAt: "2026-12-17T00:00:00Z",
        },
        { status: 201 },
      );
    }),
  );
  return sent;
}

describe("declaring an organization's bot", () => {
  it("says to register a model route first and does not submit where the cluster has none", async () => {
    const sent = recordDeclarations();
    const user = userEvent.setup();
    const { container } = render(
      <DeclareBotForm org="acme" places={[home]} routes={[]} />,
    );
    const form = within(container);

    expect(form.getByText(NO_ROUTE)).toBeInTheDocument();
    expect(form.getByRole("radio", { name: /API key/ })).toBeChecked();
    const submit = form.getByRole("button", { name: "Create bot" });
    expect(submit).toBeDisabled();
    await enter(user, form.getByLabelText("Namespace"), "org-acme");
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Role"), "Answers questions");
    await user.click(submit);
    expect(sent).toEqual([]);
  });

  it("declares the bot with an API key and the model route it picked", async () => {
    const sent = recordDeclarations();
    const user = userEvent.setup();
    const { container } = render(
      <DeclareBotForm org="acme" places={[home]} routes={[claude]} />,
    );
    const form = within(container);

    expect(form.queryByText(NO_ROUTE)).not.toBeInTheDocument();
    expect(form.getByLabelText("Model")).toHaveValue("claude-sonnet-4-5");
    await enter(user, form.getByLabelText("Namespace"), "org-acme");
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Role"), "Answers questions");
    await user.click(form.getByRole("button", { name: "Create bot" }));

    expect(await form.findByRole("status")).toHaveTextContent(
      "helper is created.",
    );
    expect(sent).toEqual([
      {
        object: {
          apiVersion: "bot.garam.sh/v1alpha1",
          kind: "Bot",
          metadata: { namespace: "org-acme", name: "helper" },
          spec: {
            persona: { role: "Answers questions" },
            agent: {
              harness: "claude-code",
              model: "claude-sonnet-4-5",
              accounts: ["claude"],
              auth: "apiKey",
              paidKeys: true,
            },
            permissions: { tools: [{ name: "hub" }] },
            workspaces: [
              {
                name: "main",
                template: { class: "standard", lifetime: "Bot" },
              },
            ],
          },
        },
      },
    ]);
  });

  it("offers no route of another model API and blocks the engine it does not serve", async () => {
    const user = userEvent.setup();
    const { container } = render(
      <DeclareBotForm org="acme" places={[home]} routes={[claude]} />,
    );
    const form = within(container);
    await user.selectOptions(form.getByLabelText("Engine"), "codex");

    expect(
      form.getByText(/No model route of this cluster is for codex/),
    ).toBeInTheDocument();
    expect(form.getByRole("button", { name: "Create bot" })).toBeDisabled();
  });

  it("declares a subscription bot with no route, only when the person picks it", async () => {
    const sent = recordDeclarations();
    const user = userEvent.setup();
    const { container } = render(
      <DeclareBotForm org="acme" places={[home]} routes={[]} />,
    );
    const form = within(container);
    await user.click(form.getByRole("radio", { name: /Subscription/ }));

    expect(form.queryByText(NO_ROUTE)).not.toBeInTheDocument();
    await enter(user, form.getByLabelText("Namespace"), "org-acme");
    await enter(user, form.getByLabelText("Name"), "pairing");
    await enter(user, form.getByLabelText("Role"), "Pairs with a person");
    await user.click(form.getByRole("button", { name: "Create bot" }));

    await form.findByRole("status");
    expect(sent).toEqual([
      {
        object: expect.objectContaining({
          spec: {
            persona: { role: "Pairs with a person" },
            agent: { harness: "claude-code", auth: "subscription" },
            permissions: { tools: [{ name: "hub" }] },
            workspaces: [
              {
                name: "main",
                template: { class: "standard", lifetime: "Bot" },
              },
            ],
          },
        }),
      },
    ]);
  });

  it("says garam's no_model_route refusal with the same sentence", async () => {
    server.use(
      http.post(DECLARATIONS, () =>
        problem(409, "failed_precondition", "no model route", {
          reason: "no_model_route",
        }),
      ),
    );
    const user = userEvent.setup();
    const { container } = render(
      <DeclareBotForm org="acme" places={[home]} routes={null} />,
    );
    const form = within(container);
    expect(form.queryByText(NO_ROUTE)).not.toBeInTheDocument();
    await enter(user, form.getByLabelText("Namespace"), "org-acme");
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Role"), "Answers questions");
    await enter(user, form.getByLabelText("Model route"), "claude");
    await enter(user, form.getByLabelText("Model"), "claude-sonnet-4-5");
    await user.click(form.getByRole("button", { name: "Create bot" }));

    // The notice before the form, with its way to registering a route
    // on the cluster, not a bare refusal beside the button.
    expect(await form.findByRole("status")).toHaveTextContent(NO_ROUTE);
    expect(form.queryByRole("alert")).not.toBeInTheDocument();
    expect(form.getByText(/EgressRoute/)).toBeInTheDocument();
    expect(form.queryByRole("link")).not.toBeInTheDocument();
  });

  it("words the notice in Korean", () => {
    const { container } = render(
      <LocaleProvider locale="ko">
        <DeclareBotForm org="acme" places={[home]} routes={[]} />
      </LocaleProvider>,
    );
    expect(container).toHaveTextContent(
      "클러스터에 모델 경로와 키를 먼저 등록하세요",
    );
  });

  it("says why the route it picked cannot be used, as the cluster said", async () => {
    const user = userEvent.setup();
    const missing: ModelRoute = {
      ...claude,
      ready: { status: "False", reason: "KeyMissing", message: "no Secret" },
    };
    const { container } = render(
      <DeclareBotForm
        org="acme"
        places={[home]}
        routes={[
          claude,
          { ...missing, name: "spare" },
          {
            ...claude,
            name: "refused",
            ready: { status: "False", reason: "Rejected" },
          },
        ]}
      />,
    );
    const form = within(container);
    expect(form.queryByRole("status")).not.toBeInTheDocument();

    await user.selectOptions(form.getByLabelText("Model route"), "spare");
    expect(form.getByRole("status")).toHaveTextContent(
      /key this route names is not on the cluster/,
    );
    await user.selectOptions(form.getByLabelText("Model route"), "refused");
    expect(form.getByRole("status")).toHaveTextContent(
      /cluster refused this route/,
    );
  });

  it("offers on another cluster its own routes alone, and asks the namespace", async () => {
    const sent: unknown[] = [];
    server.use(
      http.post(
        `${API_URL}/v1/orgs/acme/installations/garam-bot-connector/instances/i-1a2b3c/declarations`,
        async ({ request }) => {
          sent.push(await request.json());
          return problem(422, "invalid_argument", "refused");
        },
      ),
    );
    const user = userEvent.setup();
    const team: ModelRoute = {
      ...claude,
      name: "team-key",
      instanceGrn: "grn:acme/iam/instance/i-1a2b3c",
      instanceName: "Field bot",
    };
    const { container } = render(
      <DeclareBotForm org="acme" places={[field]} routes={[claude, team]} />,
    );
    const form = within(container);
    expect(form.queryByText(NO_ROUTE)).not.toBeInTheDocument();
    const choices = within(form.getByLabelText("Model route")).getAllByRole(
      "option",
    );
    expect(choices.map((o) => o.textContent)).toEqual(["team-key"]);
    await enter(user, form.getByLabelText("Namespace"), "bots");
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Role"), "Answers questions");
    await user.click(form.getByRole("button", { name: "Create bot" }));

    expect(await form.findByRole("alert")).toBeInTheDocument();
    expect(sent).toEqual([
      {
        object: expect.objectContaining({
          metadata: { namespace: "bots", name: "helper" },
          spec: {
            persona: { role: "Answers questions" },
            agent: {
              harness: "claude-code",
              model: "claude-sonnet-4-5",
              accounts: ["team-key"],
              auth: "apiKey",
              paidKeys: true,
            },
            permissions: { tools: [{ name: "hub" }] },
            workspaces: [
              {
                name: "main",
                template: { class: "standard", lifetime: "Bot" },
              },
            ],
          },
        }),
      },
    ]);
  });

  it("blocks a key-auth bot on a cluster that reported no route, whatever another reported", () => {
    const { container } = render(
      <DeclareBotForm org="acme" places={[field]} routes={[claude]} />,
    );
    const form = within(container);
    expect(form.getByText(NO_ROUTE)).toBeInTheDocument();
    expect(form.getByRole("button", { name: "Create bot" })).toBeDisabled();
  });
});

describe("the new bot page on a cluster that hosts bots", () => {
  function params(org: string) {
    return { params: Promise.resolve({ org }) };
  }

  it("blocks a bot where its only cluster reported no model route", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/installations`, () =>
        HttpResponse.json([{ ...botConnectorInstallation, botHosting: true }]),
      ),
      http.get(
        `${API_URL}/v1/orgs/acme/installations/garam-bot-connector/instances`,
        () =>
          HttpResponse.json([
            {
              ...fieldBot,
              grn: "grn:acme/iam/instance/i-default",
              name: "garam",
            },
          ]),
      ),
      http.get(`${API_URL}/v1/orgs/acme/model-routes`, () =>
        HttpResponse.json({ routes: [] }),
      ),
    );

    await renderServerComponent(NewAgentPage(params("acme")));

    expect(
      screen.getByRole("heading", { level: 1, name: "New bot" }),
    ).toBeInTheDocument();
    expect(screen.getByText(NO_ROUTE)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Create bot" })).toBeDisabled();
  });

  it("offers the template wizard, not the form, where no cluster hosts bots", async () => {
    await renderServerComponent(NewAgentPage(params("acme")));

    expect(screen.getByRole("list", { name: "New bot steps" })).toBeVisible();
    expect(screen.queryByRole("button", { name: "Create bot" })).toBeNull();
  });

  it("names the class the person picked where the cluster reported several", async () => {
    const sent = recordDeclarations();
    const user = userEvent.setup();
    const { container } = render(
      <DeclareBotForm
        org="acme"
        places={[home]}
        routes={[claude]}
        classes={{ "garam-bot-connector/i-default": ["large", "standard"] }}
      />,
    );
    const form = within(container);

    const picker = form.getByLabelText(/Workspace class/);
    expect(picker).toHaveValue("standard");
    await user.selectOptions(picker, "large");
    await enter(user, form.getByLabelText("Namespace"), "org-acme");
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Role"), "Answers questions");
    await user.click(form.getByRole("button", { name: "Create bot" }));

    expect(await form.findByRole("status")).toHaveTextContent(
      "helper is created.",
    );
    expect(sent).toMatchObject([
      {
        object: {
          spec: {
            workspaces: [
              { name: "main", template: { class: "large", lifetime: "Bot" } },
            ],
          },
        },
      },
    ]);
  });
});
