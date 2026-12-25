import { act, screen } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import SeatsPage from "@/app/console/orgs/[org]/seats/page";
import { API_URL } from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/navigation", async (original) => ({
  ...(await original<typeof import("next/navigation")>()),
  useRouter: () => ({ push: () => {}, refresh: () => {} }),
  usePathname: () => "/console/orgs/acme/seats",
}));

const params = { params: Promise.resolve({ org: "acme" }) };
const SEAT = "grn:acme/iam/seat/4k7q2m";

const seat = {
  id: SEAT,
  state: "open",
  version: 2,
  name: "Support",
  job: "Answers",
  instructionsShown: true,
  teams: [],
  createdAt: "2026-12-20T09:00:00Z",
};

function seats(more: Record<string, unknown> = {}) {
  server.use(
    http.get(`${API_URL}/v1/orgs/acme/seats`, () =>
      HttpResponse.json({ seats: [{ ...seat, ...more }] }),
    ),
  );
}

async function open() {
  await act(async () => {
    await renderServerComponent(SeatsPage(params));
  });
}

describe("the organization's seats", () => {
  it("asks a member for a bot with the confirmed rights, naming the version read", async () => {
    seats();
    const sent: unknown[] = [];
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        HttpResponse.json([
          {
            userGrn: "grn:root/iam/user/sam",
            nickname: "Sam",
            role: "member",
            since: "2026-01-01T00:00:00Z",
          },
        ]),
      ),
      http.get(`${API_URL}/v1/orgs/acme/seats/4k7q2m/rights`, () =>
        HttpResponse.json({
          rights: [
            {
              id: "e1",
              kind: "team",
              resource: "grn:acme/iam/group/sales",
              name: "Sales",
              givable: true,
            },
          ],
        }),
      ),
      http.post(
        `${API_URL}/v1/orgs/acme/seat-requests`,
        async ({ request }) => {
          sent.push(await request.json());
          return HttpResponse.json({}, { status: 201 });
        },
      ),
    );
    await open();
    const user = userEvent.setup();

    await user.click(
      await screen.findByRole("button", { name: "More for Support" }),
    );
    await user.click(screen.getByRole("menuitem", { name: "Ask" }));
    await screen.findByText("Sales");
    await user.selectOptions(
      screen.getByRole("combobox", { name: "Member" }),
      "Sam",
    );
    await user.click(screen.getByRole("button", { name: "Ask" }));

    await vi.waitFor(() =>
      expect(sent).toEqual([
        {
          seat: SEAT,
          member: "grn:root/iam/user/sam",
          version: 2,
          rights: ["e1"],
        },
      ]),
    );
  });

  it("says what a refusal was, where the step was taken", async () => {
    seats({
      state: "applied",
      request: {
        id: "r1",
        by: "member",
        member: { id: "grn:root/iam/user/sam", name: "Sam" },
        version: 2,
        at: "2026-12-21T09:00:00Z",
      },
    });
    server.use(
      http.post(`${API_URL}/v1/orgs/acme/seat-applications/r1/refusal`, () =>
        HttpResponse.json(
          {
            type: "about:blank",
            title: "Conflict",
            status: 409,
            code: "bot_seat.changed",
          },
          {
            status: 409,
            headers: { "content-type": "application/problem+json" },
          },
        ),
      ),
    );
    await open();
    const user = userEvent.setup();

    await user.click(
      await screen.findByRole("button", { name: "More for Support" }),
    );
    await user.click(
      screen.getByRole("menuitem", { name: "Refuse application" }),
    );
    await user.click(
      screen.getByRole("button", { name: "Refuse application" }),
    );

    expect(await screen.findByText(/It changed meanwhile/)).toBeInTheDocument();
  });
});
