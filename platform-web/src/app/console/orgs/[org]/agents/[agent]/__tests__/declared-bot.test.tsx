import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import AgentPage from "@/app/console/orgs/[org]/agents/[agent]/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import {
  API_URL,
  answerPermissionChecks,
  botConnectorInstallation,
  fieldBot,
} from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", async () => ({
  useRouter: () => ({ refresh: () => {}, replace: () => {} }),
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () => "/console/orgs/acme/agents/decl-0123456789abcdef",
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
}));

const BOT = "decl-0123456789abcdef";
const ORG = `${API_URL}/v1/orgs/acme`;

/** A bot declared on a cluster that no report names, and what is read of it. */
function serveDeclared({
  auth = "subscription",
  words = {},
  availability = { status: "Unknown", reason: "NotReported" },
}: {
  auth?: string;
  /** Members of the declaration's spec beside its agent. */
  words?: Record<string, string>;
  availability?: { status: string; reason: string };
} = {}) {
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
      HttpResponse.json(availability),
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
            spec: { agent: { harness: "claude-code", auth }, ...words },
          },
          createdAt: "2026-12-17T00:00:00Z",
          updatedAt: "2026-12-17T00:00:00Z",
        }),
    ),
  );
}

const PLACE = `${ORG}/installations/garam-bot-connector/instances/i-1a2b3c`;

/** The cluster's report of the bot's setup, and the setup's generation. */
function serveOutcome(outcome: string, generation = 1) {
  server.use(
    http.get(`${PLACE}/report`, () =>
      HttpResponse.json({
        lastContactAt: "2026-12-17T00:00:00Z",
        report: {
          declarations: [
            {
              id: BOT,
              generation,
              outcome,
              message: "the ownership marker is malformed",
            },
          ],
        },
      }),
    ),
    http.get(`${PLACE}/declarations`, () =>
      HttpResponse.json({
        declarations: [
          {
            id: BOT,
            instance: "grn:acme/iam/instance/i-1a2b3c",
            generation: 1,
            object: { kind: "Bot", metadata: { name: "g10-bot" } },
            createdAt: "2026-12-17T00:00:00Z",
            updatedAt: "2026-12-17T00:00:00Z",
          },
        ],
      }),
    ),
  );
}

function renderAgent(
  tab?: string,
  agent = BOT,
  given?: Record<string, string>,
) {
  const query = new URLSearchParams(given);
  if (tab) query.set("tab", tab);
  window.history.replaceState(null, "", `?${query}`);
  return renderServerComponent(
    AgentPage({
      params: Promise.resolve({ org: "acme", agent }),
      // The page takes none; one that read it would be given these.
      ...{ searchParams: Promise.resolve(given ?? {}) },
    }),
    { wrapper: TooltipProvider },
  );
}

/** The header's name and the line under it: the state and the place. */
function header() {
  return screen.getByRole("heading", { level: 1 }).parentElement!;
}

