import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import AgentPage from "@/app/console/orgs/[org]/agents/[agent]/page";
import { BotSettings } from "@/app/console/orgs/[org]/agents/[agent]/_components/bot-settings";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import type { BotDeclaration, ModelRoute } from "@/features/orgs";
import {
  API_URL,
  answerPermissionChecks,
  botConnectorInstallation,
} from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", async () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () => "/console/orgs/acme/agents/1c3d5e7f90a2b4c6",
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
}));

const BOT = "1c3d5e7f90a2b4c6";
const DECLARATION = `${API_URL}/v1/orgs/acme/installations/garam-bot-connector/instances/i-1a2b3c/declarations/${BOT}`;

const route: ModelRoute = {
  name: "anthropic",
  instanceGrn: "grn:acme/iam/instance/i-1a2b3c",
  instanceName: "garam",
  hosts: ["api.anthropic.com"],
  provider: "anthropic",
  allowedModels: ["claude-sonnet-4-5"],
  ready: { status: "True", reason: "Accepted" },
};

const declared: BotDeclaration = {
  installation: "garam-bot-connector",
  instance: "i-1a2b3c",
  generation: 3,
  harness: "claude-code",
  auth: "subscription",
};

/** A declared object with members the console does not edit. */
const object = {
  apiVersion: "bot.garam.sh/v1alpha1",
  kind: "Bot",
  metadata: { namespace: "org-acme", name: "g10", labels: { team: "a" } },
  spec: {
    persona: { role: "Answers", instructions: "Be brief" },
    permissions: {
      tools: [{ name: "search" }],
      secrets: [{ name: "registry" }],
      egress: ["api.example.com"],
    },
    placement: { node: "n1" },
    agent: {
      harness: "claude-code",
      auth: "subscription",
      workerModel: "claude-sonnet-4-5",
      effort: "high",
    },
    workspaces: [{ name: "main", env: [{ secretRef: "hidden-secret/key" }] }],
    somethingNewer: { kept: true },
  },
};

/** Answers the declaration at `generation`, recording each write of it. */
function serveDeclaration(generation = 3, declaredObject: object = object) {
  const sent: unknown[] = [];
  const stored = {
    id: BOT,
    instance: "grn:acme/iam/instance/i-1a2b3c",
    generation,
    object: declaredObject,
    createdAt: "2026-12-17T00:00:00Z",
    updatedAt: "2026-12-17T00:00:00Z",
  };
  server.use(
    http.get(DECLARATION, () => HttpResponse.json(stored)),
    http.put(DECLARATION, async ({ request }) => {
      sent.push(await request.json());
      return HttpResponse.json({ ...stored, generation: generation + 1 });
    }),
  );
  return sent;
}

const openai: ModelRoute = {
  ...route,
  name: "openai",
  hosts: ["api.openai.com"],
  provider: "openai",
  allowedModels: ["gpt-5"],
};

/** The object with a workspace of its own template, sized. */
const sizedObject = {
  ...object,
  spec: {
    ...object.spec,
    workspaces: [
      {
        name: "main",
        template: {
          lifetime: "Bot",
          resources: { memory: "4Gi", disk: "20Gi" },
        },
      },
    ],
  },
};

function renderForm(
  declaration = declared,
  routes: ModelRoute[] | null = [route],
) {
  const { container } = render(
    <BotSettings
      org="acme"
      bot={BOT}
      declaration={declaration}
      canManage
      routes={routes}
    />,
  );
  return within(container);
}

async function save(form: ReturnType<typeof renderForm>) {
  await userEvent.setup().click(form.getByRole("button", { name: "Save" }));
}

