import type { Metadata } from "next";
import Link from "next/link";

import { MemberMark } from "@/components/member-mark";
import { getSession } from "@/features/auth";
import {
  agentDisplayName,
  directoryAgents,
  type DirectoryAgent,
  getOrg,
  lookupAgents,
  lookupChatBots,
  lookupOrgMembers,
  lookupPresence,
  lookupRegisteredBots,
  slugFromGrn,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";
import { cn } from "@garam/design/lib/class-names";
import { Banner } from "@garam/design/components/banner";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { orgHref } from "../../../_components/navigation";
import { PageHeader } from "../../../_components/page-header";
import { PresenceDot } from "../../../_components/presence-dot";
import { RefusedRead } from "../../../_components/refused-read";

/** Head metadata for the people route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("people.pageTitle") };
}

type Params = {
  params: Promise<{ org: string }>;
  // `embedded` is the Teams screen's, which has its own title and
  // filter; an address gives only strings, so none sets it.
  searchParams: Promise<{ kind?: string; embedded?: boolean }>;
};

const KINDS = ["all", "people", "bots"] as const;
type Kind = (typeof KINDS)[number];

/** One person or bot as the directory lists them. */
type Entry = {
  key: string;
  kind: "person" | "agent";
  name: string;
  href: string;
  you: boolean;
  /** The owner's name, for a registered bot (ADR-0309). */
  owner: string | null;
  look?: DirectoryAgent["look"];
};

/**
 * The people of the organization and its bots in one directory, each
 * linked to their own page, filtered to people or to bots by the
 * address, each with a dot for whether they are online (ADR-0278).
 * Only what garam reports is shown: one who has not reported is
 * offline, and a presence read that was refused or never answered
 * shows no dot at all rather than a false offline. A list
 * garam refused or never answered is said, never shown as empty. The
 * organization is read for itself, so one the caller cannot read
 * answers 404 (ADR-0011).
 */
export default async function PeoplePage({ params, searchParams }: Params) {
  const t = translator(await readLocale());
  const [{ org }, query] = await Promise.all([params, searchParams]);
  const kind: Kind = KINDS.find((name) => name === query.kind) ?? "all";
  const [
    organization,
    people,
    agents,
    registered,
    chatBots,
    presence,
    session,
    may,
  ] = await Promise.all([
    getOrg(org),
    lookupOrgMembers(org),
    lookupAgents(org),
    lookupRegisteredBots(org),
    lookupChatBots(org),
    lookupPresence(org),
    getSession(),
    checkPermissions(org, { invite: { action: "iam:org.invite" } }),
  ]);

  if (
    organization.status === "unreachable" ||
    people.status === "unreachable"
  ) {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title={t("people.title")} />
        <ApiUnreachable subject={t("people.subject")} />
      </div>
    );
  }
  if (people.status === "forbidden") {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title={t("people.title")} />
        <RefusedRead subject={t("people.subject")} />
      </div>
    );
  }

  const me = session.status === "signed-in" ? session.user.grn : null;
  const persons: Entry[] = people.data.map((person) => {
    const identifier = slugFromGrn(person.userGrn);
    return {
      key: person.userGrn,
      kind: "person",
      name: person.nickname ?? t("people.noName"),
      href: orgHref(org, `people/${identifier}`),
      you: person.userGrn === me,
      owner: null,
    };
  });
  const listed: Entry[] = directoryAgents({
    agents: agents.status === "ok" ? agents : { status: "forbidden" },
    registered:
      registered.status === "ok" ? registered : { status: "forbidden" },
  }).map((agent) => ({
    key: agent.grn,
    kind: "agent",
    name: agentDisplayName(agent),
    // A registered bot opens the profile Bots and Chat open (garam
    // ADR-0365), which every member reads; an operator's agent its page.
    href:
      agent.owner === null
        ? orgHref(org, `agents/${agent.identifier}`)
        : `${orgHref(org, "agents")}?bot=${agent.identifier}`,
    you: false,
    owner: agent.owner,
    look: agent.look,
  }));
  // The bots on the organization's clusters are people's neighbours too.
  const bots: Entry[] = [
    ...listed,
    ...(chatBots.status === "ok" ? chatBots.data : [])
      .filter((bot) => !listed.some((entry) => entry.key === bot.grn))
      .map((bot) => ({
        key: bot.grn,
        kind: "agent" as const,
        name: bot.name,
        href: `${orgHref(org, "agents")}?bot=${slugFromGrn(bot.grn)}`,
        you: false,
        owner: null,
        look: bot.look,
      })),
  ];
  // Whoever reads this page is here, whatever their last report said.
  const statusOf = (entry: Entry) =>
    entry.you
      ? "online"
      : presence.status === "ok"
        ? (presence.data.get(entry.key) ?? "offline")
        : "offline";
  const shown = [
    ...(kind === "bots" ? [] : persons),
    ...(kind === "people" ? [] : bots),
  ];

  // A directory of one kind has nothing to narrow to, unless the
  // address already chose one.
  const narrows =
    query.embedded !== true &&
    (kind !== "all" || (persons.length > 0 && bots.length > 0));

  return (
    <div className="flex flex-col gap-6">
      {query.embedded !== true && (
        <PageHeader title={t("people.title")} count={shown.length} />
      )}
      {narrows && (
        <nav aria-label={t("people.kinds")} className="flex gap-1">
          {KINDS.map((name) => (
            <Link
              key={name}
              href={
                name === "all"
                  ? orgHref(org, "people")
                  : `${orgHref(org, "people")}?kind=${name}`
              }
              // The kind chosen, not the page: the menu marks the page.
              aria-current={name === kind ? "true" : undefined}
              className={cn(
                "rounded-lg px-3 py-1.5 text-sm outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50",
                name === kind && "bg-accent font-medium",
              )}
            >
              {t(`people.kind.${name}`)}
            </Link>
          ))}
        </nav>
      )}
      {kind !== "people" &&
        (agents.status !== "ok" ||
          registered.status !== "ok" ||
          chatBots.status !== "ok") && (
          <Banner
            tone={
              agents.status === "unreachable" ||
              registered.status === "unreachable" ||
              chatBots.status === "unreachable"
                ? "warn"
                : "info"
            }
            title={
              agents.status === "unreachable" ||
              registered.status === "unreachable" ||
              chatBots.status === "unreachable"
                ? t("people.unreachable")
                : t("people.partRefused")
            }
          />
        )}
      {presence.status !== "ok" && (
        <Banner
          tone={presence.status === "forbidden" ? "info" : "warn"}
          title={
            presence.status === "forbidden"
              ? t("people.presenceRefused")
              : t("people.presenceUnreachable")
          }
        />
      )}
      {shown.length === 0 ? (
        <p className="text-muted-foreground">{t("people.empty")}</p>
      ) : (
        <ul className="flex flex-col divide-y rounded-xl border">
          {shown.map((entry) => (
            <li key={entry.key} className="flex items-center gap-3 px-4 py-2.5">
              <MemberMark
                kind={entry.kind}
                grn={entry.key}
                name={entry.name}
                look={entry.look}
              />
              <Link
                href={entry.href}
                className="min-w-0 truncate font-medium underline-offset-4 outline-none hover:underline focus-visible:ring-3 focus-visible:ring-ring/50"
              >
                {entry.name}
              </Link>
              {presence.status === "ok" && (
                <PresenceDot
                  compact
                  status={statusOf(entry)}
                  label={t(`people.presence.${statusOf(entry)}`)}
                  className="order-last ml-auto"
                />
              )}
              {entry.owner !== null && (
                <span className="truncate text-sm text-muted-foreground">
                  {t("people.owner", { owner: entry.owner })}
                </span>
              )}
              {entry.kind === "agent" && (
                <span className="text-sm text-muted-foreground">
                  {t("people.bot")}
                </span>
              )}
              {entry.you && (
                <span className="text-sm text-muted-foreground">
                  {t("people.you")}
                </span>
              )}
            </li>
          ))}
        </ul>
      )}
      {may.get("invite") !== "denied" && (
        <Link
          href={orgHref(org, "members")}
          className="self-start rounded-sm text-sm text-muted-foreground underline-offset-4 outline-none hover:underline focus-visible:ring-3 focus-visible:ring-ring/50"
        >
          {t("people.manage")} ›
        </Link>
      )}
    </div>
  );
}
