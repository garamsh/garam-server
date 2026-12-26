"use server";

import { revalidatePath } from "next/cache";
import { unstable_rethrow } from "next/navigation";
import { z } from "zod";

import type { BotSkills } from "@garam/design/skills/bot-skills.tsx";
import type {
  LibraryOrg,
  OrgLibrarySkill,
  PublicSkill,
} from "@garam/design/skills/library-port.ts";
import type {
  Skill,
  SkillTarget,
  SkillText,
} from "@garam/design/skills/port.ts";
import type { components } from "@garam/platform-sdk-ts/api";

import {
  GaramApiError,
  garamFetchAuthenticated,
  GaramUnreachableError,
  parserFor,
} from "@/lib/garam";
import { slugFromGrn } from "@/lib/grn";
import type { Locale } from "@/lib/locale";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { listGroupMembers, listOrgs, lookupGroups, orgPath } from "./orgs";
import { answer, json, type SkillAnswer } from "./skill-answer";
import { createSkill, readSkill, readSkills } from "./skill-port";

/**
 * What the console's skill library and a bot's skills read and write
 * (garam ADR-0431). The web server asks garam alone: it reads no
 * repository and no file.
 */

type Schemas = components["schemas"];

const Words = z.object({ ko: z.string(), en: z.string() });

const PublicListParser = parserFor<Schemas["PublicSkillList"]>()(
  z.object({
    asOf: z.string(),
    items: z.array(
      z.object({
        id: z.string(),
        version: z.number().int(),
        name: Words,
        summary: Words,
        categories: z.array(z.string()),
        body: z.string(),
        sha256: z.string(),
        left: z.number().int(),
        source: z.object({
          author: z.string(),
          repository: z.string(),
          path: z.string(),
          commit: z.string(),
        }),
        license: z.object({ spdx: z.string(), text: z.string() }),
      }),
    ),
  }),
);

const CurrentParser = parserFor<Schemas["OrgSkillCurrent"]>()(
  z.object({
    version: z.number().int(),
    name: z.string(),
    summary: z.string(),
    body: z.string(),
    latest: z.number().int(),
  }),
);

const PageParser = z.object({ version: z.number().int() });

type OrgSkills = {
  org: string;
  name: string;
  mayApply: boolean;
  items: (Skill & { source?: { skill: string } })[];
};

// The skills of each of the caller's organizations. One whose skills
// cannot be read leaves the others listed.
async function everyOrgSkills(): Promise<OrgSkills[]> {
  const orgs = await listOrgs();
  const each = await Promise.all(
    orgs.map(async ({ grn, name }) => {
      const org = slugFromGrn(grn);
      const read = await readSkills(org);
      return read.ok ? [{ org, name, ...read.data }] : [];
    }),
  );
  return each.flat();
}

// Who an organization's skill is given to, in words: all of its bots or
// its teams, and the organization's name where neither can be said.
async function inWords(orgs: OrgSkills[], language: Locale) {
  const t = translator(language);
  return Promise.all(
    orgs.map(async (org) => {
      const named = org.items.some((skill) => skill.target?.teams?.length);
      const found = named ? await lookupGroups(org.org) : undefined;
      const teams = found?.status === "ok" ? found.data : [];
      const target = (skill: Skill) => {
        if (skill.target?.all) return t("skills.all");
        const names = teams
          .filter((team) => skill.target?.teams?.includes(team.grn))
          .map((team) => team.name);
        return names.join(", ") || org.name;
      };
      return { ...org, target };
    }),
  );
}

// The public list, never read on a server that keeps none or has not
// read it yet, which answers 503 as an outage does.
async function publicList(): Promise<Schemas["PublicSkillList"] | undefined> {
  try {
    return await garamFetchAuthenticated("/public-skills", PublicListParser);
  } catch (error) {
    unstable_rethrow(error);
    if (
      error instanceof GaramUnreachableError ||
      (error instanceof GaramApiError && error.status === 404)
    ) {
      return undefined;
    }
    throw error;
  }
}

/** What the library browses. */
export async function readSkillLibrary(): Promise<
  SkillAnswer<{
    public: PublicSkill[];
    publicAsOf?: string;
    organization: OrgLibrarySkill[];
  }>
> {
  return answer(async () => {
    const language = await readLocale();
    const [list, orgs] = await Promise.all([publicList(), everyOrgSkills()]);
    const appliers = orgs.filter((org) => org.mayApply);
    // Added where every organization it could be added to has it.
    const added = (id: string) =>
      appliers.length > 0 &&
      appliers.every((org) =>
        org.items.some((skill) => skill.source?.skill === id),
      );
    return {
      publicAsOf: list?.asOf,
      public: (list?.items ?? []).map((item) => ({
        id: item.id,
        version: item.version,
        sha256: item.sha256,
        name: item.name[language],
        summary: item.summary[language],
        body: item.body,
        categories: item.categories as PublicSkill["categories"],
        left: item.left,
        author: item.source.author,
        repository: item.source.repository,
        path: item.source.path,
        commit: item.source.commit,
        license: item.license,
        added: added(item.id),
      })),
      organization: (await inWords(orgs, language)).flatMap((org) =>
        org.items
          .filter((skill) => skill.on && skill.version !== undefined)
          .map((skill) => ({
            id: skill.id,
            org: org.org,
            orgName: org.name,
            name: skill.name,
            summary: skill.summary,
            target: org.target(skill),
          })),
      ),
    };
  });
}

