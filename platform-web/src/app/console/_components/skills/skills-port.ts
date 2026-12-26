import { unstable_rethrow } from "next/navigation";
import { useCallback, useMemo } from "react";

import { type SkillsEnv, useRead } from "@garam/design/skills/env.tsx";
import type { SkillsPort } from "@garam/design/skills/port.ts";

import {
  applySkill,
  changeSkill,
  createSkill,
  readSkill,
  readSkillMembers,
  readSkills,
  readSkillTeams,
  readSkillVersion,
  removeSkill,
  type SkillAnswer,
} from "@/features/orgs/actions";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";

class Refused extends Error {
  constructor(
    message: string,
    readonly stale: boolean,
  ) {
    super(message);
  }
}

export async function taken<T>(answer: Promise<SkillAnswer<T>>): Promise<T> {
  let found: SkillAnswer<T>;
  try {
    found = await answer;
  } catch (error) {
    unstable_rethrow(error);
    console.error(error);
    throw new Refused("", false);
  }
  if (found.ok) return found.data;
  throw new Refused(found.message, found.stale === true);
}

/** The console's answers to the skills' screens. */
export const skillsPort: SkillsPort = {
  skills: (org) => taken(readSkills(org)),
  skill: (org, skill) => taken(readSkill(org, skill)),
  version: (org, skill, version) =>
    taken(readSkillVersion(org, skill, version)),
  create: (org, title) => taken(createSkill(org, title)),
  apply: (org, skill, of) => taken(applySkill(org, skill, of)),
  change: (org, skill, change) => taken(changeSkill(org, skill, change)),
  remove: (org, skill) => taken(removeSkill(org, skill)),
  teams: (org) => taken(readSkillTeams(org)),
  members: (org) => taken(readSkillMembers(org)),
};

/** The words of the skills' screens, in the console's catalogue. */
export function useSkillsEnv(): SkillsEnv {
  const translate = useTranslator();
  const locale = useLocale();
  return useMemo(() => {
    const format = new Intl.DateTimeFormat(locale, {
      dateStyle: "medium",
      timeStyle: "short",
    });
    return {
      t: (word, values) => translate(word, values),
      why: (error) =>
        error instanceof Error && error.message
          ? error.message
          : translate("skills.why.unreachable"),
      stale: (error) => error instanceof Refused && error.stale,
      when: (at) => format.format(new Date(at)),
    };
  }, [translate, locale]);
}

/**
 * The organization's skills as its server answers them, absent while
 * they are read, on a server without them and where the read failed, so
 * that no row is drawn for them then.
 */
export function useSkills(org: string) {
  const load = useCallback(() => skillsPort.skills(org), [org]);
  return useRead(load);
}
