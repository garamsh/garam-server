import { HttpResponse, http } from "msw";
import { describe, expect, it } from "vitest";

import {
  makeSeat,
  readSeatApplications,
  setSeatTeams,
} from "@/features/orgs/api/seat-port";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

const ORG = `${API_URL}/v1/orgs/acme`;
const draft = {
  terms: { name: "Night desk", job: "", instructions: "Answer." },
  teams: [],
};

describe("a seat's steps", () => {
  it.each([
    [503, true],
    [409, false],
  ])("after %i may have been taken: %s", async (status, unanswered) => {
    server.use(
      http.post(`${ORG}/seats`, () => problem(status, "unavailable", "no")),
    );

    const answer = await makeSeat("acme", draft);

    expect(answer.ok).toBe(false);
    expect(!answer.ok && !!answer.unanswered).toBe(unanswered);
  });

  it("takes off every right of a team the seat is not in", async () => {
    const removed: string[] = [];
    server.use(
      http.get(`${ORG}/seats/n1/rights`, () =>
        HttpResponse.json({
          rights: [
            { id: "a", kind: "team", resource: "kept", givable: true },
            // Held though the seat never joined the team.
            { id: "b", kind: "team", resource: "stray", givable: true },
          ],
        }),
      ),
      http.delete(`${ORG}/seats/n1/rights/:right`, ({ params }) => {
        removed.push(String(params.right));
        return HttpResponse.json({});
      }),
      http.patch(`${ORG}/seats/n1`, () => HttpResponse.json({})),
    );

    const answer = await setSeatTeams("acme", "grn:acme/iam/seat/n1", ["kept"]);

    expect(answer.ok).toBe(true);
    expect(removed).toEqual(["b"]);
  });

  it("asks once whether the caller keeps an organization's seats", async () => {
    let asked = 0;
    server.use(
      http.get(`${API_URL}/v1/orgs`, () =>
        HttpResponse.json({
          organizations: [
            {
              grn: "grn:root/iam/organization/acme",
              name: "Acme",
              createdAt: "2026-12-20T00:00:00Z",
            },
          ],
        }),
      ),
      http.post(`${ORG}/permission-checks`, () => {
        asked++;
        return HttpResponse.json({
          results: [{ action: "iam:bot.register", decision: "deny" }],
        });
      }),
    );

    const first = await readSeatApplications();
    if (!first.ok) throw new Error(first.message);
    await readSeatApplications(first.data.keeps);

    expect(first.data.keeps).toEqual({ acme: false });
    expect(asked).toBe(1);
  });
});
