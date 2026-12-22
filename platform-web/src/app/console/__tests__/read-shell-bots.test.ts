import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { shellBots } from "@/app/console/_components/read-shell-bots";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));

describe("the bots under Bots in the menu", () => {
  it("are none where the organization's bots cannot be read", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
        HttpResponse.json({ message: "forbidden" }, { status: 403 }),
      ),
    );

    expect(await shellBots("acme")).toBeNull();
  });

  it("are each named with a state, by the identifier their page opens", async () => {
    const bots = await shellBots("acme");

    expect(bots?.length).toBeGreaterThan(0);
    for (const bot of bots ?? []) {
      expect(bot.identifier).not.toContain("grn:");
      expect(bot.name).not.toBe("");
      expect(bot.state).not.toBe("");
    }
  });
});
