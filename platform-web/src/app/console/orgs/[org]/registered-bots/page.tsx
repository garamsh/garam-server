import type { Metadata } from "next";

import { lookupBotRegistrations } from "@/features/orgs";
import { translator } from "@/lib/messages";
import { readLocale } from "@/lib/locale-server";

import { Banner } from "@garam/design/components/banner";

import { Section } from "../../../_components/section";
import { ListPage } from "../../../_components/templates/list-page";
import { RegisteredBotTable } from "./_components/registered-bot-table";

/** Head metadata for the registered-bots route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("registeredBots.pageTitle") };
}

type Params = { params: Promise<{ org: string }> };

/**
 * The personal bots members have registered with the organization
 * (ADR-0251): each with its isolation and an isolation change since it
 * was accepted. An owner applies and an administrator accepts; the
 * organization neither asks nor invites (garam ADR-0335). The page
 * states these and refuses nothing. A list garam refused is said, never
 * shown as empty.
 */
export default async function RegisteredBotsPage({ params }: Params) {
  const { org } = await params;
  const locale = await readLocale();
  const t = translator(locale);
  const registrations = await lookupBotRegistrations(org);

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
  const open = registrations.data.filter((bot) => bot.state === "requested");

  return (
    <ListPage
      title={t("registeredBots.title")}
      description={t("registeredBots.description")}
      count={active.length}
    >
      {active.length === 0 && open.length === 0 && (
        <p className="text-muted-foreground">{t("registeredBots.none")}</p>
      )}
      {/* What waits for an administrator comes first; a part with
          nothing in it is left out. */}
      {open.length > 0 && (
        <Section
          title={t("registeredBots.requests")}
          count={open.length}
          region
        >
          <RegisteredBotTable
            org={org}
            bots={open}
            locale={locale}
            label={t("registeredBots.requests")}
            empty={t("registeredBots.noneOpen")}
          />
        </Section>
      )}
      {active.length > 0 && (
        <Section
          title={t("registeredBots.active")}
          count={active.length}
          region
        >
          <RegisteredBotTable
            org={org}
            bots={active}
            locale={locale}
            label={t("registeredBots.active")}
            empty={t("registeredBots.none")}
          />
        </Section>
      )}
    </ListPage>
  );
}
