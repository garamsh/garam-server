import { describe, expect, it, vi } from "vitest";

import AgentPage from "@/app/console/orgs/[org]/agents/[agent]/page";

vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
}));

function open(agent: string, tab?: string) {
  return AgentPage({
    params: Promise.resolve({ org: "acme", agent }),
    searchParams: Promise.resolve({ tab }),
  });
}

describe("a bot's address", () => {
  it.each([
    [undefined, "/console/orgs/acme/agents?bot=1c3d"],
    ["execution", "/console/orgs/acme/agents?bot=1c3d"],
    ["settings", "/console/orgs/acme/agents/1c3d/settings"],
    ["plugins", "/console/orgs/acme/agents/1c3d/settings#plugins"],
  ])("with tab %s leads to %s", async (tab, to) => {
    await expect(open("1c3d", tab)).rejects.toThrow(`NEXT_REDIRECT:${to}`);
  });

  it("answers 404 for what is not an identifier, a whole GRN say", async () => {
    await expect(
      open(encodeURIComponent("grn:acme/iam/bot/1c3d")),
    ).rejects.toThrow("NEXT_NOT_FOUND");
  });
});
