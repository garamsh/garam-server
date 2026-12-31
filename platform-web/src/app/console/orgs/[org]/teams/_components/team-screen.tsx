"use client";

import { useTeamSeats } from "@garam/design/seats/team-seats.tsx";
import { TeamsProvider, type TeamsEnv } from "@garam/design/teams/env.tsx";
import type { Seat } from "@garam/design/seats/port.ts";
import type { TeamsPort } from "@garam/design/teams/port.ts";
import { TeamsScreen, type TeamsPart } from "@garam/design/teams/teams.tsx";
import { onHandedChange, putHanded } from "@garam/design/hooks/use-handed";
import type { Word } from "@garam/design/teams/words.ts";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { Suspense, useEffect, useMemo, useState } from "react";

import {
  changeTeam,
  endTeam,
  joinTeam,
  leaveTeam,
  mailTeam,
  makeTeam,
  readAbouts,
  readTeamsScreen,
  type Answer,
  type ScreenBot,
} from "@/features/orgs/actions";
import type { CoworkPerson } from "@/features/orgs";
import { slugFromGrn } from "@/lib/grn";
import type { Translate } from "@/lib/messages";
import { writeAddress } from "@/hooks/use-address";
import { useTranslator } from "@/lib/messages/locale-context";

import { seatsEnv, seatsPort } from "../../../../_components/seats/seats-port";
import { SeatsProvider } from "../../../../_components/seats/seat-list";
import { orgHref } from "../../../../_components/navigation";
import { OpenMenu } from "../../../../_components/tasks/open-menu";
import { useSkills } from "../../../../_components/skills/skills-port";
import { ConsoleTeamSkills } from "../../../../_components/skills/team";
import {
  isClusterBot,
  readStatuses,
} from "../../../../_components/use-statuses";
import { giveTaskFrom } from "./give-task";
import { TeamsHome } from "./teams-home";

async function taken<T>(answer: Promise<Answer<T>>): Promise<T> {
  const found = await answer;
  if (found.ok) return found.data;
  throw new Error(found.message);
}

// The screen reads the teams again where this changes, so it is
// one function for good.
const why = (error: unknown) =>
  error instanceof Error ? error.message : String(error);

