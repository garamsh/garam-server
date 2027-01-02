import { notFound } from "next/navigation";

import { Banner, type BannerTone } from "@garam/design/components/banner";
import {
  DescriptionList,
  type DescriptionItem,
} from "@/components/description-list";
import { LocalTime } from "@/components/local-time";
import {
  getEmailDomain,
  getOrg,
  slugFromGrn,
  type EmailDomain,
  type EmailRecord,
} from "@/features/orgs";
import { CONSOLE_METADATA } from "@/lib/console-metadata";
import { readLocale } from "@/lib/locale-server";
import { translator, type Translate } from "@/lib/messages";

import { ApiUnreachable } from "../../../../../_components/api-unreachable";
import { CrumbLeaf } from "../../../../../_components/frame/crumb-leaf";
import { orgHref } from "../../../../../_components/navigation";
import { RefusedRead } from "../../../../../_components/refused-read";
import {
  SettingsPage,
  SettingsSection,
} from "../../../../../_components/settings/frame";
import { SettingsScreen } from "../../../../../_components/settings/screen";
import { parentOf, readable } from "../_components/domain-name";
import {
  standingOf,
  standingText,
  type Standing,
} from "../_components/standing";
import { DomainActions } from "./_components/domain-actions";
import { RecordTable } from "./_components/record-table";

/** Head metadata for a mail domain's route; Next.js reads it by name. */
export const metadata = CONSOLE_METADATA;

type Params = { params: Promise<{ org: string; domain: string }> };

const BANNER: Record<Exclude<Standing["kind"], "pending">, BannerTone> = {
  blocked: "warn",
  connected: "ok",
  deaf: "warn",
  doubted: "warn",
  stopped: "danger",
  ended: "info",
  unknown: "warn",
};

/**
 * One domain bots have mail at (ADR-0476): the records to write where
 * its DNS is managed, what garam found of each, and how the connection
 * stands. Which company keeps the DNS is not known here, so the page
 * says where the domain is managed.
 */
export default async function MailDomainPage({ params }: Params) {
  const { org, domain: id } = await params;
  const [organization, read, locale] = await Promise.all([
    getOrg(org),
    getEmailDomain(org, id),
    readLocale(),
  ]);
  const t = translator(locale);
  if (read.status === "unconfigured") notFound();
  if (read.status !== "ok") {
    const subject = t("mailDomains.subject");
    return (
      <SettingsScreen>
        <SettingsPage title={t("mailDomains.title")}>
          {read.status === "unreachable" ? (
            <ApiUnreachable subject={subject} />
          ) : (
            <RefusedRead subject={subject} />
          )}
        </SettingsPage>
      </SettingsScreen>
    );
  }
  const domain = read.data;
  const { records = [] } = domain;
  const name = readable(domain.name);
  const parent = parentOf(name);
  const standing = standingOf(domain);
  const text = standingText(t, standing, {
    domain: name,
    parent,
    count: records.length,
  });
  const ended = standing.kind === "ended";
  const times: DescriptionItem[] = [];
  if (!ended && domain.lookedAt !== undefined) {
    times.push({
      term: t("mailDomains.looked"),
      description: <LocalTime value={domain.lookedAt} locale={locale} />,
    });
  }
  if (!ended && domain.endsAt !== undefined) {
    times.push({
      term: t("mailDomains.ends"),
      description: <LocalTime value={domain.endsAt} locale={locale} />,
    });
  }
  return (
    <SettingsScreen>
      <CrumbLeaf
        href={orgHref(
          org,
          `connectors/mail-domains/${encodeURIComponent(domain.id)}`,
        )}
        name={name}
      />
      <SettingsPage
        title={name}
        action={
          !ended && (
            <DomainActions
              org={org}
              domain={domain.id}
              name={name}
              text={recordsText(t, { name: domain.name, parent, records })}
              removal={<Removal t={t} domain={domain} name={name} />}
            />
          )
        }
      >
        <div className="flex flex-col gap-3 text-sm">
          {name !== domain.name && (
            <p className="text-muted-foreground wrap-anywhere">
              {t("mailDomains.ascii", { name: domain.name })}
            </p>
          )}
          {standing.kind === "pending" ? (
            <p>{text}</p>
          ) : (
            <Banner tone={BANNER[standing.kind]} title={text} />
          )}
          {(standing.kind === "pending" || standing.kind === "blocked") && (
            <p className="text-muted-foreground">
              {t("mailDomains.addHint", { parent })}
            </p>
          )}
          {times.length > 0 && <DescriptionList items={times} />}
        </div>
        {!ended && records.length > 0 && (
          <SettingsSection title={t("mailDomains.recordsTitle")}>
            <RecordTable
              t={t}
              label={t("mailDomains.records", { domain: name })}
              org={organization.status === "ok" ? organization.data.name : org}
              records={records}
            />
          </SettingsSection>
        )}
      </SettingsPage>
    </SettingsScreen>
  );
}

// Every record as text, to send to who keeps the DNS: the domain and
// what to do first, then a record to a line, its parts set apart by
// tabs as a sheet takes them.
function recordsText(
  t: Translate,
  {
    name,
    parent,
    records,
  }: { name: string; parent: string; records: readonly EmailRecord[] },
): string {
  return [
    name,
    t("mailDomains.copyHead", { parent }),
    "",
    ...records.map((one) =>
      [
        one.type,
        one.name,
        one.priority === undefined ? one.value : `${one.priority} ${one.value}`,
      ].join("\t"),
    ),
  ].join("\n");
}

/** What removing a domain costs: whose addresses stop, and the mail. */
function Removal({
  t,
  domain,
  name,
}: {
  t: Translate;
  domain: EmailDomain;
  name: string;
}) {
  const { bots, botCount = bots?.length } = domain;
  const more = (botCount ?? 0) - (bots?.length ?? 0);
  return (
    <>
      {bots === undefined ? (
        <p>{t("mailDomains.removeUnread", { domain: name })}</p>
      ) : botCount === 0 ? (
        <p>{t("mailDomains.removeNone", { domain: name })}</p>
      ) : (
        <>
          <p>{t("mailDomains.removeBots", { domain: name })}</p>
          <ul className="max-h-48 list-disc overflow-y-auto pl-5 wrap-anywhere">
            {bots.map((bot) => (
              <li key={bot.grn}>{bot.name ?? slugFromGrn(bot.grn)}</li>
            ))}
            {more > 0 && (
              <li>{t("mailDomains.removeMore", { count: more })}</li>
            )}
          </ul>
        </>
      )}
      <p>{t("mailDomains.removeKept")}</p>
      {domain.receives && botCount !== 0 && (
        <p>{t("mailDomains.removeLost")}</p>
      )}
    </>
  );
}
