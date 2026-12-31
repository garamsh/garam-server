"use client";

import { openMore } from "@garam/design/teams/context-menu.ts";
import { TeamDialog, type TeamChange } from "@garam/design/teams/dialog.tsx";
import { useEnv } from "@garam/design/teams/env.tsx";
import { Face, LEAD_FACE } from "@garam/design/teams/faces.tsx";
import { KindChoice, ofKind, type Kind } from "@garam/design/teams/kinds.tsx";
import { TeamList } from "@garam/design/teams/list.tsx";
import { TeamMember } from "@garam/design/teams/member.tsx";
import { TeamMenu } from "@garam/design/teams/menu.tsx";
import type { Team, TeamsPort } from "@garam/design/teams/port.ts";
import { VacantSeats } from "@garam/design/teams/seat-row.tsx";
import { rollOf } from "@garam/design/teams/tree.ts";
import { useTeams, type Teamwork } from "@garam/design/teams/use-teams.ts";
import { Rows } from "@garam/design/components/rows-loading";
import type { Seat } from "@garam/design/seats/port.ts";
import { Button } from "@garam/design/ui/button";
import { useEffect, useState } from "react";

import { useTranslator } from "@/lib/messages/locale-context";

import { FindField } from "../../../../_components/frame/table";

// How much of a team a block shows.
const BLOCK_FACES = 5;

/**
 * The console's Teams screen with no team open: each team at the top as
 * a block of what is managed of it, or the app's list of the teams.
 */
export function TeamsHome({
  port,
  org,
  view,
  show,
  showMember,
  open,
  back,
  seats,
}: {
  port: TeamsPort;
  org: string;
  view: "dashboard" | "teams";
  show: (view: "dashboard" | "teams") => void;
  showMember: (id: string, bot: boolean) => void;
  open: (team: string) => void;
  // The team that was open last, which takes the focus again.
  back?: string;
  // The organization's seats, absent until they are read.
  seats?: Seat[];
}) {
  const { t } = useEnv();
  const translate = useTranslator();
  const work = useTeams(port, org);
  const [find, setFind] = useState("");
  const [turned, setTurned] = useState<ReadonlySet<string>>(new Set());
  const [change, setChange] = useState<TeamChange>();
  const teams = work.teams ?? [];
  const wanted = find.trim().toLocaleLowerCase();
  const found = wanted
    ? teams.filter((one) => one.name.toLocaleLowerCase().includes(wanted))
    : work.tree.top;
  const read = !!work.teams;
  useEffect(() => {
    if (!back || !read) return;
    document.querySelector<HTMLElement>(`[data-team="${back}"]`)?.focus();
  }, [back, read]);
  const turn = (id: string) =>
    setTurned((now) => {
      const next = new Set(now);
      if (!next.delete(id)) next.add(id);
      return next;
    });
  const views = (["dashboard", "teams"] as const).map((one) => (
    <button
      key={one}
      type="button"
      aria-pressed={view === one}
      onClick={() => show(one)}
    >
      {t(one === "dashboard" ? "team.view.dashboard" : "team.view.list")}
    </button>
  ));
  return (
    <div data-console-teams="">
      <div data-console-teams-head="">
        <h1>{t("menu.teams")}</h1>
        <div role="group" aria-label={t("team.view")}>
          {views}
        </div>
        {work.teams && work.may("create") && (
          <Button onClick={() => setChange({ kind: "create", parent: "" })}>
            {translate("console.teamsHome.create")}
          </Button>
        )}
        <span aria-hidden />
        <FindField
          label={translate("console.teamsHome.find")}
          value={find}
          onChange={setFind}
        />
      </div>
      {work.failure && (
        <div className="flex flex-wrap items-center gap-3">
          <p role="alert" className="text-xs text-danger">
            {t("team.readFailed", { reason: work.failure })}
          </p>
          <Button variant="outline" size="sm" onClick={work.refresh}>
            {t("team.retry")}
          </Button>
        </div>
      )}
      {work.peopleUnread && (
        <p role="alert" className="text-xs text-danger">
          {t("team.peopleUnread")}
        </p>
      )}
      {work.botsUnread && (
        <p role="alert" className="text-xs text-danger">
          {t("team.botsUnread")}
        </p>
      )}
      {!work.teams ? (
        !work.failure && <Rows label={t("team.reading")} />
      ) : (
        <>
          {teams.length === 0 ? null : found.length === 0 ? (
            <p className="text-muted-foreground">{t("team.noneFound")}</p>
          ) : view === "teams" ? (
            <div data-console-teams-list="">
              <TeamList
                work={work}
                teams={found}
                flat={!!wanted}
                turned={turned}
                turn={turn}
                open={(team) => open(team.id)}
                ask={setChange}
              />
            </div>
          ) : (
            <ul aria-label={t("team.list")} data-console-blocks="">
              {found.map((team) => (
                <Block
                  key={team.id}
                  work={work}
                  team={team}
                  seats={seats}
                  open={open}
                  ask={setChange}
                />
              ))}
            </ul>
          )}
          {!wanted && <Unassigned work={work} show={showMember} />}
        </>
      )}
      {change && (
        <TeamDialog
          port={port}
          org={org}
          work={work}
          change={change}
          close={() => setChange(undefined)}
          done={(made) => {
            setChange(undefined);
            // Nothing the screen reads changes with a message.
            if (made.kind !== "mail") work.refresh();
          }}
        />
      )}
    </div>
  );
}

