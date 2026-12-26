"use server";

import { revalidatePath } from "next/cache";
import { unstable_rethrow } from "next/navigation";
import { z } from "zod";

import type {
  Named,
  Skill,
  SkillDetail,
  SkillTarget,
  SkillText,
} from "@garam/design/skills/port.ts";
import type { components } from "@garam/platform-sdk-ts/api";

import {
  GaramApiError,
  GaramUnreachableError,
  garamFetchAuthenticated,
  garamFetchEveryPage,
  parserFor,
} from "@/lib/garam";
import { slugFromGrn } from "@/lib/grn";
import { readLocale } from "@/lib/locale-server";
import { translator, type MessageKey } from "@/lib/messages";

import { lookupGroups, lookupOrgMembers, orgPath } from "./orgs";

/**
 * The console's reads and writes of an organization's skills (garam
 * ADR-0429). A refusal is answered as words, since a thrown error
 * reaches the browser with its message removed. Nothing here logs what a
 * skill says.
 */
export type SkillAnswer<T> =
  | { ok: true; data: T }
  // Stale where the page or the version in use changed since it was
  // read.
  | { ok: false; message: string; stale?: boolean };

type Schemas = components["schemas"];

const WHY: Record<string, MessageKey> = {
  "skill.changed": "skills.why.changed",
  "skill.too_many": "skills.why.tooMany",
  "skill.page_exists": "skills.why.pageExists",
  "skill.text": "skills.why.text",
};

async function answer<T>(made: () => Promise<T>): Promise<SkillAnswer<T>> {
  try {
    return { ok: true, data: await made() };
  } catch (error) {
    const t = translator(await readLocale());
    if (error instanceof GaramUnreachableError) {
      return { ok: false, message: t("skills.why.unreachable") };
    }
    if (error instanceof GaramApiError) {
      const code = error.reason?.code ?? "";
      const line = error.reason?.line;
      if (code === "skill.text" && line !== undefined) {
        return {
          ok: false,
          message: t("skills.why.textLine", { line }),
          stale: false,
        };
      }
      const said = WHY[code];
      if (said) {
        return { ok: false, message: t(said), stale: code === "skill.changed" };
      }
      if (error.status === 403) {
        return { ok: false, message: t("skills.why.forbidden") };
      }
      // A server without skills, or a skill that is gone.
      if (error.status === 404) {
        return { ok: false, message: t("skills.why.gone") };
      }
    }
    // What garam said of it is for the log; a redirect goes on.
    unstable_rethrow(error);
    console.error(error);
    return { ok: false, message: t("skills.why.failed") };
  }
}

const json = (method: string, body: unknown) => ({
  method,
  headers: { "content-type": "application/json" },
  body: JSON.stringify(body),
});

const TargetParser = z.object({
  all: z.boolean().optional(),
  teams: z.array(z.string()).optional(),
  others: z.boolean().optional(),
});

const SkillShape = {
  id: z.string(),
  name: z.string(),
  summary: z.string(),
  page: z.enum(["here", "trash", "gone"]),
  on: z.boolean(),
  target: TargetParser.optional(),
  version: z.number().int().optional(),
  changed: z.boolean().optional(),
  changedBy: z.string().optional(),
  changedAt: z.string().optional(),
};

const SkillParser = parserFor<Schemas["OrgSkill"]>()(
  z.object({
    ...SkillShape,
    draft: z
      .object({
        name: z.string(),
        summary: z.string(),
        body: z.string(),
        pageVersion: z.number().int(),
        left: z.number().int(),
      })
      .optional(),
    versions: z
      .array(
        z.object({
          version: z.number().int(),
          appliedBy: z.string(),
          appliedAt: z.string(),
        }),
      )
      .optional(),
  }),
);

const SkillPageParser = parserFor<Schemas["OrgSkillList"]>()(
  z.object({
    home: z.string().optional(),
    mayApply: z.boolean(),
    items: z.array(z.object(SkillShape)),
    nextPageToken: z.string().optional(),
  }),
);

