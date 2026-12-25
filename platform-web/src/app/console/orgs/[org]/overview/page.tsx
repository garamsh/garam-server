import type { Metadata } from "next";
import { Check } from "lucide-react";
import Link from "next/link";

import { Card } from "@garam/design/ui/card";
import { Banner } from "@garam/design/components/banner";
import { Button } from "@garam/design/ui/button";
import {
  getOrg,
  listAuditRecords,
  lookupAgents,
  lookupBotRegistrations,
  lookupOperators,
  lookupOrgEvents,
  lookupOrgMembers,
  lookupPendingInvitations,
  lookupProducts,
  personNames,
  slugFromGrn,
  type AuditRecord,
  type OrgEvent,
  type RefusableRead,
} from "@/features/orgs";
import { formatTime } from "@/lib/format-time";
import { parseGrn } from "@/lib/grn";
import { readLocale } from "@/lib/locale-server";
import { translator, type MessageKey, type Translate } from "@/lib/messages";

import { readAdminGate } from "../../../_components/admin-gate";
import { ApiUnreachable } from "../../../_components/api-unreachable";
import { orgHref } from "../../../_components/navigation";
import { PageHeader } from "../../../_components/page-header";
import { RefusedRead } from "../../../_components/refused-read";
import { Section } from "../../../_components/section";
import { MailEveryone } from "./_components/mail-everyone";

/** Head metadata for the overview route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("admin.overview.pageTitle") };
}

type Params = { params: Promise<{ org: string }> };

type SubjectKey = Extract<MessageKey, `admin.overview.subject.${string}`>;

/** Says why a part of the overview could not be shown. */
function Unread({
  read,
  subject,
  t,
}: {
  read: RefusableRead<unknown>;
  subject: SubjectKey;
  t: Translate;
}) {
  if (read.status === "ok") return null;
  return read.status === "unreachable" ? (
    <Banner tone="warn" title={t("admin.overview.unreachable")} />
  ) : (
    <Banner
      tone="info"
      title={t("admin.overview.partRefused", { subject: t(subject) })}
    />
  );
}

/** One figure of the organization and the line that qualifies it. */
function Stat({
  href,
  label,
  value,
  detail,
  unknown,
}: {
  href: string;
  label: string;
  value: number | null;
  detail: string | null;
  unknown: string;
}) {
  return (
    <Card className="p-4">
      <dl className="flex flex-col gap-1">
        <dt>
          <Link
            href={href}
            className="rounded-sm text-muted-foreground outline-none hover:underline focus-visible:ring-3 focus-visible:ring-ring/50"
          >
            {label}
          </Link>
        </dt>
        <dd className="text-2xl font-semibold tabular-nums">
          {value ?? (
            <>
              <span aria-hidden>—</span>
              <span className="sr-only">{unknown}</span>
            </>
          )}
        </dd>
        <dd className="text-sm text-muted-foreground">{detail ?? " "}</dd>
      </dl>
    </Card>
  );
}

/** What one audit record says, in a sentence. */
function recordSentence(
  record: AuditRecord,
  t: Translate,
  nameOf: (grn: string) => string,
): string {
  if (record.kind === "write") return t("admin.overview.recentWrite");
  if (record.kind === "denial-overflow") {
    return t("admin.overview.recentOverflow");
  }
  const subject =
    parseGrn(record.subject) === null ? record.subject : nameOf(record.subject);
  return record.count > 1
    ? t("admin.overview.recentDenialMany", {
        subject,
        action: record.action,
        count: record.count,
      })
    : t("admin.overview.recentDenial", {
        subject,
        action: record.action,
      });
}

/** What one organization event says, with the bots an app's end left. */
function eventSentence(event: OrgEvent, t: Translate): string {
  const said = eventHappened(event, t);
  return event.botsLeft === undefined
    ? said
    : t("admin.overview.eventBotsLeft", { event: said, n: event.botsLeft });
}

