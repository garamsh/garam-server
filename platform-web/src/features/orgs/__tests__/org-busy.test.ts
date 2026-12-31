import { http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { addGroupMember } from "@/features/orgs/api/add-group-member";
import { addProjectMember } from "@/features/orgs/api/add-project-member";
import { answer as permissionAnswer } from "@/features/orgs/api/permission-answer";
import { makeSeat } from "@/features/orgs/api/seat-port";
import { applySkill } from "@/features/orgs/api/skill-port";
import { makeTeam } from "@/features/orgs/api/team-port";
import { garamFetchAuthenticated } from "@/lib/garam";
import { API_URL, alice } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";
import { z } from "zod";

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

const ORG = `${API_URL}/v1/orgs/acme`;

const form = (fields: Record<string, string>) => {
  const data = new FormData();
  for (const [name, value] of Object.entries(fields)) data.set(name, value);
  return data;
};

/** Each step of the console, by the request it makes. */
const steps: [string, string, () => Promise<unknown>][] = [
  [
    "adding to a team",
    "groups/eng/members",
    () =>
      addGroupMember(
        { status: "idle" },
        form({ org: "acme", group: "eng", member: alice.grn }),
      ),
  ],
  [
    "adding to a project",
    "projects/site/members",
    () =>
      addProjectMember(
        { status: "idle" },
        form({ org: "acme", project: "site", member: alice.grn }),
      ),
  ],
  ["making a team", "groups", () => makeTeam("acme", "eng", "")],
  [
    "making a seat",
    "seats",
    () =>
      makeSeat("acme", {
        terms: { name: "Night desk", job: "", instructions: "Answer." },
        teams: [],
      }),
  ],
  [
    "applying a skill",
    "skills/s1/versions",
    () => applySkill("acme", "s1", { pageVersion: 2, seen: 1 }),
  ],
  [
    "writing a rule",
    "iam-policies",
    () =>
      permissionAnswer(() =>
        garamFetchAuthenticated("/orgs/acme/iam-policies", z.unknown(), {
          method: "POST",
        }),
      ),
  ],
];

describe("an organization others are changing", () => {
  // A 409 of these steps says otherwise that the member is there
  // already, or that what was read has changed.
  it.each(steps)("is said to be tried again: %s", async (_, path, step) => {
    server.use(
      http.post(`${ORG}/${path}`, () =>
        problem(409, "failed_precondition", "server words", {
          reason: "org.busy",
        }),
      ),
    );

    await expect(step()).resolves.toMatchObject({
      message: expect.stringMatching(
        /organization (was|is) being changed.*try again/i,
      ),
    });
  });
});
