"use client";

import { TeamsProvider, type TeamsEnv } from "@garam/design/teams/env.tsx";
import type { TeamsPort } from "@garam/design/teams/port.ts";
import { TeamsScreen, type TeamsPart } from "@garam/design/teams/teams.tsx";
import type { Word } from "@garam/design/teams/words.ts";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useMemo } from "react";

import {
  changeTeam,
  endTeam,
  joinTeam,
  leaveTeam,
  makeTeam,
  readPeople,
  readReports,
  readTeamBots,
  readTeamMembers,
  readTeams,
  type Answer,
} from "@/features/orgs/actions";
import { slugFromGrn } from "@/lib/grn";
import { useTranslator } from "@/lib/messages/locale-context";

import { orgHref } from "../../../../_components/navigation";

async function taken<T>(answer: Promise<Answer<T>>): Promise<T> {
  const found = await answer;
  if (found.ok) return found.data;
  throw new Error(found.message);
}

// The console's answers to the Teams screen.
function teamsPort(): TeamsPort {
  return {
    teams: (org) => taken(readTeams(org)),
    teamMembers: (org, team) => taken(readTeamMembers(org, team)),
    members: (org) => taken(readPeople(org)),
    teamBots: (org) => taken(readTeamBots(org)),
    presence: (org) => taken(readReports(org)),
    doing: async (org) =>
      new Map(
        (await taken(readReports(org))).flatMap(({ who, doing }) =>
          doing ? [[who, doing] as const] : [],
        ),
      ),
    createTeam: (org, name, parent) => taken(makeTeam(org, name, parent)),
    renameTeam: (org, team, name) => taken(changeTeam(org, team, { name })),
    moveTeam: (org, team, parent) => taken(changeTeam(org, team, { parent })),
    deleteTeam: (org, team) => taken(endTeam(org, team)),
    addTeamMember: (org, team, id) => taken(joinTeam(org, team, id)),
    removeTeamMember: (org, team, id) => taken(leaveTeam(org, team, id)),
  };
}

function partOf(query: URLSearchParams): TeamsPart {
  if (query.get("view") !== "list") return "dashboard";
  const kind = query.get("kind");
  return kind === "person" ? "people" : kind === "bot" ? "bots" : "teams";
}

const QUERIES: Record<TeamsPart, string> = {
  dashboard: "",
  teams: "?view=list",
  people: "?view=list&kind=person",
  bots: "?view=list&kind=bot",
};

/**
 * The organization's Teams screen (garam ADR-0398), the one the desktop
 * draws too. The open team and the view are kept in the address.
 */
export function TeamScreen({
  org,
  children,
}: {
  org: string;
  // The list of the people or of the bots, where one is shown.
  children?: React.ReactNode;
}) {
  const translate = useTranslator();
  const router = useRouter();
  const path = usePathname();
  const query = useSearchParams();
  const part = partOf(query);
  const base = orgHref(org, "teams");
  const below = path.startsWith(`${base}/`) && path.slice(base.length + 1);
  const team = below ? decodeURIComponent(below) : undefined;
  const port = useMemo(() => teamsPort(), []);
  const env = useMemo<TeamsEnv>(
    () => ({
      t: (word: Word, values) => translate(`teams.w.${word}`, values),
      why: (error) => (error instanceof Error ? error.message : String(error)),
      looks: new Map(),
      // As the console draws a bot wherever else it lists one.
      seed: (bot) => bot.name,
      access: (to) =>
        router.push(`${base}/${encodeURIComponent(to.id)}/access`),
    }),
    [translate, router, base],
  );
  return (
    <div data-fill className="flex h-full min-h-0 flex-1 flex-col">
      <TeamsProvider env={env}>
        <TeamsScreen
          port={port}
          org={org}
          part={part}
          show={(to) => router.push(`${base}${QUERIES[to]}`)}
          showMember={(id, bot) =>
            router.push(
              orgHref(org, `${bot ? "agents" : "people"}/${slugFromGrn(id)}`),
            )
          }
          at={{
            team,
            // The screen holds what was read; only the address moves.
            go: (to) =>
              window.history.pushState(
                null,
                "",
                `${to ? `${base}/${encodeURIComponent(to)}` : base}${QUERIES[part]}`,
              ),
          }}
        >
          <div className="flex flex-col gap-6 overflow-y-auto p-4 md:p-10">
            {children}
          </div>
        </TeamsScreen>
      </TeamsProvider>
    </div>
  );
}