// The console's answers to the Teams screen. It reads all of it in one
// request, made when the screen asks for the teams, which it does first.
function teamsPort(translate: Translate, bots: Map<string, ScreenBot>) {
  type Screen = Extract<
    Awaited<ReturnType<typeof readTeamsScreen>>,
    { ok: true }
  >["data"];
  let screen: Promise<Screen>;
  // Started with the screen's read, so that neither waits for the other.
  let standing: ReturnType<typeof readStatuses>;
  // The members' lines, asked as soon as the screen's read says who
  // they are, without waiting for how they stand.
  let lines: { of: string; found: Promise<Record<string, string>> };
  const read = async (org: string) => {
    const found = await readTeamsScreen(org).catch(() => {
      throw new Error(translate("teams.w.why.unreachable"));
    });
    if (!found.ok) throw new Error(found.message);
    bots.clear();
    for (const bot of found.data.bots ?? []) bots.set(bot.id, bot);
    const ids = [...(found.data.members ?? []), ...(found.data.bots ?? [])].map(
      ({ id }) => id,
    );
    lines = { of: ids.join(), found: aboutsOf(org, ids) };
    // The screen says nothing of a line it could not read.
    lines.found.catch(() => {});
    return found.data;
  };
  const aboutsOf = async (org: string, ids: string[]) =>
    ids.length ? taken(readAbouts(org, ids)) : {};
  const port: TeamsPort = {
    teams: async (org) => {
      screen = read(org);
      standing = readStatuses(org).catch(() => null);
      return (await screen).teams;
    },
    teamMembers: async (_org, team) => {
      const held = (await screen).held[team];
      if (!held) throw new Error(translate("teams.w.why.unreachable"));
      return held;
    },
    members: async () => (await screen).members ?? undefined,
    abouts: async (org, ids) =>
      new Map(
        Object.entries(
          await (ids.join() === lines.of ? lines.found : aboutsOf(org, ids)),
        ),
      ),
    teamBots: async () => {
      const found = (await screen).bots;
      if (!found) throw new Error(translate("teams.w.why.unreachable"));
      return found;
    },
    botsPartly: async () => (await screen).botsPartly,
    presence: async () => {
      const { presence, bots } = await screen;
      // A cluster's bot always has a mark, offline where not read.
      const cluster = (bots ?? []).filter((bot) => isClusterBot(bot.id));
      if (cluster.length === 0) return presence;
      const read = await standing;
      return [
        ...presence.filter((one) => !isClusterBot(one.who)),
        ...cluster.map(({ id }) => ({
          who: id,
          status: read?.who[id] ?? "offline",
          label: read?.why[id] ?? translate("console.agentStatus.notChecked"),
          doing: presence.find((one) => one.who === id)?.doing,
        })),
      ];
    },
    doing: async () =>
      new Map(
        (await screen).presence.flatMap(({ who, doing }) =>
          doing ? [[who, doing] as const] : [],
        ),
      ),
    denied: async () => new Set((await screen).denied),
    createTeam: (org, name, parent) => taken(makeTeam(org, name, parent)),
    renameTeam: (org, team, name) => taken(changeTeam(org, team, { name })),
    moveTeam: (org, team, parent) => taken(changeTeam(org, team, { parent })),
    deleteTeam: (org, team) => taken(endTeam(org, team)),
    addTeamMember: (org, team, id) => taken(joinTeam(org, team, id)),
    removeTeamMember: (org, team, id) => taken(leaveTeam(org, team, id)),
    mailTeam: (org, team, body) => taken(mailTeam(org, team, body)),
  };
  return port;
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

// The open team's tab, `?tab=`. The team's page holds it itself, so it
// is put in from the address, and heard where a press changes it there.
function useTeamTab(team: string | undefined, asked: string | null) {
  const tab = asked === "skills" ? "skills" : "members";
  useEffect(() => {
    if (!team) return;
    const name = `team.tab ${team}`;
    putHanded(name, tab);
    return onHandedChange((changed, value) => {
      if (changed !== name) return;
      writeAddress({ tab: value === "skills" ? "skills" : null }, "push");
    });
  }, [team, tab]);
}

/**
 * The organization's Teams screen (garam ADR-0398), the one the desktop
 * draws too. The open team and the view are kept in the address.
 */
export function TeamScreen({
  org,
  assignees,
  orgName,
  opensSkills = false,
  children,
}: {
  org: string;
  // As the organization is called; its slug where that was not read.
  orgName?: string;
  // Whether a skill's own page is the person's to open.
  opensSkills?: boolean;
  // Whom a task may be written for; absent where none may be made.
  assignees?: CoworkPerson[];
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
  useTeamTab(team, query.get("tab"));
  const bots = useMemo(() => new Map<string, ScreenBot>(), []);
  const port = useMemo(() => teamsPort(translate, bots), [translate, bots]);
  const giveTask = useMemo(
    () => (assignees ? giveTaskFrom(org, assignees) : undefined),
    [org, assignees],
  );
  // The view chosen last is the one the menu comes back to.
  const kept = `garam.teams.view.${org}`;
  const bare = path === base && !query.toString();
  useEffect(() => {
    const last = window.localStorage.getItem(kept) as TeamsPart | null;
    if (bare && last && QUERIES[last]) {
      router.replace(`${base}${QUERIES[last]}`);
    }
    // Only on arrival: later, the address is what was chosen.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  const seatWords = useMemo(() => seatsEnv(translate), [translate]);
  // A seat to write to, by address, where a list of bots led here.
  const write = query.get("write") ?? undefined;
  // The blocks count every seat, where the app's parts list the open ones.
  const [allSeats, setAllSeats] = useState<Seat[]>();
  const counted = useMemo<typeof seatsPort>(
    () => ({
      ...seatsPort,
      seats: async (of) => {
        const read = await seatsPort.seats(of);
        setAllSeats(read);
        return read;
      },
    }),
    [],
  );
  const { seats, list, more, dialog } = useTeamSeats(
    seatWords,
    counted,
    org,
    write,
  );
  // The team left last, for the focus to go back to.
  const [left, setLeft] = useState<string>();
  if (team && team !== left) setLeft(team);
  // A server without skills has no tab for them.
  const hasSkills = !!useSkills(org).data;
  const env = useMemo<TeamsEnv>(
    () => ({
      t: (word: Word, values) => translate(`teams.w.${word}`, values),
      why,
      looks: new Map(),
      menu: <OpenMenu />,
      giveTask,
      seats,
      skills: hasSkills
        ? (team, counted) => (
            <ConsoleTeamSkills
              key={team.grn}
              org={org}
              orgName={orgName ?? org}
              team={{ id: team.grn, name: team.name }}
              opens={opensSkills}
              counted={counted}
            />
          )
        : undefined,
      access: (to) =>
        router.push(`${base}/${encodeURIComponent(to.id)}/access`),
    }),
    [
      translate,
      router,
      base,
      giveTask,
      seats,
      hasSkills,
      org,
      orgName,
      opensSkills,
    ],
  );
  // A team's permissions are a page of the console's own under this
  // layout.
  if (team?.includes("/")) return children;
  const choose = (to: TeamsPart) => {
    window.localStorage.setItem(kept, to);
    router.push(`${base}${QUERIES[to]}`);
  };
  const showMember = (id: string, bot: boolean) => {
    const slug = slugFromGrn(id);
    router.push(
      !bot
        ? orgHref(org, `people/${slug}`)
        : bots.get(id)?.listed
          ? `${orgHref(org, "agents")}?bot=${slug}`
          : orgHref(org, `agents/${slug}`),
    );
  };
  // The screen holds what was read; only the address moves.
  const go = (to?: string) =>
    window.history.pushState(
      null,
      "",
      `${to ? `${base}/${encodeURIComponent(to)}` : base}${QUERIES[part]}`,
    );
  const screen = (
    <div
      data-fill
      className="flex h-full min-h-0 flex-1 flex-col peer-[:not(:empty)]:hidden"
    >
      <TeamsProvider env={env}>
        {team === undefined && (part === "dashboard" || part === "teams") ? (
          <TeamsHome
            port={port}
            org={org}
            view={part}
            show={choose}
            showMember={showMember}
            open={go}
            back={left}
            seats={allSeats}
          />
        ) : (
          <TeamsScreen
            port={port}
            org={org}
            part={part}
            show={choose}
            showMember={showMember}
            at={{
              team,
              // The screen holds what was read; only the address moves.
              go,
            }}
          >
            <div className="flex flex-col gap-6 overflow-y-auto p-4 md:p-10">
              <SeatsProvider value={{ list, more }}>
                {team === undefined && children}
              </SeatsProvider>
            </div>
          </TeamsScreen>
        )}
      </TeamsProvider>
    </div>
  );
  // A team's route draws nothing, unless it says the team isn't there.
  // Its own boundary keeps that answer from holding back the screen's
  // streamed markup.
  return (
    <>
      <div className="peer contents">
        <Suspense>{team !== undefined && children}</Suspense>
      </div>
      {screen}
      {dialog}
    </>
  );
}
