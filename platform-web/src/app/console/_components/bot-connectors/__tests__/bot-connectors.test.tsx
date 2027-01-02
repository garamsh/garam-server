import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { BotConnectors } from "@/app/console/_components/bot-connectors/bot-connectors";
import {
  readBotConnectors,
  type BotConnectorsRead,
} from "@/app/console/_components/bot-connectors/read";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

const BOT = `${API_URL}/v1/orgs/acme/bots/desk`;
const JIMIN = "grn:root/iam/user/jimin";
const SAM = "grn:root/iam/user/sam";

type Ready = Extract<BotConnectorsRead, { status: "ok" }>;

const read = (more: Partial<Ready> = {}): Ready => ({
  status: "ok",
  services: { tracker: "Tracker", chat: "Chat" },
  connections: [
    {
      connection: "tracker",
      provider: "tracker",
      given: true,
      value: "allow",
    },
    { connection: "chat", provider: "chat", given: false },
  ],
  answerer: { settable: true, answerer: { id: SAM, name: "Sam", bot: false } },
  members: [
    { grn: SAM, name: "Sam" },
    { grn: JIMIN, name: "Jimin Lee" },
  ],
  ...more,
});

const show = (value: BotConnectorsRead) =>
  render(
    <LocaleProvider locale="en">
      <BotConnectors org="acme" bot="desk" read={value} />
    </LocaleProvider>,
  );

const row = (name: string) =>
  screen
    .getAllByRole("listitem")
    .find((item) => within(item).queryByText(name))!;

let sent: { method: string; url: string; body: unknown }[] = [];

beforeEach(() => {
  sent = [];
  const record = async ({ request }: { request: Request }) => {
    const text = await request.text();
    sent.push({
      method: request.method,
      url: request.url.slice(BOT.length),
      body: text ? JSON.parse(text) : null,
    });
  };
  server.use(
    http.put(`${BOT}/connections/:name`, async (input) => {
      await record(input);
      return HttpResponse.json({
        connection: "tracker",
        provider: "tracker",
        given: true,
      });
    }),
    http.delete(`${BOT}/connections/:name`, async (input) => {
      await record(input);
      return new HttpResponse(null, { status: 204 });
    }),
    http.put(`${BOT}/answerer`, async (input) => {
      await record(input);
      return HttpResponse.json({ settable: true });
    }),
  );
});

const choose = async (box: string, option: RegExp) => {
  await userEvent.click(screen.getByRole("combobox", { name: box }));
  await userEvent.click(screen.getByRole("option", { name: option }));
};

