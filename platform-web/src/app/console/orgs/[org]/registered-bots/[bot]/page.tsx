import type { Metadata } from "next";
import Link from "next/link";

import { Banner } from "@garam/design/components/banner";
import { lookupBotRegistration } from "@/features/orgs";
import { translator } from "@/lib/messages";
import { readLocale } from "@/lib/locale-server";
import { checkPermissions } from "@/lib/permission-check";

import { PageHeader } from "../../../../_components/page-header";
import { Section } from "../../../../_components/section";
import { BotPlace } from "../_components/bot-place";
import { ReviewActions } from "../_components/review-actions";

/** Head metadata for the registration route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("registeredBots.pageTitle") };
}

type Params = { params: Promise<{ org: string; bot: string }> };

/**
 * One registration as an administrator or its owner reads it: the SOUL
 * the owner hands over, where the bot runs and who can open it, its
 * isolation, and a place change since it was accepted. Accepting reads
 * the SOUL version shown here; a SOUL revised since is refused by garam.
 * Where a member who is neither reads it, garam answers 404 and so
 * does this page.
 */
export default async function RegisteredBotPage({ params }: Params) {
  const { org, bot } = await params;
  const locale = await readLocale();
  const t = translator(locale);
  const [registration, may] = await Promise.all([
    lookupBotRegistration(org, bot),
    checkPermissions(org, { register: { action: "iam:bot.register" } }),
  ]);

  if (registration.status === "unreachable") {
    return <Banner tone="warn" title={t("registeredBots.unreachable")} />;
  }
  if (registration.status === "forbidden") {
    return <Banner tone="info" title={t("registeredBots.readRefused")} />;
  }
  const registered = registration.data;
  if (registered.state === "ended") {
    return <Banner tone="info" title={t("registeredBots.noLonger")} />;
  }

  const mayDecide = may.get("register") !== "denied";
  return (
    <div className="flex flex-col gap-6">
      <PageHeader title={registered.name}>
        <Link
          className="text-sm underline"
          href={`/console/orgs/${encodeURIComponent(org)}/registered-bots`}
        >
          {t("registeredBots.back")}
        </Link>
      </PageHeader>
      <p>
        {t("registeredBots.colOwner")}: {registered.owner.name} ·{" "}
        {t("registeredBots.colState")}:{" "}
        {t(`registeredBots.state.${registered.state}`)}
      </p>
      <BotPlace bot={registered} locale={locale} />
      <Section title={t("registeredBots.soul")} region>
        {registered.soul === undefined ? (
          <p className="text-muted-foreground">
            {registered.state === "invited"
              ? t("registeredBots.waitingOwner")
              : t("registeredBots.soulUnread")}
          </p>
        ) : (
          <>
            {registered.soulVersion !== undefined && (
              <p className="text-muted-foreground">
                {t("registeredBots.soulVersion")} {registered.soulVersion}
              </p>
            )}
            <pre className="max-h-[32rem] overflow-auto whitespace-pre-wrap rounded-md border p-3 font-mono text-sm">
              {registered.soul}
            </pre>
          </>
        )}
      </Section>
      {mayDecide && (
        <ReviewActions
          org={org}
          bot={bot}
          state={registered.state}
          soulVersion={registered.soulVersion}
          locale={locale}
        />
      )}
    </div>
  );
}
