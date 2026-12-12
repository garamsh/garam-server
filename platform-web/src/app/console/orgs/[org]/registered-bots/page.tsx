import type { Metadata } from "next";
import Link from "next/link";

import { lookupBotRegistrations, lookupOrgMembers } from "@/features/orgs";
import { translator } from "@/lib/messages";
import { slugFromGrn } from "@/lib/grn";
import { readLocale } from "@/lib/locale-server";
import { checkPermissions } from "@/lib/permission-check";

import { Banner } from "@garam/design/components/banner";

import { Section } from "../../../_components/section";
import { ListPage } from "../../../_components/templates/list-page";
import { InviteBot } from "./_components/invite-bot";
import { RegisteredBotTable } from "./_components/registered-bot-table";

/** Head metadata for the registered-bots route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("registeredBots.pageTitle") };
}

type Params = { params: Promise<{ org: string }> };

/**
 * The personal bots members have registered with, or been invited to
 * register with, the organization (ADR-0251): each with where it runs,
 * its isolation, and a place change since it was accepted. The page
 * states these and refuses nothing. A list garam refused is said, never
 * shown as empty.
 */
export default async function RegisteredBotsPage({ params }: Params) {
  const { org } = await params;
  const locale = await readLocale();
  const t = translator(locale);
  const [registrations, members, may] = await Promise.all([
    lookupBotRegistrations(org),
    lookupOrgMembers(org),
    checkPermissions(org, { register: { action: "iam:bot.register" } }),
  ]);

  if (registrations.status === "unreachable") {
    return (
      <ListPage title={t("registeredBots.title")}>
        <Banner tone="warn" title={t("registeredBots.unreachable")} />
      </ListPage>
    );
  }
  if (registrations.status === "forbidden") {
    return (
      <ListPage title={t("registeredBots.title")}>
        <Banner tone="info" title={t("registeredBots.readRefused")} />
      </ListPage>
    );
  }

  const active = registrations.data.filter((bot) => bot.state === "active");
  const open = registrations.data.filter(
    (bot) => bot.state === "requested" || bot.state === "invited",
  );
  const invite =
    may.get("register") === "denied" ? undefined : members.status !== "ok" ? (
      <p role="note" className="text-muted-foreground">
        {t("registeredBots.inviteNoMembers")}
      </p>
    ) : (
      <InviteBot
        org={org}
        locale={locale}
        members={members.data.map((member) => ({
          grn: member.userGrn,
          label: member.nickname ?? slugFromGrn(member.userGrn),
        }))}
      />
    );

  return (
    <ListPage
      title={t("registeredBots.title")}
      description={t("registeredBots.description")}
      count={active.length}
      primaryAction={invite}
    >
      <p>
        <Link
          className="underline"
          href={`/console/orgs/${encodeURIComponent(org)}/registered-bots/requests`}
        >
          {t("botRequests.link")}
        </Link>
      </p>
      <Section title={t("registeredBots.active")} count={active.length} region>
        <RegisteredBotTable
          org={org}
          bots={active}
          locale={locale}

          label={t("registeredBots.active")}
          empty={t("registeredBots.none")}
        />
      </Section>
      <Section title={t("registeredBots.requests")} count={open.length} region>
        <RegisteredBotTable
          org={org}
          bots={open}
          locale={locale}

          label={t("registeredBots.requests")}
          empty={t("registeredBots.noneOpen")}
        />
      </Section>
    </ListPage>
  );
}
