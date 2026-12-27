import { render, screen } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import {
  OrgSeats,
  SeatList,
  SeatMore,
} from "@/app/console/_components/seats/seat-list";
import { API_URL, answerPermissionChecks } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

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

const open = () =>
  render(
    <OrgSeats org="acme">
      <SeatMore />
      <SeatList />
    </OrgSeats>,
  );

describe("the organization's seats beside its bots", () => {
  it("draws no list where there is no seat, and puts adding one in a menu", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/seats`, () =>
        HttpResponse.json({ seats: [] }),
      ),
    );
    open();
    const user = userEvent.setup();

    await user.click(
      await screen.findByRole("button", { name: "More for Seats" }),
    );
    expect(
      screen.getByRole("menuitem", { name: "Add seat" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("region", { name: "Seats", hidden: true }),
    ).toBeNull();
  });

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
    open();
    const user = userEvent.setup();

    await user.click(
      await screen.findByRole("button", { name: "More for Support" }),
    );
    await user.click(screen.getByRole("menuitem", { name: "Ask" }));
    await screen.findByText("Sales");
    await user.click(screen.getByRole("combobox", { name: "Member" }));
    await user.click(await screen.findByRole("option", { name: "Sam" }));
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
    open();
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

  it("applies for an empty seat at the version read", async () => {
    seats();
    const sent: unknown[] = [];
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:bot.register" ? "deny" : "allow",
      ),
      http.get(`${API_URL}/v1/orgs/acme/seats/4k7q2m`, () =>
        HttpResponse.json({ ...seat, instructions: "Be kind." }),
      ),
      http.post(
        `${API_URL}/v1/orgs/acme/seat-applications`,
        async ({ request }) => {
          sent.push(await request.json());
          return HttpResponse.json({}, { status: 201 });
        },
      ),
    );
    open();
    const user = userEvent.setup();

    await user.click(
      await screen.findByRole("button", { name: "More for Support" }),
    );
    await user.click(screen.getByRole("menuitem", { name: "Apply" }));
    await screen.findByText("Be kind.");
    await user.click(screen.getByRole("button", { name: "Apply" }));

    await vi.waitFor(() => expect(sent).toEqual([{ seat: SEAT, version: 2 }]));
  });

  it("moves a team's right with the team it changes", async () => {
    const sales = "grn:acme/iam/group/sales";
    const care = "grn:acme/iam/group/care";
    seats({ teams: [{ id: sales, name: "Sales" }] });
    const sent: unknown[] = [];
    const team = (grn: string, name: string) => ({
      grn,
      orgGrn: "grn:root/iam/org/acme",
      name,
      parent: null,
      path: [name],
      roles: [],
      grants: [],
      createdAt: "2026-12-01T00:00:00Z",
    });
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/groups`, () =>
        HttpResponse.json({
          groups: [team(sales, "Sales"), team(care, "Care")],
        }),
      ),
      http.get(`${API_URL}/v1/orgs/acme/seats/4k7q2m`, () =>
        HttpResponse.json({ ...seat, teams: [{ id: sales, name: "Sales" }] }),
      ),
      http.patch(
        `${API_URL}/v1/orgs/acme/seats/4k7q2m`,
        async ({ request }) => {
          sent.push(await request.json());
          return HttpResponse.json(seat);
        },
      ),
      http.get(`${API_URL}/v1/orgs/acme/seats/4k7q2m/rights`, () =>
        HttpResponse.json({
          rights: [{ id: "e1", kind: "team", resource: sales, givable: true }],
        }),
      ),
      http.delete(`${API_URL}/v1/orgs/acme/seats/4k7q2m/rights/e1`, () => {
        sent.push("e1 gone");
        return new HttpResponse(null, { status: 204 });
      }),
      http.post(
        `${API_URL}/v1/orgs/acme/seats/4k7q2m/rights`,
        async ({ request }) => {
          sent.push(await request.json());
          return HttpResponse.json({}, { status: 201 });
        },
      ),
    );
    open();
    const user = userEvent.setup();

    await user.click(
      await screen.findByRole("button", { name: "More for Support" }),
    );
    await user.click(screen.getByRole("menuitem", { name: "Change teams" }));
    await user.click(await screen.findByRole("checkbox", { name: "Sales" }));
    await user.click(screen.getByRole("checkbox", { name: "Care" }));
    await user.click(screen.getByRole("button", { name: "Change teams" }));

    await vi.waitFor(() =>
      expect(sent).toEqual([
        "e1 gone",
        { teams: [care] },
        { kind: "team", resource: care },
      ]),
    );
  });
});