describe("a bot's connectors", () => {
  it("sets whether a connection asks, and takes it away", async () => {
    show(read());

    await choose("Whether Tracker asks", /Always ask/);
    await waitFor(() =>
      expect(sent).toEqual([
        {
          method: "PUT",
          url: "/connections/tracker",
          body: { value: "ask" },
        },
      ]),
    );

    await userEvent.click(
      screen.getByRole("button", { name: "Remove Tracker" }),
    );
    await waitFor(() =>
      expect(sent.at(-1)).toMatchObject({
        method: "DELETE",
        url: "/connections/tracker",
      }),
    );
  });

  it("gives a connection the bot does not have, allowed at once", async () => {
    show(read());

    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Chat" }));

    await waitFor(() =>
      expect(sent).toEqual([
        { method: "PUT", url: "/connections/chat", body: { value: "allow" } },
      ]),
    );
  });

  it.each([
    [{ unusable: "reconnect_needed" }, "Needs to be reconnected in Connectors"],
    [{ unusable: "blocked" }, "Blocked by a rule"],
    [{ unusable: "a word from later" }, "It cannot be used"],
    [
      { noValue: "shell" },
      "The bot uses it from its shell. It cannot ask first.",
    ],
    [{ noValue: "a word from later" }, /garam cannot ask/],
  ])("says why in place of the choice: %o", (state, words) => {
    show(
      read({
        connections: [
          { connection: "tracker", provider: "tracker", given: true, ...state },
        ],
      }),
    );

    expect(screen.getByText(words)).toBeInTheDocument();
    expect(
      screen.queryByRole("combobox", { name: "Whether Tracker asks" }),
    ).toBeNull();
    expect(
      screen.getByRole("button", { name: "Remove Tracker" }),
    ).toBeInTheDocument();
  });

  it("shows a value it does not know as asking, and says an automation's limit", () => {
    show(
      read({
        connections: [
          {
            connection: "tracker",
            provider: "tracker",
            account: "ops@acme",
            given: true,
            value: "a word from later",
            personOnly: true,
          },
        ],
      }),
    );

    expect(
      screen.getByRole("combobox", { name: "Whether Tracker asks" }),
    ).toHaveTextContent("Always ask");
    expect(within(row("Tracker")).getByText("ops@acme")).toBeInTheDocument();
    expect(
      screen.getByText("An automation cannot use it."),
    ).toBeInTheDocument();
  });

  it("offers neither a service that asks to be named nor a second way to one", async () => {
    show(
      read({
        connections: [
          {
            connection: "named",
            provider: "named",
            given: false,
            attribution: {
              name: "Named",
              url: "https://named.example",
              mark: "n",
            },
          },
          {
            connection: "chat",
            provider: "chat",
            given: false,
            unusable: "same_service",
          },
        ],
      }),
    );

    await userEvent.click(screen.getByRole("button", { name: "Add" }));

    expect(screen.queryByRole("menuitem", { name: /named/i })).toBeNull();
    expect(screen.getByRole("menuitem", { name: /Chat/ })).toHaveAttribute(
      "data-disabled",
    );
  });

  it("asks before another person reads the bot's earlier mail", async () => {
    show(read());

    await choose("Asks go to", /Jimin Lee/);
    const dialog = screen.getByRole("alertdialog");
    expect(dialog).toHaveTextContent(
      "Jimin Lee will also be able to read this bot’s earlier mail.",
    );
    await userEvent.click(
      within(dialog).getByRole("button", { name: "Cancel" }),
    );
    expect(sent).toEqual([]);

    await choose("Asks go to", /Jimin Lee/);
    await userEvent.click(
      within(screen.getByRole("alertdialog")).getByRole("button", {
        name: "Change",
      }),
    );
    await waitFor(() =>
      expect(sent).toEqual([
        { method: "PUT", url: "/answerer", body: { answerer: JIMIN } },
      ]),
    );
  });

  it("names at once where garam says the bot has no email", async () => {
    show(read({ answerer: { settable: true, hasEmail: false } }));

    await choose("Asks go to", /Jimin Lee/);

    await waitFor(() => expect(sent).toHaveLength(1));
    expect(screen.queryByRole("alertdialog")).toBeNull();
  });

  it("offers no choice of person where none can be named, and says nobody answers", () => {
    show(
      read({
        connections: [
          {
            connection: "tracker",
            provider: "tracker",
            given: true,
            value: "ask",
          },
        ],
        answerer: { settable: false },
      }),
    );

    expect(screen.queryByRole("combobox", { name: "Asks go to" })).toBeNull();
    expect(screen.getByText("Nobody")).toBeInTheDocument();
    expect(
      screen.getByText("Nobody is named, so what would be asked is refused."),
    ).toBeInTheDocument();
  });

  it("says a refused change", async () => {
    server.use(
      http.delete(`${BOT}/connections/:name`, () =>
        problem(409, "conflict", "not while it runs"),
      ),
    );
    show(read());

    await userEvent.click(
      screen.getByRole("button", { name: "Remove Tracker" }),
    );

    expect(await screen.findByRole("alert")).toBeInTheDocument();
  });
});

describe("the channels of a bot that has Slack", () => {
  it.each([
    [0, "No channels"],
    [1, "1 channel"],
    [2, "2 channels"],
  ])("are counted under it, %i as %s", (channels, words) => {
    show(read({ slack: { connection: "tracker", channels } }));

    expect(
      within(row("Tracker")).getByRole("link", { name: words }),
    ).toHaveAttribute(
      "href",
      "/console/orgs/acme/connectors/connections/tracker",
    );
  });

  it("are said of no other connection", () => {
    show(read({ slack: { connection: "chat", channels: 2 } }));

    expect(screen.queryByRole("link", { name: "2 channels" })).toBeNull();
  });
});

