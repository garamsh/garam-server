import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { BotProfilePanel } from "@/app/console/_components/bot-profile";
import type { BotProfile } from "@/app/console/_components/bot-profile";
import { openBot } from "@/app/console/orgs/[org]/chat/_components/open-bot-profile";
import {
  lookupAgents,
  lookupChatBots,
  lookupRegisteredBots,
} from "@/features/orgs";
import { translator } from "@/lib/messages";
import {
  API_URL,
  answerPermissionChecks,
  botConnectorInstallation,
  fieldOne,
  reportedAgent,
} from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";
import { TooltipProvider } from "@garam/design/ui/tooltip";

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", () => ({
  usePathname: () => "/console/orgs/acme/agents",
  useRouter: () => ({ refresh: () => {}, push: () => {} }),
}));

// The control service's authority is counted, which is what a re-read
// would mint again.
const minted = vi.hoisted(() => ({ count: 0 }));
vi.mock("@/features/orgs/actions", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/features/orgs/actions")>()),
  mintOperationAuthority: async () => {
    minted.count += 1;
    return { status: "ok", authority: "test-authority" };
  },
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

const REPORTED = "1c3d5e7f90a2b4c6";

const reportedProfile: BotProfile = {
  org: "acme",
  grn: reportedAgent.grn,
  name: "Watson",
  state: { tone: "danger", label: "Setup failed" },
  detail: "Nothing runs it now.",
  place: "cluster",
  placeName: null,
  owner: null,
  chatHref: null,
  clusterMessage: null,
};

/** Draws the panel and waits for what it reads once it opens. */
async function openPanel(profile: BotProfile) {
  const view = render(
    <BotProfilePanel profile={profile} onClose={() => {}} />,
    { wrapper: TooltipProvider },
  );
  await waitFor(() => expect(screen.queryByText("Loading…")).toBeNull(), {
    timeout: 5000,
  });
  return view;
}

/** The panel of the bot declared on a cluster, as Chat opens it. */
async function openDeclared() {
  const [agents, registered, chatBots] = await Promise.all([
    lookupAgents("acme"),
    lookupRegisteredBots("acme"),
    lookupChatBots("acme"),
  ]);
  const open = await openBot("acme", `grn:acme/iam/bot/${BOT}`, "g10-bot", {
    agents,
    registered,
    chatBots,
    t: translator("en"),
  });
  return openPanel(open!.profile);
}

function section(name: string) {
  return screen.getByRole("region", { name });
}

async function openMenu(bot: string) {
  const user = userEvent.setup();
  await user.click(
    screen.getByRole("button", { name: `More actions for ${bot}` }),
  );
  return user;
}

/** Unfolds one of the panel's longer parts. */
async function unfold(title: string) {
  await userEvent.setup().click(screen.getByText(title));
}

describe("the profile of a bot garam holds a report of", () => {
  it("shows its state and where it runs, and no identifier", async () => {
    const { container } = await openPanel(reportedProfile);

    expect(section("Status")).toHaveTextContent("Setup failed");
    expect(section("Status")).toHaveTextContent("Nothing runs it now.");
    expect(container.textContent).not.toContain(REPORTED);
    expect(container.textContent).not.toContain("grn:");
    expect(container.textContent).not.toContain("decl-");
  });

  it("copies the identifier from the menu", async () => {
    const user = userEvent.setup();
    await openPanel(reportedProfile);
    await openMenu("Watson");
    await user.click(screen.getByRole("menuitem", { name: "Copy ID" }));

    expect(await navigator.clipboard.readText()).toBe(REPORTED);
    expect(screen.getByText("ID copied.")).toBeInTheDocument();
  });

  it("offers renaming in the menu, and keeps it inactive with its reason where iam:bot.rename is denied", async () => {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:bot.rename" ? "deny" : "allow",
      ),
    );
    await openPanel(reportedProfile);
    await openMenu("Watson");

    const item = screen.getByRole("menuitem", { name: /Rename/ });
    expect(item).toHaveAttribute("aria-disabled", "true");
    expect(item).toHaveAccessibleDescription(
      "No policy lets you rename this bot.",
    );
  });

  it("lists its events newest first, folded away", async () => {
    await openPanel(reportedProfile);
    await unfold("Events");

    const lines = within(screen.getByText("Events").closest("details")!)
      .getAllByRole("listitem")
      .map((item) => item.textContent ?? "");
    expect(lines).toHaveLength(2);
    expect(lines[0]).toContain("The bot stopped responding");
    expect(lines[1]).toContain("Setup failed");
  });

  it("says the events are not shown where their read is refused", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots/${REPORTED}/events`, () =>
        problem(403, "permission_denied", "refused"),
      ),
    );
    await openPanel(reportedProfile);

    expect(
      screen.getByText("Events are not shown to you."),
    ).toBeInTheDocument();
  });

  it("reads the execution once its part is drawn", async () => {
    const endpoint = "https://control.example.test/garam";
    const hosted = "grn:acme/iam/operator/hosted";
    let reads = 0;
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/operators`, () =>
        HttpResponse.json([
          fieldOne,
          {
            ...fieldOne,
            grn: hosted,
            name: "Hosted",
            controlEndpoint: endpoint,
          },
        ]),
      ),
      http.get(`${API_URL}/v1/orgs/acme/operators/hosted/delegation`, () =>
        HttpResponse.json({
          grantId: "grant-1",
          operatorGrn: hosted,
          controllers: [fieldOne.grn],
          operations: ["iam:bot.execution-read"],
          expiresAt: "2099-01-01T00:00:00Z",
          grantedBy: "grn:root/iam/user/alice",
          grantedAt: "2026-10-01T00:00:00Z",
        }),
      ),
      http.get(`${endpoint}/v1/orgs/acme/agents/:agent/execution`, () => {
        reads += 1;
        return HttpResponse.json({
          desired: { revision: "1", pending: true },
          rendered: null,
          effective: null,
        });
      }),
    );
    minted.count = 0;
    await openPanel(reportedProfile);
    await unfold("Execution");

    expect(await screen.findByText("Revision 1 (pending)")).toBeInTheDocument();
    expect(reads).toBe(1);
    expect(minted.count).toBe(1);
  });

  it("links to no page the caller was refused: an unlisted operators list gets the reason alone", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/operators`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );
    await openPanel(reportedProfile);

    expect(
      screen.getByText(/garam refused to list this organization's operators/),
    ).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /^Open/ })).toBeNull();
  });

  it("folds the two reports away, with the generation garam last activated (#1576)", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
        HttpResponse.json({
          bots: [{ ...reportedAgent, generation: "4" }],
        }),
      ),
    );
    await openPanel(reportedProfile);

    const reports = screen.getByText("Status reports").closest("details")!;
    expect(reports).not.toHaveAttribute("open");
    expect(reports).toHaveTextContent(/Setup on its cluster\s*Failed/);
    expect(reports).toHaveTextContent(/Generation: 4/);
  });
});

describe("the profile of a bot declared on a cluster", () => {
  function screenPlugin(enabled: boolean, state: string) {
    const digest = `sha256:${"a".repeat(64)}`;
    server.use(
      http.get(`${ORG}/plugins`, () => HttpResponse.json({ plugins: [] })),
      http.get(`${ORG}/bot-model-usage`, () =>
        HttpResponse.json({ period: "2026-12", models: [] }),
      ),
      http.get(`${ORG}/bots/${BOT}/plugins`, () =>
        HttpResponse.json({
          plugins: [
            {
              name: "display",
              ref: `registry.garam.sh/mvmd/plugins/display@${digest}`,
              repository: "registry.garam.sh/mvmd/plugins/display",
              version: "1.0.0",
              enabled,
              states: [{ attachment: "main", state }],
            },
          ],
          restartRequired: false,
          pluginsSupported: true,
        }),
      ),
      http.get(`${ORG}/presence`, () =>
        HttpResponse.json({
          entries: [
            {
              who: `grn:acme/iam/bot/${BOT}`,
              status: "online",
              seenAt: "2026-12-19T00:00:00Z",
            },
          ],
        }),
      ),
    );
  }

  it("shows its workspace and engine, its state and place, and nothing a report would say", async () => {
    serveDeclared();
    await openDeclared();

    expect(section("Workspace")).toHaveTextContent("claude-code");
    expect(section("Status")).toHaveTextContent("No report yet");
    expect(section("Status")).toHaveTextContent("Lab cluster");
    expect(screen.queryByText("Execution")).toBeNull();
    expect(screen.queryByRole("region", { name: "Role" })).toBeNull();
    expect(screen.queryByRole("region", { name: "Memory" })).toBeNull();
    expect(
      screen.getByRole("link", { name: "Edit the workspace settings" }),
    ).toHaveAttribute("href", `/console/orgs/acme/agents/${BOT}/settings`);
  });

  it("offers no way to the settings where placing the bot is denied", async () => {
    serveDeclared();
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:bot.place" ? "deny" : "allow",
      ),
    );
    await openDeclared();

    expect(
      screen.queryByRole("link", { name: "Edit the workspace settings" }),
    ).toBeNull();
    await openMenu("g10-bot");
    expect(screen.queryByRole("menuitem", { name: "Settings" })).toBeNull();
    expect(screen.queryByRole("menuitem", { name: /Rename/ })).toBeNull();
  });

  it("says the cluster has no model route for a bot that signs in with a key", async () => {
    serveDeclared({ auth: "apiKey" });
    await openDeclared();

    expect(section("Status")).toHaveTextContent(
      "No model route for claude-code on Lab cluster.",
    );
  });

  it("turns a plugin off with its switch", async () => {
    serveDeclared();
    screenPlugin(true, "Applied");
    let sent: unknown;
    server.use(
      http.put(`${ORG}/bots/${BOT}/plugins`, async ({ request }) => {
        sent = await request.json();
        return HttpResponse.json({
          plugins: [],
          restartRequired: true,
          pluginsSupported: true,
        });
      }),
    );
    await openDeclared();
    await userEvent
      .setup()
      .click(screen.getByRole("switch", { name: "On or off: display" }));

    expect(
      await screen.findByText("Restart to apply the plugin changes."),
    ).toBeInTheDocument();
    expect(JSON.stringify(sent)).toContain('"enabled":false');
  });

  it("offers the screen where the display plugin is on and the bot is running", async () => {
    serveDeclared();
    screenPlugin(true, "Applied");
    await openDeclared();
    expect(screen.getByText("Screen")).toBeInTheDocument();
  });

  it.each([
    [false, "Disabled"],
    [true, "Pulling"],
  ])(
    "offers no screen where the display plugin is %s and %s",
    async (on, state) => {
      serveDeclared();
      screenPlugin(on, state);
      await openDeclared();
      expect(screen.queryByText("Screen")).toBeNull();
    },
  );

  it.each(["conflict", "invalid", "refused", "namespaceNotWatched"])(
    "says the setup was not applied, with the cluster's words folded away, on %s",
    async (outcome) => {
      serveDeclared();
      serveOutcome(outcome);
      await openDeclared();

      const status = screen.getByRole("region", { name: "Status" });
      expect(status).toHaveTextContent("Setup failed");
      expect(status).not.toHaveTextContent("No report yet");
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
    await openDeclared();

    const card = screen.getByRole("region", { name: "Status" });
    expect(card).toHaveTextContent("Working");
    expect(card).toHaveTextContent("Running on Lab cluster.");
    expect(card).not.toHaveTextContent("Setup applied");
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
      await openDeclared();

      const card = screen.getByRole("region", { name: "Status" });
      expect(card).toHaveTextContent(label);
      const said = within(card).getByText(`${reason}: ${message}`);
      expect(said.closest("details")).not.toHaveAttribute("open");
    },
  );

  it("says only that the setup was applied where Running is of an earlier generation", async () => {
    serveRunning("True", "Running", "The runtime reports the bot running.", 2);
    await openDeclared();

    const card = screen.getByRole("region", { name: "Status" });
    expect(card).toHaveTextContent("Setup applied");
    expect(card).not.toHaveTextContent("Working");
  });

  it("ignores a refusal of an earlier generation", async () => {
    serveDeclared();
    serveOutcome("conflict", 0);
    await openDeclared();

    const status = screen.getByRole("region", { name: "Status" });
    expect(status).toHaveTextContent("No report yet");
    expect(status).not.toHaveTextContent("ownership marker");
  });

  it.each([403, 500])(
    "keeps garam's judgement where the cluster's report answers %i",
    async (answer) => {
      serveDeclared();
      server.use(
        http.get(`${PLACE}/report`, () => problem(answer, "internal", "no")),
      );
      await openDeclared();

      expect(screen.getByRole("region", { name: "Status" })).toHaveTextContent(
        "No report yet",
      );
    },
  );

  it("says only that the setup was applied where no report says more", async () => {
    serveDeclared();
    serveOutcome("applied");
    await openDeclared();

    const status = screen.getByRole("region", { name: "Status" });
    expect(status).toHaveTextContent("Setup applied");
    expect(status).toHaveTextContent("Lab cluster applied this bot's setup.");
    expect(status).not.toHaveTextContent("No report yet");
    expect(status).not.toHaveTextContent("ownership marker");
  });
});