/** The organizations the caller may apply skills of, with their teams. */
export async function readLibraryOrgs(): Promise<SkillAnswer<LibraryOrg[]>> {
  return answer(async () => {
    const appliers = (await everyOrgSkills()).filter((org) => org.mayApply);
    return Promise.all(
      appliers.map(async ({ org, name }) => {
        const teams = await lookupGroups(org);
        return {
          id: org,
          name,
          // Teams that cannot be read leave the whole organization.
          teams:
            teams.status === "ok"
              ? teams.data.map((team) => ({ id: team.grn, name: team.name }))
              : [],
        };
      }),
    );
  });
}

/** Makes a public skill the organization's and applies it. */
export async function addPublicSkill(
  org: string,
  of: {
    skill: string;
    version: number;
    sha256: string;
    target: SkillTarget;
  },
): Promise<SkillAnswer<null>> {
  return answer(async () => {
    await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/skills/public`,
      z.unknown(),
      json("POST", { ...of, language: await readLocale() }),
    );
    revalidatePath(`/console/orgs/${org}/cowork`, "layout");
    return null;
  });
}

/**
 * Makes a skill's page with what was written in it. Its line is the
 * page's first paragraph. It is not applied, so no bot is given it yet.
 */
export async function writeSkill(
  org: string,
  { name, summary, body }: SkillText,
): Promise<SkillAnswer<{ id: string }>> {
  const made = await createSkill(org, name);
  if (!made.ok) return made;
  const { id } = made.data;
  const page = `/orgs/${orgPath(org)}/cowork/pages/${orgPath(id)}`;
  const written = await answer(async () => {
    const skill = await readSkill(org, id);
    const version = skill.ok ? skill.data.draft?.pageVersion : undefined;
    if (version === undefined) throw new Error("the new page is not readable");
    await garamFetchAuthenticated(
      page,
      PageParser,
      json("PATCH", {
        version,
        body: [summary, body].filter(Boolean).join("\n\n"),
      }),
    );
    return { id };
  });
  if (!written.ok) {
    // A page left empty would hold the name against another try.
    await garamFetchAuthenticated(page, z.unknown(), {
      method: "DELETE",
    }).catch((error: unknown) => {
      unstable_rethrow(error);
      console.error(error);
    });
  }
  return written;
}

/**
 * What an organization gives one of its bots: the skills in use that go
 * to all of its bots, and those of the teams the bot is in.
 */
export async function readBotSkills(
  org: string,
  bot: string,
): Promise<SkillAnswer<BotSkills>> {
  return answer(async () => {
    const [read, groups, orgs] = await Promise.all([
      readSkills(org),
      lookupGroups(org),
      listOrgs(),
    ]);
    if (!read.ok) throw new Error(read.message);
    if (groups.status !== "ok") throw new Error("the teams are not readable");
    const mine = (
      await Promise.all(
        groups.data.map(async (team) => {
          const members = await listGroupMembers(org, slugFromGrn(team.grn));
          if (members.status !== "ok") {
            throw new Error("a team's members are not readable");
          }
          return members.data.some((one) => one.memberGrn === bot)
            ? [team]
            : [];
        }),
      )
    ).flat();
    const applied = read.data.items.filter(
      (skill) => skill.on && skill.version !== undefined,
    );
    const shown = ({ id, name, summary }: Skill) => ({ id, name, summary });
    const whole = applied.filter((skill) => skill.target?.all);
    // A skill of several of the bot's teams is listed under the first.
    const listed = new Set(whole.map((skill) => skill.id));
    return {
      own: [],
      every: [],
      teams: mine.map((team) => ({
        name: team.name,
        skills: applied
          .filter((skill) => {
            if (listed.has(skill.id)) return false;
            if (!skill.target?.teams?.includes(team.grn)) return false;
            listed.add(skill.id);
            return true;
          })
          .map(shown),
      })),
      organization: {
        name:
          orgs.find((one) => slugFromGrn(one.grn) === org)?.name ?? String(org),
        skills: whole.map(shown),
      },
    };
  });
}

/** The text in use of one of an organization's skills. */
export async function readSkillText(
  org: string,
  skill: string,
): Promise<SkillAnswer<string>> {
  return answer(async () => {
    const { body } = await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/skills/${orgPath(skill)}/current`,
      CurrentParser,
    );
    return body;
  });
}
