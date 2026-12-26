import { HttpResponse, http } from "msw";
import { describe, expect, it } from "vitest";

import { searchOrgObjects } from "@/features/orgs/api/search-org-objects";
import { API_URL, COWORK_PLAN_ID } from "@/testing/mocks/handlers";
import { coworkPage } from "@/testing/mocks/cowork";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

describe("searchOrgObjects", () => {
  it("lists what the palette opens and leaves out the earlier engine's policies", async () => {
    // "deny" matches only Acme's policy of the earlier engine, which
    // the permissions pages no longer open.
    const denied = await searchOrgObjects("acme", "deny");
    if (denied.status !== "ok") throw new Error("the search was unanswered");
    expect(denied.found.map(({ kind }) => kind)).toEqual([
      "person",
      "bot",
      "team",
      "project",
    ]);
    expect(denied.found.flatMap(({ objects }) => objects)).toEqual([]);

    // The control: a query that matches a listed kind is answered.
    const engineers = await searchOrgObjects("acme", "eng");
    if (engineers.status !== "ok") throw new Error("the search was unanswered");
    expect(
      engineers.found.find(({ kind }) => kind === "team")?.objects,
    ).toEqual([
      {
        grn: "grn:acme/iam/group/eng",
        name: "Engineering",
        identifier: "eng",
      },
    ]);
  });

  it("finds Cowork pages by what their body says, not only their name", async () => {
    const found = await searchOrgObjects("acme", "rollout");
    if (found.status !== "ok") throw new Error("the search was unanswered");

    expect(found.cowork).toEqual({
      pages: [{ id: COWORK_PLAN_ID, title: "Launch plan", kind: "page" }],
      more: 0,
    });
  });

  it("keeps the rest of the search where Cowork is refused", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/cowork/page-search`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );

    const found = await searchOrgObjects("acme", "eng");
    if (found.status !== "ok") throw new Error("the search was unanswered");

    expect(found.cowork).toEqual({ pages: [], more: 0 });
    expect(
      found.found.find(({ kind }) => kind === "team")?.objects,
    ).toHaveLength(1);
  });

  it("counts the Cowork pages past the few it lists", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/cowork/page-search`, () =>
        HttpResponse.json({
          pages: Array.from({ length: 7 }, (_, index) =>
            coworkPage({ id: `n${index}`, title: `Plan ${index}` }),
          ),
        }),
      ),
    );

    const found = await searchOrgObjects("acme", "plan");
    if (found.status !== "ok") throw new Error("the search was unanswered");

    expect(found.cowork.pages).toHaveLength(5);
    expect(found.cowork.more).toBe(2);
  });
});