/** What happened, in a sentence. */
function eventHappened(event: OrgEvent, t: Translate): string {
  const who = event.whoName;
  switch (event.kind) {
    case "member_joined":
      return t("admin.overview.eventMemberJoined", {
        who,
        role: t(`shared.role.${event.detail as "owner" | "admin" | "member"}`),
      });
    case "invitation_accepted":
      return t("admin.overview.eventInvitationAccepted", {
        who,
        role: t(`shared.role.${event.detail as "owner" | "admin" | "member"}`),
      });
    case "bot_registered":
      return t("admin.overview.eventBotRegistered", { who, bot: event.detail });
    case "bot_ended":
      return t("admin.overview.eventBotEnded", { who, bot: event.detail });
    case "mail_sent":
      return t("admin.overview.eventMailSent", {
        who,
        subject: event.detail,
      });
    case "bot_model_limit": {
      // detail is `<route> <model> <limit>` (garam#3103).
      const [route = "", model = "", limit = ""] = event.detail.split(" ");
      return t("admin.overview.eventBotModelLimit", {
        who,
        model,
        route,
        limit:
          limit === "tokensPerDay"
            ? t("botModelUsage.limitName.tokens")
            : t("botModelUsage.limitName.requests"),
      });
    }
    case "app_deleted":
      return t("admin.overview.eventAppDeleted", {
        who,
        connector: event.detail,
      });
    case "app_unpublished":
      return t("admin.overview.eventAppUnpublished", {
        who,
        connector: event.detail,
      });
    case "app_owner_deleted":
      return t("admin.overview.eventAppOwnerDeleted", {
        who,
        connector: event.detail,
      });
  }
}

/** One thing waiting on the administrator, with the page that settles it. */
type Need = {
  key: string;
  title: string;
  detail: string;
  href: string;
  action: string;
};

/**
 * Admin's overview: the organization in four figures and what waits
 * on an administrator — bot applications to review and invitations no
 * one has accepted. Every figure and row is read from the API; a read
 * garam refused or never answered leaves its part out and says so,
 * rather than counting it as zero. Recent is the newest of the policy
 * service's audit records and of the organization's events (a member
 * joined, an invitation accepted, a bot registered or ended, mail
 * sent), and "Mail everyone" sends one mail to every member
 * (ADR-0282). The page is
 * Admin's, so a member who opens its address is refused on the server
 * (`readAdminGate`). The organization is read for itself, so one the
 * caller cannot read answers 404 (ADR-0011).
 */
