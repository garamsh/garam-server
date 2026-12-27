"use client";

import { useRouter } from "next/navigation";

import { SkillsProvider } from "@garam/design/skills/env.tsx";
import { SkillsSettings } from "@garam/design/skills/screen.tsx";

import { coworkHref } from "../cowork/links";
import { MY_SKILLS } from "../navigation";
import { skillsPort, useSkillsEnv } from "./skills-port";

/** The organization's skills, or the one the address names. */
export function ConsoleSkills({ org, open }: { org: string; open?: string }) {
  const router = useRouter();
  const env = useSkillsEnv();
  const base = `/console/orgs/${org}/skills`;
  return (
    <SkillsProvider env={env}>
      <SkillsSettings
        port={skillsPort}
        org={org}
        open={open}
        show={(skill) =>
          router.push(skill ? `${base}/${encodeURIComponent(skill)}` : base)
        }
        openPage={(skill) => router.push(coworkHref(org, skill))}
        browse={() => router.push(MY_SKILLS)}
      />
    </SkillsProvider>
  );
}
