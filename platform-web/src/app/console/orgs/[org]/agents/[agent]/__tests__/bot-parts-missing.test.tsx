import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { BotPartsMissing } from "@/app/console/orgs/[org]/agents/[agent]/_components/bot-parts-missing";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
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

const KEY = "garam.bot-parts.acme.decl-1";

beforeEach(() => window.sessionStorage.clear());

describe("what a new bot did not get", () => {
  it("is nothing for another bot or organization", () => {
    window.sessionStorage.setItem(
      KEY,
      JSON.stringify({ connections: ["team-notion"] }),
    );
    render(
      <>
        <BotPartsMissing org="acme" bot="decl-2" />
        <BotPartsMissing org="other" bot="decl-1" />
      </>,
    );

    expect(screen.queryByText(/did not get/)).toBeNull();
  });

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
    window.sessionStorage.setItem(
      KEY,
      JSON.stringify({
        connections: ["team-notion"],
        team: { value: "support", name: "Support" },
      }),
    );
    render(<BotPartsMissing org="acme" bot="decl-1" />);
    const again = () => screen.getByRole("button", { name: "Try again" });

    await user.click(again());

    expect(
      await screen.findByText(
        "The bot is created, but it did not get Support.",
      ),
    ).toBeInTheDocument();
    expect(window.sessionStorage.getItem(KEY)).not.toBeNull();

    refusing = false;
    await user.click(again());

    await vi.waitFor(() =>
      expect(window.sessionStorage.getItem(KEY)).toBeNull(),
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
