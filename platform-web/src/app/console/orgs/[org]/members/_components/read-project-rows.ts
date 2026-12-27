import {
  kindFromGrn,
  listGroupMembers,
  listProjectMembers,
  lookupGroups,
  slugFromGrn,
  type Member,
  type Project,
} from "@/features/orgs";

import { orgHref } from "../../../../_components/navigation";
import type { ProjectRow } from "./project-list";

/**
 * Who each project holds: the teams and people named in it, and how
 * many distinct people and bots that comes to with each team opened.
 * A row whose lists were not all read says so rather than counting
 * short.
 */
export async function readProjectRows(
  org: string,
  projects: readonly Project[],
  // Absent where the organization's people were not read.
  people: readonly Member[] | undefined,
  noName: string,
): Promise<ProjectRow[]> {
  const groups = await lookupGroups(org);
  const teamNames = new Map(
    (groups.status === "ok" ? groups.data : []).map((group) => [
      group.grn,
      group.name,
    ]),
  );
  const nicknames = new Map(
    people?.map((person) => [person.userGrn, person.nickname]),
  );
  // A team in several projects is read once.
  const teams = new Map<string, ReturnType<typeof listGroupMembers>>();
  const membersOf = (grn: string) => {
    const read = teams.get(grn) ?? listGroupMembers(org, slugFromGrn(grn));
    teams.set(grn, read);
    return read;
  };

  return Promise.all(
    projects.map(async (project): Promise<ProjectRow> => {
      const id = slugFromGrn(project.grn);
      const row = {
        id,
        name: project.name,
        href: orgHref(org, `projects/${id}`),
      };
      const direct = await listProjectMembers(org, id);
      if (direct.status !== "ok") return row;
      const all = direct.data.map((member) => member.memberGrn);
      const inTeams = await Promise.all(
        all.filter((grn) => kindFromGrn(grn) === "team").map(membersOf),
      );
      // The teams first, then the people; bots are only counted.
      const named: (string | undefined)[] = [
        ...all
          .filter((grn) => kindFromGrn(grn) === "team")
          .map((grn) => teamNames.get(grn)),
        ...all
          .filter((grn) => kindFromGrn(grn) === "person")
          .map((grn) => (people ? (nicknames.get(grn) ?? noName) : undefined)),
      ];
      // One name missing would read as one member fewer.
      const names = named.every((name) => name !== undefined)
        ? named
        : undefined;
      const everyone = new Set(all);
      for (const read of inTeams) {
        if (read.status !== "ok") return row;
        for (const member of read.data) everyone.add(member.memberGrn);
      }
      const count = (kind: string) =>
        [...everyone].filter((grn) => kindFromGrn(grn) === kind).length;
      return {
        ...row,
        held: { names, people: count("person"), bots: count("agent") },
      };
    }),
  );
}
