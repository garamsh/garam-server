import { HttpResponse, http } from "msw";
import { describe, expect, it } from "vitest";

import { moreChats } from "@/app/console/_components/load-more-chats";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

const BOT = "grn:acme/iam/registered-bot/helper";

const chat = (over: object = {}) => ({
  org: "acme",
  orgName: "Acme",
  with: BOT,
  group: false,
  unread: 0,
  teams: [],
  moreTeams: 0,
  ...over,
});

function answer(chats: () => Response, seen: string[] = []) {
  server.use(
    http.get(`${API_URL}/v1/me/chats`, ({ request }) => {
      seen.push(new URL(request.url).search);
      return chats();
    }),
  );
}

describe("moreChats", () => {
  it("reads the page a token names, with each chat's organization and teams", async () => {
    const seen: string[] = [];
    answer(
      () =>
        HttpResponse.json({
          conversations: [
            chat({
              withName: "Kai",
              teams: [{ grn: "grn:acme/iam/group/eng", name: "Engineering" }],
              moreTeams: 1,
              unread: 1,
            }),
            chat({ org: "beta", orgName: "Beta" }),
          ],
          nextPageToken: "cursor-3",
          unread: 4,
        }),
      seen,
    );

    const page = await moreChats("cursor-2");

    expect(seen).toEqual(["?pageToken=cursor-2"]);
    expect(page).toMatchObject({ next: "cursor-3", unread: 4, missed: [] });
    expect(page?.rows[0]).toMatchObject({
      org: "acme",
      name: "Kai",
      teams: ["Engineering"],
      moreTeams: 1,
    });
    expect(page?.rows[1]).toMatchObject({ org: "beta", name: "helper" });
  });

  it("asks one organization again with the token its page was read with, and keeps it while it still fails", async () => {
    const seen: string[] = [];
    answer(
      () =>
        HttpResponse.json({
          conversations: [],
          unread: 0,
          orgs: [{ org: "beta", name: "Beta", state: "slow" }],
        }),
      seen,
    );

    const page = await moreChats("cursor-2", "beta");

    expect(seen).toEqual(["?org=beta&pageToken=cursor-2"]);
    expect(page?.missed).toEqual([
      { org: "beta", name: "Beta", token: "cursor-2" },
    ]);
  });

  it("gives null, not a thrown error, where the read is refused or unreachable", async () => {
    answer(() => problem(403, "permission_denied", "no"));
    expect(await moreChats("cursor-2")).toBeNull();

    answer(() => HttpResponse.error());
    expect(await moreChats("cursor-2")).toBeNull();
  });

  it("reads nothing for a token that is empty", async () => {
    const seen: string[] = [];
    answer(() => HttpResponse.json({ conversations: [], unread: 0 }), seen);

    expect(await moreChats("")).toBeNull();
    expect(seen).toEqual([]);
  });
});
