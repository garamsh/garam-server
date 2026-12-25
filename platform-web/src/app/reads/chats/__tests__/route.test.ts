import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { GET } from "@/app/reads/chats/route";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));

const CHATS = `${API_URL}/v1/me/chats`;
const USER = "grn:acme/iam/user/u1";

/** The signed-in person, with the "Chat" notifications `chats`. */
const person = (chats = true) =>
  server.use(
    http.get(`${API_URL}/v1/me`, () =>
      HttpResponse.json({ grn: USER, nickname: "Kim" }),
    ),
    http.get(`${API_URL}/v1/me/preferences`, () =>
      HttpResponse.json({
        notifications: {
          chats,
          handOffs: true,
          faults: true,
          email: true,
        },
        language: "en",
      }),
    ),
  );

const ask = (from = "same-origin") =>
  GET(
    new Request("http://console.test/reads/chats", {
      headers: { "sec-fetch-site": from },
    }),
  );

const chat = (
  withGrn: string,
  over: { sender?: string; unread?: number; archived?: boolean } = {},
) => ({
  org: "acme",
  orgName: "Acme",
  with: withGrn,
  withName: "Mira",
  group: false,
  teams: [],
  moreTeams: 0,
  unread: over.unread ?? 1,
  archived: over.archived ?? false,
  canPost: true,
  last: {
    id: `m-${withGrn}`,
    kind: "chat",
    sender: over.sender ?? withGrn,
    recipient: "grn:acme/iam/user/u1",
    toGroup: false,
    body: "Done.",
    sentAt: "2026-07-01T09:00:00Z",
  },
});

const BOT = "grn:acme/iam/serviceaccount/mira";

describe("GET /reads/chats", () => {
  beforeEach(() => void person());

  it("answers the unread chats with bots and where it read, kept by nothing", async () => {
    server.use(
      http.get(CHATS, () =>
        HttpResponse.json({
          conversations: [
            chat(BOT),
            chat(`${BOT}-read`, { unread: 0 }),
            chat(`${BOT}-filed`, { archived: true }),
            chat("grn:acme/iam/user/u2"),
          ],
          unread: 3,
          orgs: [
            { org: "acme", name: "Acme", state: "read" },
            { org: "other", name: "Other", state: "unavailable" },
          ],
        }),
      ),
    );

    const response = await ask();

    expect(response.headers.get("cache-control")).toBe("no-store, private");
    await expect(response.json()).resolves.toEqual({
      account: USER,
      wanted: true,
      chats: [
        {
          bot: BOT,
          name: "Mira",
          message: `m-${BOT}`,
          body: "Done.",
          fromBot: true,
          source: "acme",
        },
      ],
      sources: ["acme"],
    });
  });

  it("names a chat as the person named it, also one whose bot has no name", async () => {
    server.use(
      http.get(CHATS, () =>
        HttpResponse.json({
          conversations: [
            { ...chat(BOT), name: "Release" },
            {
              ...chat(`${BOT}-two`),
              name: "Billing",
              withName: undefined,
            },
          ],
          unread: 2,
        }),
      ),
    );

    const response = await ask();

    await expect(response.json()).resolves.toMatchObject({
      chats: [{ name: "Release" }, { name: "Billing" }],
    });
  });

  it("reads no chat for a person who has the chat notifications off", async () => {
    person(false);
    const reached = vi.fn();
    server.use(
      http.get(CHATS, () => {
        reached();
        return HttpResponse.json({ conversations: [], unread: 0 });
      }),
    );

    const response = await ask();

    await expect(response.json()).resolves.toEqual({
      account: USER,
      wanted: false,
      chats: [],
      sources: [],
    });
    expect(reached).not.toHaveBeenCalled();
  });

  it("refuses a request another site started, reaching nothing", async () => {
    const reached = vi.fn();
    server.use(
      http.get(CHATS, () => {
        reached();
        return HttpResponse.json({ conversations: [], unread: 0 });
      }),
    );

    const response = await ask("cross-site");

    expect(response.status).toBe(403);
    expect(reached).not.toHaveBeenCalled();
  });

  it("answers 401 for a session the backend does not take", async () => {
    server.use(http.get(CHATS, () => problem(401, "unauthenticated", "over")));

    const response = await ask();

    expect(response.status).toBe(401);
  });
});
