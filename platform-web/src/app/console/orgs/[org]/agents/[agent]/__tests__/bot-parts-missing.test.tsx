import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { BotPartsMissing } from "@/app/console/orgs/[org]/agents/[agent]/_components/bot-parts-missing";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
const replace = vi.fn();
vi.mock("next/navigation", () => ({
  useRouter: () => ({ replace }),
  usePathname: () => "/console/orgs/acme/agents/decl-1",
}));

const CONNECTIONS = `${API_URL}/v1/orgs/acme/connections`;
const MEMBERS = `${API_URL}/v1/orgs/acme/groups/support/members`;
const GRN = "grn:acme/iam/bot/decl-1";

const held = {
  name: "team-notion",
  provider: "notion",
  scopes: [],
  connectedBy: "grn:root/iam/user/alice",
  connectedAt: "2026-12-17T00:00:00Z",
  status: "connected",
  allowList: { allBots: false, bots: [] },
};

beforeEach(() => replace.mockClear());

describe("what a new bot did not get", () => {
  it("is given again alone, and is said until it is", async () => {
    let refusing = true;
    const gives: unknown[] = [];
    server.use(
      http.get(CONNECTIONS, () => HttpResponse.json({ connections: [held] })),
      http.put(`${CONNECTIONS}/team-notion/allow-list`, async ({ request }) => {
        gives.push(await request.json());
        return HttpResponse.json(held);
      }),
      http.post(MEMBERS, async ({ request }) => {
        gives.push(await request.json());
        return refusing
          ? problem(403, "permission_denied", "no")
          : new HttpResponse(null, { status: 204 });
      }),
    );
    const user = userEvent.setup();
    render(
      <BotPartsMissing
        org="acme"
        bot="decl-1"
        connections={["team-notion"]}
        team={{ value: "support", name: "Support" }}
      />,
    );
    const again = () => screen.getByRole("button", { name: "Try again" });

    await user.click(again());

    expect(
      await screen.findByText(
        "The bot is created, but it did not get Support.",
      ),
    ).toBeInTheDocument();
    expect(replace).not.toHaveBeenCalled();

    refusing = false;
    await user.click(again());

    await vi.waitFor(() =>
      expect(replace).toHaveBeenCalledWith("/console/orgs/acme/agents/decl-1"),
    );
    expect(screen.queryByText(/did not get/)).toBeNull();
    // The connection was given by the first press alone.
    expect(gives).toEqual([
      { allBots: false, bots: [GRN] },
      { memberGrn: GRN },
      { memberGrn: GRN },
    ]);
  });
});
