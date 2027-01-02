import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ConsoleCrumbs } from "@/app/console/_components/frame/crumbs";
import ConnectionPage from "@/app/console/orgs/[org]/connectors/connections/[connection]/page";
import type { SlackChannel } from "@/features/orgs";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { API_URL, botConnectorInstallation } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

const language = vi.hoisted(() => ({ value: "en" as "en" | "ko" }));
vi.mock("@/lib/locale-server", () => ({
  readLocale: async () => language.value,
}));
const revalidated = vi.hoisted(() => vi.fn());
vi.mock("next/cache", () => ({ revalidatePath: revalidated }));
vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: () => {
    throw new Error("NEXT_REDIRECT");
  },
  unstable_rethrow: () => {},
  usePathname: () => "/console/orgs/acme/connectors/connections/team-slack",
  useParams: () => ({ org: "acme", connection: "team-slack" }),
  useSearchParams: () => new URLSearchParams(),
  useRouter: () => ({ push: () => {}, prefetch: () => {} }),
  useSelectedLayoutSegments: () => [],
}));

const ORG = `${API_URL}/v1/orgs/acme`;
const grn = (bot: string) => `grn:acme/iam/bot/${bot}`;

const slack = {
  name: "team-slack",
  provider: "slack",
  scopes: [],
  connectedBy: "grn:root/iam/user/sam",
  connectedAt: "2027-01-02T09:00:00Z",
  status: "connected",
  allowList: { allBots: true, bots: [] },
  account: "Seum",
  slackApp: true,
  givenBots: [
    { bot: grn("painter") },
    { bot: grn("desk") },
    { bot: grn("laptop") },
  ],
};

type Bots = SlackChannel["bots"];

const bot = (
  id: string,
  name: string,
  more: Partial<Bots[number]> = {},
): Bots[number] => ({
  bot: { id: grn(id), name, bot: true },
  mayChange: true,
  ...more,
});

const channel = (more: Partial<SlackChannel> = {}): SlackChannel => ({
  id: "c-1",
  channel: { private: false, name: "general" },
  bots: [],
  mayGive: true,
  ...more,
});

let sent: { method: string; path: string; body: unknown }[] = [];

function answer(
  channels: SlackChannel[] | (() => Response),
  connection: object = slack,
) {
  server.use(
    http.get(`${ORG}/connections`, () =>
      HttpResponse.json({ connections: [connection] }),
    ),
    http.get(`${ORG}/connection-providers`, () =>
      HttpResponse.json({
        providers: [
          {
            id: "slack",
            displayName: "Slack",
            scopes: [],
            hosts: [],
            slackApp: true,
          },
        ],
      }),
    ),
    http.get(`${ORG}/slack/channels`, () =>
      typeof channels === "function"
        ? channels()
        : HttpResponse.json({ channels }),
    ),
    http.get(`${ORG}/installations`, () =>
      HttpResponse.json([{ ...botConnectorInstallation, botHosting: true }]),
    ),
    http.get(
      `${ORG}/installations/garam-bot-connector/instances/i-1a2b3c/declarations`,
      () =>
        HttpResponse.json({
          declarations: [
            {
              id: "painter",
              instance: "grn:acme/iam/instance/i-1a2b3c",
              generation: 1,
              object: { kind: "Bot", metadata: { name: "Painter" } },
              createdAt: "2027-01-01T09:00:00Z",
              updatedAt: "2027-01-01T09:00:00Z",
            },
          ],
        }),
    ),
    http.get(`${ORG}/registered-bots`, () =>
      HttpResponse.json({
        bots: [
          {
            grn: grn("laptop"),
            name: "Laptop",
            state: "active",
            owner: { grn: "grn:root/iam/user/sam", name: "Sam" },
            createdAt: "2027-01-01T09:00:00Z",
          },
        ],
      }),
    ),
  );
}

const show = async (name = "team-slack") =>
  renderServerComponent(
    Promise.resolve(
      <LocaleProvider locale={language.value}>
        <ConsoleCrumbs />
        {await ConnectionPage({
          params: Promise.resolve({ org: "acme", connection: name }),
        })}
      </LocaleProvider>,
    ),
  );