describe("the page of a declared bot no report names", () => {
  it("shows and gives nothing that an address names", async () => {
    serveDeclared();
    await renderAgent(undefined, BOT, {
      missing: "team-notion",
      team: "support",
    });

    expect(screen.queryByText(/did not get/)).toBeNull();
    expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();
  });

  it("opens on its settings tab, with its state and place and nothing a report would say", async () => {
    serveDeclared();
    await renderAgent("settings");

    expect(
      screen.getByRole("heading", { level: 1, name: "g10-bot" }),
    ).toBeVisible();
    expect(screen.getByRole("tab", { name: "Settings" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    expect(header()).toHaveTextContent("No report yet");
    expect(header()).toHaveTextContent("Lab cluster");
    expect(screen.queryByRole("tab", { name: "Execution" })).toBeNull();
    expect(screen.queryByText("Generation")).toBeNull();
  });

  it("offers a message to the bot, and states its model on the overview", async () => {
    serveDeclared();
    await renderAgent();

    expect(screen.getByRole("link", { name: "Message" })).toHaveAttribute(
      "href",
      expect.stringContaining("/chat"),
    );
    expect(screen.getByRole("region", { name: "Model" })).toHaveTextContent(
      "Claude Code’s own",
    );
  });

  it("offers no message where iam:chat.post is denied", async () => {
    serveDeclared();
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:chat.post" ? "deny" : "allow",
      ),
    );
    await renderAgent();

    expect(screen.queryByRole("link", { name: "Message" })).toBeNull();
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
    expect(screen.queryByRole("tab", { name: "Settings" })).toBeNull();
  });

  /** The items of the bot's menu, by their words. */
  async function menuOf() {
    const user = userEvent.setup();
    await user.click(
      screen.getByRole("button", { name: "More actions for g10-bot" }),
    );
    return { user, items: screen.getAllByRole("menuitem") };
  }

  it("stops a running bot, after saying what follows", async () => {
    serveDeclared({ availability: { status: "True", reason: "Available" } });
    let stops = 0;
    server.use(
      http.post(`${ORG}/bots/${BOT}/stop`, () => {
        stops += 1;
        return new HttpResponse(null, { status: 204 });
      }),
    );
    await renderAgent();
    const { user, items } = await menuOf();
    expect(items.map((item) => item.textContent)).toEqual(["Stop…"]);
    await user.click(items[0]);

    const dialog = within(
      screen.getByRole("alertdialog", { name: "Stop g10-bot?" }),
    );
    expect(
      dialog.getByText(/messages wait until someone starts it again/),
    ).toBeVisible();
    expect(stops).toBe(0);
    await user.click(dialog.getByRole("button", { name: "Stop" }));

    expect(
      await screen.findByText("Asked g10-bot to stop."),
    ).toBeInTheDocument();
    expect(stops).toBe(1);
  });

  it.each([
    [
      "its declaration is stopped, before its place says so",
      { workspaceStop: "2027-01-01T00:00:10Z" },
      { status: "True", reason: "Available" },
      "Start again…",
    ],
    [
      "a start in the stop's second leaves it stopped",
      {
        workspaceStop: "2027-01-01T00:00:10Z",
        workspaceStart: "2027-01-01T00:00:10Z",
      },
      { status: "False", reason: "Paused" },
      "Start again…",
    ],
    [
      "a later start ended the stop, which its place still reports",
      {
        workspaceStop: "2027-01-01T00:00:10Z",
        workspaceStart: "2027-01-01T00:00:11Z",
      },
      { status: "False", reason: "Paused" },
      "Stop…",
    ],
    [
      "its place stopped it on its own",
      {},
      { status: "False", reason: "DiskFull" },
      "Start again…",
    ],
  ])(
    "offers what can be asked where %s",
    async (_, words, availability, item) => {
      serveDeclared({ words, availability });
      await renderAgent();
      const { items } = await menuOf();
      expect(items.map((one) => one.textContent)).toEqual([item]);
    },
  );

  it("keeps the stop, inactive with its reason, where placing the bot is denied", async () => {
    serveDeclared();
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:bot.place" ? "deny" : "allow",
      ),
    );
    await renderAgent();
    const { items } = await menuOf();
    expect(items).toHaveLength(1);
    expect(items[0]).toHaveAttribute("aria-disabled", "true");
    expect(items[0]).toHaveAccessibleDescription(
      "You cannot stop or start bots on this cluster.",
    );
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

  it.each(["conflict", "invalid", "refused", "namespaceNotWatched"])(
    "says the setup was not applied, with the cluster's words folded away, on %s",
    async (outcome) => {
      serveDeclared();
      serveOutcome(outcome);
      await renderAgent();

      expect(header()).toHaveTextContent("Setup failed");
      expect(header()).not.toHaveTextContent("No report yet");
      const status = screen.getByRole("region", { name: "Status" });
      const said = within(status).getByText(
        "the ownership marker is malformed",
      );
      expect(said.closest("details")).not.toHaveAttribute("open");
    },
  );

  // The Bot object a connector reports (cluster-connection REP-2), its
  // `Running` condition as the operator writes it.
  function serveRunning(
    status: string,
    reason: string,
    message: string,
    observedGeneration = 3,
  ) {
    serveDeclared();
    serveOutcome("applied");
    server.use(
      http.get(`${PLACE}/report`, () =>
        HttpResponse.json({
          lastContactAt: "2026-12-17T00:00:00Z",
          report: {
            declarations: [{ id: BOT, generation: 1, outcome: "applied" }],
            objects: [
              {
                apiVersion: "bot.garam.sh/v1alpha1",
                kind: "Bot",
                namespace: "org-acme",
                name: "g10-bot",
                uid: "u1",
                owner: "garam",
                generation: 3,
                cluster: "grn:acme/iam/instance/i-1a2b3c",
                declarationId: BOT,
                orphaned: false,
                status: {
                  observedGeneration,
                  conditions: [
                    {
                      type: "Running",
                      status,
                      reason,
                      message,
                      observedGeneration,
                      lastTransitionTime: "2026-12-17T00:00:00Z",
                    },
                  ],
                },
              },
            ],
          },
        }),
      ),
    );
  }

  it("says a bot is working where its cluster reports it running", async () => {
    serveRunning("True", "Running", "The runtime reports the bot running.");
    await renderAgent();

    expect(header()).toHaveTextContent("On");
    expect(header()).toHaveTextContent("Lab cluster");
    expect(header()).not.toHaveTextContent("Offline");
    expect(header()).not.toHaveTextContent("Setup applied");
    // A working bot has nothing more to be told.
    expect(screen.queryByRole("region", { name: "Status" })).toBeNull();
  });

  it("says nothing of a model route for a working bot", async () => {
    serveRunning("True", "Running", "The runtime reports the bot running.");
    // Signs in with a key, and the cluster reports no route.
    server.use(
      http.get(`${PLACE}/declarations/${BOT}`, () =>
        HttpResponse.json({
          id: BOT,
          instance: "grn:acme/iam/instance/i-1a2b3c",
          generation: 3,
          object: {
            kind: "Bot",
            metadata: { namespace: "org-acme", name: "g10-bot" },
            spec: { agent: { harness: "claude-code", auth: "apiKey" } },
          },
          createdAt: "2026-12-17T00:00:00Z",
          updatedAt: "2026-12-17T00:00:00Z",
        }),
      ),
    );
    await renderAgent();

    expect(header()).toHaveTextContent("On");
    // The settings form words its own; this is the status card's.
    expect(
      screen.queryByText("No model route for claude-code on Lab cluster."),
    ).toBeNull();
    expect(screen.queryByRole("region", { name: "Status" })).toBeNull();
  });

  it.each([
    ["Starting", "The runtime has not reported ready yet.", "Starting"],
    ["WaitingForControllerTrust", "No trust bundle yet.", "Starting"],
    ["BotInvalid", "The persona names no role.", "Setup failed"],
    ["Failed", "The runtime exited Error.", "Not responding"],
  ])(
    "reads a Running of False for %s, its words folded away",
    async (reason, message, label) => {
      serveRunning("False", reason, message);
      await renderAgent();

      expect(header()).toHaveTextContent(label);
      const card = screen.getByRole("region", { name: "Status" });
      const said = within(card).getByText(`${reason}: ${message}`);
      expect(said.closest("details")).not.toHaveAttribute("open");
    },
  );

  it("says only that the setup was applied where Running is of an earlier generation", async () => {
    serveRunning("True", "Running", "The runtime reports the bot running.", 2);
    await renderAgent();

    expect(header()).toHaveTextContent("Setup applied");
    expect(header()).not.toHaveTextContent(/\bOn\b/);
  });

  it("ignores a refusal of an earlier generation", async () => {
    serveDeclared();
    serveOutcome("conflict", 0);
    await renderAgent();

    expect(header()).toHaveTextContent("No report yet");
    expect(screen.queryByText(/ownership marker/)).toBeNull();
  });

  it.each([403, 500])(
    "keeps garam's judgement where the cluster's report answers %i",
    async (answer) => {
      serveDeclared();
      server.use(
        http.get(`${PLACE}/report`, () => problem(answer, "internal", "no")),
      );
      await renderAgent();

      expect(header()).toHaveTextContent("No report yet");
    },
  );

  it("says only that the setup was applied where no report says more", async () => {
    serveDeclared();
    serveOutcome("applied");
    await renderAgent();

    expect(header()).toHaveTextContent("Setup applied");
    expect(header()).not.toHaveTextContent("No report yet");
    const status = screen.getByRole("region", { name: "Status" });
    expect(status).toHaveTextContent("Lab cluster applied this bot's setup.");
    expect(status).not.toHaveTextContent("ownership marker");
  });

  // An earlier place in the list, which answers for no declaration.
  function serveEarlierPlace(answer: number) {
    server.use(
      http.get(`${ORG}/installations/garam-bot-connector/instances`, () =>
        HttpResponse.json(
          ["i-first", "i-1a2b3c"].map((id) => ({
            ...fieldBot,
            grn: `grn:acme/iam/instance/${id}`,
            name: id,
          })),
        ),
      ),
      http.get(
        `${ORG}/installations/garam-bot-connector/instances/i-first/declarations/${BOT}`,
        () => problem(answer, "internal", "no"),
      ),
    );
  }

  it.each([403, 500])(
    "reads the settings from the bot's own cluster where an earlier one answers %i",
    async (answer) => {
      serveDeclared();
      serveEarlierPlace(answer);
      await renderAgent("settings");

      expect(screen.getByRole("tab", { name: "Settings" })).toHaveAttribute(
        "aria-selected",
        "true",
      );
      expect(screen.getByLabelText("Engine")).toHaveValue("claude-code");
    },
  );

  it.each([
    [403, "You can't view this bot's settings"],
    [500, "this bot's settings"],
  ])(
    "says the settings were not read where the bot's cluster answers %i",
    async (answer, said) => {
      serveDeclared();
      server.use(
        http.get(`${PLACE}/declarations/${BOT}`, () =>
          problem(answer, "internal", "no"),
        ),
      );
      await renderAgent("settings");

      expect(screen.getByRole("tab", { name: "Settings" })).toHaveAttribute(
        "aria-selected",
        "true",
      );
      expect(
        screen.getByRole("tabpanel", { name: "Settings" }),
      ).toHaveTextContent(said);
    },
  );
});
