import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { makeTeam, readTeamsScreen } from "@/features/orgs/api/team-port";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

const GROUPS = `${API_URL}/v1/orgs/acme/groups`;

const team = (id: string) => ({
  grn: `grn:acme/iam/group/${id}`,
  name: id,
  orgGrn: "grn:acme/iam/org/acme",
  parent: null,
  path: [],
  roles: ["member"],
  grants: [],
});

describe("the Teams screen's calls", () => {
  it.each([
    ["is gone", () => problem(404, "not_found", "not found")],
    ["is one too many", () => problem(429, "rate_limited", "slow down")],
    ["answers outside the API", () => HttpResponse.json({ nobody: true })],
  ])(
    "leaves out only the members of a team whose read %s",
    async (_, answer) => {
      vi.spyOn(console, "error").mockImplementation(() => {});
      server.use(
        http.get(GROUPS, () =>
          HttpResponse.json({ groups: [team("eng"), team("ops")] }),
        ),
        http.get(`${GROUPS}/eng/members`, () => HttpResponse.json([])),
        http.get(`${GROUPS}/ops/members`, answer),
      );

      const read = await readTeamsScreen("acme");

      expect(read.ok && read.data.members).toBeDefined();
      expect(read.ok && read.data.held).toEqual({ eng: [], ops: null });
    },
  );

  it.each([
    ["is gone", () => problem(404, "not_found", "not found")],
    ["is one too many", () => problem(429, "rate_limited", "slow down")],
    ["answers outside the API", () => HttpResponse.json({ nobody: true })],
  ])(
    "leaves out only the people or the bots whose read %s",
    async (_, answer) => {
      vi.spyOn(console, "error").mockImplementation(() => {});
      server.use(
        http.get(GROUPS, () => HttpResponse.json({ groups: [team("eng")] })),
        http.get(`${GROUPS}/eng/members`, () => HttpResponse.json([])),
        http.get(`${API_URL}/v1/orgs/acme/members`, answer),
        http.get(`${API_URL}/v1/orgs/acme/bots`, answer),
      );

      const read = await readTeamsScreen("acme");

      expect(read.ok && read.data.members).toBeNull();
      expect(read.ok && read.data.botsPartly).toBe(true);
      expect(read.ok && read.data.held).toEqual({ eng: [] });
    },
  );

  it("says a change that failed otherwise in one plain line", async () => {
    const logged = vi.spyOn(console, "error").mockImplementation(() => {});
    server.use(
      http.post(GROUPS, () => problem(500, "internal", "pq: deadlock")),
    );

    await expect(makeTeam("acme", "eng", "")).resolves.toEqual({
      ok: false,
      message: "try again in a moment",
    });
    expect(logged).toHaveBeenCalled();
  });
});
