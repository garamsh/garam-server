import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import InstancePage from "@/app/console/orgs/[org]/connectors/services/[app]/[instance]/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import {
  API_URL,
  answerPermissionChecks,
  botConnectorInstallation,
  fieldBot,
  fieldBotKey,
} from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", async () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () =>
    "/console/orgs/acme/connectors/services/garam-bot-connector/i-1a2b3c",
  useRouter: () => ({ refresh: () => {} }),
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
}));

const INSTANCE = `${API_URL}/v1/orgs/acme/installations/garam-bot-connector/instances/i-1a2b3c`;

function renderPage(tab?: string) {
  window.history.replaceState(null, "", tab ? `?tab=${tab}` : "?");
  return renderServerComponent(
    InstancePage({
      params: Promise.resolve({
        org: "acme",
        app: "garam-bot-connector",
        instance: "i-1a2b3c",
      }),
    }),
    { wrapper: TooltipProvider },
  );
}

function fact(term: string) {
  return screen.getByText(term, { selector: "dt" })
    .nextElementSibling as HTMLElement;
}

describe("cluster page", () => {
  it("titles the page with its name and offers its identifier to copy, with no GRN", async () => {
    const { container } = await renderPage();

    expect(
      screen.getByRole("heading", { level: 1, name: "Field bot" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("group", { name: "Identifier" })).toHaveTextContent(
      "i-1a2b3c",
    );
    expect(container.textContent).not.toContain("grn:");
  });

  it("shows the kind as the text it was stored as, and the last contact", async () => {
    server.use(
      http.get(INSTANCE, () =>
        HttpResponse.json({ ...fieldBot, kind: "Anything <b>goes</b> 🚀" }),
      ),
    );

    await renderPage();

    expect(fact("Kind")).toHaveTextContent("Anything <b>goes</b> 🚀");
    expect(fact("Last contact")).not.toHaveTextContent("Never");
    expect(fact("Created")).toHaveTextContent("by Alice");
  });

  it("says never where the cluster has made no contact", async () => {
    server.use(
      http.get(`${INSTANCE}/report`, () =>
        HttpResponse.json({ lastContactAt: null, report: null }),
      ),
    );

    await renderPage();

    expect(fact("Last contact")).toHaveTextContent("Never");
  });

  it("says the connector version the cluster reported", async () => {
    server.use(
      http.get(`${INSTANCE}/report`, () =>
        HttpResponse.json({
          lastContactAt: "2026-11-05T00:00:00Z",
          report: { connector: { version: "1.4.2" }, declarations: [] },
        }),
      ),
    );

    await renderPage();

    expect(fact("Connector version")).toHaveTextContent("1.4.2");
  });

  it("says no connector version where the cluster reported none", async () => {
    server.use(
      http.get(`${INSTANCE}/report`, () =>
        HttpResponse.json({ lastContactAt: null, report: null }),
      ),
    );

    await renderPage();

    expect(fact("Connector version")).toHaveTextContent("Not said");
  });

  it("lists its keys with their state and offers revoking and reissuing", async () => {
    await renderPage("keys");

    const row = within(
      screen.getByRole("table", { name: "Keys" }),
    ).getAllByRole("row")[1];
    expect(row).toHaveTextContent(fieldBotKey.kid.slice(0, 12));
    expect(row).toHaveTextContent("Active");
    expect(
      within(row).getByRole("button", { name: "Revoke" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Reissue registration token" }),
    ).toBeInTheDocument();
  });

  it("says a retiring key's end and a revoked key's, and offers no revoke on the latter", async () => {
    server.use(
      http.get(`${INSTANCE}/keys`, () =>
        HttpResponse.json({
          keys: [
            {
              ...fieldBotKey,
              state: "retiring",
              retiresAt: "2026-11-20T00:00:00Z",
            },
            {
              ...fieldBotKey,
              kid: "other-kid-0123456789",
              state: "revoked",
              revokedAt: "2026-11-05T00:00:00Z",
            },
          ],
        }),
      ),
    );

    await renderPage("keys");

    const rows = screen.getAllByRole("row");
    expect(rows[1]).toHaveTextContent("Retiring");
    expect(rows[1]).toHaveTextContent("until");
    expect(rows[2]).toHaveTextContent("Revoked");
    expect(
      within(rows[2]).queryByRole("button", { name: "Revoke" }),
    ).not.toBeInTheDocument();
  });

  it("leaves reissuing, revoking and deleting out for a caller the server denies them", async () => {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:instance.reissue" || action === "iam:instance.delete"
          ? "deny"
          : "allow",
      ),
    );

    await renderPage("keys");

    expect(
      screen.queryByRole("button", { name: "Reissue registration token" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Revoke" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Delete cluster" }),
    ).not.toBeInTheDocument();
  });

  it("revokes a key after asking", async () => {
    const revoked: string[] = [];
    server.use(
      http.delete(`${INSTANCE}/keys/:kid`, ({ params }) => {
        revoked.push(String(params.kid));
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const user = userEvent.setup();
    await renderPage("keys");

    await user.click(await screen.findByRole("button", { name: "Revoke" }));
    const dialog = within(
      screen.getByRole("alertdialog", { name: "Revoke this key?" }),
    );
    expect(revoked).toEqual([]);
    await user.click(dialog.getByRole("button", { name: "Revoke key" }));

    expect(await screen.findByRole("status")).toHaveTextContent("Revoked");
    expect(revoked).toEqual([fieldBotKey.kid]);
  });

  it("reissues the registration token and shows it once", async () => {
    server.use(
      http.post(`${INSTANCE}/registration-token`, () =>
        HttpResponse.json({
          registrationToken: "fresh-token-once",
          expiresAt: "2026-11-03T09:00:00Z",
        }),
      ),
    );
    const user = userEvent.setup();
    await renderPage("keys");

    await user.click(
      await screen.findByRole("button", { name: "Reissue registration token" }),
    );
    const ask = within(screen.getByRole("alertdialog"));
    expect(
      ask.getByText(/every key Field bot holds is withdrawn/),
    ).toBeInTheDocument();
    await user.click(ask.getByRole("button", { name: "Reissue token" }));

    const reveal = await screen.findByRole("alertdialog", {
      name: "Registration token",
    });
    expect(reveal).toHaveTextContent("fresh-token-once");
    await user.click(within(reveal).getByRole("checkbox"));
    await user.click(within(reveal).getByRole("button", { name: "Done" }));
    expect(screen.queryByText("fresh-token-once")).not.toBeInTheDocument();
  });
});

describe("cluster page, declared bots", () => {
  const declaration = (id: string, name: string, kind = "Bot") => ({
    id,
    instance: fieldBot.grn,
    generation: 2,
    object: { kind, metadata: { name, namespace: "bots" } },
    createdAt: "2026-11-04T08:00:00Z",
    updatedAt: "2026-11-05T08:00:00Z",
  });

  function declare(...declarations: ReturnType<typeof declaration>[]) {
    server.use(
      http.get(`${INSTANCE}/declarations`, () =>
        HttpResponse.json({ declarations }),
      ),
    );
  }

  function availability(status: string, reason: string) {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots/:bot/availability`, () =>
        HttpResponse.json({ status, reason }),
      ),
    );
  }

  function botRow(name: string) {
    return within(screen.getByRole("table", { name: "Bots" })).getByRole(
      "row",
      { name: new RegExp(name) },
    );
  }

  it("lists each declared bot by name with its state, and no other object or identifier", async () => {
    declare(
      declaration("decl-1", "scout"),
      declaration("decl-2", "shared-disk", "Workspace"),
    );
    availability("True", "Available");

    await renderPage("bots");

    expect(botRow("scout")).toHaveTextContent("On");
    expect(botRow("scout")).toHaveTextContent("Reporting normally.");
    const table = screen.getByRole("table", { name: "Bots" });
    expect(table).not.toHaveTextContent("shared-disk");
    expect(table).not.toHaveTextContent("decl-1");
    expect(within(table).queryByRole("button", { name: /stop|delete/i })).toBe(
      null,
    );
  });

  it.each([
    ["False", "Starting", "Starting", "Field bot is starting it."],
    [
      "False",
      "Queued",
      "Starting",
      "Waiting in Field bot's queue for a machine.",
    ],
    ["False", "Stopped", "Stopped", "Stopped on Field bot."],
    [
      "False",
      "Paused",
      "Stopped",
      "Someone stopped it. Messages wait until it is started again.",
    ],
    [
      "False",
      "DiskFull",
      "Stopped",
      "Stopped on Field bot: it filled its disk.",
    ],
    ["False", "Failed", "Not responding", "It cannot take a message."],
    [
      "False",
      "BotInvalid",
      "Setup failed",
      "Field bot could not set up this bot.",
    ],
    [
      "False",
      "NotFromGaram",
      "Stopped",
      "garam did not make this bot. It does not run.",
    ],
    [
      "Unknown",
      "PlaceUnreachable",
      "Cluster offline",
      "Field bot has stopped contacting garam.",
    ],
    [
      "Unknown",
      "NotReported",
      "No report yet",
      "Field bot has not reported on it.",
    ],
    [
      "Unknown",
      "ReportStale",
      "Not responding",
      "No recent report from Field bot.",
    ],
  ])("says %s %s as %s", async (status, reason, word, sentence) => {
    declare(declaration("decl-1", "scout"));
    availability(status, reason);

    await renderPage("bots");

    expect(botRow("scout")).toHaveTextContent(word);
    expect(botRow("scout")).toHaveTextContent(sentence);
  });

  it.each([
    [2, "Setup failed"],
    [1, "On"],
  ])(
    "reads a refused outcome of generation %i against the generation declared",
    async (generation, word) => {
      declare(declaration("decl-1", "scout"));
      availability("True", "Available");
      server.use(
        http.get(`${INSTANCE}/report`, () =>
          HttpResponse.json({
            lastContactAt: "2026-11-10T08:00:00Z",
            report: {
              declarations: [
                { id: "decl-1", generation, outcome: "namespaceNotWatched" },
              ],
            },
          }),
        ),
      );

      await renderPage("bots");

      expect(botRow("scout")).toHaveTextContent(word);
    },
  );

  it("says a refused bot could not be set up and names no plan", async () => {
    declare(declaration("decl-1", "scout"));
    availability("Unknown", "NotReported");
    server.use(
      http.get(`${INSTANCE}/report`, () =>
        HttpResponse.json({
          lastContactAt: "2026-11-10T08:00:00Z",
          report: {
            declarations: [{ id: "decl-1", generation: 2, outcome: "refused" }],
          },
        }),
      ),
    );

    await renderPage("bots");

    expect(botRow("scout")).toHaveTextContent(
      "Field bot could not set up this bot.",
    );
    expect(botRow("scout")).not.toHaveTextContent(/plan/i);
  });

  it.each([
    [403, "You are not shown its state."],
    [404, "Its state could not be read."],
  ])(
    "keeps the list where a bot's state answers %i",
    async (status, sentence) => {
      declare(declaration("decl-1", "scout"));
      server.use(
        http.get(`${API_URL}/v1/orgs/acme/bots/decl-1/availability`, () =>
          HttpResponse.json({ code: "x", message: "x" }, { status }),
        ),
      );

      await renderPage("bots");

      expect(botRow("scout")).toHaveTextContent("Not checked");
      expect(botRow("scout")).toHaveTextContent(sentence);
    },
  );

  it("says none is declared on an app that hosts bots", async () => {
    server.use(
      http.get(
        `${API_URL}/v1/orgs/acme/installations/garam-bot-connector`,
        () =>
          HttpResponse.json({ ...botConnectorInstallation, botHosting: true }),
      ),
    );

    await renderPage("bots");

    expect(screen.getByText("No bot yet.")).toBeInTheDocument();
  });

  it("has no Bots tab where the app hosts none and none is declared", async () => {
    await renderPage();

    expect(screen.queryByRole("tab", { name: "Bots" })).toBeNull();
  });

  it("says the list is refused rather than showing it empty", async () => {
    server.use(
      http.get(
        `${API_URL}/v1/orgs/acme/installations/garam-bot-connector`,
        () =>
          HttpResponse.json({ ...botConnectorInstallation, botHosting: true }),
      ),
      http.get(`${INSTANCE}/declarations`, () =>
        HttpResponse.json({ code: "x", message: "x" }, { status: 403 }),
      ),
    );

    await renderPage("bots");

    expect(screen.queryByText(/No bot declared/)).toBeNull();
    expect(screen.getByRole("tab", { name: "Bots" })).toBeInTheDocument();
  });
});