export default async function OverviewPage({ params }: Params) {
  const { org } = await params;
  const locale = await readLocale();
  const t = translator(locale);
  const gate = await readAdminGate(org);
  if (gate !== "admin") {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title={t("admin.overview.title")} />
        {gate === "unreachable" ? (
          <ApiUnreachable subject={t("admin.overview.subject.organization")} />
        ) : (
          <RefusedRead subject={t("admin.overview.subject.overview")} />
        )}
      </div>
    );
  }
  const [
    organization,
    members,
    invitations,
    agents,
    registrations,
    products,
    audit,
    events,
    operators,
  ] = await Promise.all([
    getOrg(org),
    lookupOrgMembers(org),
    lookupPendingInvitations(org),
    lookupAgents(org),
    lookupBotRegistrations(org),
    lookupProducts(org),
    listAuditRecords(org),
    lookupOrgEvents(org),
    lookupOperators(org),
  ]);

  if (organization.status === "unreachable") {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title={t("admin.overview.title")} />
        <ApiUnreachable subject={t("admin.overview.subject.organization")} />
      </div>
    );
  }

  if (
    [
      members,
      invitations,
      agents,
      registrations,
      products,
      audit,
      events,
    ].every((read) => read.status === "forbidden")
  ) {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title={t("admin.overview.title")} />
        <RefusedRead subject={t("admin.overview.subject.overview")} />
      </div>
    );
  }

  const applications =
    registrations.status === "ok"
      ? registrations.data.filter((bot) => bot.state === "requested")
      : null;
  const registered =
    registrations.status === "ok"
      ? registrations.data.filter((bot) => bot.state === "active").length
      : null;

  const nameOf = personNames(t, members);
  const recent = [
    ...(audit.status === "ok" ? audit.data.records : [])
      // An installation's refusals are an app's, not a person's: the
      // access log keeps them, and Recent leaves them out.
      .filter(
        (record) =>
          record.kind !== "denial" ||
          parseGrn(record.subject)?.serviceType !== "installation",
      )
      .map((record) => ({
        key: `audit-${record.id}`,
        at: record.lastAt,
        sentence: recordSentence(record, t, nameOf),
      })),
    ...(events.status === "ok" ? events.data : []).map((event) => ({
      key: `event-${event.id}`,
      at: event.at,
      sentence: eventSentence(event, t),
    })),
  ]
    .sort((a, b) => Date.parse(b.at) - Date.parse(a.at))
    // The same sentence in a row is one line that says how many times:
    // a new organization's first policies are not two news items.
    .reduce<{ key: string; at: string; sentence: string; times: number }[]>(
      (lines, item) => {
        const last = lines[lines.length - 1];
        if (last?.sentence === item.sentence) last.times += 1;
        else lines.push({ ...item, times: 1 });
        return lines;
      },
      [],
    )
    .slice(0, 5);

  const needs: Need[] = [
    ...(applications ?? []).map((bot) => ({
      key: `bot-${bot.grn}`,
      title: t("admin.overview.applied", {
        owner: bot.owner.name,
        bot: bot.name,
      }),
      detail: t("admin.overview.appliedDetail", {
        isolation: t(`registeredBots.isolation.${bot.isolation ?? "unset"}`),
      }),
      href: orgHref(org, `registered-bots/${slugFromGrn(bot.grn)}`),
      action: t("admin.overview.review"),
    })),
    ...(invitations.status === "ok" ? invitations.data : []).map(
      (invitation) => ({
        key: `invitation-${invitation.id}`,
        title: t("admin.overview.invitation", {
          role: t(`shared.role.${invitation.role}`),
        }),
        detail: t("admin.overview.invitationDetail", {
          when: formatTime(invitation.createdAt, { locale })?.relative ?? "",
        }),
        href: orgHref(org, "members"),
        action: t("admin.overview.open"),
      }),
    ),
  ];

  // An organization with only its founder and no bot has nothing to
  // count yet: the four figures would be zeros, so the first three steps
  // stand in their place, each checked once done. Mail has no one to go
  // to until a second member is there.
  const alone = members.status === "ok" && members.data.length <= 1;
  const starting = alone && agents.status === "ok" && agents.data.length === 0;
  const steps = [
    {
      key: "invite",
      label: t("admin.overview.startInvite"),
      href: orgHref(org, "members?invite"),
      done:
        members.status === "ok" &&
        (members.data.length > 1 ||
          (invitations.status === "ok" && invitations.data.length > 0)),
    },
    {
      key: "cluster",
      label: t("admin.overview.startCluster"),
      href: `${orgHref(org, "connectors")}#bot-clusters`,
      done: operators.status === "ok" && operators.data.length > 0,
    },
    {
      key: "bot",
      label: t("admin.overview.startBot"),
      href: orgHref(org, "agents/new"),
      done: agents.status === "ok" && agents.data.length > 0,
    },
  ];

  return (
    <div className="flex flex-col gap-8">
      <PageHeader title={t("admin.overview.title")}>
        {!alone && <MailEveryone org={org} />}
        <Button asChild>
          <Link href={orgHref(org, "members?invite")}>
            {t("admin.members.invite")}
          </Link>
        </Button>
      </PageHeader>

      {starting ? (
        <Section title={t("admin.overview.start")} region>
          <ul className="flex flex-col divide-y rounded-xl border">
            {steps.map((step) => (
              <li key={step.key}>
                <Link
                  href={step.href}
                  className="flex items-center gap-3 px-4 py-3 outline-none hover:bg-muted/50 focus-visible:ring-3 focus-visible:ring-ring/50"
                >
                  <span
                    aria-hidden
                    className={`flex size-5 shrink-0 items-center justify-center rounded-full border ${step.done ? "border-ok bg-ok text-white" : ""}`}
                  >
                    {step.done && <Check className="size-3.5" />}
                  </span>
                  <span className={step.done ? "text-muted-foreground" : ""}>
                    {step.label}
                  </span>
                  {step.done && (
                    <span className="sr-only">
                      {t("admin.overview.startDone")}
                    </span>
                  )}
                </Link>
              </li>
            ))}
          </ul>
        </Section>
      ) : (
        <section
          aria-label={t("admin.overview.stats")}
          className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4"
        >
          <Stat
            href={orgHref(org, "members")}
            label={t("admin.overview.people")}
            value={members.status === "ok" ? members.data.length : null}
            unknown={t("admin.overview.unknownFigure")}
            detail={
              invitations.status === "ok" && invitations.data.length > 0
                ? t("admin.overview.peopleWaiting", {
                    count: invitations.data.length,
                  })
                : null
            }
          />
          <Stat
            href={orgHref(org, "agents")}
            label={t("admin.overview.bots")}
            value={agents.status === "ok" ? agents.data.length : null}
            unknown={t("admin.overview.unknownFigure")}
            detail={
              registered === null || registered === 0
                ? null
                : t("admin.overview.botsRegistered", { count: registered })
            }
          />
          <Stat
            href={orgHref(org, "registered-bots")}
            label={t("admin.overview.requests")}
            value={applications !== null ? applications.length : null}
            unknown={t("admin.overview.unknownFigure")}
            detail={null}
          />
          <Stat
            href={orgHref(org, "products")}
            label={t("admin.overview.products")}
            value={products.status === "ok" ? products.data.length : null}
            unknown={t("admin.overview.unknownFigure")}
            detail={
              products.status === "ok" &&
              products.data.some((product) => product.openItems > 0)
                ? t("admin.overview.productsOpen", {
                    count: products.data.reduce(
                      (sum, product) => sum + product.openItems,
                      0,
                    ),
                  })
                : null
            }
          />
        </section>
      )}

      <Unread read={members} subject="admin.overview.subject.members" t={t} />
      <Unread read={agents} subject="admin.overview.subject.bots" t={t} />
      <Unread
        read={registrations}
        subject="admin.overview.subject.registrations"
        t={t}
      />
      <Unread read={products} subject="admin.overview.subject.products" t={t} />
      <Unread read={audit} subject="admin.overview.subject.audit" t={t} />
      <Unread read={events} subject="admin.overview.subject.events" t={t} />
      <Unread
        read={invitations}
        subject="admin.overview.subject.invitations"
        t={t}
      />

      {/* Nothing waiting is said by its absence: the part is left out. */}
      {needs.length > 0 && (
        <Section title={t("admin.overview.needs")} count={needs.length} region>
          {
            <ul className="flex flex-col divide-y rounded-xl border">
              {needs.map((need) => (
                <li
                  key={need.key}
                  className="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3"
                >
                  <div className="flex min-w-0 flex-1 flex-col">
                    <span className="font-medium">{need.title}</span>
                    <span className="text-sm text-muted-foreground">
                      {need.detail}
                    </span>
                  </div>
                  <Button asChild variant="outline" size="sm">
                    <Link href={need.href}>{need.action}</Link>
                  </Button>
                </li>
              ))}
            </ul>
          }
        </Section>
      )}
      <Section title={t("admin.overview.recent")} region>
        {audit.status !== "ok" &&
        events.status !== "ok" ? null : recent.length === 0 ? (
          <p className="text-muted-foreground">
            {t("admin.overview.recentNone")}
          </p>
        ) : (
          <>
            <ul className="flex flex-col divide-y rounded-xl border">
              {recent.map((item) => (
                <li
                  key={item.key}
                  className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3"
                >
                  <span className="min-w-0 flex-1">
                    {item.times > 1
                      ? t("admin.overview.recentRepeated", {
                          sentence: item.sentence,
                          count: item.times,
                        })
                      : item.sentence}
                  </span>
                  <span className="text-sm text-muted-foreground">
                    {formatTime(item.at, { locale })?.relative ?? ""}
                  </span>
                </li>
              ))}
            </ul>
            <Button asChild variant="link" className="self-start">
              <Link href={orgHref(org, "audit")}>
                {t("admin.overview.recentMore")}
              </Link>
            </Button>
          </>
        )}
      </Section>
    </div>
  );
}
