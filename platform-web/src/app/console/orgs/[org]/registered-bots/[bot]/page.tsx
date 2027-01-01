import Link from "next/link";

import { Banner } from "@garam/design/components/banner";
import { getSession } from "@/features/auth";
import {
  lookupBotRegistration,
  lookupMemberAccess,
  lookupPresence,
  lookupWorkItems,
} from "@/features/orgs";
import { CONSOLE_METADATA } from "@/lib/console-metadata";
import { translator } from "@/lib/messages";
import { readLocale } from "@/lib/locale-server";
import { checkPermissions } from "@/lib/permission-check";

import { AccessSources } from "../../../../_components/access-sources";
import { BotConnectors } from "../../../../_components/bot-connectors/bot-connectors";
import { readBotConnectors } from "../../../../_components/bot-connectors/read";
import { BotMail } from "../../../../_components/bot-mail/bot-mail";
import { readBotMail } from "../../../../_components/bot-mail/read";
import { PresenceDot } from "../../../../_components/presence-dot";
import { WorkItems } from "../../../../_components/work-items";
import { PageHeader } from "../../../../_components/page-header";
import { Section } from "../../../../_components/section";
import { BotPlace } from "../_components/bot-place";
import { ReviewActions } from "../_components/review-actions";

/** Head metadata for the registration route, in the request's language. */
export const metadata = CONSOLE_METADATA;

type Params = { params: Promise<{ org: string; bot: string }> };

/**
 * One registration as an administrator or its owner reads it: the SOUL
 * the owner hands over, where the bot runs and who can open it, its
 * isolation, a place change since it was accepted, and, while it is
 * active, where each role it holds comes from (ADR-0363). Accepting reads
 * the SOUL version shown here; a SOUL revised since is refused by garam.
 * Where a member who is neither reads it, garam answers 404 and so
 * does this page.
 */
export default async function RegisteredBotPage({ params }: Params) {
  const { org, bot } = await params;
  const locale = await readLocale();
  const t = translator(locale);
  const [registration, may, session] = await Promise.all([
    lookupBotRegistration(org, bot),
    checkPermissions(org, {
      register: { action: "iam:bot.register" },
      give: { action: "iam:work.give" },
      update: { action: "iam:work.update" },
    }),
    getSession(),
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
  // Presence and work belong to a bot that is active: a registration
  // still waiting is no participant of the organization yet (ADR-0279).
  // So do its roles: only an active registration is in a team.
  const [presence, work, sources, connectors, mail] =
    registered.state === "active"
      ? await Promise.all([
          lookupPresence(org),
          lookupWorkItems(org, registered.grn),
          lookupMemberAccess(org, registered.grn),
          readBotConnectors(org, bot),
          readBotMail(org, bot),
        ])
      : [null, null, null, null, null];
  const me = session.status === "signed-in" ? session.user.grn : null;
  // The bot's owner moves what it was given, as does whoever gave it.
  const movable =
    work?.status === "ok" && may.get("update") === "allowed"
      ? work.data
          .filter((item) => registered.owner.grn === me || item.givenBy === me)
          .map((item) => item.id)
      : [];
  const dot =
    presence === null ? null : presence.status === "ok" ? (
      <PresenceDot
        status={presence.data.get(registered.grn) ?? "offline"}
        label={t(
          `people.presence.${presence.data.get(registered.grn) ?? "offline"}`,
        )}
      />
    ) : (
      <span className="text-xs text-muted-foreground">
        {presence.status === "forbidden"
          ? t("people.presenceRefused")
          : t("people.presenceUnreachable")}
      </span>
    );
  return (
    <div className="flex flex-col gap-6">
      <PageHeader title={registered.name}>
        {dot}
        <Link
          className="text-sm underline"
          href={`/console/orgs/${encodeURIComponent(org)}/registered-bots`}
        >
          {t("registeredBots.back")}
        </Link>
      </PageHeader>
      <p>
        {t("registeredBots.colOwner")}: {registered.owner.name},{" "}
        {t("registeredBots.colState")}:{" "}
        {t(`registeredBots.state.${registered.state}`)}
      </p>
      <BotPlace bot={registered} locale={locale} />
      {connectors !== null && (
        <BotConnectors org={org} bot={bot} read={connectors} />
      )}
      {mail !== null && (
        <BotMail
          org={org}
          bot={bot}
          read={mail}
          answererShown={
            connectors?.status === "ok" && connectors.answerer !== null
          }
        />
      )}
      {work !== null &&
        (work.status === "ok" ? (
          <WorkItems
            org={org}
            assignee={registered.grn}
            items={work.data}
            mayGive={may.get("give") === "allowed"}
            movable={movable}
          />
        ) : (
          <p className="text-muted-foreground">
            {work.status === "forbidden"
              ? t("people.work.partRefused")
              : t("people.work.unreachable")}
          </p>
        ))}
      {sources !== null && <AccessSources org={org} read={sources} />}
      <Section title={t("registeredBots.soul")} region>
        {registered.soul === undefined ? (
          <p className="text-muted-foreground">
            {t("registeredBots.soulUnread")}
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
      {(mayDecide || registered.owner.grn === me) && (
        <ReviewActions
          org={org}
          bot={bot}
          state={registered.state}
          soulVersion={registered.soulVersion}
          decides={mayDecide}
          locale={locale}
        />
      )}
    </div>
  );
}
