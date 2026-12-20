import type { Metadata } from "next";
import Link from "next/link";

import { MemberMark } from "@/components/member-mark";
import { StatusDot, type StatusTone } from "@/components/status-dot";
import { Button } from "@garam/design/ui/button";
import { Card } from "@garam/design/ui/card";
import { getSession } from "@/features/auth";
import {
  agentDisplayName,
  getOrg,
  listGroupMembers,
  lookupAgents,
  lookupMyGroups,
  lookupOperators,
  lookupOrgMembers,
  memberName,
  resolveTeamMembers,
  slugFromGrn,
  type AgentDirectory,
  type Catalog,
  type Group,
  type Member,
  type TeamMember,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { checkPermissions } from "@/lib/permission-check";
import { translator, type Translate } from "@/lib/messages";

import {
  agentHealth,
  holderOf,
  isFailingHealth,
} from "../../../_components/agent-status";
import { ApiUnreachable } from "../../../_components/api-unreachable";
import { orgHref } from "../../../_components/navigation";
import { PageHeader } from "../../../_components/page-header";
import { RefusedRead } from "../../../_components/refused-read";
import { Section } from "../../../_components/section";

type Params = { params: Promise<{ org: string }> };

/** Titles the route with the org's name; its identifier is not a title. */
export async function generateMetadata({ params }: Params): Promise<Metadata> {
  const org = await getOrg((await params).org);
  return { title: org.status === "ok" ? `${org.data.name} — garam` : "garam" };
}

/** A read Home shows a part of, or why it shows none. */
type Part<T> =
  | { status: "ok"; data: T }
  | { status: "forbidden" }
  | { status: "unreachable" };

/**
 * One of the caller's teams, with who is in it; `members` is null
 * where the team's members were not shown to the caller.
 */
type MyTeam = { group: Group; slug: string; members: TeamMember[] | null };

/** A bot as Home's card shows it: its name and its one state. */
type BotCard = {
  name: string;
  href: string;
  status: { tone: StatusTone; label: string };
};

/** How many bots Home shows as cards; the rest are on Bots. */
const CARDS = 4;

/**
 * Who is in each of the caller's teams: one members read per team the
 * caller is in, in parallel.
 */
async function readMyTeams(
  org: string,
  groups: readonly Group[],
  people: Catalog<Member>,
  directory: AgentDirectory,
): Promise<MyTeam[]> {
  const reads = await Promise.all(
    groups.map((group) => listGroupMembers(org, slugFromGrn(group.grn))),
  );
  return groups.map((group, index) => {
    const read = reads[index];
    return {
      group,
      slug: slugFromGrn(group.grn),
      members:
        read.status === "ok"
          ? resolveTeamMembers(read.data, people, directory)
          : null,
    };
  });
}

/** A read as a catalog to name members from; a failed one names none. */
function catalog<T>(read: Part<T[]>): Catalog<T> {
  return read.status === "ok"
    ? { status: "ok", data: read.data }
    : { status: "forbidden" };
}

/**
 * Home: the organization as the person signed in meets it (ADR-0113).
 * Under its name, how many bots and people it holds; then its bots as
 * cards, failing ones first, each with its one state, or, in an
 * organization with no bot, New bot and inviting a member alone; then
 * the caller's teams with who is in each. A part with nothing in it is
 * left out rather than said empty, Needs you among them while garam
 * has no work items, and no sentence repeats the parts (ADR-0354,
 * ADR-0355). Only what the browser API serves is shown:
 * nothing waits on anyone until garam has work items, and no activity
 * is invented where garam records none. The organization is read for
 * itself, so one the caller cannot read answers 404 (ADR-0011).
 */
export default async function HomePage({ params }: Params) {
  const t = translator(await readLocale());
  const { org: slug } = await params;
  const [org, session, groups, people, agents, operators, may] =
    await Promise.all([
      getOrg(slug),
      getSession(),
      lookupMyGroups(slug),
      lookupOrgMembers(slug),
      lookupAgents(slug),
      lookupOperators(slug),
      checkPermissions(slug, {
        createBot: { action: "iam:bot.create" },
        invite: { action: "iam:org.invite" },
      }),
    ]);

  if (org.status === "unreachable") {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title={slug} description={t("nav.home")} />
        <ApiUnreachable subject={t("home.subject")} />
      </div>
    );
  }

  const href = (segment: string) => orgHref(slug, segment);
  const me = session.status === "signed-in" ? session.user.grn : null;
  const directory = { agents: catalog(agents) };

  const teams: Part<MyTeam[]> =
    groups.status !== "ok"
      ? groups
      : {
          status: "ok",
          data: await readMyTeams(
            slug,
            groups.data,
            catalog(people),
            directory,
          ),
        };

  const operatorNames = new Map(
    operators.status === "ok"
      ? operators.data.map((operator) => [operator.grn, operator.name])
      : [],
  );
  const bots: BotCard[] = (agents.status === "ok" ? agents.data : []).map(
    (agent) => {
      const health = agentHealth(
        "reported",
        agent,
        holderOf(agent, operatorNames)?.name ?? null,
        t,
      );
      return {
        name: agentDisplayName({
          name: agent.name ?? null,
          identifier: slugFromGrn(agent.grn),
        }),
        href: href(`agents/${slugFromGrn(agent.grn)}`),
        status: { tone: health.tone, label: health.label },
      };
    },
  );
  // Failing bots lead, each group in the list's order.
  const cards = [
    ...bots.filter((bot) => isFailingHealth(bot.status)),
    ...bots.filter((bot) => !isFailingHealth(bot.status)),
  ].slice(0, CARDS);

  const mayCreate = may.get("createBot") !== "denied";
  const mayInvite = may.get("invite") !== "denied";
  const alone = people.status === "ok" && people.data.length <= 1;
  const noBot = agents.status === "ok" && agents.data.length === 0;
  const newBot = (
    <Button asChild>
      <Link href={href("agents/new")}>{t("agentPage.list.newBot")}</Link>
    </Button>
  );
  const invite = (primary: boolean) => (
    <Button asChild variant={primary ? "default" : "outline"}>
      <Link href={href("members?invite")}>{t("admin.members.invite")}</Link>
    </Button>
  );

  const counts = [
    ...(agents.status === "ok"
      ? [
          t(
            agents.data.length === 1
              ? "home.count.bot.one"
              : "home.count.bot.other",
            { count: agents.data.length },
          ),
        ]
      : []),
    ...(people.status === "ok"
      ? [
          t(
            people.data.length === 1
              ? "home.count.person.one"
              : "home.count.person.other",
            { count: people.data.length },
          ),
        ]
      : []),
  ];

  return (
    <div className="flex flex-col gap-10">
      <PageHeader
        title={org.data.name}
        description={counts.length > 0 ? counts.join(" · ") : undefined}
      >
        {!noBot && alone && mayInvite && invite(false)}
      </PageHeader>

      {noBot ? (
        // A new organization's bot part is its next steps alone.
        (mayCreate || (alone && mayInvite)) && (
          <section
            aria-labelledby="start-title"
            className="flex flex-col gap-3"
          >
            <h2 id="start-title" className="sr-only">
              {t("home.start.lead")}
            </h2>
            <div className="flex flex-wrap gap-2">
              {mayCreate && newBot}
              {alone && mayInvite && invite(!mayCreate)}
            </div>
          </section>
        )
      ) : (
        <Section
          title={t("home.bots.title")}
          count={agents.status === "ok" ? bots.length : undefined}
          action={
            agents.status === "ok" ? (
              <Link
                href={href("agents")}
                className="rounded-sm text-sm text-muted-foreground outline-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50"
              >
                {t("home.bots.all")}
              </Link>
            ) : undefined
          }
          region
        >
          {agents.status === "forbidden" ? (
            <RefusedRead subject={t("home.look.refused")} />
          ) : agents.status !== "ok" ? (
            <ApiUnreachable subject={t("home.look.refused")} />
          ) : (
            <ul className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
              {cards.map((bot) => (
                <li key={bot.href} className="flex">
                  <Link
                    href={bot.href}
                    className="flex w-full min-w-0 items-center gap-3 rounded-xl border bg-card p-4 outline-none transition-[border-color,box-shadow,translate] duration-150 hover:-translate-y-px hover:border-foreground/15 hover:shadow-sm focus-visible:ring-3 focus-visible:ring-ring/50 motion-reduce:transition-none motion-reduce:hover:translate-y-0"
                  >
                    <MemberMark kind="agent" name={bot.name} />
                    <span className="flex min-w-0 flex-col gap-0.5">
                      <span className="truncate font-medium">{bot.name}</span>
                      <StatusDot {...bot.status} />
                    </span>
                  </Link>
                </li>
              ))}
            </ul>
          )}
        </Section>
      )}

      {(teams.status !== "ok" || teams.data.length > 0) && (
        <Section
          title={t("home.groups.title")}
          count={teams.status === "ok" ? teams.data.length : undefined}
          region
        >
          {teams.status === "unreachable" ? (
            <ApiUnreachable subject={t("home.groups.subject")} />
          ) : teams.status === "forbidden" ? (
            <RefusedRead subject={t("home.groups.refused")} />
          ) : (
            <ul className="grid gap-3 lg:grid-cols-2">
              {teams.data.map((team) => (
                <li key={team.slug} className="flex">
                  <TeamCard t={t} org={slug} team={team} me={me} />
                </li>
              ))}
            </ul>
          )}
        </Section>
      )}
    </div>
  );
}