// One team. Every row keeps its height where it has nothing to say, so
// that blocks beside one another line up.
function Block({
  work,
  team,
  seats,
  open,
  ask,
}: {
  work: Teamwork;
  team: Team;
  seats?: Seat[];
  open: (team: string) => void;
  ask: (change: TeamChange) => void;
}) {
  const { t } = useEnv();
  const translate = useTranslator();
  const within = work.tree.within(team);
  const roll = rollOf(within, work.members);
  const under = work.tree.under(team);
  const grns = new Set(within.map((one) => one.grn));
  const held = seats?.filter((seat) => seat.teams.some((g) => grns.has(g)));
  const none = translate("console.teamsHome.none");
  return (
    <li onContextMenu={openMore}>
      <div>
        <h2>
          <button
            type="button"
            data-team={team.id}
            onClick={() => open(team.id)}
          >
            {team.name}
          </button>
        </h2>
        <span>
          <TeamMenu team={team} work={work} ask={ask} />
        </span>
      </div>
      <p title={team.about}>{team.about}</p>
      <div data-console-faces="">
        {roll.state !== "read" ? (
          <span>{t(`team.members.${roll.state}`)}</span>
        ) : roll.members.length === 0 ? (
          <span>{translate("console.teamsHome.empty")}</span>
        ) : (
          <>
            {roll.members.slice(0, BLOCK_FACES).map((id) => (
              <span key={id} title={work.person(id).name}>
                <Face person={work.person(id)} size={LEAD_FACE} />
                <span className="sr-only">{work.person(id).name}</span>
              </span>
            ))}
            {roll.members.length > BLOCK_FACES && (
              <span>
                {t("team.more", {
                  count: String(roll.members.length - BLOCK_FACES),
                })}
              </span>
            )}
          </>
        )}
      </div>
      <dl>
        <div>
          <dt>{translate("console.teamsHome.subteams")}</dt>
          <dd data-none={under.length === 0 || undefined}>
            {under.map((one) => one.name).join(", ") || none}
          </dd>
        </div>
        <div>
          <dt>{translate("console.teamsHome.seats")}</dt>
          <dd data-none={held?.length === 0 || undefined}>
            {held === undefined
              ? ""
              : held.length === 0
                ? none
                : translate("console.teamsHome.seatCount", {
                    total: String(held.length),
                    open: String(
                      held.filter((seat) => seat.state !== "filled").length,
                    ),
                  })}
          </dd>
        </div>
      </dl>
    </li>
  );
}

// The people and bots no team holds, and the seats no team holds, known
// only once every team's members are read.
function Unassigned({
  work,
  show,
}: {
  work: Teamwork;
  show: (id: string, bot: boolean) => void;
}) {
  const { t, seats } = useEnv();
  const [kind, setKind] = useState<Kind>("all");
  const vacant = seats?.loose ?? [];
  const roll = rollOf(work.teams ?? [], work.members);
  const held = new Set(roll.state === "read" ? roll.members : []);
  const rest =
    roll.state === "read"
      ? [...work.people.values()].filter((one) => !held.has(one.id))
      : [];
  if (roll.state === "read" && rest.length === 0 && vacant.length === 0)
    return null;
  return (
    <section aria-label={t("team.unassigned")} className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="flex-1 text-sm font-semibold whitespace-nowrap">
          {t("team.unassigned")}
          {roll.state === "read" &&
            !work.botsUnread &&
            !work.peopleUnread &&
            ` ${rest.length}`}
        </h2>
        <KindChoice kind={kind} choose={setKind} />
      </div>
      {roll.state !== "read" && (
        <p
          role={roll.state === "unread" ? "alert" : "status"}
          className="text-xs text-muted-foreground"
        >
          {t(`team.unassigned.${roll.state}`)}
        </p>
      )}
      <ul>
        {rest
          .filter((one) => ofKind(one, kind))
          .map((person) => (
            <TeamMember
              key={person.id}
              person={person}
              actions={[
                {
                  label: t("team.show"),
                  run: () => show(person.id, person.bot),
                },
              ]}
            />
          ))}
      </ul>
      {seats && kind === "all" && (
        <VacantSeats title={seats.vacant(vacant.length)} seats={vacant} />
      )}
    </section>
  );
}