describe("what a bot's connectors are read from", () => {
  const providers = (list: unknown[]) =>
    http.get(`${API_URL}/v1/orgs/acme/connection-providers`, () =>
      HttpResponse.json({ providers: list }),
    );
  const others = [
    http.get(`${BOT}/answerer`, () => HttpResponse.json({ settable: false })),
    http.get(`${API_URL}/v1/orgs/acme/members`, () => HttpResponse.json([])),
  ];
  const one = { id: "tracker", displayName: "Tracker", scopes: [], hosts: [] };

  it("is nothing for who may not configure the bot, and something for who may", async () => {
    server.use(
      providers([one]),
      ...others,
      http.get(`${BOT}/connections`, () =>
        problem(403, "forbidden", "refused"),
      ),
    );
    expect(await readBotConnectors("acme", "desk")).toBeNull();

    server.use(
      http.get(`${BOT}/connections`, () =>
        HttpResponse.json({ connections: [] }),
      ),
    );
    expect((await readBotConnectors("acme", "desk"))?.status).toBe("ok");
  });

  it("is nothing for a bot garam holds no record of", async () => {
    server.use(
      providers([one]),
      ...others,
      http.get(`${BOT}/connections`, () =>
        problem(404, "not_found", "no such bot"),
      ),
    );

    expect(await readBotConnectors("acme", "desk")).toBeNull();
  });

  it("counts the channels of garam's own Slack app the bot was given", async () => {
    const asked: (string | null)[] = [];
    const has = (given: boolean) =>
      http.get(`${BOT}/connections`, () =>
        HttpResponse.json({
          connections: [
            { connection: "team-slack", provider: "slack", given },
            { connection: "tracker", provider: "tracker", given: true },
          ],
        }),
      );
    const connected = (slackApp?: true) =>
      http.get(`${API_URL}/v1/orgs/acme/connections`, () =>
        HttpResponse.json({
          connections: ["tracker", "team-slack"].map((name) => ({
            name,
            provider: name,
            scopes: [],
            connectedBy: SAM,
            connectedAt: "2027-01-02T09:00:00Z",
            status: "connected",
            allowList: { allBots: true, bots: [] },
            ...(name === "team-slack" && { slackApp }),
          })),
        }),
      );
    const channel = (id: string) => ({
      id,
      channel: { private: true },
      bots: [],
      mayGive: false,
    });
    server.use(
      providers([one]),
      ...others,
      has(true),
      connected(true),
      http.get(`${API_URL}/v1/orgs/acme/slack/channels`, ({ request }) => {
        const { searchParams } = new URL(request.url);
        asked.push(searchParams.get("bot"));
        return HttpResponse.json(
          searchParams.get("pageToken") === "next"
            ? { channels: [channel("c-2")] }
            : { channels: [channel("c-1")], nextPageToken: "next" },
        );
      }),
    );
    const slack = async () => {
      const value = await readBotConnectors("acme", "desk");
      return value?.status === "ok" ? value.slack : undefined;
    };

    expect(await slack()).toEqual({ connection: "team-slack", channels: 2 });
    const desk = "grn:acme/iam/bot/desk";
    expect(asked).toEqual([desk, desk]);

    // Not of one the bot does not have, nor of a service that is not it.
    server.use(has(false));
    expect(await slack()).toBeUndefined();
    server.use(has(true), connected());
    expect(await slack()).toBeUndefined();
    expect(asked).toHaveLength(2);

    server.use(
      connected(true),
      http.get(`${API_URL}/v1/orgs/acme/slack/channels`, () =>
        problem(503, "unavailable", "no answer"),
      ),
    );
    expect(await slack()).toBeUndefined();
  });

  it("is nothing where no service can be connected", async () => {
    server.use(providers([]));

    expect(await readBotConnectors("acme", "desk")).toBeNull();
  });
});
