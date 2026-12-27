import { HttpResponse, http } from "msw";
import { describe, expect, it } from "vitest";

import { getIamPolicy } from "@/features/orgs";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

describe("reading a role link", () => {
  it.each([
    ["worker", "bot"],
    ["auditor", "cluster"],
  ])("reads the role %s over the scope %s", async (role, scope) => {
    const roleLink = { role, scope, principal: "p", resource: "r" };
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/iam-policies/pol-1`, () =>
        HttpResponse.json({
          policy: {
            id: "pol-1",
            name: "a role",
            kind: "role-link",
            status: "active",
            defaultVersion: 1,
          },
          versions: [
            {
              version: 1,
              body: { kind: "role-link", roleLink },
              createdBy: "u",
              createdAt: "2026-12-01T00:00:00Z",
            },
          ],
        }),
      ),
    );

    const read = await getIamPolicy("acme", "pol-1");

    expect(read.status === "ok" && read.data.versions[0].body).toEqual({
      kind: "role-link",
      roleLink,
    });
    expect(read.status === "ok" && read.data.versions[0].createdAt).toBe(
      "2026-12-01T00:00:00Z",
    );
  });
});
