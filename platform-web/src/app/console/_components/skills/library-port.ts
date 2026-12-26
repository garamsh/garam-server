import type { LibraryPort } from "@garam/design/skills/library-port.ts";

import {
  addPublicSkill,
  readLibraryOrgs,
  readSkillLibrary,
  writeSkill,
} from "@/features/orgs/actions";

import { taken } from "./skills-port";

/**
 * The console's answers to the skill library (garam ADR-0431). What a
 * person's own bots use is kept by the desktop app, and no repository or
 * file is read here, so the port leaves those out.
 */
export function libraryPort(
  // The organization a skill written here is made in, absent where the
  // person may apply none there.
  writes: { org: string; written: (skill: string) => void } | undefined,
): LibraryPort {
  return {
    browse: () => taken(readSkillLibrary()),
    add: async ({ source, sha256, to }) => {
      if (source.kind !== "public" || !("org" in to)) {
        throw new Error("the console adds public skills to organizations");
      }
      await taken(
        addPublicSkill(to.org, {
          skill: source.id,
          version: source.version,
          sha256,
          target: to.target,
        }),
      );
    },
    orgs: () => taken(readLibraryOrgs()),
    save: writes
      ? async (own) => {
          const { id } = await taken(writeSkill(writes.org, own));
          writes.written(id);
        }
      : undefined,
  };
}
