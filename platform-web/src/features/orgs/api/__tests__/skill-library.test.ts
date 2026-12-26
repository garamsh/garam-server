import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

import {
  readBotSkills,
  readLibraryOrgs,
  readSkillLibrary,
  writeSkill,
} from "../skill-library";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

const ORG = `${API_URL}/v1/orgs/acme`;
const PUBLIC = {
  id: "minutes",
  version: 1,
  name: { ko: "회의록", en: "Minutes" },
  summary: { ko: "적습니다", en: "Writes them" },
  categories: ["docs"],
  body: "Write it down.\n",
  sha256: "a".repeat(64),
  left: 0,
  source: {
    author: "garam",
    repository: "https://github.com/garamsh/skills",
    path: "minutes",
    commit: "0".repeat(40),
  },
  license: { spdx: "Apache-2.0", text: "The licence." },
};
const APPLIED = { summary: "", page: "here", on: true, version: 1 };

const orgs = (mayApply: boolean, items: unknown[] = []) =>
  server.use(
    http.get(`${API_URL}/v1/me/orgs`, () =>
      HttpResponse.json({
        orgs: [{ grn: "grn:root/iam/org/acme", name: "Acme", role: "owner" }],
      }),
    ),
    http.get(`${ORG}/skills`, () => HttpResponse.json({ mayApply, items })),
  );

describe("the skill library the console reads", () => {
  it.each([404, 503])(
    "answers a list never read where the server says %s",
    async (status) => {
      orgs(true);
      server.use(
        http.get(`${API_URL}/v1/public-skills`, () =>
          problem(status, "unavailable", "no list"),
        ),
      );

      const read = await readSkillLibrary();

      expect(read.ok && read.data.public).toEqual([]);
      expect(read.ok && read.data.publicAsOf).toBeUndefined();
    },
  );

  it("words the public list in the person's language, added where the organization has it", async () => {
    orgs(true, [
      {
        ...APPLIED,
        id: "s1",
        name: "Minutes",
        source: {
          skill: "minutes",
          version: 1,
          sha256: PUBLIC.sha256,
          author: "garam",
          repository: PUBLIC.source.repository,
          commit: PUBLIC.source.commit,
          license: "Apache-2.0",
        },
      },
    ]);
    server.use(
      http.get(`${API_URL}/v1/public-skills`, () =>
        HttpResponse.json({
          asOf: "2026-12-26T00:00:00Z",
          items: [PUBLIC],
        }),
      ),
    );

    const read = await readSkillLibrary();

    expect(read.ok && read.data.public).toMatchObject([
      { name: "Minutes", license: PUBLIC.license, added: true },
    ]);
    expect(read.ok && read.data.organization).toMatchObject([
      { id: "s1", org: "acme", orgName: "Acme" },
    ]);
  });

  it("says who an organization's skill is given to", async () => {
    const team = (id: string) => `grn:root/iam/org/acme/group/${id}`;
    orgs(false, [
      { ...APPLIED, id: "all", name: "All", target: { all: true } },
      {
        ...APPLIED,
        id: "both",
        name: "Both",
        target: { teams: [team("eng"), team("ops")] },
      },
      { ...APPLIED, id: "gone", name: "Gone", target: { teams: [team("x")] } },
    ]);
    server.use(
      http.get(`${API_URL}/v1/public-skills`, () =>
        problem(404, "not_found", "no list"),
      ),
      http.get(`${ORG}/groups`, () =>
        HttpResponse.json({
          groups: [
            ["eng", "Engineering"],
            ["ops", "Operations"],
          ].map(([id, name]) => ({
            grn: team(id!),
            name,
            orgGrn: "grn:root/iam/org/acme",
            parent: null,
            path: [name],
            roles: [],
            grants: [],
          })),
        }),
      ),
    );

    const read = await readSkillLibrary();

    expect(read.ok && read.data.organization.map((one) => one.target)).toEqual([
      "All bots",
      "Engineering, Operations",
      "Acme",
    ]);
  });

  it("offers no organization the person may not apply skills of", async () => {
    orgs(false);

    const read = await readLibraryOrgs();

    expect(read.ok && read.data).toEqual([]);
  });

  it("takes the page back where the text written could not be put in it", async () => {
    const removed = vi.fn();
    server.use(
      http.post(`${ORG}/skills`, () =>
        HttpResponse.json(
          { id: "s1", name: "Refunds", summary: "", page: "here", on: false },
          { status: 201 },
        ),
      ),
      http.get(`${ORG}/skills/s1`, () =>
        HttpResponse.json({
          id: "s1",
          name: "Refunds",
          summary: "",
          page: "here",
          on: false,
          mayApply: true,
          draft: {
            name: "Refunds",
            summary: "",
            body: "",
            pageVersion: 1,
            left: 0,
          },
        }),
      ),
      http.patch(`${ORG}/cowork/pages/s1`, () =>
        problem(409, "conflict", "changed"),
      ),
      http.delete(`${ORG}/cowork/pages/s1`, () => {
        removed();
        return new HttpResponse(null, { status: 204 });
      }),
    );

    const written = await writeSkill("acme", {
      name: "Refunds",
      summary: "When money goes back",
      body: "Ask first.",
    });

    expect(written.ok).toBe(false);
    expect(removed).toHaveBeenCalled();
  });

  it("lists what a bot is given by the team that gives it, each skill once", async () => {
    const bot = "grn:root/iam/org/acme/bot/b1";
    const team = (id: string) => `grn:root/iam/org/acme/group/${id}`;
    orgs(false, [
      { ...APPLIED, id: "all", name: "All", target: { all: true } },
      {
        ...APPLIED,
        id: "both",
        name: "Both",
        target: { teams: [team("eng"), team("ops")] },
      },
      {
        ...APPLIED,
        id: "off",
        name: "Off",
        on: false,
        target: { all: true },
      },
    ]);
    server.use(
      http.get(`${ORG}/groups`, () =>
        HttpResponse.json({
          groups: [
            ["eng", "Engineering"],
            ["ops", "Operations"],
          ].map(([id, name]) => ({
            grn: team(id!),
            name,
            orgGrn: "grn:root/iam/org/acme",
            parent: null,
            path: [name],
            roles: [],
            grants: [],
          })),
        }),
      ),
      http.get(`${ORG}/groups/:group/members`, () =>
        HttpResponse.json([{ memberGrn: bot }]),
      ),
    );

    const read = await readBotSkills("acme", bot);

    expect(read).toMatchObject({
      ok: true,
      data: {
        teams: [
          { name: "Engineering", skills: [{ id: "both" }] },
          { name: "Operations", skills: [] },
        ],
        organization: { name: "Acme", skills: [{ id: "all" }] },
      },
    });
  });
});
