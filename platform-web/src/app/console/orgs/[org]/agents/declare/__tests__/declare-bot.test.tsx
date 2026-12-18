import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { DeclareBotForm } from "@/app/console/orgs/[org]/agents/declare/_components/declare-bot-form";
import DeclareBotPage from "@/app/console/orgs/[org]/agents/declare/page";
import type { BotPlace, ModelKey } from "@/features/orgs";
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

const DECLARATIONS = `${API_URL}/v1/orgs/acme/installations/default-cluster/instances/i-default/declarations`;

const defaultCluster: BotPlace = {
  installation: "default-cluster",
  instance: "i-default",
  name: "garam",
  defaultCluster: true,
};

const claude: ModelKey = {
  name: "claude",
  cluster: "default",
  provider: "anthropic",
  allowedModels: ["claude-sonnet-4-5", "claude-opus-4-5"],
  limits: { requestsPerMinute: 0, tokensPerDay: 0 },
  binding: "mk-0123456789abcdef0123456789abcdef01234567",
  keyId: "k",
  createdAt: "2026-12-14T00:00:00Z",
  updatedAt: "2026-12-14T00:00:00Z",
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
      <DeclareBotForm org="acme" places={[defaultCluster]} keys={[]} />,
    );
    const form = within(container);

    expect(form.getByText(NO_ROUTE)).toBeInTheDocument();
    expect(form.getByRole("radio", { name: /API key/ })).toBeChecked();
    const submit = form.getByRole("button", { name: "Declare bot" });
    expect(submit).toBeDisabled();
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Role"), "Answers questions");
    await user.click(submit);
    expect(sent).toEqual([]);
  });

  it("declares the bot with an API key and the model route it picked", async () => {
    const sent = recordDeclarations();
    const user = userEvent.setup();
    const { container } = render(
      <DeclareBotForm org="acme" places={[defaultCluster]} keys={[claude]} />,
    );
    const form = within(container);

    expect(form.queryByText(NO_ROUTE)).not.toBeInTheDocument();
    expect(form.getByLabelText("Model")).toHaveValue("claude-sonnet-4-5");
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Role"), "Answers questions");
    await user.click(form.getByRole("button", { name: "Declare bot" }));

    expect(await form.findByRole("status")).toHaveTextContent(
      "helper is declared.",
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
          },
        },
      },
    ]);
  });

  it("offers no key of another model API and blocks the engine it does not serve", async () => {
    const user = userEvent.setup();
    const { container } = render(
      <DeclareBotForm org="acme" places={[defaultCluster]} keys={[claude]} />,
    );
    const form = within(container);
    await user.selectOptions(form.getByLabelText("Engine"), "codex");

    expect(
      form.getByText(/No model key of this organization is for codex/),
    ).toBeInTheDocument();
    expect(form.getByRole("button", { name: "Declare bot" })).toBeDisabled();
  });

  it("declares a subscription bot with no route, only when the person picks it", async () => {
    const sent = recordDeclarations();
    const user = userEvent.setup();
    const { container } = render(
      <DeclareBotForm org="acme" places={[defaultCluster]} keys={[]} />,
    );
    const form = within(container);
    await user.click(form.getByRole("radio", { name: /Subscription/ }));

    expect(form.queryByText(NO_ROUTE)).not.toBeInTheDocument();
    await enter(user, form.getByLabelText("Name"), "pairing");
    await enter(user, form.getByLabelText("Role"), "Pairs with a person");
    await user.click(form.getByRole("button", { name: "Declare bot" }));

    await form.findByRole("status");
    expect(sent).toEqual([
      {
        object: expect.objectContaining({
          spec: {
            persona: { role: "Pairs with a person" },
            agent: { harness: "claude-code", auth: "subscription" },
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
      <DeclareBotForm org="acme" places={[defaultCluster]} keys={null} />,
    );
    const form = within(container);
    expect(form.queryByText(NO_ROUTE)).not.toBeInTheDocument();
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Role"), "Answers questions");
    await enter(user, form.getByLabelText("Model route"), "claude");
    await enter(user, form.getByLabelText("Model"), "claude-sonnet-4-5");
    await user.click(form.getByRole("button", { name: "Declare bot" }));

    // The notice before the form, with its way to the model keys, not a
    // bare refusal beside the button.
    expect(await form.findByRole("status")).toHaveTextContent(NO_ROUTE);
    expect(form.queryByRole("alert")).not.toBeInTheDocument();
    expect(
      form.getByRole("link", { name: "Model keys in settings" }),
    ).toHaveAttribute("href", "/console/orgs/acme/settings");
  });

  it("words the notice in Korean", () => {
    const { container } = render(
      <LocaleProvider locale="ko">
        <DeclareBotForm org="acme" places={[defaultCluster]} keys={[]} />
      </LocaleProvider>,
    );
    expect(container).toHaveTextContent(
      "클러스터에 모델 경로와 키를 먼저 등록하세요",
    );
  });

  it("asks the namespace on a cluster other than the default one", async () => {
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
    const field: BotPlace = {
      installation: "garam-bot-connector",
      instance: "i-1a2b3c",
      name: "Field bot",
      defaultCluster: false,
    };
    const { container } = render(
      <DeclareBotForm org="acme" places={[field]} keys={[]} />,
    );
    const form = within(container);
    expect(form.queryByText(NO_ROUTE)).not.toBeInTheDocument();
    await enter(user, form.getByLabelText("Namespace"), "bots");
    await enter(user, form.getByLabelText("Name"), "helper");
    await enter(user, form.getByLabelText("Role"), "Answers questions");
    await enter(user, form.getByLabelText("Accounts"), "team-key, spare");
    await user.click(form.getByRole("button", { name: "Declare bot" }));

    expect(await form.findByRole("alert")).toBeInTheDocument();
    expect(sent).toEqual([
      {
        object: expect.objectContaining({
          metadata: { namespace: "bots", name: "helper" },
          spec: {
            persona: { role: "Answers questions" },
            agent: {
              harness: "claude-code",
              accounts: ["team-key", "spare"],
              auth: "apiKey",
              paidKeys: true,
            },
          },
        }),
      },
    ]);
  });
});

describe("the declare-a-bot page", () => {
  function params(org: string) {
    return { params: Promise.resolve({ org }) };
  }

  it("opens on the default cluster and blocks a bot where the organization holds no model key", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/installations`, () =>
        HttpResponse.json([
          { ...botConnectorInstallation, botHosting: true },
          {
            ...botConnectorInstallation,
            grn: "grn:acme/iam/installation/default-cluster",
            botHosting: true,
          },
        ]),
      ),
      http.get(
        `${API_URL}/v1/orgs/acme/installations/default-cluster/instances`,
        () =>
          HttpResponse.json([
            {
              ...fieldBot,
              grn: "grn:acme/iam/instance/i-default",
              name: "garam",
              defaultCluster: true,
            },
          ]),
      ),
      http.get(`${API_URL}/v1/orgs/acme/model-keys`, () =>
        HttpResponse.json({ keys: [] }),
      ),
    );

    await renderServerComponent(DeclareBotPage(params("acme")));

    expect(
      screen.getByRole("heading", { level: 1, name: "Declare a bot" }),
    ).toBeInTheDocument();
    expect(screen.getByLabelText("Cluster")).toHaveDisplayValue(
      "garam (default cluster)",
    );
    expect(screen.getByText(NO_ROUTE)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Declare bot" })).toBeDisabled();
  });

  it("says no place hosts bots rather than offering a form", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/model-keys`, () =>
        HttpResponse.json({ keys: [] }),
      ),
    );

    await renderServerComponent(DeclareBotPage(params("acme")));

    expect(
      screen.getByText(/No cluster of this organization hosts bots yet/),
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Declare bot" })).toBeNull();
  });
});
