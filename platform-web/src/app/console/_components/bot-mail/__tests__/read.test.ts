import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { readBotMail } from "@/app/console/_components/bot-mail/read";
import { answerPermissionChecks, API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

const BOT = `${API_URL}/v1/orgs/acme/bots/desk`;
const AT = "2026-12-01T00:00:00Z";
const SAM = { grn: "grn:root/iam/user/sam", name: "Sam" };

const mail = {
  on: false,
  available: true,
  value: "allow",
  addresses: [],
  readers: [],
  mayRead: false,
  mayConfigure: true,
  version: 0,
  domains: [
    { id: "d-1", name: "agents.xn--vj4b64h.example", state: "connected" },
  ],
};

const answer = (body: object) =>
  server.use(
    http.get(`${BOT}/email`, () => HttpResponse.json(body)),
    http.get(`${BOT}/answerer`, () => HttpResponse.json({ settable: true })),
  );

const refuse = (status: number, kind: string, reason?: string) =>
  server.use(
    http.get(`${BOT}/email`, () => problem(status, kind, "no", { reason })),
  );

describe("reading a bot's mail", () => {
  it.each([
    [
      "a garam with no mail service",
      409,
      "failed_precondition",
      "email_unconfigured",
    ],
    ["a bot that can have none", 404, "not_found", undefined],
    ["a caller who is refused", 403, "permission_denied", undefined],
  ])("answers nothing for %s", async (_who, status, kind, reason) => {
    refuse(status, kind, reason);
    expect(await readBotMail("acme", "desk")).toBeNull();
  });

  it("says a garam that did not answer", async () => {
    refuse(503, "unavailable");
    expect(await readBotMail("acme", "desk")).toEqual({
      status: "unreachable",
    });
  });

  it("shows who has no part in it only mail that is on", async () => {
    answer({ on: false, responsible: SAM });
    expect(await readBotMail("acme", "desk")).toBeNull();

    answer({ on: true, responsible: SAM });
    expect(await readBotMail("acme", "desk")).toEqual({
      status: "ok",
      mail: { on: true, responsible: SAM },
      choices: null,
    });
  });

  it("reads what who may set it chooses from", async () => {
    answer(mail);
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        HttpResponse.json([
          { userGrn: SAM.grn, nickname: "Sam", role: "member", since: AT },
          { userGrn: "grn:root/iam/user/plain", role: "member", since: AT },
          {
            userGrn: "grn:root/iam/user/away",
            nickname: "Away",
            role: "member",
            since: AT,
            suspendedAt: AT,
          },
        ]),
      ),
    );
    const read = await readBotMail("acme", "desk");

    expect(read).toMatchObject({
      status: "ok",
      choices: {
        domains: [
          {
            id: "d-1",
            name: "agents.xn--vj4b64h.example",
            label: "agents.세움.example",
          },
        ],
        connects: null,
        people: [
          SAM,
          { grn: "grn:root/iam/user/plain", name: "No name on record" },
        ],
        teams: [{ name: "Engineering" }],
        unread: false,
        answerer: { settable: true },
      },
    });
  });

  it("asks whether the caller connects domains where none is there", async () => {
    answer({ ...mail, available: false, domains: [] });
    expect(await readBotMail("acme", "desk")).toMatchObject({
      choices: { connects: true },
    });

    server.use(
      answerPermissionChecks((action) =>
        action === "iam:email-domain.manage" ? "deny" : "allow",
      ),
    );
    expect(await readBotMail("acme", "desk")).toMatchObject({
      choices: { connects: false },
    });
  });

  it("says which lists could not be read", async () => {
    answer(mail);
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/groups`, () =>
        problem(503, "unavailable", "down"),
      ),
      http.get(`${BOT}/answerer`, () => problem(503, "unavailable", "down")),
    );
    expect(await readBotMail("acme", "desk")).toMatchObject({
      choices: { teams: [], unread: true, answerer: null },
    });
  });
});
