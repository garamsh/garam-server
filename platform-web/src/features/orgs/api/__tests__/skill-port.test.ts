import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

import { applySkill, readSkills } from "../skill-port";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

const SKILLS = `${API_URL}/v1/orgs/acme/skills`;

describe("the organization's skills as the console asks for them", () => {
  it("reads every page of them, and whether the caller may apply", async () => {
    const item = { summary: "", page: "here", on: true };
    server.use(
      http.get(SKILLS, ({ request }) =>
        new URL(request.url).searchParams.has("pageToken")
          ? HttpResponse.json({
              mayApply: true,
              items: [{ ...item, id: "s2", name: "Returns" }],
            })
          : HttpResponse.json({
              mayApply: true,
              items: [{ ...item, id: "s1", name: "Refunds" }],
              nextPageToken: "n",
            }),
      ),
    );

    const found = await readSkills("acme");

    expect(found.ok && found.data.mayApply).toBe(true);
    expect(found.ok && found.data.items.map((one) => one.name)).toEqual([
      "Refunds",
      "Returns",
    ]);
  });

  it.each([
    ["skill.changed", true],
    ["skill.too_many", false],
    ["skill.text", false],
  ])("words a refusal for %s", async (reason, stale) => {
    server.use(
      http.post(`${SKILLS}/s1/versions`, () =>
        problem(409, "conflict", "server words", { reason }),
      ),
    );

    const answer = await applySkill("acme", "s1", { pageVersion: 2, seen: 1 });

    expect(answer).toMatchObject({ ok: false, stale });
    expect(answer.ok ? "" : answer.message).not.toContain("server words");
  });

  it("names the line of a refused character", async () => {
    server.use(
      http.post(`${SKILLS}/s1/versions`, () =>
        problem(400, "invalid_argument", "server words", {
          reason: "skill.text",
          line: 7,
        }),
      ),
    );

    const answer = await applySkill("acme", "s1", { pageVersion: 2, seen: 1 });

    expect(answer.ok ? "" : answer.message).toContain("line 7");
  });
});
