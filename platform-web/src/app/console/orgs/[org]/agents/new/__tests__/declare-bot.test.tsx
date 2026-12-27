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

const NO_ROUTE = /This cluster has no model a bot can use/;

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

const REPORT = DECLARATIONS.replace(/declarations$/, "report");

/** Answers the instance's report as a connector of `connector` sent it. */
function reportConnector(connector: { hub?: boolean }) {
  server.use(
    http.get(REPORT, () =>
      HttpResponse.json({ lastContactAt: null, report: { connector } }),
    ),
  );
}

/** Records each declaration posted, answering it as stored. */
function recordDeclarations(): unknown[] {
  const sent: unknown[] = [];
  reportConnector({});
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
  it("says what each folded setting holds, and leads back to the list", () => {
    render(
      <DeclareBotForm
        org="acme"
        places={[home]}
        canManage
        routes={[claude]}
        namespaces={{ "garam-bot-connector/i-default": ["garam-bots"] }}
      />,
    );

    const engine = screen.getByText("Engine and model").closest("summary")!;
    expect(engine).toHaveTextContent("Claude Code, claude-sonnet-4-5");
    expect(engine.parentElement).not.toHaveAttribute("open");
    const namespace = screen
      .getByText("Namespace", { selector: "summary span" })
      .closest("summary")!;
    expect(namespace).toHaveTextContent("garam-bots");
    expect(namespace.parentElement).not.toHaveAttribute("open");
    expect(screen.getByRole("link", { name: "Cancel" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/agents",
    );
  });

  it("declares no task tools where the connector gives every bot them", async () => {
    const sent = recordDeclarations();
    reportConnector({ hub: true });
    const user = userEvent.setup();
    const { container } = render(
      <DeclareBotForm org="acme" places={[home]} canManage routes={[claude]} />,
    );
    const form = within(container);

    await enter(user, form.getByLabelText("Namespace"), "org-acme");
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Role"), "Answers questions");
    await user.click(form.getByRole("button", { name: "Create bot" }));

    await vi.waitFor(() => expect(sent).toHaveLength(1));
    expect(
      (sent[0] as { object: { spec: object } }).object.spec,
    ).not.toHaveProperty("permissions");
  });

  it("says to register a model route first and does not submit where the cluster has none", async () => {
    const sent = recordDeclarations();
    const user = userEvent.setup();
    const { container } = render(
      <DeclareBotForm org="acme" places={[home]} canManage routes={[]} />,
    );
    const form = within(container);

    expect(form.getByText(NO_ROUTE)).toBeInTheDocument();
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
      <DeclareBotForm org="acme" places={[home]} canManage routes={[claude]} />,
    );
    const form = within(container);

    expect(form.queryByText(NO_ROUTE)).not.toBeInTheDocument();
    expect(form.getByLabelText("Model")).toHaveTextContent("claude-sonnet-4-5");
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
                template: { lifetime: "Bot" },
              },
            ],
          },
        },
      },
    ]);
  });

  it("declares the engine garam makes a new bot with, one this console does not know among them", async () => {
    const sent = recordDeclarations();
    const user = userEvent.setup();
    const { container } = render(
      <DeclareBotForm
        org="acme"
        places={[home]}
        canManage
        routes={[claude]}
        defaultEngine="another-engine"
      />,
    );
    const form = within(container);

    expect(form.getByLabelText("Engine")).toHaveValue("another-engine");
    await enter(user, form.getByLabelText("Namespace"), "org-acme");
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Role"), "Answers questions");
    await user.click(form.getByRole("button", { name: "Create bot" }));

    await vi.waitFor(() => expect(sent).toHaveLength(1));
    expect(sent).toMatchObject([
      { object: { spec: { agent: { harness: "another-engine" } } } },
    ]);
  });

  it("offers no route of another model API and blocks the engine it does not serve", async () => {
    const user = userEvent.setup();
    const { container } = render(
      <DeclareBotForm org="acme" places={[home]} canManage routes={[claude]} />,
    );
    const form = within(container);
    await user.selectOptions(form.getByLabelText("Engine"), "codex");

    expect(
      form.getByText(/No model route of this cluster is for codex/),
    ).toBeInTheDocument();
    expect(form.getByRole("button", { name: "Create bot" })).toBeDisabled();
  });

  it("offers no sign-in to choose", () => {
    const { container } = render(
      <DeclareBotForm org="acme" places={[home]} canManage routes={[]} />,
    );

    expect(within(container).queryByRole("radio")).not.toBeInTheDocument();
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
      <DeclareBotForm org="acme" places={[home]} canManage routes={null} />,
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
    expect(
      form.getByRole("link", { name: "How to add a model" }),
    ).toHaveAttribute("href", expect.stringContaining("organization-cluster"));
  });

  it("words the notice in Korean", () => {
    const { container } = render(
      <LocaleProvider locale="ko">
        <DeclareBotForm org="acme" places={[home]} canManage routes={[]} />
      </LocaleProvider>,
    );
    expect(container).toHaveTextContent(
      "이 클러스터에는 쓸 수 있는 모델이 없어서",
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
        canManage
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
      <DeclareBotForm
        org="acme"
        places={[field]}
        canManage
        routes={[claude, team]}
      />,
    );
    const form = within(container);
    expect(form.queryByText(NO_ROUTE)).not.toBeInTheDocument();
    // Its one route is not asked about.
    expect(form.queryByLabelText("Model route")).not.toBeInTheDocument();
    expect(container.querySelector('input[name="account"]')).toHaveValue(
      "team-key",
    );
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
                template: { lifetime: "Bot" },
              },
            ],
          },
        }),
      },
    ]);
  });

  it("blocks a key-auth bot on a cluster that reported no route, whatever another reported", () => {
    const { container } = render(
      <DeclareBotForm
        org="acme"
        places={[field]}
        canManage
        routes={[claude]}
      />,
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

  it("opens on the engine garam answers beside the model routes", async () => {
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
        HttpResponse.json({ routes: [claude], defaultEngine: "codex" }),
      ),
    );

    await renderServerComponent(NewAgentPage(params("acme")));

    expect(screen.getByLabelText("Engine")).toHaveValue("codex");
  });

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

  it("asks no size and names none, so the cluster's default is taken", async () => {
    const sent = recordDeclarations();
    const user = userEvent.setup();
    const { container } = render(
      <DeclareBotForm org="acme" places={[home]} canManage routes={[claude]} />,
    );
    const form = within(container);

    expect(form.queryByLabelText(/class|CPU|Memory|Storage/i)).toBeNull();
    await enter(user, form.getByLabelText("Namespace"), "org-acme");
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Role"), "Answers questions");
    await user.click(form.getByRole("button", { name: "Create bot" }));

    await form.findByRole("status");
    expect(JSON.stringify(sent)).toContain(
      '"workspaces":[{"name":"main","template":{"lifetime":"Bot"}}]',
    );
  });

  it.each([
    [
      409,
      "failed_precondition",
      "cluster_update_needed",
      "the cluster's connector is older",
      "Update the cluster's connector first.",
    ],
    [
      400,
      "invalid_argument",
      undefined,
      'spec.permissions.tools names the host "mcp.example.com": the declaration names a server whose host is not among the organization\'s botHosts',
      "mcp.example.com is not in the organization's addresses. Add it in the organization's General settings.",
    ],
  ])(
    "says a %i refusal in the console's own words (%s %s)",
    async (status, kind, reason, detail, words) => {
      server.use(
        http.post(DECLARATIONS, () =>
          problem(status, kind, detail, reason ? { reason } : {}),
        ),
      );
      const user = userEvent.setup();
      const { container } = render(
        <DeclareBotForm
          org="acme"
          places={[home]}
          canManage
          routes={[claude]}
        />,
      );
      const form = within(container);
      await enter(user, form.getByLabelText("Namespace"), "org-acme");
      await enter(user, form.getByLabelText("Name"), "helper");
      await enter(user, form.getByLabelText("Role"), "Answers questions");
      await user.click(form.getByRole("button", { name: "Create bot" }));

      expect(await form.findByRole("alert")).toHaveTextContent(words);
    },
  );

  it("names the one cluster the bot runs on, marking one that never connected", () => {
    const { container } = render(
      <DeclareBotForm
        org="acme"
        places={[home]}
        canManage
        routes={[claude]}
        unconnected={["garam-bot-connector/i-default"]}
      />,
    );

    expect(within(container).getByLabelText("Runs on")).toHaveDisplayValue(
      "garam (never connected)",
    );
  });

  it("fills in the reported namespace, folded under its own name", async () => {
    const sent = recordDeclarations();
    const user = userEvent.setup();
    const { container } = render(
      <DeclareBotForm
        org="acme"
        places={[home]}
        canManage
        routes={[claude]}
        namespaces={{ "garam-bot-connector/i-default": ["org-acme"] }}
      />,
    );
    const form = within(container);

    expect(form.getByLabelText("Namespace")).toHaveValue("org-acme");
    expect(
      form.getByLabelText("Namespace").closest("details"),
    ).not.toHaveAttribute("open");
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Role"), "Answers questions");
    await user.click(form.getByRole("button", { name: "Create bot" }));

    await form.findByRole("status");
    expect(sent).toMatchObject([
      { object: { metadata: { namespace: "org-acme" } } },
    ]);
  });

  it("has the namespace typed, its fold open, where none was reported", () => {
    const { container } = render(
      <DeclareBotForm org="acme" places={[home]} canManage routes={[claude]} />,
    );
    const namespace = within(container).getByLabelText("Namespace");

    expect(namespace).toHaveValue("");
    expect(namespace.closest("details")).toHaveAttribute("open");
  });

  it.each([
    [["claude-opus-4-5", "claude-sonnet-5-6"], "claude-sonnet-5-6"],
    [["claude-opus-4-5", "claude-sonnet-4-5"], "claude-sonnet-4-5"],
    [["claude-opus-4-5", "claude-haiku-4-5"], "claude-opus-4-5"],
  ])("starts a new bot of a route allowing %j on %s", (allowed, model) => {
    const { container } = render(
      <DeclareBotForm
        org="acme"
        places={[home]}
        canManage
        routes={[{ ...claude, allowedModels: allowed }]}
      />,
    );

    expect(container.querySelector('input[name="model"]')).toHaveValue(model);
  });

  it("starts over every value of the cluster when another is picked", async () => {
    const sent = recordDeclarations();
    server.use(
      http.post(
        DECLARATIONS.replace("i-default", "i-1a2b3c"),
        async ({ request }) => {
          const body = (await request.json()) as { object: unknown };
          sent.push(body);
          return HttpResponse.json(
            {
              id: "decl-5f60710a1b2c3d4e",
              instance: "grn:acme/iam/instance/i-1a2b3c",
              generation: 1,
              object: body.object,
              createdAt: "2026-12-17T00:00:00Z",
              updatedAt: "2026-12-17T00:00:00Z",
            },
            { status: 201 },
          );
        },
      ),
    );
    const user = userEvent.setup();
    const there = { ...claude, instanceGrn: "grn:acme/iam/instance/i-1a2b3c" };
    const { container } = render(
      <DeclareBotForm
        org="acme"
        places={[home, field]}
        // Both clusters have a route of the name "second".
        canManage
        routes={[
          claude,
          { ...claude, name: "second" },
          { ...there, name: "first", allowedModels: ["claude-sonnet-5-6"] },
          { ...there, name: "second", allowedModels: ["claude-opus-4-5"] },
        ]}
        namespaces={{
          "garam-bot-connector/i-default": ["home-a", "home-b"],
          "garam-bot-connector/i-1a2b3c": ["field-a"],
        }}
      />,
    );
    const form = within(container);
    await user.selectOptions(form.getByLabelText("Model route"), "second");
    await user.selectOptions(form.getByLabelText(/^Namespace/), "home-b");
    await user.click(form.getByLabelText("Model"));
    await user.click(screen.getByRole("option", { name: "claude-opus-4-5" }));

    await user.selectOptions(
      form.getByLabelText("Runs on"),
      "garam-bot-connector/i-1a2b3c",
    );
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Role"), "Answers questions");
    await user.click(form.getByRole("button", { name: "Create bot" }));

    await form.findByRole("status");
    expect(sent).toHaveLength(1);
    const body = JSON.stringify(sent);
    expect(body).toContain('"namespace":"field-a"');
    expect(body).toContain('"first"');
    expect(body).toContain("claude-sonnet-5-6");
    for (const earlier of ["home-", "second", "claude-opus-4-5"]) {
      expect(body).not.toContain(earlier);
    }
  });

  it("starts on the first cluster that has connected", () => {
    const { container } = render(
      <DeclareBotForm
        org="acme"
        places={[home, field]}
        canManage
        routes={[claude]}
        unconnected={["garam-bot-connector/i-default"]}
      />,
    );

    expect(within(container).getByLabelText("Runs on")).toHaveValue(
      "garam-bot-connector/i-1a2b3c",
    );
  });

  it("dims the models of a route that does not work and does not submit", async () => {
    const user = userEvent.setup();
    const broken: ModelRoute = {
      ...claude,
      ready: { status: "False", reason: "KeyMissing" },
    };
    const { container } = render(
      <DeclareBotForm
        org="acme"
        places={[home]}
        canManage={false}
        routes={[broken]}
      />,
    );
    const form = within(container);

    expect(form.getByRole("button", { name: "Create bot" })).toBeDisabled();
    expect(
      form.getByText("Ask an administrator to add a model."),
    ).toBeInTheDocument();
    expect(
      form.queryByRole("link", { name: /model/i }),
    ).not.toBeInTheDocument();
    await user.click(form.getByLabelText("Model"));
    const option = screen.getByRole("option", { name: /claude-opus-4-5/ });
    expect(option).toHaveAttribute("aria-disabled", "true");
    expect(option).toHaveTextContent(/key .* is not on the cluster/);
  });
});