describe("editing a declared bot's settings", () => {
  it("writes the key and account over the declaration and sends every other member back", async () => {
    const sent = serveDeclaration();
    const form = renderForm();

    await save(form);

    expect(await form.findByRole("status")).toHaveTextContent("Saved.");
    expect(sent).toEqual([
      {
        object: {
          ...object,
          spec: {
            ...object.spec,
            permissions: {
              ...object.spec.permissions,
              tools: [{ name: "search" }, { name: "hub" }],
            },
            agent: {
              ...object.spec.agent,
              auth: "apiKey",
              paidKeys: true,
              accounts: ["anthropic"],
              model: "claude-sonnet-4-5",
            },
          },
        },
      },
    ]);
  });

  it.each([
    ["no permissions", undefined, { tools: [{ name: "hub" }] }],
    [
      "the task tool already, as it was written",
      { tools: [{ name: "hub", server: "mine" }, { name: "search" }] },
      { tools: [{ name: "hub", server: "mine" }, { name: "search" }] },
    ],
  ])(
    "gives the task tools to a bot declaring %s",
    async (_, permissions, written) => {
      const sent = serveDeclaration(3, {
        ...object,
        spec: { ...object.spec, permissions },
      });
      const form = renderForm();

      await userEvent.setup().click(form.getByRole("button", { name: "Save" }));

      await form.findByRole("status");
      expect(sent).toHaveLength(1);
      expect(
        (sent[0] as { object: typeof object }).object.spec.permissions,
      ).toEqual(written);
    },
  );

  it("adds no task tools where the connector gives every bot them", async () => {
    const sent = serveDeclaration();
    server.use(
      http.get(DECLARATION.replace(/declarations\/.*$/, "report"), () =>
        HttpResponse.json({
          lastContactAt: null,
          report: { connector: { hub: true } },
        }),
      ),
    );
    const form = renderForm();

    await save(form);

    expect(await form.findByRole("status")).toHaveTextContent("Saved.");
    expect(
      (sent[0] as { object: typeof object }).object.spec.permissions,
    ).toEqual(object.spec.permissions);
  });

  it("keeps the accounts after the one it edits", async () => {
    const sent = serveDeclaration();
    const form = renderForm(
      {
        ...declared,
        auth: "apiKey",
        accounts: ["anthropic", "spare"],
      },
      [route, { ...route, name: "spare" }],
    );

    await userEvent.setup().click(form.getByRole("button", { name: "Save" }));

    await form.findByRole("status");
    expect(sent).toMatchObject([
      { object: { spec: { agent: { accounts: ["anthropic", "spare"] } } } },
    ]);
  });

  it("drops the accounts the engine chosen now cannot use", async () => {
    const sent = serveDeclaration();
    const user = userEvent.setup();
    const form = renderForm(
      { ...declared, auth: "apiKey", accounts: ["anthropic", "spare"] },
      [route, { ...route, name: "spare" }, openai],
    );

    await user.selectOptions(form.getByLabelText("Engine"), "codex");
    await user.click(form.getByRole("button", { name: "Save" }));

    await form.findByRole("status");
    expect(sent).toMatchObject([
      { object: { spec: { agent: { accounts: ["openai"] } } } },
    ]);
  });

  it("drops the workers' model where the engine changes, and keeps it where it does not", async () => {
    const sent = serveDeclaration();
    const user = userEvent.setup();
    const form = renderForm(declared, [route, openai]);

    await user.click(form.getByRole("button", { name: "Save" }));
    await form.findByRole("status");
    await user.selectOptions(form.getByLabelText("Engine"), "codex");
    await user.click(form.getByRole("button", { name: "Save" }));

    await vi.waitFor(() => expect(sent).toHaveLength(2));
    const [kept, changed] = sent as { object: typeof object }[];
    expect(kept.object.spec.agent.workerModel).toBe("claude-sonnet-4-5");
    expect(changed.object.spec.agent).not.toHaveProperty("workerModel");
  });

  it("saves a bot of an engine the console does not know without changing it", async () => {
    const sent = serveDeclaration(3, {
      ...object,
      spec: {
        ...object.spec,
        agent: { ...object.spec.agent, harness: "another-engine" },
      },
    });
    const form = renderForm({ ...declared, harness: "another-engine" });

    await userEvent.setup().click(form.getByRole("button", { name: "Save" }));

    await form.findByRole("status");
    expect(sent).toMatchObject([
      {
        object: {
          spec: {
            agent: {
              harness: "another-engine",
              workerModel: "claude-sonnet-4-5",
            },
          },
        },
      },
    ]);
  });

  it("drops the other accounts where the engine changes and the routes are unknown", async () => {
    const sent = serveDeclaration();
    const user = userEvent.setup();
    const form = renderForm(
      {
        ...declared,
        auth: "apiKey",
        model: "gpt-5",
        accounts: ["anthropic", "spare"],
      },
      null,
    );

    await user.selectOptions(form.getByLabelText("Engine"), "codex");
    await user.clear(form.getByLabelText("Model route"));
    await user.type(form.getByLabelText("Model route"), "openai");
    await user.click(form.getByRole("button", { name: "Save" }));

    await form.findByRole("status");
    expect(sent).toMatchObject([
      { object: { spec: { agent: { accounts: ["openai"] } } } },
    ]);
  });

  it("writes nothing where the declaration's generation moved, and offers to reload", async () => {
    const sent = serveDeclaration(4);
    const form = renderForm();

    await save(form);

    expect(await form.findByRole("alert")).toHaveTextContent(
      "Someone else changed this bot.",
    );
    expect(form.getByRole("link", { name: "Reload" })).toHaveAttribute(
      "href",
      `/console/orgs/acme/agents/${BOT}?tab=settings`,
    );
    expect(sent).toEqual([]);
  });

  it("says the server's refusal", async () => {
    serveDeclaration();
    server.use(
      http.put(DECLARATION, () =>
        problem(403, "permission_denied", "not allowed to place"),
      ),
    );
    const form = renderForm();

    await save(form);

    expect(await form.findByRole("alert")).not.toBeEmptyDOMElement();
    expect(form.queryByRole("status")).not.toBeInTheDocument();
  });
});

