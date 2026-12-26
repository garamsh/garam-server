"use client";

import { useRouter } from "next/navigation";

import { SkillsProvider } from "@garam/design/skills/env.tsx";
import { SkillsStart } from "@garam/design/skills/start.tsx";

import { coworkHref } from "../cowork/links";
import { skillsPort, useSkillsEnv } from "./skills-port";

/** What Cowork's skills row opens while the organization has no skill. */
export function ConsoleSkillsStart({ org }: { org: string }) {
  const router = useRouter();
  const env = useSkillsEnv();
  return (
    <SkillsProvider env={env}>
      <SkillsStart
        port={skillsPort}
        org={org}
        openPage={(skill) => router.push(coworkHref(org, skill))}
      />
    </SkillsProvider>
  );
}
