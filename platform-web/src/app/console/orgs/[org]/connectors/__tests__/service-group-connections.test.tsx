import { cleanup, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { ServiceGroup } from "@/app/console/orgs/[org]/connectors/_components/service-group";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { API_URL, answerPermissionChecks } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

const language = vi.hoisted(() => ({ value: "en" as "en" | "ko" }));
vi.mock("@/lib/locale-server", () => ({
  readLocale: async () => language.value,
}));
vi.mock("next/navigation", async (original) => ({
  ...(await original<typeof import("next/navigation")>()),
  useRouter: () => ({ refresh: () => {} }),
}));

const tracker = {
  id: "tracker",
  displayName: "Issue tracker",
  scopes: ["issues:read"],
  hosts: ["api.tracker.example"],
};

const connection = (
  name: string,
  status: "connected" | "reconnect_needed",
  allowList: { allBots: boolean; bots: string[] },
) => ({
  name,
  provider: "tracker",
  scopes: ["issues:read"],
  connectedBy: "grn:root/iam/user/sam",
  connectedAt: "2026-12-13T09:00:00Z",
  status,
  allowList,
});

function answer(connections: unknown[], provider: object = tracker) {
  server.use(
    http.get(`${API_URL}/v1/orgs/acme/apps`, () => HttpResponse.json([])),
    http.get(`${API_URL}/v1/orgs/acme/connections`, () =>
      HttpResponse.json({ connections }),
    ),
    http.get(`${API_URL}/v1/orgs/acme/connection-providers`, () =>
      HttpResponse.json({ providers: [provider] }),
    ),
  );
}

const page = (search: Record<string, string> = {}) =>
  ServiceGroup({
    org: "acme",
    connection: search.connection,
    result: search.result,
    reason: search.reason,
  });

describe("the services group's connections", () => {
  it("lists each connection with its status and the bots it serves, and no token", async () => {
    language.value = "en";
    answer([
      connection("eng-tracker", "connected", { allBots: true, bots: [] }),
      connection("ops-tracker", "reconnect_needed", {
        allBots: false,
        bots: [],
      }),
    ]);

    await renderServerComponent(page());

    const list = screen.getByRole("list", { name: "Services" });
    const [eng, ops] = within(list).getAllByRole("listitem");
    expect(within(eng).getByText("Connected")).toBeInTheDocument();
    // The service is the row's title and the account's name is under it.
    expect(
      within(eng).getByRole("button", { name: "Issue tracker" }),
    ).toHaveAccessibleDescription("eng-tracker, Every bot of the organization");
    expect(within(ops).queryByText("Connected")).toBeNull();
    expect(
      within(ops).getByRole("button", { name: "Connect ops-tracker again" }),
    ).toBeInTheDocument();
    // A service already connected is not offered a second row.
    expect(within(list).getAllByRole("listitem")).toHaveLength(2);
    expect(screen.queryByRole("note")).toBeNull();

    await userEvent.click(
      within(eng).getByRole("button", { name: "Issue tracker" }),
    );
    expect(within(eng).getByText("Former member")).toBeInTheDocument();
    expect(
      within(eng).getByRole("button", { name: "Disconnect eng-tracker" }),
    ).toBeInTheDocument();
    expect(
      within(eng).getByRole("button", { name: "Connect another account" }),
    ).toBeInTheDocument();
  });

  it("offers connecting a service not yet connected, under its own name", async () => {
    language.value = "en";
    answer([]);

    await renderServerComponent(page());
    await userEvent.click(
      screen.getByRole("button", { name: "Connect Issue tracker" }),
    );

    const dialog = screen.getByRole("dialog", {
      name: "Connect Issue tracker",
    });
    expect(within(dialog).getByRole("textbox", { name: "Name" })).toHaveValue(
      "tracker",
    );
  });

  it("leaves a name that only repeats the service's out of the line", async () => {
    language.value = "en";
    answer([connection("tracker", "connected", { allBots: true, bots: [] })]);
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/connection-providers`, () =>
        HttpResponse.json({
          providers: [{ ...tracker, displayName: "Tracker" }],
        }),
      ),
    );

    await renderServerComponent(page());

    expect(
      screen.getByRole("button", { name: "Tracker" }),
    ).toHaveAccessibleDescription("Every bot of the organization");
  });

  it("says an automation cannot use a service taken for a person's work", async () => {
    language.value = "en";
    answer([
      connection("eng-tracker", "connected", { allBots: true, bots: [] }),
    ]);
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/connection-providers`, () =>
        HttpResponse.json({
          providers: [
            { ...tracker, personOnly: true },
            {
              ...tracker,
              id: "named",
              displayName: "Named service",
              attribution: {
                name: "Named",
                url: "https://named.example",
                mark: "n",
              },
            },
          ],
        }),
      ),
    );

    await renderServerComponent(page());
    // A service that asks to be named is not offered.
    expect(screen.queryByText("Named service")).toBeNull();
    expect(screen.queryByText("An automation cannot use it.")).toBeNull();
    await userEvent.click(
      screen.getByRole("button", { name: "Issue tracker" }),
    );

    expect(
      screen.getByText("An automation cannot use it."),
    ).toBeInTheDocument();
  });

  it.each([
    ["everyScope", /asks for everything you can do there/],
    ["chosenThereForEveryone", /holds for everyone of your company there/],
  ])(
    "says before a person leaves what a provider marked %s does there",
    async (mark, said) => {
      language.value = "en";
      answer(
        [
          connection("eng-tracker", "reconnect_needed", {
            allBots: true,
            bots: [],
          }),
        ],
        { ...tracker, [mark]: true },
      );
      const user = userEvent.setup();

      await renderServerComponent(page());

      // Beside the row's own press, and with the row unfolded.
      expect(screen.getAllByText(said)).toHaveLength(1);
      await user.click(screen.getByRole("button", { name: "Issue tracker" }));
      expect(screen.getAllByText(said)).toHaveLength(1);
      await user.click(
        screen.getByRole("button", { name: "Connect another account" }),
      );
      const dialog = await screen.findByRole("dialog");
      expect(within(dialog).getByText(said)).toBeInTheDocument();
    },
  );

  it("says nothing of a consent page for a provider without a mark", async () => {
    language.value = "en";
    answer([]);
    const user = userEvent.setup();

    await renderServerComponent(page());
    await user.click(
      screen.getByRole("button", { name: "Connect Issue tracker" }),
    );

    const dialog = await screen.findByRole("dialog");
    expect(dialog).not.toHaveTextContent(/asks for everything|holds for/);
  });

  it("says how a connect ended when garam sends the browser back", async () => {
    language.value = "en";
    answer([
      connection("eng-tracker", "connected", { allBots: false, bots: [] }),
    ]);

    await renderServerComponent(
      page({ connection: "eng-tracker", result: "connected" }),
    );
    expect(screen.getByText("eng-tracker is connected.")).toBeInTheDocument();
    // Its row opens on the choice of bots the banner asks for.
    expect(
      screen.getByRole("button", { name: "Issue tracker" }),
    ).toHaveAttribute("aria-expanded", "true");
    cleanup();

    await renderServerComponent(
      page({ connection: "eng-tracker", result: "denied" }),
    );
    expect(
      screen.getByText("eng-tracker was not connected."),
    ).toBeInTheDocument();
    cleanup();

    // A result garam never answers says nothing.
    await renderServerComponent(
      page({ connection: "eng-tracker", result: "<b>owned</b>" }),
    );
    expect(screen.queryByText(/owned/)).toBeNull();
  });

  it("says why garam did not take what Slack installed", async () => {
    language.value = "en";
    answer([]);
    await renderServerComponent(
      page({
        connection: "slack",
        result: "failed",
        reason: "slack_workspace_taken",
      }),
    );
    expect(
      screen.getByText(/Another organization has connected this Slack/),
    ).toBeVisible();
    cleanup();

    await renderServerComponent(
      page({ connection: "slack", result: "failed", reason: "made-up" }),
    );
    expect(screen.getByText(/Start again\./)).toBeVisible();
  });

  it("offers no control to a member the server denies the change", async () => {
    language.value = "en";
    answer([
      connection("eng-tracker", "connected", { allBots: true, bots: [] }),
    ]);
    server.use(answerPermissionChecks(() => "deny"));

    await renderServerComponent(page());

    await userEvent.click(
      screen.getByRole("button", { name: "Issue tracker" }),
    );
    expect(screen.getAllByRole("button")).toHaveLength(1);
    expect(screen.queryByRole("radio")).toBeNull();
  });

  it("says a refused read instead of listing nothing", async () => {
    language.value = "en";
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/apps`, () => HttpResponse.json([])),
      http.get(`${API_URL}/v1/orgs/acme/connections`, () =>
        problem(403, "permission_denied", "no"),
      ),
      http.get(`${API_URL}/v1/orgs/acme/connection-providers`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );

    await renderServerComponent(page());

    expect(
      screen.getByText("You can't view this organization's connected services"),
    ).toBeInTheDocument();
    expect(screen.queryByRole("list")).toBeNull();
  });

  it("says of garam's Slack app what it does, and leads to its channels", async () => {
    language.value = "en";
    const slack = {
      id: "slack",
      displayName: "Slack",
      scopes: [],
      hosts: [],
      slackApp: true,
    };
    const sends =
      "garam’s app sends garam the messages of every channel it is invited to.";
    answer([], slack);
    await renderServerComponent(page());
    const user = userEvent.setup();

    const [offered] = screen.getAllByRole("listitem");
    expect(offered).toHaveTextContent("Receives and sends messages");
    await user.click(screen.getByRole("button", { name: "Connect Slack" }));
    expect(
      within(screen.getByRole("dialog")).getByText(sends),
    ).toBeInTheDocument();
    expect(document.body.textContent).not.toMatch(/search/i);
    cleanup();

    answer(
      [
        {
          ...connection("team-slack", "connected", { allBots: true, bots: [] }),
          provider: "slack",
          slackApp: true,
        },
      ],
      slack,
    );
    await renderServerComponent(page());
    const [row] = screen.getAllByRole("listitem");
    expect(row).toHaveTextContent(
      "team-slack, Receives and sends messages, Every bot of the organization",
    );
    expect(within(row).getByRole("link", { name: "Channels" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/connectors/connections/team-slack",
    );
    await user.click(within(row).getByRole("button", { name: "Slack" }));
    expect(within(row).getByText(sends)).toBeInTheDocument();
    // It takes one workspace.
    expect(
      screen.queryByRole("button", { name: "Connect another account" }),
    ).toBeNull();
    expect(
      screen.getByRole("button", { name: "Connect team-slack again" }),
    ).toBeInTheDocument();
  });

  it("leads to no channels from any other service", async () => {
    language.value = "en";
    answer([
      connection("eng-tracker", "connected", { allBots: true, bots: [] }),
    ]);
    await renderServerComponent(page());

    expect(screen.queryByRole("link", { name: "Channels" })).toBeNull();
    expect(screen.queryByText(/Receives and sends/)).toBeNull();
  });

  it("words the page in Korean", async () => {
    language.value = "ko";
    answer([]);

    // The client parts read the language the layout provides.
    await renderServerComponent(page(), {
      wrapper: ({ children }) => (
        <LocaleProvider locale="ko">{children}</LocaleProvider>
      ),
    });

    expect(
      screen.getByRole("heading", { level: 2, name: "서비스" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("list", { name: "서비스" })).toHaveTextContent(
      "Issue tracker",
    );
    expect(
      screen.getByRole("button", { name: "Issue tracker 연결" }),
    ).toBeInTheDocument();
  });
});
