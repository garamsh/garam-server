import type { Metadata } from "next";
import Link from "next/link";

import { lookupBotCreationRequests, lookupOrgMembers } from "@/features/orgs";
import { slugFromGrn } from "@/lib/grn";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { Banner } from "@garam/design/components/banner";

import { Section } from "../../../../_components/section";
import { ListPage } from "../../../../_components/templates/list-page";
import { AskBot } from "./_components/ask-bot";
import { BotRequestTable } from "./_components/bot-request-table";

/** Head metadata for the requests route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("botRequests.pageTitle") };
}

type Params = { params: Promise<{ org: string }> };

/**
 * The bots the organization asked members to create (ADR-0257), each
 * with the SOUL it asked for and the bot an acceptance made. A bot made
 * this way belongs to the organization. A list garam refused or did not
 * answer is said, never shown as empty.
 */
export default async function BotRequestsPage({ params }: Params) {
  const { org } = await params;
  const locale = await readLocale();
  const t = translator(locale);
  const [requests, members, may] = await Promise.all([
    lookupBotCreationRequests(org),
    lookupOrgMembers(org),
    checkPermissions(org, { request: { action: "iam:bot.request" } }),
  ]);

  if (requests.status === "unreachable") {
    return (
      <ListPage title={t("botRequests.title")}>
        <Banner tone="warn" title={t("botRequests.unreachable")} />
      </ListPage>
    );
  }
  if (requests.status === "forbidden") {
    return (
      <ListPage title={t("botRequests.title")}>
        <Banner tone="info" title={t("botRequests.readRefused")} />
      </ListPage>
    );
  }

  const open = requests.data.filter((request) => request.state === "asked");
  const answered = requests.data.filter((request) => request.state !== "asked");
  const mayAsk = may.get("request") !== "denied";
  const ask = !mayAsk ? undefined : members.status !== "ok" ? (
    <p role="note" className="text-muted-foreground">
      {t("botRequests.askNoMembers")}
    </p>
  ) : (
    <AskBot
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
      title={t("botRequests.title")}
      description={t("botRequests.description")}
      count={requests.data.length}
      primaryAction={ask}
    >
      <p>
        <Link
          className="underline"
          href={`/console/orgs/${encodeURIComponent(org)}/registered-bots`}
        >
          {t("botRequests.back")}
        </Link>
      </p>
      <Section title={t("botRequests.open")} count={open.length} region>
        <BotRequestTable
          org={org}
          requests={open}
          locale={locale}
          label={t("botRequests.open")}
          empty={t("botRequests.noneOpen")}
          mayWithdraw={mayAsk}
        />
      </Section>
      <Section title={t("botRequests.answered")} count={answered.length} region>
        <BotRequestTable
          org={org}
          requests={answered}
          locale={locale}
          label={t("botRequests.answered")}
          empty={t("botRequests.noneAnswered")}
          mayWithdraw={false}
        />
      </Section>
    </ListPage>
  );
}
