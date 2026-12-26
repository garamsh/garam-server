"use client";

import { useRouter } from "next/navigation";
import { useMemo } from "react";

import { SkillsProvider } from "@garam/design/skills/env.tsx";
import { SkillLibrary } from "@garam/design/skills/library.tsx";

import { libraryPort } from "./library-port";
import { useSkillsEnv } from "./skills-port";

/**
 * The skill library, and where a skill written in it goes: the chosen
 * organization, absent where the person may apply none there.
 */
export function ConsoleSkillLibrary({ org }: { org?: string }) {
  const router = useRouter();
  const env = useSkillsEnv();
  const port = useMemo(
    () =>
      libraryPort(
        org
          ? {
              org,
              written: (skill) =>
                router.push(
                  `/console/orgs/${org}/skills/${encodeURIComponent(skill)}`,
                ),
            }
          : undefined,
      ),
    [org, router],
  );
  return (
    <SkillsProvider env={env}>
      <SkillLibrary port={port} />
    </SkillsProvider>
  );
}
