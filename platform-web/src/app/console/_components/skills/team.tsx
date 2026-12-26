"use client";

import { useRouter } from "next/navigation";
import { useMemo } from "react";

import { SkillsProvider } from "@garam/design/skills/env.tsx";
import { TeamSkillsTab } from "@garam/design/skills/team-skills.tsx";

import { libraryPort } from "./library-port";
import { skillsPort, useSkillsEnv } from "./skills-port";

// Adding to a team writes no skill, so one port serves every team.
const library = libraryPort(undefined);

/** A team's skills tab (garam ADR-0431). */
export function ConsoleTeamSkills({
  org,
  orgName,
  team,
  opens,
  counted,
}: {
  org: string;
  orgName: string;
  // By its GRN, as a skill's target names it.
  team: { id: string; name: string };
  // Whether a skill's own page is the person's to open.
  opens: boolean;
  counted: (count: number) => void;
}) {
  const router = useRouter();
  const env = useSkillsEnv();
  const show = useMemo(
    () =>
      opens
        ? (skill: string) =>
            router.push(
              `/console/orgs/${org}/skills/${encodeURIComponent(skill)}`,
            )
        : undefined,
    [opens, org, router],
  );
  return (
    <SkillsProvider env={env}>
      <TeamSkillsTab
        port={skillsPort}
        org={org}
        orgName={orgName}
        team={team}
        library={library}
        show={show}
        counted={counted}
      />
    </SkillsProvider>
  );
}