const rows = () =>
  within(screen.getByRole("list", { name: /^(Channels|채널)$/ })).getAllByRole(
    "listitem",
  );

async function edit(name = "#general") {
  const user = userEvent.setup();
  await user.click(screen.getByRole("button", { name: `Edit ${name}` }));
  return { user, dialog: within(screen.getByRole("dialog", { name })) };
}

beforeEach(() => {
  language.value = "en";
  sent = [];
  revalidated.mockClear();
  const record = async ({ request }: { request: Request }) => {
    const text = await request.text();
    sent.push({
      method: request.method,
      path: request.url.slice(`${ORG}/slack/channels/`.length),
      body: text ? JSON.parse(text) : null,
    });
    return request.method === "DELETE"
      ? new HttpResponse(null, { status: 204 })
      : HttpResponse.json(channel());
  };
  server.use(
    http.put(`${ORG}/slack/channels/:channel/bots/:bot`, record),
    http.delete(`${ORG}/slack/channels/:channel/bots/:bot`, record),
    http.put(`${ORG}/slack/channels/:channel/unnamed`, record),
  );
});

describe("the page of garam's Slack app", () => {
  it.each([
    [
      "en" as const,
      "Receives and sends messages",
      "Every message of a channel @garam is invited to is sent to garam.",
      "No channels yet. Invite @garam to a channel in Slack.",
    ],
    [
      "ko" as const,
      "메시지를 받고 보냅니다",
      "@garam을 초대한 채널의 메시지는 모두 garam에 전해집니다.",
      "아직 채널이 없습니다. Slack에서 @garam을 채널에 초대해 주세요.",
    ],
  ])("says what it does in %s, and how to begin", async (locale, ...words) => {
    language.value = locale;
    answer([]);

    await show();

    expect(
      screen.getByRole("heading", { level: 1, name: "Slack" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Seum")).toBeInTheDocument();
    for (const each of words)
      expect(screen.getByText(each)).toBeInTheDocument();
    expect(screen.getByRole("navigation").textContent).toContain("Slack");
    expect(document.body.textContent).not.toMatch(/search|검색/i);
  });

  it("is not there for another service, or for a name nobody connected", async () => {
    answer([], { ...slack, slackApp: undefined });
    await expect(show()).rejects.toThrow("NEXT_NOT_FOUND");
    answer([]);
    await expect(show("other")).rejects.toThrow("NEXT_NOT_FOUND");
  });

  it("says each channel's bots, and who answers where none is named", async () => {
    answer([
      channel({
        bots: [bot("desk", "Desk"), bot("painter", "Painter")],
        unnamed: grn("painter"),
      }),
      channel({
        id: "c-2",
        channel: { private: true, name: "plans" },
        bots: [bot("desk", "Desk")],
      }),
      channel({ id: "c-3", channel: { private: false, name: "new" } }),
    ]);

    await show();

    const [general, plans, fresh] = rows();
    expect(general).toHaveTextContent(
      "#generalBots that can be called:Desk, PainterWhen no bot is named:Painter",
    );
    expect(plans).toHaveTextContent("#plans (Private channel)");
    expect(plans).toHaveTextContent("When no bot is named:None");
    expect(fresh).toHaveTextContent("#newBots that can be called:None");
    expect(fresh).not.toHaveTextContent("When no bot is named");
  });

  it.each([
    [
      { channel: { private: true }, whyNot: "not_in_it" },
      "Private channel",
      "비공개 채널",
    ],
    [
      { whyNot: "shared" },
      "#generalShared with another company, so bots cannot be called here",
      "#general다른 회사와 함께 쓰는 채널이라 여기서는 봇을 부를 수 없습니다",
    ],
    [
      { whyNot: "left" },
      "#general@garam is not in this channel any more",
      "#general@garam이 더는 이 채널에 없습니다",
    ],
    [
      { whyNot: "no_answer" },
      "#generalSlack did not answer. Try again in a moment.",
      "#generalSlack이 답하지 않았습니다. 잠시 뒤에 다시 해 주세요.",
    ],
    [
      { whyNot: "a_later_reason" },
      "#generalIt cannot be changed now",
      "#general지금은 바꿀 수 없습니다",
    ],
  ])("offers no change of a channel with %o", async (more, en, ko) => {
    for (const [locale, words] of [
      ["en", en],
      ["ko", ko],
    ] as const) {
      language.value = locale;
      answer([channel({ ...more, mayGive: false })]);
      const { unmount } = await show();
      expect(rows()[0].textContent).toBe(words);
      expect(within(rows()[0]).queryByRole("button")).toBeNull();
      unmount();
    }
  });

  it("gives a channel to a bot that has Slack, and says who reads there", async () => {
    answer([channel({ bots: [bot("desk", "Desk")] })]);
    await show();
    const { user, dialog } = await edit();

    expect(
      dialog.getByText(
        "Guests, and people who join later, can read what a bot writes here. A conversation in a thread lasts 3 days.",
      ),
    ).toBeInTheDocument();
    await user.click(dialog.getByRole("button", { name: "Add" }));
    // The one it has already is not offered again, nor one that runs on
    // its owner's computer, which garam gives no channel.
    expect(
      screen.getAllByRole("menuitem").map((item) => item.textContent),
    ).toEqual(["Painter"]);
    await user.click(screen.getByRole("menuitem", { name: "Painter" }));

    await waitFor(() =>
      expect(sent).toEqual([
        { method: "PUT", path: "c-1/bots/painter", body: null },
      ]),
    );
    await waitFor(() =>
      expect(revalidated).toHaveBeenCalledWith("/console/orgs/acme", "layout"),
    );
  });

  it("offers bots by name", async () => {
    answer([channel()], {
      ...slack,
      givenBots: ["painter", "zoo", "desk"].map((id) => ({ bot: grn(id) })),
    });
    await show();
    const { user, dialog } = await edit();

    await user.click(dialog.getByRole("button", { name: "Add" }));
    expect(
      screen.getAllByRole("menuitem").map((item) => item.textContent),
    ).toEqual(["desk", "Painter", "zoo"]);
  });

  it("offers only bots the reader may configure, by slug where no name was read", async () => {
    server.use(
      http.post(`${ORG}/permission-checks`, async ({ request }) => {
        const { checks } = (await request.json()) as {
          checks: { action: string; resource: { id: string } }[];
        };
        return HttpResponse.json({
          results: checks.map((check) => ({
            ...check,
            decision: check.resource.id === "painter" ? "deny" : "unknown",
          })),
        });
      }),
    );
    answer([channel()]);
    await show();
    const { user, dialog } = await edit();

    await user.click(dialog.getByRole("button", { name: "Add" }));
    expect(
      screen.getAllByRole("menuitem").map((item) => item.textContent),
    ).toEqual(["desk"]);
  });

  it("says where to give Slack when no other bot has it", async () => {
    answer([channel()], { ...slack, givenBots: undefined });
    await show();
    const { dialog } = await edit();

    expect(
      dialog.queryByRole("region", { name: "When no bot is named" }),
    ).toBeNull();
    expect(dialog.queryByRole("button", { name: "Add" })).toBeNull();
    expect(
      dialog.getByText(
        "No other bot of yours that runs on a server has Slack. Give it to a bot in the bot's own settings.",
      ),
    ).toBeInTheDocument();
  });

  it("shows a bot the reader may not configure, and lets them take out none but their own", async () => {
    answer([
      channel({
        bots: [
          bot("desk", "Desk", { unusable: "off" }),
          bot("painter", "Painter", {
            mayChange: false,
            unusable: "not_given",
          }),
          bot("clerk", "Clerk", { unusable: "owner_not_in_it" }),
          bot("guide", "Guide", { unusable: "a_later_reason" }),
        ],
      }),
    ]);
    await show();
    const { user, dialog } = await edit();

    const list = dialog.getByRole("list", { name: "Bots that can be called" });
    expect(
      within(list)
        .getAllByRole("listitem")
        .map((item) => item.textContent),
    ).toEqual([
      "DeskIt is off",
      "PainterIt does not have Slack any more",
      "ClerkIts owner is not in this channel",
      "GuideIt cannot be called now",
    ]);
    expect(dialog.queryByRole("button", { name: "Remove Painter" })).toBeNull();
    await user.click(dialog.getByRole("button", { name: "Remove Desk" }));

    await waitFor(() =>
      expect(sent).toEqual([
        { method: "DELETE", path: "c-1/bots/desk", body: null },
      ]),
    );
  });

  it("picks who answers where no bot is named out of those given, or nobody", async () => {
    answer([
      channel({
        bots: [
          bot("desk", "Desk"),
          bot("painter", "Painter"),
          bot("clerk", "Clerk", { mayChange: false }),
        ],
        unnamed: grn("desk"),
      }),
    ]);
    await show();
    const { user, dialog } = await edit();
    const choose = async (name: string) => {
      await user.click(
        dialog.getByRole("combobox", { name: "When no bot is named" }),
      );
      const offered = screen
        .getAllByRole("option")
        .map((item) => item.textContent);
      await user.click(screen.getByRole("option", { name }));
      return offered;
    };

    expect(await choose("Painter")).toEqual(["None", "Desk", "Painter"]);
    await waitFor(() => expect(sent).toHaveLength(1));
    await choose("None");
    await waitFor(() =>
      expect(sent).toEqual([
        {
          method: "PUT",
          path: "c-1/unnamed",
          body: { bot: grn("painter") },
        },
        { method: "PUT", path: "c-1/unnamed", body: {} },
      ]),
    );
  });

  it.each([
    ["the one bot of a channel", [bot("desk", "Desk")]],
    [
      "one the reader may not configure",
      [bot("desk", "Desk", { mayChange: false }), bot("painter", "Painter")],
    ],
  ])("offers no other pick in the place of %s", async (_, bots) => {
    answer([channel({ bots, unnamed: grn("desk") })]);
    await show();
    const { dialog } = await edit();

    const part = dialog.getByRole("region", { name: "When no bot is named" });
    expect(part).toHaveTextContent("When no bot is namedDesk");
    expect(within(part).queryByRole("combobox")).toBeNull();
  });

  it.each([
    ["slack_channel_not_found", 404, "Slack shows garam no such channel now."],
    ["slack_channel_shared", 409, "Shared with another company"],
    ["slack_not_given", 409, "This bot does not have Slack any more."],
    ["slack_bot_on_computer", 409, "This bot runs on its owner's computer"],
  ])("words a refusal by %s", async (reason, status, words) => {
    server.use(
      http.put(`${ORG}/slack/channels/:channel/bots/:bot`, () =>
        problem(status, "failed_precondition", "no", { reason }),
      ),
    );
    answer([channel()]);
    await show();
    const { user, dialog } = await edit();
    await user.click(dialog.getByRole("button", { name: "Add" }));
    await user.click(screen.getByRole("menuitem", { name: "Painter" }));

    expect((await dialog.findByRole("alert")).textContent).toContain(words);
  });

  it("says a list that was refused, or not answered, or of no workspace", async () => {
    answer(() => problem(403, "permission_denied", "no"));
    const refused = await show();
    expect(screen.getByText(/You can't view/)).toHaveTextContent(
      "this organization's Slack channels",
    );
    refused.unmount();
    answer(() =>
      problem(409, "failed_precondition", "no", {
        reason: "slack_not_connected",
      }),
    );
    const { unmount } = await show();
    expect(
      screen.getByText("Connect Slack again to see its channels."),
    ).toBeInTheDocument();
    unmount();
    answer(() => problem(503, "unavailable", "no"));
    await show();
    expect(screen.queryByText(/No channels yet/)).toBeNull();
    expect(document.body.textContent).toContain(
      "this organization's Slack channels",
    );
  });
});
