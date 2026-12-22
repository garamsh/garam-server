import { screen, within } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import AgentPage from "@/app/console/orgs/[org]/agents/[agent]/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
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
vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () => "/console/orgs/acme/agents/decl-0123456789abcdef",
}));

const BOT = "decl-0123456789abcdef";
const ORG = `${API_URL}/v1/orgs/acme`;

/** A bot declared on a cluster that no report names, and what is read of it. */
function serveDeclared({ auth = "subscription" } = {}) {
  server.use(
    http.get(`${ORG}/installations`, () =>
      HttpResponse.json([{ ...botConnectorInstallation, botHosting: true }]),
    ),
    http.get(`${ORG}/plugins`, () => HttpResponse.json({ plugins: [] })),
    http.get(`${ORG}/bot-model-usage`, () => problem(403, "denied", "no")),
    http.get(`${ORG}/chat/bots`, () =>
      HttpResponse.json({
        bots: [
          {
            grn: `grn:acme/iam/bot/${BOT}`,
            name: "g10-bot",
            namespace: "org-acme",
            instance: "grn:acme/iam/instance/i-1a2b3c",
            instanceName: "Lab cluster",
          },
        ],
      }),
    ),
    http.get(`${ORG}/bots/${BOT}/availability`, () =>
      HttpResponse.json({ status: "Unknown", reason: "NotReported" }),
    ),
    http.get(`${ORG}/bots/${BOT}/plugins`, () =>
      problem(404, "not_found", "no"),
    ),
    // The bot has no record, so what reads one answers 404.
    http.get(`${ORG}/bots/${BOT}/events`, () =>
      problem(404, "not_found", "no"),
    ),
    http.get(`${ORG}/model-routes`, () => HttpResponse.json({ routes: [] })),
    http.get(
      `${ORG}/installations/garam-bot-connector/instances/i-1a2b3c/declarations/${BOT}`,
      () =>
        HttpResponse.json({
          id: BOT,
          instance: "grn:acme/iam/instance/i-1a2b3c",
          generation: 1,
          object: {
            kind: "Bot",
            metadata: { namespace: "org-acme", name: "g10-bot" },
            spec: { agent: { harness: "claude-code", auth } },
          },
          createdAt: "2026-12-17T00:00:00Z",
          updatedAt: "2026-12-17T00:00:00Z",
        }),
    ),
  );
}

function renderAgent(tab?: string, agent = BOT) {
  return renderServerComponent(
    AgentPage({
      params: Promise.resolve({ org: "acme", agent }),
      searchParams: Promise.resolve({ tab }),
    }),
    { wrapper: TooltipProvider },
  );
}

describe("the page of a declared bot no report names", () => {
  it("opens on its settings tab, with its state and place and nothing a report would say", async () => {
    serveDeclared();
    await renderAgent("settings");

    expect(
      screen.getByRole("heading", { level: 1, name: "g10-bot" }),
    ).toBeVisible();
    expect(screen.getByRole("tab", { name: "Edit settings" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    const status = screen.getByRole("region", { name: "Status" });
    expect(status).toHaveTextContent("No report yet");
    expect(status).toHaveTextContent("Lab cluster");
    expect(screen.queryByRole("tab", { name: "Execution" })).toBeNull();
    expect(screen.queryByText("Generation")).toBeNull();
    expect(
      screen.queryByRole("button", { name: "More actions for g10-bot" }),
    ).toBeNull();
  });

  it("says the cluster has no model route for a bot that signs in with a key", async () => {
    serveDeclared({ auth: "apiKey" });
    await renderAgent();

    expect(
      within(screen.getByRole("region", { name: "Status" })).getByText(
        "No model route for claude-code on Lab cluster.",
      ),
    ).toBeVisible();
  });

  it("offers no settings tab where placing the bot is denied", async () => {
    serveDeclared();
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:bot.place" ? "deny" : "allow",
      ),
    );
    await renderAgent("settings");

    expect(
      screen.getByRole("heading", { level: 1, name: "g10-bot" }),
    ).toBeVisible();
    expect(screen.queryByRole("tab", { name: "Edit settings" })).toBeNull();
  });

  it("answers 404 where neither list names the identifier", async () => {
    await expect(renderAgent()).rejects.toThrow("NEXT_NOT_FOUND");
  });

  it("answers 404 for what is not an identifier, a whole GRN say", async () => {
    await expect(
      renderAgent(undefined, encodeURIComponent(`grn:acme/iam/bot/${BOT}`)),
    ).rejects.toThrow("NEXT_NOT_FOUND");
  });

  it.each([
    [500, "internal"],
    [403, "permission_denied"],
  ])(
    "does not answer 404 where the cluster bots' read answered %i",
    async (status, code) => {
      server.use(
        http.get(`${ORG}/chat/bots`, () => problem(status, code, "no")),
      );
      await renderAgent();

      expect(
        screen.getByRole("heading", { level: 1, name: "Bot" }),
      ).toBeVisible();
    },
  );
});
