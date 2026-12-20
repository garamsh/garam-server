import type { Metadata } from "next";

import { getOrg, listModelRoutes, lookupBotPlaces } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { PageHeader } from "../../../../_components/page-header";
import { DeclareBotForm } from "./_components/declare-bot-form";

/** Head metadata for the declare-a-bot route; Next.js reads it by name. */
export async function generateMetadata(): Promise<Metadata> {
  return {
    title: translator(await readLocale())("agentPage.declare.pageTitle"),
  };
}

type Params = { params: Promise<{ org: string }> };

/**
 * Makes a bot of the organization: a Bot declaration placed on one of
 * the instances that host its bots
 * (garam-bot ADR 0097 decision 4). The model routes the organization's
 * clusters reported are read beside them, so the form offers the routes
 * of the cluster chosen by name and says before anything is sent that a
 * key-auth bot there has none (garam ADR-0341). A route list that cannot be
 * read blocks nothing: the route is then typed, and garam's own 409
 * `no_model_route` or 400 says what is missing.
 */
export default async function DeclareBotPage({ params }: Params) {
  const { org } = await params;
  const [organization, places, routes, locale] = await Promise.all([
    getOrg(org),
    lookupBotPlaces(org),
    listModelRoutes(org),
    readLocale(),
  ]);
  const t = translator(locale);
  const header = (
    <PageHeader
      title={t("orgBots.title")}
      description={t("orgBots.description")}
    />
  );

  if (organization.status !== "ok") {
    return (
      <>
        {header}
        <ApiUnreachable subject={t("agentPage.declare.subject")} />
      </>
    );
  }
  if (places.status !== "ok") {
    return (
      <>
        {header}
        <p className="text-muted-foreground">
          {places.status === "forbidden"
            ? t("orgBots.refused")
            : t("orgBots.unread")}
        </p>
      </>
    );
  }
  if (places.data.length === 0) {
    return (
      <>
        {header}
        <p className="text-muted-foreground">{t("orgBots.noPlace")}</p>
      </>
    );
  }
  return (
    <div className="flex flex-col gap-6">
      {header}
      <DeclareBotForm
        org={org}
        places={places.data}
        routes={routes.status === "ok" ? routes.data : null}
      />
    </div>
  );
}