const VersionParser = parserFor<Schemas["OrgSkillVersion"]>()(
  z.object({
    version: z.number().int(),
    name: z.string(),
    summary: z.string(),
    body: z.string(),
    appliedBy: z.string(),
    appliedAt: z.string(),
  }),
);

const skillsPath = (org: string) => `/orgs/${orgPath(org)}/skills`;

const skillPath = (org: string, skill: string) =>
  `${skillsPath(org)}/${orgPath(skill)}`;

export async function readSkills(
  org: string,
): Promise<SkillAnswer<{ mayApply: boolean; items: Skill[] }>> {
  return answer(async () => {
    let mayApply = false;
    const items = await garamFetchEveryPage(
      skillsPath(org),
      SkillPageParser,
      (page) => {
        mayApply = page.mayApply;
        return page.items;
      },
    );
    return { mayApply, items };
  });
}

/**
 * Whether the caller may apply the organization's skills, false too on a
 * server without them and where it did not say.
 */
export async function mayApplySkills(org: string): Promise<boolean> {
  try {
    const page = await garamFetchAuthenticated(
      `${skillsPath(org)}?pageSize=1`,
      SkillPageParser,
    );
    return page.mayApply;
  } catch (error) {
    unstable_rethrow(error);
    return false;
  }
}

export async function readSkill(
  org: string,
  skill: string,
): Promise<SkillAnswer<SkillDetail>> {
  return answer(() =>
    garamFetchAuthenticated(skillPath(org, skill), SkillParser),
  );
}

export async function readSkillVersion(
  org: string,
  skill: string,
  version: number,
): Promise<SkillAnswer<SkillText>> {
  return answer(async () => {
    const { name, summary, body } = await garamFetchAuthenticated(
      `${skillPath(org, skill)}/versions/${version}`,
      VersionParser,
    );
    return { name, summary, body };
  });
}

export async function createSkill(
  org: string,
  title: string,
): Promise<SkillAnswer<{ id: string }>> {
  return answer(async () => {
    const { id } = await garamFetchAuthenticated(
      skillsPath(org),
      SkillParser,
      json("POST", { title }),
    );
    // The page is a new row of Cowork's tree.
    revalidatePath(`/console/orgs/${org}/cowork`, "layout");
    return { id };
  });
}

export async function applySkill(
  org: string,
  skill: string,
  of: { pageVersion: number; seen: number; target?: SkillTarget },
): Promise<SkillAnswer<null>> {
  return answer(async () => {
    await garamFetchAuthenticated(
      `${skillPath(org, skill)}/versions`,
      SkillParser,
      json("POST", of),
    );
    return null;
  });
}

export async function changeSkill(
  org: string,
  skill: string,
  change: {
    seen?: number;
    on?: boolean;
    target?: SkillTarget;
    version?: number;
  },
): Promise<SkillAnswer<null>> {
  return answer(async () => {
    await garamFetchAuthenticated(
      skillPath(org, skill),
      SkillParser,
      json("PATCH", change),
    );
    return null;
  });
}

export async function removeSkill(
  org: string,
  skill: string,
): Promise<SkillAnswer<null>> {
  return answer(async () => {
    await garamFetchAuthenticated(skillPath(org, skill), z.unknown(), {
      method: "DELETE",
    });
    return null;
  });
}

export async function readSkillTeams(
  org: string,
): Promise<SkillAnswer<Named[]>> {
  return answer(async () => {
    const found = await lookupGroups(org);
    if (found.status !== "ok") throw new Error("the teams are not readable");
    return found.data.map((team) => ({ id: team.grn, name: team.name }));
  });
}

export async function readSkillMembers(
  org: string,
): Promise<SkillAnswer<Named[]>> {
  return answer(async () => {
    const found = await lookupOrgMembers(org);
    if (found.status !== "ok") throw new Error("the members are not readable");
    return found.data.map((member) => ({
      id: member.userGrn,
      name: member.nickname ?? slugFromGrn(member.userGrn),
    }));
  });
}
