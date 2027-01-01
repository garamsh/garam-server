import Link from "next/link";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  BotForm,
  type BotSetup,
} from "@/app/console/orgs/[org]/members/add/_components/bot-form";
import AddMemberPage from "@/app/console/orgs/[org]/members/add/page";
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
const push = vi.fn();
vi.mock("next/navigation", () => ({
  useRouter: () => ({ push, replace: () => {} }),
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

const CANCEL = <Link href="/console/orgs/acme/members">Cancel</Link>;

function Bot(props: Partial<BotSetup>) {
  return (
    <BotForm
      org="acme"
      kinds={null}
      cancel={CANCEL}
      setup={{
        places: [home],
        namespaces: {},
        unconnected: [],
        routes: [claude],
        canManage: true,
        teams: [],
        connectors: null,
        ...props,
      }}
    />
  );
}

const choose = (role: RegExp) =>
  fireEvent.click(screen.getByRole("radio", { name: role }));

/** The form with the role a person writes, which fills nothing in. */
function open(props: Partial<BotSetup> = {}) {
  const shown = render(<Bot {...props} />);
  choose(/Write the role yourself$/);
  return shown;
}

const made = () =>
  vi.waitFor(() =>
    expect(push).toHaveBeenCalledWith(
      "/console/orgs/acme/agents/decl-5f60710a1b2c3d4e",
    ),
  );

beforeEach(() => push.mockClear());
afterEach(cleanup);

describe("making an organization's bot", () => {
  it("keeps the engine and namespace under More settings", () => {
    open({
      namespaces: { "garam-bot-connector/i-default": ["garam-bots"] },
    });

    const fold = screen.getByText("More settings").closest("details")!;
    expect(fold).not.toHaveAttribute("open");
    expect(within(fold).getByLabelText("Engine")).toHaveValue("claude-code");
    expect(within(fold).getByLabelText("Namespace")).toHaveValue("garam-bots");
    expect(screen.getByRole("link", { name: "Cancel" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/members",
    );
  });

  it("declares no task tools where the connector gives every bot them", async () => {
    const sent = recordDeclarations();
    reportConnector({ hub: true });
    const user = userEvent.setup();
    const { container } = open();
    const form = within(container);

    await enter(user, form.getByLabelText("Namespace"), "org-acme");
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Instructions"), "Answers questions");
    await user.click(form.getByRole("button", { name: "Create bot" }));

    await vi.waitFor(() => expect(sent).toHaveLength(1));
    expect(
      (sent[0] as { object: { spec: object } }).object.spec,
    ).not.toHaveProperty("permissions");
  });

  it("says to register a model route first and does not submit where the cluster has none", async () => {
    const sent = recordDeclarations();
    const user = userEvent.setup();
    const { container } = open({ routes: [] });
    const form = within(container);

    expect(form.getByText(NO_ROUTE)).toBeInTheDocument();
    const submit = form.getByRole("button", { name: "Create bot" });
    expect(submit).toBeDisabled();
    await enter(user, form.getByLabelText("Namespace"), "org-acme");
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Instructions"), "Answers questions");
    await user.click(submit);
    expect(sent).toEqual([]);
  });

  it("declares the bot with an API key and the model route it picked", async () => {
    const sent = recordDeclarations();
    const user = userEvent.setup();
    const { container } = open();
    const form = within(container);

    expect(form.queryByText(NO_ROUTE)).not.toBeInTheDocument();
    expect(form.getByLabelText("Model")).toHaveTextContent("claude-sonnet-4-5");
    await enter(user, form.getByLabelText("Namespace"), "org-acme");
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Instructions"), "Answers questions");
    await user.click(form.getByRole("button", { name: "Create bot" }));

    await made();
    expect(sent).toEqual([
      {
        object: {
          apiVersion: "bot.garam.sh/v1alpha1",
          kind: "Bot",
          metadata: { namespace: "org-acme", name: "helper" },
          spec: {
            persona: {
              role: "Answers questions",
              instructions: "Answers questions",
            },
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
    const { container } = open({ defaultEngine: "another-engine" });
    const form = within(container);

    expect(form.getByLabelText("Engine")).toHaveValue("another-engine");
    await enter(user, form.getByLabelText("Namespace"), "org-acme");
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Instructions"), "Answers questions");
    await user.click(form.getByRole("button", { name: "Create bot" }));

    await vi.waitFor(() => expect(sent).toHaveLength(1));
    expect(sent).toMatchObject([
      { object: { spec: { agent: { harness: "another-engine" } } } },
    ]);
  });

  it("offers no route of another model API and blocks the engine it does not serve", async () => {
    const user = userEvent.setup();
    const { container } = open();
    const form = within(container);
    await user.selectOptions(form.getByLabelText("Engine"), "codex");

    expect(
      form.getByText(/No model route of this cluster is for codex/),
    ).toBeInTheDocument();
    expect(form.getByRole("button", { name: "Create bot" })).toBeDisabled();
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
    const { container } = open({ routes: null });
    const form = within(container);
    expect(form.queryByText(NO_ROUTE)).not.toBeInTheDocument();
    await enter(user, form.getByLabelText("Namespace"), "org-acme");
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Instructions"), "Answers questions");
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
        <Bot routes={[]} />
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
    const { container } = open({
      routes: [
        claude,
        { ...missing, name: "spare" },
        {
          ...claude,
          name: "refused",
          ready: { status: "False", reason: "Rejected" },
        },
      ],
    });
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
    const { container } = open({ places: [field], routes: [claude, team] });
    const form = within(container);
    expect(form.queryByText(NO_ROUTE)).not.toBeInTheDocument();
    // Its one route is not asked about.
    expect(form.queryByLabelText("Model route")).not.toBeInTheDocument();
    expect(container.querySelector('input[name="account"]')).toHaveValue(
      "team-key",
    );
    await enter(user, form.getByLabelText("Namespace"), "bots");
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Instructions"), "Answers questions");
    await user.click(form.getByRole("button", { name: "Create bot" }));

    expect(await form.findByRole("alert")).toBeInTheDocument();
    expect(sent).toEqual([
      {
        object: expect.objectContaining({
          metadata: { namespace: "bots", name: "helper" },
          spec: {
            persona: {
              role: "Answers questions",
              instructions: "Answers questions",
            },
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
    const { container } = open({ places: [field] });
    const form = within(container);
    expect(form.getByText(NO_ROUTE)).toBeInTheDocument();
    expect(form.getByRole("button", { name: "Create bot" })).toBeDisabled();
  });
});

describe("the add member form on a cluster that hosts bots", () => {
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

    await renderServerComponent(
      AddMemberPage({
        ...params("acme"),
        searchParams: Promise.resolve({ kind: "bot" }),
      }),
    );
    choose(/Write the role yourself$/);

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

    await renderServerComponent(
      AddMemberPage({
        ...params("acme"),
        searchParams: Promise.resolve({ kind: "bot" }),
      }),
    );
    choose(/Write the role yourself$/);

    expect(
      screen.getByRole("heading", { level: 1, name: "Add member" }),
    ).toBeInTheDocument();
    expect(screen.getByText(NO_ROUTE)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Create bot" })).toBeDisabled();
  });

  it("asks no size and names none, so the cluster's default is taken", async () => {
    const sent = recordDeclarations();
    const user = userEvent.setup();
    const { container } = open();
    const form = within(container);

    expect(form.queryByLabelText(/class|CPU|Memory|Storage/i)).toBeNull();
    await enter(user, form.getByLabelText("Namespace"), "org-acme");
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Instructions"), "Answers questions");
    await user.click(form.getByRole("button", { name: "Create bot" }));

    await made();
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
      const { container } = open();
      const form = within(container);
      await enter(user, form.getByLabelText("Namespace"), "org-acme");
      await enter(user, form.getByLabelText("Name"), "helper");
      await enter(
        user,
        form.getByLabelText("Instructions"),
        "Answers questions",
      );
      await user.click(form.getByRole("button", { name: "Create bot" }));

      expect(await form.findByRole("alert")).toHaveTextContent(words);
    },
  );

  it("names the one cluster the bot runs on, marking one that never connected", () => {
    const { container } = open({
      unconnected: ["garam-bot-connector/i-default"],
    });

    expect(within(container).getByLabelText("Runs on")).toHaveDisplayValue(
      "garam (never connected)",
    );
  });

  it("fills in the reported namespace, folded under its own name", async () => {
    const sent = recordDeclarations();
    const user = userEvent.setup();
    const { container } = open({
      namespaces: { "garam-bot-connector/i-default": ["org-acme"] },
    });
    const form = within(container);

    expect(form.getByLabelText("Namespace")).toHaveValue("org-acme");
    expect(
      form.getByLabelText("Namespace").closest("details"),
    ).not.toHaveAttribute("open");
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Instructions"), "Answers questions");
    await user.click(form.getByRole("button", { name: "Create bot" }));

    await made();
    expect(sent).toMatchObject([
      { object: { metadata: { namespace: "org-acme" } } },
    ]);
  });

  it("has the namespace typed, its fold open, where none was reported", () => {
    const { container } = open();
    const namespace = within(container).getByLabelText("Namespace");

    expect(namespace).toHaveValue("");
    expect(namespace.closest("details")).toHaveAttribute("open");
  });

  it.each([
    [["claude-opus-4-5", "claude-sonnet-5-6"], "claude-sonnet-5-6"],
    [["claude-opus-4-5", "claude-sonnet-4-5"], "claude-sonnet-4-5"],
    [["claude-opus-4-5", "claude-haiku-4-5"], "claude-opus-4-5"],
  ])("starts a new bot of a route allowing %j on %s", (allowed, model) => {
    const { container } = open({
      routes: [{ ...claude, allowedModels: allowed }],
    });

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
    const { container } = open({
      places: [home, field],
      routes: [
        claude,
        { ...claude, name: "second" },
        { ...there, name: "first", allowedModels: ["claude-sonnet-5-6"] },
        { ...there, name: "second", allowedModels: ["claude-opus-4-5"] },
      ],
      namespaces: {
        "garam-bot-connector/i-default": ["home-a", "home-b"],
        "garam-bot-connector/i-1a2b3c": ["field-a"],
      },
    });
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
    await enter(user, form.getByLabelText("Instructions"), "Answers questions");
    await user.click(form.getByRole("button", { name: "Create bot" }));

    await made();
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
    const { container } = open({
      places: [home, field],
      unconnected: ["garam-bot-connector/i-default"],
    });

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
    const { container } = open({ canManage: false, routes: [broken] });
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

const ALLOW_LIST = `${API_URL}/v1/orgs/acme/connections/team-notion/allow-list`;
const CONNECTIONS = `${API_URL}/v1/orgs/acme/connections`;
const MEMBERS = `${API_URL}/v1/orgs/acme/groups/support/members`;
const OLD_BOT = "grn:acme/iam/bot/9f2ac1b40d8e7a35";
const NEW_BOT = "grn:acme/iam/bot/decl-5f60710a1b2c3d4e";

const notion = { name: "team-notion", provider: "notion", allBots: false };

/** What the bot could be given, and each give garam was asked for. */
function recordGives(answer: () => Response = () => new HttpResponse()) {
  const gives: unknown[] = [];
  const held = {
    name: "team-notion",
    provider: "notion",
    scopes: [],
    connectedBy: "grn:root/iam/user/alice",
    connectedAt: "2026-12-17T00:00:00Z",
    status: "connected",
    allowList: { allBots: false, bots: [OLD_BOT] },
  };
  server.use(
    http.get(CONNECTIONS, () => HttpResponse.json({ connections: [held] })),
    http.put(ALLOW_LIST, async ({ request }) => {
      gives.push(await request.json());
      const refused = answer();
      return refused.status === 200
        ? HttpResponse.json(held)
        : (refused as HttpResponse<null>);
    }),
    http.post(MEMBERS, async ({ request }) => {
      gives.push(await request.json());
      return new HttpResponse(null, { status: 204 });
    }),
  );
  return gives;
}

const SUPPORT: Partial<BotSetup> = {
  namespaces: { "garam-bot-connector/i-default": ["org-acme"] },
  teams: [{ value: "support", label: "Support" }],
  connectors: { held: [notion], offered: ["slack", "hubspot", "notion"] },
};

const create = () => screen.getByRole("button", { name: "Create bot" });

describe("choosing a role", () => {
  it("fills in the name and instructions alone and gives nothing", async () => {
    const sent = recordDeclarations();
    const gives = recordGives();
    const user = userEvent.setup();
    render(<Bot {...SUPPORT} />);
    expect(screen.queryByLabelText("Name")).toBeNull();
    expect(create()).toBeDisabled();

    choose(/^Customer support/);

    expect(screen.getByLabelText("Name")).toHaveValue("support-desk");
    expect(screen.getByLabelText("Instructions")).toHaveDisplayValue(
      /^Answer customer questions/,
    );
    expect(screen.getByRole("checkbox", { name: "Notion" })).toHaveProperty(
      "checked",
      false,
    );
    expect(screen.getByLabelText("Team")).toHaveValue("");
    await user.click(create());

    await made();
    expect(gives).toEqual([]);
    expect(sent).toMatchObject([
      {
        object: {
          metadata: { name: "support-desk" },
          spec: {
            persona: {
              role: "Answers customer questions from your guides",
              instructions: expect.stringMatching(/^Answer customer/),
            },
            permissions: { tools: [{ name: "hub" }] },
          },
        },
      },
    ]);
    const { spec } = (sent[0] as { object: { spec: object } }).object;
    expect(Object.keys(spec).sort()).toEqual([
      "agent",
      "permissions",
      "persona",
      "workspaces",
    ]);
  });

  it("gives the connector and the team a person selects, keeping who held it", async () => {
    recordDeclarations();
    const gives = recordGives();
    const user = userEvent.setup();
    render(<Bot {...SUPPORT} />);
    choose(/^Customer support/);

    await user.click(screen.getByRole("checkbox", { name: "Notion" }));
    await user.selectOptions(screen.getByLabelText("Team"), "support");
    await user.click(create());

    await made();
    expect(gives).toEqual([
      { allBots: false, bots: [OLD_BOT, NEW_BOT] },
      { memberGrn: NEW_BOT },
    ]);
  });

  it("makes the bot once and names what it did not get", async () => {
    const sent = recordDeclarations();
    recordGives(() => problem(403, "permission_denied", "no") as Response);
    const user = userEvent.setup();
    render(<Bot {...SUPPORT} />);
    choose(/^Customer support/);

    await user.click(screen.getByRole("checkbox", { name: "Notion" }));
    await user.click(create());

    await vi.waitFor(() =>
      expect(push).toHaveBeenCalledWith(
        "/console/orgs/acme/agents/decl-5f60710a1b2c3d4e",
      ),
    );
    expect(
      window.sessionStorage.getItem(
        "garam.bot-parts.acme.decl-5f60710a1b2c3d4e",
      ),
    ).toBe(JSON.stringify({ connections: ["team-notion"] }));
    expect(create()).toBeDisabled();
    expect(sent).toHaveLength(1);
  });

  it("opens the bot where all was given and the tab keeps nothing", async () => {
    recordDeclarations();
    recordGives();
    vi.spyOn(Storage.prototype, "removeItem").mockImplementation(() => {
      throw new DOMException("denied", "SecurityError");
    });
    const user = userEvent.setup();
    render(<Bot {...SUPPORT} />);
    choose(/^Customer support/);

    await user.click(screen.getByRole("checkbox", { name: "Notion" }));
    await user.click(create());

    await made();
    expect(screen.queryByText(/did not get/)).toBeNull();
    vi.restoreAllMocks();
  });

  it("says what was not given where the tab cannot keep it", async () => {
    recordDeclarations();
    recordGives(() => problem(403, "permission_denied", "no") as Response);
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new DOMException("full", "QuotaExceededError");
    });
    const user = userEvent.setup();
    render(<Bot {...SUPPORT} />);
    choose(/^Customer support/);

    await user.click(screen.getByRole("checkbox", { name: "Notion" }));
    await user.click(create());

    expect(
      await screen.findByText(
        "The bot is created, but it did not get team-notion.",
      ),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Open the bot" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/agents/decl-5f60710a1b2c3d4e",
    );
    expect(push).not.toHaveBeenCalled();
    expect(create()).toBeDisabled();
    vi.restoreAllMocks();
  });

  it("says under the name that it is taken, and makes nothing", async () => {
    recordDeclarations();
    server.use(
      http.post(DECLARATIONS, () =>
        problem(409, "already_exists", "another live declaration"),
      ),
    );
    const user = userEvent.setup();
    render(<Bot {...SUPPORT} />);
    choose(/^Customer support/);
    await user.click(screen.getByRole("checkbox", { name: "Notion" }));
    await user.selectOptions(screen.getByLabelText("Team"), "support");
    await user.click(create());

    expect(
      await screen.findByText("A bot with this name already exists."),
    ).toBeInTheDocument();
    expect(screen.getByLabelText("Name")).toHaveAttribute(
      "aria-invalid",
      "true",
    );
    // What was chosen is still chosen for the next press.
    expect(screen.getByRole("checkbox", { name: "Notion" })).toBeChecked();
    expect(screen.getByLabelText("Team")).toHaveValue("support");
    expect(push).not.toHaveBeenCalled();
  });

  it("keeps what a person wrote when the role changes", async () => {
    const user = userEvent.setup();
    render(<Bot {...SUPPORT} />);
    choose(/^Customer support/);
    await user.clear(screen.getByLabelText("Name"));
    await enter(user, screen.getByLabelText("Name"), "helper");

    await user.click(screen.getByRole("button", { name: "Change" }));
    choose(/^Sales/);

    expect(screen.getByLabelText("Name")).toHaveValue("helper");
    expect(screen.getByLabelText("Instructions")).not.toHaveDisplayValue(
      /^Answer customer/,
    );
  });

  it("offers no connector to a caller who may give none", () => {
    render(<Bot {...SUPPORT} connectors={null} />);
    choose(/^Customer support/);

    expect(screen.queryByText("Connectors")).toBeNull();
  });

  it("offers to connect an app not yet connected, and none this garam cannot", () => {
    render(
      <Bot
        {...SUPPORT}
        connectors={{
          held: [{ ...notion, allBots: true }],
          offered: ["slack"],
        }}
      />,
    );
    choose(/^Customer support/);

    expect(screen.getByRole("link", { name: "Connect" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/connectors",
    );
    expect(screen.queryByText("HubSpot")).toBeNull();
    expect(screen.queryByRole("checkbox")).toBeNull();
    expect(screen.getByText("Every bot")).toBeInTheDocument();
  });
});