/** One of the caller's teams and who is in it, people and agents. */
function TeamCard({
  t,
  org,
  team,
  me,
}: {
  t: Translate;
  org: string;
  team: MyTeam;
  me: string | null;
}) {
  return (
    <Card className="w-full gap-3 p-4">
      <Link
        href={orgHref(org, `teams/${team.slug}`)}
        className="flex items-center gap-2 self-start rounded-sm font-medium underline-offset-4 outline-none hover:underline focus-visible:ring-3 focus-visible:ring-ring/50"
      >
        <MemberMark kind="team" name={team.group.name} />
        {team.group.name}
      </Link>
      {team.members === null ? (
        <p className="text-muted-foreground">{t("home.team.hidden")}</p>
      ) : (
        <ul className="flex flex-col gap-2">
          {team.members.map((member) => (
            <li key={member.grn} className="flex items-center gap-2">
              {member.kind === "unknown" ? (
                <span aria-hidden className="size-6 shrink-0" />
              ) : (
                <MemberMark kind={member.kind} name={memberName(t, member)} />
              )}
              <span className="min-w-0 truncate">{memberName(t, member)}</span>
              <span className="text-muted-foreground">
                {member.grn === me
                  ? t("home.team.you")
                  : member.kind === "unknown"
                    ? t("home.team.unknown")
                    : member.kind === "agent"
                      ? t("home.team.agent")
                      : t("home.team.person")}
              </span>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}