describe("the settings tab of a bot's page", () => {
  function renderPage() {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/installations`, () =>
        HttpResponse.json([{ ...botConnectorInstallation, botHosting: true }]),
      ),
    );
    return renderServerComponent(
      AgentPage({ params: Promise.resolve({ org: "acme", agent: BOT }) }),
      { wrapper: TooltipProvider },
    );
  }

  it("shows the size of the bot's own workspace, folded", async () => {
    serveDeclaration(3, sizedObject);
    await renderPage();

    await userEvent
      .setup()
      .click(screen.getByRole("tab", { name: "Edit settings" }));

    const memory = screen.getByLabelText("Memory");
    expect(memory).toHaveValue("4Gi");
    expect(memory.closest("details")).not.toHaveAttribute("open");
    expect(screen.getByLabelText("CPU")).toHaveValue("");
    expect(screen.getByLabelText("CPU")).toHaveAttribute(
      "placeholder",
      "The cluster's default",
    );
  });

  it("shows the current settings and nothing else the declaration holds", async () => {
    serveDeclaration();
    await renderPage();

    await userEvent
      .setup()
      .click(screen.getByRole("tab", { name: "Edit settings" }));

    expect(screen.queryByRole("radio")).not.toBeInTheDocument();
    expect(document.body.innerHTML).not.toContain("hidden-secret");
  });

  it("is not offered for a declaration of a shape it does not know", async () => {
    serveDeclaration(3, {
      ...object,
      spec: { ...object.spec, agent: { auth: "somethingNewer" } },
    });
    await renderPage();

    expect(screen.getByRole("tab", { name: "Overview" })).toBeInTheDocument();
    expect(
      screen.queryByRole("tab", { name: "Edit settings" }),
    ).not.toBeInTheDocument();
  });

  it("is not offered where placing the bot is denied", async () => {
    serveDeclaration();
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:bot.place" ? "deny" : "allow",
      ),
    );
    await renderPage();

    expect(screen.getByRole("tab", { name: "Overview" })).toBeInTheDocument();
    expect(
      screen.queryByRole("tab", { name: "Edit settings" }),
    ).not.toBeInTheDocument();
  });
});

describe("a declared bot's computer size", () => {
  const sized = { ...declared, size: { memory: "4Gi", disk: "20Gi" } };

  function written(sent: unknown[]) {
    return (sent[0] as { object: typeof sizedObject }).object.spec.workspaces;
  }

  async function save(values: Record<string, string>) {
    const sent = serveDeclaration(3, sizedObject);
    const form = renderForm(sized);
    const user = userEvent.setup();
    for (const [label, value] of Object.entries(values)) {
      const field = form.getByLabelText(label);
      await user.clear(field);
      if (value !== "") await user.type(field, value);
    }
    await user.click(form.getByRole("button", { name: "Save" }));
    return { sent, form };
  }

  it("writes what is filled and takes an emptied one off", async () => {
    const { sent, form } = await save({ CPU: "500m", Memory: "" });

    await form.findByRole("status");
    expect(written(sent)).toEqual([
      {
        name: "main",
        template: {
          lifetime: "Bot",
          resources: { cpu: "500m", disk: "20Gi" },
        },
      },
    ]);
  });

  it("leaves no resources where all are emptied", async () => {
    const { sent, form } = await save({ Memory: "", Storage: "" });

    await form.findByRole("status");
    expect(written(sent)).toEqual([
      { name: "main", template: { lifetime: "Bot" } },
    ]);
  });

  it.each(["0", "4 GB", "-1"])("writes nothing for %j", async (value) => {
    const { sent, form } = await save({ Memory: value });

    expect(await form.findByRole("alert")).toHaveTextContent("the size");
    expect(sent).toEqual([]);
  });

  it("offers none where the workspace has no template of its own", () => {
    const form = renderForm();

    expect(form.queryByLabelText("Memory")).toBeNull();
  });
});
