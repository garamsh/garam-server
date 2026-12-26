import { HttpResponse, http } from "msw";
import { describe, expect, it } from "vitest";

import { approveSeatApplication } from "@/features/orgs/api/seat-port";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

const ORG = `${API_URL}/v1/orgs/acme`;

const registration = (state: string, soulVersion?: number) => ({
  grn: "grn:acme/iam/bot/reg-n1",
  name: "Night desk",
  state,
  soulVersion,
  owner: { grn: "grn:root/iam/user/mina", name: "Mina" },
  createdAt: "2026-12-20T00:00:00Z",
});

/** Serves one application and answers which approvals were asked for. */
function serve(read: () => Response) {
  const asked: string[] = [];
  server.use(
    http.get(`${ORG}/seats`, () =>
      HttpResponse.json({
        seats: [
          {
            id: "grn:acme/iam/seat/n1",
            state: "applied",
            version: 2,
            name: "Night desk",
            job: "",
            instructionsShown: false,
            teams: [],
            request: {
              id: "r1",
              by: "member",
              member: { id: "grn:root/iam/user/mina", name: "Mina" },
              version: 2,
              at: "2026-12-20T00:00:00Z",
            },
          },
        ],
      }),
    ),
    http.get(`${ORG}/registered-bots/reg-n1`, read),
    http.post(`${ORG}/registered-bots/reg-n1/approval`, () => {
      asked.push("registration");
      return HttpResponse.json(registration("active", 2));
    }),
    http.post(`${ORG}/seat-applications/r1/approval`, () => {
      asked.push("seat");
      return HttpResponse.json({});
    }),
  );
  return asked;
}

const read =
  (state: string, soulVersion = 2) =>
  () =>
    HttpResponse.json(registration(state, soulVersion));

describe("approving a seat application", () => {
  it("approves the registration an older app waits on", async () => {
    const asked = serve(read("requested"));

    const answer = await approveSeatApplication("acme", "r1", 2, []);

    expect(answer.ok).toBe(true);
    expect(asked).toEqual(["registration"]);
  });

  it.each([
    ["no registration waits", read("ended"), []],
    ["there is no registration", () => problem(404, "not_found", "none"), []],
    ["the seat changed the terms since", read("requested", 1), []],
    ["rights were confirmed", read("requested"), ["x"]],
    [
      "the organization took the old routes away",
      () => problem(410, "failed_precondition", "update"),
      [],
    ],
  ])("approves the seat where %s", async (_, registered, rights) => {
    const asked = serve(registered);

    const answer = await approveSeatApplication("acme", "r1", 2, rights);

    expect(answer.ok).toBe(true);
    expect(asked).toEqual(["seat"]);
  });

  it("approves nothing where the registration cannot be read", async () => {
    const asked = serve(() => problem(503, "unavailable", "down"));

    const answer = await approveSeatApplication("acme", "r1", 2, []);

    expect(answer.ok).toBe(false);
    expect(asked).toEqual([]);
  });

  it("approves nothing where the seats cannot be read", async () => {
    const asked = serve(read("requested"));
    server.use(
      http.get(`${ORG}/seats`, () => problem(503, "unavailable", "down")),
    );

    const answer = await approveSeatApplication("acme", "r1", 2, []);

    expect(answer.ok).toBe(false);
    expect(asked).toEqual([]);
  });
});
