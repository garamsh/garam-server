import { HttpResponse, http } from "msw";
import { describe, expect, it } from "vitest";

import { lookupPersonalBots } from "@/features/orgs/api/personal-bots";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

const old = {
  grn: "grn:root/iam/bot/1",
  name: "loa",
  createdAt: "2026-12-01T00:00:00Z",
};

async function read(bot: object) {
  server.use(
    http.get(`${API_URL}/v1/me/bots`, () => HttpResponse.json({ bots: [bot] })),
  );
  const answer = await lookupPersonalBots();
  return answer.status === "ok" ? answer.data.bots : answer.status;
}

describe("the person's own bots as garam answers them", () => {
  it("reads the name a person gave, the PC and the state", async () => {
    const bot = {
      ...old,
      displayName: "Loa",
      pcName: "desk",
      status: "working",
    };
    expect(await read(bot)).toEqual([bot]);
  });

  it("reads a record that holds none of them", async () => {
    expect(await read(old)).toEqual([old]);
  });

  it("says no state it does not know, and reads the list all the same", async () => {
    expect(await read({ ...old, status: "asleep" })).toEqual([old]);
  });
});
